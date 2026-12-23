// Package drivers is Bytebase's database drivers: one adapter over the omni
// driver contract (github.com/bytebase/omni/driver), configured per engine by
// the table in engines.go.
//
// An engine's spec holds what Bytebase owns about it: how a data source maps
// onto the contract's Config (credentials, IAM, tunnels, TLS). Everything after
// the dial is the omni driver's.
package drivers

import (
	"context"
	"sync"

	"connectrpc.com/connect"
	odriver "github.com/bytebase/omni/driver"
	omnidrivers "github.com/bytebase/omni/engines/drivers"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"go.uber.org/multierr"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func init() {
	for engine, s := range specs {
		s.engine, _ = omnidrivers.Engine(engines.Kind(engine))
		specs[engine] = s
	}
}

// Capability returns engine's omni driver engine as T, the contract interface
// of a capability.
func Capability[T any](engine storepb.Engine) (T, bool) {
	c, ok := specs[engine].engine.(T)
	return c, ok
}

// spec is one engine's driver.
type spec struct {
	// engine is the engine's omni driver, which init looks up.
	engine odriver.Engine
	// config maps the connection onto the contract's Config, one step after
	// another.
	config []step
}

// Driver is Bytebase's driver for every engine, over the engine's omni driver.
type Driver struct {
	odriver.Driver
	closers []func() error

	// session is the held query session, opened by the first query. mu
	// serializes the queries on it.
	mu      sync.Mutex
	session odriver.Session
}

// Open opens engine's driver for the connection without verifying it.
func Open(ctx context.Context, engine storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
	s, ok := specs[engine]
	if !ok {
		return nil, errors.Errorf("db: unknown driver %v", engine)
	}
	return openSpec(ctx, s, config)
}

func openSpec(ctx context.Context, s spec, config db.ConnectionConfig) (db.Driver, error) {
	opened := &Driver{}
	cfg, err := s.mapConfig(ctx, opened, config)
	if err == nil {
		var impl odriver.Driver
		if impl, err = s.engine.Open(ctx, cfg); err == nil {
			opened.Driver = impl
			return opened, nil
		}
	}
	_ = opened.Close(ctx)
	return nil, err
}

// Unwrap lets db.As find the capabilities the omni driver implements, such as
// odriver.Prober and odriver.ActivityReader.
func (d *Driver) Unwrap() []any {
	return []any{d.Driver}
}

// Close closes the held session, the omni driver, and what its config acquired.
func (d *Driver) Close(context.Context) error {
	d.mu.Lock()
	session := d.session
	d.session = nil
	d.mu.Unlock()
	var err error
	if session != nil {
		err = session.Close()
	}
	if d.Driver != nil {
		err = multierr.Append(err, d.Driver.Close())
	}
	for _, closer := range d.closers {
		err = multierr.Append(err, closer())
	}
	d.closers = nil
	return err
}

// Execute runs a change script, reporting each step to the task run log.
func (d *Driver) Execute(ctx context.Context, statement string, opts db.ExecuteOptions) (int64, error) {
	executor, ok := d.Driver.(odriver.Executor)
	if !ok {
		return 0, connect.NewError(connect.CodeUnimplemented, errors.New("method Execute unimplemented"))
	}
	script, execOpts := executeOptions(statement, opts)
	logger := newExecuteLogger(opts, directiveShift(statement, script))
	defer logger.close()
	execOpts.Log = logger
	return executor.Execute(ctx, script, execOpts)
}

// QueryConn runs a script for the SQL editor.
func (d *Driver) QueryConn(ctx context.Context, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	if runOn := queryContext.Option.GetRedisRunCommandsOn(); v1pb.QueryOption_RedisRunCommandsOn_name[int32(runOn)] == "" {
		return nil, errors.Errorf("unknown RedisRunCommandOn enum %v", runOn)
	}
	results, err := d.querySession(ctx, statement, queryOptions(queryContext))
	if err != nil {
		return nil, err
	}
	return queryResults(results, queryContext.MaximumSQLResultSize), nil
}

// QueryStream runs a script and streams its results without materializing rows.
func (d *Driver) QueryStream(ctx context.Context, statement string, queryContext db.QueryContext, stream odriver.ResultStream) error {
	if runOn := queryContext.Option.GetRedisRunCommandsOn(); v1pb.QueryOption_RedisRunCommandsOn_name[int32(runOn)] == "" {
		return errors.Errorf("unknown RedisRunCommandOn enum %v", runOn)
	}
	return d.querySessionStream(ctx, statement, queryOptions(queryContext), stream)
}

// SyncInstance reads the server's version, databases and roles.
func (d *Driver) SyncInstance(ctx context.Context) (*db.InstanceMetadata, error) {
	instance, err := d.Driver.SyncInstance(ctx)
	if err != nil {
		return nil, err
	}
	return instanceMetadata(instance), nil
}

// SyncDBSchema reads the connected database's schema.
func (d *Driver) SyncDBSchema(ctx context.Context) (*metadatapb.DatabaseSchemaMetadata, error) {
	return d.SyncDatabase(ctx)
}

// openSession opens a query session.
func (d *Driver) openSession(ctx context.Context) (odriver.Session, error) {
	return d.Session(ctx)
}

// querySession runs statement on the held session, which it opens when there is
// none and drops when a query leaves it unusable.
func (d *Driver) querySession(ctx context.Context, statement string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session == nil {
		session, err := d.openSession(ctx)
		if err != nil {
			return nil, err
		}
		d.session = session
	}
	results, err := d.session.Query(ctx, statement, opts)
	usable := err == nil
	if checker, ok := d.session.(odriver.SessionChecker); ok && ctx.Err() == nil {
		usable = checker.Usable(ctx, results, err)
	}
	if !usable || ctx.Err() != nil {
		_ = d.session.Close()
		d.session = nil
	}
	return results, err
}

// usableStreamTracker forwards callbacks to stream while retaining only
// zero-row result error stubs so SessionChecker.Usable can inspect statement
// failures without buffering row data.
type usableStreamTracker struct {
	stream           odriver.ResultStream
	stubs            []*odriver.Result
	abortedMidResult bool
	endCallbackErr   error
}

func (t *usableStreamTracker) OnResultStart(header odriver.ResultHeader) error {
	err := t.stream.OnResultStart(header)
	if err != nil {
		t.abortedMidResult = true
	}
	return err
}

func (t *usableStreamTracker) OnRows(rows [][]odriver.Value) error {
	err := t.stream.OnRows(rows)
	if err != nil {
		t.abortedMidResult = true
	}
	return err
}

func (t *usableStreamTracker) OnResultEnd(end odriver.ResultEnd) error {
	t.stubs = append(t.stubs, &odriver.Result{Err: end.Err})
	err := t.stream.OnResultEnd(end)
	if err != nil {
		t.endCallbackErr = err
	}
	return err
}

// querySessionStream streams statement on the held session, opening one when
// needed and dropping it when the stream leaves it unusable.
func (d *Driver) querySessionStream(ctx context.Context, statement string, opts odriver.QueryOptions, stream odriver.ResultStream) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session == nil {
		session, err := d.openSession(ctx)
		if err != nil {
			return err
		}
		d.session = session
	}
	tracker := &usableStreamTracker{stream: stream}
	err := odriver.QueryStream(ctx, d.session, statement, opts, tracker)
	// A consumer error returned from OnResultEnd arrives after the statement
	// completed, so SessionChecker.Usable inspects only the driver's result
	// stubs rather than mistaking the consumer error for a broken session.
	driverErr := err
	if !tracker.abortedMidResult && tracker.endCallbackErr != nil && errors.Is(err, tracker.endCallbackErr) {
		driverErr = nil
	}
	usable := driverErr == nil
	if checker, ok := d.session.(odriver.SessionChecker); ok && ctx.Err() == nil {
		usable = checker.Usable(ctx, tracker.stubs, driverErr)
	}
	if !usable || ctx.Err() != nil {
		_ = d.session.Close()
		d.session = nil
	}
	return err
}

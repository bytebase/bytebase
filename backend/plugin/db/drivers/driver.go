// Package drivers is Bytebase's database drivers: one adapter over the omni
// driver contract (github.com/bytebase/omni/driver), configured per engine.
//
// An engine's file holds what Bytebase owns about it: how a data source maps
// onto the contract's Config (credentials, IAM, tunnels, TLS), and where the
// product's execute and query calls differ from the shared ones.
// Everything after the dial is the omni driver's.
package drivers

import (
	"context"
	"io"
	"sync"
	"time"

	"connectrpc.com/connect"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"go.uber.org/multierr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

var specs = map[storepb.Engine]spec{
	storepb.Engine_BIGQUERY:      bigquerySpec,
	storepb.Engine_CASSANDRA:     cassandraSpec,
	storepb.Engine_CLICKHOUSE:    clickhouseSpec,
	storepb.Engine_COCKROACHDB:   cockroachdbSpec,
	storepb.Engine_COSMOSDB:      cosmosdbSpec,
	storepb.Engine_DATABRICKS:    databricksSpec,
	storepb.Engine_DORIS:         dorisSpec,
	storepb.Engine_DYNAMODB:      dynamodbSpec,
	storepb.Engine_ELASTICSEARCH: elasticsearchSpec,
	storepb.Engine_HIVE:          hiveSpec,
	storepb.Engine_MARIADB:       mariadbSpec,
	storepb.Engine_MONGODB:       mongodbSpec,
	storepb.Engine_MSSQL:         mssqlSpec,
	storepb.Engine_MYSQL:         mysqlSpec,
	storepb.Engine_OCEANBASE:     oceanbaseSpec,
	storepb.Engine_ORACLE:        oracleSpec,
	storepb.Engine_POSTGRES:      pgSpec,
	storepb.Engine_REDIS:         redisSpec,
	storepb.Engine_REDSHIFT:      redshiftSpec,
	storepb.Engine_SNOWFLAKE:     snowflakeSpec,
	storepb.Engine_SPANNER:       spannerSpec,
	storepb.Engine_STARROCKS:     starrocksSpec,
	storepb.Engine_TIDB:          tidbSpec,
	storepb.Engine_TRINO:         trinoSpec,
}

func init() {
	for engine, s := range specs {
		db.Register(engine, func() db.Driver { return newDriver(s) })
	}
}

// spec is what one engine's driver does beyond the shared adapter.
type spec struct {
	// explainFormats are the plan formats the engine's omni driver states.
	explainFormats []string
	// config maps the connection config onto the contract's. Tunnels and dialers
	// it acquires register their closers on d.
	config func(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error)
	// open opens the engine's driver for the mapped config.
	open func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error)

	// passIsolation applies a script's -- txn-isolation directive.
	passIsolation bool
	// noRetries ignores the project's execution retry policy.
	noRetries bool

	// ephemeral runs each query on a session of its own rather than on the one
	// the driver holds.
	ephemeral bool
	// fillZeroAffectedRows shows "Affected Rows 0" for a statement that reports
	// neither rows nor a count.
	fillZeroAffectedRows bool
	// formatTimestamp writes a timestamp google.protobuf.Timestamp cannot hold;
	// nil leaves it to the API's timestamp.
	formatTimestamp func(t time.Time, withTZ bool) string

	// A nil hook takes the adapter's behavior.
	query func(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error)
	ping  func(ctx context.Context, d *Driver) error
	dump  func(ctx context.Context, d *Driver, out io.Writer, metadata *metadatapb.DatabaseSchemaMetadata) error
}

// opener adapts an engine's Open to spec.open.
func opener[D odriver.Driver](open func(context.Context, odriver.Config) (D, error)) func(context.Context, odriver.Config, db.ConnectionConfig) (odriver.Driver, error) {
	return func(ctx context.Context, cfg odriver.Config, _ db.ConnectionConfig) (odriver.Driver, error) {
		return open(ctx, cfg)
	}
}

// Driver is Bytebase's driver for every engine, over the engine's omni driver.
type Driver struct {
	odriver.Driver
	spec    spec
	config  db.ConnectionConfig
	closers []func() error

	// session is the held query session, opened by the first query. mu
	// serializes the queries on it.
	mu      sync.Mutex
	session odriver.Session
}

func newDriver(s spec) *Driver {
	return &Driver{spec: s}
}

// Open opens the engine's driver for the connection.
func (d *Driver) Open(ctx context.Context, _ storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
	opened := &Driver{spec: d.spec, config: config}
	cfg, err := d.spec.config(ctx, opened, config)
	if err == nil {
		var impl odriver.Driver
		if impl, err = d.spec.open(ctx, cfg, config); err == nil {
			opened.Driver = impl
			return opened, nil
		}
	}
	_ = opened.Close(ctx)
	return nil, err
}

// Unwrap lists the capabilities db.As finds: the session reader the engine's
// activity makes, then whatever the omni driver implements itself (db.Prober,
// db.RowEstimator, db.ColumnExtraLookup, a private-link owner).
func (d *Driver) Unwrap() []any {
	if reader, ok := d.Driver.(odriver.ActivityReader); ok {
		return []any{taskRunSessionReader{reader}, d.Driver}
	}
	return []any{d.Driver}
}

// ExplainFormats lists the plan formats an explain request may ask for; none
// means the engine is refused one.
func (d *Driver) ExplainFormats() []string {
	return d.spec.explainFormats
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

// Ping reaches the server.
func (d *Driver) Ping(ctx context.Context) error {
	if d.spec.ping != nil {
		return d.spec.ping(ctx, d)
	}
	return d.Driver.Ping(ctx)
}

// Execute runs a change script, reporting each step to the task run log.
func (d *Driver) Execute(ctx context.Context, statement string, opts db.ExecuteOptions) (int64, error) {
	executor, ok := d.Driver.(odriver.Executor)
	if !ok {
		return 0, connect.NewError(connect.CodeUnimplemented, errors.New("method Execute unimplemented"))
	}
	script, execOpts := d.spec.executeOptions(statement, opts)
	return executor.Execute(ctx, script, execOpts)
}

// QueryConn runs a script for the SQL editor.
func (d *Driver) QueryConn(ctx context.Context, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	if d.spec.query != nil {
		return d.spec.query(ctx, d, statement, queryContext)
	}
	results, err := d.querySession(ctx, statement, queryOptions(queryContext))
	if err != nil {
		return nil, err
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}

// SyncInstance reads the server's version, databases and roles.
func (d *Driver) SyncInstance(ctx context.Context) (*db.InstanceMetadata, error) {
	syncer, ok := d.Driver.(odriver.Syncer)
	if !ok {
		return nil, errors.Errorf("driver %T does not implement omni/driver.Syncer", d.Driver)
	}
	instance, err := syncer.SyncInstance(ctx)
	if err != nil {
		return nil, err
	}
	return instanceMetadata(instance), nil
}

// SyncDBSchema reads the connected database's schema.
func (d *Driver) SyncDBSchema(ctx context.Context) (*metadatapb.DatabaseSchemaMetadata, error) {
	syncer, ok := d.Driver.(odriver.Syncer)
	if !ok {
		return nil, errors.Errorf("driver %T does not implement omni/driver.Syncer", d.Driver)
	}
	return syncer.SyncDatabase(ctx)
}

// Dump writes the database's schema DDL, nothing for an engine whose omni driver
// renders none.
func (d *Driver) Dump(ctx context.Context, out io.Writer, metadata *metadatapb.DatabaseSchemaMetadata) error {
	if d.spec.dump != nil {
		return d.spec.dump(ctx, d, out, metadata)
	}
	if dumper, ok := d.Driver.(odriver.Dumper); ok {
		return dumper.Dump(ctx, out, metadata)
	}
	return nil
}

// openSession opens a query session.
func (d *Driver) openSession(ctx context.Context) (odriver.Session, error) {
	querier, ok := d.Driver.(odriver.Querier)
	if !ok {
		return nil, errors.Errorf("driver %T does not implement omni/driver.Querier", d.Driver)
	}
	return querier.Session(ctx)
}

// querySession runs statement on the held session, which it opens when there is
// none and drops when a query leaves it unusable.
func (d *Driver) querySession(ctx context.Context, statement string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	if d.spec.ephemeral {
		session, err := d.openSession(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = session.Close() }()
		return session.Query(ctx, statement, opts)
	}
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

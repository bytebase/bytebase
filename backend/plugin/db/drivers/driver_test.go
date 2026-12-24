package drivers

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	omnianalysis "github.com/bytebase/omni/analysis"
	dorisdriver "github.com/bytebase/omni/doris/driver"
	odriver "github.com/bytebase/omni/driver"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	mariadbdriver "github.com/bytebase/omni/mariadb/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	mysqldriver "github.com/bytebase/omni/mysql/driver"
	oceanbasedriver "github.com/bytebase/omni/oceanbase/driver"
	starrocksdriver "github.com/bytebase/omni/starrocks/driver"
	tidbdriver "github.com/bytebase/omni/tidb/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestOpenRoutesToTheEngineDriver(t *testing.T) {
	ctx := context.Background()
	for engine, want := range map[storepb.Engine]odriver.Driver{
		storepb.Engine_MYSQL:     (*mysqldriver.Driver)(nil),
		storepb.Engine_MARIADB:   (*mariadbdriver.Driver)(nil),
		storepb.Engine_OCEANBASE: (*oceanbasedriver.Driver)(nil),
		storepb.Engine_TIDB:      (*tidbdriver.Driver)(nil),
		storepb.Engine_DORIS:     (*dorisdriver.Driver)(nil),
		storepb.Engine_STARROCKS: (*starrocksdriver.Driver)(nil),
	} {
		config := testConnection()
		config.DataSource.ExtraConnectionParameters = nil
		opened, err := Open(ctx, engine, config)
		require.NoError(t, err)
		require.IsType(t, want, opened.(*Driver).Driver)
		require.NoError(t, opened.Close(ctx))
	}
}

func TestOpenClosesWhatConfigAcquired(t *testing.T) {
	ctx := context.Background()
	closed := 0
	var opened *fakeDriver
	var openErr error
	s := spec{
		engine: odriver.NewEngine[odriver.NoOptions](func(context.Context, odriver.Config) (*fakeDriver, error) {
			return opened, openErr
		}, nil),
		config: []step{func(o *opening) error {
			o.d.closers = append(o.d.closers, func() error { closed++; return nil })
			return nil
		}},
	}
	openErr = errors.New("open failed")
	_, err := openSpec(ctx, s, db.ConnectionConfig{})
	require.EqualError(t, err, "open failed")
	require.Equal(t, 1, closed)

	opened, openErr = &fakeDriver{}, nil
	session := &fakeSession{}
	d, err := openSpec(ctx, s, db.ConnectionConfig{})
	require.NoError(t, err)
	d.(*Driver).session = session
	require.NoError(t, d.Close(ctx))
	require.True(t, session.closed)
	require.True(t, opened.closed)
	require.Equal(t, 2, closed)
}

type capableDriver struct{ fakeDriver }

func (*capableDriver) CountAffectedRows(context.Context, string) (int64, error) { return 3, nil }
func (*capableDriver) Probe(context.Context, string, odriver.ProbeOptions) (*odriver.Result, error) {
	return &odriver.Result{}, nil
}
func (*capableDriver) OwnsPrivateDatabaseLink(context.Context) (bool, error) { return true, nil }
func (*capableDriver) Activity(context.Context, string) (*odriver.Activity, error) {
	return &odriver.Activity{}, nil
}

func TestDriverCapabilities(t *testing.T) {
	ctx := context.Background()
	plain := fakeOmni(&fakeDriver{})
	_, ok := db.As[odriver.Prober](plain)
	require.False(t, ok)
	_, ok = db.As[odriver.ActivityReader](plain)
	require.False(t, ok)
	_, err := fakeOmni(struct{ odriver.Driver }{}).Execute(ctx, "SELECT 1", db.ExecuteOptions{})
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))

	capable := fakeOmni(&capableDriver{})
	prober, ok := db.As[odriver.Prober](capable)
	require.True(t, ok)
	// The advisor asks the probe it holds for the driver's other capabilities.
	_, ok = db.As[odriver.RowEstimator](prober)
	require.True(t, ok)
	_, ok = db.As[odriver.PrivateDatabaseLinkOwner](capable)
	require.True(t, ok)

	_, ok = db.As[odriver.ActivityReader](capable)
	require.True(t, ok)
}

// checkedSession survives the errors usable accepts.
type checkedSession struct {
	fakeSession
	usable func(err error) bool
}

func (s *checkedSession) Usable(_ context.Context, _ []*odriver.Result, err error) bool {
	return s.usable(err)
}

func TestQuerySession(t *testing.T) {
	ctx := context.Background()
	failed := errors.New("failed")

	t.Run("one session serves serialized queries", func(t *testing.T) {
		var running, overlapped atomic.Int32
		session := &fakeSession{queryFn: func(context.Context, string) ([]*odriver.Result, error) {
			if running.Add(1) > 1 {
				overlapped.Add(1)
			}
			time.Sleep(time.Millisecond)
			running.Add(-1)
			return nil, nil
		}}
		fake := &fakeDriver{sessions: []*fakeSession{session}}
		d := fakeOmni(fake)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() { _, _ = d.QueryConn(ctx, "SELECT 1", db.QueryContext{}) })
		}
		wg.Wait()
		require.Equal(t, 1, fake.opened)
		require.Zero(t, overlapped.Load())
		require.False(t, session.closed)
	})

	t.Run("a failed query drops the session and answers no results", func(t *testing.T) {
		session := &fakeSession{queryFn: func(context.Context, string) ([]*odriver.Result, error) {
			return []*odriver.Result{{Statement: "SELECT 1"}}, failed
		}}
		fake := &fakeDriver{sessions: []*fakeSession{session}}
		d := fakeOmni(fake)
		results, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.ErrorIs(t, err, failed)
		require.Nil(t, results)
		require.True(t, session.closed)
		_, err = d.QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.Equal(t, 2, fake.opened)
	})

	t.Run("a session that can tell decides", func(t *testing.T) {
		session := &checkedSession{usable: func(err error) bool { return err != nil }}
		session.queryFn = func(context.Context, string) ([]*odriver.Result, error) { return nil, failed }
		d := fakeOmni(&fakeDriver{})
		d.session = session
		_, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.ErrorIs(t, err, failed)
		require.Same(t, session, d.session)
		session.queryFn = nil
		_, err = d.QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.True(t, session.closed)
		require.Nil(t, d.session)
	})

	t.Run("a context that ended drops the session", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		session := &checkedSession{usable: func(error) bool { return true }}
		d := fakeOmni(&fakeDriver{})
		d.session = session
		_, err := d.QueryConn(canceled, "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.True(t, session.closed)
		require.Nil(t, d.session)
	})

	t.Run("an open failure is the call's", func(t *testing.T) {
		_, err := fakeOmni(&fakeDriver{sessionErr: failed}).QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.ErrorIs(t, err, failed)
	})
}

type syncingDriver struct{ fakeDriver }

func (*syncingDriver) SyncInstance(context.Context) (*odriver.Instance, error) {
	limit, until, attribute := int32(10), "2030-01-01", "SUPERUSER"
	return &odriver.Instance{
		Version:                    "8.0.0",
		LowerCaseTableNames:        1,
		CaseSensitiveDatabaseNames: true,
		Databases:                  []*metadatapb.DatabaseSchemaMetadata{{Name: "app"}},
		Roles:                      []*odriver.Role{{Name: "admin", ConnectionLimit: &limit, ValidUntil: &until, Attribute: &attribute}},
	}, nil
}

func (*syncingDriver) SyncDatabase(context.Context) (*metadatapb.DatabaseSchemaMetadata, error) {
	return nil, odriver.ErrNotFound
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	d := fakeOmni(&syncingDriver{})
	instance, err := d.SyncInstance(ctx)
	require.NoError(t, err)
	require.Equal(t, "8.0.0", instance.Version)
	require.Equal(t, "app", instance.Databases[0].Name)
	require.Equal(t, int32(1), instance.Metadata.GetMysqlLowerCaseTableNames())
	require.True(t, instance.Metadata.GetCaseSensitiveDatabaseNames())
	role := instance.Metadata.GetRoles()[0]
	require.Equal(t, "admin", role.GetName())
	require.Equal(t, int32(10), role.GetConnectionLimit())
	require.Equal(t, "2030-01-01", role.GetValidUntil())
	require.Equal(t, "SUPERUSER", role.GetAttribute())

	_, err = d.SyncDBSchema(ctx)
	require.ErrorIs(t, err, odriver.ErrNotFound)
	// A driver that renders no DDL dumps nothing.
	require.NoError(t, d.Dump(ctx, nil, nil))
}

// TestExplainFormats pins which engines are refused an explain request
// outright. An explain request skips the read-only validation an ordinary query
// gets, on the understanding that the driver turns the statement into a plan, so
// an engine whose driver would run the statement as written has to report no
// format at all.
func TestExplainFormats(t *testing.T) {
	formats := func(engine storepb.Engine) []omnianalysis.ExplainFormat {
		e, ok := Capability[odriver.Engine](engine)
		require.True(t, ok, engine)
		return e.ExplainFormats()
	}
	for _, engine := range []storepb.Engine{
		storepb.Engine_REDIS,
		storepb.Engine_DYNAMODB,
		storepb.Engine_CASSANDRA,
	} {
		require.Emptyf(t, formats(engine), "%v", engine)
	}
	// Elasticsearch has one plan and it is its profile, which it states only
	// for a search it ran: explaining there runs the search, and the driver
	// refuses to profile anything that is not one.
	require.Equal(t, []omnianalysis.ExplainFormat{omnianalysis.ExplainFormatJSON}, formats(storepb.Engine_ELASTICSEARCH))
	// Databricks plans a statement through its own SQL, so it takes the text
	// plan every engine without a reader of its own reports.
	require.Equal(t, []omnianalysis.ExplainFormat{omnianalysis.ExplainFormatText}, formats(storepb.Engine_DATABRICKS))
}

// TestElasticsearchReadsFieldMappings pins that an opened Elasticsearch
// driver offers the field mapping reader data masking asks for through db.As.
func TestElasticsearchReadsFieldMappings(t *testing.T) {
	driver, err := Open(context.Background(), storepb.Engine_ELASTICSEARCH, db.ConnectionConfig{DataSource: &storepb.DataSource{Host: "localhost", Port: "9200"}})
	require.NoError(t, err)
	defer func() { _ = driver.Close(context.Background()) }()
	_, ok := db.As[interface {
		FieldMappings(ctx context.Context, tables []string) (esanalysis.Mappings, error)
	}](driver)
	require.True(t, ok)
}

func TestQueryReportsAFailedStatementOnItsResult(t *testing.T) {
	for engine, queryContext := range map[storepb.Engine]db.QueryContext{
		storepb.Engine_COSMOSDB:      {Container: "cities"},
		storepb.Engine_ELASTICSEARCH: {},
	} {
		session := &fakeSession{results: []*odriver.Result{
			{Statement: "first", Columns: []odriver.Column{{Name: "result"}}, Rows: [][]odriver.Value{{{Kind: odriver.String, String: "ok"}}}},
			{Statement: "second", Err: errors.New("not found")},
		}}
		results, err := fakeOmni(&fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "SELECT * FROM c", queryContext)
		require.NoError(t, err, engine)
		require.Len(t, results, 2, engine)
		require.Empty(t, results[0].Error, engine)
		require.Equal(t, int64(1), results[0].RowsCount, engine)
		require.Equal(t, "second", results[1].Statement, engine)
		require.Equal(t, "not found", results[1].Error, engine)
	}
}

func TestRedisRunCommandsOn(t *testing.T) {
	query := func(session *fakeSession, runOn v1pb.QueryOption_RedisRunCommandsOn) error {
		_, err := fakeOmni(&fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: runOn},
		})
		return err
	}
	for runOn, allNodes := range map[v1pb.QueryOption_RedisRunCommandsOn]bool{
		v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED: false,
		v1pb.QueryOption_SINGLE_NODE:                       false,
		v1pb.QueryOption_ALL_NODES:                         true,
	} {
		session := &fakeSession{}
		require.NoError(t, query(session, runOn))
		require.Equal(t, allNodes, session.opts.AllNodes)
	}

	require.ErrorContains(t, query(&fakeSession{}, 99), "unknown RedisRunCommandOn enum")
}

type recordingResultStream struct {
	headers []odriver.ResultHeader
	rows    [][][]odriver.Value
	ends    []odriver.ResultEnd
}

func (s *recordingResultStream) OnResultStart(header odriver.ResultHeader) error {
	s.headers = append(s.headers, header)
	s.rows = append(s.rows, nil)
	return nil
}

func (s *recordingResultStream) OnRows(rows [][]odriver.Value) error {
	cur := len(s.rows) - 1
	for _, r := range rows {
		cp := make([]odriver.Value, len(r))
		copy(cp, r)
		s.rows[cur] = append(s.rows[cur], cp)
	}
	return nil
}

func (s *recordingResultStream) OnResultEnd(end odriver.ResultEnd) error {
	s.ends = append(s.ends, end)
	return nil
}

type fakeStreamSession struct {
	fakeSession
	streamFn func(ctx context.Context, script string, opts odriver.QueryOptions, stream odriver.ResultStream) error
	usableFn func(ctx context.Context, results []*odriver.Result, err error) bool
}

type plainStreamSession struct {
	fakeSession
	streamFn func(ctx context.Context, script string, opts odriver.QueryOptions, stream odriver.ResultStream) error
}

func (s *plainStreamSession) QueryStream(ctx context.Context, script string, opts odriver.QueryOptions, stream odriver.ResultStream) error {
	return s.streamFn(ctx, script, opts, stream)
}

type callbackErrStream struct {
	rowsErr error
	endErr  error
}

func (*callbackErrStream) OnResultStart(odriver.ResultHeader) error { return nil }
func (s *callbackErrStream) OnRows([][]odriver.Value) error         { return s.rowsErr }
func (s *callbackErrStream) OnResultEnd(odriver.ResultEnd) error    { return s.endErr }

func (s *fakeStreamSession) QueryStream(ctx context.Context, script string, opts odriver.QueryOptions, stream odriver.ResultStream) error {
	s.statements = append(s.statements, script)
	s.opts = opts
	if s.streamFn != nil {
		return s.streamFn(ctx, script, opts, stream)
	}
	return nil
}

func (s *fakeStreamSession) Usable(ctx context.Context, results []*odriver.Result, err error) bool {
	if s.usableFn != nil {
		return s.usableFn(ctx, results, err)
	}
	return err == nil
}

func TestQueryStream(t *testing.T) {
	ctx := context.Background()
	failed := errors.New("stream failed")

	t.Run("reuses StreamSession and streams batches", func(t *testing.T) {
		session := &fakeStreamSession{
			streamFn: func(_ context.Context, script string, _ odriver.QueryOptions, stream odriver.ResultStream) error {
				if err := stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      script,
					Columns:        []odriver.Column{{Name: "n"}},
				}); err != nil {
					return err
				}
				if err := stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}, {{Kind: odriver.Int64, Int64: 2}}}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}
		d := fakeOmni(&fakeDriver{})
		d.session = session

		rec := &recordingResultStream{}
		require.NoError(t, d.QueryStream(ctx, "SELECT 1", db.QueryContext{Limit: 10}, rec))
		require.Same(t, session, d.session)
		require.False(t, session.closed)
		require.Len(t, rec.headers, 1)
		require.Equal(t, "SELECT 1", rec.headers[0].Statement)
		require.Len(t, rec.rows[0], 2)
		require.Equal(t, int64(2), rec.rows[0][1][0].Int64)
		require.Equal(t, 10, session.opts.Limit)
	})

	t.Run("SessionChecker sees zero-row stubs with End.Err and evicts broken session", func(t *testing.T) {
		stmtErr := errors.New("broken statement")
		var gotStubs []*odriver.Result
		session := &fakeStreamSession{
			streamFn: func(_ context.Context, script string, _ odriver.QueryOptions, stream odriver.ResultStream) error {
				if err := stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: script, Columns: []odriver.Column{{Name: "c"}}}); err != nil {
					return err
				}
				if err := stream.OnRows([][]odriver.Value{{{Kind: odriver.String, String: "row"}}}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{Err: stmtErr})
			},
			usableFn: func(_ context.Context, results []*odriver.Result, _ error) bool {
				gotStubs = results
				return false
			},
		}
		d := fakeOmni(&fakeDriver{})
		d.session = session

		rec := &recordingResultStream{}
		require.NoError(t, d.QueryStream(ctx, "SELECT c FROM t", db.QueryContext{}, rec))
		require.Len(t, gotStubs, 1)
		require.ErrorIs(t, gotStubs[0].Err, stmtErr)
		require.Nil(t, gotStubs[0].Rows, "tracker must not retain streamed rows")
		require.True(t, session.closed)
		require.Nil(t, d.session)
	})

	t.Run("falls back over plain Session", func(t *testing.T) {
		session := &fakeSession{
			results: []*odriver.Result{{
				Statement: "SELECT 'ok'",
				Columns:   []odriver.Column{{Name: "v"}},
				Rows:      [][]odriver.Value{{{Kind: odriver.String, String: "ok"}}},
			}},
		}
		fake := &fakeDriver{sessions: []*fakeSession{session}}
		d := fakeOmni(fake)
		rec := &recordingResultStream{}
		require.NoError(t, d.QueryStream(ctx, "SELECT 'ok'", db.QueryContext{}, rec))
		require.Equal(t, 1, fake.opened)
		require.Same(t, session, d.session)
		require.Len(t, rec.headers, 1)
		require.Equal(t, "ok", rec.rows[0][0][0].String)
	})

	t.Run("validates RedisRunCommandsOn enum", func(t *testing.T) {
		d := fakeOmni(&fakeDriver{})
		err := d.QueryStream(ctx, "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: 99},
		}, &recordingResultStream{})
		require.ErrorContains(t, err, "unknown RedisRunCommandOn enum")
	})

	t.Run("OnResultEnd callback error preserves healthy session and passes nil driverErr to SessionChecker", func(t *testing.T) {
		stmtErr := errors.New("division by zero")
		cbErr := errors.New("consumer aborted on statement error")
		var gotDriverErr error
		var gotStubs []*odriver.Result

		// SessionChecker sees driverErr==nil and stubs with end.Err, keeping the session alive.
		checked := &fakeStreamSession{
			streamFn: func(_ context.Context, script string, _ odriver.QueryOptions, stream odriver.ResultStream) error {
				if err := stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: script}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{Err: stmtErr})
			},
			usableFn: func(_ context.Context, results []*odriver.Result, err error) bool {
				gotStubs = results
				gotDriverErr = err
				return err == nil
			},
		}
		d := fakeOmni(&fakeDriver{})
		d.session = checked
		endAbortStream := &callbackErrStream{endErr: cbErr}
		err := d.QueryStream(ctx, "SELECT 1/0", db.QueryContext{}, endAbortStream)
		require.ErrorIs(t, err, cbErr)
		require.NoError(t, gotDriverErr)
		require.Len(t, gotStubs, 1)
		require.ErrorIs(t, gotStubs[0].Err, stmtErr)
		require.False(t, checked.closed)
		require.Same(t, checked, d.session)

		// Plain StreamSession without SessionChecker also stays usable on an OnResultEnd callback error.
		plain := &plainStreamSession{
			streamFn: checked.streamFn,
		}
		d.session = plain
		err = d.QueryStream(ctx, "SELECT 1/0", db.QueryContext{}, endAbortStream)
		require.ErrorIs(t, err, cbErr)
		require.False(t, plain.closed)
		require.Same(t, plain, d.session)

		// Mid-result OnRows callback error must still evict the session since row draining stopped early.
		rowAbortErr := errors.New("row sink failed")
		midSession := &plainStreamSession{
			streamFn: func(_ context.Context, script string, _ odriver.QueryOptions, stream odriver.ResultStream) error {
				if err := stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: script, Columns: []odriver.Column{{Name: "n"}}}); err != nil {
					return err
				}
				return stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}})
			},
		}
		d.session = midSession
		err = d.QueryStream(ctx, "SELECT 1", db.QueryContext{}, &callbackErrStream{rowsErr: rowAbortErr})
		require.ErrorIs(t, err, rowAbortErr)
		require.True(t, midSession.closed)
		require.Nil(t, d.session)
	})

	t.Run("drops session on stream error or canceled context", func(t *testing.T) {
		session := &fakeStreamSession{
			streamFn: func(context.Context, string, odriver.QueryOptions, odriver.ResultStream) error {
				return failed
			},
		}
		d := fakeOmni(&fakeDriver{})
		d.session = session
		err := d.QueryStream(ctx, "SELECT 1", db.QueryContext{}, &recordingResultStream{})
		require.ErrorIs(t, err, failed)
		require.True(t, session.closed)
		require.Nil(t, d.session)

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		session2 := &fakeStreamSession{usableFn: func(context.Context, []*odriver.Result, error) bool { return true }}
		d.session = session2
		require.NoError(t, d.QueryStream(canceled, "SELECT 1", db.QueryContext{}, &recordingResultStream{}))
		require.True(t, session2.closed)
		require.Nil(t, d.session)
	})
}

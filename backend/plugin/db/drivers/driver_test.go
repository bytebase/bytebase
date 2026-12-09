package drivers

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	dorisdriver "github.com/bytebase/omni/doris/driver"
	odriver "github.com/bytebase/omni/driver"
	mariadbdriver "github.com/bytebase/omni/mariadb/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	mysqldriver "github.com/bytebase/omni/mysql/driver"
	oceanbasedriver "github.com/bytebase/omni/oceanbase/driver"
	starrocksdriver "github.com/bytebase/omni/starrocks/driver"
	tidbdriver "github.com/bytebase/omni/tidb/driver"
	"github.com/stretchr/testify/require"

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
		opened, err := newDriver(specs[engine]).Open(ctx, engine, config)
		require.NoError(t, err)
		require.IsType(t, want, opened.(*Driver).Driver)
		require.NoError(t, opened.Close(ctx))
	}
}

func TestOpenClosesWhatConfigAcquired(t *testing.T) {
	ctx := context.Background()
	closed := 0
	s := spec{
		config: []step{func(o *opening) error {
			o.d.closers = append(o.d.closers, func() error { closed++; return nil })
			return nil
		}},
		open: func(context.Context, odriver.Engine, odriver.Config, db.ConnectionConfig) (odriver.Driver, error) {
			return nil, errors.New("open failed")
		},
	}
	_, err := newDriver(s).Open(ctx, storepb.Engine_POSTGRES, db.ConnectionConfig{})
	require.EqualError(t, err, "open failed")
	require.Equal(t, 1, closed)

	fake, session := &fakeDriver{}, &fakeSession{}
	s.open = func(context.Context, odriver.Engine, odriver.Config, db.ConnectionConfig) (odriver.Driver, error) {
		return fake, nil
	}
	opened, err := newDriver(s).Open(ctx, storepb.Engine_POSTGRES, db.ConnectionConfig{})
	require.NoError(t, err)
	opened.(*Driver).session = session
	require.NoError(t, opened.Close(ctx))
	require.True(t, session.closed)
	require.True(t, fake.closed)
	require.Equal(t, 2, closed)
}

type capableDriver struct{ fakeDriver }

func (*capableDriver) CountAffectedRows(context.Context, string) (int64, error) { return 3, nil }
func (*capableDriver) Probe(context.Context, string, odriver.ProbeOptions) (*odriver.Result, error) {
	return &odriver.Result{}, nil
}
func (*capableDriver) OwnsPrivateDatabaseLink(context.Context) (bool, error) { return true, nil }
func (*capableDriver) Activity(context.Context, string) (*odriver.Activity, error) {
	started := time.Date(2026, 3, 4, 5, 0, 0, 0, time.UTC)
	state := "active"
	return &odriver.Activity{
		Session:          &odriver.BackendSession{PID: "100", BlockedByPIDs: []string{"50"}, State: &state, BackendStart: &started},
		BlockingSessions: []*odriver.BackendSession{{PID: "50"}},
	}, nil
}

func TestDriverCapabilities(t *testing.T) {
	ctx := context.Background()
	plain := fakeOmni(spec{}, &fakeDriver{})
	_, ok := db.As[db.Prober](plain)
	require.False(t, ok)
	_, ok = db.As[db.TaskRunSessionReader](plain)
	require.False(t, ok)
	_, err := fakeOmni(spec{}, struct{ odriver.Driver }{}).Execute(ctx, "SELECT 1", db.ExecuteOptions{})
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))

	capable := fakeOmni(spec{}, &capableDriver{})
	prober, ok := db.As[db.Prober](capable)
	require.True(t, ok)
	// The advisor asks the probe it holds for the driver's other capabilities.
	_, ok = db.As[db.RowEstimator](prober)
	require.True(t, ok)
	_, ok = db.As[odriver.PrivateDatabaseLinkOwner](capable)
	require.True(t, ok)

	reader, ok := db.As[db.TaskRunSessionReader](capable)
	require.True(t, ok)
	activity, err := reader.TaskRunSession(ctx, "bytebase-taskrun-42")
	require.NoError(t, err)
	session := activity.GetPostgres().GetSession()
	require.Equal(t, "100", session.GetPid())
	require.Equal(t, []string{"50"}, session.GetBlockedByPids())
	require.Equal(t, "active", session.GetState())
	require.Equal(t, int64(1772600400), session.GetBackendStart().GetSeconds())
	require.Nil(t, session.GetQueryStart())
	require.Empty(t, activity.GetPostgres().GetBlockedSessions())
	require.Equal(t, "50", activity.GetPostgres().GetBlockingSessions()[0].GetPid())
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
		d := fakeOmni(spec{}, fake)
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
		d := fakeOmni(spec{}, fake)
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
		d := fakeOmni(spec{}, &fakeDriver{})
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
		d := fakeOmni(spec{}, &fakeDriver{})
		d.session = session
		_, err := d.QueryConn(canceled, "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.True(t, session.closed)
		require.Nil(t, d.session)
	})

	t.Run("an ephemeral session serves one query", func(t *testing.T) {
		session := &fakeSession{}
		d := fakeOmni(spec{ephemeral: true}, &fakeDriver{sessions: []*fakeSession{session}})
		_, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.True(t, session.closed)
		require.Nil(t, d.session)
	})

	t.Run("an open failure is the call's", func(t *testing.T) {
		_, err := fakeOmni(spec{}, &fakeDriver{sessionErr: failed}).QueryConn(ctx, "SELECT 1", db.QueryContext{})
		require.ErrorIs(t, err, failed)
	})

	// A statement of these engines may change its session's state, so what one
	// query sets must not reach the next.
	for engine, s := range specs {
		require.Equal(t, engine == storepb.Engine_HIVE || engine == storepb.Engine_REDIS, s.ephemeral, engine)
	}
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
	d := fakeOmni(spec{}, &syncingDriver{})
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
	for _, engine := range []storepb.Engine{
		storepb.Engine_REDIS,
		storepb.Engine_DYNAMODB,
		storepb.Engine_CASSANDRA,
	} {
		require.Emptyf(t, ExplainFormats(engine), "%v", engine)
	}
	// Elasticsearch has one plan and it is its profile, which it states only
	// for a search it ran: explaining there runs the search, and the driver
	// refuses to profile anything that is not one.
	require.Equal(t, []v1pb.QueryOption_ExplainFormat{v1pb.QueryOption_JSON}, ExplainFormats(storepb.Engine_ELASTICSEARCH))
	// Databricks plans a statement through its own SQL, so it takes the text
	// plan every engine without a reader of its own reports.
	require.Equal(t, []v1pb.QueryOption_ExplainFormat{v1pb.QueryOption_TEXT}, ExplainFormats(storepb.Engine_DATABRICKS))
}

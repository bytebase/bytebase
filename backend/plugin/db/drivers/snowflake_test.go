package drivers

import (
	"context"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	snowflakedriver "github.com/bytebase/omni/snowflake/driver"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

func TestSnowflakeConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config db.ConnectionConfig
		want   odriver.Config
	}{
		{
			name: "account host and password login",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:     "nb47110.ap-southeast-1",
					Port:     "443",
					Username: "bytebase",
				},
				Password: "pwd",
			},
			want: odriver.Config{
				Host:     "nb47110.ap-southeast-1",
				Port:     "443",
				User:     "bytebase",
				Password: "pwd",
			},
		},
		{
			name: "account@proxy host with database",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:     "nb47110.ap-southeast-1@10.0.0.1",
					Port:     "4182",
					Username: "bytebase",
				},
				Password: "pwd",
				ConnectionContext: db.ConnectionContext{
					DatabaseName: "SAMPLE_DB",
				},
			},
			want: odriver.Config{
				Host:     "nb47110.ap-southeast-1@10.0.0.1",
				Port:     "4182",
				Database: "SAMPLE_DB",
				User:     "bytebase",
				Password: "pwd",
			},
		},
		{
			name: "unencrypted private key in Params without passphrase",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:                     "nb47110.ap-southeast-1",
					Username:                 "bytebase",
					AuthenticationPrivateKey: "-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
				},
				ConnectionContext: db.ConnectionContext{
					DatabaseName: "SAMPLE_DB",
				},
			},
			want: odriver.Config{
				Host:     "nb47110.ap-southeast-1",
				Database: "SAMPLE_DB",
				User:     "bytebase",
				Params: map[string]string{
					snowflakedriver.ParamPrivateKey: "-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
				},
			},
		},
		{
			name: "encrypted private key in Params with passphrase",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:                               "nb47110.ap-southeast-1",
					Username:                           "bytebase",
					AuthenticationPrivateKey:           "-----BEGIN ENCRYPTED PRIVATE KEY-----\n...\n-----END ENCRYPTED PRIVATE KEY-----",
					AuthenticationPrivateKeyPassphrase: "secret",
				},
			},
			want: odriver.Config{
				Host: "nb47110.ap-southeast-1",
				User: "bytebase",
				Params: map[string]string{
					snowflakedriver.ParamPrivateKey:           "-----BEGIN ENCRYPTED PRIVATE KEY-----\n...\n-----END ENCRYPTED PRIVATE KEY-----",
					snowflakedriver.ParamPrivateKeyPassphrase: "secret",
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, snowflakeConfig(tc.config))
		})
	}
}

type fakeSnowflakeSession struct {
	gotScript string
	gotOpts   odriver.QueryOptions
	results   []*odriver.Result
	err       error
	closed    bool
}

func (s *fakeSnowflakeSession) Query(_ context.Context, script string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	s.gotScript = script
	s.gotOpts = opts
	return s.results, s.err
}

func (s *fakeSnowflakeSession) Close() error {
	s.closed = true
	return nil
}

type fakeSnowflakeImpl struct {
	sessions     []*fakeSnowflakeSession
	sessionCalls int
	closed       bool

	executeScript string
	executeOpts   odriver.ExecuteOptions
	executeFn     func(script string, opts odriver.ExecuteOptions) (int64, error)
}

func (*fakeSnowflakeImpl) Ping(context.Context) error { return nil }

func (f *fakeSnowflakeImpl) Close() error {
	f.closed = true
	return nil
}

func (f *fakeSnowflakeImpl) Session(context.Context) (odriver.Session, error) {
	idx := f.sessionCalls
	f.sessionCalls++
	if idx < len(f.sessions) {
		return f.sessions[idx], nil
	}
	return &fakeSnowflakeSession{}, nil
}

func (f *fakeSnowflakeImpl) Execute(_ context.Context, script string, opts odriver.ExecuteOptions) (int64, error) {
	f.executeScript = script
	f.executeOpts = opts
	if f.executeFn != nil {
		return f.executeFn(script, opts)
	}
	return 0, nil
}

func newFakeSnowflakeDriver(impl *fakeSnowflakeImpl, databaseName string) *Driver {
	return &Driver{
		spec: snowflakeSpec,
		OmniAdapter: util.OmniAdapter{
			Driver:               impl,
			WithInstanceMetadata: true,
			NotFoundResource:     "database",
			DatabaseName:         databaseName,
		},
	}
}

func newFakeSnowflakeSessionDriver(session odriver.Session) *Driver {
	d := newDriver(snowflakeSpec)
	d.SetSession(session)
	return d
}

func TestSnowflakeQueryConnLazySessionAndExplainOptions(t *testing.T) {
	s1 := &fakeSnowflakeSession{
		results: []*odriver.Result{
			{
				Statement: `EXPLAIN USING JSON SELECT 1`,
				Columns:   []odriver.Column{{Name: "plan", TypeName: "TEXT"}},
				Rows:      [][]odriver.Value{{{Kind: odriver.String, String: `{"GlobalStats":{}}`}}},
				// snowflake/analysis.DescribeExplain returns lowercase "json".
				Plan: &odriver.Plan{Format: "json", Executed: false},
			},
		},
	}
	impl := &fakeSnowflakeImpl{sessions: []*fakeSnowflakeSession{s1}}
	d := newFakeSnowflakeDriver(impl, "SAMPLE_DB")
	require.Equal(t, 0, impl.sessionCalls, "session must not be opened before first QueryConn")

	gotExplain, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{
		Schema:               "ANALYTICS",
		Limit:                100,
		Explain:              true,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
		MaskingEnabled:       true,
		MaximumSQLResultSize: 1 << 20,
	})
	require.NoError(t, err)
	require.Equal(t, 1, impl.sessionCalls)
	require.Equal(t, odriver.QueryOptions{
		Schema:         "ANALYTICS",
		Limit:          100,
		Explain:        true,
		ExplainFormat:  "JSON",
		MaskingEnabled: true,
		MaxResultBytes: 1 << 20,
	}, s1.gotOpts)
	require.Len(t, gotExplain, 1)
	require.Equal(t, &v1pb.QueryResult_QueryPlan{Format: v1pb.QueryOption_JSON}, gotExplain[0].QueryPlan)

	// User-written EXPLAIN (Explain: false) reuses the held session and maps
	// lowercase "json" onto QueryOption_JSON.
	gotUserExplain, err := d.QueryConn(context.Background(), "EXPLAIN USING JSON SELECT 1", db.QueryContext{
		MaximumSQLResultSize: 1 << 20,
	})
	require.NoError(t, err)
	require.Equal(t, 1, impl.sessionCalls, "subsequent QueryConn must reuse held session")
	require.Len(t, gotUserExplain, 1)
	require.Equal(t, &v1pb.QueryResult_QueryPlan{
		Format:   v1pb.QueryOption_JSON,
		Executed: false,
	}, gotUserExplain[0].QueryPlan)

	require.NoError(t, d.Close(context.Background()))
	require.True(t, s1.closed)
	require.True(t, impl.closed)
}

func TestSnowflakeQueryConnNormalizesResults(t *testing.T) {
	t.Run("columnless command with nil AffectedRows answers Affected Rows 0", func(t *testing.T) {
		session := &fakeSnowflakeSession{
			results: []*odriver.Result{
				{
					Statement: "CREATE TABLE t (id INT)",
					Messages:  []odriver.Message{{Level: "INFO", Content: "created"}},
				},
			},
		}
		d := newFakeSnowflakeSessionDriver(session)
		got, err := d.QueryConn(context.Background(), "CREATE TABLE t (id INT)", db.QueryContext{})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, []string{"Affected Rows"}, got[0].ColumnNames)
		require.Equal(t, []string{"INT"}, got[0].ColumnTypeNames)
		require.EqualValues(t, 1, got[0].RowsCount)
		require.Len(t, got[0].Rows, 1)
		require.EqualValues(t, 0, got[0].Rows[0].Values[0].GetInt64Value())
		require.Len(t, got[0].Messages, 1)
	})

	t.Run("failed EXPLAIN clears QueryPlan", func(t *testing.T) {
		session := &fakeSnowflakeSession{
			results: []*odriver.Result{
				{
					Statement: "EXPLAIN SELECT * FROM missing",
					Err:       errors.New("object does not exist"),
					Plan:      &odriver.Plan{Format: "text"},
				},
			},
		}
		d := newFakeSnowflakeSessionDriver(session)
		got, err := d.QueryConn(context.Background(), "EXPLAIN SELECT * FROM missing", db.QueryContext{})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, "object does not exist", got[0].Error)
		require.Nil(t, got[0].QueryPlan)
		require.Empty(t, got[0].ColumnNames)
	})

	t.Run("timestamps outside protobuf range convert to strings", func(t *testing.T) {
		session := &fakeSnowflakeSession{
			results: []*odriver.Result{
				{
					Statement: "SELECT ts_ntz, ts_tz, valid_ts",
					Columns: []odriver.Column{
						{Name: "TS_NTZ", TypeName: "TIMESTAMP_NTZ"},
						{Name: "TS_TZ", TypeName: "TIMESTAMP_TZ"},
						{Name: "VALID_TS", TypeName: "TIMESTAMP_NTZ"},
					},
					Rows: [][]odriver.Value{{
						{Kind: odriver.Timestamp, Time: time.Date(0, 1, 1, 0, 0, 0, 7000000, time.UTC), Precision: 3},
						{Kind: odriver.TimestampTZ, Time: time.Date(10000, 1, 2, 3, 4, 5, 0, time.UTC), Precision: 0},
						{Kind: odriver.Timestamp, Time: time.Date(2026, 5, 11, 12, 34, 56, 0, time.UTC), Precision: 0},
					}},
				},
			},
		}
		d := newFakeSnowflakeSessionDriver(session)
		got, err := d.QueryConn(context.Background(), "SELECT ts_ntz, ts_tz, valid_ts", db.QueryContext{})
		require.NoError(t, err)
		require.Len(t, got, 1)
		_, err = protojson.Marshal(got[0])
		require.NoError(t, err)
		require.Equal(t, "0000-01-01 00:00:00.007", got[0].Rows[0].Values[0].GetStringValue())
		require.Equal(t, "10000-01-02T03:04:05Z", got[0].Rows[0].Values[1].GetStringValue())
		require.NotNil(t, got[0].Rows[0].Values[2].GetTimestampValue())
	})

	t.Run("zero MaximumSQLResultSize clamps session cap to 1 byte instead of unbounded", func(t *testing.T) {
		session := &fakeSnowflakeSession{
			results: []*odriver.Result{
				{
					Statement: "SELECT 1",
					Columns:   []odriver.Column{{Name: "1", TypeName: "FIXED"}},
					Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}},
					Truncated: true,
				},
			},
		}
		d := newFakeSnowflakeSessionDriver(session)
		got, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{})
		require.NoError(t, err)
		require.EqualValues(t, 1, session.gotOpts.MaxResultBytes)
		require.Len(t, got, 1)
		require.Contains(t, got[0].Error, "max allowed output size of 0MB")
	})
}

type rawSnowflakeError string

func (e rawSnowflakeError) Error() string { return string(e) }

func TestSnowflakeQueryConnDropsSessionOnErrorOrCanceledContext(t *testing.T) {
	t.Run("recoverable USE SCHEMA and pre-execution errors keep session for next request", func(t *testing.T) {
		for _, recErr := range []error{
			rawSnowflakeError("002043 (02000): SQL compilation error:\nObject does not exist, or operation cannot be performed."),
		} {
			s1 := &fakeSnowflakeSession{err: recErr}
			s2 := &fakeSnowflakeSession{}
			impl := &fakeSnowflakeImpl{sessions: []*fakeSnowflakeSession{s1, s2}}
			d := newFakeSnowflakeDriver(impl, "SAMPLE_DB")

			_, err := d.QueryConn(context.Background(), "SELECT * FROM temp_tbl", db.QueryContext{
				Schema:               "MISSING_SCHEMA",
				MaximumSQLResultSize: 1024,
			})
			require.ErrorIs(t, err, recErr)
			require.False(t, s1.closed, "recoverable error %v must not close held session", recErr)
			require.Same(t, s1, d.Session())

			s1.err = nil
			s1.results = []*odriver.Result{{
				Statement: "SELECT * FROM temp_tbl",
				Columns:   []odriver.Column{{Name: "ID", TypeName: "FIXED"}},
				Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 42}}},
			}}
			got, err := d.QueryConn(context.Background(), "SELECT * FROM temp_tbl", db.QueryContext{
				Schema:               "PUBLIC",
				MaximumSQLResultSize: 1024,
			})
			require.NoError(t, err)
			require.Equal(t, 1, impl.sessionCalls, "next request must reuse the existing session")
			require.Len(t, got, 1)
			require.EqualValues(t, 42, got[0].Rows[0].Values[0].GetInt64Value())
		}
	})

	t.Run("unrecoverable connection or session-gone errors discard session", func(t *testing.T) {
		for _, fatalErr := range []error{
			rawSnowflakeError("390112 (-1): Your session has expired. Please login again."),
		} {
			s1 := &fakeSnowflakeSession{err: fatalErr}
			s2 := &fakeSnowflakeSession{
				results: []*odriver.Result{{
					Statement: "SELECT 1",
					Columns:   []odriver.Column{{Name: "1", TypeName: "FIXED"}},
					Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}},
				}},
			}
			impl := &fakeSnowflakeImpl{sessions: []*fakeSnowflakeSession{s1, s2}}
			d := newFakeSnowflakeDriver(impl, "SAMPLE_DB")

			_, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{MaximumSQLResultSize: 1024})
			require.ErrorIs(t, err, fatalErr)
			require.True(t, s1.closed, "fatal error %v must close dead session", fatalErr)
			require.Nil(t, d.Session())

			got, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{MaximumSQLResultSize: 1024})
			require.NoError(t, err)
			require.Equal(t, 2, impl.sessionCalls)
			require.Len(t, got, 1)
		}
	})
}

func TestSnowflakeExecuteModesAndLogging(t *testing.T) {
	t.Run("default mode runs transactional and maps ranges back to caller script", func(t *testing.T) {
		script := "-- txn-mode=on\nINSERT INTO t VALUES (1);\nINSERT INTO t VALUES (2);"
		var logs []*storepb.TaskRunLog
		impl := &fakeSnowflakeImpl{
			executeFn: func(cleaned string, opts odriver.ExecuteOptions) (int64, error) {
				firstEnd := len("INSERT INTO t VALUES (1);")
				opts.Log.TransactionControl(odriver.Begin, nil)
				opts.Log.CommandExecute(odriver.Command{Text: cleaned[:firstEnd], ByteStart: 0, ByteEnd: firstEnd})
				opts.Log.CommandResponse(1, []int64{1}, nil)
				opts.Log.Retry(errors.New("transient lock timeout"), 1, 3)
				opts.Log.CommandExecute(odriver.Command{Text: cleaned[firstEnd+1:], ByteStart: firstEnd + 1, ByteEnd: len(cleaned)})
				opts.Log.CommandResponse(2, []int64{2}, nil)
				opts.Log.TransactionControl(odriver.Commit, nil)
				return 3, nil
			},
		}
		d := newFakeSnowflakeDriver(impl, "")

		affected, err := d.Execute(context.Background(), script, db.ExecuteOptions{
			CreateDatabase: true,
			MaximumRetries: 3,
			CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
				logs = append(logs, entry)
				return nil
			},
		})
		require.NoError(t, err)
		require.EqualValues(t, 3, affected)
		require.Equal(t, "INSERT INTO t VALUES (1);\nINSERT INTO t VALUES (2);", impl.executeScript)
		require.Equal(t, odriver.Transactional, impl.executeOpts.Transaction)
		require.True(t, impl.executeOpts.CreateDatabase)
		require.Equal(t, 3, impl.executeOpts.MaxRetries)
		require.Len(t, logs, 7)

		require.Equal(t, storepb.TaskRunLog_TransactionControl_BEGIN, logs[0].GetTransactionControl().GetType())
		r1 := logs[1].GetCommandExecute().GetRange()
		require.Equal(t, "INSERT INTO t VALUES (1);", script[r1.GetStart():r1.GetEnd()])
		require.EqualValues(t, 1, logs[2].GetCommandResponse().GetAffectedRows())
		require.Equal(t, "transient lock timeout", logs[3].GetRetryInfo().GetError())
		r2 := logs[4].GetCommandExecute().GetRange()
		require.Equal(t, "INSERT INTO t VALUES (2);", script[r2.GetStart():r2.GetEnd()])
		require.Equal(t, storepb.TaskRunLog_TransactionControl_COMMIT, logs[6].GetTransactionControl().GetType())
	})
}

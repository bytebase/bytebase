package drivers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/db"

	// The review check parses with Bytebase's TiDB parser and runs the engine's
	// registered advisors, neither of which this package otherwise imports.
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/tidb"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/tidb"
)

func TestTiDBConfigMapsTheDataSource(t *testing.T) {
	config, err := tidbConfig(newDriver(tidbSpec), db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                      "127.0.0.1",
			Port:                      "4000",
			Username:                  "root",
			ExtraConnectionParameters: map[string]string{"readTimeout": "30s"},
		},
		Password: "secret",
		ConnectionContext: db.ConnectionContext{
			DatabaseName:  "test",
			EngineVersion: "8.0.11-TiDB-v8.5.5",
		},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"readTimeout": "30s"}, config.Params)
	require.Equal(t, "test", config.Database)
	require.Equal(t, "secret", config.Password)
	require.Equal(t, "8.0.11-TiDB-v8.5.5", config.EngineVersion)
	require.Equal(t, "bytebase", config.ApplicationName)
}

// TestTiDBExecute pins that the transaction mode and MaximumRetries reach the
// driver while the isolation level does not.
func TestTiDBExecute(t *testing.T) {
	fake := &fakeDriver{}
	_, err := fakeOmni(tidbSpec, fake).Execute(context.Background(), "-- txn-mode = off\n-- txn-isolation = SERIALIZABLE\nINSERT INTO t VALUES (1);", db.ExecuteOptions{
		MaximumRetries: 3,
		CreateDatabase: true,
	})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1);", fake.execScript)
	require.Equal(t, omnidriver.AutoCommit, fake.execOpts.Transaction)
	require.Equal(t, 3, fake.execOpts.MaxRetries)
	require.Empty(t, fake.execOpts.Isolation)
	require.False(t, fake.execOpts.CreateDatabase)
}

// TestTiDBQueryConnRefusesAZeroResultCap states the adapter's guard: the product
// reads MaximumSQLResultSize 0 as "no rows" and the contract reads it as "no
// cap", so the adapter refuses rather than read an unbounded result.
func TestTiDBQueryConnRefusesAZeroResultCap(t *testing.T) {
	_, err := newDriver(tidbSpec).QueryConn(context.Background(), "SELECT 1", db.QueryContext{})
	require.EqualError(t, err, "maximum SQL result size must be positive")
}

func TestTiDBQueryConn(t *testing.T) {
	sess := &fakeSession{results: []*omnidriver.Result{{Statement: "SELECT 1", Plan: &omnidriver.Plan{Format: "JSON"}}}}
	d := fakeOmni(tidbSpec, &fakeDriver{sessions: []*fakeSession{sess}})
	results, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{
		Schema:               "app",
		Explain:              true,
		MaximumSQLResultSize: 1 << 20,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
	})
	require.NoError(t, err)
	require.Equal(t, omnidriver.QueryOptions{Schema: "app", Explain: true, ExplainFormat: "JSON", MaxResultBytes: 1 << 20}, sess.opts)
	require.Equal(t, v1pb.QueryOption_JSON, results[0].GetQueryPlan().GetFormat())
}

// tidbProbeSessions answers a probe's transaction control with nothing and
// every other statement with answer.
func tidbProbeSessions(n int, answer func(statement string) ([]*omnidriver.Result, error)) []*fakeSession {
	sessions := make([]*fakeSession, n)
	for i := range sessions {
		sessions[i] = &fakeSession{queryFn: func(_ context.Context, statement string) ([]*omnidriver.Result, error) {
			switch strings.TrimSpace(statement) {
			case "START TRANSACTION", "ROLLBACK":
				return []*omnidriver.Result{{}}, nil
			default:
				return answer(statement)
			}
		}}
	}
	return sessions
}

// TestTiDBDryRunRuleProbesThroughTheAdapter pins the advisor-to-adapter seam:
// STATEMENT_DML_DRY_RUN probes through Driver.Probe in a rolled-back
// transaction for regular DML and in autocommit mode for BATCH statements.
func TestTiDBDryRunRuleProbesThroughTheAdapter(t *testing.T) {
	for _, tc := range []struct {
		name       string
		statement  string
		probeErr   error
		wantAdvice bool
		wantBatch  bool
	}{
		{name: "a dry run the server accepts gives no advice", statement: "DELETE FROM app.t WHERE id = 1;"},
		{
			name:       "a dry run the server refuses gives advice",
			statement:  "DELETE FROM app.t WHERE missing_column = 1;",
			probeErr:   errors.New("Unknown column 'missing_column' in 'where clause'"),
			wantAdvice: true,
		},
		{name: "a batch dry run outside a transaction gives no advice", statement: "BATCH ON id LIMIT 2 DELETE FROM app.t WHERE id > 0;", wantBatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessions := tidbProbeSessions(2, func(string) ([]*omnidriver.Result, error) {
				if tc.probeErr != nil {
					//nolint:nilerr // a refused statement's error rides on Result.Err, as the contract specifies.
					return []*omnidriver.Result{{Err: tc.probeErr}}, nil
				}
				return []*omnidriver.Result{{
					Columns: []omnidriver.Column{{Name: "id", TypeName: "VARCHAR"}},
					Rows:    [][]omnidriver.Value{{{Kind: omnidriver.String, String: "Delete_1"}}},
				}}, nil
			})
			fake := &fakeDriver{sessions: append([]*fakeSession(nil), sessions...)}
			adviceList, err := advisor.SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, []*storepb.SQLReviewRule{{
				Type:   storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN,
				Level:  storepb.SQLReviewRule_WARNING,
				Engine: storepb.Engine_TIDB,
			}}, advisor.Context{
				DBType:          storepb.Engine_TIDB,
				Prober:          db.ProberOf(fakeOmni(tidbSpec, fake)),
				NoAppendBuiltin: true,
			})
			require.NoError(t, err)

			explain := sessions[0]
			if tc.wantBatch {
				// The BATCH ... DRY RUN runs alone, then the inner DML is explained.
				require.Equal(t, 2, fake.opened)
				require.Len(t, sessions[0].statements, 1)
				require.Contains(t, sessions[0].statements[0], "DRY RUN")
				explain = sessions[1]
			} else {
				require.Equal(t, 1, fake.opened)
			}
			require.True(t, explain.closed)
			require.Len(t, explain.statements, 3)
			require.Equal(t, "START TRANSACTION", explain.statements[0])
			require.True(t, strings.HasPrefix(strings.TrimSpace(explain.statements[1]), "EXPLAIN "))
			require.Equal(t, "ROLLBACK", explain.statements[2])

			if !tc.wantAdvice {
				require.Empty(t, adviceList)
				return
			}
			require.Len(t, adviceList, 1)
			require.Contains(t, adviceList[0].GetContent(), "dry runs failed")
		})
	}
}

// TestTiDBProbeHonoursAutocommit pins transactional pre-executions, rollback on a
// canceled context, autocommit validation, and tidbProbeCell timestamp formatting.
func TestTiDBProbeHonoursAutocommit(t *testing.T) {
	ctx := context.Background()
	ts := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	tsNoFrac := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	var rollbackCtx context.Context
	sess := &fakeSession{queryFn: func(ctx context.Context, statement string) ([]*omnidriver.Result, error) {
		if statement == "ROLLBACK" {
			rollbackCtx = ctx
		}
		if statement != "SELECT COUNT(*) FROM t" {
			return []*omnidriver.Result{{}}, nil
		}
		return []*omnidriver.Result{{
			Columns: []omnidriver.Column{{Name: "cnt"}, {Name: "ts3"}, {Name: "ts0"}, {Name: "nul"}},
			Rows: [][]omnidriver.Value{{
				{Kind: omnidriver.Int64, Int64: 1},
				{Kind: omnidriver.Timestamp, Time: ts, Precision: 3},
				{Kind: omnidriver.TimestampTZ, Time: tsNoFrac, Precision: 0},
				{Kind: omnidriver.Null},
			}},
		}}, nil
	}}
	autocommit := &fakeSession{}
	fake := &fakeDriver{sessions: []*fakeSession{sess, autocommit}}
	prober := db.ProberOf(fakeOmni(tidbSpec, fake))

	probeCtx, cancel := context.WithCancel(ctx)
	cancel()
	probe, err := prober.Probe(probeCtx, db.ProbeContext{PreExecutions: []string{"", "INSERT INTO app.t VALUES (42)"}}, "SELECT COUNT(*) FROM t")
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1), "2026-03-04 05:06:07.123", "2026-03-04 05:06:07", nil}}, probe.Rows)
	require.Equal(t, []string{"START TRANSACTION", "INSERT INTO app.t VALUES (42)", "SELECT COUNT(*) FROM t", "ROLLBACK"}, sess.statements)
	require.NoError(t, rollbackCtx.Err(), "rollback must ignore caller cancellation")

	_, err = prober.Probe(ctx, db.ProbeContext{Autocommit: true}, "BATCH ON id LIMIT 2 DRY RUN DELETE FROM app.t WHERE id > 0")
	require.NoError(t, err)
	require.Equal(t, []string{"BATCH ON id LIMIT 2 DRY RUN DELETE FROM app.t WHERE id > 0"}, autocommit.statements)

	_, err = prober.Probe(ctx, db.ProbeContext{Autocommit: true, PreExecutions: []string{"SET @x = 1"}}, "SELECT 1")
	require.ErrorContains(t, err, "pre-executions cannot run outside a transaction")
	require.Equal(t, 2, fake.opened, "an invalid probe fails before opening a session")
}

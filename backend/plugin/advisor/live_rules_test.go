package advisor_test

import (
	"context"
	"strings"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/mariadb"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/mysql"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/oceanbase"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/oracle"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/pg"
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/tidb"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// TestLiveRulesRegistered pins the live rules each engine's omni wiring
// registers, and the engines whose walk-through is a built-in rule.
func TestLiveRulesRegistered(t *testing.T) {
	live := []storepb.SQLReviewRule_Type{
		storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK,
		storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION,
		storepb.SQLReviewRule_STATEMENT_INSERT_ROW_LIMIT,
		storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT,
		storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN,
		storepb.SQLReviewRule_STATEMENT_DISALLOW_OFFLINE_DDL,
		storepb.SQLReviewRule_STATEMENT_OBJECT_OWNER_CHECK,
	}
	mysql := []storepb.SQLReviewRule_Type{live[0], live[1], live[2], live[3], live[4]}
	for engine, want := range map[storepb.Engine][]storepb.SQLReviewRule_Type{
		storepb.Engine_MYSQL:     mysql,
		storepb.Engine_MARIADB:   mysql,
		storepb.Engine_TIDB:      {live[0], live[4]},
		storepb.Engine_OCEANBASE: {live[0], live[2], live[3], live[4], live[5]},
		storepb.Engine_POSTGRES:  {live[0], live[2], live[3], live[4], live[6]},
		storepb.Engine_ORACLE:    {live[4]},
	} {
		var got []storepb.SQLReviewRule_Type
		for _, ruleType := range live {
			if advisor.IsRegistered(engine, ruleType) {
				got = append(got, ruleType)
			}
		}
		require.Equal(t, want, got, engine)
	}
}

// liveConn is a connection with every live capability, answering each from
// its fields.
type liveConn struct {
	rows   int64
	extra  string
	probes []string
}

func (c *liveConn) Probe(_ context.Context, statement string, _ odriver.ProbeOptions) (*odriver.Result, error) {
	c.probes = append(c.probes, statement)
	return &odriver.Result{}, nil
}

func (c *liveConn) CountAffectedRows(_ context.Context, statement string) (int64, error) {
	c.probes = append(c.probes, "rows of "+statement)
	return c.rows, nil
}

func (c *liveConn) ColumnExtra(_ context.Context, database, table, column string) (string, error) {
	c.probes = append(c.probes, "extra of "+strings.Join([]string{database, table, column}, "."))
	return c.extra, nil
}

// adapted names the capabilities of the connection it wraps through Unwrap,
// as Bytebase's driver adapter does.
type adapted struct{ conn *liveConn }

func (a adapted) Probe(ctx context.Context, statement string, opts odriver.ProbeOptions) (*odriver.Result, error) {
	return a.conn.Probe(ctx, statement, opts)
}

func (a adapted) Unwrap() []any { return []any{a.conn} }

// probeOnly is a connection that can probe and has no other capability.
type probeOnly struct{ conn *liveConn }

func (p probeOnly) Probe(ctx context.Context, statement string, opts odriver.ProbeOptions) (*odriver.Result, error) {
	return p.conn.Probe(ctx, statement, opts)
}

func liveRule(engine storepb.Engine, ruleType storepb.SQLReviewRule_Type, number int32) *storepb.SQLReviewRule {
	rule := &storepb.SQLReviewRule{Type: ruleType, Level: storepb.SQLReviewRule_ERROR, Engine: engine}
	if number > 0 {
		rule.Payload = &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: number}}
	}
	return rule
}

// TestLiveRules pins what Bytebase passes the live rules from its context.
func TestLiveRules(t *testing.T) {
	const update = "UPDATE t SET c = 1;"
	withTable := &metadatapb.DatabaseSchemaMetadata{Name: "db", Owner: "carol", Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "t", RowCount: 1000}}}}}
	lists := func(names ...string) func(context.Context, string) ([]string, error) {
		return func(context.Context, string) ([]string, error) { return names, nil }
	}
	for _, tc := range []struct {
		name      string
		rule      *storepb.SQLReviewRule
		statement string
		checkCtx  advisor.Context
		conn      *liveConn
		prober    func(*liveConn) db.Prober
		probes    []string
		want      []*storepb.Advice
	}{
		{
			name: "a capability reached through an adapter", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, 5),
			statement: update, conn: &liveConn{rows: 100}, prober: func(c *liveConn) db.Prober { return adapted{c} }, probes: []string{"rows of " + update},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.StatementAffectedRowExceedsLimit), Title: "STATEMENT_AFFECTED_ROW_LIMIT",
				Content: `"` + update + `" affected 100 rows (estimated). The count exceeds 5.`, StartPosition: &storepb.Position{Line: 1},
			}},
		},
		{
			name: "a connection without the capability", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, 5),
			statement: update, conn: &liveConn{}, prober: func(c *liveConn) db.Prober { return probeOnly{c} },
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.Internal), Title: "STATEMENT_AFFECTED_ROW_LIMIT",
				Content: "Rule check failed: MYSQL: the live connection cannot estimate affected rows, so this rule did not run",
			}},
		},
		{
			name: "no connection", rule: liveRule(storepb.Engine_ORACLE, storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, 0), statement: update,
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.Internal), Title: "STATEMENT_DML_DRY_RUN",
				Content: "Rule check failed: ORACLE: the live connection cannot probe the database, so this rule did not run",
			}},
		},
		{
			name: "the column catalog extra", rule: liveRule(storepb.Engine_OCEANBASE, storepb.SQLReviewRule_STATEMENT_DISALLOW_OFFLINE_DDL, 0),
			statement: "ALTER TABLE t DROP COLUMN c;", checkCtx: advisor.Context{CurrentDatabase: "db"},
			conn: &liveConn{extra: "STORED GENERATED"}, prober: func(c *liveConn) db.Prober { return adapted{c} }, probes: []string{"extra of db.t.c"},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.StatementOfflineDDL), Title: "STATEMENT_DISALLOW_OFFLINE_DDL",
				Content: "Dropping stored generated columns is an offline DDL operation.", StartPosition: &storepb.Position{Line: 1},
			}},
		},
		{
			name: "the explain budget", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, 5),
			statement: strings.Repeat(update, common.MaximumLintExplainSize+1), conn: &liveConn{}, prober: func(c *liveConn) db.Prober { return c },
			probes: slicesOf("rows of "+update, common.MaximumLintExplainSize),
			want: []*storepb.Advice{{
				Status: storepb.Advice_WARNING, Code: int32(code.StatementAffectedRowExceedsLimit), Title: "STATEMENT_AFFECTED_ROW_LIMIT",
				Content: "Only the first 10 statements were estimated; 1 more were not checked against the row limit.", StartPosition: &storepb.Position{Line: 1},
			}},
		},
		{
			name: "online migration", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, 5),
			statement: "ALTER TABLE t\nADD COLUMN c INT;", checkCtx: advisor.Context{DBSchema: withTable, CurrentDatabase: "db", IsObjectCaseSensitive: true},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.AdviseOnlineMigration), Title: "ADVICE_ONLINE_MIGRATION",
				Content:       `Estimated table row count of "db.t" is 1000 exceeding the set value 5. Consider using online migration for this statement`,
				StartPosition: &storepb.Position{Line: 1}, EndPosition: &storepb.Position{Line: 2},
			}},
		},
		{
			name: "online migration without its database", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, 5),
			statement: "ALTER TABLE t ADD COLUMN c INT;", checkCtx: advisor.Context{DBSchema: withTable, EnableGhost: true, ListDatabaseNamesFunc: lists("db")},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.DatabaseNotExists), Title: "ADVICE_ONLINE_MIGRATION",
				Content: `Needs database "bbdataarchive" to save temporary data for online migration but it does not exist`,
			}},
		},
		{
			name: "online migration with its database", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, 5),
			statement: "ALTER TABLE t ADD COLUMN c INT;", checkCtx: advisor.Context{DBSchema: withTable, EnableGhost: true, ListDatabaseNamesFunc: lists("bbdataarchive")},
		},
		{
			name: "the owner role in tenant mode", rule: liveRule(storepb.Engine_POSTGRES, storepb.SQLReviewRule_STATEMENT_OBJECT_OWNER_CHECK, 0),
			statement: "CREATE SCHEMA s;", checkCtx: advisor.Context{DBSchema: withTable, TenantMode: true}, conn: &liveConn{}, prober: func(c *liveConn) db.Prober { return c },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkCtx := tc.checkCtx
			checkCtx.DBType = tc.rule.Engine
			checkCtx.NoAppendBuiltin = true
			if tc.prober != nil {
				checkCtx.Prober = tc.prober(tc.conn)
			}
			got, err := advisor.SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, []*storepb.SQLReviewRule{tc.rule}, checkCtx)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			if tc.conn != nil {
				require.Equal(t, tc.probes, tc.conn.probes)
			}
		})
	}
}

func slicesOf(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

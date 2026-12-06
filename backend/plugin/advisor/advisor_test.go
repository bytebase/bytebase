package advisor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

// TestCheck pins what one rule hands omni and makes of its advice.
func TestCheck(t *testing.T) {
	var got *v1review.Input[any]
	engine := v1review.NewEngine(v1review.EngineOptions[any]{})
	rule := func(in *v1review.Input[any]) ([]v1review.Advice, error) {
		got = in
		return []v1review.Advice{
			{Code: code.CompatibilityDropTable, Content: "a", Start: &v1review.Position{Line: 3}},
			{Code: code.Internal, Title: "Internal", Content: "b", Warning: true},
		}, nil
	}
	engine.Rules["NAMING_INDEX_IDX"] = rule
	engine.Rules["BUILTIN_PRIOR_BACKUP_CHECK"] = rule
	engine.LiveRules["STATEMENT_AFFECTED_ROW_LIMIT"] = func(context.Context, *v1review.Input[any], *v1review.Live) ([]v1review.Advice, error) {
		return nil, &v1review.UnsupportedError{Need: "estimate affected rows"}
	}
	r := &review{
		Context:  Context{DBType: storepb.Engine_POSTGRES},
		reviewer: engine,
		script: newScript("\n  DROP TABLE t;;", []omnianalysis.ParsedStatement{
			{Statement: omnianalysis.Statement{Text: "DROP TABLE t;", Start: 3, End: 16}, Node: 7},
			{Statement: omnianalysis.Statement{Text: ";", Start: 16, End: 17}},
		}),
		size: 42,
	}
	naming := &storepb.SQLReviewRule{
		Type:    storepb.SQLReviewRule_NAMING_INDEX_IDX,
		Level:   storepb.SQLReviewRule_ERROR,
		Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^idx_{{table}}$", MaxLength: 5}},
	}
	advices, err := r.check(context.Background(), naming)
	require.NoError(t, err)
	require.Equal(t, []*storepb.Advice{
		{Status: storepb.Advice_ERROR, Code: 103, Title: "NAMING_INDEX_IDX", Content: "a", StartPosition: &storepb.Position{Line: 3}},
		{Status: storepb.Advice_WARNING, Code: 1, Title: "Internal", Content: "b"},
	}, advices)
	require.Equal(t, "NAMING_INDEX_IDX", got.Type)
	require.Equal(t, []any{7}, got.Nodes)
	require.Equal(t, v1review.Statement[any]{Node: 7, Text: "DROP TABLE t;", BaseLine: 1, Start: &v1review.Position{Line: 2, Column: 3}}, got.Statements[0])
	require.Equal(t, &v1review.NamingPayload{Format: "^idx_{{table}}$", MaxLength: 5}, got.Payload.Naming)
	require.Nil(t, got.PriorBackup)

	naming.Level = storepb.SQLReviewRule_LEVEL_UNSPECIFIED
	_, err = r.check(context.Background(), naming)
	require.EqualError(t, err, "unexpected rule level type: LEVEL_UNSPECIFIED")
	_, err = r.check(context.Background(), &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_NAMING_TABLE})
	require.EqualError(t, err, "advisor: unknown advisor NAMING_TABLE for POSTGRES")
	_, err = r.check(context.Background(), &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, Level: storepb.SQLReviewRule_ERROR})
	require.EqualError(t, err, "POSTGRES: the live connection cannot estimate affected rows, so this rule did not run")
	_, err = (&review{Context: Context{DBType: storepb.Engine_CLICKHOUSE}}).check(context.Background(), naming)
	require.EqualError(t, err, "advisor: unknown db advisor type CLICKHOUSE")

	// Prior backup is skipped before the level is read, and otherwise gets the backup facts.
	backup := &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK}
	got = nil
	advices, err = r.check(context.Background(), backup)
	require.NoError(t, err)
	require.Nil(t, advices)
	require.Nil(t, got)

	backup.Level = storepb.SQLReviewRule_WARNING
	r.EnablePriorBackup = true
	r.OriginalMetadata = model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{Name: "bbdataarchive"}}}, nil, nil, storepb.Engine_POSTGRES, true)
	_, err = r.check(context.Background(), backup)
	require.NoError(t, err)
	require.Equal(t, &v1review.PriorBackupFacts{TotalSize: 42, MaxSize: 2 * 1024 * 1024, Database: "bbdataarchive", DatabaseExists: true}, got.PriorBackup)

	r.DBType = storepb.Engine_MYSQL
	r.ListDatabaseNamesFunc = func(context.Context) ([]string, error) { return []string{"bbdataarchive"}, nil }
	_, err = r.check(context.Background(), backup)
	require.NoError(t, err)
	require.True(t, got.PriorBackup.DatabaseExists)
}

// TestRules pins Bytebase's wiring of omni's V1 rules: each engine's rules run on its own
// parser's statements, with each payload kind, the schema snapshots and the session. Each
// rule's corpus is in omni's <engine>/v1review/testdata.
func TestRules(t *testing.T) {
	naming := func(format string) *storepb.SQLReviewRule {
		return &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: format, MaxLength: 64}}}
	}
	number := func(n int32) *storepb.SQLReviewRule {
		return &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: n}}}
	}
	list := func(items ...string) *storepb.SQLReviewRule {
		return &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_StringArrayPayload{StringArrayPayload: &storepb.SQLReviewRule_StringArrayRulePayload{List: items}}}
	}
	table := func(name string, indexes ...*metadatapb.IndexMetadata) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{Name: name, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}, {Name: "name", Type: "text"}}, Indexes: indexes}
	}
	schemas := func(searchPath string, schemas ...*metadatapb.SchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
		return &metadatapb.DatabaseSchemaMetadata{Name: "test", SearchPath: searchPath, Schemas: schemas}
	}
	index := &metadatapb.IndexMetadata{Name: "i", Expressions: []string{"id", "name"}}
	pk := &metadatapb.IndexMetadata{Name: "t_pkey", Expressions: []string{"id"}, Unique: true, Primary: true}
	one := schemas("", &metadatapb.SchemaMetadata{Tables: []*metadatapb.TableMetadata{table("t", index)}})
	dbo := schemas("", &metadatapb.SchemaMetadata{Name: "dbo", Tables: []*metadatapb.TableMetadata{table("t", index)}})
	long := schemas("", &metadatapb.SchemaMetadata{Tables: []*metadatapb.TableMetadata{
		{Name: "T", Columns: []*metadatapb.ColumnMetadata{{Name: "ID", Type: "NUMBER"}, {Name: "PAYLOAD", Type: "LONG"}}},
		{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ID", Type: "NUMBER"}}},
	}})
	const (
		warning = storepb.SQLReviewRule_WARNING
		backup  = storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
	)
	for _, tc := range []struct {
		engine    storepb.Engine
		rule      storepb.SQLReviewRule_Type
		payload   *storepb.SQLReviewRule
		schema    *metadatapb.DatabaseSchemaMetadata
		user      string
		databases string
		statement string
		want      []string
	}{
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_NAMING_TABLE, payload: naming("^[a-z]+$"), statement: "CREATE TABLE T1 (id INT);\nCREATE TABLE (", want: []string{"Syntax error at line 2:14: expected identifier\nrelated text: CREATE TABLE ("}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_NAMING_TABLE, payload: naming("^[a-z]+$"), statement: "CREATE TABLE T1 (id INT);", want: []string{"`T1` mismatches table naming convention, naming format should be \"^[a-z]+$\""}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_NAMING_INDEX_IDX, payload: naming("^idx_{{table}}_{{column_list}}$"), statement: "CREATE INDEX i2 ON t (name);", want: []string{"Index in table `t` mismatches the naming convention, expect \"^idx_t_name$\" but found `i2`"}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_NAMING_INDEX_IDX, payload: naming("^{{referenced_table}}$"), statement: "CREATE INDEX i2 ON t (name);", want: []string{"Rule check failed: invalid template {{referenced_table}} for rule NAMING_INDEX_IDX"}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_TABLE_COMMENT, payload: &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_CommentConventionPayload{CommentConventionPayload: &storepb.SQLReviewRule_CommentConventionRulePayload{Required: true}}}, statement: "CREATE TABLE u (id INT);", want: []string{"Table `u` requires comments"}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_TABLE_LIMIT_SIZE, payload: number(0), statement: "ALTER TABLE t ADD COLUMN c INT;", want: []string{"Apply DDL on large table 't' ( 0 rows ) will lock table for a long time"}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_COLUMN_TYPE_DISALLOW_LIST, payload: list("JSON"), statement: "CREATE TABLE u (id JSON);", want: []string{"Disallow column type JSON but column `u`.`id` is"}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_INDEX_TOTAL_NUMBER_LIMIT, payload: number(1), statement: "CREATE INDEX i2 ON t (id);"},
		{engine: storepb.Engine_MARIADB, rule: storepb.SQLReviewRule_TABLE_REQUIRE_PK, statement: "CREATE OR REPLACE TABLE u (id INT);", want: []string{"Table `u` requires PRIMARY KEY"}},
		{engine: storepb.Engine_TIDB, rule: storepb.SQLReviewRule_COLUMN_DISALLOW_DROP_IN_INDEX, statement: "ALTER TABLE t DROP COLUMN name;", want: []string{"`t`.`name` cannot drop index column"}},
		{engine: storepb.Engine_OCEANBASE, rule: storepb.SQLReviewRule_COLUMN_DISALLOW_DROP_IN_INDEX, statement: "ALTER TABLE t DROP COLUMN name;", want: []string{"`t`.`name` cannot drop index column"}},
		{engine: storepb.Engine_ORACLE, rule: storepb.SQLReviewRule_NAMING_IDENTIFIER_CASE, payload: &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_NamingCasePayload{NamingCasePayload: &storepb.SQLReviewRule_NamingCaseRulePayload{Upper: true}}}, statement: `CREATE TABLE "lower" (ID NUMBER);`, want: []string{`Identifier "lower" should be upper case`}},
		{engine: storepb.Engine_MSSQL, rule: storepb.SQLReviewRule_INDEX_NOT_REDUNDANT, schema: dbo, statement: "CREATE INDEX i2 ON dbo.t (id);", want: []string{"Redundant indexes with the same prefix ('i' and 'i2') in 'dbo.t' is not allowed"}},
		{engine: storepb.Engine_MSSQL, rule: storepb.SQLReviewRule_STATEMENT_DISALLOW_CROSS_DB_QUERIES, schema: dbo, statement: "SELECT * FROM other.dbo.t;", want: []string{"Cross database queries (target databse: 'other', current database: 'test') are prohibited"}},
		{engine: storepb.Engine_SNOWFLAKE, rule: storepb.SQLReviewRule_COLUMN_REQUIRED, payload: list("id"), statement: "CREATE TABLE u (name INT);", want: []string{`Table u missing required column "id"`}},
		{engine: storepb.Engine_REDSHIFT, rule: storepb.SQLReviewRule_TABLE_DROP_NAMING_CONVENTION, payload: naming("_delete$"), statement: "DROP TABLE active;", want: []string{"`active` mismatches drop table naming convention, naming format should be \"_delete$\""}},
		{engine: storepb.Engine_BIGQUERY, rule: storepb.SQLReviewRule_STATEMENT_WHERE_REQUIRE_UPDATE_DELETE, statement: "DELETE FROM t WHERE;\nUPDATE t SET id = 1;", want: []string{"WHERE clause is required for UPDATE statement."}},
		{engine: storepb.Engine_BIGQUERY, rule: storepb.SQLReviewRule_STATEMENT_WHERE_REQUIRE_UPDATE_DELETE, statement: "UPDATE t SET id = 1;", want: []string{"WHERE clause is required for UPDATE statement."}},
		{
			engine: storepb.Engine_POSTGRES, rule: storepb.SQLReviewRule_STATEMENT_WHERE_DISALLOW_FUNCTIONS_AND_CALCULATIONS, user: "alice",
			schema:    schemas(`"$user", public`, &metadatapb.SchemaMetadata{Name: "public"}, &metadatapb.SchemaMetadata{Name: "alice", Tables: []*metadatapb.TableMetadata{table("t", &metadatapb.IndexMetadata{Name: "i", Expressions: []string{"name"}})}}),
			statement: "SELECT * FROM t WHERE UPPER(name) = 'X';",
			want:      []string{`Function "UPPER" is applied to indexed column "name" in the WHERE clause, which prevents index usage`},
		},
		{
			engine: storepb.Engine_POSTGRES, rule: storepb.SQLReviewRule_TABLE_REQUIRE_PK,
			schema:    schemas("app, public", &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{table("t", pk)}}, &metadatapb.SchemaMetadata{Name: "app", Tables: []*metadatapb.TableMetadata{table("t")}}),
			statement: "DROP TABLE app.t; ALTER TABLE t DROP CONSTRAINT t_pkey;",
			want:      []string{`Table "public"."t" requires PRIMARY KEY, related statement: "ALTER TABLE t DROP CONSTRAINT t_pkey"`},
		},
		{engine: storepb.Engine_POSTGRES, rule: backup, schema: schemas("", &metadatapb.SchemaMetadata{Name: "public"}), statement: "DELETE FROM t WHERE id = 1;", want: []string{`Need schema "bbdataarchive" to do prior backup but it does not exist`}},
		{engine: storepb.Engine_POSTGRES, rule: backup, schema: schemas("", &metadatapb.SchemaMetadata{Name: "bbdataarchive"}), statement: "DELETE FROM t WHERE id = 1;"},
		{engine: storepb.Engine_MARIADB, rule: backup, databases: "bbdataarchive", statement: "CREATE SEQUENCE s;\nDELETE FROM t WHERE id = 1 RETURNING id;", want: []string{"Prior backup cannot deal with mixed DDL and DML statements"}},
		{engine: storepb.Engine_TIDB, rule: backup, statement: "UPDATE t SET id = 1 WHERE id = 2;", want: []string{`Need database "bbdataarchive" to do prior backup but it does not exist`}},
		{engine: storepb.Engine_TIDB, rule: backup, databases: "bbdataarchive", statement: "UPDATE t SET id = 1 WHERE id = 2;\nDELETE FROM t WHERE id = 3;", want: []string{`Prior backup cannot handle mixed DML statements on the same table "test.t"`}},
		{engine: storepb.Engine_TIDB, rule: backup, databases: "bbdataarchive", statement: "UPDATE t SET id = 1 WHERE id = 2; -- " + strings.Repeat("x", 2*1024*1024), want: []string{"The size of the SQL statements exceeds the maximum limit of 2097152 bytes for backup"}},
		{engine: storepb.Engine_MSSQL, rule: backup, schema: dbo, databases: "bbdataarchive", statement: "UPDATE p SET id = 1 FROM dbo.t AS p WHERE p.id = 1;\nDELETE p FROM dbo.t AS p WHERE p.id = 1;", want: []string{`The statement type is not the same for all statements on the same table "test.dbo.t"`}},
		{engine: storepb.Engine_ORACLE, rule: backup, schema: long, databases: "BBDATAARCHIVE", statement: "UPDATE t SET ID = 1 WHERE ID = 2;", want: []string{`Prior backup cannot copy table "test"."T": column(s) "PAYLOAD" use the LONG/LONG RAW type, which CREATE TABLE AS SELECT does not support (ORA-00997). Disable prior backup for this issue or migrate the column type`}},
		{engine: storepb.Engine_ORACLE, rule: backup, schema: long, databases: "BBDATAARCHIVE", statement: `UPDATE "t" SET ID = 1 WHERE ID = 2;`},
		{engine: storepb.Engine_ORACLE, rule: backup, schema: long, databases: "bbdataarchive", statement: `UPDATE "t" SET ID = 1 WHERE ID = 2;`, want: []string{`Need database "BBDATAARCHIVE" to do prior backup but it does not exist`}},
		{engine: storepb.Engine_MYSQL, rule: storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK, statement: "CREATE TABLE t (id INT);", want: []string{"Table `t` already exists"}},
	} {
		schema := tc.schema
		if schema == nil {
			schema = one
		}
		snapshot := func() *model.DatabaseMetadata {
			return model.NewDatabaseMetadata(proto.CloneOf(schema), nil, nil, tc.engine, true)
		}
		rule := &storepb.SQLReviewRule{Type: tc.rule, Level: warning, Engine: tc.engine, Payload: tc.payload.GetPayload()}
		advices, err := SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, []*storepb.SQLReviewRule{rule}, Context{
			DBType:                tc.engine,
			OriginalMetadata:      snapshot(),
			FinalMetadata:         snapshot(),
			CurrentDatabase:       "test",
			DBSchema:              schema,
			IsObjectCaseSensitive: true,
			EnablePriorBackup:     true,
			SessionUser:           tc.user,
			NoAppendBuiltin:       true,
			ListDatabaseNamesFunc: func(context.Context) ([]string, error) { return []string{tc.databases}, nil },
		})
		require.NoError(t, err)
		var got []string
		for _, a := range advices {
			got = append(got, a.Content)
		}
		require.Equal(t, tc.want, got, "%v %v %.60q", tc.engine, tc.rule, tc.statement)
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
	lists := func(names ...string) func(context.Context) ([]string, error) {
		return func(context.Context) ([]string, error) { return names, nil }
	}
	for _, tc := range []struct {
		name      string
		rule      *storepb.SQLReviewRule
		statement string
		checkCtx  Context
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
			statement: "ALTER TABLE t DROP COLUMN c;", checkCtx: Context{CurrentDatabase: "db"},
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
			statement: "ALTER TABLE t\nADD COLUMN c INT;", checkCtx: Context{DBSchema: withTable, CurrentDatabase: "db", IsObjectCaseSensitive: true},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.AdviseOnlineMigration), Title: "ADVICE_ONLINE_MIGRATION",
				Content:       `Estimated table row count of "db.t" is 1000 exceeding the set value 5. Consider using online migration for this statement`,
				StartPosition: &storepb.Position{Line: 1}, EndPosition: &storepb.Position{Line: 2},
			}},
		},
		{
			name: "online migration without its database", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, 5),
			statement: "ALTER TABLE t ADD COLUMN c INT;", checkCtx: Context{DBSchema: withTable, EnableGhost: true, ListDatabaseNamesFunc: lists("db")},
			want: []*storepb.Advice{{
				Status: storepb.Advice_ERROR, Code: int32(code.DatabaseNotExists), Title: "ADVICE_ONLINE_MIGRATION",
				Content: `Needs database "bbdataarchive" to save temporary data for online migration but it does not exist`,
			}},
		},
		{
			name: "online migration with its database", rule: liveRule(storepb.Engine_MYSQL, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, 5),
			statement: "ALTER TABLE t ADD COLUMN c INT;", checkCtx: Context{DBSchema: withTable, EnableGhost: true, ListDatabaseNamesFunc: lists("bbdataarchive")},
		},
		{
			name: "the owner role in tenant mode", rule: liveRule(storepb.Engine_POSTGRES, storepb.SQLReviewRule_STATEMENT_OBJECT_OWNER_CHECK, 0),
			statement: "CREATE SCHEMA s;", checkCtx: Context{DBSchema: withTable, TenantMode: true}, conn: &liveConn{}, prober: func(c *liveConn) db.Prober { return c },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkCtx := tc.checkCtx
			checkCtx.DBType = tc.rule.Engine
			checkCtx.NoAppendBuiltin = true
			if tc.prober != nil {
				checkCtx.Prober = tc.prober(tc.conn)
			}
			got, err := SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, []*storepb.SQLReviewRule{tc.rule}, checkCtx)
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

// TestTemplateAdvisorRegistrations holds every rule of the frontend's SQL review templates to a
// registered advisor (BYT-8388). An unregistered one is removed from the template, with a
// migration for the configs holding it, or implemented in omni.
func TestTemplateAdvisorRegistrations(t *testing.T) {
	type rule struct {
		Type   string `yaml:"type"`
		Engine string `yaml:"engine"`
	}
	for _, file := range []string{"sql-review.prod.yaml", "sql-review.dev.yaml", "sql-review-schema.yaml"} {
		data, err := os.ReadFile(filepath.Join("../../../frontend/src/types", file))
		require.NoError(t, err)
		var rules []rule
		if file == "sql-review-schema.yaml" {
			require.NoError(t, yaml.Unmarshal(data, &rules))
		} else {
			var template struct {
				RuleList []rule `yaml:"ruleList"`
			}
			require.NoError(t, yaml.Unmarshal(data, &template))
			rules = template.RuleList
		}
		require.NotEmpty(t, rules)
		for _, r := range rules {
			if r.Type == "" || r.Engine == "" || r.Type == "BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE" {
				continue
			}
			ruleType, ok := storepb.SQLReviewRule_Type_value[strings.TrimPrefix(r.Type, "storepb.SQLReviewRule_")]
			require.True(t, ok, "%s: unknown rule type %s", file, r.Type)
			engine := storepb.Engine(storepb.Engine_value[r.Engine])
			reviewer, _ := base.Capability[v1review.Reviewer](engine)
			require.True(t, hasRule(reviewer, engine, storepb.SQLReviewRule_Type(ruleType)), "%s: %s has no rule %s", file, r.Engine, r.Type)
		}
	}
}

// A statement over the maximum size is reported without being parsed, at the size and level of
// the rule for its engine, or else of the builtin one.
func TestSQLReviewCheckMaximumSQLSize(t *testing.T) {
	large := strings.Repeat("not sql\n", common.MaxSheetCheckSize/len("not sql\n")+1)
	size := func(engine storepb.Engine, level storepb.SQLReviewRule_Level, number int) *storepb.SQLReviewRule {
		return &storepb.SQLReviewRule{
			Type: storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE, Level: level, Engine: engine,
			Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: int32(number)}},
		}
	}
	for _, tc := range []struct {
		name      string
		engine    storepb.Engine
		statement string
		rules     []*storepb.SQLReviewRule
		noBuiltin bool
		want      storepb.Advice_Status
	}{
		{name: "configured", engine: storepb.Engine_ORACLE, statement: "not sql, 10 bytes", rules: []*storepb.SQLReviewRule{size(storepb.Engine_ORACLE, storepb.SQLReviewRule_ERROR, 10)}, noBuiltin: true, want: storepb.Advice_ERROR},
		{name: "builtin", engine: storepb.Engine_ORACLE, statement: large, want: storepb.Advice_WARNING},
		{name: "another engine's size", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_MYSQL, storepb.SQLReviewRule_ERROR, len(large)+1)}, want: storepb.Advice_WARNING},
		{name: "another engine's rules", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{{Type: storepb.SQLReviewRule_STATEMENT_DISALLOW_LIMIT, Level: storepb.SQLReviewRule_ERROR, Engine: storepb.Engine_MYSQL}}, want: storepb.Advice_WARNING},
		{name: "no engine's size", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_ENGINE_UNSPECIFIED, storepb.SQLReviewRule_WARNING, len(large)+1), size(storepb.Engine_POSTGRES, storepb.SQLReviewRule_ERROR, 10)}, noBuiltin: true, want: storepb.Advice_ERROR},
		{name: "under the configured size", engine: storepb.Engine_ORACLE, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_ORACLE, storepb.SQLReviewRule_ERROR, len(large)+1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			advices, err := SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, tc.rules, Context{DBType: tc.engine, NoAppendBuiltin: tc.noBuiltin})
			require.NoError(t, err)
			require.NotEmpty(t, advices)
			require.Equal(t, tc.want != storepb.Advice_STATUS_UNSPECIFIED, advices[0].Code == int32(code.StatementExceedMaximumSQLSize))
			if tc.want != storepb.Advice_STATUS_UNSPECIFIED {
				require.Len(t, advices, 1)
				require.Equal(t, tc.want, advices[0].Status)
				require.Equal(t, "BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE", advices[0].Title)
				require.Contains(t, advices[0].Content, "exceeds the maximum SQL size")
			}
		})
	}
}

func TestSQLReviewCheckSkipsEngineUnspecifiedRule(t *testing.T) {
	adviceList, err := SQLReviewCheck(context.Background(), sheet.NewManager(), "COMMIT;", []*storepb.SQLReviewRule{
		{Type: storepb.SQLReviewRule_STATEMENT_DISALLOW_COMMIT, Level: storepb.SQLReviewRule_ERROR, Engine: storepb.Engine_ENGINE_UNSPECIFIED},
	}, Context{DBType: storepb.Engine_POSTGRES, NoAppendBuiltin: true})
	require.NoError(t, err)
	require.Empty(t, adviceList)
}

func TestBuiltinRules(t *testing.T) {
	backup := storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
	walk := storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK
	offered := map[storepb.Engine][]storepb.SQLReviewRule_Type{
		storepb.Engine_MYSQL: {backup, walk}, storepb.Engine_MARIADB: {backup, walk}, storepb.Engine_TIDB: {backup, walk}, storepb.Engine_POSTGRES: {backup, walk},
		storepb.Engine_OCEANBASE: {walk}, storepb.Engine_MSSQL: {backup}, storepb.Engine_ORACLE: {backup},
	}
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		rules := GetBuiltinRules(engine)
		require.Equal(t, storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE, rules[0].Type)
		require.Equal(t, int32(common.MaxSheetCheckSize), rules[0].GetNumberPayload().Number)
		var got []storepb.SQLReviewRule_Type
		for _, rule := range rules {
			require.Equal(t, storepb.SQLReviewRule_WARNING, rule.Level)
			require.Equal(t, engine, rule.Engine)
			got = append(got, rule.Type)
		}
		require.ElementsMatch(t, offered[engine], got[1:], engine)

		// Review is offered for exactly the engines with rules, and a plan check skips it without the second list.
		_, reviewed := base.Capability[v1review.Reviewer](engine)
		require.Equal(t, reviewed, engines.Supports(engine, engines.SQLReview), engine)
		require.True(t, !reviewed || engines.Supports(engine, engines.StatementAdvise), engine)
	}
}

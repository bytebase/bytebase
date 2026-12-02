package advisor_test

import (
	"context"
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/store/model"
)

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
		advices, err := advisor.SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, []*storepb.SQLReviewRule{rule}, advisor.Context{
			DBType:                tc.engine,
			OriginalMetadata:      snapshot(),
			FinalMetadata:         snapshot(),
			CurrentDatabase:       "test",
			DBSchema:              schema,
			IsObjectCaseSensitive: true,
			EnablePriorBackup:     true,
			SessionUser:           tc.user,
			NoAppendBuiltin:       true,
			ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) { return []string{tc.databases}, nil },
		})
		require.NoError(t, err)
		var got []string
		for _, a := range advices {
			got = append(got, a.Content)
		}
		require.Equal(t, tc.want, got, "%v %v %.60q", tc.engine, tc.rule, tc.statement)
	}
}

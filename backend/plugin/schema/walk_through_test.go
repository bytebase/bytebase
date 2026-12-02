package schema_test

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/plugin/schema"
	"github.com/bytebase/bytebase/backend/store/model"
)

func walkThrough(t *testing.T, engine storepb.Engine, statement string) (*model.DatabaseMetadata, *storepb.Advice) {
	t.Helper()
	state := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "test"}, nil, nil, engine, true)
	stmts, _ := sheet.NewManager().GetStatementsForChecks(engine, statement)
	advice := schema.WalkThroughWithContext(context.Background(), engine, schema.WalkThroughContext{RawSQL: statement}, state, base.ExtractASTs(stmts))
	return state, advice
}

// TestWalkThroughAdvice pins the advice each engine's walk-through finding
// becomes: omni pins the catalog error, Bytebase maps its code.
func TestWalkThroughAdvice(t *testing.T) {
	for _, tc := range []struct {
		engine      storepb.Engine
		statement   string
		wantCode    code.Code
		wantContent string
	}{
		{storepb.Engine_MYSQL, "CREATE TABLE `test`.`t1` (a INT); CREATE TABLE `other`.`t1` (a INT); RENAME TABLE `other`.`t1` TO `other`.`t2`;", code.NotCurrentDatabase, "Database `other` is not the current database `test`"},
		{storepb.Engine_MYSQL, "CREATE TABLE t1(a GEOMETRY); CREATE SPATIAL INDEX sk1 ON t1 (a);", code.SpatialIndexKeyNullable, "All parts of a SPATIAL index must be NOT NULL"},
		{storepb.Engine_MYSQL, "CREATE TABLE t1(a INT NOT NULL DEFAULT NULL);", code.InvalidColumnDefault, "Invalid default value for column `a`"},
		{storepb.Engine_MYSQL, "CREATE TABLE t1(a INT AUTO_INCREMENT, b INT AUTO_INCREMENT);", code.AutoIncrementExists, "Incorrect table definition; there can be only one auto column and it must be defined as a key"},
		{storepb.Engine_MYSQL, "CREATE TABLE t1(a INT ON UPDATE NOW());", code.OnUpdateColumnNotDatetimeOrTimestamp, "Invalid ON UPDATE clause for 'a' column"},
		{storepb.Engine_MARIADB, "CREATE TABLE t (a INT); CREATE TABLE t (a INT);", code.TableExists, ""},
		{storepb.Engine_MARIADB, "CREATE SEQUENCE other_db.seq START WITH 1;", code.NotCurrentDatabase, ""},
		{storepb.Engine_TIDB, "CREATE TABLE t(a INT); CREATE TABLE IF NOT EXISTS t AS SELECT 1 AS a;", code.DDLSimulationFailed, "'CREATE TABLE ... SELECT' is not implemented yet"},
		{storepb.Engine_TIDB, "CREATE TABLE t as select * from t1;", code.DDLSimulationFailed, "'CREATE TABLE ... SELECT' is not implemented yet"},
		{storepb.Engine_TIDB, "-- comment\nDROP DATABASE test;\nCREATE TABLE t(a int);", code.DatabaseIsDeleted, "Database `test` is deleted"},
		{storepb.Engine_TIDB, "CREATE DATABASE other;", code.NotCurrentDatabase, "Database `other` is not the current database `test`"},
		{storepb.Engine_TIDB, "CREATE TABLE t(a INT NOT NULL DEFAULT NULL);", code.InvalidColumnDefault, "Invalid default value for column `a`"},
		{storepb.Engine_TIDB, "CREATE TABLE t(a int); DROP INDEX nonexistent on t;", code.IndexNotExists, "Index `nonexistent` does not exist"},
		{storepb.Engine_TIDB, "CREATE TABLE t(a int); ALTER TABLE t ADD COLUMN a int;", code.ColumnExists, "Column `a` already exists"},
		{storepb.Engine_TIDB, "CREATE TABLE t(a int); CREATE INDEX idx_a ON t(a); CREATE INDEX idx_a ON t(a);", code.IndexExists, "Index `idx_a` already exists"},
		{storepb.Engine_TIDB, "DROP TABLE t1, t2;", code.TableNotExists, "Table `t1` does not exist"},
		{storepb.Engine_TIDB, "CREATE TABLE t(a varchar(10)); CREATE FULLTEXT INDEX ft ON t(a);", code.DDLSimulationFailed, "FULLTEXT and SPATIAL index is not supported"},
		{storepb.Engine_POSTGRES, "CREATE TABLE t_default_column(a int, b int DEFAULT a);", code.DDLSimulationFailed, ""},
	} {
		t.Run(tc.engine.String()+"/"+tc.statement, func(t *testing.T) {
			_, advice := walkThrough(t, tc.engine, tc.statement)
			require.NotNil(t, advice)
			require.Equal(t, tc.wantCode.Int32(), advice.Code)
			if tc.wantContent != "" {
				require.Equal(t, tc.wantContent, advice.Content)
			}
		})
	}
}

func TestWalkThroughMovesATableToAnotherDatabase(t *testing.T) {
	state, advice := walkThrough(t, storepb.Engine_MYSQL, "CREATE TABLE t1(a INT); ALTER TABLE t1 RENAME TO other.t1;")
	require.Nil(t, advice)
	require.Empty(t, state.GetSchemaMetadata("").GetProto().GetTables())
}

func TestWalkThroughRestoresTheConfiguredSearchPath(t *testing.T) {
	state := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:       "postgres",
		SearchPath: `public, app`,
		Schemas:    []*metadatapb.SchemaMetadata{{Name: "app"}, {Name: "public"}},
	}, nil, nil, storepb.Engine_POSTGRES, true)
	advice := schema.WalkThroughWithContext(context.Background(), storepb.Engine_POSTGRES, schema.WalkThroughContext{
		RawSQL: `SET search_path TO app; SET search_path TO DEFAULT; CREATE TABLE default_target (id int);`,
	}, state, nil)
	require.Nil(t, advice)
	require.NotNil(t, state.GetSchemaMetadata("public").GetTable("default_target"))
	require.Nil(t, state.GetSchemaMetadata("app").GetTable("default_target"))
}

func TestWalkThroughKeepsTheDatabaseConfig(t *testing.T) {
	cfg := &storepb.DatabaseConfig{Name: "postgres"}
	state := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "postgres",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "public",
			Tables: []*metadatapb.TableMetadata{{
				Name: "test", Owner: "alice",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer", Position: 1}},
			}},
		}},
	}, nil, cfg, storepb.Engine_POSTGRES, true)
	advice := schema.WalkThroughWithContext(context.Background(), storepb.Engine_POSTGRES, schema.WalkThroughContext{RawSQL: `ALTER TABLE public.test OWNER TO bob;`}, state, nil)
	require.Nil(t, advice)
	require.Equal(t, "bob", state.GetSchemaMetadata("public").GetTable("test").GetProto().GetOwner())
	require.Equal(t, cfg, state.GetConfig())
	require.True(t, state.GetIsObjectCaseSensitive())
}

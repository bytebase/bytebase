package schema

import (
	"context"
	"strings"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

// The SDL Bytebase exports passes the check of the declarative release it feeds.
func TestCheckSDL(t *testing.T) {
	meta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:       "app",
		Extensions: []*metadatapb.ExtensionMetadata{{Name: "pg_trgm", Schema: "public", Version: "1.6"}},
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "public",
			Tables: []*metadatapb.TableMetadata{{
				Name: "t(", RowLevelSecurity: true,
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}},
			}},
		}},
	}, nil, nil, storepb.Engine_POSTGRES, true)
	sdl, err := MetadataToSDL(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)
	require.Contains(t, sdl, "ENABLE ROW LEVEL SECURITY")
	require.Equal(t, [][]*storepb.Advice{nil}, CheckSDL(storepb.Engine_POSTGRES, []omnianalysis.SDLFile{{Text: sdl}}))

	advices := CheckSDL(storepb.Engine_MYSQL, []omnianalysis.SDLFile{{Path: "a", Text: "CREATE TABLE t (id INT);"}, {Path: "b", Text: "CREATE TABLE u (id INT);\nGRANT SELECT ON *.* TO 'x'@'%';"}})
	require.Len(t, advices, 2)
	require.Empty(t, advices[0])
	require.Len(t, advices[1], 1)
	require.Contains(t, advices[1][0].Content, "Statement type 'STATEMENT_TYPE_UNSPECIFIED' is not allowed in SDL files.")
	advices[1][0].Content = ""
	require.Equal(t, &storepb.Advice{
		Status: storepb.Advice_ERROR, Code: int32(code.StatementDisallowedInSDL), Title: "Disallowed statement in SDL file", StartPosition: &storepb.Position{Line: 2},
	}, advices[1][0])
}

func TestSDLDropAdvices(t *testing.T) {
	table := func(name string) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{Name: name, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}}
	}
	for _, engine := range []storepb.Engine{storepb.Engine_POSTGRES, storepb.Engine_COCKROACHDB} {
		meta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{table("t")},
			Functions: []*metadatapb.FunctionMetadata{{
				Name: "calc", Signature: "calc()",
				Definition: "CREATE FUNCTION public.calc() RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;",
			}},
		}}}, nil, nil, engine, false)
		sdl, err := MetadataToSDL(engine, meta)
		require.NoError(t, err)
		advices, err := SDLDropAdvices(engine, sdl, meta, "")
		require.NoError(t, err)
		require.Empty(t, advices, engine)
		advices, err = SDLDropAdvices(engine, strings.ReplaceAll(sdl, `"t"`, `"u"`), meta, "")
		require.NoError(t, err)
		require.Equal(t, []*storepb.Advice{{
			Status: storepb.Advice_WARNING, Code: int32(code.SDLDropOperation), Title: "DROP operation detected",
			Content: "Dropping table 'public.t' will result in data loss.",
		}}, advices, engine)
	}
	// MySQL's version is one the declarative path refuses.
	advices, err := SDLDropAdvices(storepb.Engine_MYSQL, "", nil, "5.7.44")
	require.NoError(t, err)
	require.Len(t, advices, 1)
	require.Equal(t, storepb.Advice_ERROR, advices[0].Status)
	require.Equal(t, int32(code.Unsupported), advices[0].Code)
}

func TestWalkThrough(t *testing.T) {
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		want      *storepb.Advice
	}{
		{storepb.Engine_MYSQL, "CREATE TABLE t1 (a INT);\nDROP TABLE t2;", &storepb.Advice{
			Status: storepb.Advice_ERROR, Code: int32(code.TableNotExists), Title: "Table `t2` does not exist", Content: "Table `t2` does not exist", StartPosition: &storepb.Position{Line: 2},
		}},
		{storepb.Engine_TIDB, "CREATE TABLE t (a INT);\nDROP DATABASE test;", &storepb.Advice{
			Status: storepb.Advice_WARNING, Code: int32(code.DatabaseIsDeleted), Title: "Database `test` is deleted", Content: "Database `test` is deleted", StartPosition: &storepb.Position{Line: 1, Column: 24},
		}},
	} {
		state := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "test"}, nil, nil, tc.engine, true)
		stmts, _ := sheet.NewManager().GetStatementsForChecks(tc.engine, tc.statement)
		require.Equal(t, tc.want, WalkThrough(context.Background(), tc.engine, tc.statement, "", state, base.ExtractASTs(stmts)))
	}
	require.Nil(t, WalkThrough(context.Background(), storepb.Engine_ORACLE, "DROP TABLE t", "", nil, nil))

	cfg := &storepb.DatabaseConfig{Name: "postgres"}
	state := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "postgres",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{{Name: "test", Owner: "alice", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer", Position: 1}}}},
		}},
	}, nil, cfg, storepb.Engine_POSTGRES, true)
	require.Nil(t, WalkThrough(context.Background(), storepb.Engine_POSTGRES, `ALTER TABLE public.test OWNER TO bob;`, "", state, nil))
	require.Equal(t, "bob", state.GetSchemaMetadata("public").GetTable("test").GetProto().GetOwner())
	require.Equal(t, cfg, state.GetConfig())
	require.True(t, state.GetIsObjectCaseSensitive())
}

// A MariaDB schema text is read as MariaDB's, not MySQL's.
func TestGetDatabaseMetadataOfAMariaDBText(t *testing.T) {
	metadata, err := GetDatabaseMetadata(storepb.Engine_MARIADB, "CREATE SEQUENCE s;")
	require.NoError(t, err)
	require.Len(t, metadata.GetSchemas()[0].GetSequences(), 1)
}

func TestUnsupportedEngineErrors(t *testing.T) {
	const missing = storepb.Engine(99913)

	_, err := GetSchemaDefinition(missing, &metadatapb.SchemaMetadata{})
	require.EqualError(t, err, "engine 99913 is not supported")

	_, err = GetDatabaseMetadata(missing, "")
	require.EqualError(t, err, "engine 99913 is not supported")

	_, err = GetMultiFileDatabaseDefinition(missing, GetDefinitionContext{}, &metadatapb.DatabaseSchemaMetadata{})
	require.EqualError(t, err, "engine 99913 is not supported for multi-file database definition")

	_, err = SDLDropAdvices(missing, "", nil, "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL drop advices")

	_, err = DiffSDLMigration(missing, "", "", "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL diff migration")

	_, err = DiffMigration(missing, nil, nil)
	require.EqualError(t, err, "engine 99913 is not supported")
}

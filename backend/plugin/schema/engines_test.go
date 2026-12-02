package schema_test

import (
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
	"github.com/bytebase/bytebase/backend/store/model"
)

// TestEngineCapabilities pins which schema capabilities each engine offers.
func TestEngineCapabilities(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{Name: "d", Schemas: []*metadatapb.SchemaMetadata{{Name: "s"}}}
	capabilities := map[string]func(storepb.Engine) error{
		"database": func(e storepb.Engine) error {
			_, err := schema.GetDatabaseDefinition(e, schema.GetDefinitionContext{}, meta)
			return err
		},
		"multi-file": func(e storepb.Engine) error {
			_, err := schema.GetMultiFileDatabaseDefinition(e, schema.GetDefinitionContext{}, meta)
			return err
		},
		"schema": func(e storepb.Engine) error {
			_, err := schema.GetSchemaDefinition(e, &metadatapb.SchemaMetadata{Name: "s"})
			return err
		},
		"table": func(e storepb.Engine) error {
			_, err := schema.GetTableDefinition(e, "s", &metadatapb.TableMetadata{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "c", Type: "int"}}}, nil)
			return err
		},
		"view": func(e storepb.Engine) error {
			_, err := schema.GetViewDefinition(e, "s", &metadatapb.ViewMetadata{Name: "v", Definition: "SELECT 1"})
			return err
		},
		"materialized view": func(e storepb.Engine) error {
			_, err := schema.GetMaterializedViewDefinition(e, "s", &metadatapb.MaterializedViewMetadata{Name: "v", Definition: "SELECT 1"})
			return err
		},
		"function": func(e storepb.Engine) error {
			_, err := schema.GetFunctionDefinition(e, "s", &metadatapb.FunctionMetadata{Name: "f"})
			return err
		},
		"procedure": func(e storepb.Engine) error {
			_, err := schema.GetProcedureDefinition(e, "s", &metadatapb.ProcedureMetadata{Name: "p"})
			return err
		},
		"sequence": func(e storepb.Engine) error {
			_, err := schema.GetSequenceDefinition(e, "s", &metadatapb.SequenceMetadata{Name: "q", Start: "1", Increment: "1"})
			return err
		},
		"metadata": func(e storepb.Engine) error {
			_, err := schema.GetDatabaseMetadata(e, "")
			return err
		},
		"metadata migration": func(e storepb.Engine) error {
			_, err := schema.DiffMigration(e, nil, nil)
			return err
		},
		"SDL migration": func(e storepb.Engine) error {
			_, err := schema.DiffSDLMigration(e, "", "", "")
			return err
		},
		"SDL drop advices": func(e storepb.Engine) error {
			_, err := schema.SDLDropAdvices(e, "", nil, "")
			return err
		},
	}
	postgresFamily := []string{"database", "multi-file", "schema", "table", "view", "materialized view", "function", "sequence", "metadata migration", "SDL migration", "SDL drop advices"}
	for engine, want := range map[storepb.Engine][]string{
		storepb.Engine_POSTGRES:    postgresFamily,
		storepb.Engine_COCKROACHDB: postgresFamily,
		storepb.Engine_MYSQL:       {"database", "multi-file", "table", "view", "function", "procedure", "metadata", "metadata migration", "SDL migration", "SDL drop advices"},
		storepb.Engine_MARIADB:     {"database", "table", "view", "function", "procedure", "sequence", "metadata", "metadata migration"},
		storepb.Engine_OCEANBASE:   {"database", "table", "view", "function", "procedure", "metadata", "metadata migration"},
		storepb.Engine_TIDB:        {"database", "table", "view", "function", "procedure", "metadata", "metadata migration"},
		storepb.Engine_ORACLE:      {"database", "table", "view", "materialized view", "function", "procedure", "metadata", "metadata migration"},
		storepb.Engine_MSSQL:       {"database", "table", "view", "function", "procedure", "metadata", "metadata migration"},
		storepb.Engine_REDSHIFT:    {"database", "table", "view"},
		storepb.Engine_CLICKHOUSE:  {"database", "table", "view"},
		storepb.Engine_TRINO:       {"database"},
		storepb.Engine_SNOWFLAKE:   nil,
	} {
		var got []string
		for name, call := range capabilities {
			if err := call(engine); err == nil || !strings.Contains(err.Error(), "is not supported") {
				got = append(got, name)
			}
		}
		require.ElementsMatch(t, want, got, engine.String())
	}

	for _, engine := range []storepb.Engine{storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB, storepb.Engine_ORACLE, storepb.Engine_MSSQL} {
		state, advice := walkThrough(t, engine, "CREATE TABLE t (a INT);")
		require.Nil(t, advice, engine.String())
		offered := engine != storepb.Engine_ORACLE && engine != storepb.Engine_MSSQL
		require.Equal(t, offered, len(state.GetProto().GetSchemas()) > 0, engine.String())
	}
}

// TestMySQLFamilyDefinitions pins the dump text of each object kind, which
// omni pins only for some kinds.
func TestMySQLFamilyDefinitions(t *testing.T) {
	table := &metadatapb.TableMetadata{
		Name: "t",
		Columns: []*metadatapb.ColumnMetadata{
			{Name: "id", Type: "int"},
			{Name: "name", Type: "varchar(64)", Nullable: true, Default: "'anon'"},
		},
		Indexes: []*metadatapb.IndexMetadata{
			{Name: "PRIMARY", Expressions: []string{"id"}, Primary: true, Unique: true},
		},
	}
	const tableDDL = "--\n" +
		"-- Table structure for `t`\n" +
		"--\n" +
		"CREATE TABLE `t` (\n" +
		"  `id` int NOT NULL,\n" +
		"  `name` varchar(64) DEFAULT 'anon',\n" +
		"  PRIMARY KEY (`id`)\n" +
		");\n\n"
	const procedureDDL = "--\n-- Procedure structure for `p`\n--\nDELIMITER ;;\nCREATE PROCEDURE `p`() BEGIN END;;\nDELIMITER ;\n\n"
	for _, engine := range []storepb.Engine{storepb.Engine_MARIADB, storepb.Engine_OCEANBASE} {
		for _, tc := range []struct {
			name string
			want string
			get  func() (string, error)
		}{
			{
				name: "table",
				want: tableDDL,
				get:  func() (string, error) { return schema.GetTableDefinition(engine, "", table, nil) },
			},
			{
				name: "view",
				want: "--\n-- View structure for `v`\n--\nCREATE OR REPLACE VIEW `v` AS SELECT `id` FROM `t`;\n\n",
				get: func() (string, error) {
					return schema.GetViewDefinition(engine, "", &metadatapb.ViewMetadata{Name: "v", Definition: "SELECT `id` FROM `t`"})
				},
			},
			{
				name: "function",
				want: "--\n-- Function structure for `f`\n--\nDELIMITER ;;\nCREATE FUNCTION `f`() RETURNS int RETURN 1;;\nDELIMITER ;\n\n",
				get: func() (string, error) {
					return schema.GetFunctionDefinition(engine, "", &metadatapb.FunctionMetadata{Name: "f", Definition: "CREATE FUNCTION `f`() RETURNS int RETURN 1"})
				},
			},
			{
				name: "procedure",
				want: procedureDDL,
				get: func() (string, error) {
					return schema.GetProcedureDefinition(engine, "", &metadatapb.ProcedureMetadata{Name: "p", Definition: "CREATE PROCEDURE `p`() BEGIN END"})
				},
			},
			{
				name: "database",
				want: tableDDL,
				get: func() (string, error) {
					return schema.GetDatabaseDefinition(engine, schema.GetDefinitionContext{}, &metadatapb.DatabaseSchemaMetadata{
						Name:    "db",
						Schemas: []*metadatapb.SchemaMetadata{{Name: "", Tables: []*metadatapb.TableMetadata{table}}},
					})
				},
			},
		} {
			t.Run(engine.String()+"/"+tc.name, func(t *testing.T) {
				definition, err := tc.get()
				require.NoError(t, err)
				require.Equal(t, tc.want, definition)
			})
		}
	}

	sequence, err := schema.GetSequenceDefinition(storepb.Engine_MARIADB, "", &metadatapb.SequenceMetadata{
		Name: "s", Start: "10", Increment: "2", MinValue: "1", MaxValue: "100", CacheSize: "5", Cycle: true,
	})
	require.NoError(t, err)
	require.Equal(t, "--\n-- Sequence structure for `s`\n--\nCREATE SEQUENCE `s` start with 10 minvalue 1 maxvalue 100 increment by 2 cache 5 cycle;\n\n", sequence)

	function, err := schema.GetFunctionDefinition(storepb.Engine_TIDB, "", &metadatapb.FunctionMetadata{Name: "f", Definition: "CREATE FUNCTION `f`() RETURNS int RETURN 1"})
	require.NoError(t, err)
	require.Contains(t, function, "CREATE FUNCTION `f`() RETURNS int RETURN 1;;")
	procedure, err := schema.GetProcedureDefinition(storepb.Engine_TIDB, "", &metadatapb.ProcedureMetadata{Name: "p", Definition: "CREATE PROCEDURE `p`() BEGIN END"})
	require.NoError(t, err)
	require.Contains(t, procedure, "CREATE PROCEDURE `p`() BEGIN END;;")
}

func TestMultiFileDatabaseDefinition(t *testing.T) {
	result, err := schema.GetMultiFileDatabaseDefinition(storepb.Engine_MYSQL, schema.GetDefinitionContext{SkipBackupSchema: true}, &metadatapb.DatabaseSchemaMetadata{
		Name: "app",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{
				Name:    "audit_log",
				Engine:  "InnoDB",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Position: 1, Type: "int"}},
			}},
			Views: []*metadatapb.ViewMetadata{{
				Name:       "recent_audit",
				Definition: "select `audit_log`.`id` AS `id` from `audit_log`",
			}},
		}},
	})
	require.NoError(t, err)
	require.Len(t, result.Files, 2)
	byName := make(map[string]string, len(result.Files))
	for _, f := range result.Files {
		byName[f.Name] = f.Content
	}
	require.Contains(t, byName["tables/audit_log.sql"], "CREATE TABLE `audit_log`")
	require.Contains(t, byName["views/recent_audit.sql"], "CREATE OR REPLACE VIEW `recent_audit`")

	empty, err := schema.GetMultiFileDatabaseDefinition(storepb.Engine_MYSQL, schema.GetDefinitionContext{}, &metadatapb.DatabaseSchemaMetadata{})
	require.NoError(t, err)
	require.Empty(t, empty.Files)
}

func TestTiDBDatabaseMetadataOfEmptyAndInvalidText(t *testing.T) {
	meta, err := schema.GetDatabaseMetadata(storepb.Engine_TIDB, "  \n")
	require.NoError(t, err)
	require.Empty(t, meta.Schemas)

	_, err = schema.GetDatabaseMetadata(storepb.Engine_TIDB, "CREATE TABLE (")
	require.Error(t, err)
}

func TestSDLDropAdvicesOfAnUnchangedSchema(t *testing.T) {
	for _, engine := range []storepb.Engine{storepb.Engine_POSTGRES, storepb.Engine_COCKROACHDB} {
		meta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name: "app",
			Schemas: []*metadatapb.SchemaMetadata{{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "users",
					Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}, {Name: "bio", Type: "text", Nullable: true}},
				}},
				Functions: []*metadatapb.FunctionMetadata{{
					Name: "calc", Signature: "calc()",
					Definition: "CREATE FUNCTION public.calc() RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;",
				}},
			}},
		}, nil, nil, engine, false)
		sdl, err := schema.MetadataToSDL(engine, meta)
		require.NoError(t, err)
		advices, err := schema.SDLDropAdvices(engine, sdl, meta, "")
		require.NoError(t, err, engine.String())
		require.Empty(t, advices, engine.String())
	}
}

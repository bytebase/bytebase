package parser

import (
	"context"
	"strings"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// The SDL Bytebase exports passes the check of the declarative release it feeds.
func TestCheckSDL(t *testing.T) {
	meta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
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
		meta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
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

// A MySQL routine is recreated under the session context the current schema
// records for it, not the deploying session's.
func TestSDLMigrationKeepsMySQLSessionContext(t *testing.T) {
	current := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
		Procedures: []*metadatapb.ProcedureMetadata{{
			Name:                "p",
			Definition:          "CREATE PROCEDURE `p`() SELECT 1",
			SqlMode:             "PIPES_AS_CONCAT",
			CharacterSetClient:  "latin1",
			CollationConnection: "latin1_swedish_ci",
		}},
	}}}, nil, nil, storepb.Engine_MYSQL, false)
	migration, err := SDLMigration(storepb.Engine_MYSQL, "CREATE PROCEDURE `p`() SELECT 2;", current, "8.0.32")
	require.NoError(t, err)
	require.Contains(t, migration, "SET sql_mode = 'PIPES_AS_CONCAT';\nSET @saved_cs_client = @@character_set_client;\nSET character_set_client = latin1;")
}

func TestDiffMigrationEngineVersion(t *testing.T) {
	snapshot := func(columns ...*metadatapb.ColumnMetadata) *store.DatabaseMetadata {
		return store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name:    "postgres",
			Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns}}}},
		}, nil, nil, storepb.Engine_POSTGRES, true)
	}
	x := &metadatapb.ColumnMetadata{Name: "x", Type: "integer", Nullable: true, Position: 1}
	y := &metadatapb.ColumnMetadata{Name: "y", Type: "integer", Nullable: true, Position: 2, Generation: &metadatapb.GenerationMetadata{
		Type: metadatapb.GenerationMetadata_TYPE_VIRTUAL, Expression: "(x + 1)",
	}}

	_, err := DiffMigration(storepb.Engine_POSTGRES, snapshot(x), snapshot(x, y), "17.0.12")
	require.ErrorContains(t, err, "PostgreSQL 17 cannot run")
	migration, err := DiffMigration(storepb.Engine_POSTGRES, snapshot(x), snapshot(x, y), "18.0.7")
	require.NoError(t, err)
	require.Contains(t, migration, "VIRTUAL")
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
		state := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "test"}, nil, nil, tc.engine, true)
		stmts, _ := StatementsForChecks(tc.engine, tc.statement)
		require.Equal(t, tc.want, WalkThrough(context.Background(), tc.engine, tc.statement, "", "", state, stmts))
	}
	require.Nil(t, WalkThrough(context.Background(), storepb.Engine_ORACLE, "DROP TABLE t", "", "", nil, nil))

	// A VIRTUAL generated column is PostgreSQL 18's.
	const virtual = "CREATE TABLE vg (x int, y int GENERATED ALWAYS AS (x + 1) VIRTUAL);"
	for version, refused := range map[string]bool{"17.0.12": true, "18.0.7": false} {
		pg := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "postgres", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}}, nil, nil, storepb.Engine_POSTGRES, true)
		stmts, _ := StatementsForChecks(storepb.Engine_POSTGRES, virtual)
		advice := WalkThrough(context.Background(), storepb.Engine_POSTGRES, virtual, "", version, pg, stmts)
		require.Equal(t, refused, advice != nil, "%s: %v", version, advice)
	}

	cfg := &storepb.DatabaseConfig{Name: "postgres"}
	state := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "postgres",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{{Name: "test", Owner: "alice", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer", Position: 1}}}},
		}},
	}, nil, cfg, storepb.Engine_POSTGRES, true)
	require.Nil(t, WalkThrough(context.Background(), storepb.Engine_POSTGRES, `ALTER TABLE public.test OWNER TO bob;`, "", "", state, nil))
	require.Equal(t, "bob", state.Schema("public").Table("test").GetOwner())
	require.Equal(t, cfg, state.GetConfig())
	require.True(t, state.GetIsObjectCaseSensitive())
}

func TestUnsupportedEngineErrors(t *testing.T) {
	const missing = storepb.Engine(99913)

	_, err := GetMultiFileDatabaseDefinition(missing, &metadatapb.DatabaseSchemaMetadata{})
	require.EqualError(t, err, "engine 99913 is not supported for multi-file database definition")

	_, err = SDLDropAdvices(missing, "", nil, "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL drop advices")

	_, err = SDLMigration(missing, "", nil, "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL migration")

	_, err = DiffMigration(missing, nil, nil, "")
	require.EqualError(t, err, "engine 99913 is not supported")
}

// TestEngineCapabilities pins which schema capabilities each engine offers.
func TestDefinerCapabilities(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{Name: "d", Schemas: []*metadatapb.SchemaMetadata{{Name: "s"}}}
	supported := func(ok bool) error {
		if !ok {
			return errors.New("is not supported")
		}
		return nil
	}
	capabilities := map[string]func(storepb.Engine) error{
		"database": func(e storepb.Engine) error {
			_, err := GetDatabaseDefinition(e, meta)
			return err
		},
		"multi-file": func(e storepb.Engine) error {
			_, err := GetMultiFileDatabaseDefinition(e, meta)
			return err
		},
		"schema":            func(e storepb.Engine) error { return supported(Definitions(e).Schema != nil) },
		"table":             func(e storepb.Engine) error { return supported(Definitions(e).Table != nil) },
		"view":              func(e storepb.Engine) error { return supported(Definitions(e).View != nil) },
		"materialized view": func(e storepb.Engine) error { return supported(Definitions(e).MaterializedView != nil) },
		"function":          func(e storepb.Engine) error { return supported(Definitions(e).Function != nil) },
		"procedure":         func(e storepb.Engine) error { return supported(Definitions(e).Procedure != nil) },
		"sequence":          func(e storepb.Engine) error { return supported(Definitions(e).Sequence != nil) },
		"metadata migration": func(e storepb.Engine) error {
			_, err := DiffMigration(e, nil, nil, "")
			return err
		},
		"SDL migration": func(e storepb.Engine) error {
			_, err := SDLMigration(e, "", nil, "")
			return err
		},
		"SDL drop advices": func(e storepb.Engine) error {
			_, err := SDLDropAdvices(e, "", nil, "")
			return err
		},
		"SDL check": func(e storepb.Engine) error {
			if CheckSDL(e, nil) == nil {
				return errors.New("the SDL check is not supported")
			}
			return nil
		},
		"walk-through": func(e storepb.Engine) error {
			if !HasWalkThrough(e) {
				return errors.New("the walk-through is not supported")
			}
			return nil
		},
	}
	postgresFamily := []string{"database", "multi-file", "schema", "table", "view", "materialized view", "function", "sequence", "metadata migration", "SDL migration", "SDL drop advices"}
	for engine, want := range map[storepb.Engine][]string{
		storepb.Engine_POSTGRES:    append(postgresFamily, "SDL check", "walk-through"),
		storepb.Engine_COCKROACHDB: postgresFamily,
		storepb.Engine_MYSQL:       {"database", "multi-file", "table", "view", "function", "procedure", "metadata migration", "SDL migration", "SDL drop advices", "SDL check", "walk-through"},
		storepb.Engine_MARIADB:     {"database", "table", "view", "function", "procedure", "sequence", "metadata migration", "walk-through"},
		storepb.Engine_OCEANBASE:   {"database", "table", "view", "function", "procedure", "metadata migration", "walk-through"},
		storepb.Engine_TIDB:        {"database", "table", "view", "function", "procedure", "metadata migration", "walk-through"},
		storepb.Engine_ORACLE:      {"database", "table", "view", "materialized view", "function", "procedure", "metadata migration"},
		storepb.Engine_MSSQL:       {"database", "table", "view", "function", "procedure", "metadata migration"},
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
}

func TestPGBackupSchemaIsLeftOut(t *testing.T) {
	const backup = "bbdataarchive"
	table := func(name string) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{Name: name, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}}
	}
	metadata := func(tables ...*metadatapb.TableMetadata) *metadatapb.DatabaseSchemaMetadata {
		return &metadatapb.DatabaseSchemaMetadata{
			Extensions:          []*metadatapb.ExtensionMetadata{{Name: "pg_trgm", Schema: "public", Version: "1.6"}},
			ForeignDataWrappers: []*metadatapb.ForeignDataWrapperMetadata{{Name: "wrapper"}},
			ForeignServers:      []*metadatapb.ForeignServerMetadata{{Name: "server", Fdw: "wrapper"}},
			Schemas: []*metadatapb.SchemaMetadata{
				{Name: "public", Tables: tables},
				{Name: backup, Tables: []*metadatapb.TableMetadata{table("archived")}, Views: []*metadatapb.ViewMetadata{{Name: "v", Definition: "SELECT @@@"}}},
			},
		}
	}
	meta := metadata(table("t"))
	definition, err := GetDatabaseDefinition(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)
	require.Contains(t, definition, backup)
	files, err := GetMultiFileDatabaseDefinition(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		require.NotContains(t, f.Path+f.Text, backup, f.Path)
	}
	require.Len(t, meta.Schemas, 2, "caller metadata must not be mutated")

	snapshot := func(tables ...*metadatapb.TableMetadata) *store.DatabaseMetadata {
		return store.NewDatabaseMetadata(metadata(tables...), nil, nil, storepb.Engine_POSTGRES, true)
	}
	migration, err := DiffMigration(storepb.Engine_POSTGRES, snapshot(table("t")), snapshot(table("t"), table("u")), "")
	require.NoError(t, err)
	require.Contains(t, migration, `CREATE TABLE "public"."u"`)
	require.NotContains(t, migration, backup)

	sdl, err := MetadataToSDL(storepb.Engine_POSTGRES, snapshot(table("t")))
	require.NoError(t, err)
	require.NotContains(t, sdl, backup)
	for _, declared := range []string{`CREATE EXTENSION IF NOT EXISTS "pg_trgm"`, `CREATE FOREIGN DATA WRAPPER "wrapper"`, `CREATE SERVER "server"`, `CREATE TABLE "public"."t"`} {
		require.Contains(t, sdl, declared)
	}
	migration, err = SDLMigration(storepb.Engine_POSTGRES, sdl+"CREATE SCHEMA "+backup+";", snapshot(table("t")), "")
	require.NoError(t, err)
	require.Empty(t, migration)
}

func TestUpgradedMetadata(t *testing.T) {
	stored := &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Events: []*metadatapb.EventMetadata{{
			Name:       "purge",
			TimeZone:   "SYSTEM",
			Definition: "CREATE DEFINER=`admin`@`%` EVENT `purge` ON SCHEDULE EVERY 1 DAY STARTS '2026-01-01 00:00:00' ON COMPLETION PRESERVE DISABLE DO DELETE FROM logs",
		}},
	}}}
	before := proto.CloneOf(stored)
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE} {
		event := UpgradedMetadata(engine, stored).Schemas[0].Events[0]
		require.Empty(t, event.Definition, engine)
		require.Equal(t, "purge", event.Name, engine)
		require.Equal(t, "SYSTEM", event.TimeZone, engine)
		require.Equal(t, "1", event.IntervalValue, engine)
		require.Equal(t, "DAY", event.IntervalField, engine)
		require.Equal(t, metadatapb.EventMetadata_STATUS_DISABLED, event.Status, engine)
		require.True(t, event.OnCompletionPreserve, engine)
		require.Equal(t, "DELETE FROM logs", event.Body, engine)

		current := &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{Events: []*metadatapb.EventMetadata{event}}}}
		require.Same(t, current, UpgradedMetadata(engine, current), engine)
	}
	require.Same(t, stored, UpgradedMetadata(storepb.Engine_POSTGRES, stored))
	require.True(t, proto.Equal(before, stored))
}

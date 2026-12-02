package schema_test

import (
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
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
		"SDL check": func(e storepb.Engine) error {
			if schema.CheckSDL(e, nil) == nil {
				return errors.New("the SDL check is not supported")
			}
			return nil
		},
		"walk-through": func(e storepb.Engine) error {
			if !schema.HasWalkThrough(e) {
				return errors.New("the walk-through is not supported")
			}
			return nil
		},
	}
	postgresFamily := []string{"database", "multi-file", "schema", "table", "view", "materialized view", "function", "sequence", "metadata migration", "SDL migration", "SDL drop advices"}
	for engine, want := range map[storepb.Engine][]string{
		storepb.Engine_POSTGRES:    append(postgresFamily, "SDL check", "walk-through"),
		storepb.Engine_COCKROACHDB: postgresFamily,
		storepb.Engine_MYSQL:       {"database", "multi-file", "table", "view", "function", "procedure", "metadata", "metadata migration", "SDL migration", "SDL drop advices", "SDL check", "walk-through"},
		storepb.Engine_MARIADB:     {"database", "table", "view", "function", "procedure", "sequence", "metadata", "metadata migration", "walk-through"},
		storepb.Engine_OCEANBASE:   {"database", "table", "view", "function", "procedure", "metadata", "metadata migration", "walk-through"},
		storepb.Engine_TIDB:        {"database", "table", "view", "function", "procedure", "metadata", "metadata migration", "walk-through"},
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
	for _, skip := range []bool{true, false} {
		ctx := schema.GetDefinitionContext{SkipBackupSchema: skip}
		definition, err := schema.GetDatabaseDefinition(storepb.Engine_POSTGRES, ctx, meta)
		require.NoError(t, err)
		files, err := schema.GetMultiFileDatabaseDefinition(storepb.Engine_POSTGRES, ctx, meta)
		require.NoError(t, err)
		require.NotEmpty(t, files)
		for _, f := range append(files, schema.File{Name: "", Content: definition}) {
			require.False(t, skip && strings.Contains(f.Name+f.Content, backup), f.Name)
		}
		require.Equal(t, !skip, strings.Contains(definition, backup))
	}
	require.Len(t, meta.Schemas, 2, "caller metadata must not be mutated")

	snapshot := func(tables ...*metadatapb.TableMetadata) *model.DatabaseMetadata {
		return model.NewDatabaseMetadata(metadata(tables...), nil, nil, storepb.Engine_POSTGRES, true)
	}
	migration, err := schema.DiffMigration(storepb.Engine_POSTGRES, snapshot(table("t")), snapshot(table("t"), table("u")))
	require.NoError(t, err)
	require.Contains(t, migration, `CREATE TABLE "public"."u"`)
	require.NotContains(t, migration, backup)

	sdl, err := schema.MetadataToSDL(storepb.Engine_POSTGRES, snapshot(table("t")))
	require.NoError(t, err)
	for _, declared := range []string{`CREATE EXTENSION IF NOT EXISTS "pg_trgm"`, `CREATE FOREIGN DATA WRAPPER "wrapper"`, `CREATE SERVER "server"`, `CREATE TABLE "public"."t"`} {
		require.Contains(t, sdl, declared)
	}
	migration, err = schema.DiffSDLMigration(storepb.Engine_POSTGRES, sdl+"CREATE SCHEMA "+backup+";", sdl, "")
	require.NoError(t, err)
	require.Empty(t, migration)
	migration, err = schema.SDLMigration(storepb.Engine_POSTGRES, sdl, snapshot(table("t")), "")
	require.NoError(t, err)
	require.Empty(t, migration)
}

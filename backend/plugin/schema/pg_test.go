package schema_test

import (
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestPGDefinitionSkipsBackupSchema(t *testing.T) {
	backupSchema := common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name: "app",
		Extensions: []*metadatapb.ExtensionMetadata{
			{Name: "pg_trgm", Schema: "public", Version: "1.6"},
		},
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t",
					Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer", Nullable: false}},
				}},
			},
			{
				Name: backupSchema,
				Tables: []*metadatapb.TableMetadata{{
					Name:    "archived",
					Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer", Nullable: false}},
				}},
			},
		},
	}

	t.Run("SkipBackupSchema filters backup schema without mutating caller metadata", func(t *testing.T) {
		filtered, err := schema.GetDatabaseDefinition(storepb.Engine_POSTGRES, schema.GetDefinitionContext{
			PrintHeader:      true,
			SkipBackupSchema: true,
		}, meta)
		require.NoError(t, err)
		require.Contains(t, filtered, `CREATE EXTENSION IF NOT EXISTS "pg_trgm"`)
		require.Contains(t, filtered, `CREATE TABLE "public"."t"`)
		require.NotContains(t, filtered, backupSchema)
		require.Len(t, meta.Schemas, 2, "caller metadata must not be mutated")

		unfiltered, err := schema.GetDatabaseDefinition(storepb.Engine_POSTGRES, schema.GetDefinitionContext{
			SkipBackupSchema: false,
		}, meta)
		require.NoError(t, err)
		require.Contains(t, unfiltered, backupSchema)

		multiFile, err := schema.GetMultiFileDatabaseDefinition(storepb.Engine_POSTGRES, schema.GetDefinitionContext{
			SkipBackupSchema: true,
		}, meta)
		require.NoError(t, err)
		require.NotEmpty(t, multiFile.Files)
		for _, f := range multiFile.Files {
			require.NotContains(t, f.Name, backupSchema)
			require.NotContains(t, f.Content, backupSchema)
		}
	})
}

func TestPGDefinitionRepairsLegacyIndexExpressionsOnACopy(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "public",
			Tables: []*metadatapb.TableMetadata{{
				Name:    "t",
				Columns: []*metadatapb.ColumnMetadata{{Name: "payload", Position: 1, Type: "jsonb"}},
				Indexes: []*metadatapb.IndexMetadata{{
					Name:        "idx",
					Type:        "btree",
					Expressions: []string{"payload ->> 'k'"},
				}},
			}},
		}},
	}

	ddl, err := schema.GetDatabaseDefinition(storepb.Engine_POSTGRES, schema.GetDefinitionContext{}, meta)
	require.NoError(t, err)
	require.Contains(t, ddl, "((payload ->> 'k'))")

	multiFile, err := schema.GetMultiFileDatabaseDefinition(storepb.Engine_POSTGRES, schema.GetDefinitionContext{}, meta)
	require.NoError(t, err)
	var sawIndex bool
	for _, f := range multiFile.Files {
		if strings.Contains(f.Content, "CREATE INDEX") {
			sawIndex = true
			require.Contains(t, f.Content, "((payload ->> 'k'))")
		}
	}
	require.True(t, sawIndex, "multi-file output has no CREATE INDEX")

	require.Equal(t, "payload ->> 'k'", meta.Schemas[0].Tables[0].Indexes[0].Expressions[0], "caller metadata must not be mutated")
}

func TestPGMigrationSkipsBackupSchema(t *testing.T) {
	backupSchema := common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)
	pgTable := func(columns ...*metadatapb.ColumnMetadata) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{Name: "t", Columns: columns}
	}
	id := &metadatapb.ColumnMetadata{Name: "id", Type: "integer"}
	t.Run("excludes backup schema from migration and preflight", func(t *testing.T) {
		oldMeta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{
				{Name: "public", Tables: []*metadatapb.TableMetadata{pgTable(id)}},
				{
					Name:  backupSchema,
					Views: []*metadatapb.ViewMetadata{{Name: "v", Definition: "SELECT @@@old@@@"}},
				},
			},
		}, nil, nil, storepb.Engine_POSTGRES, true)
		newMeta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{
				{Name: "public", Tables: []*metadatapb.TableMetadata{pgTable(id, &metadatapb.ColumnMetadata{Name: "note", Type: "text", Nullable: true})}},
				{
					Name:  backupSchema,
					Views: []*metadatapb.ViewMetadata{{Name: "v", Definition: "SELECT @@@new@@@"}},
				},
			},
		}, nil, nil, storepb.Engine_POSTGRES, true)

		sql, err := schema.DiffMigration(storepb.Engine_POSTGRES, oldMeta, newMeta)
		require.NoError(t, err)
		require.Equal(t, "ALTER TABLE public.t ADD COLUMN note text", sql)
		require.NotContains(t, sql, backupSchema)
	})
}

// TestPGSDLMigrationSkipsBackupSchema verifies that objects in the
// bbdataarchive schema are excluded from migration output.
func TestPGSDLMigrationSkipsBackupSchema(t *testing.T) {
	sourceMetadata := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{
					{Name: "users", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
			{
				Name: "bbdataarchive",
				Tables: []*metadatapb.TableMetadata{
					{Name: "archived_users", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
		},
	}

	sourceMeta := model.NewDatabaseMetadata(sourceMetadata, nil, nil, storepb.Engine_POSTGRES, false)
	sourceSDL, err := schema.MetadataToSDL(storepb.Engine_POSTGRES, sourceMeta)
	require.NoError(t, err)

	sql, err := schema.DiffSDLMigration(storepb.Engine_POSTGRES, sourceSDL, "", "")
	require.NoError(t, err)

	require.NotContains(t, sql, "bbdataarchive")
	require.NotContains(t, sql, "archived_users")
	require.Contains(t, sql, "users")
}

// TestPGSDLSkipsBackupSchema verifies that MetadataToSDL
// excludes the backup schema entirely from generated SDL text.
func TestPGSDLSkipsBackupSchema(t *testing.T) {
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{
					{Name: "t1", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
			{
				Name: "bbdataarchive",
				Tables: []*metadatapb.TableMetadata{
					{Name: "backup_t1", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
		},
	}
	meta := model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_POSTGRES, false)

	sdl, err := schema.MetadataToSDL(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)

	require.NotContains(t, sdl, "bbdataarchive")
	require.NotContains(t, sdl, "backup_t1")
	require.Contains(t, sdl, "t1")
}

// TestPGSDLSkipsSkipDumpObjects verifies that objects marked with
// SkipDump (e.g., extension-created objects) are excluded from SDL generation.
func TestPGSDLSkipsSkipDumpObjects(t *testing.T) {
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{
					{Name: "user_table", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
					{Name: "ext_table", SkipDump: true, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
				Functions: []*metadatapb.FunctionMetadata{
					{Name: "my_func", Definition: "CREATE FUNCTION my_func() RETURNS void LANGUAGE sql AS $$ SELECT 1 $$;"},
					{Name: "ext_func", SkipDump: true, Definition: "CREATE FUNCTION ext_func() RETURNS void LANGUAGE sql AS $$ SELECT 1 $$;"},
				},
			},
		},
	}
	meta := model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_POSTGRES, false)

	sdl, err := schema.MetadataToSDL(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)

	require.Contains(t, sdl, "user_table")
	require.Contains(t, sdl, "my_func")
	require.NotContains(t, sdl, "ext_table")
	require.NotContains(t, sdl, "ext_func")
}

// TestPGSDLMigrationOfAnUnchangedSchemaWithBackups verifies that two identical
// schemas with backup objects produce no migration.
func TestPGSDLMigrationOfAnUnchangedSchemaWithBackups(t *testing.T) {
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{
					{Name: "users", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
			{
				Name: "bbdataarchive",
				Tables: []*metadatapb.TableMetadata{
					{Name: "old_users", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}},
				},
			},
		},
	}

	meta := model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_POSTGRES, false)
	sourceSDL, err := schema.MetadataToSDL(storepb.Engine_POSTGRES, meta)
	require.NoError(t, err)
	sql, err := schema.SDLMigration(storepb.Engine_POSTGRES, sourceSDL, meta, "")
	require.NoError(t, err)
	require.Empty(t, sql, "identical public schemas with backup objects should produce no migration")
}

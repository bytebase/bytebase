package pg

import (
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

func TestGetDatabaseDefinitionSeam(t *testing.T) {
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

func TestGetDatabaseDefinitionRepairsLegacyIndexExpressions(t *testing.T) {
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

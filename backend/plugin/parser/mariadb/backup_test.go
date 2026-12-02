package mariadb

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func buildFixedMockDatabaseMetadataGetterAndLister() (base.GetDatabaseMetadataFunc, base.ListDatabaseNamesFunc) {
	schemaMetadata := []*metadatapb.SchemaMetadata{{
		Name: "",
		Tables: []*metadatapb.TableMetadata{{
			Name:    "test",
			Columns: []*metadatapb.ColumnMetadata{{Name: "a"}, {Name: "b"}, {Name: "c"}},
			Indexes: []*metadatapb.IndexMetadata{
				{Name: "PRIMARY", Primary: true, Expressions: []string{"c"}},
				{Name: "uk_a", Unique: true, Expressions: []string{"a"}},
			},
		}},
	}}
	return func(_ context.Context, _ string, database string) (string, *model.DatabaseMetadata, error) {
			return database, model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
				Name:    database,
				Schemas: schemaMetadata,
			}, nil, nil, store.Engine_MARIADB, true /* isObjectCaseSensitive */), nil
		}, func(_ context.Context, _ string) ([]string, error) {
			return []string{"db"}, nil
		}
}

func TestTransformDMLToSelectSeam(t *testing.T) {
	getter, lister := buildFixedMockDatabaseMetadataGetterAndLister()
	stmt := "SELECT 1;\nDELETE FROM test WHERE b1 = 1 RETURNING b1;"

	result, err := base.TransformDMLToSelect(context.Background(), store.Engine_MARIADB, base.TransformContext{
		GetDatabaseMetadataFunc: getter,
		ListDatabaseNamesFunc:   lister,
		IsCaseSensitive:         false,
	}, stmt, "db", "backupDB", "_rollback")
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, "test", result[0].SourceTableName)
	require.Equal(t, "_rollback_test_db", result[0].TargetTableName)
	require.Equal(t, &store.Position{Line: 1, Column: 10}, result[0].StartPosition)
	require.Equal(t, &store.Position{Line: 2, Column: 44}, result[0].EndPosition)
	require.Contains(t, result[0].Statement, "CREATE TABLE `backupDB`.`_rollback_test_db` LIKE `db`.`test`;")
}

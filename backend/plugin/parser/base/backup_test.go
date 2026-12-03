package base

import (
	"context"
	"math"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// testCatalog holds the databases of an instance that folds object names.
func testCatalog(engine storepb.Engine, databases ...*metadatapb.DatabaseSchemaMetadata) omnianalysis.Catalog {
	var names []string
	byName := map[string]*omnianalysis.Database{}
	for _, database := range databases {
		names = append(names, database.Name)
		byName[database.Name] = model.NewDatabaseMetadata(database, nil, nil, engine, false).Omni()
	}
	return omnianalysis.Catalog{
		ListDatabaseNames: func(context.Context) ([]string, error) { return names, nil },
		GetDatabase:       func(_ context.Context, name string) (*omnianalysis.Database, error) { return byName[name], nil },
	}
}

func testTable(name string, columns ...string) *metadatapb.TableMetadata {
	table := &metadatapb.TableMetadata{
		Name:    name,
		Indexes: []*metadatapb.IndexMetadata{{Name: "pk", Primary: true, Unique: true, Expressions: []string{columns[0]}}},
	}
	for _, column := range columns {
		table.Columns = append(table.Columns, &metadatapb.ColumnMetadata{Name: column, Type: "int"})
	}
	return table
}

func testDatabase(name, schema string, tables ...*metadatapb.TableMetadata) *metadatapb.DatabaseSchemaMetadata {
	return &metadatapb.DatabaseSchemaMetadata{Name: name, Schemas: []*metadatapb.SchemaMetadata{{Name: schema, Tables: tables}}}
}

func TestTransformDMLToSelect(t *testing.T) {
	ctx := context.Background()
	backups, err := TransformDMLToSelect(ctx, storepb.Engine_POSTGRES, omnianalysis.BackupRequest{
		DefaultDatabase: "db", SourceDatabase: "db", BackupDatabase: "bbarchive", TablePrefix: "rollback",
		Catalog: testCatalog(storepb.Engine_POSTGRES, testDatabase("db", "public", testTable("t", "id", "a"))),
	}, "UPDATE t SET a = 1 WHERE id = 1;")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	require.Contains(t, backups[0].Statement, "bbarchive")
	require.Equal(t, "rollback_t_public", backups[0].BackupTable)
	// The start column is 0-based to match the restore convention.
	require.Equal(t, &storepb.Position{Line: 1, Column: 0}, BackupPosition(backups[0].Start))
	require.Equal(t, &storepb.Position{Line: 1, Column: 32}, BackupPosition(backups[0].End))
	require.Nil(t, BackupPosition(omnianalysis.Position{}))

	_, err = TransformDMLToSelect(ctx, storepb.Engine_OCEANBASE, omnianalysis.BackupRequest{}, "DELETE FROM t")
	require.EqualError(t, err, "engine OCEANBASE is not supported")
}

func TestGenerateRestoreSQL(t *testing.T) {
	ctx := context.Background()
	catalog := testCatalog(storepb.Engine_POSTGRES, testDatabase("db", "public", testTable("t", "id", "a")))
	item := &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/db", Table: "t"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Schema: "bb", Table: "b_t"},
		StartPosition: &storepb.Position{Line: 3, Column: 0},
		EndPosition:   &storepb.Position{Line: 3, Column: math.MaxInt32},
	}
	sql, err := GenerateRestoreSQL(ctx, storepb.Engine_POSTGRES, catalog, false, "SET ROLE admin;\nDELETE FROM t WHERE id = 1;\nUPDATE t SET a = 2 WHERE id = 2;", item)
	require.NoError(t, err)
	require.Equal(t, "SET ROLE admin;\n/*\nOriginal SQL:\nUPDATE t SET a = 2 WHERE id = 2\n*/\n"+
		`INSERT INTO "public"."t" ("id", "a") SELECT "id", "a" FROM "bb"."b_t" ON CONFLICT ON CONSTRAINT "pk" DO UPDATE SET "a" = EXCLUDED."a";`, sql)

	// What a backup records is what a restore reads back.
	catalog = testCatalog(storepb.Engine_MSSQL, testDatabase("db", "dbo", testTable("users", "id", "name")))
	const script = "UPDATE dbo.other SET x = 1;\nUPDATE dbo.users SET name = 'bob' WHERE id = 1;"
	backups, err := TransformDMLToSelect(ctx, storepb.Engine_MSSQL, omnianalysis.BackupRequest{SourceDatabase: "db", BackupDatabase: "bb", TablePrefix: "bb_"}, script)
	require.NoError(t, err)
	require.Len(t, backups, 2)
	sql, err = GenerateRestoreSQL(ctx, storepb.Engine_MSSQL, catalog, false, script, &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/db", Table: "users"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Table: backups[1].BackupTable},
		StartPosition: BackupPosition(backups[1].Start),
		EndPosition:   BackupPosition(backups[1].End),
	})
	require.NoError(t, err)
	require.Contains(t, sql, "[db].[dbo].[users]")
	require.Contains(t, sql, "[bb].[dbo].["+backups[1].BackupTable+"]")

	_, err = GenerateRestoreSQL(ctx, storepb.Engine_OCEANBASE, catalog, false, "DELETE FROM t", item)
	require.EqualError(t, err, "engine OCEANBASE is not supported")
}

func TestBackupItemDatabases(t *testing.T) {
	for _, tc := range []struct {
		item *storepb.PriorBackupDetail_Item
		err  string
	}{
		{nil, "backup item is nil"},
		{&storepb.PriorBackupDetail_Item{}, "backup item source table is nil"},
		{&storepb.PriorBackupDetail_Item{SourceTable: &storepb.PriorBackupDetail_Item_Table{}}, "backup item target table is nil"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{},
		}, "failed to get source database ID for bad"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
		}, "failed to get target database ID for bad"},
	} {
		_, _, err := backupItemDatabases(tc.item)
		require.ErrorContains(t, err, tc.err)
	}

	source, backup, err := backupItemDatabases(&storepb.PriorBackupDetail_Item{
		SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
		TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/bak"},
	})
	require.NoError(t, err)
	require.Equal(t, "src", source)
	require.Equal(t, "bak", backup)
}

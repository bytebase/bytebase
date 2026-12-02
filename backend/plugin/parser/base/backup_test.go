package base

import (
	"context"
	"math"
	"strings"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// testInstance resolves the databases of instance "inst".
func testInstance(engine storepb.Engine, databases ...*metadatapb.DatabaseSchemaMetadata) (GetDatabaseMetadataFunc, ListDatabaseNamesFunc) {
	var names []string
	byName := map[string]*model.DatabaseMetadata{}
	for _, database := range databases {
		names = append(names, database.Name)
		byName[database.Name] = model.NewDatabaseMetadata(database, nil, nil, engine, false)
	}
	return func(_ context.Context, instance, name string) (string, *model.DatabaseMetadata, error) {
			if instance != "inst" || byName[name] == nil {
				return "", nil, nil
			}
			return name, byName[name], nil
		}, func(_ context.Context, instance string) ([]string, error) {
			if instance != "inst" {
				return nil, nil
			}
			return names, nil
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
	getter, lister := testInstance(storepb.Engine_POSTGRES, testDatabase("db", "public", testTable("t", "id", "a")))
	tCtx := TransformContext{InstanceID: "inst", DatabaseName: "db", GetDatabaseMetadataFunc: getter, ListDatabaseNamesFunc: lister}
	backups, err := TransformDMLToSelect(ctx, storepb.Engine_POSTGRES, tCtx, "UPDATE t SET a = 1 WHERE id = 1;", "db", "bbarchive", "rollback")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	require.Contains(t, backups[0].Statement, "bbarchive")
	backups[0].Statement = ""
	// The start column is 0-based to match the restore convention.
	require.Equal(t, []BackupStatement{{
		SourceSchema: "public", SourceTableName: "t", TargetTableName: "rollback_t_public",
		StartPosition: &storepb.Position{Line: 1, Column: 0}, EndPosition: &storepb.Position{Line: 1, Column: 32},
	}}, backups)

	// 19c allows backup table names past 30 bytes.
	oracle := "UPDATE " + strings.Repeat("a", 40) + " SET c1 = 1 WHERE id = 2;"
	backups, err = TransformDMLToSelect(ctx, storepb.Engine_ORACLE, TransformContext{Version: "19.3.0.0.0"}, oracle, "HR", "BACKUP", "bb_")
	require.NoError(t, err)
	require.Greater(t, len(backups[0].TargetTableName), 30)

	const use = "USE APP;\nUPDATE dbo.users SET name = 'bob' WHERE id = 1;"
	_, err = TransformDMLToSelect(ctx, storepb.Engine_MSSQL, TransformContext{}, use, "app", "backup_db", "bb_")
	require.NoError(t, err)
	_, err = TransformDMLToSelect(ctx, storepb.Engine_MSSQL, TransformContext{CaseSensitiveDatabaseNames: true}, use, "app", "backup_db", "bb_")
	require.ErrorContains(t, err, "USE APP")

	_, err = TransformDMLToSelect(ctx, storepb.Engine_OCEANBASE, TransformContext{}, "DELETE FROM t", "db", "bb", "bb_")
	require.EqualError(t, err, "engine OCEANBASE is not supported")
}

func TestBackupReadsReferencingDatabases(t *testing.T) {
	child := testTable("child", "id", "parent_id")
	child.ForeignKeys = []*metadatapb.ForeignKeyMetadata{{Name: "fk_remote", Columns: []string{"parent_id"}, ReferencedSchema: "db", ReferencedTable: "parent", ReferencedColumns: []string{"id"}, OnDelete: "CASCADE"}}
	getter, lister := testInstance(storepb.Engine_MYSQL, testDatabase("db", "", testTable("parent", "id"), testTable("other", "id")), testDatabase("app", "", child))
	transform := func(statement string, referencing ListDatabaseNamesFunc) error {
		_, err := TransformDMLToSelect(context.Background(), storepb.Engine_MYSQL, TransformContext{
			InstanceID:                   "inst",
			GetDatabaseMetadataFunc:      getter,
			ListDatabaseNamesFunc:        lister,
			ListReferencingDatabasesFunc: referencing,
		}, statement, "db", "backupDB", "_rollback")
		return err
	}
	const cascade = "foreign key fk_remote of app.child is ON DELETE CASCADE"
	require.ErrorContains(t, transform("DELETE FROM parent WHERE id = 1", nil), cascade)
	require.ErrorContains(t, transform("DELETE FROM parent WHERE id = 1", func(_ context.Context, instance string) ([]string, error) {
		require.Equal(t, "inst", instance)
		return []string{"app"}, nil
	}), cascade)
	calls := 0
	require.NoError(t, transform("DELETE FROM parent WHERE id = 1; DELETE FROM other WHERE id = 1", func(context.Context, string) ([]string, error) {
		calls++
		return nil, nil
	}))
	require.Equal(t, 1, calls)
}

func TestGenerateRestoreSQL(t *testing.T) {
	ctx := context.Background()
	getter, lister := testInstance(storepb.Engine_POSTGRES, testDatabase("db", "public", testTable("t", "id", "a")))
	rCtx := RestoreContext{InstanceID: "inst", GetDatabaseMetadataFunc: getter, ListDatabaseNamesFunc: lister}
	item := &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/db", Table: "t"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Schema: "bb", Table: "b_t"},
		StartPosition: &storepb.Position{Line: 3, Column: 0},
		EndPosition:   &storepb.Position{Line: 3, Column: math.MaxInt32},
	}
	sql, err := GenerateRestoreSQL(ctx, storepb.Engine_POSTGRES, rCtx, "SET ROLE admin;\nDELETE FROM t WHERE id = 1;\nUPDATE t SET a = 2 WHERE id = 2;", item)
	require.NoError(t, err)
	require.Equal(t, "SET ROLE admin;\n/*\nOriginal SQL:\nUPDATE t SET a = 2 WHERE id = 2\n*/\n"+
		`INSERT INTO "public"."t" ("id", "a") SELECT "id", "a" FROM "bb"."b_t" ON CONFLICT ON CONSTRAINT "pk" DO UPDATE SET "a" = EXCLUDED."a";`, sql)

	// What a backup records is what a restore reads back.
	getter, lister = testInstance(storepb.Engine_MSSQL, testDatabase("db", "dbo", testTable("users", "id", "name")))
	rCtx = RestoreContext{InstanceID: "inst", GetDatabaseMetadataFunc: getter, ListDatabaseNamesFunc: lister}
	const script = "UPDATE dbo.other SET x = 1;\nUPDATE dbo.users SET name = 'bob' WHERE id = 1;"
	backups, err := TransformDMLToSelect(ctx, storepb.Engine_MSSQL, TransformContext{}, script, "db", "bb", "bb_")
	require.NoError(t, err)
	require.Len(t, backups, 2)
	sql, err = GenerateRestoreSQL(ctx, storepb.Engine_MSSQL, rCtx, script, &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/db", Table: "users"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Table: backups[1].TargetTableName},
		StartPosition: backups[1].StartPosition,
		EndPosition:   backups[1].EndPosition,
	})
	require.NoError(t, err)
	require.Contains(t, sql, "[db].[dbo].[users]")
	require.Contains(t, sql, "[bb].[dbo].["+backups[1].TargetTableName+"]")

	_, err = GenerateRestoreSQL(ctx, storepb.Engine_OCEANBASE, rCtx, "DELETE FROM t", item)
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

package oracle

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestGenerateRestoreSQLSeam(t *testing.T) {
	dbMeta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "HR",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "",
				Tables: []*metadatapb.TableMetadata{
					{
						Name: "EMP",
						Columns: []*metadatapb.ColumnMetadata{
							{Name: "ID", Type: "NUMBER"},
							{Name: "NAME", Type: "VARCHAR2"},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{Name: "PK_EMP", Primary: true, Expressions: []string{"ID"}},
						},
					},
				},
			},
		},
	}, nil, nil, storepb.Engine_ORACLE, false)

	script := "UPDATE other_tbl SET x = 1;\nUPDATE emp SET name = 'bob' WHERE id = 1;"
	item := &storepb.PriorBackupDetail_Item{
		SourceTable: &storepb.PriorBackupDetail_Item_Table{
			Database: "instances/inst-1/databases/HR",
			Table:    "EMP",
		},
		TargetTable: &storepb.PriorBackupDetail_Item_Table{
			Database: "instances/inst-1/databases/BACKUP",
			Table:    "BB_EMP",
		},
		StartPosition: &storepb.Position{Line: 1, Column: 1},
		EndPosition:   &storepb.Position{Line: 2, Column: 42},
	}

	rCtx := base.RestoreContext{
		InstanceID: "inst-1",
		GetDatabaseMetadataFunc: func(_ context.Context, _, db string) (string, *model.DatabaseMetadata, error) {
			if db == "HR" {
				return db, dbMeta, nil
			}
			return "", nil, nil
		},
	}

	// Filters to statements referencing EMP and plumbs primary key metadata.
	got, err := base.GenerateRestoreSQL(context.Background(), storepb.Engine_ORACLE, rCtx, script, item)
	require.NoError(t, err)
	require.Contains(t, got, `"HR"."EMP"`)
	require.Contains(t, got, `"BACKUP"."BB_EMP"`)
	require.Contains(t, got, `"ID"`)
}

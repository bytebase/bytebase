package pg

import (
	"context"
	"math"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestRestoreSeam(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "public",
			Tables: []*metadatapb.TableMetadata{{
				Name:    "t",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "a"}},
				Indexes: []*metadatapb.IndexMetadata{{Name: "t_pk", Expressions: []string{"id"}, Primary: true, Unique: true}},
			}},
		}},
	}
	rCtx := base.RestoreContext{
		InstanceID:              "i1",
		GetDatabaseMetadataFunc: buildSeamMetadataGetter(meta),
	}

	const script = "SET ROLE admin;\nDELETE FROM t WHERE id = 1;\nUPDATE t SET a = 2 WHERE id = 2;"
	for _, prefix := range []string{"instances/i1/databases/", "projects/p1/instances/i1/databases/"} {
		sql, err := base.GenerateRestoreSQL(context.Background(), storepb.Engine_POSTGRES, rCtx, script, &storepb.PriorBackupDetail_Item{
			SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: prefix + "db", Schema: "", Table: "t"},
			TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: prefix + "bb", Schema: "bb", Table: "b_t"},
			StartPosition: &storepb.Position{Line: 3, Column: 0},
			EndPosition:   &storepb.Position{Line: 3, Column: math.MaxInt32},
		})
		require.NoError(t, err)
		require.Contains(t, sql, "SET ROLE admin;")
		require.Contains(t, sql, "UPDATE t SET a = 2 WHERE id = 2")
		require.NotContains(t, sql, "DELETE FROM t")
		require.Contains(t, sql, `ON CONFLICT ON CONSTRAINT "t_pk" DO UPDATE SET "a" = EXCLUDED."a";`)
	}

	_, err := base.GenerateRestoreSQL(context.Background(), storepb.Engine_POSTGRES, rCtx, script, nil)
	require.ErrorContains(t, err, "backup item is nil")

	_, err = base.GenerateRestoreSQL(context.Background(), storepb.Engine_POSTGRES, base.RestoreContext{}, "DELETE FROM t;", &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/db", Table: "t"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Schema: "bb", Table: "b_t"},
		StartPosition: &storepb.Position{Line: 1, Column: 0},
		EndPosition:   &storepb.Position{Line: 1, Column: math.MaxInt32},
	})
	require.ErrorContains(t, err, "the catalog cannot look databases up")
}

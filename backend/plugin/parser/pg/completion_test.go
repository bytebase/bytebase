package pg

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestCompletionSeam(t *testing.T) {
	metadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "orders"}}},
			{Name: "analytics", Tables: []*metadatapb.TableMetadata{{Name: "events", Columns: []*metadatapb.ColumnMetadata{{Name: "event_id", Type: "bigint"}}}}},
		},
	}, nil, nil, storepb.Engine_POSTGRES, true)
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		InstanceID:      "instance",
		DefaultDatabase: "db",
		DefaultSchema:   "analytics",
		Metadata: func(context.Context, string, string) (string, *model.DatabaseMetadata, error) {
			return "db", metadata, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_POSTGRES, cCtx, "SELECT  FROM events", 1, len("SELECT "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeColumn, Text: "event_id"})
}

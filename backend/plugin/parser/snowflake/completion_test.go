package snowflake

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
	db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "DB",
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "PUBLIC", Tables: []*metadatapb.TableMetadata{{Name: "ORDERS"}}},
			{Name: "SALES", Tables: []*metadatapb.TableMetadata{{Name: "DEALS"}}},
		},
	}, nil, nil, storepb.Engine_SNOWFLAKE, true)
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		InstanceID:      "instance",
		DefaultDatabase: "DB",
		DefaultSchema:   "SALES",
		Metadata: func(_ context.Context, _, name string) (string, *model.DatabaseMetadata, error) {
			return name, db, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_SNOWFLAKE, cCtx, "INSERT INTO ", 1, len("INSERT INTO "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "DEALS", Definition: "SALES.DEALS"})
}

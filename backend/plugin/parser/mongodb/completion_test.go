package mongodb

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
	getMeta := func(_ context.Context, _, databaseName string) (string, *model.DatabaseMetadata, error) {
		if databaseName != "test" {
			return "", nil, nil
		}
		return "test", model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name:    databaseName,
			Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "users"}}}},
		}, nil, nil, storepb.Engine_MONGODB, true), nil
	}

	got, err := base.Completion(context.Background(), storepb.Engine_MONGODB, base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "test",
		Metadata:        getMeta,
	}, "db.", 1, 3)
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "users"})
}

package dynamodb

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
	meta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:    "xx-ap-east-1",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "Music"}}}},
	}, nil, nil, storepb.Engine_DYNAMODB, true)
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "xx-ap-east-1",
		Metadata: func(context.Context, string, string) (string, *model.DatabaseMetadata, error) {
			return "", meta, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_DYNAMODB, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "Music"})

	// The query scene completes read-only: no change keywords.
	cCtx.Scene = base.SceneTypeQuery
	got, err = base.Completion(context.Background(), storepb.Engine_DYNAMODB, cCtx, "INS", 1, 3)
	require.NoError(t, err)
	require.NotContains(t, got, base.Candidate{Type: base.CandidateTypeKeyword, Text: "INSERT"})
}

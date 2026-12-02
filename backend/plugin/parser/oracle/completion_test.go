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

func TestCompletionSeam(t *testing.T) {
	schema := &metadatapb.DatabaseSchemaMetadata{
		Name:    "SCHEMA1",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "T1"}}}},
	}
	var gotInstanceIDs []string
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		InstanceID:      "inst-1",
		DefaultDatabase: "SCHEMA1",
		Metadata: func(_ context.Context, instanceID, name string) (string, *model.DatabaseMetadata, error) {
			gotInstanceIDs = append(gotInstanceIDs, instanceID)
			if name != "SCHEMA1" {
				return "", nil, nil
			}
			return name, model.NewDatabaseMetadata(schema, nil, nil, storepb.Engine_ORACLE, true), nil
		},
		ListDatabaseNames: func(_ context.Context, instanceID string) ([]string, error) {
			gotInstanceIDs = append(gotInstanceIDs, instanceID)
			return []string{"SCHEMA1", "SCHEMA2"}, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_ORACLE, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeSchema, Text: "SCHEMA2"})
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "T1"})
	require.NotEmpty(t, gotInstanceIDs)
	for _, id := range gotInstanceIDs {
		require.Equal(t, "inst-1", id)
	}

	// The query scene completes read-only: no write statement keywords.
	queryCtx := cCtx
	queryCtx.Scene = base.SceneTypeQuery
	got, err = base.Completion(context.Background(), storepb.Engine_ORACLE, queryCtx, "", 1, 0)
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeKeyword, Text: "SELECT"})
	require.NotContains(t, got, base.Candidate{Type: base.CandidateTypeKeyword, Text: "INSERT"})
}

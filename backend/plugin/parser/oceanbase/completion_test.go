package oceanbase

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
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name:    "appdb",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "users"}}}},
	}
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "appdb",
		Metadata: func(_ context.Context, _, db string) (string, *model.DatabaseMetadata, error) {
			return db, model.NewDatabaseMetadata(meta, nil, nil, storepb.Engine_OCEANBASE, true), nil
		},
		ListDatabaseNames: func(context.Context, string) ([]string, error) {
			return []string{"appdb", "otherdb"}, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_OCEANBASE, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "users"})
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeDatabase, Text: "otherdb"})
}

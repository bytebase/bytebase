package trino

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
	company := &metadatapb.DatabaseSchemaMetadata{
		Name: "Company",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "dbo",
			Tables: []*metadatapb.TableMetadata{{Name: "Employees"}},
		}},
	}
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "Company",
		DefaultSchema:   "dbo",
		Metadata: func(_ context.Context, _, db string) (string, *model.DatabaseMetadata, error) {
			if db != "Company" {
				return "", nil, nil
			}
			return "", model.NewDatabaseMetadata(company, nil, nil, storepb.Engine_TRINO, false), nil
		},
		ListDatabaseNames: func(context.Context, string) ([]string, error) {
			return []string{"Company", "School"}, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_TRINO, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeDatabase, Text: "school"})
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "employees"})
}

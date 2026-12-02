package mssql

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
			Name:   "MySchema",
			Tables: []*metadatapb.TableMetadata{{Name: "SalaryLevel", Columns: []*metadatapb.ColumnMetadata{{Name: "SalaryUpBound", Type: "int"}}}},
		}},
	}
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "Company",
		DefaultSchema:   "MySchema",
		Metadata: func(_ context.Context, _, db string) (string, *model.DatabaseMetadata, error) {
			if db != "Company" {
				return "", nil, nil
			}
			return db, model.NewDatabaseMetadata(company, nil, nil, storepb.Engine_MSSQL, false), nil
		},
		ListDatabaseNames: func(context.Context, string) ([]string, error) {
			return []string{"Company", "School"}, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_MSSQL, cCtx, "SELECT  FROM SalaryLevel", 1, len("SELECT "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeColumn, Text: "SalaryUpBound", Definition: "Company.MySchema.SalaryLevel | int, NOT NULL"})

	got, err = base.Completion(context.Background(), storepb.Engine_MSSQL, cCtx, "USE ", 1, len("USE "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeDatabase, Text: "School"})
}

package clickhouse

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestClickHouseDiagnose(t *testing.T) {
	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_CLICKHOUSE, "SELECT 1;\nSELECT * FROM t WHERE )")
	require.NoError(t, err)
	require.Len(t, diags, 1)
	require.Equal(t, uint32(1), diags[0].Range.Start.Line)
}

func TestClickHouseCompletion(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name:    "db",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "events"}}}},
	}
	cCtx := base.CompletionContext{
		Scene:           base.SceneTypeAll,
		DefaultDatabase: "db",
		Metadata: func(_ context.Context, _, name string) (string, *model.DatabaseMetadata, error) {
			if name != "db" {
				return "", nil, nil
			}
			return name, model.NewDatabaseMetadata(meta, nil, nil, storepb.Engine_CLICKHOUSE, true), nil
		},
		ListDatabaseNames: func(context.Context, string) ([]string, error) {
			return []string{"db", "other"}, nil
		},
	}
	got, err := base.Completion(context.Background(), storepb.Engine_CLICKHOUSE, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Equal(t, []base.Candidate{
		{Type: base.CandidateTypeDatabase, Text: "db"},
		{Type: base.CandidateTypeDatabase, Text: "other"},
		{Type: base.CandidateTypeTable, Text: "events", Definition: "db.events"},
	}, got)
}

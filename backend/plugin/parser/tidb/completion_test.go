package tidb

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/mysql"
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
			return db, model.NewDatabaseMetadata(meta, nil, nil, storepb.Engine_TIDB, true), nil
		},
		ListDatabaseNames: func(context.Context, string) ([]string, error) {
			return []string{"appdb", "otherdb"}, nil
		},
	}

	got, err := base.Completion(context.Background(), storepb.Engine_TIDB, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeTable, Text: "users"})
	require.Contains(t, got, base.Candidate{Type: base.CandidateTypeDatabase, Text: "otherdb"})

	// TiDB is registered with omni's TiDB completer, not MySQL's: BATCH is TiDB-only.
	batch := base.Candidate{Type: base.CandidateTypeKeyword, Text: "BATCH"}
	mysqlRes, err := base.Completion(context.Background(), storepb.Engine_MYSQL, cCtx, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.NotContains(t, mysqlRes, batch)
	tidbRes, err := base.Completion(context.Background(), storepb.Engine_TIDB, cCtx, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.Contains(t, tidbRes, batch)
}

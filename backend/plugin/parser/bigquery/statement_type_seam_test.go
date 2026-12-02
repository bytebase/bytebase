package bigquery

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestStatementTypeSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_BIGQUERY, "ALTER TABLE users ADD COLUMN status STRING;\nINSERT INTO users (id) VALUES (1);")
	require.NoError(t, err)
	got, err := base.GetStatementTypesWithPosition(storepb.Engine_BIGQUERY, base.ExtractASTs(stmts))
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, storepb.StatementType_ALTER_TABLE, got[0].Type)
	require.Equal(t, storepb.StatementType_INSERT, got[1].Type)
	require.Equal(t, 2, got[1].Line)
}

func TestDiagnoseSeam(t *testing.T) {
	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_BIGQUERY, "SELECT 1;\nSELECT FROM")
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	require.Equal(t, uint32(1), diags[0].Range.Start.Line)
}

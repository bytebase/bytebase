package clickhouse

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestSplitSQLSeam(t *testing.T) {
	stmts, err := base.SplitMultiSQL(storepb.Engine_CLICKHOUSE, "SELECT '中';\nSELECT '文';")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, "\nSELECT '文';", stmts[1].Text)
	require.Equal(t, &storepb.Position{Line: 1, Column: 12}, stmts[1].Start)
	require.Equal(t, &storepb.Position{Line: 2, Column: 12}, stmts[1].End)
	require.Equal(t, &storepb.Range{Start: 13, End: 27}, stmts[1].Range)
}

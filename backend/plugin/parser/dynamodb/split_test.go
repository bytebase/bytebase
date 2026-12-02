package dynamodb

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestSplitSQLSeam(t *testing.T) {
	script := "DELETE FROM Music WHERE Artist = 'Pink Floyd';\n\tINSERT INTO Music VALUE {'Artist': 'Pink Floyd'};"
	stmts, err := base.SplitMultiSQL(storepb.Engine_DYNAMODB, script)
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, "DELETE FROM Music WHERE Artist = 'Pink Floyd';", stmts[0].Text)
	require.Equal(t, int32(1), stmts[0].Start.Line)
	require.Equal(t, int32(1), stmts[0].Start.Column)
	require.Equal(t, "\n\tINSERT INTO Music VALUE {'Artist': 'Pink Floyd'};", stmts[1].Text)
	require.Equal(t, int32(2), stmts[1].End.Line)
}

package tidb

import (
	"testing"

	"github.com/bytebase/omni/tidb/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	result, err := base.ParseStatements(storepb.Engine_TIDB, "CREATE TABLE t (id INT);\nSELECT 1;")
	require.NoError(t, err)
	require.Len(t, result, 2)
	node, ok := GetNode(result[1].AST)
	require.True(t, ok)
	require.IsType(t, &ast.SelectStmt{}, node)
	_, ok = GetNode(nil)
	require.False(t, ok)

	_, err = base.ParseStatements(storepb.Engine_TIDB, "SELECT 1;\nSELECT FROM WHERE;")
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, int32(2), syntaxErr.Position.Line)
}

package snowflake

import (
	"testing"

	omniast "github.com/bytebase/omni/snowflake/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_SNOWFLAKE, "SELECT 1;\n\nCREATE TABLE t1(id INT);")
	require.NoError(t, err)
	require.Len(t, stmts, 2)

	node, ok := GetNode(stmts[1].AST)
	require.True(t, ok)
	require.IsType(t, (*omniast.CreateTableStmt)(nil), node)
	require.Equal(t, int32(stmts[1].BaseLine())+1, stmts[1].AST.ASTStartPosition().Line)

	node, ok = GetNode(nil)
	require.False(t, ok)
	require.Nil(t, node)
}

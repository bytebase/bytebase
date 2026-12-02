package oracle

import (
	"testing"

	"github.com/bytebase/omni/oracle/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_ORACLE, "SELECT 1 FROM DUAL;\n;\nSELECT 2 FROM DUAL;")
	require.NoError(t, err)
	require.Len(t, stmts, 2)

	node, ok := GetNode(stmts[1].AST)
	require.True(t, ok)
	require.IsType(t, &ast.SelectStmt{}, node)
	require.Equal(t, int32(2), stmts[1].AST.ASTStartPosition().Line)
}

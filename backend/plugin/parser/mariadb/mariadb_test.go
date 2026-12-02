package mariadb

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	statements, err := base.ParseStatements(storepb.Engine_MARIADB, "SELECT 1;\nCREATE OR REPLACE TABLE u (a INT);")
	require.NoError(t, err)
	require.Len(t, statements, 2)
	node, ok := GetNode(statements[1].AST)
	require.True(t, ok)
	require.NotNil(t, node)
	require.Equal(t, statements[1].Start, statements[1].AST.ASTStartPosition())

	// The error is at the ')' after DEFAULT.
	_, err = base.ParseStatements(storepb.Engine_MARIADB, "SELECT 1;\nCREATE OR REPLACE TABLE t (a INT DEFAULT);")
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 41}, syntaxErr.Position)
}

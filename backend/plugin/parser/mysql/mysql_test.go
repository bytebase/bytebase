package mysql

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/mysql/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	statements, err := base.ParseStatements(storepb.Engine_MYSQL, "SELECT 1;\nSELECT 2;")
	require.NoError(t, err)
	require.Len(t, statements, 2)
	node, ok := GetNode(statements[1].AST)
	require.True(t, ok)
	require.IsType(t, &ast.SelectStmt{}, node)
	require.Equal(t, &storepb.Position{Line: 1, Column: 10}, statements[1].AST.ASTStartPosition())

	// The error is at the ')' after DEFAULT, column 40 of the second line.
	_, err = base.ParseStatements(storepb.Engine_MYSQL, "SELECT 1;\nSELECT 2; CREATE TABLE t (a INT DEFAULT);")
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 40}, syntaxErr.Position)

	// MySQL is registered with MySQL's parser, not MariaDB's.
	_, err = base.ParseStatements(storepb.Engine_MYSQL, "CREATE OR REPLACE TABLE t (a INT);")
	require.ErrorAs(t, err, &syntaxErr)
}

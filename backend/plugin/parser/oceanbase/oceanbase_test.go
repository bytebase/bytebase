package oceanbase

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	statements, err := base.ParseStatements(storepb.Engine_OCEANBASE, "SELECT 1;\nSELECT 2;")
	require.NoError(t, err)
	require.Len(t, statements, 2)
	node, ok := GetNode(statements[1].AST)
	require.True(t, ok)
	require.NotNil(t, node)

	// The error is at the ')' after DEFAULT, column 40 of the second line.
	_, err = base.ParseStatements(storepb.Engine_OCEANBASE, "SELECT 1;\nSELECT 2; CREATE TABLE t (a INT DEFAULT);")
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 40}, syntaxErr.Position)

	// OceanBase is registered with its own parser, not MariaDB's.
	_, err = base.ParseStatements(storepb.Engine_OCEANBASE, "CREATE OR REPLACE TABLE t (a INT);")
	require.ErrorAs(t, err, &syntaxErr)
}

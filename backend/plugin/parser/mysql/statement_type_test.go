package mysql

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetStatementTypesSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_MYSQL, "CREATE TABLE t (\n  a INT\n);\nSET @x = 1;")
	require.NoError(t, err)
	withPos, err := base.GetStatementTypesWithPosition(storepb.Engine_MYSQL, base.ExtractASTs(stmts))
	require.NoError(t, err)
	require.Len(t, withPos, 2)
	require.Equal(t, storepb.StatementType_CREATE_TABLE, withPos[0].Type)
	require.Equal(t, 3, withPos[0].Line)
	// An unnamed statement stays STATEMENT_TYPE_UNSPECIFIED so SDL gating fails closed.
	require.Equal(t, storepb.StatementType_STATEMENT_TYPE_UNSPECIFIED, withPos[1].Type)
	require.Equal(t, 4, withPos[1].Line)
}

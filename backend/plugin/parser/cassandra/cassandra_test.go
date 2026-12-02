package cassandra

import (
	"testing"

	"github.com/bytebase/omni/cassandra/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseCassandraStatementsSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_CASSANDRA, "SELECT * FROM users;\nSELECT * FROM orders;")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, int32(2), stmts[1].Start.Line)
	node, ok := base.ExtractNode[ast.Node](stmts[0].AST)
	require.True(t, ok)
	require.IsType(t, &ast.SelectStmt{}, node)
}

func TestCassandraValidateQuerySeam(t *testing.T) {
	readOnly, allQuery, err := base.ValidateSQLForEditor(storepb.Engine_CASSANDRA, "SELECT * FROM users")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.True(t, allQuery)
}

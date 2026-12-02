package redshift

import (
	"testing"

	redshiftast "github.com/bytebase/omni/redshift/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseStatementsSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_REDSHIFT, "SELECT 1;\nINSERT INTO t VALUES (1);")
	require.NoError(t, err)
	require.Len(t, stmts, 2)

	// Redshift parses with its own omni AST, not PostgreSQL's.
	node, ok := GetNode(stmts[1].AST)
	require.True(t, ok)
	require.IsType(t, &redshiftast.InsertStmt{}, node)
	require.Equal(t, &storepb.Position{Line: 1, Column: 10}, stmts[1].Start)
}

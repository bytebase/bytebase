package dynamodb

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseAndValidateQuerySeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_DYNAMODB, "SELECT * FROM Music;\nSELECT Artist FROM Music;")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, &storepb.Position{Line: 1, Column: 21}, stmts[1].AST.ASTStartPosition())

	readOnly, returnsData, err := base.ValidateSQLForEditor(storepb.Engine_DYNAMODB, "SELECT * FROM Music")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.True(t, returnsData)
}

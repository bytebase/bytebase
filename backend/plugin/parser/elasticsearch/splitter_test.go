package elasticsearch

import (
	"context"
	"testing"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestSplitAndDiagnoseSeam(t *testing.T) {
	// A strict splitter's blank script has no statement.
	empty, err := base.SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "   \n  ")
	require.NoError(t, err)
	require.Nil(t, empty)

	stmts, err := base.SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "GET /users/_search\n{}\n\nGET /orders/_doc/1")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, "GET /orders/_doc/1", stmts[1].Text)
	require.Equal(t, &storepb.Position{Line: 4, Column: 1}, stmts[1].Start)
	require.Equal(t, &storepb.Range{Start: 23, End: 41}, stmts[1].Range)

	// A script holding no request runs whole.
	stmts, err = base.SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "# note\n")
	require.NoError(t, err)
	require.Equal(t, []base.Statement{{Text: "# note\n"}}, stmts)

	invalidDiags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_ELASTICSEARCH, "db.users.find({})")
	require.NoError(t, err)
	require.NotEmpty(t, invalidDiags)
	require.Equal(t, "Syntax check", invalidDiags[0].Source)
	// An error with no end position marks one character.
	require.Equal(t, lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 2}}, invalidDiags[0].Range)
}

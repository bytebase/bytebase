package lsp

import (
	"encoding/json"
	"testing"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestDiagnose(t *testing.T) {
	// A rune offset maps to a 0-based LSP line and character.
	diagnostics := diagnose(storepb.Engine_ORACLE, "SELECT 1 FROM DUAL;\nSELECT '你好' FROM ;")
	require.Len(t, diagnostics, 1)
	diagnostics[0].Message = ""
	require.Equal(t, lsp.Diagnostic{
		Range:    lsp.Range{Start: lsp.Position{Line: 1, Character: 16}, End: lsp.Position{Line: 1, Character: 17}},
		Severity: lsp.SeverityError,
		Source:   "Syntax check",
	}, diagnostics[0])

	for _, engine := range []storepb.Engine{storepb.Engine_MONGODB, storepb.Engine_ENGINE_UNSPECIFIED} {
		payload, err := json.Marshal(lsp.PublishDiagnosticsParams{Diagnostics: diagnose(engine, "db.users.find()")})
		require.NoError(t, err)
		require.Contains(t, string(payload), `"diagnostics":[]`)
	}
}

func TestStatementRanges(t *testing.T) {
	// Characters are UTF-16 code units, so the emoji counts as 2.
	require.Equal(t, []lsp.Range{
		{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 9}},
		{Start: lsp.Position{Line: 1, Character: 2}, End: lsp.Position{Line: 1, Character: 14}},
	}, statementRanges(storepb.Engine_TIDB, "SELECT 1;\n  SELECT '🎉';"))
	require.Empty(t, statementRanges(storepb.Engine_MYSQL, "SELECT 1"))
}

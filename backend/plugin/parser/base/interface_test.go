package base

import (
	"encoding/json"
	"testing"

	lsp "github.com/bytebase/lsp-protocol"
	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestValidateSQLForEditor(t *testing.T) {
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		readOnly  bool
		allQuery  bool
	}{
		{storepb.Engine_POSTGRES, "SET work_mem = '64MB'; SELECT 1;", true, false},
		{storepb.Engine_TIDB, "EXPLAIN ANALYZE DELETE FROM t;", false, true},
		{storepb.Engine_BIGQUERY, "SELECT 1; DELETE FROM t WHERE TRUE", false, false},
		{storepb.Engine_SNOWFLAKE, "SELECT 1", true, true},
		{storepb.Engine_REDIS, "GET hello", true, true},
		// No validator.
		{storepb.Engine_DATABRICKS, "DELETE FROM t", true, true},
	} {
		readOnly, allQuery, err := ValidateSQLForEditor(tc.engine, tc.statement)
		require.NoError(t, err)
		require.Equal(t, tc.readOnly, readOnly, tc.statement)
		require.Equal(t, tc.allQuery, allQuery, tc.statement)
	}
	_, _, err := ValidateSQLForEditor(storepb.Engine_TIDB, "SELECT * FORM invalid_table;")
	require.ErrorAs(t, err, new(*SyntaxError))
}

func TestDiagnose(t *testing.T) {
	// A rune offset maps to a 0-based LSP line and character.
	require.Equal(t, []lsp.Diagnostic{{
		Range:    lsp.Range{Start: lsp.Position{Line: 1, Character: 16}, End: lsp.Position{Line: 1, Character: 17}},
		Severity: lsp.SeverityError,
		Source:   "Syntax check",
		Message:  "",
	}}, withoutMessage(Diagnose(storepb.Engine_ORACLE, "SELECT 1 FROM DUAL;\nSELECT '你好' FROM ;")))

	for _, engine := range []storepb.Engine{storepb.Engine_MONGODB, storepb.Engine_ENGINE_UNSPECIFIED} {
		payload, err := json.Marshal(lsp.PublishDiagnosticsParams{Diagnostics: Diagnose(engine, "db.users.find()")})
		require.NoError(t, err)
		require.Contains(t, string(payload), `"diagnostics":[]`)
	}
}

func withoutMessage(diagnostics []lsp.Diagnostic) []lsp.Diagnostic {
	for i := range diagnostics {
		diagnostics[i].Message = ""
	}
	return diagnostics
}

func TestGetStatementRanges(t *testing.T) {
	// Characters are UTF-16 code units, so the emoji counts as 2.
	require.Equal(t, []lsp.Range{
		{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 9}},
		{Start: lsp.Position{Line: 1, Character: 2}, End: lsp.Position{Line: 1, Character: 14}},
	}, GetStatementRanges(storepb.Engine_TIDB, "SELECT 1;\n  SELECT '🎉';"))
	require.Empty(t, GetStatementRanges(storepb.Engine_MYSQL, "SELECT 1"))
}

func TestExtractChangedResources(t *testing.T) {
	database := testDatabase("db", "app", testTable("t1", "a"))
	database.SearchPath = `"$user", public`
	database.Schemas = append(database.Schemas, &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{testTable("t1", "a")}})
	dbMetadata := model.NewDatabaseMetadata(database, nil, nil, storepb.Engine_POSTGRES, true)
	const script = "SET search_path TO app;\nUPDATE t1 SET a = 1;\nINSERT INTO public.t1 VALUES (1), (2);"
	stmts, err := ParseStatements(storepb.Engine_POSTGRES, script)
	require.NoError(t, err)
	summary, err := ExtractChangedResources(storepb.Engine_POSTGRES, "db", "", dbMetadata, stmts, script)
	require.NoError(t, err)
	require.Equal(t, model.NewChangedResources(dbMetadata,
		omnianalysis.ChangedResource{Database: "db", Schema: "app", Table: "t1"},
		omnianalysis.ChangedResource{Database: "db", Schema: "public", Table: "t1"},
	), summary.ChangedResources)
	require.Equal(t, 1, summary.DMLCount)
	require.Equal(t, 2, summary.InsertCount)
	// A DML statement replays the search path it ran under.
	require.Len(t, summary.DMLStatements, 1)
	require.Equal(t, "SET LOCAL search_path TO \"app\";\nUPDATE t1 SET a = 1;", summary.DMLStatements[0].Text)

	_, err = ExtractChangedResources(storepb.Engine_REDIS, "db", "", nil, nil, "")
	require.EqualError(t, err, "engine REDIS is not supported")
}

// computeNeedDump skips the schema dump of an all-DML sheet.
func TestIsAllDML(t *testing.T) {
	require.True(t, IsAllDML(storepb.Engine_BIGQUERY, "MERGE INTO users t USING staging s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.name = s.name;"))
	// The unparsed statement classifies as UNSPECIFIED rather than vanishing, so
	// a sheet whose DDL omni cannot parse still dumps.
	for range 2 {
		require.False(t, IsAllDML(storepb.Engine_BIGQUERY, "THIS IS NOT SQL;\nINSERT INTO users (id) VALUES (1);"))
	}
	require.False(t, IsAllDML(storepb.Engine_POSTGRES, "-- nothing"))
	require.False(t, IsAllDML(storepb.Engine_REDIS, "SET a b"))
}

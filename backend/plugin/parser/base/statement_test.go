package base

import (
	"fmt"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/tidb/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestSplitMultiSQL(t *testing.T) {
	stmts, err := SplitMultiSQL(storepb.Engine_POSTGRES, "SELECT '你好';\nSELECT 2;\n  ")
	require.NoError(t, err)
	require.Equal(t, []Statement{
		{Text: "SELECT '你好';", Start: &storepb.Position{Line: 1, Column: 1}, End: &storepb.Position{Line: 1, Column: 13}, Range: &storepb.Range{Start: 0, End: 16}},
		{Text: "\nSELECT 2;", Start: &storepb.Position{Line: 1, Column: 13}, End: &storepb.Position{Line: 2, Column: 10}, Range: &storepb.Range{Start: 16, End: 26}},
		{Text: "\n  ", Empty: true, Start: &storepb.Position{Line: 2, Column: 10}, End: &storepb.Position{Line: 3, Column: 3}, Range: &storepb.Range{Start: 26, End: 29}},
	}, stmts)
	require.Equal(t, 0, stmts[1].BaseLine())

	// A strict splitter's blank script has no statement, and one holding no
	// request runs whole.
	stmts, err = SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "   \n  ")
	require.NoError(t, err)
	require.Nil(t, stmts)
	stmts, err = SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "# note\n")
	require.NoError(t, err)
	require.Equal(t, []Statement{{Text: "# note\n"}}, stmts)
	stmts, err = SplitMultiSQL(storepb.Engine_MONGODB, "show dbs;\ndb.users.find({})")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, "db.users.find({})", stmts[1].Text)
	require.Equal(t, &storepb.Position{Line: 2, Column: 1}, stmts[1].Start)

	_, err = SplitMultiSQL(storepb.Engine_REDIS, "GET a")
	require.EqualError(t, err, "engine REDIS is not supported")
}

func TestParseStatements(t *testing.T) {
	stmts, err := ParseStatements(storepb.Engine_TIDB, "SELECT 1;\n;\nSELECT 2;")
	require.NoError(t, err)
	var asts []AST
	for _, stmt := range stmts {
		require.Equal(t, stmt.Empty, stmt.AST == nil)
		if !stmt.Empty {
			asts = append(asts, stmt.AST)
		}
	}
	require.Len(t, stmts, 3)
	require.Len(t, asts, 2)
	require.Equal(t, asts, ExtractASTs(stmts))
	node, ok := ExtractNode[ast.Node](asts[1])
	require.True(t, ok)
	require.IsType(t, &ast.SelectStmt{}, node)
	require.Equal(t, &storepb.Position{Line: 2, Column: 2}, asts[1].StartPosition)

	_, err = ParseStatements(storepb.Engine_POSTGRES, "SELECT 1;\nSELECT '你好' FROM ;")
	var syntaxErr *SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 18}, syntaxErr.Position)

	_, err = ParseStatements(storepb.Engine_REDIS, "GET a")
	require.EqualError(t, err, "engine REDIS is not supported for ParseStatements")
}

func TestExtractNode(t *testing.T) {
	node, ok := ExtractNode[string](&NodeAST{Node: "select-node"})
	require.True(t, ok)
	require.Equal(t, "select-node", node)
	for _, a := range []AST{nil, {}, {Node: 1}} {
		_, ok = ExtractNode[string](a)
		require.False(t, ok)
	}
}

func TestGetStatementTypes(t *testing.T) {
	for _, tc := range []struct {
		engine storepb.Engine
		script string
		want   string
	}{
		// An unnamed statement stays STATEMENT_TYPE_UNSPECIFIED so SDL gating fails closed.
		{storepb.Engine_MYSQL, "CREATE TABLE t (\n  a INT\n);\nSET @x = 1;", "[CREATE_TABLE STATEMENT_TYPE_UNSPECIFIED]"},
		{storepb.Engine_POSTGRES, "CREATE TABLE t1 (\n  id INT\n);\nDROP TABLE t2;\nINSERT INTO t1 VALUES (1);", "[CREATE_TABLE DROP_TABLE INSERT]"},
		{storepb.Engine_COCKROACHDB, "UPSERT INTO t VALUES (1);\nALTER INDEX t@idx RENAME TO idx2;", "[INSERT RENAME_INDEX]"},
		{storepb.Engine_REDSHIFT, "CALL archive_orders(30);", "[EXECUTE]"},
		{storepb.Engine_SPANNER, "CALL cancel_query('12345');", "[EXECUTE]"},
		{storepb.Engine_BIGQUERY, "THIS IS NOT SQL;\nINSERT INTO users (id) VALUES (1);", "[STATEMENT_TYPE_UNSPECIFIED INSERT]"},
	} {
		stmts, err := ParseStatements(tc.engine, tc.script)
		require.NoError(t, err)
		types, err := GetStatementTypes(tc.engine, ExtractASTs(stmts))
		require.NoError(t, err)
		require.Equal(t, tc.want, fmt.Sprint(types), tc.engine)
	}

	stmts, err := ParseStatements(storepb.Engine_ORACLE, "CREATE TABLE t (id NUMBER); INSERT INTO t VALUES (1); INSERT INTO t VALUES (2);")
	require.NoError(t, err)
	types, err := GetStatementTypes(storepb.Engine_ORACLE, ExtractASTs(stmts))
	require.NoError(t, err)
	require.Equal(t, []storepb.StatementType{storepb.StatementType_CREATE_TABLE, storepb.StatementType_INSERT}, types)

	_, err = GetStatementTypes(storepb.Engine_DORIS, nil)
	require.EqualError(t, err, "engine DORIS is not supported")
}

// GetStatementTypes maps omni's statement types onto storepb's by name.
func TestOmniStatementTypeNamesMatchStorepb(t *testing.T) {
	named := map[string]bool{}
	for t0 := omnianalysis.StatementTypeUnspecified; t0.String() != "STATEMENT_TYPE_UNSPECIFIED" || t0 == omnianalysis.StatementTypeUnspecified; t0++ {
		_, ok := storepb.StatementType_value[t0.String()]
		require.True(t, ok, "omni statement type %d is named %q, which storepb lacks", t0, t0.String())
		named[t0.String()] = true
	}
	for name := range storepb.StatementType_value {
		require.True(t, named[name], "omni has no statement type named %s", name)
	}
}

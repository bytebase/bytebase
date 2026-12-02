package mongodb

import (
	"context"
	"testing"

	"github.com/bytebase/omni/mongo/ast"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestParseAndDiagnoseSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_MONGODB, "db.users.find({});\ndb.products.insertOne({name: \"test\"})")
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	require.Equal(t, &storepb.Position{Line: 2, Column: 1}, stmts[1].Start)
	node, ok := base.ExtractNode[ast.Node](stmts[1].AST)
	require.True(t, ok)
	require.NotNil(t, node)

	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_MONGODB, `db.collection.find({`)
	require.NoError(t, err)
	require.NotEmpty(t, diags)
}

func TestGetStatementRangesSeam(t *testing.T) {
	// The Hindi collection name "मिलन-भेंट" has 9 UTF-16 code units (9 runes, 25 UTF-8 bytes).
	ranges, err := base.GetStatementRanges(context.Background(), base.StatementRangeContext{}, storepb.Engine_MONGODB, "db[\"मिलन-भेंट\"].find()\ndb.coll.find()")
	require.NoError(t, err)
	require.Len(t, ranges, 2)
	require.Equal(t, uint32(22), ranges[0].End.Character)
	require.Equal(t, uint32(1), ranges[1].Start.Line)
}

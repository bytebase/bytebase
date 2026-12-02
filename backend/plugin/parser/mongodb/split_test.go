package mongodb

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestSplitSQLSeam(t *testing.T) {
	stmts, err := base.SplitMultiSQL(storepb.Engine_MONGODB, "show dbs;\ndb.users.find({})\ndb.products.drop()")
	require.NoError(t, err)
	require.Len(t, stmts, 3)
	require.Equal(t, "show dbs;", stmts[0].Text)
	require.Equal(t, "db.users.find({})", stmts[1].Text)
	require.Equal(t, "db.products.drop()", stmts[2].Text)
	require.Equal(t, &storepb.Position{Line: 2, Column: 1}, stmts[1].Start)
	require.Equal(t, &storepb.Range{Start: 10, End: 27}, stmts[1].Range)
}

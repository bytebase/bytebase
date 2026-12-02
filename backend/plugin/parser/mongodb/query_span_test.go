package mongodb

import (
	"context"
	"testing"

	"github.com/bytebase/omni/mongo/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetQuerySpanSeam(t *testing.T) {
	ctx := context.Background()

	// A read carries its analysis.
	spans, err := base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_MONGODB, []base.Statement{{Text: `db["users"].findOne({"contact.phone": "123"})`}}, "", "", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, analysis.OpFindOne, spans[0].MongoDBAnalysis.Operation)
	require.Equal(t, []analysis.Predicate{{Path: "contact.phone"}}, spans[0].MongoDBAnalysis.Predicates)

	// Any other statement carries none.
	for _, statement := range []string{`db.users.insertOne({name: "bob"})`, `db.users.find().explain()`, `db.users.find({}); db.users.findOne({})`} {
		spans, err := base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_MONGODB, []base.Statement{{Text: statement}}, "", "", false)
		require.NoError(t, err, statement)
		require.Nil(t, spans[0].MongoDBAnalysis, statement)
	}

	spans, err = base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_MONGODB, []base.Statement{{Text: `db.users.getIndexes()`}}, "", "", false)
	require.NoError(t, err)
	require.Equal(t, base.SelectInfoSchema, spans[0].Type)

	// A syntax error is returned.
	_, err = base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_MONGODB, []base.Statement{{Text: `db.users.find({`}}, "", "", false)
	require.Error(t, err)
}

package cosmosdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetQuerySpanSeam(t *testing.T) {
	ctx := context.Background()

	spans, err := base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_COSMOSDB, []base.Statement{{Text: `SELECT c.category FROM container c WHERE c.addresses[1].country = 'Canada'`}}, "", "", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, "container.category", spans[0].CosmosDBAnalysis.Projections[0].SourcePaths[0].String())
	require.Equal(t, "container.addresses[1].country", spans[0].CosmosDBAnalysis.Predicates[0].String())

	// A blank statement has no analysis.
	spans, err = base.GetQuerySpan(ctx, base.GetQuerySpanContext{}, storepb.Engine_COSMOSDB, []base.Statement{{Text: "  "}}, "", "", false)
	require.NoError(t, err)
	require.Nil(t, spans[0].CosmosDBAnalysis)
}

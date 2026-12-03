package v1

import (
	"context"
	"testing"

	"github.com/bytebase/omni/document"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// cosmosDBTestSchema masks email and contact.phone.
func cosmosDBTestSchema() *document.Schema {
	return &document.Schema{Type: document.Object, Properties: map[string]*document.Schema{
		"email":   {Tag: masker.DefaultSemanticTypeID},
		"contact": {Type: document.Object, Properties: map[string]*document.Schema{"phone": {Tag: masker.DefaultSemanticTypeID}}},
	}}
}

func cosmosDBMaskers() map[string]masker.Masker {
	return map[string]masker.Masker{
		masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker(),
	}
}

func getCosmosDBQuerySpan(t *testing.T, query string) *base.QuerySpan {
	t.Helper()
	spans, err := base.GetQuerySpan(context.TODO(), base.GetQuerySpanContext{}, storepb.Engine_COSMOSDB, []base.Statement{{Text: query}}, "", "", false)
	require.NoError(t, err)
	return spans[0]
}

func TestCosmosDBMaskResults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query string
		value string
		want  string
	}{
		{query: `SELECT * FROM c`, value: `{"name":"Alice","email":"alice@example.com"}`, want: `{"email":"******","name":"Alice"}`},
		{query: `SELECT c.name, c.contact.phone AS phone FROM c`, value: `{"name":"Alice","phone":"123-456"}`, want: `{"name":"Alice","phone":"******"}`},
		{query: `SELECT VALUE c.email FROM c`, value: `"alice@example.com"`, want: `"******"`},
		{query: `SELECT VALUE c.name FROM c`, value: `"Alice"`, want: `"Alice"`},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			t.Parallel()
			result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: tc.value}}}}}}
			require.NoError(t, maskCosmosDBResults(getCosmosDBQuerySpan(t, tc.query).CosmosDBAnalysis, []*v1pb.QueryResult{result}, cosmosDBTestSchema(), cosmosDBMaskers()))
			require.Equal(t, tc.want, result.Rows[0].Values[0].GetStringValue())
		})
	}
}

func TestCosmosDBPredicateRefusal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query string
		want  string
	}{
		{query: `SELECT * FROM c WHERE c.email != "test@example.com"`, want: `using path "c.email"`},
		{query: `SELECT * FROM c WHERE c.contact.phone = "123-456"`, want: `using path "c.contact.phone" tagged by semantic type "bb.default" in WHERE clause is not allowed`},
		{query: `SELECT * FROM c WHERE c.country != "US" AND c._ts > 1743702439`},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			t.Parallel()
			result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: `{"name":"Alice"}`}}}}}, RowsCount: 1}
			require.NoError(t, maskCosmosDBResults(getCosmosDBQuerySpan(t, tc.query).CosmosDBAnalysis, []*v1pb.QueryResult{result}, cosmosDBTestSchema(), cosmosDBMaskers()))
			if tc.want == "" {
				require.Empty(t, result.Error)
				require.Len(t, result.Rows, 1)
				return
			}
			require.Contains(t, result.Error, tc.want)
			require.Empty(t, result.Rows)
		})
	}
}

package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	cosmosdbparser "github.com/bytebase/bytebase/backend/plugin/parser/cosmosdb"
)

// cosmosDBTestSchema returns a schema for a container with:
//
//	name (string), email (string, masked), country (string), population (number),
//	_ts (number), location (object, masked), contact.phone (string, masked), contact.city (string)
func cosmosDBTestSchema() *storepb.ObjectSchema {
	return &storepb.ObjectSchema{
		Type: storepb.ObjectSchema_OBJECT,
		Kind: &storepb.ObjectSchema_StructKind_{
			StructKind: &storepb.ObjectSchema_StructKind{
				Properties: map[string]*storepb.ObjectSchema{
					"name":       {Type: storepb.ObjectSchema_STRING},
					"email":      {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
					"country":    {Type: storepb.ObjectSchema_STRING},
					"population": {Type: storepb.ObjectSchema_NUMBER},
					"status":     {Type: storepb.ObjectSchema_STRING},
					"age":        {Type: storepb.ObjectSchema_NUMBER},
					"score":      {Type: storepb.ObjectSchema_NUMBER},
					"_ts":        {Type: storepb.ObjectSchema_NUMBER},
					"_etag":      {Type: storepb.ObjectSchema_STRING},
					"location": {
						Type:         storepb.ObjectSchema_OBJECT,
						SemanticType: masker.DefaultSemanticTypeID,
						Kind: &storepb.ObjectSchema_StructKind_{
							StructKind: &storepb.ObjectSchema_StructKind{
								Properties: map[string]*storepb.ObjectSchema{
									"type":        {Type: storepb.ObjectSchema_STRING},
									"coordinates": {Type: storepb.ObjectSchema_ARRAY},
								},
							},
						},
					},
					"contact": {
						Type: storepb.ObjectSchema_OBJECT,
						Kind: &storepb.ObjectSchema_StructKind_{
							StructKind: &storepb.ObjectSchema_StructKind{
								Properties: map[string]*storepb.ObjectSchema{
									"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
									"city":  {Type: storepb.ObjectSchema_STRING},
								},
							},
						},
					},
				},
			},
		},
	}
}

func cosmosDBMaskers() map[string]masker.Masker {
	return map[string]masker.Masker{
		masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker(),
	}
}

func getCosmosDBQuerySpan(t *testing.T, query string) *base.QuerySpan {
	t.Helper()
	span, err := cosmosdbparser.GetQuerySpan(context.TODO(), base.GetQuerySpanContext{}, base.Statement{Text: query}, "", "", false)
	require.NoError(t, err)
	return span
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
			require.NoError(t, maskCosmosDBResults(getCosmosDBQuerySpan(t, tc.query).CosmosDBAnalysis, []*v1pb.QueryResult{result}, documentSchema(cosmosDBTestSchema()), cosmosDBMaskers()))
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
			require.NoError(t, maskCosmosDBResults(getCosmosDBQuerySpan(t, tc.query).CosmosDBAnalysis, []*v1pb.QueryResult{result}, documentSchema(cosmosDBTestSchema()), cosmosDBMaskers()))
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

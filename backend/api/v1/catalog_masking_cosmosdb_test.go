package v1

import (
	"context"
	"encoding/json"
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

func TestCosmosDBMaskDocument(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		query string
		input string
		want  string
	}{
		{name: "select top", query: `SELECT TOP 10 c.name, c.email FROM c`, input: `{"name":"Alice","email":"alice@example.com"}`, want: `{"name":"Alice","email":"******"}`},
		{name: "select star", query: `SELECT * FROM c`, input: `{"name":"Alice","email":"alice@example.com","country":"US"}`, want: `{"name":"Alice","email":"******","country":"US"}`},
		{name: "select top star", query: `SELECT TOP 5 * FROM c`, input: `{"name":"Alice","email":"alice@example.com"}`, want: `{"name":"Alice","email":"******"}`},
		{name: "functions in select", query: `SELECT c.name, c.email, UPPER(c.country) AS upperCountry FROM c`, input: `{"name":"Alice","email":"alice@example.com","upperCountry":"US"}`, want: `{"name":"Alice","email":"******","upperCountry":"US"}`},
		{name: "aggregation", query: `SELECT COUNT(1) AS totalRecords FROM c`, input: `{"totalRecords":42}`, want: `{"totalRecords":42}`},
		{name: "group by", query: `SELECT c.country, COUNT(1) AS cnt FROM c GROUP BY c.country`, input: `{"country":"US","cnt":5}`, want: `{"country":"US","cnt":5}`},
		{name: "order by", query: `SELECT c.name, c.email FROM c ORDER BY c.name ASC`, input: `{"name":"Alice","email":"alice@example.com"}`, want: `{"name":"Alice","email":"******"}`},
		{name: "offset limit", query: `SELECT c.name, c.email FROM c ORDER BY c.name OFFSET 0 LIMIT 10`, input: `{"name":"Alice","email":"alice@example.com"}`, want: `{"name":"Alice","email":"******"}`},
		{name: "string functions", query: `SELECT UPPER(c.name) AS upperName, LOWER(c.country) AS lowerCountry, LENGTH(c.name) AS nameLen FROM c`, input: `{"upperName":"ALICE","lowerCountry":"us","nameLen":5}`, want: `{"upperName":"ALICE","lowerCountry":"us","nameLen":5}`},
		{name: "math functions", query: `SELECT c.name, ROUND(c.score) AS roundedScore FROM c`, input: `{"name":"Alice","roundedScore":95}`, want: `{"name":"Alice","roundedScore":95}`},
		{name: "type check functions", query: `SELECT c.name, IS_STRING(c.name) AS isStr, IS_NUMBER(c.population) AS isNum FROM c`, input: `{"name":"Alice","isStr":true,"isNum":true}`, want: `{"name":"Alice","isStr":true,"isNum":true}`},
		{name: "underscore fields", query: `SELECT c._ts, c._etag, c.name FROM c`, input: `{"_ts":1743702439,"_etag":"abc123","name":"Alice"}`, want: `{"_ts":1743702439,"_etag":"abc123","name":"Alice"}`},
		{name: "nested field projection", query: `SELECT c.name, c.contact.phone AS phone FROM c`, input: `{"name":"Alice","phone":"123-456"}`, want: `{"name":"Alice","phone":"******"}`},
		{name: "distinct value", query: `SELECT DISTINCT VALUE c.country FROM c`, input: `{"country":"US"}`, want: `{"country":"US"}`},
		{name: "distinct value sensitive", query: `SELECT DISTINCT VALUE c.email FROM c`, input: `{"email":"alice@example.com"}`, want: `{"email":"******"}`},
		{name: "geospatial", query: `SELECT c.name, ST_DISTANCE(c.location, {"type": "Point", "coordinates": [55.2708, 25.2048]}) AS dist FROM c`, input: `{"name":"Alice","dist":1234.5}`, want: `{"name":"Alice","dist":"******"}`},
		{name: "arithmetic projection", query: `SELECT c.name, c.population / 1000 AS popK FROM c`, input: `{"name":"Alice","popK":1}`, want: `{"name":"Alice","popK":1}`},
		{name: "string concat projection", query: `SELECT c.name || " - " || c.country AS label FROM c`, input: `{"label":"Alice - US"}`, want: `{"label":"Alice - US"}`},
		{name: "string concat with sensitive field", query: `SELECT c.name || " - " || c.email AS label FROM c`, input: `{"label":"Alice - alice@example.com"}`, want: `{"label":"******"}`},
		{name: "nested function projection", query: `SELECT c.name, ROUND(StringToNumber(c.population)) AS rounded FROM c`, input: `{"name":"Alice","rounded":1000}`, want: `{"name":"Alice","rounded":1000}`},
		{name: "arithmetic on function projection", query: `SELECT CONCAT(c.name, " - ", c.country) AS label, StringToNumber(c.population) / 1000 AS populationInThousands FROM c`, input: `{"label":"Alice - US","populationInThousands":1}`, want: `{"label":"Alice - US","populationInThousands":1}`},
		{name: "expr with sensitive field alias", query: `SELECT UPPER(c.name) AS email FROM c`, input: `{"email":"ALICE"}`, want: `{"email":"ALICE"}`},
		{name: "expr mixed with direct fields", query: `SELECT c.email, UPPER(c.name) AS upperName, c.population / 1000 AS popK FROM c`, input: `{"email":"alice@example.com","upperName":"ALICE","popK":1}`, want: `{"email":"******","upperName":"ALICE","popK":1}`},
		{name: "expr on sensitive field non matching alias", query: `SELECT UPPER(c.email) AS upperEmail FROM c`, input: `{"upperEmail":"ALICE@EXAMPLE.COM"}`, want: `{"upperEmail":"******"}`},
		{name: "concat with sensitive arg", query: `SELECT CONCAT(c.name, " <", c.email, ">") AS display FROM c`, input: `{"display":"Alice <alice@example.com>"}`, want: `{"display":"******"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.input), &doc))
			masked, err := walkAndMaskJSON(doc, cosmosDBSourcePaths(getCosmosDBQuerySpan(t, tc.query).CosmosDBAnalysis), cosmosDBTestSchema(), cosmosDBMaskers())
			require.NoError(t, err)
			got, err := json.Marshal(masked)
			require.NoError(t, err)
			requireJSONEqual(t, tc.want, string(got))
		})
	}
}

// TestCosmosDBMaskValue masks SELECT VALUE results, which the driver returns
// as bare JSON scalars rather than objects.
func TestCosmosDBMaskValue(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query string
		value string
		want  string
	}{
		{query: `SELECT VALUE c.email FROM container c`, value: `"alice@example.com"`, want: `"******"`},
		{query: `SELECT VALUE c.name FROM container c`, value: `"Alice"`, want: `"Alice"`},
		{query: `SELECT VALUE COUNT(1) FROM c`, value: `42`, want: `42`},
		{query: `SELECT VALUE CONCAT(c.name, " <", c.email, ">") FROM container c`, value: `"Alice <alice@example.com>"`, want: `"******"`},
		{query: `SELECT VALUE CONCAT(c.name, " - ", c.country) FROM container c`, value: `"Alice - US"`, want: `"Alice - US"`},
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
		{query: `SELECT * FROM c WHERE c.email IN ("alice@example.com", "bob@example.com")`, want: `using path "c.email"`},
		{query: `SELECT * FROM c WHERE c.contact.phone = "123-456"`, want: `using path "c.contact.phone"`},
		{query: `SELECT * FROM c WHERE CONTAINS(c.email, "example")`, want: `using path "c.email"`},
		{query: `SELECT * FROM c WHERE c.age BETWEEN 18 AND 65`},
		{query: `SELECT * FROM c WHERE c.country IN ("US", "UK", "CA")`},
		{query: `SELECT * FROM c WHERE c.status != "inactive"`},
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

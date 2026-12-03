package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/bytebase/omni/document"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// testElasticsearchMasking is a synced database of users, whose email is
// masked, and orders, which is not, with the alias everything on both.
func testElasticsearchMasking() *esanalysis.Masking {
	return esanalysis.NewMasking(&document.Database{
		Metadata: &metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{
				Tables:   []*metadatapb.TableMetadata{{Name: "orders"}, {Name: "users"}},
				Synonyms: []*metadatapb.SynonymMetadata{{Name: "everything", TargetName: "orders"}, {Name: "everything", TargetName: "users"}},
			}},
		},
		Tables: []document.Table{{Name: "users", Schema: &document.Schema{Properties: map[string]*document.Schema{"email": {Tag: masker.DefaultSemanticTypeID}}}}},
	})
}

func testElasticsearchSpans(t *testing.T, request string) []*parserbase.QuerySpan {
	t.Helper()
	spans, err := parserbase.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, storepb.Engine_ELASTICSEARCH, []parserbase.Statement{{Text: request}}, "", "", false)
	require.NoError(t, err)
	require.NotNil(t, spans[0].ElasticsearchAnalysis, request)
	return spans
}

func TestCheckElasticsearch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		request   string
		want      string
		predicate bool
	}{
		{request: "GET users/_search"},
		{request: "GET newindex,other/_search", want: `cannot tell which indices "newindex", "other" read when data masking is configured; name synced indices, aliases or data streams, or sync the database`},
		{request: "POST _sql\n{\"query\":\"SELECT email FROM users\"}", want: "this Elasticsearch API is not supported when data masking is configured on the target index"},
		{request: "GET users/_search\n{\"aggs\":{\"a\":{\"terms\":{\"field\":\"email\"}}},\"suggest\":{}}", want: "the following features are not supported when data masking is configured: aggregations, suggest"},
		{request: "GET everything/_source/1", want: `a _source read of "orders", "users" is not supported when data masking is configured; name one index`},
		{request: "GET users/_search\n{\"query\":{\"term\":{\"email\":\"g\"}}}", want: `using field "email" tagged by semantic type "bb.default" in query predicate is not allowed`, predicate: true},
		{request: "GET users/_search\n{\"sort\":{\"_script\":{\"type\":\"number\",\"script\":\"0\"}}}", want: "the values of a script sort cannot be masked; sort by fields", predicate: true},
	}
	for _, tc := range tests {
		t.Run(tc.request, func(t *testing.T) {
			t.Parallel()
			err := checkElasticsearch(testElasticsearchMasking(), testElasticsearchSpans(t, tc.request))
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, "invalid_argument: "+tc.want)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			var refusal *errPredicateRefusal
			require.Equal(t, tc.predicate, errors.As(err, &refusal))
			if refusal != nil {
				require.Equal(t, tc.want, refusal.message)
			}
		})
	}
}

func TestMaskElasticsearchResults(t *testing.T) {
	t.Parallel()
	maskers := map[string]masker.Masker{masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker()}
	tests := []struct {
		request   string
		column    string
		value     string
		want      string
		wantError string
		wantFail  string
	}{
		{
			request: "GET orders,users/_search",
			column:  "hits",
			value:   `{"hits":[{"_index":"orders","_source":{"email":"o@x"}},{"_index":"users","_source":{"email":"u@x","id":9007199254740993}}]}`,
			want:    `{"hits":[{"_index":"orders","_source":{"email":"o@x"}},{"_index":"users","_source":{"email":"******","id":9007199254740993}}]}`,
		},
		{request: "GET users/_source/1", column: "email", value: `"u@x"`, want: `"******"`},
		{
			request:   "GET orders*/_search",
			column:    "hits",
			value:     `{"hits":[{"_index":"orders-new","_source":{"email":"n@x"}}]}`,
			wantError: `the result holds documents of index "orders-new", which is not synced, and data masking is configured; sync the database and run the query again`,
		},
		{
			request:   "GET users/_search\n{\"sort\":{\"_script\":{\"type\":\"string\",\"script\":\"doc['email'].value\"}}}",
			column:    "hits",
			value:     `{"hits":[{"_index":"users","sort":["u@x"]}]}`,
			wantError: "failed to mask hit 0: the values of a script sort cannot be masked; sort by fields",
		},
		{request: "GET users/_search", column: "hits", value: `{`, wantFail: "internal: failed to mask ES response: failed to unmarshal hits column: unexpected EOF"},
	}
	for _, tc := range tests {
		t.Run(tc.request, func(t *testing.T) {
			t.Parallel()
			row := &v1pb.QueryRow{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: tc.value}}}}
			result := &v1pb.QueryResult{ColumnNames: []string{tc.column}, Rows: []*v1pb.QueryRow{row}, RowsCount: 1}
			err := maskElasticsearchResults(testElasticsearchMasking(), testElasticsearchSpans(t, tc.request), []*v1pb.QueryResult{result}, maskers)
			if tc.wantFail != "" {
				require.EqualError(t, err, tc.wantFail)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantError, result.Error)
			if tc.wantError != "" {
				require.Empty(t, result.Rows)
				require.Zero(t, result.RowsCount)
				return
			}
			require.Equal(t, tc.want, result.Rows[0].Values[0].GetStringValue())
		})
	}
}

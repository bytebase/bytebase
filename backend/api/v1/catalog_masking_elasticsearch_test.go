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
	"github.com/bytebase/bytebase/backend/plugin/db"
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

// testUsersMapping is users' mapping: email, an alias of it, a field email
// copies into, a runtime field and name.
func testUsersMapping() esanalysis.FieldMapping {
	return esanalysis.FieldMapping{
		"email":       {Type: "keyword"},
		"email_alias": {Type: "alias", DerivedFrom: []string{"email"}},
		"all_text":    {Type: "text", DerivedFrom: []string{"email"}},
		"email_rt":    {Type: "keyword", Runtime: true},
		"name":        {Type: "text"},
	}
}

// fakeMappingReader answers the mappings it holds and records the tables each
// read names; err fails every read.
type fakeMappingReader struct {
	mappings esanalysis.Mappings
	err      error
	reads    [][]string
}

func (r *fakeMappingReader) FieldMappings(_ context.Context, tables []string) (esanalysis.Mappings, error) {
	r.reads = append(r.reads, tables)
	if r.err != nil {
		return nil, r.err
	}
	out := esanalysis.Mappings{}
	for _, table := range tables {
		if mapping, ok := r.mappings[table]; ok {
			out[table] = mapping
		}
	}
	return out, nil
}

func testMappingReader() *fakeMappingReader {
	return &fakeMappingReader{mappings: esanalysis.Mappings{"users": testUsersMapping(), "orders": {}}}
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
		{request: "GET users/_search\n{\"query\":{\"term\":{\"email_alias\":\"g\"}}}", want: `using field "email_alias", which holds field "email" tagged by semantic type "bb.default", in query predicate is not allowed`, predicate: true},
		{request: "GET users/_count\n{\"query\":{\"match\":{\"all_text\":\"g\"}}}", want: `using field "all_text", which holds field "email" tagged by semantic type "bb.default", in query predicate is not allowed`, predicate: true},
		{request: "GET users/_search\n{\"fields\":[\"*\"]}", want: `using runtime field "email_rt" of index "users" in a query, sort or fields parameter is not allowed when data masking is configured: its script may read masked fields`, predicate: true},
		{request: "GET users/_search\n{\"sort\":[\"email_rt\"]}", want: `using runtime field "email_rt" of index "users" in a query, sort or fields parameter is not allowed when data masking is configured: its script may read masked fields`, predicate: true},
		{request: "GET users/_search\n{\"query\":{\"term\":{\"level\":\"error\"}}}"},
		{request: "GET users/_search\n{\"query\":{\"term\":{\"name\":\"a\"}},\"fields\":[\"email_alias\",\"all_text\"],\"sort\":[\"email_alias\"]}"},
	}
	for _, tc := range tests {
		t.Run(tc.request, func(t *testing.T) {
			t.Parallel()
			check, err := checkElasticsearch(context.Background(), testElasticsearchMasking(), testMappingReader(), testElasticsearchSpans(t, tc.request))
			if tc.want == "" {
				require.NoError(t, err)
				require.Len(t, check.elasticsearchMappings, 1)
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

// TestCheckElasticsearchReadsMappings reads the mapping of each masked table a
// statement reads, and none for a statement that reads no masked table; a
// mapping it cannot read refuses the statement. Each check reads the mapping
// afresh, so a field added between two statements is masked with no sync.
func TestCheckElasticsearchReadsMappings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	masking := testElasticsearchMasking()
	reader := testMappingReader()
	spans := testElasticsearchSpans(t, "GET orders/_search\n{\"query\":{\"term\":{\"email\":\"g\"}}}")
	check, err := checkElasticsearch(ctx, masking, reader, spans)
	require.NoError(t, err)
	require.Empty(t, reader.reads)
	require.Equal(t, []esanalysis.Mappings{nil}, check.elasticsearchMappings)

	aliased := testElasticsearchSpans(t, "GET everything/_search\n{\"query\":{\"term\":{\"email_alias2\":\"g\"}}}")
	check, err = checkElasticsearch(ctx, masking, reader, aliased)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"users"}}, reader.reads)
	require.Equal(t, testUsersMapping(), check.elasticsearchMappings[0]["users"])

	reader.mappings["users"]["email_alias2"] = &esanalysis.MappedField{Type: "alias", DerivedFrom: []string{"email"}}
	_, err = checkElasticsearch(ctx, masking, reader, aliased)
	require.EqualError(t, err, `invalid_argument: using field "email_alias2", which holds field "email" tagged by semantic type "bb.default", in query predicate is not allowed`)

	failing := &fakeMappingReader{err: errors.New("connection refused")}
	_, err = checkElasticsearch(ctx, masking, failing, testElasticsearchSpans(t, "GET users/_search"))
	require.EqualError(t, err, `failed_precondition: data masking is configured and cannot read the field mappings of "users": connection refused`)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	err = maskElasticsearch(ctx, nil, nil, spans, nil, nil, db.QueryContext{}, nil)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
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
		{
			request: "GET users/_search\n{\"fields\":[\"email_alias\",\"all_text\"],\"sort\":[\"email_alias\"]}",
			column:  "hits",
			value:   `{"hits":[{"_index":"users","fields":{"all_text":["u@x"],"email_alias":["u@x"],"name":["u"]},"highlight":{"email_alias":["<em>u@x</em>"]},"sort":["u@x"]}]}`,
			want:    `{"hits":[{"_index":"users","fields":{"all_text":["******"],"email_alias":["******"],"name":["u"]},"highlight":{"email_alias":["******"]},"sort":["******"]}]}`,
		},
		{
			request:   "GET users/_search",
			column:    "hits",
			value:     `{"hits":[{"_index":"users","fields":{"email_rt":["u@x"]}}]}`,
			wantError: `failed to mask hit 0: the values of runtime field "email_rt" of "users" cannot be masked`,
		},
		{
			request:   "GET users/_search",
			column:    "hits",
			value:     `{"hits":[{"_index":"users","fields":{"email_copy":["u@x"]}}]}`,
			wantError: `failed to mask hit 0: field "email_copy" is not in the mapping of "users" read for the request, so its values cannot be masked; run the request again`,
		},
		{request: "GET users/_search", column: "hits", value: `{`, wantFail: "internal: failed to mask ES response: failed to unmarshal hits column: unexpected EOF"},
	}
	for _, tc := range tests {
		t.Run(tc.request, func(t *testing.T) {
			t.Parallel()
			row := &v1pb.QueryRow{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: tc.value}}}}
			result := &v1pb.QueryResult{ColumnNames: []string{tc.column}, Rows: []*v1pb.QueryRow{row}, RowsCount: 1}
			mappings := []esanalysis.Mappings{{"users": testUsersMapping()}}
			err := maskElasticsearchResults(testElasticsearchMasking(), mappings, testElasticsearchSpans(t, tc.request), []*v1pb.QueryResult{result}, maskers)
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

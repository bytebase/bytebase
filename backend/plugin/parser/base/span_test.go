package base

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func testSpan(gCtx GetQuerySpanContext, engine storepb.Engine, statement Statement, schema string, ignoreCase bool) (*QuerySpan, error) {
	spans, err := GetQuerySpan(context.Background(), gCtx, engine, []Statement{{Text: ";", Empty: true}, statement}, "db", schema, ignoreCase)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpan(t *testing.T) {
	col := func(schema, table, column string) ColumnResource {
		return ColumnResource{Database: "db", Schema: schema, Table: table, Column: column}
	}
	tables := []*metadatapb.TableMetadata{testTable("t", "a", "b")}
	for _, tc := range []struct {
		engine    storepb.Engine
		schema    string
		statement string
		results   SourceColumnSet
		predicate SourceColumnSet
	}{
		{storepb.Engine_POSTGRES, "app", "SELECT a FROM t WHERE b = 1", SourceColumnSet{col("app", "t", "a"): true}, SourceColumnSet{col("app", "t", "b"): true}},
		// Identifier case is ignored.
		{storepb.Engine_MYSQL, "", "SELECT T.a FROM t WHERE T.b = 1", SourceColumnSet{col("", "t", "a"): true}, SourceColumnSet{col("", "t", "b"): true}},
		// The star expands through the metadata getter.
		{storepb.Engine_CASSANDRA, "", "SELECT * FROM t WHERE b = 1", SourceColumnSet{col("", "t", "a"): true}, SourceColumnSet{col("", "t", "b"): true}},
	} {
		span, err := testSpan(GetQuerySpanContext{Catalog: testCatalog(tc.engine, testDatabase("db", tc.schema, tables...))}, tc.engine, Statement{Text: tc.statement}, tc.schema, true)
		require.NoError(t, err, tc.engine)
		require.Equal(t, Select, span.Type, tc.engine)
		require.NoError(t, span.NotFoundError, tc.engine)
		require.Equal(t, tc.results, span.Results[0].SourceColumns, tc.engine)
		require.Equal(t, tc.predicate, span.PredicateColumns, tc.engine)
	}

	spans, err := GetQuerySpan(context.Background(), GetQuerySpanContext{}, storepb.Engine_REDIS, []Statement{{Text: "GET a"}}, "", "", false)
	require.NoError(t, err)
	require.Nil(t, spans)
}

// The SQL editor refuses a query mixing user and system tables by this error.
func TestGetQuerySpanMixedSystemTables(t *testing.T) {
	catalog := testCatalog(storepb.Engine_BIGQUERY, testDatabase("db", "", testTable("t", "a")))
	_, err := testSpan(GetQuerySpanContext{Catalog: catalog}, storepb.Engine_BIGQUERY, Statement{Text: "SELECT * FROM t JOIN INFORMATION_SCHEMA.TABLES ON TRUE"}, "", true)
	require.ErrorIs(t, err, omnianalysis.ErrMixUserSystemTables)
}

func TestGetQuerySpanCatalog(t *testing.T) {
	// The metadata getter's failure shapes; every engine shares this catalog wiring.
	statement := Statement{Text: "SELECT 1"}
	_, err := testSpan(GetQuerySpanContext{}, storepb.Engine_POSTGRES, statement, "", false)
	require.ErrorContains(t, err, "cannot look databases up")
	_, err = testSpan(GetQuerySpanContext{Catalog: testCatalog(storepb.Engine_POSTGRES)}, storepb.Engine_POSTGRES, statement, "", false)
	require.ErrorContains(t, err, `database metadata for database "db" not found`)

	// Each database is read once per script.
	reads := 0
	catalog := testCatalog(storepb.Engine_MYSQL, testDatabase("db", "", testTable("t", "a")))
	get := catalog.GetDatabase
	catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
		reads++
		return get(ctx, name)
	}
	gCtx := GetQuerySpanContext{Catalog: catalog}
	_, err = GetQuerySpan(context.Background(), gCtx, storepb.Engine_MYSQL, []Statement{{Text: "SELECT a FROM t"}, {Text: "SELECT a FROM t"}}, "db", "", false)
	require.NoError(t, err)
	require.Equal(t, 1, reads)

	// A syntax error is positioned from the statement's start in the script.
	_, err = testSpan(gCtx, storepb.Engine_MYSQL, Statement{Text: "SELECT * FORM invalid_table;", Start: &storepb.Position{Line: 3, Column: 1}}, "", false)
	var syntaxErr *SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, 3, syntaxErr.Position.Line)

	// A getter's not-found error comes back as the span's own.
	missing := &omnianalysis.ResourceNotFoundError{Err: errors.New("db missing"), Database: new("MISSING")}
	gCtx = GetQuerySpanContext{Catalog: omnianalysis.Catalog{GetInstanceDatabase: func(context.Context, string, string) (*omnianalysis.Database, error) { return nil, missing }}}
	span, err := testSpan(gCtx, storepb.Engine_ORACLE, Statement{Text: "SELECT id FROM missing.t"}, "", false)
	require.NoError(t, err)
	require.Equal(t, missing, span.NotFoundError)
}

// A document engine's span carries the analysis that masks its documents.
func TestGetQuerySpanDocuments(t *testing.T) {
	span := func(engine storepb.Engine, statement string) *QuerySpan {
		t.Helper()
		span, err := testSpan(GetQuerySpanContext{}, engine, Statement{Text: statement}, "", false)
		require.NoError(t, err, statement)
		return span
	}

	cosmos := span(storepb.Engine_COSMOSDB, `SELECT c.category FROM container c WHERE c.addresses[1].country = 'Canada'`).CosmosDBAnalysis
	require.Equal(t, "container.category", cosmos.Projections[0].SourcePaths[0].String())
	require.Equal(t, "container.addresses[1].country", cosmos.Predicates[0].String())
	require.Equal(t, (*cosmosanalysis.QueryAnalysis)(nil), span(storepb.Engine_COSMOSDB, "  ").CosmosDBAnalysis)

	search := span(storepb.Engine_ELASTICSEARCH, "GET /users/_search\n{\"query\":{\"match\":{\"contact.email\":\"a\"}},\"aggs\":{\"s\":{\"terms\":{\"field\":\"status\"}}}}")
	require.Equal(t, Select, search.Type)
	require.Equal(t, "users", search.ElasticsearchAnalysis.Index)
	require.Equal(t, []esanalysis.BlockedFeature{esanalysis.BlockedFeatureAggs}, search.ElasticsearchAnalysis.BlockedFeatures)
	require.Equal(t, []string{"contact.email"}, search.ElasticsearchAnalysis.PredicateFields)
	require.Equal(t, DDL, span(storepb.Engine_ELASTICSEARCH, "DELETE /users").Type)

	find := span(storepb.Engine_MONGODB, `db["users"].findOne({"contact.phone": "123"})`)
	require.Equal(t, Select, find.Type)
	require.Equal(t, mongoanalysis.OpFindOne, find.MongoDBAnalysis.Operation)
	require.Equal(t, SelectInfoSchema, span(storepb.Engine_MONGODB, "db.users.getIndexes()").Type)
	// Only a single read carries an analysis.
	for _, statement := range []string{`db.users.insertOne({name: "bob"})`, `db.users.find().explain()`, `db.users.find({}); db.users.findOne({})`} {
		require.Nil(t, span(storepb.Engine_MONGODB, statement).MongoDBAnalysis, statement)
	}
	_, err := testSpan(GetQuerySpanContext{}, storepb.Engine_MONGODB, Statement{Text: "db.users.find({"}, "", false)
	require.Error(t, err)
}

func TestOmniResolvedSpan(t *testing.T) {
	require.Nil(t, omniResolvedSpan(nil))
	col := ColumnResource{Instance: "inst", Server: "srv", Database: "db", Schema: "public", Table: "users", Column: "id"}
	dbName, tblName := "db", "missing"
	resolved := omniResolvedSpan(&omnianalysis.ResolvedSpan{
		Type:             omnianalysis.Select,
		ExplainAnalyze:   true,
		SourceColumns:    omnianalysis.ColumnSet{{Database: "db", Table: "users"}: true},
		Results:          []omnianalysis.QuerySpanResult{{Name: "id", SourceColumns: omnianalysis.ColumnSet{col: true}, IsPlainField: true, SelectAsterisk: true, Invisible: true}},
		PredicateColumns: omnianalysis.ColumnSet{col: true},
		NotFoundError:    &omnianalysis.ResourceNotFoundError{Database: &dbName, Table: &tblName},
	})
	require.Equal(t, &QuerySpan{
		Type:             Select,
		ExplainAnalyze:   true,
		SourceColumns:    SourceColumnSet{{Database: "db", Table: "users"}: true},
		Results:          []QuerySpanResult{{Name: "id", SourceColumns: SourceColumnSet{col: true}, IsPlainField: true, SelectAsterisk: true, Invisible: true}},
		PredicateColumns: SourceColumnSet{col: true},
		NotFoundError:    &omnianalysis.ResourceNotFoundError{Database: &dbName, Table: &tblName},
	}, resolved)

	// Absent errors stay untyped nils, and empty results stay non-nil.
	noErrSpan := omniResolvedSpan(&omnianalysis.ResolvedSpan{Type: omnianalysis.DML, Results: []omnianalysis.QuerySpanResult{}})
	require.NoError(t, noErrSpan.NotFoundError)
	require.NoError(t, noErrSpan.FunctionNotSupportedError)
	require.NotNil(t, noErrSpan.Results)

	// A lookup error stands in for the span's not-found error.
	lookupErr := errors.New(`ERROR: column "nope" does not exist (SQLSTATE 42703)`)
	require.Equal(t, lookupErr, omniResolvedSpan(&omnianalysis.ResolvedSpan{LookupError: lookupErr}).NotFoundError)
}

func TestQuerySpanError(t *testing.T) {
	notFound := &omnianalysis.ResourceNotFoundError{Database: new("app")}
	require.Equal(t, notFound, querySpanError(errors.Wrap(notFound, "lookup failed")))
	typeErr := &omnianalysis.TypeNotSupportedError{Type: "PIVOT"}
	require.Equal(t, typeErr, querySpanError(errors.Wrap(typeErr, "in cte")))
	for _, err := range []error{errors.Wrap(omnianalysis.ErrMixUserSystemTables, "in cte"), &SyntaxError{Message: "bad"}, errors.New("other")} {
		require.Equal(t, err, querySpanError(err))
	}
}

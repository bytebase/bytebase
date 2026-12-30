package parser

import (
	"context"
	"fmt"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/tidb/ast"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// testCatalog holds the databases of an instance that folds object names.
func testCatalog(engine storepb.Engine, databases ...*metadatapb.DatabaseSchemaMetadata) omnianalysis.Catalog {
	var names []string
	byName := map[string]*omnianalysis.Database{}
	for _, database := range databases {
		names = append(names, database.Name)
		byName[database.Name] = store.NewDatabaseMetadata(database, nil, nil, engine, false).Omni()
	}
	return omnianalysis.Catalog{
		ListDatabaseNames: func(context.Context) ([]string, error) { return names, nil },
		GetDatabase:       func(_ context.Context, name string) (*omnianalysis.Database, error) { return byName[name], nil },
	}
}

func testTable(name string, columns ...string) *metadatapb.TableMetadata {
	table := &metadatapb.TableMetadata{
		Name:    name,
		Indexes: []*metadatapb.IndexMetadata{{Name: "pk", Primary: true, Unique: true, Expressions: []string{columns[0]}}},
	}
	for _, column := range columns {
		table.Columns = append(table.Columns, &metadatapb.ColumnMetadata{Name: column, Type: "int"})
	}
	return table
}

func testDatabase(schema string, tables ...*metadatapb.TableMetadata) *metadatapb.DatabaseSchemaMetadata {
	return &metadatapb.DatabaseSchemaMetadata{Name: "db", Schemas: []*metadatapb.SchemaMetadata{{Name: schema, Tables: tables}}}
}

func TestSplitMultiSQL(t *testing.T) {
	// Empty segments are left out.
	stmts, err := SplitMultiSQL(storepb.Engine_POSTGRES, "SELECT '你好';\nSELECT 2;\n  ")
	require.NoError(t, err)
	require.Equal(t, []omnianalysis.QuerySpanStatement{
		{Text: "SELECT '你好';", Start: omnianalysis.Position{Line: 1, Column: 1}},
		{Text: "\nSELECT 2;", Start: omnianalysis.Position{Line: 1, Column: 13}},
	}, stmts)

	// A strict splitter's blank script has no statement, and one holding no
	// request runs whole.
	stmts, err = SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "   \n  ")
	require.NoError(t, err)
	require.Nil(t, stmts)
	stmts, err = SplitMultiSQL(storepb.Engine_ELASTICSEARCH, "# note\n")
	require.NoError(t, err)
	require.Equal(t, []omnianalysis.QuerySpanStatement{{Text: "# note\n"}}, stmts)
	stmts, err = SplitMultiSQL(storepb.Engine_MONGODB, "show dbs;\ndb.users.find({})")
	require.NoError(t, err)
	require.Equal(t, omnianalysis.QuerySpanStatement{Text: "db.users.find({})", Start: omnianalysis.Position{Line: 2, Column: 1}}, stmts[1])

	_, err = SplitMultiSQL(storepb.Engine_REDIS, "GET a")
	require.EqualError(t, err, "engine REDIS is not supported")
}

func TestParseStatements(t *testing.T) {
	stmts, err := ParseStatements(storepb.Engine_TIDB, "SELECT 1;\n;\nSELECT 2;")
	require.NoError(t, err)
	// The empty statement is left out.
	require.Len(t, stmts, 2)
	require.IsType(t, &ast.SelectStmt{}, stmts[1].Node)

	_, err = ParseStatements(storepb.Engine_POSTGRES, "SELECT 1;\nSELECT '你好' FROM ;")
	var syntaxErr *omnianalysis.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 18}, syntaxErr.Position)

	_, err = ParseStatements(storepb.Engine_REDIS, "GET a")
	require.EqualError(t, err, "engine REDIS is not supported for ParseStatements")
}

func TestGetStatementTypes(t *testing.T) {
	for _, tc := range []struct {
		engine storepb.Engine
		script string
		want   string
	}{
		// An unnamed statement stays STATEMENT_TYPE_UNSPECIFIED so SDL gating fails closed.
		{storepb.Engine_MYSQL, "CREATE TABLE t (\n  a INT\n);\nSET @x = 1;", "[CREATE_TABLE STATEMENT_TYPE_UNSPECIFIED]"},
		{storepb.Engine_BIGQUERY, "THIS IS NOT SQL;\nINSERT INTO users (id) VALUES (1);", "[STATEMENT_TYPE_UNSPECIFIED INSERT]"},
	} {
		stmts, err := ParseStatements(tc.engine, tc.script)
		require.NoError(t, err)
		types, err := GetStatementTypes(tc.engine, stmts)
		require.NoError(t, err)
		require.Equal(t, tc.want, fmt.Sprint(types), tc.engine)
	}

	stmts, err := ParseStatements(storepb.Engine_ORACLE, "CREATE TABLE t (id NUMBER); INSERT INTO t VALUES (1); INSERT INTO t VALUES (2);")
	require.NoError(t, err)
	types, err := GetStatementTypes(storepb.Engine_ORACLE, stmts)
	require.NoError(t, err)
	require.Equal(t, []storepb.StatementType{storepb.StatementType_CREATE_TABLE, storepb.StatementType_INSERT}, types)

	_, err = GetStatementTypes(storepb.Engine_DORIS, nil)
	require.EqualError(t, err, "engine DORIS is not supported")
}

// GetStatementTypes maps omni's statement types onto storepb's by name.
func TestOmniStatementTypeNamesMatchStorepb(t *testing.T) {
	named := map[string]bool{}
	for t0 := omnianalysis.StatementTypeUnspecified; t0.String() != "STATEMENT_TYPE_UNSPECIFIED" || t0 == omnianalysis.StatementTypeUnspecified; t0++ {
		_, ok := storepb.StatementType_value[t0.String()]
		require.True(t, ok, "omni statement type %d is named %q, which storepb lacks", t0, t0.String())
		named[t0.String()] = true
	}
	for name := range storepb.StatementType_value {
		require.True(t, named[name], "omni has no statement type named %s", name)
	}
}

func testSpan(request omnianalysis.QuerySpanRequest, engine storepb.Engine, statement omnianalysis.QuerySpanStatement) (*omnianalysis.ResolvedSpan, error) {
	request.DefaultDatabase = "db"
	spans, err := GetQuerySpan(context.Background(), engine, request, []omnianalysis.QuerySpanStatement{statement})
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpan(t *testing.T) {
	col := func(schema, table, column string) omnianalysis.ColumnResource {
		return omnianalysis.ColumnResource{Database: "db", Schema: schema, Table: table, Column: column}
	}
	tables := []*metadatapb.TableMetadata{testTable("t", "a", "b")}
	for _, tc := range []struct {
		engine    storepb.Engine
		schema    string
		statement string
		results   omnianalysis.ColumnSet
		predicate omnianalysis.ColumnSet
	}{
		{storepb.Engine_POSTGRES, "app", "SELECT a FROM t WHERE b = 1", omnianalysis.ColumnSet{col("app", "t", "a"): true}, omnianalysis.ColumnSet{col("app", "t", "b"): true}},
		// Identifier case is ignored.
		{storepb.Engine_MYSQL, "", "SELECT T.a FROM t WHERE T.b = 1", omnianalysis.ColumnSet{col("", "t", "a"): true}, omnianalysis.ColumnSet{col("", "t", "b"): true}},
		// The star expands through the metadata getter.
		{storepb.Engine_CASSANDRA, "", "SELECT * FROM t WHERE b = 1", omnianalysis.ColumnSet{col("", "t", "a"): true}, omnianalysis.ColumnSet{col("", "t", "b"): true}},
	} {
		request := omnianalysis.QuerySpanRequest{DefaultSchema: tc.schema, IgnoreCaseSensitive: true, Catalog: testCatalog(tc.engine, testDatabase(tc.schema, tables...))}
		span, err := testSpan(request, tc.engine, omnianalysis.QuerySpanStatement{Text: tc.statement})
		require.NoError(t, err, tc.engine)
		require.Equal(t, omnianalysis.Select, span.Type, tc.engine)
		require.NoError(t, span.LookupFailure(), tc.engine)
		require.Equal(t, tc.results, span.Results[0].SourceColumns, tc.engine)
		require.Equal(t, tc.predicate, span.PredicateColumns, tc.engine)
	}

	spans, err := GetQuerySpan(context.Background(), storepb.Engine_REDIS, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: "GET a"}})
	require.NoError(t, err)
	require.Nil(t, spans)
	spans, err = GetQuerySpan(context.Background(), storepb.Engine_POSTGRES, omnianalysis.QuerySpanRequest{}, nil)
	require.NoError(t, err)
	require.Nil(t, spans)
}

// The SQL editor refuses a query mixing user and system tables by this error.
func TestGetQuerySpanMixedSystemTables(t *testing.T) {
	catalog := testCatalog(storepb.Engine_BIGQUERY, testDatabase("", testTable("t", "a")))
	_, err := testSpan(omnianalysis.QuerySpanRequest{IgnoreCaseSensitive: true, Catalog: catalog}, storepb.Engine_BIGQUERY, omnianalysis.QuerySpanStatement{Text: "SELECT * FROM t JOIN INFORMATION_SCHEMA.TABLES ON TRUE"})
	require.ErrorIs(t, err, omnianalysis.ErrMixUserSystemTables)
}

func TestGetQuerySpanCatalog(t *testing.T) {
	// The metadata getter's failure shapes; every engine shares this catalog wiring.
	statement := omnianalysis.QuerySpanStatement{Text: "SELECT 1"}
	_, err := testSpan(omnianalysis.QuerySpanRequest{}, storepb.Engine_POSTGRES, statement)
	require.ErrorContains(t, err, "cannot look databases up")
	_, err = testSpan(omnianalysis.QuerySpanRequest{Catalog: testCatalog(storepb.Engine_POSTGRES)}, storepb.Engine_POSTGRES, statement)
	require.ErrorContains(t, err, `database metadata for database "db" not found`)

	// Each database is read once per script.
	reads := 0
	catalog := testCatalog(storepb.Engine_MYSQL, testDatabase("", testTable("t", "a")))
	get := catalog.GetDatabase
	catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
		reads++
		return get(ctx, name)
	}
	request := omnianalysis.QuerySpanRequest{DefaultDatabase: "db", Catalog: catalog}
	_, err = GetQuerySpan(context.Background(), storepb.Engine_MYSQL, request, []omnianalysis.QuerySpanStatement{{Text: "SELECT a FROM t"}, {Text: "SELECT a FROM t"}})
	require.NoError(t, err)
	require.Equal(t, 1, reads)

	// A syntax error is positioned from the statement's start in the script,
	// and a statement with no position starts it.
	for start, line := range map[omnianalysis.Position]int{{Line: 3, Column: 1}: 3, {}: 1} {
		_, err = testSpan(request, storepb.Engine_MYSQL, omnianalysis.QuerySpanStatement{Text: "SELECT * FORM invalid_table;", Start: start})
		var syntaxErr *omnianalysis.SyntaxError
		require.ErrorAs(t, err, &syntaxErr)
		require.Equal(t, line, syntaxErr.Position.Line)
	}

	// A getter's not-found error comes back as the span's own.
	missing := &omnianalysis.ResourceNotFoundError{Err: errors.New("db missing"), Database: new("MISSING")}
	request = omnianalysis.QuerySpanRequest{Catalog: omnianalysis.Catalog{GetInstanceDatabase: func(context.Context, string, string) (*omnianalysis.Database, error) { return nil, missing }}}
	span, err := testSpan(request, storepb.Engine_ORACLE, omnianalysis.QuerySpanStatement{Text: "SELECT id FROM missing.t"})
	require.NoError(t, err)
	require.Equal(t, missing, span.NotFoundError)
}

// A statement whose columns cannot be traced still tells what it accesses.
func TestGetStatementAccesses(t *testing.T) {
	reads := 0
	database := testDatabase("", testTable("t", "a"))
	database.Schemas[0].Views = []*metadatapb.ViewMetadata{{Name: "v", Definition: "not a query"}}
	catalog := testCatalog(storepb.Engine_MYSQL, database)
	get := catalog.GetDatabase
	catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
		reads++
		return get(ctx, name)
	}
	request := omnianalysis.QuerySpanRequest{DefaultDatabase: "db", Catalog: catalog}
	statements := []omnianalysis.QuerySpanStatement{{Text: "SELECT a FROM t"}, {Text: "SELECT a FROM v WHERE a = 1"}}

	require.True(t, ResolvesAccess(storepb.Engine_MYSQL))
	_, err := GetQuerySpan(context.Background(), storepb.Engine_MYSQL, request, statements)
	require.Error(t, err)
	reads = 0
	accesses, err := GetStatementAccesses(context.Background(), storepb.Engine_MYSQL, request, statements)
	require.NoError(t, err)
	require.Equal(t, 1, reads)
	table, view := omnianalysis.ColumnResource{Database: "db", Table: "t"}, omnianalysis.ColumnResource{Database: "db", Table: "v"}
	require.Len(t, accesses, 2)
	require.Equal(t, omnianalysis.ColumnSet{table: true}, accesses[0].Tables)
	require.Empty(t, accesses[0].Unexpanded)
	require.False(t, accesses[0].HasConditions)
	require.Equal(t, omnianalysis.ColumnSet{view: true}, accesses[1].Tables)
	require.Equal(t, omnianalysis.ColumnSet{view: true}, accesses[1].Unexpanded)
	require.True(t, accesses[1].HasConditions)

	// A statement with no position starts the script.
	_, err = GetStatementAccesses(context.Background(), storepb.Engine_MYSQL, request, []omnianalysis.QuerySpanStatement{{Text: "SELECT * FORM t"}})
	var syntaxErr *omnianalysis.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, 1, syntaxErr.Position.Line)

	accesses, err = GetStatementAccesses(context.Background(), storepb.Engine_MYSQL, request, nil)
	require.NoError(t, err)
	require.Nil(t, accesses)
	require.False(t, ResolvesAccess(storepb.Engine_COCKROACHDB))
	_, err = GetStatementAccesses(context.Background(), storepb.Engine_COCKROACHDB, request, statements)
	require.Error(t, err)
}

func TestValidateSQLForEditor(t *testing.T) {
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		readOnly  bool
		allQuery  bool
	}{
		{storepb.Engine_POSTGRES, "SET work_mem = '64MB'; SELECT 1;", true, false},
		{storepb.Engine_DATABRICKS, "DELETE FROM t", false, false},
	} {
		readOnly, allQuery, err := ValidateSQLForEditor(tc.engine, tc.statement)
		require.NoError(t, err)
		require.Equal(t, tc.readOnly, readOnly, tc.statement)
		require.Equal(t, tc.allQuery, allQuery, tc.statement)
	}
	_, _, err := ValidateSQLForEditor(storepb.Engine_TIDB, "SELECT * FORM invalid_table;")
	require.ErrorAs(t, err, new(*omnianalysis.SyntaxError))
	readOnly, _, err := ValidateSQLForEditor(storepb.Engine_ELASTICSEARCH, "SELECT 1")
	require.Error(t, err, "an engine with no validator has no verdict")
	require.False(t, readOnly)
}

func TestExtractChangedResources(t *testing.T) {
	database := testDatabase("app", testTable("t1", "a"))
	database.SearchPath = `"$user", public`
	database.Schemas = append(database.Schemas, &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{testTable("t1", "a")}})
	dbMetadata := store.NewDatabaseMetadata(database, nil, nil, storepb.Engine_POSTGRES, true)
	const script = "SET search_path TO app;\nUPDATE t1 SET a = 1;\nINSERT INTO public.t1 VALUES (1), (2);"
	stmts, err := ParseStatements(storepb.Engine_POSTGRES, script)
	require.NoError(t, err)
	summary, err := ExtractChangedResources(storepb.Engine_POSTGRES, "db", "", dbMetadata, stmts, script)
	require.NoError(t, err)
	require.Equal(t, NewChangedResources(dbMetadata,
		omnianalysis.ChangedResource{Database: "db", Schema: "app", Table: "t1"},
		omnianalysis.ChangedResource{Database: "db", Schema: "public", Table: "t1"},
	), summary.ChangedResources)
	require.Equal(t, 1, summary.DMLCount)
	require.Equal(t, 2, summary.InsertCount)
	// A DML statement replays the search path it ran under.
	require.Len(t, summary.DMLStatements, 1)
	require.Equal(t, "SET LOCAL search_path TO \"app\";\nUPDATE t1 SET a = 1;", summary.DMLStatements[0].Text)

	_, err = ExtractChangedResources(storepb.Engine_REDIS, "db", "", nil, nil, "")
	require.EqualError(t, err, "engine REDIS is not supported")
}

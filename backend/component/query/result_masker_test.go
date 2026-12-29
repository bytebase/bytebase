package query

import (
	"context"
	"errors"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func instanceOn(engine storepb.Engine) *store.InstanceMessage {
	return &store.InstanceMessage{ResourceID: "inst-1", Metadata: &storepb.Instance{Engine: engine}}
}

func unresolvedSpan() *omnianalysis.ResolvedSpan {
	return &omnianalysis.ResolvedSpan{
		Type:                   omnianalysis.Select,
		UnresolvedColumnsError: &omnianalysis.UnresolvedColumnsError{Relations: []omnianalysis.ColumnResource{{Database: "db", Schema: "public", Table: "t"}}},
	}
}

func newTestQueryMasker(env string, policy *storepb.MaskingRulePolicy, classSetting *storepb.DataClassificationSetting, cols []*storepb.ColumnCatalog) *queryMasker {
	return newTestQueryMaskerIn(storepb.Engine_POSTGRES, "app", "public", "users", env, policy, classSetting, cols)
}

func newTestQueryMaskerIn(engine storepb.Engine, database, schema, table, env string, policy *storepb.MaskingRulePolicy, classSetting *storepb.DataClassificationSetting, cols []*storepb.ColumnCatalog) *queryMasker {
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &env, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: database}
	metaCols := make([]*metadatapb.ColumnMetadata, len(cols))
	for i, c := range cols {
		metaCols[i] = &metadatapb.ColumnMetadata{Name: c.Name}
	}
	dbMeta := store.NewDatabaseMetadata(
		&metadatapb.DatabaseSchemaMetadata{Name: database, Schemas: []*metadatapb.SchemaMetadata{{Name: schema, Tables: []*metadatapb.TableMetadata{{Name: table, Columns: metaCols}}}}},
		nil,
		&storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{Name: schema, Tables: []*storepb.TableCatalog{{Name: table, Columns: cols}}}}},
		engine, true,
	)
	classCfgID := ""
	if len(classSetting.GetConfigs()) > 0 {
		classCfgID = classSetting.Configs[0].Id
	}
	return &queryMasker{
		eval:     newMaskingEvaluator(policy, classSetting, &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)}),
		dbs:      map[string]*dbMaskScope{database: {db: dbMsg, schema: dbMeta}},
		projects: map[string]*projectMaskScope{"proj-1": {classificationID: classCfgID}},
	}
}

func TestMaskingBlockedByUnresolvedColumns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		span     *omnianalysis.ResolvedSpan
		instance *store.InstanceMessage
		want     bool
	}{
		{unresolvedSpan(), instanceOn(storepb.Engine_POSTGRES), true},
		{unresolvedSpan(), instanceOn(storepb.Engine_COCKROACHDB), false},
		{&omnianalysis.ResolvedSpan{Type: omnianalysis.Select}, instanceOn(storepb.Engine_POSTGRES), false},
		{nil, instanceOn(storepb.Engine_POSTGRES), false},
		{unresolvedSpan(), nil, false},
	} {
		require.Equal(t, tc.want, maskingBlockedByUnresolvedColumns(tc.span, tc.instance))
	}
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_ORACLE, storepb.Engine_MSSQL, storepb.Engine_REDSHIFT} {
		require.True(t, maskingBlockedByUnresolvedColumns(unresolvedSpan(), instanceOn(engine)), engine)
	}
}

func TestColumnsMisalignedWithSpan(t *testing.T) {
	t.Parallel()
	spanOf := func(n int) *omnianalysis.ResolvedSpan {
		return &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: make([]omnianalysis.QuerySpanResult, n)}
	}
	resOf := func(cols, rows int) *v1pb.QueryResult {
		r := &v1pb.QueryResult{ColumnNames: make([]string, cols)}
		for range rows {
			r.Rows = append(r.Rows, &v1pb.QueryRow{Values: make([]*v1pb.RowValue, cols)})
		}
		return r
	}
	require.False(t, columnsMisalignedWithSpan(spanOf(3), resOf(3, 2)))
	require.True(t, columnsMisalignedWithSpan(spanOf(4), resOf(5, 2)))
	require.True(t, columnsMisalignedWithSpan(spanOf(3), resOf(2, 2)))
	require.False(t, columnsMisalignedWithSpan(spanOf(3), resOf(0, 0)))
	require.True(t, columnsMisalignedWithSpan(&omnianalysis.ResolvedSpan{Type: omnianalysis.DML}, resOf(1, 1)))
	require.False(t, columnsMisalignedWithSpan(&omnianalysis.ResolvedSpan{Type: omnianalysis.DML}, resOf(1, 0)))
	require.False(t, columnsMisalignedWithSpan(&omnianalysis.ResolvedSpan{Type: omnianalysis.DDL}, resOf(1, 1)))
}

func TestReturnsPlan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		want      bool
	}{
		{storepb.Engine_MYSQL, "SELECT ssn FROM t", false},
		{storepb.Engine_MYSQL, "EXPLAIN SELECT ssn FROM t", true},
		{storepb.Engine_MYSQL, "# plan it\nEXPLAIN SELECT ssn FROM t", true},
		{storepb.Engine_MYSQL, "/*! SELECT ssn, '*/ EXPLAIN' FROM t */", false},
		{storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
		{storepb.Engine_POSTGRES, "/* /* */ EXPLAIN */ SELECT ssn FROM t", false},
		{storepb.Engine_TRINO, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
		{storepb.Engine_MSSQL, "SELECT ssn FROM t", false},
		{storepb.Engine_MSSQL, "SET SHOWPLAN_XML ON\nGO\nSELECT ssn FROM t", true},
		// The rows come back beside the plan.
		{storepb.Engine_MSSQL, "SET STATISTICS XML ON\nGO\nSELECT ssn FROM t", false},
		{storepb.Engine_MSSQL, "SET STATISTICS PROFILE ON\nGO\nSELECT ssn FROM t", false},
	} {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			t.Parallel()
			schemaName := "public"
			switch tc.engine {
			case storepb.Engine_MYSQL:
				schemaName = ""
			case storepb.Engine_MSSQL:
				schemaName = "dbo"
			default:
			}
			gCtx := omnianalysis.QuerySpanRequest{
				DefaultDatabase: "db", DefaultSchema: "public",
				Catalog: omnianalysis.Catalog{
					GetDatabase: func(_ context.Context, db string) (*omnianalysis.Database, error) {
						meta := &metadatapb.DatabaseSchemaMetadata{Name: db, Schemas: []*metadatapb.SchemaMetadata{{Name: schemaName, Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ssn", Type: "text"}}}}}}}
						return &omnianalysis.Database{Name: db, Metadata: meta, ObjectCaseSensitive: true}, nil
					},
					ListDatabaseNames: func(context.Context) ([]string, error) { return []string{"db"}, nil },
				},
			}
			stmts, err := parser.SplitMultiSQL(tc.engine, tc.statement)
			require.NoError(t, err)
			spans, err := parser.GetQuerySpan(context.Background(), tc.engine, gCtx, stmts)
			require.NoError(t, err)
			require.NotEmpty(t, spans)
			last := spans[len(spans)-1]
			require.Equal(t, tc.want, returnsPlan(tc.engine, last.Type, last.ExplainAnalyze))
		})
	}
}

func TestCheckPredicatesAndColumnOnlyClassification(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	classSetting := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
			Id: "cfg-1", Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{"1-2": {Id: "1-2", Level: new(int32(3))}},
		}},
	}
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-l3", Condition: &expr.Expr{Expression: `resource.classification_level >= 3`}, Algorithm: fullAlg},
		{Id: "r-prod-email", Condition: &expr.Expr{Expression: `resource.environment_id == "prod" && resource.semantic_type == "bb.email"`}, Algorithm: fullAlg},
	}}
	cols := []*storepb.ColumnCatalog{{Name: "bio"}, {Name: "secret", Classification: "1-2"}, {Name: "email", SemanticType: masker.EmailSemanticTypeID}}
	bioCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "bio"}
	secretCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "secret"}
	emailCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "email"}
	pg := instanceOn(storepb.Engine_POSTGRES)

	refusal, err := newTestQueryMasker("dev", policy, classSetting, cols).checkPredicates(ctx, []*omnianalysis.ResolvedSpan{{PredicateColumns: omnianalysis.ColumnSet{bioCol: true, emailCol: true}}}, pg, nil)
	require.NoError(t, err)
	require.Empty(t, refusal)

	prodQM := newTestQueryMasker("prod", policy, classSetting, cols)
	mk, reason, err := prodQM.columnMasker(pg, secretCol)
	require.NoError(t, err)
	require.True(t, masker.MasksValues(mk))
	require.Equal(t, int32(3), reason.ClassificationLevel)

	refusal, err = prodQM.checkPredicates(ctx, []*omnianalysis.ResolvedSpan{{PredicateColumns: omnianalysis.ColumnSet{bioCol: true, secretCol: true, emailCol: true}}}, pg, nil)
	require.NoError(t, err)
	require.Equal(t, &maskingRefusal{
		message: "Using sensitive columns in query conditions is not allowed: app.public.users.email, app.public.users.secret",
		reason:  v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION,
		objects: []string{"app.public.users.email", "app.public.users.secret"},
	}, refusal)

	var nilScope *dbMaskScope
	meta, cat := nilScope.column(secretCol)
	require.Nil(t, meta)
	require.Nil(t, cat)
}

// spanLocation is where a test's users(id, email) table lives on an engine.
// Oracle and Snowflake store unquoted names in upper case, and Oracle's
// database is its schema.
type spanLocation struct{ database, schema, table, id, email string }

func spanLocationOn(engine storepb.Engine) spanLocation {
	switch engine {
	case storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT, storepb.Engine_TRINO:
		return spanLocation{"app", "public", "users", "id", "email"}
	case storepb.Engine_MSSQL:
		return spanLocation{"app", "dbo", "users", "id", "email"}
	case storepb.Engine_ORACLE:
		return spanLocation{"APP", "", "USERS", "ID", "EMAIL"}
	case storepb.Engine_SNOWFLAKE:
		return spanLocation{"APP", "PUBLIC", "USERS", "ID", "EMAIL"}
	default:
		return spanLocation{"app", "", "users", "id", "email"}
	}
}

// resolveMaskedSpans returns a masker whose policy masks users.email with
// algorithm, and the omni spans of statement against that table.
func resolveMaskedSpans(t *testing.T, engine storepb.Engine, algorithm *storepb.Algorithm, statement string) (*queryMasker, []*omnianalysis.ResolvedSpan) {
	t.Helper()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: algorithm,
	}}}
	loc := spanLocationOn(engine)
	cols := []*storepb.ColumnCatalog{{Name: loc.id}, {Name: loc.email, SemanticType: masker.EmailSemanticTypeID}}
	qm := newTestQueryMaskerIn(engine, loc.database, loc.schema, loc.table, "prod", policy, nil, cols)
	database := qm.dbs[loc.database].schema.Omni()
	request := omnianalysis.QuerySpanRequest{
		DefaultDatabase: loc.database,
		DefaultSchema:   loc.schema,
		Catalog: omnianalysis.Catalog{
			ListDatabaseNames:   func(context.Context) ([]string, error) { return []string{loc.database}, nil },
			GetDatabase:         func(context.Context, string) (*omnianalysis.Database, error) { return database, nil },
			GetInstanceDatabase: func(context.Context, string, string) (*omnianalysis.Database, error) { return database, nil },
		},
	}
	statements, err := parser.SplitMultiSQL(engine, statement)
	require.NoError(t, err)
	spans, err := parser.GetQuerySpan(context.Background(), engine, request, statements)
	require.NoError(t, err)
	return qm, spans
}

func TestCheckPredicatesFromQuerySpans(t *testing.T) {
	t.Parallel()
	fullMask := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	const refused = "Using sensitive columns in query conditions is not allowed: "
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		refusal   string
	}{
		{storepb.Engine_CASSANDRA, "SELECT id FROM users WHERE email = 'a@example.com' ALLOW FILTERING", refused + "app.users.email"},
		{storepb.Engine_CASSANDRA, "SELECT id FROM users WHERE token(email) > 0", refused + "app.users.email"},
		{storepb.Engine_CASSANDRA, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_OCEANBASE, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.users.email"},
		{storepb.Engine_OCEANBASE, "SELECT id FROM users WHERE id IN (SELECT id FROM users WHERE upper(email) = 'A')", refused + "app.users.email"},
		{storepb.Engine_OCEANBASE, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_TIDB, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.users.email"},
		{storepb.Engine_TIDB, "WITH c AS (SELECT id, email FROM users) SELECT id FROM c WHERE email LIKE '%a'", refused + "app.users.email"},
		{storepb.Engine_TIDB, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_ORACLE, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "APP.USERS.EMAIL"},
		{storepb.Engine_ORACLE, "SELECT id FROM users START WITH email = 'a' CONNECT BY PRIOR id = id", refused + "APP.USERS.EMAIL"},
		{storepb.Engine_ORACLE, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_SNOWFLAKE, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "APP.PUBLIC.USERS.EMAIL"},
		{storepb.Engine_SNOWFLAKE, "SELECT id FROM users QUALIFY row_number() OVER (ORDER BY id) = 1 AND email > 'a'", refused + "APP.PUBLIC.USERS.EMAIL"},
		{storepb.Engine_SNOWFLAKE, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_REDSHIFT, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.public.users.email"},
		{storepb.Engine_REDSHIFT, "SELECT id FROM users WHERE id IN (SELECT id FROM users WHERE upper(email) = 'A')", refused + "app.public.users.email"},
		{storepb.Engine_REDSHIFT, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_TRINO, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.public.users.email"},
		{storepb.Engine_TRINO, "SELECT d.id FROM (SELECT id, email AS e FROM users) d WHERE d.e = 'a'", refused + "app.public.users.email"},
		{storepb.Engine_TRINO, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_BIGQUERY, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.users.email"},
		{storepb.Engine_BIGQUERY, "SELECT email FROM users WHERE id = 1", ""},
		{storepb.Engine_SPANNER, "SELECT id FROM users WHERE email = 'a@example.com'", refused + "app.users.email"},
		{storepb.Engine_SPANNER, "SELECT email FROM users WHERE id = 1", ""},
	} {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			t.Parallel()
			qm, spans := resolveMaskedSpans(t, tc.engine, fullMask, tc.statement)
			refusal, err := qm.checkPredicates(context.Background(), spans, instanceOn(tc.engine), nil)
			require.NoError(t, err)
			if tc.refusal == "" {
				require.Nil(t, refusal)
				return
			}
			require.Equal(t, tc.refusal, refusal.message)
		})
	}
}

// TestSpanMaskersFromQuerySpans holds every masking engine to one rule: a
// masked column read as is keeps its own masker, and one read through an
// expression is masked in full.
func TestSpanMaskersFromQuerySpans(t *testing.T) {
	t.Parallel()
	partial := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
		PrefixLen: 1, SuffixLen: 1, Type: storepb.Algorithm_InnerOuterMask_INNER,
	}}}
	for _, engine := range []storepb.Engine{
		storepb.Engine_BIGQUERY, storepb.Engine_CASSANDRA, storepb.Engine_MARIADB, storepb.Engine_MSSQL, storepb.Engine_MYSQL,
		storepb.Engine_OCEANBASE, storepb.Engine_ORACLE, storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT, storepb.Engine_SNOWFLAKE,
		storepb.Engine_SPANNER, storepb.Engine_TIDB, storepb.Engine_TRINO,
	} {
		for statement, full := range map[string]bool{
			"SELECT email FROM users":        false,
			"SELECT UPPER(email) FROM users": true,
		} {
			t.Run(engine.String()+" "+statement, func(t *testing.T) {
				t.Parallel()
				qm, spans := resolveMaskedSpans(t, engine, partial, statement)
				require.Len(t, spans, 1)
				maskers, _, err := qm.spanMaskers(context.Background(), instanceOn(engine), nil, spans[0])
				require.NoError(t, err)
				require.Len(t, maskers, 1)
				require.True(t, masker.MasksValues(maskers[0]))
				require.Equal(t, full, masker.MasksEveryValue(maskers[0]))
			})
		}
	}
}

func TestMaskResultsErrorRedactionAndFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
	}}}
	cols := []*storepb.ColumnCatalog{{Name: "bio"}, {Name: "email", SemanticType: masker.EmailSemanticTypeID}}
	emailCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "email"}
	bioCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "bio"}
	pg := instanceOn(storepb.Engine_POSTGRES)

	// Partial rows + streaming error: both masks rows and redacts error/DetailedError.
	qm := newTestQueryMasker("prod", policy, nil, cols)
	res := &v1pb.QueryResult{
		ColumnNames:   []string{"email"},
		Rows:          []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: "alice@example.com"}}}}},
		Error:         `invalid input syntax: "alice@example.com"`,
		DetailedError: &v1pb.QueryResult_PostgresError_{PostgresError: &v1pb.QueryResult_PostgresError{Message: "leaked"}},
	}
	span := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: []omnianalysis.QuerySpanResult{{Name: "email", IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{emailCol: true}}}}
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{span}, []*v1pb.QueryResult{res}, pg, nil))
	require.Equal(t, maskedQueryErrorMessage, res.Error)
	require.Nil(t, res.DetailedError)
	require.Equal(t, masker.DefaultFullMaskSubstitution, res.Rows[0].Values[0].GetStringValue())

	// Error touching only unmasked column preserves original error.
	resUnmasked := &v1pb.QueryResult{Error: "division by zero", DetailedError: &v1pb.QueryResult_PostgresError_{PostgresError: &v1pb.QueryResult_PostgresError{Message: "detail"}}}
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, PredicateColumns: omnianalysis.ColumnSet{bioCol: true}}}, []*v1pb.QueryResult{resUnmasked}, pg, nil))
	require.Equal(t, "division by zero", resUnmasked.Error)
	require.NotNil(t, resUnmasked.DetailedError)

	// spanTouchesMaskedColumns fails closed on evaluator error.
	qmErr := newTestQueryMasker("prod", policy, nil, cols)
	qmErr.eval.querySaltErr = errors.New("salt failure")
	require.ErrorContains(t, qmErr.MaskResults(ctx, []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, PredicateColumns: omnianalysis.ColumnSet{emailCol: true}}}, []*v1pb.QueryResult{{Error: "raw"}}, pg, nil), "salt failure")

	// LookupFailure enforced on masking engine (including partial-row streaming errors), skipped on non-masking engine.
	badSpan := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, LookupError: errors.New("unknown table")}
	require.ErrorContains(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{badSpan}, []*v1pb.QueryResult{{}}, pg, nil), "unknown table")
	require.ErrorContains(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{badSpan}, []*v1pb.QueryResult{{Error: "mid-stream fail", Rows: res.Rows}}, pg, nil), "unknown table")
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{badSpan}, []*v1pb.QueryResult{{}}, instanceOn(storepb.Engine_COCKROACHDB), nil))

	// Zero-row error with LookupFailure redacts error details fail-closed.
	notFoundSpan := &omnianalysis.ResolvedSpan{
		Type:          omnianalysis.Select,
		NotFoundError: &omnianalysis.ResourceNotFoundError{Table: new("new_view")},
	}
	resLookupErr := &v1pb.QueryResult{
		Error:         `invalid input syntax for type integer: "123-45-6789"`,
		DetailedError: &v1pb.QueryResult_PostgresError_{PostgresError: &v1pb.QueryResult_PostgresError{Message: "leaked"}},
	}
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{notFoundSpan}, []*v1pb.QueryResult{resLookupErr}, pg, nil))
	require.Equal(t, maskedQueryErrorMessage, resLookupErr.Error)
	require.Nil(t, resLookupErr.DetailedError)

	// Non-column-masking engines return early without preloading schemas from store.
	unpreloaded := &omnianalysis.ResolvedSpan{
		Type:    omnianalysis.Select,
		Results: []omnianalysis.QuerySpanResult{{Name: "email", IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{{Database: "other", Schema: "public", Table: "users", Column: "email"}: true}}},
	}
	for _, engine := range []storepb.Engine{storepb.Engine_COCKROACHDB, storepb.Engine_MONGODB} {
		require.NoError(t, (&queryMasker{}).MaskResults(ctx, []*omnianalysis.ResolvedSpan{unpreloaded}, []*v1pb.QueryResult{{ColumnNames: []string{"email"}}}, instanceOn(engine), nil), engine)
	}
}

func TestMaskResultsDMLAndExtraResultSets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
	}}}
	cols := []*storepb.ColumnCatalog{{Name: "id"}, {Name: "email", SemanticType: masker.EmailSemanticTypeID}}
	idCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "id"}
	emailCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "email"}
	pg := instanceOn(storepb.Engine_POSTGRES)
	str := func(s string) *v1pb.RowValue { return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s}} }
	qm := newTestQueryMasker("prod", policy, nil, cols)

	// A write without RETURNING reports its count, which masks nothing.
	write := &omnianalysis.ResolvedSpan{Type: omnianalysis.DML}
	affected := &v1pb.QueryResult{ColumnNames: []string{"Affected Rows"}, Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: 3}}}}}}
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{write}, []*v1pb.QueryResult{affected}, pg, nil))
	require.Equal(t, int64(3), affected.Rows[0].Values[0].GetInt64Value())

	returning := &omnianalysis.ResolvedSpan{Type: omnianalysis.DML, Results: []omnianalysis.QuerySpanResult{
		{Name: "id", IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{idCol: true}},
		{Name: "email", IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{emailCol: true}},
	}}
	aligned := &v1pb.QueryResult{ColumnNames: []string{"id", "email"}, Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{str("1"), str("alice@example.com")}}}}
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{returning}, []*v1pb.QueryResult{aligned}, pg, nil))
	require.Equal(t, masker.DefaultFullMaskSubstitution, aligned.Rows[0].Values[1].GetStringValue())

	// The table gained a column the synced schema lacks, so positions no longer match.
	drifted := &v1pb.QueryResult{ColumnNames: []string{"id", "note", "email"}, Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{str("1"), str("n"), str("alice@example.com")}}}}
	require.ErrorContains(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{returning}, []*v1pb.QueryResult{drifted}, pg, nil), "returned 3 columns but Bytebase resolved 2")

	selectID := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: []omnianalysis.QuerySpanResult{{Name: "id", IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{idCol: true}}}}
	idRow := func() *v1pb.QueryResult {
		return &v1pb.QueryResult{ColumnNames: []string{"id"}, Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{str("1")}}}}
	}
	extra := &v1pb.QueryResult{ColumnNames: []string{"email"}, Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{str("alice@example.com")}}}}
	require.ErrorContains(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{selectID}, []*v1pb.QueryResult{idRow(), extra}, pg, nil), "returned 2 result sets but Bytebase resolved 1")
	require.NoError(t, qm.MaskResults(ctx, []*omnianalysis.ResolvedSpan{selectID}, []*v1pb.QueryResult{idRow(), {ColumnNames: []string{"email"}}}, pg, nil))
}

func TestColumnMaskerWithoutLoadedProject(t *testing.T) {
	t.Parallel()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
	}}}
	qm := newTestQueryMasker("prod", policy, nil, []*storepb.ColumnCatalog{{Name: "email", SemanticType: masker.EmailSemanticTypeID}})
	qm.projects = map[string]*projectMaskScope{}
	mk, reason, err := qm.columnMasker(instanceOn(storepb.Engine_POSTGRES), omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "email"})
	require.NoError(t, err)
	require.True(t, masker.MasksEveryValue(mk))
	require.NotNil(t, reason)
}

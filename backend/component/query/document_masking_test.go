package query

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func TestMaskingFeatures(t *testing.T) {
	t.Parallel()
	for number := range storepb.Engine_name {
		engine := storepb.Engine(number)
		column := engines.Supports(engine, engines.ColumnMasking)
		document := engines.Supports(engine, engines.DocumentMasking)
		require.False(t, column && document, engine)
		if column {
			_, hasSpanResolver := parser.Capability[omnianalysis.QuerySpanResolver](engine)
			require.True(t, hasSpanResolver, engine)
		}
		if document {
			_, hasDocumentMasker := parser.Capability[omnianalysis.DocumentMasker](engine)
			require.True(t, hasDocumentMasker, engine)
		}
	}
}

type fakeMasking struct {
	check   error
	results []error
}

func (f fakeMasking) Check(context.Context) error { return f.check }

func (f fakeMasking) MaskResult(i int, _ []string, rows [][]string, _ document.MaskFunc) error {
	if i < len(f.results) && f.results[i] != nil {
		return f.results[i]
	}
	for _, row := range rows {
		for j := range row {
			row[j] = strings.ToUpper(row[j])
		}
	}
	return nil
}

func TestCheckDocumentMaskingAndMappingReader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	require.NoError(t, checkDocumentMasking(ctx, fakeMasking{}))

	err := checkDocumentMasking(ctx, fakeMasking{check: &document.Refusal{Message: "tests email", Condition: true}})
	var refusal *document.Refusal
	require.True(t, errors.As(err, &refusal))
	require.Equal(t, "tests email", refusal.Message)

	err = checkDocumentMasking(ctx, fakeMasking{check: &document.Refusal{Message: "reads a view"}})
	require.EqualError(t, err, "invalid_argument: reads a view")
	require.False(t, errors.As(err, &refusal))

	precondition := connect.NewError(connect.CodeFailedPrecondition, "no mapping")
	require.Equal(t, precondition, checkDocumentMasking(ctx, fakeMasking{check: precondition}))
	require.EqualError(t, checkDocumentMasking(ctx, fakeMasking{check: errors.New("down")}), "internal: down")

	_, err = mappingReader{failingMappingReader{}}.FieldMappings(ctx, []string{"users", "logs"})
	require.EqualError(t, err, `failed_precondition: data masking is configured and cannot read the field mappings of "users", "logs": connection refused`)
}

type failingMappingReader struct{}

func (failingMappingReader) FieldMappings(context.Context, []string) (document.Mappings, error) {
	return nil, errors.New("connection refused")
}

func TestMaskDocumentResults(t *testing.T) {
	t.Parallel()
	row := func(values ...*v1pb.RowValue) *v1pb.QueryRow { return &v1pb.QueryRow{Values: values} }
	str := func(s string) *v1pb.RowValue { return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s}} }
	null := &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}
	detail := &v1pb.QueryResult_PostgresError_{PostgresError: &v1pb.QueryResult_PostgresError{Message: "leaked"}}
	results := []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(str("a"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Rows: []*v1pb.QueryRow{row(str("b"))}, RowsCount: 1, DetailedError: detail},
		{Rows: []*v1pb.QueryRow{row(str("c"))}, RowsCount: 1},
		{Error: "E11000 duplicate key: alice@example.com", DetailedError: detail},
	}
	require.NoError(t, (&documentMaskingPlan{masking: fakeMasking{results: []error{nil, &document.Refusal{Message: "unsynced"}}}}).maskResults(results))
	require.Equal(t, []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(str("A"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Error: "unsynced"},
		{Rows: []*v1pb.QueryRow{row(str("C"))}, RowsCount: 1},
		{Error: "E11000 duplicate key: alice@example.com", DetailedError: detail},
	}, results)
	require.EqualError(t, (&documentMaskingPlan{masking: fakeMasking{results: []error{errors.New("bad JSON")}}}).maskResults(results), "internal: bad JSON")

	masking := newDocumentMaskerSet()
	masking.registerMasker(masker.EmailSemanticTypeID, masker.NewDefaultFullMasker())
	failed := []*v1pb.QueryResult{{Error: "E11000 duplicate key: alice@example.com", DetailedError: detail}, {}}
	require.NoError(t, (&documentMaskingPlan{masking: fakeMasking{}, maskers: masking}).maskResults(failed))
	require.Equal(t, []*v1pb.QueryResult{{Error: maskedQueryErrorMessage}, {}}, failed)
}

func TestCheckRebuildsDocumentPlanFromSyncedMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &env, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "shop"}
	mongo := instanceOn(storepb.Engine_MONGODB)
	protoMeta := &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "users"}}}}}
	rules := []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
	}}
	usersWithEmail := func(semanticType string) []*storepb.TableCatalog {
		return []*storepb.TableCatalog{{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"email": {Type: storepb.ObjectSchema_STRING, SemanticType: semanticType},
				}}},
			},
		}}
	}
	spansOf := func(stmt string) []*omnianalysis.ResolvedSpan {
		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_MONGODB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: stmt}})
		require.NoError(t, err)
		return spans
	}
	const doc = `{"_id":"1","email":"alice@example.com"}`

	qm := newTestDocumentQueryMasker(storepb.Engine_MONGODB, dbMsg, protoMeta, usersWithEmail(""), rules, nil)
	check := func(stmt string) (*documentMaskingPlan, *maskingRefusal, error) {
		r := (Env{}).newRequest(nil, mongo, dbMsg, nil, db.QueryContext{}, nil)
		r.masker = qm
		masking := &resultMasking{documents: true, lineage: lineage{spans: spansOf(stmt)}}
		refusal, err := r.checkMasking(ctx, masking)
		return masking.docPlan, refusal, err
	}
	plan, refusal, err := check(`db.users.find({})`)
	require.NoError(t, err)
	require.Empty(t, refusal)
	stale := queryResultStrings(nil, doc)
	require.NoError(t, plan.maskResults(stale))
	require.Equal(t, doc, stale[0].Rows[0].Values[0].GetStringValue())

	// What a post-execution sync leaves: the stale schema evicted and the
	// synced one loaded in its place.
	qm.invalidateSchemas(map[string]bool{"shop": true})
	require.NotContains(t, qm.dbs, "shop")
	qm.dbs["shop"] = newTestDocumentQueryMasker(storepb.Engine_MONGODB, dbMsg, protoMeta, usersWithEmail(masker.EmailSemanticTypeID), rules, nil).dbs["shop"]

	plan, refusal, err = check(`db.users.find({})`)
	require.NoError(t, err)
	require.Empty(t, refusal)
	synced := queryResultStrings(nil, doc)
	require.NoError(t, plan.maskResults(synced))
	require.Equal(t, `{"_id":"1","email":"******"}`, synced[0].Rows[0].Values[0].GetStringValue())

	plan, refusal, err = check(`db.users.find({email: "alice@example.com"})`)
	require.NoError(t, err)
	require.Nil(t, plan)
	require.Contains(t, refusal.message, "email")
	require.Equal(t, v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION, refusal.reason)
}

func TestMaskSingleValue(t *testing.T) {
	t.Parallel()
	inner, err := masker.ForAlgorithm(&storepb.Algorithm{
		Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 1, SuffixLen: 1, Substitution: "*"}},
	}, nil)
	require.NoError(t, err)
	full, none := masker.NewDefaultFullMasker(), masker.NewNoneMasker()

	for _, tc := range []struct {
		m           masker.Masker
		value, want any
	}{
		{inner, "Alice", "A***e"},
		{inner, map[string]any{"street": "123 Main St", "city": "NYC"}, "{***********************************}"},
		{inner, []any{"tag1", "tag2"}, "[*************]"},
		{full, 42.0, "******"},
		{full, json.Number("42"), "******"},
		{full, json.Number("1e400"), "******"},
		{inner, json.Number("1e400"), "1***0"},
		{inner, json.Number("1234567890123456789"), "1*****************9"},
		{inner, json.Number("-9223372036854775807"), "-******************7"},
		{inner, json.Number("18446744073709551615"), "1******************5"},
		{inner, json.Number("123456789012345678901234567890"), "1****************************0"},
		{inner, json.Number("12.5"), "1**5"},
		{none, json.Number("1234567890123456789"), json.Number("1234567890123456789")},
		{none, true, true},
		{full, nil, "******"},
	} {
		got, err := maskSingleValue(tc.m, tc.value)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	_, err = maskSingleValue(full, struct{}{})
	require.Error(t, err)

	md5Masker, err := masker.ForAlgorithm(&storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "s"}}}, nil)
	require.NoError(t, err)
	got, err := maskSingleValue(md5Masker, json.Number("1234567890123456789"))
	require.NoError(t, err)
	want := md5.Sum([]byte("1234567890123456789s"))
	require.Equal(t, hex.EncodeToString(want[:]), got)
}

func TestEvaluateDocumentTableV11(t *testing.T) {
	t.Parallel()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "mydb"}
	stSetting := &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes([]*storepb.SemanticTypeSetting_SemanticType{{
		Id: "legacy_secret", Title: "Legacy Secret",
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "LEGACY"}}},
	}})}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*"}}}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	shaAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}}
	usersTable := &storepb.TableCatalog{
		Name: "users",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email":  {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
				"phone":  {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
				"legacy": {Type: storepb.ObjectSchema_STRING, SemanticType: "legacy_secret"},
				"name":   {Type: storepb.ObjectSchema_STRING},
			}}},
		},
	}

	p1 := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-phone", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}, Algorithm: shaAlg},
	}}
	exPhone := []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}}}

	t.Run("rule algorithms, exemptions, and legacy fallback", func(t *testing.T) {
		t.Parallel()
		setNoEx := newDocumentMaskerSet()
		sNoEx, err := evaluateDocumentTable(dbMsg, "", usersTable, newMaskingEvaluator(p1, nil, stSetting), nil, setNoEx)
		require.NoError(t, err)
		gotNoEx, err := document.MaskJSON(`{"_id":"1","email":"alice@example.com","extra":{"k":"v"},"legacy":"top-secret","name":"Alice","phone":"555-1234"}`, sNoEx, setNoEx.maskFunc())
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal([]byte(gotNoEx), &decoded))
		require.Equal(t, "1", decoded["_id"])
		require.Equal(t, "al***********.com", decoded["email"])
		require.Equal(t, map[string]any{"k": "v"}, decoded["extra"])
		require.Equal(t, "LEGACY", decoded["legacy"])
		require.Equal(t, "Alice", decoded["name"])
		phoneDigest, ok := decoded["phone"].(string)
		require.True(t, ok)
		require.Len(t, phoneDigest, 64)
		require.NotEqual(t, "555-1234", phoneDigest)

		setEx := newDocumentMaskerSet()
		sEx, err := evaluateDocumentTable(dbMsg, "", usersTable, newMaskingEvaluator(p1, nil, stSetting), exPhone, setEx)
		require.NoError(t, err)
		gotEx, err := document.MaskJSON(`{"_id":"1","email":"alice@example.com","extra":{"k":"v"},"legacy":"top-secret","name":"Alice","phone":"555-1234"}`, sEx, setEx.maskFunc())
		require.NoError(t, err)
		require.Equal(t, `{"_id":"1","email":"al***********.com","extra":{"k":"v"},"legacy":"LEGACY","name":"Alice","phone":"555-1234"}`, gotEx)
	})

	t.Run("coordinate-scoped rule applies only to semantic-type nodes", func(t *testing.T) {
		t.Parallel()
		p2 := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
			{Id: "r-users", Condition: &expr.Expr{Expression: `resource.environment_id == "prod" && resource.table_name == "users"`}, Algorithm: fullAlg},
		}}
		set2 := newDocumentMaskerSet()
		eval2 := newMaskingEvaluator(p2, nil, stSetting)
		s2, err := evaluateDocumentTable(dbMsg, "", usersTable, eval2, exPhone, set2)
		require.NoError(t, err)
		got, err := document.MaskJSON(`{"_id":"1","email":"alice@example.com","extra":{"k":"secret"},"legacy":"top-secret","name":"Alice","phone":"555-1234"}`, s2, set2.maskFunc())
		require.NoError(t, err)
		require.Equal(t, `{"_id":"1","email":"al***********.com","extra":{"k":"secret"},"legacy":"******","name":"Alice","phone":"555-1234"}`, got)

		sNoSchema, err := evaluateDocumentTable(dbMsg, "", &storepb.TableCatalog{Name: "users"}, eval2, nil, newDocumentMaskerSet())
		require.NoError(t, err)
		require.Nil(t, sNoSchema)
	})

	t.Run("column_name rule does not match document fields", func(t *testing.T) {
		t.Parallel()
		pCol := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "r-col", Condition: &expr.Expr{Expression: `resource.column_name == "email"`}, Algorithm: fullAlg},
		}}
		s, err := evaluateDocumentTable(dbMsg, "", &storepb.TableCatalog{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
				}}},
			},
		}, newMaskingEvaluator(pCol, nil, stSetting), nil, newDocumentMaskerSet())
		require.NoError(t, err)
		require.Nil(t, s)
	})

	t.Run("table exemption and unmatched classification_level return nil schema", func(t *testing.T) {
		t.Parallel()
		s3, err := evaluateDocumentTable(dbMsg, "", usersTable, newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: fullAlg},
		}}, nil, stSetting), []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: `resource.table_name == "users"`}}}, newDocumentMaskerSet())
		require.NoError(t, err)
		require.Nil(t, s3)

		s4, err := evaluateDocumentTable(dbMsg, "", &storepb.TableCatalog{Name: "users", ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
			}}},
		}}, newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "r-l3", Condition: &expr.Expr{Expression: `resource.classification_level >= 3`}, Algorithm: fullAlg},
		}}, nil, stSetting), nil, newDocumentMaskerSet())
		require.NoError(t, err)
		require.Nil(t, s4)
	})

	t.Run("nested parent and child exemptions and masks", func(t *testing.T) {
		t.Parallel()
		nestedTable := &storepb.TableCatalog{
			Name: "accounts",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"contact": {
						Type:         storepb.ObjectSchema_OBJECT,
						SemanticType: "bb.contact",
						Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
							"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
							"city":  {Type: storepb.ObjectSchema_STRING},
						}}},
					},
					"payload": {
						Type:         storepb.ObjectSchema_OBJECT,
						SemanticType: "bb.secret",
						Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
							"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
						}}},
					},
				}}},
			},
		}
		policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
			{Id: "r-all", Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`}, Algorithm: fullAlg},
		}}
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{
			{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.contact"`}},
			{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}},
		}
		set := newDocumentMaskerSet()
		s, err := evaluateDocumentTable(dbMsg, "", nestedTable, newMaskingEvaluator(policy, nil, stSetting), exemptions, set)
		require.NoError(t, err)
		got, err := document.MaskJSON(`{"contact":{"city":"NYC","email":"alice@example.com"},"payload":{"phone":"555-1234"}}`, s, set.maskFunc())
		require.NoError(t, err)
		require.Equal(t, `{"contact":{"city":"NYC","email":"al***********.com"},"payload":"******"}`, got)
	})

	t.Run("derived tag full-masks and maskerSet deduplicates", func(t *testing.T) {
		t.Parallel()
		set := newDocumentMaskerSet()
		got, masked, err := set.maskFunc()(document.DerivedTag, "alice@e")
		require.NoError(t, err)
		require.True(t, masked)
		require.Equal(t, "******", got)

		got, masked, err = set.maskFunc()("unknown", "alice@e")
		require.NoError(t, err)
		require.False(t, masked)
		require.Equal(t, "alice@e", got)

		salt, err := masker.NewQuerySalt()
		require.NoError(t, err)
		m1, err := masker.ForAlgorithm(shaAlg, salt)
		require.NoError(t, err)
		m2, err := masker.ForAlgorithm(shaAlg, salt)
		require.NoError(t, err)
		require.Equal(t, "bb.phone", set.registerMasker("bb.phone", m1))
		require.Equal(t, "bb.phone", set.registerMasker("bb.phone", m2))
		require.NotEqual(t, "bb.phone", set.registerMasker("bb.phone", masker.NewDefaultFullMasker()))
	})
}

type fakeMappingDriver struct {
	db.Driver
	mappings document.Mappings
}

func (d fakeMappingDriver) FieldMappings(context.Context, []string) (document.Mappings, error) {
	return d.mappings, nil
}

func planDocuments(ctx context.Context, qm *queryMasker, database *store.DatabaseMessage, driver db.Driver, spans []*omnianalysis.ResolvedSpan, container string) (*documentMaskingPlan, *maskingRefusal, error) {
	r := (Env{}).newRequest(nil, qm.instance, database, driver, db.QueryContext{Container: container}, nil)
	r.masker = qm
	return r.planDocumentMasking(ctx, spans)
}

func newTestDocumentQueryMasker(engine storepb.Engine, dbMsg *store.DatabaseMessage, protoMeta *metadatapb.DatabaseSchemaMetadata, tables []*storepb.TableCatalog, rules []*storepb.MaskingRulePolicy_MaskingRule, exemptions []*storepb.MaskingExemptionPolicy_Exemption) *queryMasker {
	config := &storepb.DatabaseConfig{
		Schemas: []*storepb.SchemaCatalog{{Tables: tables}},
	}
	schema := store.NewDatabaseMetadata(protoMeta, nil, config, engine, true)
	stSetting := &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)}
	return &queryMasker{
		instance: instanceOn(engine),
		eval:     newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: rules}, nil, stSetting),
		dbs: map[string]*dbMaskScope{
			dbMsg.DatabaseName: {db: dbMsg, schema: schema},
		},
		projects: map[string]*projectMaskScope{
			dbMsg.ProjectID: {exemptions: exemptions},
		},
	}
}

func queryResultStrings(columns []string, rows ...string) []*v1pb.QueryResult {
	qRows := make([]*v1pb.QueryRow, len(rows))
	for i, r := range rows {
		qRows[i] = &v1pb.QueryRow{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: r}}}}
	}
	return []*v1pb.QueryResult{{ColumnNames: columns, Rows: qRows, RowsCount: int64(len(rows))}}
}

func TestDocumentMaskingMongoDB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "shop"}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*"}}}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}

	protoMeta := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "users"}, {Name: "orders"}, {Name: "logs"}},
		}},
	}
	tables := []*storepb.TableCatalog{
		{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
					"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
					"name":  {Type: storepb.ObjectSchema_STRING},
				}}},
			},
		},
		{
			Name: "orders",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"secret": {Type: storepb.ObjectSchema_STRING, SemanticType: "bb.secret"},
					"total":  {Type: storepb.ObjectSchema_NUMBER},
				}}},
			},
		},
	}
	rules := []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-prod", Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`}, Algorithm: fullAlg},
	}
	exemptions := []*storepb.MaskingExemptionPolicy_Exemption{
		{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}},
	}
	runPrepare := func(t *testing.T, stmt string) (*documentMaskingPlan, *maskingRefusal) {
		t.Helper()
		qm := newTestDocumentQueryMasker(storepb.Engine_MONGODB, dbMsg, protoMeta, tables, rules, exemptions)
		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_MONGODB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: stmt}})
		require.NoError(t, err)
		plan, refusal, err := planDocuments(ctx, qm, dbMsg, nil, spans, "")
		require.NoError(t, err)
		return plan, refusal
	}

	t.Run("find masks tagged fields and allows exempted or unlisted predicates", func(t *testing.T) {
		t.Parallel()
		for _, stmt := range []string{`db.users.find({phone: "555-1234"})`, `db.users.find({_id: "1"})`} {
			plan, refusal := runPrepare(t, stmt)
			require.Empty(t, refusal, stmt)
			res := queryResultStrings(nil, `{"_id":"1","email":"alice@example.com","extra":"ok","name":"Alice","phone":"555-1234"}`)
			require.NoError(t, plan.maskResults(res))
			require.Equal(t, `{"_id":"1","email":"al***********.com","extra":"ok","name":"Alice","phone":"555-1234"}`, res[0].Rows[0].Values[0].GetStringValue())
		}
	})

	t.Run("find refuses predicate on masked field", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, `db.users.find({email: "a@b.com"})`)
		require.Nil(t, plan)
		require.Contains(t, refusal.message, "email")
		require.NotContains(t, refusal.message, masker.EmailSemanticTypeID)
		require.NotContains(t, refusal.message, "#")
	})

	t.Run("lookup masks each collection with its own rule algorithm", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, `db.orders.aggregate([{$lookup: {from: "users", localField: "user_id", foreignField: "_id", as: "user"}}])`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"_id":"o1","secret":"s3cr3t","total":42,"user":[{"_id":"u1","email":"alice@example.com","phone":"555-1234"}]}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"_id":"o1","secret":"******","total":42,"user":[{"_id":"u1","email":"al***********.com","phone":"555-1234"}]}`, res[0].Rows[0].Values[0].GetStringValue())
	})

	t.Run("collection without ObjectSchema allows countDocuments under prod rule", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, `db.logs.countDocuments({})`)
		require.Empty(t, refusal)
		require.NotNil(t, plan)
	})

	t.Run("cross-database lookup on masked collection is refused", func(t *testing.T) {
		t.Parallel()
		hrDB := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "hr"}
		hrProto := &metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{
				Tables: []*metadatapb.TableMetadata{{Name: "staff"}},
			}},
		}
		hrConfig := &storepb.DatabaseConfig{
			Schemas: []*storepb.SchemaCatalog{{Tables: []*storepb.TableCatalog{{
				Name: "staff",
				ObjectSchema: &storepb.ObjectSchema{
					Type: storepb.ObjectSchema_OBJECT,
					Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
						"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
					}}},
				},
			}}}},
		}
		qm := newTestDocumentQueryMasker(storepb.Engine_MONGODB, dbMsg, protoMeta, tables, rules, exemptions)
		qm.dbs["hr"] = &dbMaskScope{db: hrDB, schema: store.NewDatabaseMetadata(hrProto, nil, hrConfig, storepb.Engine_MONGODB, true)}

		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_MONGODB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{
			{Text: `db.orders.aggregate([{$lookup: {from: {db: "hr", coll: "staff"}, localField: "staff_id", foreignField: "_id", as: "staff"}}])`},
		})
		require.NoError(t, err)
		plan, refusal, err := planDocuments(ctx, qm, dbMsg, nil, spans, "")
		require.Nil(t, plan)
		require.Empty(t, refusal)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.ErrorContains(t, err, `collection "staff" of database "hr"`)
	})

	t.Run("unwind masks scalar when StructKind and ArrayKind omit Type", func(t *testing.T) {
		t.Parallel()
		inferredTables := []*storepb.TableCatalog{{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"emails": {
						Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{
							Kind: &storepb.ObjectSchema{SemanticType: masker.EmailSemanticTypeID},
						}},
					},
				}}},
			},
		}}
		qm := newTestDocumentQueryMasker(storepb.Engine_MONGODB, dbMsg, protoMeta, inferredTables, rules, exemptions)
		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_MONGODB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{
			{Text: `db.users.aggregate([{$unwind: "$emails"}])`},
		})
		require.NoError(t, err)
		plan, refusal, err := planDocuments(ctx, qm, dbMsg, nil, spans, "")
		require.NoError(t, err)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"_id":"1","emails":"alice@example.com"}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"_id":"1","emails":"al***********.com"}`, res[0].Rows[0].Values[0].GetStringValue())
	})
}

func TestDocumentMaskingCosmosDB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "shop"}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*"}}}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}

	protoMeta := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "users"}, {Name: "logs"}},
		}},
	}
	tables := []*storepb.TableCatalog{{
		Name: "users",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
				"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
				"name":  {Type: storepb.ObjectSchema_STRING},
			}}},
		},
	}}
	rules := []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-prod", Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`}, Algorithm: fullAlg},
	}
	exemptions := []*storepb.MaskingExemptionPolicy_Exemption{
		{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}},
	}

	runPrepare := func(t *testing.T, container, stmt string) (*documentMaskingPlan, *maskingRefusal) {
		t.Helper()
		qm := newTestDocumentQueryMasker(storepb.Engine_COSMOSDB, dbMsg, protoMeta, tables, rules, exemptions)
		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_COSMOSDB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: stmt}})
		require.NoError(t, err)
		plan, refusal, err := planDocuments(ctx, qm, dbMsg, nil, spans, container)
		require.NoError(t, err)
		return plan, refusal
	}

	t.Run("select masks tagged fields and allows exempted predicate", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "users", `SELECT c.email, c.phone, c.name, c.extra FROM c WHERE c.phone = "555-1234"`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"email":"alice@example.com","extra":"ok","name":"Alice","phone":"555-1234"}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"email":"al***********.com","extra":"ok","name":"Alice","phone":"555-1234"}`, res[0].Rows[0].Values[0].GetStringValue())
	})

	t.Run("derived expression promotes to full mask while direct field keeps partial mask", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "users", `SELECT c.email, SUBSTRING(c.email, 0, 7) AS sub FROM c`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"email":"alice@example.com","sub":"alice@e"}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"email":"al***********.com","sub":"******"}`, res[0].Rows[0].Values[0].GetStringValue())
	})

	t.Run("derived expression on exempted field stays unmasked", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "users", `SELECT SUBSTRING(c.phone, 0, 3) AS sub FROM c`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"sub":"555"}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"sub":"555"}`, res[0].Rows[0].Values[0].GetStringValue())
	})

	t.Run("inferred container types mask arrays and refuse predicates when Type is unspecified", func(t *testing.T) {
		t.Parallel()
		inferredTables := []*storepb.TableCatalog{{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
					"email": {SemanticType: masker.EmailSemanticTypeID},
					"emails": {
						Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{
							Kind: &storepb.ObjectSchema{SemanticType: masker.EmailSemanticTypeID},
						}},
					},
				}}},
			},
		}}
		prepareInferred := func(stmt string) (*documentMaskingPlan, *maskingRefusal) {
			qm := newTestDocumentQueryMasker(storepb.Engine_COSMOSDB, dbMsg, protoMeta, inferredTables, rules, exemptions)
			spans, err := parser.GetQuerySpan(ctx, storepb.Engine_COSMOSDB, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: stmt}})
			require.NoError(t, err)
			plan, refusal, err := planDocuments(ctx, qm, dbMsg, nil, spans, "users")
			require.NoError(t, err)
			return plan, refusal
		}

		plan, refusal := prepareInferred(`SELECT c.email, c.emails FROM c`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"email":"alice@example.com","emails":["alice@example.com","bob@example.com"]}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"email":"al***********.com","emails":["al***********.com","bo*********.com"]}`, res[0].Rows[0].Values[0].GetStringValue())

		for _, stmt := range []string{
			`SELECT * FROM c WHERE c.email = "alice@example.com"`,
			`SELECT * FROM c WHERE c.emails[0] = "alice@example.com"`,
		} {
			plan, refusal = prepareInferred(stmt)
			require.Nil(t, plan, stmt)
			require.NotEmpty(t, refusal, stmt)
		}
	})

	t.Run("where predicate on masked field is refused", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "users", `SELECT * FROM c WHERE c.email = "alice@example.com"`)
		require.Nil(t, plan)
		require.Contains(t, refusal.message, "email")
		require.NotContains(t, refusal.message, masker.EmailSemanticTypeID)
		require.NotContains(t, refusal.message, "#")
	})

	t.Run("container without ObjectSchema is unmasked under prod rule", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "logs", `SELECT * FROM c WHERE c.email = "alice@example.com"`)
		require.Empty(t, refusal)
		res := queryResultStrings(nil, `{"email":"alice@example.com"}`)
		require.NoError(t, plan.maskResults(res))
		require.Equal(t, `{"email":"alice@example.com"}`, res[0].Rows[0].Values[0].GetStringValue())
	})
}

func TestDocumentMaskingElasticsearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "default"}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*"}}}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}

	protoMeta := &metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "users"}, {Name: "logs"}},
		}},
	}
	tables := []*storepb.TableCatalog{{
		Name: "users",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
				"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
				"name":  {Type: storepb.ObjectSchema_STRING},
			}}},
		},
	}}
	rules := []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-prod", Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`}, Algorithm: fullAlg},
	}
	exemptions := []*storepb.MaskingExemptionPolicy_Exemption{
		{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}},
	}
	driver := fakeMappingDriver{
		mappings: document.Mappings{
			"users": {
				"email": {Type: "keyword"},
				"phone": {Type: "keyword"},
				"name":  {Type: "text"},
			},
			"logs": {
				"email": {Type: "keyword"},
			},
		},
	}

	runPrepare := func(t *testing.T, stmt string) (*documentMaskingPlan, *maskingRefusal) {
		t.Helper()
		qm := newTestDocumentQueryMasker(storepb.Engine_ELASTICSEARCH, dbMsg, protoMeta, tables, rules, exemptions)
		spans, err := parser.GetQuerySpan(ctx, storepb.Engine_ELASTICSEARCH, omnianalysis.QuerySpanRequest{}, []omnianalysis.QuerySpanStatement{{Text: stmt}})
		require.NoError(t, err)
		plan, refusal, err := planDocuments(ctx, qm, dbMsg, driver, spans, "")
		require.NoError(t, err)
		return plan, refusal
	}

	t.Run("search masks source and fields while leaving exempted and unlisted fields unmasked", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "GET /users/_search\n{\"query\":{\"term\":{\"phone\":\"555-1234\"}},\"fields\":[\"email\",\"phone\"]}")
		require.Empty(t, refusal)
		res := queryResultStrings(
			[]string{"hits"},
			`{"hits":[{"_index":"users","_source":{"email":"alice@example.com","extra":"ok","name":"Alice","phone":"555-1234"},"fields":{"email":["alice@example.com"],"phone":["555-1234"]}}]}`,
		)
		require.NoError(t, plan.maskResults(res))
		require.Equal(
			t,
			`{"hits":[{"_index":"users","_source":{"email":"al***********.com","extra":"ok","name":"Alice","phone":"555-1234"},"fields":{"email":["al***********.com"],"phone":["555-1234"]}}]}`,
			res[0].Rows[0].Values[0].GetStringValue(),
		)
	})

	t.Run("search refuses predicate on masked field", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "GET /users/_search\n{\"query\":{\"term\":{\"email\":\"alice@example.com\"}}}")
		require.Nil(t, plan)
		require.Contains(t, refusal.message, "email")
		require.NotContains(t, refusal.message, masker.EmailSemanticTypeID)
		require.NotContains(t, refusal.message, "#")
	})

	t.Run("index without ObjectSchema is unmasked under prod rule", func(t *testing.T) {
		t.Parallel()
		plan, refusal := runPrepare(t, "GET /logs/_search\n{\"query\":{\"term\":{\"email\":\"alice@example.com\"}}}")
		require.Empty(t, refusal)
		res := queryResultStrings(
			[]string{"hits"},
			`{"hits":[{"_index":"logs","_source":{"email":"alice@example.com"}}]}`,
		)
		require.NoError(t, plan.maskResults(res))
		require.Equal(
			t,
			`{"hits":[{"_index":"logs","_source":{"email":"alice@example.com"}}]}`,
			res[0].Rows[0].Values[0].GetStringValue(),
		)
	})
}

func TestLoadDocumentDatabaseFindLast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "shop"}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	rules := []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: fullAlg},
	}
	maskedUsers := &storepb.TableCatalog{
		Name: "users",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
			}}},
		},
	}
	untaggedNotes := &storepb.TableCatalog{
		Name: "notes",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"title": {Type: storepb.ObjectSchema_STRING},
			}}},
		},
	}
	load := func(t *testing.T, schemas []*storepb.SchemaCatalog) *document.Database {
		t.Helper()
		qm := &queryMasker{
			eval: newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: rules}, nil, &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)}),
			dbs: map[string]*dbMaskScope{
				dbMsg.DatabaseName: {
					db:     dbMsg,
					schema: store.NewDatabaseMetadata(nil, nil, &storepb.DatabaseConfig{Schemas: schemas}, storepb.Engine_MONGODB, true),
				},
			},
			projects: map[string]*projectMaskScope{dbMsg.ProjectID: {}},
		}
		got, err := qm.documentDatabase(ctx, dbMsg.DatabaseName, newDocumentMaskerSet())
		require.NoError(t, err)
		return got
	}

	t.Run("later ObjectSchema overrides earlier empty catalog and omits nil schemas", func(t *testing.T) {
		t.Parallel()
		got := load(t, []*storepb.SchemaCatalog{
			{Tables: []*storepb.TableCatalog{{Name: "users"}, untaggedNotes}},
			{Tables: []*storepb.TableCatalog{maskedUsers}},
		})
		require.Len(t, got.Tables, 1)
		require.Equal(t, "users", got.Tables[0].Name)
		require.NotNil(t, got.Schema("users"))
		require.Nil(t, got.Schema("notes"))
	})

	t.Run("trailing empty catalog overrides earlier masked entry across and within schemas", func(t *testing.T) {
		t.Parallel()
		acrossSchemas := load(t, []*storepb.SchemaCatalog{
			{Tables: []*storepb.TableCatalog{maskedUsers}},
			{Tables: []*storepb.TableCatalog{{Name: "users"}}},
		})
		require.Empty(t, acrossSchemas.Tables)
		require.Nil(t, acrossSchemas.Schema("users"))

		withinSchema := load(t, []*storepb.SchemaCatalog{
			{Tables: []*storepb.TableCatalog{maskedUsers, {Name: "users"}}},
		})
		require.Empty(t, withinSchema.Tables)
		require.Nil(t, withinSchema.Schema("users"))
	})
}

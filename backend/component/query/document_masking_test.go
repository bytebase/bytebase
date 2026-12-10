package query

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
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
		} else {
			plan, refusal, err := prepareDocumentMasking(context.Background(), nil, engine, &store.DatabaseMessage{}, nil, nil, nil, "")
			require.NoError(t, err)
			require.Empty(t, refusal)
			require.Nil(t, plan, engine)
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

	precondition := connect.NewError(connect.CodeFailedPrecondition, errors.New("no mapping"))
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
	results := []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(str("a"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Rows: []*v1pb.QueryRow{row(str("b"))}, RowsCount: 1},
		{Rows: []*v1pb.QueryRow{row(str("c"))}, RowsCount: 1},
	}
	require.NoError(t, (&documentMaskingPlan{masking: fakeMasking{results: []error{nil, &document.Refusal{Message: "unsynced"}}}}).maskResults(results))
	require.Equal(t, []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(str("A"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Error: "unsynced"},
		{Rows: []*v1pb.QueryRow{row(str("C"))}, RowsCount: 1},
	}, results)
	require.EqualError(t, (&documentMaskingPlan{masking: fakeMasking{results: []error{errors.New("bad JSON")}}}).maskResults(results), "internal: bad JSON")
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

	// Tagged fields apply rule algorithms, exemptions, and legacy fallback.
	p1 := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-phone", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}, Algorithm: shaAlg},
	}}
	exPhone := []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}}}
	set1 := newDocumentMaskerSet()
	s1, err := evaluateDocumentTable(dbMsg, "", usersTable, newMaskingEvaluator(p1, nil, stSetting), exPhone, set1)
	require.NoError(t, err)
	got, err := document.MaskJSON(`{"email":"alice@example.com","legacy":"top-secret","name":"Alice","phone":"555-1234"}`, s1, set1.maskFunc())
	require.NoError(t, err)
	require.Equal(t, `{"email":"al***********.com","legacy":"LEGACY","name":"Alice","phone":"555-1234"}`, got)

	// Coordinate-scoped collection rule masks untagged/unsampled values while keeping field rules & exemptions.
	p2 := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
		{Id: "r-users", Condition: &expr.Expr{Expression: `resource.environment_id == "prod" && resource.table_name == "users"`}, Algorithm: fullAlg},
	}}
	set2 := newDocumentMaskerSet()
	s2, err := evaluateDocumentTable(dbMsg, "", usersTable, newMaskingEvaluator(p2, nil, stSetting), exPhone, set2)
	require.NoError(t, err)
	got, err = document.MaskJSON(`{"email":"alice@example.com","extra":{"k":"secret"},"name":"Alice","phone":"555-1234"}`, s2, set2.maskFunc())
	require.NoError(t, err)
	require.Equal(t, `{"email":"al***********.com","extra":{"k":"******"},"name":"******","phone":"555-1234"}`, got)

	// Exempting all fields or unmatched classification_level returns nil schema.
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

	// documentMaskerSet reuses equal maskers and disambiguates distinct ones.
	salt, err := masker.NewQuerySalt()
	require.NoError(t, err)
	m1, err := masker.ForAlgorithm(shaAlg, salt)
	require.NoError(t, err)
	m2, err := masker.ForAlgorithm(shaAlg, salt)
	require.NoError(t, err)
	set3 := newDocumentMaskerSet()
	require.Equal(t, "bb.phone", set3.registerMasker("bb.phone", m1))
	require.Equal(t, "bb.phone", set3.registerMasker("bb.phone", m2))
	require.NotEqual(t, "bb.phone", set3.registerMasker("bb.phone", masker.NewDefaultFullMasker()))
}

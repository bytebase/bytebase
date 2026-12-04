package v1

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/bytebase/omni/document"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// TestMaskersAreDisjoint holds the two masking registries apart: the query
// path masks by document whenever the masking check returns a document
// masking, so an engine masked by column must get none.
func TestMaskersAreDisjoint(t *testing.T) {
	t.Parallel()
	values := storepb.Engine(0).Descriptor().Values()
	for i := range values.Len() {
		engine := storepb.Engine(values.Get(i).Number())
		if !common.EngineSupportMasking(engine) {
			continue
		}
		masking, _, err := newDocumentMasking(context.Background(), nil, engine, &store.DatabaseMessage{}, nil, nil, nil, "")
		require.NoError(t, err)
		require.Nil(t, masking, engine)
	}
}

// fakeMasking returns check from Check and results[i] from MaskResult of
// statement i, upper-casing the values of a result it does not fail.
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

func TestCheckDocumentMasking(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	require.NoError(t, checkDocumentMasking(ctx, fakeMasking{}))

	// A condition's refusal answers the statement; any other fails the request.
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
}

type failingMappingReader struct{}

func (failingMappingReader) FieldMappings(context.Context, []string) (esanalysis.Mappings, error) {
	return nil, errors.New("connection refused")
}

func TestMappingReader(t *testing.T) {
	t.Parallel()
	_, err := mappingReader{failingMappingReader{}}.FieldMappings(context.Background(), []string{"users", "logs"})
	require.EqualError(t, err, `failed_precondition: data masking is configured and cannot read the field mappings of "users", "logs": connection refused`)
}

func TestMaskDocumentResults(t *testing.T) {
	t.Parallel()
	row := func(values ...*v1pb.RowValue) *v1pb.QueryRow { return &v1pb.QueryRow{Values: values} }
	null := &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}
	results := []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(stringValue("a"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Rows: []*v1pb.QueryRow{row(stringValue("b"))}, RowsCount: 1},
		{Rows: []*v1pb.QueryRow{row(stringValue("c"))}, RowsCount: 1},
	}
	require.NoError(t, maskDocumentResults(fakeMasking{results: []error{nil, &document.Refusal{Message: "unsynced"}}}, results, nil))
	require.Equal(t, []*v1pb.QueryResult{
		{Rows: []*v1pb.QueryRow{row(stringValue("A"), null), row()}, RowsCount: 2},
		{ColumnNames: []string{"c"}, Error: "unsynced"},
		{Rows: []*v1pb.QueryRow{row(stringValue("C"))}, RowsCount: 1},
	}, results)

	err := maskDocumentResults(fakeMasking{results: []error{errors.New("bad JSON")}}, results, nil)
	require.EqualError(t, err, "internal: bad JSON")
}

func stringValue(s string) *v1pb.RowValue {
	return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s}}
}

func TestDocumentSchema(t *testing.T) {
	t.Parallel()
	require.Nil(t, documentSchema(nil))
	require.Equal(t,
		&document.Schema{Type: document.Object, Properties: map[string]*document.Schema{
			"email": {Tag: "PII"},
			"tags":  {Type: document.Array, Tag: "TAGS", Items: &document.Schema{}},
		}},
		documentSchema(&storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: "PII"},
				"tags":  {Type: storepb.ObjectSchema_ARRAY, SemanticType: "TAGS", Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{Kind: &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING}}}},
			}}},
		}))
}

func TestDocumentMask(t *testing.T) {
	t.Parallel()
	inner, err := masker.NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, "*")
	require.NoError(t, err)
	mask := documentMask(map[string]masker.Masker{"PII": inner, "full": masker.NewDefaultFullMasker(), "none": masker.NewNoneMasker()})
	tests := []struct {
		semanticType string
		value        any
		want         any
		masked       bool
	}{
		{semanticType: "PII", value: "Alice", want: "A***e", masked: true},
		{semanticType: "PII", value: map[string]any{"street": "123 Main St", "city": "NYC"}, want: "{***********************************}", masked: true},
		{semanticType: "PII", value: []any{"tag1", "tag2"}, want: "[*************]", masked: true},
		{semanticType: "full", value: 42.0, want: "******", masked: true},
		{semanticType: "full", value: json.Number("42"), want: "******", masked: true},
		{semanticType: "full", value: json.Number("1e400"), want: "******", masked: true},
		{semanticType: "PII", value: json.Number("1e400"), want: "1***0", masked: true},
		{semanticType: "none", value: true, want: true, masked: true},
		{semanticType: "unknown", value: "Alice", want: "Alice"},
	}
	for _, tc := range tests {
		got, masked, err := mask(tc.semanticType, tc.value)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
		require.Equal(t, tc.masked, masked)
	}

	_, _, err = mask("full", struct{}{})
	require.Error(t, err)
}

func TestEvaluateDocumentTableV11(t *testing.T) {
	t.Parallel()
	envProd := "prod"
	dbMsg := &store.DatabaseMessage{
		EffectiveEnvironmentID: &envProd,
		ProjectID:              "proj-1",
		InstanceID:             "inst-1",
		DatabaseName:           "mydb",
	}
	stSetting := &storepb.SemanticTypeSetting{
		Types: masker.WithBuiltinSemanticTypes([]*storepb.SemanticTypeSetting_SemanticType{{
			Id:    "legacy_secret",
			Title: "Legacy Secret",
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "LEGACY"}},
			},
		}}),
	}
	innerAlg := &storepb.Algorithm{
		Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*",
		}},
	}
	fullAlg := &storepb.Algorithm{
		Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}},
	}
	shaAlg := &storepb.Algorithm{
		Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}},
	}

	usersTable := &storepb.TableCatalog{
		Name: "users",
		ObjectSchema: &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{
				Properties: map[string]*storepb.ObjectSchema{
					"email":  {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
					"phone":  {Type: storepb.ObjectSchema_STRING, SemanticType: masker.PhoneSemanticTypeID},
					"legacy": {Type: storepb.ObjectSchema_STRING, SemanticType: "legacy_secret"},
					"name":   {Type: storepb.ObjectSchema_STRING},
				},
			}},
		},
	}

	t.Run("tagged fields apply rule algorithms, exemptions, and legacy fallback", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
				{Id: "r-phone", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`}, Algorithm: shaAlg},
			},
		}
		eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{
			Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`},
		}}
		maskerSet := newDocumentMaskerSet()
		docSchema, err := evaluateDocumentTable(dbMsg, "", usersTable, eval, exemptions, maskerSet)
		require.NoError(t, err)
		require.NotNil(t, docSchema)

		masked, err := document.MaskJSON(
			`{"email":"alice@example.com","legacy":"top-secret","name":"Alice","phone":"555-1234"}`,
			docSchema,
			maskerSet.maskFunc(),
		)
		require.NoError(t, err)
		require.Equal(t, `{"email":"al***********.com","legacy":"LEGACY","name":"Alice","phone":"555-1234"}`, masked)
	})

	t.Run("coordinate-scoped collection rule masks untagged and unsampled value-by-value while tagged fields keep rule or exemption", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: innerAlg},
				{Id: "r-users", Condition: &expr.Expr{Expression: `resource.environment_id == "prod" && resource.table_name == "users"`}, Algorithm: fullAlg},
			},
		}
		eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{
			Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.phone"`},
		}}
		maskerSet := newDocumentMaskerSet()
		docSchema, err := evaluateDocumentTable(dbMsg, "", usersTable, eval, exemptions, maskerSet)
		require.NoError(t, err)
		require.NotNil(t, docSchema)

		masked, err := document.MaskJSON(
			`{"email":"alice@example.com","extra":{"k":"secret"},"name":"Alice","phone":"555-1234"}`,
			docSchema,
			maskerSet.maskFunc(),
		)
		require.NoError(t, err)
		require.Equal(t, `{"email":"al***********.com","extra":{"k":"******"},"name":"******","phone":"555-1234"}`, masked)
	})

	t.Run("exempting all fields returns nil schema so guards do not fire", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{Id: "r-email", Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`}, Algorithm: fullAlg},
			},
		}
		eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{
			Condition: &expr.Expr{Expression: `resource.table_name == "users"`},
		}}
		maskerSet := newDocumentMaskerSet()
		docSchema, err := evaluateDocumentTable(dbMsg, "", usersTable, eval, exemptions, maskerSet)
		require.NoError(t, err)
		require.Nil(t, docSchema)
	})

	t.Run("classification_level rules do not activate masking on document collections", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{Id: "r-l3", Condition: &expr.Expr{Expression: `resource.classification_level >= 3`}, Algorithm: fullAlg},
			},
		}
		eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
		table := &storepb.TableCatalog{
			Name: "users",
			ObjectSchema: &storepb.ObjectSchema{
				Type: storepb.ObjectSchema_OBJECT,
				Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
					},
				}},
			},
		}
		maskerSet := newDocumentMaskerSet()
		docSchema, err := evaluateDocumentTable(dbMsg, "", table, eval, nil, maskerSet)
		require.NoError(t, err)
		require.Nil(t, docSchema)
	})

	t.Run("documentMaskerSet uses Equal to reuse identical maskers and disambiguate distinct ones", func(t *testing.T) {
		t.Parallel()
		salt, err := masker.NewQuerySalt()
		require.NoError(t, err)
		set := newDocumentMaskerSet()
		k1 := set.registerMasker("bb.phone", masker.NewSHA256Masker(salt))
		k2 := set.registerMasker("bb.phone", masker.NewSHA256Masker(salt))
		k3 := set.registerMasker("bb.phone", masker.NewDefaultFullMasker())
		require.Equal(t, "bb.phone", k1)
		require.Equal(t, "bb.phone", k2)
		require.NotEqual(t, "bb.phone", k3)
	})
}

package masker

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestForAlgorithm(t *testing.T) {
	_, err := ForAlgorithm(nil)
	require.Error(t, err)

	unmasked, err := ForAlgorithm(RevealAlgorithm())
	require.NoError(t, err)
	require.False(t, MasksValues(unmasked))

	full, err := ForAlgorithm(FullMaskAlgorithm())
	require.NoError(t, err)
	require.True(t, MasksEveryValue(full))
	got := full.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "secret"}}})
	require.Equal(t, DefaultFullMaskSubstitution, got.GetStringValue())

	partial, err := ForAlgorithm(&storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_DefaultPartialMask_{DefaultPartialMask: &storepb.MaskingAlgorithm_DefaultPartialMask{}}})
	require.NoError(t, err)
	require.True(t, MasksValues(partial))
}

func TestValidateAlgorithm(t *testing.T) {
	require.Error(t, ValidateAlgorithm(nil))
	require.Error(t, ValidateAlgorithm(&storepb.MaskingAlgorithm{}))
	require.NoError(t, ValidateAlgorithm(RevealAlgorithm()))
	require.Error(t, ValidateAlgorithm(&storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_RangeMask_{RangeMask: &storepb.MaskingAlgorithm_RangeMask{}}}))
	require.NoError(t, ValidateAlgorithm(&storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_RangeMask_{RangeMask: &storepb.MaskingAlgorithm_RangeMask{
		Slices: []*storepb.MaskingAlgorithm_RangeMask_Slice{{Start: 0, End: 2, Substitution: "*"}},
	}}}))
	require.Error(t, ValidateAlgorithm(&storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_InnerOuterMask_{InnerOuterMask: &storepb.MaskingAlgorithm_InnerOuterMask{}}}))
	require.Error(t, ValidateAlgorithm(&storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_FullMask_{FullMask: &storepb.MaskingAlgorithm_FullMask{Substitution: "12345678901234567"}}}))
}

func TestDefaultMaskingRulesMaskEveryBuiltinType(t *testing.T) {
	rules := DefaultMaskingRules()
	require.Equal(t, `resource.tags.bb.semantic_type != ""`, rules[len(rules)-1].GetCondition().GetExpression())
	for _, rule := range rules {
		require.NoError(t, ValidateAlgorithm(rule.GetAlgorithm()))
		m, err := ForAlgorithm(rule.GetAlgorithm())
		require.NoError(t, err)
		require.True(t, MasksValues(m), rule.GetCondition().GetTitle())
	}
}

func TestDefaultMaskingRulesKeepRecognizableMargins(t *testing.T) {
	mask := func(ruleIndex int, value string) string {
		m, err := ForAlgorithm(DefaultMaskingRules()[ruleIndex].GetAlgorithm())
		require.NoError(t, err)
		return m.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value}}}).GetStringValue()
	}
	require.Equal(t, "j***********.com", mask(0, "jane@example.com"))
	require.Equal(t, "*******1234", mask(1, "15550101234"))
	require.Equal(t, "************1111", mask(2, "4111111111111111"))
	require.Equal(t, DefaultFullMaskSubstitution, mask(1, "1234"), "a value no longer than the margins is hidden whole")
}

func TestWithBuiltinSemanticTypesDropsStoredBuiltinIDs(t *testing.T) {
	got := WithBuiltinSemanticTypes([]*storepb.CatalogTagSetting_SemanticType{
		{Id: "custom_ssn", Title: "SSN"},
		{Id: EmailSemanticTypeID, Title: "Stored email"},
	})
	require.Len(t, got, len(BuiltinSemanticTypes())+1)
	require.Equal(t, "custom_ssn", got[len(got)-1].GetId())
	require.Equal(t, "Email", got[0].GetTitle())
}

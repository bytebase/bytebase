package masker

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestWithBuiltinSemanticTypesDropsAStoredTypeWithABuiltinID(t *testing.T) {
	stored := []*storepb.SemanticTypeSetting_SemanticType{
		{Id: "custom_email", Title: "Custom Email"},
		{Id: EmailSemanticTypeID, Title: "Stored email"},
		{Id: DefaultSemanticTypeID, Title: "Stored default"},
		{Id: DefaultPartialSemanticTypeID, Title: "Stored partial"},
	}

	got := WithBuiltinSemanticTypes(stored)

	require.Equal(t, []string{
		"custom_email",
		EmailSemanticTypeID,
		PhoneSemanticTypeID,
		SSNSemanticTypeID,
		CreditCardSemanticTypeID,
		IPAddressSemanticTypeID,
		FullNameSemanticTypeID,
		AddressSemanticTypeID,
		BirthDateSemanticTypeID,
		SecretSemanticTypeID,
		SensitiveSemanticTypeID,
		DefaultSemanticTypeID,
		DefaultPartialSemanticTypeID,
	}, semanticTypeIDs(got))
	require.Nil(t, got[1].GetAlgorithm(), "new built-in entity types carry no embedded algorithm")
	require.Equal(t, "Email", got[1].GetTitle())
	require.Equal(t, "Default", got[len(got)-2].GetTitle())
	require.Equal(t, "Default Partial", got[len(got)-1].GetTitle())
	require.Equal(t, "Stored default", stored[2].GetTitle())
}

// Legacy built-ins mask by their ID; new built-in entity types carry no embedded algorithm.
func TestForSemanticTypeMasksABuiltinTypeByItsID(t *testing.T) {
	for _, semanticType := range builtinSemanticTypes() {
		m, err := ForSemanticType(semanticType)
		require.NoError(t, err)
		wantMasks := IsLegacyBuiltinSemanticTypeID(semanticType.GetId())
		require.Equal(t, wantMasks, MasksValues(m), semanticType.GetId())
	}
	legacyPartial := builtinSemanticTypes()[len(builtinSemanticTypes())-1]
	stored, err := ForAlgorithm(legacyPartial.GetAlgorithm(), nil)
	require.NoError(t, err)
	require.False(t, MasksValues(stored))
}

func TestForAlgorithmBuildsEachKindOfMask(t *testing.T) {
	inner, err := NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 2, 3, "#")
	require.NoError(t, err)
	salt := []byte("0123456789abcdef0123456789abcdef")
	for name, tc := range map[string]struct {
		algorithm *storepb.Algorithm
		want      Masker
		masks     bool
		name      string
	}{
		"none":  {nil, NewNoneMasker(), false, ""},
		"empty": {&storepb.Algorithm{}, NewNoneMasker(), false, "Unknown"},
		"full": {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "#"}}},
			NewFullMasker("#"), true, "Full mask"},
		"full empty substitution": {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
			NewDefaultFullMasker(), true, "Full mask"},
		"range": {&storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{
			Slices: []*storepb.Algorithm_RangeMask_Slice{{Start: 0, End: 2, Substitution: "*"}}}}},
			NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "*"}}), true, "Partial mask"},
		"range with no slice": {&storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{}}},
			NewRangeMasker([]*MaskRangeSlice{}), false, "Partial mask"},
		"md5": {&storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "s"}}},
			NewMD5Masker("s"), true, "Hash (MD5)"},
		"sha256": {&storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}},
			NewSHA256Masker(salt), true, "Hash (SHA-256)"},
		"inner": {&storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 3, Substitution: "#"}}},
			inner, true, "Inner/Outer mask"},
	} {
		m, err := ForAlgorithm(tc.algorithm, salt)
		require.NoError(t, err, name)
		require.Equal(t, tc.want, m, name)
		require.Equal(t, tc.masks, MasksValues(m), name)
		require.Equal(t, tc.name, AlgorithmName(tc.algorithm), name)
	}
}

func TestMasksValuesMatchesWhatEachMaskerReturns(t *testing.T) {
	inner := func(maskType storepb.Algorithm_InnerOuterMask_MaskType, prefix, suffix int32) Masker {
		m, err := NewInnerOuterMasker(maskType, prefix, suffix, "*")
		require.NoError(t, err)
		return m
	}
	samples := []*v1pb.RowValue{
		{Kind: &v1pb.RowValue_StringValue{StringValue: "0123456789abcdefghij"}},
		{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
		{Kind: &v1pb.RowValue_NullValue{}},
	}
	for name, tc := range map[string]struct {
		masker Masker
		want   bool
	}{
		"none":                 {NewNoneMasker(), false},
		"range with no slice":  {NewRangeMasker(nil), false},
		"range with a slice":   {NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 1, Substitution: "*"}}), true},
		"outer with no margin": {inner(storepb.Algorithm_InnerOuterMask_OUTER, 0, 0), false},
		"outer with a prefix":  {inner(storepb.Algorithm_InnerOuterMask_OUTER, 1, 0), true},
		"inner with no margin": {inner(storepb.Algorithm_InnerOuterMask_INNER, 0, 0), true},
		"full":                 {NewFullMasker("***"), true},
		"default full":         {NewDefaultFullMasker(), true},
		"default range":        {NewDefaultRangeMasker(), true},
		"md5":                  {NewMD5Masker("salt"), true},
		"sha256":               {NewSHA256Masker([]byte("salt")), true},
	} {
		changed := false
		for _, sample := range samples {
			changed = changed || !proto.Equal(tc.masker.Mask(&MaskData{Data: sample}), sample)
		}
		require.Equal(t, tc.want, MasksValues(tc.masker), name)
		require.Equal(t, tc.want, changed, name)
	}

	// Empty substitution on legacy InnerOuterMasker defaults to "*" rather than stripping characters.
	emptySubOuter, err := NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_OUTER, 2, 2, "")
	require.NoError(t, err)
	got := emptySubOuter.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "12345678"}}})
	require.Equal(t, "**3456**", got.GetStringValue())
}

func TestMasksEveryValueOnlyForAFullMask(t *testing.T) {
	inner, err := NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 0, 0, "*")
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		masker Masker
		want   bool
	}{
		"full":          {NewFullMasker("#"), true},
		"default full":  {NewDefaultFullMasker(), true},
		"default range": {NewDefaultRangeMasker(), false},
		"range":         {NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "*"}}), false},
		"md5":           {NewMD5Masker("salt"), false},
		"sha256":        {NewSHA256Masker([]byte("salt")), false},
		"inner":         {inner, false},
		"none":          {NewNoneMasker(), false},
		"no masker":     {nil, false},
	} {
		require.Equal(t, tc.want, MasksEveryValue(tc.masker), name)
	}
}

func semanticTypeIDs(types []*storepb.SemanticTypeSetting_SemanticType) []string {
	ids := make([]string, 0, len(types))
	for _, semanticType := range types {
		ids = append(ids, semanticType.GetId())
	}
	return ids
}

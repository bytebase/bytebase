package masker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestWithBuiltinSemanticTypesDropsAStoredTypeWithABuiltinID(t *testing.T) {
	t.Parallel()
	stored := []*storepb.SemanticTypeSetting_SemanticType{
		{Id: "custom_email", Title: "Custom Email"},
		{Id: EmailSemanticTypeID, Title: "Stored email"},
		{Id: DefaultSemanticTypeID, Title: "Stored default"},
		{Id: DefaultPartialSemanticTypeID, Title: "Stored partial"},
	}
	got := WithBuiltinSemanticTypes(stored)
	ids := make([]string, len(got))
	for i, st := range got {
		ids[i] = st.GetId()
	}
	require.Equal(t, []string{
		"custom_email",
		EmailSemanticTypeID, PhoneSemanticTypeID, PersonNameSemanticTypeID, AddressSemanticTypeID,
		BirthDateSemanticTypeID, NationalIDSemanticTypeID, CreditCardSemanticTypeID, BankAccountSemanticTypeID,
		IPAddressSemanticTypeID, SecretSemanticTypeID, SensitiveSemanticTypeID, DefaultSemanticTypeID, DefaultPartialSemanticTypeID,
	}, ids)
	require.Nil(t, got[1].GetAlgorithm())
	require.Equal(t, "Email", got[1].GetTitle())
	require.Equal(t, "Default", got[len(got)-2].GetTitle())
	require.Equal(t, "Default Partial", got[len(got)-1].GetTitle())
	require.Equal(t, "Stored default", stored[2].GetTitle())
}

func TestForSemanticTypeAndForAlgorithm(t *testing.T) {
	t.Parallel()
	for _, st := range builtinSemanticTypes() {
		m, err := ForSemanticType(st, nil)
		require.NoError(t, err)
		require.Equal(t, IsLegacyBuiltinSemanticTypeID(st.GetId()), MasksValues(m), st.GetId())
	}
	legacyPartial := builtinSemanticTypes()[len(builtinSemanticTypes())-1]
	stored, err := ForAlgorithm(legacyPartial.GetAlgorithm(), nil)
	require.NoError(t, err)
	require.False(t, MasksValues(stored))

	inner, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 2, 3, "#")
	require.NoError(t, err)
	outerZero, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*")
	require.NoError(t, err)
	salt := []byte("0123456789abcdef0123456789abcdef")

	samples := []*v1pb.RowValue{
		stringRow("0123456789abcdefghij"),
		{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
		{Kind: &v1pb.RowValue_NullValue{}},
	}
	require.False(t, MasksEveryValue(nil))
	require.False(t, MasksValues(nil))

	for name, tc := range map[string]struct {
		alg        *storepb.Algorithm
		want       Masker
		masks      bool
		masksEvery bool
		algName    string
	}{
		"none":  {nil, NewNoneMasker(), false, false, ""},
		"empty": {&storepb.Algorithm{}, NewNoneMasker(), false, false, "Unknown"},
		"full": {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "#"}}},
			newFullMasker("#"), true, true, "Full mask"},
		"full default": {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
			NewDefaultFullMasker(), true, true, "Full mask"},
		"range": {&storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{
			Slices: []*storepb.Algorithm_RangeMask_Slice{{Start: 0, End: 2, Substitution: "*"}}}}},
			&rangeMasker{slices: []rangeSlice{{0, 2, "*"}}}, true, false, "Partial mask"},
		"range empty": {&storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{}}},
			&rangeMasker{slices: []rangeSlice{}}, false, false, "Partial mask"},
		"md5": {&storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "s"}}},
			&hashMasker{sha256: false, salt: "s"}, true, false, "Hash (MD5)"},
		"sha256": {&storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}},
			&hashMasker{sha256: true, salt: string(salt)}, true, false, "Hash (SHA-256)"},
		"inner": {&storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 3, Substitution: "#"}}},
			inner, true, false, "Inner/Outer mask"},
		"outer zero": {&storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: storepb.Algorithm_InnerOuterMask_OUTER, PrefixLen: 0, SuffixLen: 0, Substitution: "*"}}},
			outerZero, false, false, "Inner/Outer mask"},
	} {
		m, err := ForAlgorithm(tc.alg, salt)
		require.NoError(t, err, name)
		require.Equal(t, tc.want, m, name)
		require.Equal(t, tc.masks, MasksValues(m), name)
		require.Equal(t, tc.masksEvery, MasksEveryValue(m), name)
		require.Equal(t, tc.algName, AlgorithmName(tc.alg), name)

		changed := false
		for _, sample := range samples {
			changed = changed || !proto.Equal(m.Mask(sample), sample)
		}
		require.Equal(t, tc.masks, changed, name)
	}

	emptySubOuter, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_OUTER, 2, 2, "")
	require.NoError(t, err)
	require.Equal(t, "**3456**", emptySubOuter.Mask(stringRow("12345678")).GetStringValue())
}

func TestValidateAlgorithmAndV1RoundTrip(t *testing.T) {
	t.Parallel()
	makeRange := func(slices ...*storepb.Algorithm_RangeMask_Slice) *storepb.Algorithm {
		return &storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{Slices: slices}}}
	}
	makeIO := func(tp storepb.Algorithm_InnerOuterMask_MaskType, pre, suf int32, sub string) *storepb.Algorithm {
		return &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: tp, PrefixLen: pre, SuffixLen: suf, Substitution: sub,
		}}}
	}
	for name, tc := range map[string]struct {
		alg     *storepb.Algorithm
		wantErr bool
	}{
		"nil":                     {nil, true},
		"empty":                   {&storepb.Algorithm{}, true},
		"nil full":                {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{}}, true},
		"full >16B":               {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: strings.Repeat("x", 17)}}}, true},
		"full valid":              {&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "***"}}}, false},
		"nil range":               {&storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{}}, true},
		"zero slices":             {makeRange(), true},
		"nil slice":               {makeRange(nil), true},
		"inverted pos":            {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 4, End: 2, Substitution: "*"}), true},
		"equal pos":               {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 2, End: 2, Substitution: "*"}), true},
		"inverted neg":            {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -1, End: -4, Substitution: "*"}), true},
		"equal neg":               {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -2, End: -2, Substitution: "*"}), true},
		"neg start non-neg end":   {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -1, End: 2, Substitution: "*"}), true},
		"neg start zero end":      {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -2, End: 0, Substitution: "*"}), true},
		"valid pos":               {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"}), false},
		"valid pos start neg end": {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 0, End: -4, Substitution: "*"}), false},
		"valid neg":               {makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -4, End: -1, Substitution: "*"}), false},
		"io unspecified":          {makeIO(storepb.Algorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED, 1, 1, "*"), true},
		"io neg margin":           {makeIO(storepb.Algorithm_InnerOuterMask_INNER, -1, 1, "*"), true},
		"io outer zero":           {makeIO(storepb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*"), true},
		"io empty sub":            {makeIO(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, ""), true},
		"io sub >16B":             {makeIO(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, strings.Repeat("x", 17)), true},
		"io inner zero valid":     {makeIO(storepb.Algorithm_InnerOuterMask_INNER, 0, 0, "*"), false},
		"io outer prefix valid":   {makeIO(storepb.Algorithm_InnerOuterMask_OUTER, 1, 0, "*"), false},
		"md5 valid":               {&storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "s"}}}, false},
		"sha256 valid":            {&storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}}, false},
	} {
		err := ValidateAlgorithm(tc.alg)
		require.Equal(t, tc.wantErr, err != nil, name)
		if !tc.wantErr {
			require.True(t, proto.Equal(tc.alg, AlgorithmFromV1(AlgorithmToV1(tc.alg))), name)
			st := &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{
				{Id: "id", Title: "T", Description: "D", Icon: "I", Algorithm: tc.alg},
			}}
			require.True(t, proto.Equal(st, SemanticTypeSettingFromV1(SemanticTypeSettingToV1(st))), name)
		}
	}

	// Nil inner oneof pointers and nil slices must survive v1->store conversion so validation rejects them.
	require.Error(t, ValidateAlgorithm(AlgorithmFromV1(&v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{}})))
	prob, _ := ValidateAlgorithmWithHint(AlgorithmFromV1(&v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: []*v1pb.Algorithm_RangeMask_Slice{nil}}}}))
	require.Contains(t, prob, "slice 1 is empty")

	// Invalid UTF-8 in description must never drop Algorithm during conversion.
	badUTF8 := SemanticTypeFromV1(&v1pb.SemanticTypeSetting_SemanticType{
		Id: "bad", Title: "Bad", Description: string([]byte{0xff, 0xfe}),
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	})
	require.NotNil(t, badUTF8.GetAlgorithm().GetSha256Mask())
}

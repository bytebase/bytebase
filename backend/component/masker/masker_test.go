package masker

import (
	"crypto/md5"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestMiddle_Byte(t *testing.T) {
	testCases := []struct {
		input []byte
		want  []byte
	}{
		{
			input: []byte("12"),
			want:  []byte("2"),
		},
		{
			input: []byte("123"),
			want:  []byte("2"),
		},
		{
			input: []byte("12345678"),
			want:  []byte("3456"),
		},
	}

	a := require.New(t)
	for _, tc := range testCases {
		got := middle(tc.input)
		a.Equal(tc.want, got)
	}
}

func TestMiddle_Rune(t *testing.T) {
	testCases := []struct {
		input []rune
		want  []rune
	}{
		{
			input: []rune("🥲🤣🥲🤣"),
			want:  []rune("🤣🥲"),
		},
		{
			input: []rune("abcdefghijklmnopqrstuvwxyzabcdef"),
			want:  []rune("ijklmnopqrstuvwx"),
		},
	}

	a := require.New(t)
	for _, tc := range testCases {
		got := middle(tc.input)
		a.Equal(tc.want, got)
	}
}

func TestRangeMask(t *testing.T) {
	testCases := []struct {
		description string
		input       *MaskData
		slices      []*MaskRangeSlice
		want        *v1pb.RowValue
	}{
		{
			description: "Single slice",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        1,
					End:          3,
					Substitution: "###",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "0###345678",
				},
			},
		},
		{
			description: "Single slice - only keep 1st raw value",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        1,
					End:          -1,
					Substitution: "***",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "0***",
				},
			},
		},
		{
			description: "Single slice - mask last 3 value",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        -4,
					End:          -1,
					Substitution: "***",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "012345***",
				},
			},
		},
		{
			description: "Multiple slices",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        1,
					End:          3,
					Substitution: "###",
				},
				{
					Start:        5,
					End:          7,
					Substitution: "***",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "0###34***78",
				},
			},
		},
		{
			description: "Multiple slices",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        0,
					End:          2,
					Substitution: "###",
				},
				{
					Start:        -2,
					End:          -1,
					Substitution: "***",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "###234567***",
				},
			},
		},
		{
			description: "Mask slices out of data range",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "0123",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        1,
					End:          2,
					Substitution: "#",
				},
				{
					Start:        4,
					End:          10,
					Substitution: "***",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "0#23",
				},
			},
		},
		{
			description: "Emoji",
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "😂😠😡😊😂",
					},
				},
			},
			slices: []*MaskRangeSlice{
				{
					Start:        1,
					End:          4,
					Substitution: "😂😂😂",
				},
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: "😂😂😂😂😂",
				},
			},
		},
	}

	a := require.New(t)
	for _, tc := range testCases {
		rangeMasker := NewRangeMasker(tc.slices)
		got := rangeMasker.Mask(tc.input)
		a.Equal(tc.want, got, "description: %s", tc.description)
	}
}

func TestInnerOuterMask(t *testing.T) {
	testCases := []struct {
		input  *MaskData
		masker InnerOuterMasker
		want   *v1pb.RowValue
	}{
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "012345678",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeOuter,
				prefixLen:    1,
				suffixLen:    3,
				substitution: "#",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: "#12345###"},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_Int64Value{
						Int64Value: 1,
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeOuter,
				prefixLen:    2,
				suffixLen:    3,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: DefaultFullMaskSubstitution},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_DoubleValue{
						DoubleValue: 123.4567,
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeOuter,
				prefixLen:    1,
				suffixLen:    2,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: "*23.45**"},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_Int64Value{
						Int64Value: 27865874362589245,
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    6,
				suffixLen:    3,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: "278658********245"},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "😂😠😡😊😂",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    1,
				suffixLen:    1,
				substitution: "xx",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: "😂xxxxxx😂"},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_NullValue{
						NullValue: structpb.NullValue_NULL_VALUE,
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    1,
				suffixLen:    2,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: "******"},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "1234",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    1000,
				suffixLen:    10000,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: DefaultFullMaskSubstitution},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "1234",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    2,
				suffixLen:    2,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: DefaultFullMaskSubstitution},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "Love this LMG",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   InnerOuterMaskerTypeInner,
				prefixLen:    -1,
				suffixLen:    1,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: DefaultFullMaskSubstitution},
			},
		},
		{
			input: &MaskData{
				Data: &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{
						StringValue: "secret",
					},
				},
			},
			masker: InnerOuterMasker{
				maskerType:   0,
				prefixLen:    1,
				suffixLen:    1,
				substitution: "*",
			},
			want: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: DefaultFullMaskSubstitution},
			},
		},
	}

	a := require.New(t)
	for _, tc := range testCases {
		got := tc.masker.Mask(tc.input)
		a.Equal(tc.want, got)
	}
}

func TestMD5MaskHashesTimestamps(t *testing.T) {
	instant := time.Date(2024, 1, 2, 3, 4, 5, 123000000, time.UTC)
	md5Of := func(s string) string { return fmt.Sprintf("%x", md5.Sum([]byte(s+"salt"))) }
	masker := NewMD5Masker("salt")

	got := masker.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{
		GoogleTimestamp: timestamppb.New(instant),
	}}}})
	require.Equal(t, md5Of("2024-01-02 03:04:05.123000"), got.GetStringValue())

	got = masker.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
		GoogleTimestamp: timestamppb.New(instant),
		Zone:            "IST",
		Offset:          19800,
	}}}})
	require.Equal(t, md5Of("2024-01-02T08:34:05.123+05:30"), got.GetStringValue())
}

func TestFullMaskEmptySubstitution(t *testing.T) {
	m := NewFullMasker("")
	got := m.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "secret"}}})
	require.Equal(t, DefaultFullMaskSubstitution, got.GetStringValue())
	require.True(t, m.Equal(NewDefaultFullMasker()))
}

func TestSHA256Mask(t *testing.T) {
	salt1, err := NewQuerySalt()
	require.NoError(t, err)
	require.Len(t, salt1, 32)
	salt2, err := NewQuerySalt()
	require.NoError(t, err)
	require.NotEqual(t, salt1, salt2)

	m1a := NewSHA256Masker(salt1)
	m1b := NewSHA256Masker(salt1)
	m2 := NewSHA256Masker(salt2)

	v := &MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "alice@example.com"}}}
	h1a := m1a.Mask(v).GetStringValue()
	h1b := m1b.Mask(v).GetStringValue()
	h2 := m2.Mask(v).GetStringValue()

	require.Len(t, h1a, 64)
	require.Equal(t, h1a, h1b)
	require.NotEqual(t, h1a, h2)
	require.True(t, m1a.Equal(m1b))
	require.False(t, m1a.Equal(m2))

	nullVal := m1a.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}})
	require.Equal(t, DefaultFullMaskSubstitution, nullVal.GetStringValue())
	boolVal := m1a.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}}})
	require.Equal(t, DefaultFullMaskSubstitution, boolVal.GetStringValue())
}

func TestMaskerEqual(t *testing.T) {
	in1, err := NewInnerOuterMasker(1, 1, 2, "*")
	require.NoError(t, err)
	in2, err := NewInnerOuterMasker(1, 1, 2, "#")
	require.NoError(t, err)
	in1Copy, err := NewInnerOuterMasker(1, 1, 2, "*")
	require.NoError(t, err)

	require.True(t, in1.Equal(in1Copy))
	require.False(t, in1.Equal(in2), "InnerOuterMasker.Equal must compare substitution")
	require.False(t, in1.Equal(NewDefaultFullMasker()))
	require.True(t, NewNoneMasker().Equal(NewNoneMasker()))
	require.True(t, NewDefaultRangeMasker().Equal(NewDefaultRangeMasker()))
	require.True(t, NewMD5Masker("a").Equal(NewMD5Masker("a")))
	require.False(t, NewMD5Masker("a").Equal(NewMD5Masker("b")))
	require.True(t, NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "*"}}).Equal(
		NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "*"}})))
	require.False(t, NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "*"}}).Equal(
		NewRangeMasker([]*MaskRangeSlice{{Start: 0, End: 2, Substitution: "#"}})))
}

func TestMaskProtoValue(t *testing.T) {
	t.Parallel()

	salt := []byte("0123456789abcdef0123456789abcdef")
	sha := NewSHA256Masker(salt)

	wrap := func(v *structpb.Value) *MaskData {
		return &MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_ValueValue{ValueValue: v}}}
	}

	// Numbers produce 64-char SHA-256 hex digests, not NumberValue(0), and equal numbers match.
	num42a := sha.Mask(wrap(structpb.NewNumberValue(42))).GetValueValue()
	num42b := sha.Mask(wrap(structpb.NewNumberValue(42))).GetValueValue()
	num43 := sha.Mask(wrap(structpb.NewNumberValue(43))).GetValueValue()
	_, isNumStrA := num42a.GetKind().(*structpb.Value_StringValue)
	require.True(t, isNumStrA)
	require.Len(t, num42a.GetStringValue(), 64)
	require.Equal(t, num42a.GetStringValue(), num42b.GetStringValue())
	require.NotEqual(t, num42a.GetStringValue(), num43.GetStringValue())

	// Booleans and nulls produce masked strings, not BoolValue(false) or NullValue.
	boolMasked := sha.Mask(wrap(structpb.NewBoolValue(true))).GetValueValue()
	_, isBoolStr := boolMasked.GetKind().(*structpb.Value_StringValue)
	require.True(t, isBoolStr)
	require.Equal(t, DefaultFullMaskSubstitution, boolMasked.GetStringValue())

	nullMasked := sha.Mask(wrap(structpb.NewNullValue())).GetValueValue()
	_, isNullStr := nullMasked.GetKind().(*structpb.Value_StringValue)
	require.True(t, isNullStr)
	require.Equal(t, DefaultFullMaskSubstitution, nullMasked.GetStringValue())

	// Strings match direct RowValue_StringValue masking.
	strMasked := sha.Mask(wrap(structpb.NewStringValue("alice@example.com"))).GetValueValue()
	directStr := sha.Mask(&MaskData{Data: &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "alice@example.com"}}})
	require.Equal(t, directStr.GetStringValue(), strMasked.GetStringValue())

	// Structs and lists recursively mask every leaf.
	nested, err := structpb.NewValue(map[string]any{
		"id":     42.0,
		"active": true,
		"email":  "alice@example.com",
		"empty":  nil,
		"items":  []any{42.0, false, "alice@example.com"},
	})
	require.NoError(t, err)
	maskedStruct := sha.Mask(wrap(nested)).GetValueValue().GetStructValue()
	require.NotNil(t, maskedStruct)
	require.Equal(t, num42a.GetStringValue(), maskedStruct.Fields["id"].GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, maskedStruct.Fields["active"].GetStringValue())
	require.Equal(t, directStr.GetStringValue(), maskedStruct.Fields["email"].GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, maskedStruct.Fields["empty"].GetStringValue())

	items := maskedStruct.Fields["items"].GetListValue().GetValues()
	require.Len(t, items, 3)
	require.Equal(t, num42a.GetStringValue(), items[0].GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, items[1].GetStringValue())
	require.Equal(t, directStr.GetStringValue(), items[2].GetStringValue())

	// Other string-returning maskers also return StringValue rather than 0 / false.
	innerMasker, err := NewInnerOuterMasker(1, 1, 2, "*")
	require.NoError(t, err)
	for name, m := range map[string]Masker{
		"md5":           NewMD5Masker("salt"),
		"range":         NewRangeMasker([]*MaskRangeSlice{{Start: 1, End: 4, Substitution: "***"}}),
		"default_range": NewDefaultRangeMasker(),
		"inner_outer":   innerMasker,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gotNum := m.Mask(wrap(structpb.NewNumberValue(123456))).GetValueValue()
			_, ok := gotNum.GetKind().(*structpb.Value_StringValue)
			require.True(t, ok, "number must mask to StringValue, not NumberValue(0)")
			require.NotEmpty(t, gotNum.GetStringValue())

			gotBool := m.Mask(wrap(structpb.NewBoolValue(true))).GetValueValue()
			_, ok = gotBool.GetKind().(*structpb.Value_StringValue)
			require.True(t, ok, "bool must mask to StringValue, not BoolValue(false)")
			require.NotEmpty(t, gotBool.GetStringValue())
		})
	}

	// A type-preserving masker (NoneMasker) keeps original proto value kinds intact.
	none := NewNoneMasker()
	require.Equal(t, 42.0, maskProtoValue(none, structpb.NewNumberValue(42)).GetNumberValue())
	require.True(t, maskProtoValue(none, structpb.NewBoolValue(true)).GetBoolValue())
	_, isNull := maskProtoValue(none, structpb.NewNullValue()).GetKind().(*structpb.Value_NullValue)
	require.True(t, isNull)
}

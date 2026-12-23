package masker

import (
	"crypto/md5"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestMiddle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in, want string
	}{
		{"", ""},
		{"1", ""},
		{"12", "2"},
		{"123", "2"},
		{"12345678", "3456"},
		{"abcdefghijklmnopqrstuvwxyzabcdef", "ijklmnopqrstuvwx"},
	} {
		require.Equal(t, []byte(tc.want), middle([]byte(tc.in)))
		require.Equal(t, []rune(tc.want), middle([]rune(tc.in)))
	}
	require.Equal(t, []rune("🤣🥲"), middle([]rune("🥲🤣🥲🤣")))
}

func TestRangeMask(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		in     *v1pb.RowValue
		slices []rangeSlice
		want   *v1pb.RowValue
	}{
		{"single slice", stringRow("012345678"), []rangeSlice{{1, 3, "###"}}, stringRow("0###345678")},
		{"keep first char", stringRow("012345678"), []rangeSlice{{1, -1, "***"}}, stringRow("0***")},
		{"mask last 3", stringRow("012345678"), []rangeSlice{{-4, -1, "***"}}, stringRow("012345***")},
		{"multiple slices", stringRow("012345678"), []rangeSlice{{1, 3, "###"}, {5, 7, "***"}}, stringRow("0###34***78")},
		{"head and tail", stringRow("012345678"), []rangeSlice{{0, 2, "###"}, {-2, -1, "***"}}, stringRow("###234567***")},
		{"out of range slice", stringRow("0123"), []rangeSlice{{1, 2, "#"}, {4, 10, "***"}}, stringRow("0#23")},
		{"overlapping slices", stringRow("012345"), []rangeSlice{{1, 3, "**"}, {2, 4, "##"}}, stringRow("0**45")},
		{"nested overlapping slices", stringRow("01234567"), []rangeSlice{{0, 5, "*"}, {1, 3, "*"}}, stringRow("*567")},
		{"unsorted overlapping slices", stringRow("0123456789"), []rangeSlice{{0, 5, "*"}, {6, 7, "#"}, {1, 2, "*"}, {3, 4, "*"}}, stringRow("*5#789")},
		{"adjacent slices", stringRow("0123456"), []rangeSlice{{0, 2, "AA"}, {2, 4, "BB"}}, stringRow("AABB456")},
		{"mixed-sign slice on a short string", stringRow("123"), []rangeSlice{{0, -4, "*"}}, stringRow(DefaultFullMaskSubstitution)},
		{"mixed-sign slice past the end", stringRow("ab"), []rangeSlice{{2, -4, "*"}}, stringRow(DefaultFullMaskSubstitution)},
		{"mixed-sign slice beside a covering slice", stringRow("ab"), []rangeSlice{{0, 1, "#"}, {2, -4, "*"}}, stringRow(DefaultFullMaskSubstitution)},
		{"negative slice on a short string", stringRow("a"), []rangeSlice{{-4, -2, "*"}}, stringRow(DefaultFullMaskSubstitution)},
		{"mixed-sign slice on a long string", stringRow("abcdefgh"), []rangeSlice{{2, -4, "*"}}, stringRow("ab*fgh")},
		{
			"mixed-sign bytes on a short value",
			&v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte("123")}},
			[]rangeSlice{{0, -4, "*"}},
			&v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte(DefaultFullMaskSubstitution)}},
		},
		{"emoji", stringRow("😂😠😡😊😂"), []rangeSlice{{1, 4, "😂😂😂"}}, stringRow("😂😂😂😂😂")},
		{
			"bytes preserve kind",
			&v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte("012345")}},
			[]rangeSlice{{1, 4, "*"}},
			&v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte("0*45")}},
		},
		{"null", &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}, []rangeSlice{{0, 1, "*"}}, stringRow(DefaultFullMaskSubstitution)},
		{"bool", &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}}, []rangeSlice{{0, 1, "*"}}, stringRow(DefaultFullMaskSubstitution)},
	} {
		m := &rangeMasker{slices: tc.slices}
		require.Equal(t, tc.want, m.Mask(tc.in), tc.name)
	}
}

func TestInnerOuterMask(t *testing.T) {
	t.Parallel()
	const (
		inner = storepb.Algorithm_InnerOuterMask_INNER
		outer = storepb.Algorithm_InnerOuterMask_OUTER
	)
	for _, tc := range []struct {
		in   *v1pb.RowValue
		m    innerOuterMasker
		want *v1pb.RowValue
	}{
		{stringRow("012345678"), innerOuterMasker{1, 3, outer, "#"}, stringRow("#12345###")},
		{&v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}}, innerOuterMasker{2, 3, outer, "*"}, stringRow(DefaultFullMaskSubstitution)},
		{&v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 123.4567}}, innerOuterMasker{1, 2, outer, "*"}, stringRow("*23.45**")},
		{&v1pb.RowValue{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.1}}, innerOuterMasker{1, 0, outer, "*"}, stringRow("*.1")},
		{&v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: 27865874362589245}}, innerOuterMasker{6, 3, inner, "*"}, stringRow("278658********245")},
		{stringRow("😂😠😡😊😂"), innerOuterMasker{1, 1, inner, "xx"}, stringRow("😂xxxxxx😂")},
		{&v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}, innerOuterMasker{1, 2, inner, "*"}, stringRow("******")},
		{stringRow("1234"), innerOuterMasker{1000, 10000, inner, "*"}, stringRow(DefaultFullMaskSubstitution)},
		{stringRow("1234"), innerOuterMasker{2, 2, inner, "*"}, stringRow(DefaultFullMaskSubstitution)},
		{stringRow("Love this LMG"), innerOuterMasker{-1, 1, inner, "*"}, stringRow(DefaultFullMaskSubstitution)},
		{stringRow("secret"), innerOuterMasker{1, 1, 0, "*"}, stringRow(DefaultFullMaskSubstitution)},
	} {
		require.Equal(t, tc.want, tc.m.Mask(tc.in))
	}
}

func TestTimestampAndHashMaskers(t *testing.T) {
	t.Parallel()
	instant := time.Date(2024, 1, 2, 3, 4, 5, 123000000, time.UTC)
	md5Of := func(s string) string { return fmt.Sprintf("%x", md5.Sum([]byte(s+"salt"))) }
	m := &hashMasker{salt: "salt"}

	ts := &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{
		GoogleTimestamp: timestamppb.New(instant),
	}}}
	require.Equal(t, md5Of("2024-01-02 03:04:05.123000"), m.Mask(ts).GetStringValue())
	require.Equal(t, "**1-02 03:04:0**", (defaultRangeMasker{}).Mask(ts).GetStringValue())

	tstz := &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
		GoogleTimestamp: timestamppb.New(instant), Zone: "IST", Offset: 19800,
	}}}
	require.Equal(t, md5Of("2024-01-02T08:34:05.123+05:30"), m.Mask(tstz).GetStringValue())
	require.NotEmpty(t, m.Mask(&v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{}}).GetStringValue())
	require.NotEmpty(t, m.Mask(&v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{}}).GetStringValue())
}

func TestFullAndSHA256AndEqual(t *testing.T) {
	t.Parallel()
	full := newFullMasker("")
	require.Equal(t, DefaultFullMaskSubstitution, full.Mask(stringRow("secret")).GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, full.Mask(nil).GetStringValue())
	require.True(t, full.Equal(NewDefaultFullMasker()))

	salt1, err := NewQuerySalt()
	require.NoError(t, err)
	require.Len(t, salt1, 32)
	salt2, err := NewQuerySalt()
	require.NoError(t, err)
	require.NotEqual(t, salt1, salt2)

	m1a := &hashMasker{sha256: true, salt: string(salt1)}
	m1b := &hashMasker{sha256: true, salt: string(salt1)}
	m2 := &hashMasker{sha256: true, salt: string(salt2)}
	v := stringRow("alice@example.com")
	h1a, h1b, h2 := m1a.Mask(v).GetStringValue(), m1b.Mask(v).GetStringValue(), m2.Mask(v).GetStringValue()
	require.Len(t, h1a, 64)
	require.Equal(t, h1a, h1b)
	require.NotEqual(t, h1a, h2)
	require.True(t, m1a.Equal(m1b))
	require.False(t, m1a.Equal(m2))
	require.Equal(t, DefaultFullMaskSubstitution, m1a.Mask(&v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}).GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, m1a.Mask(&v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}}).GetStringValue())

	in1, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 2, "*")
	require.NoError(t, err)
	in2, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 2, "#")
	require.NoError(t, err)
	in1Copy, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 2, "*")
	require.NoError(t, err)
	require.True(t, in1.Equal(in1Copy))
	require.False(t, in1.Equal(in2))
	require.False(t, in1.Equal(NewDefaultFullMasker()))
	require.True(t, NewNoneMasker().Equal(NewNoneMasker()))
	require.True(t, (defaultRangeMasker{}).Equal(defaultRangeMasker{}))
	require.True(t, (&hashMasker{salt: "a"}).Equal(&hashMasker{salt: "a"}))
	require.False(t, (&hashMasker{salt: "a"}).Equal(&hashMasker{salt: "b"}))
	require.False(t, (&hashMasker{sha256: true, salt: "a"}).Equal(&hashMasker{salt: "a"}))
	require.True(t, (&rangeMasker{slices: []rangeSlice{{0, 2, "*"}}}).Equal(&rangeMasker{slices: []rangeSlice{{0, 2, "*"}}}))
	require.False(t, (&rangeMasker{slices: []rangeSlice{{0, 2, "*"}}}).Equal(&rangeMasker{slices: []rangeSlice{{0, 2, "#"}}}))
}

func TestMaskProtoValue(t *testing.T) {
	t.Parallel()
	sha := &hashMasker{sha256: true, salt: "0123456789abcdef0123456789abcdef"}
	wrap := func(v *structpb.Value) *v1pb.RowValue {
		return &v1pb.RowValue{Kind: &v1pb.RowValue_ValueValue{ValueValue: v}}
	}

	num42a := sha.Mask(wrap(structpb.NewNumberValue(42))).GetValueValue()
	num42b := sha.Mask(wrap(structpb.NewNumberValue(42))).GetValueValue()
	num43 := sha.Mask(wrap(structpb.NewNumberValue(43))).GetValueValue()
	_, isStr := num42a.GetKind().(*structpb.Value_StringValue)
	require.True(t, isStr)
	require.Len(t, num42a.GetStringValue(), 64)
	require.Equal(t, num42a.GetStringValue(), num42b.GetStringValue())
	require.NotEqual(t, num42a.GetStringValue(), num43.GetStringValue())

	for _, pbVal := range []*structpb.Value{structpb.NewBoolValue(true), structpb.NewNullValue()} {
		got := sha.Mask(wrap(pbVal)).GetValueValue()
		_, ok := got.GetKind().(*structpb.Value_StringValue)
		require.True(t, ok)
		require.Equal(t, DefaultFullMaskSubstitution, got.GetStringValue())
	}

	directStr := sha.Mask(stringRow("alice@example.com")).GetStringValue()
	require.Equal(t, directStr, sha.Mask(wrap(structpb.NewStringValue("alice@example.com"))).GetValueValue().GetStringValue())

	nested, err := structpb.NewValue(map[string]any{
		"id": 42.0, "active": true, "email": "alice@example.com", "empty": nil,
		"items": []any{42.0, false, "alice@example.com"},
	})
	require.NoError(t, err)
	ms := sha.Mask(wrap(nested)).GetValueValue().GetStructValue()
	require.Equal(t, num42a.GetStringValue(), ms.Fields["id"].GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, ms.Fields["active"].GetStringValue())
	require.Equal(t, directStr, ms.Fields["email"].GetStringValue())
	require.Equal(t, DefaultFullMaskSubstitution, ms.Fields["empty"].GetStringValue())
	items := ms.Fields["items"].GetListValue().GetValues()
	require.Equal(t, []string{num42a.GetStringValue(), DefaultFullMaskSubstitution, directStr},
		[]string{items[0].GetStringValue(), items[1].GetStringValue(), items[2].GetStringValue()})

	ioMask, err := newInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 2, "*")
	require.NoError(t, err)
	for name, m := range map[string]Masker{
		"md5":           &hashMasker{salt: "salt"},
		"range":         &rangeMasker{slices: []rangeSlice{{1, 4, "***"}}},
		"default_range": defaultRangeMasker{},
		"inner_outer":   ioMask,
	} {
		for _, v := range []*structpb.Value{structpb.NewNumberValue(123456), structpb.NewBoolValue(true)} {
			got := m.Mask(wrap(v)).GetValueValue()
			_, ok := got.GetKind().(*structpb.Value_StringValue)
			require.True(t, ok, name)
			require.NotEmpty(t, got.GetStringValue(), name)
		}
	}

	none := NewNoneMasker()
	require.Equal(t, 42.0, maskProtoValue(none, structpb.NewNumberValue(42)).GetNumberValue())
	require.True(t, maskProtoValue(none, structpb.NewBoolValue(true)).GetBoolValue())
	_, isNull := maskProtoValue(none, structpb.NewNullValue()).GetKind().(*structpb.Value_NullValue)
	require.True(t, isNull)
}

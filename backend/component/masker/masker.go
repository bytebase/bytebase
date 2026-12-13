package masker

import (
	"cmp"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// DefaultFullMaskSubstitution is the fixed full-mask output when no substitution is
// configured; maskedWriteRefusal scans MCP SQL for this sentinel.
const DefaultFullMaskSubstitution = "******"

// Masker transforms a single query result cell value.
type Masker interface {
	Mask(v *v1pb.RowValue) *v1pb.RowValue
	Equal(other Masker) bool
}

// NewQuerySalt generates a cryptographically random 32-byte salt for one query execution.
func NewQuerySalt() ([]byte, error) {
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return nil, errors.Wrap(err, "failed to generate query masking salt")
	}
	return salt, nil
}

// MasksValues reports whether m can change any value.
func MasksValues(m Masker) bool {
	switch m := m.(type) {
	case nil, noneMasker:
		return false
	case *rangeMasker:
		return len(m.slices) > 0
	case *innerOuterMasker:
		return m.maskType != storepb.Algorithm_InnerOuterMask_OUTER || m.prefixLen != 0 || m.suffixLen != 0
	default:
		return true
	}
}

// MasksEveryValue reports whether m is a full mask, which replaces every value
// with the same substitution and so reveals nothing of it.
func MasksEveryValue(m Masker) bool {
	_, full := m.(*fullMasker)
	return full
}

type noneMasker struct{}

func NewNoneMasker() Masker                             { return noneMasker{} }
func (noneMasker) Mask(v *v1pb.RowValue) *v1pb.RowValue { return v }
func (noneMasker) Equal(other Masker) bool              { _, ok := other.(noneMasker); return ok }

type fullMasker struct{ sub string }

func newFullMasker(sub string) *fullMasker {
	return &fullMasker{sub: cmp.Or(sub, DefaultFullMaskSubstitution)}
}
func NewDefaultFullMasker() Masker                       { return newFullMasker("") }
func (m *fullMasker) Mask(*v1pb.RowValue) *v1pb.RowValue { return stringRow(m.sub) }
func (m *fullMasker) Equal(other Masker) bool            { o, ok := other.(*fullMasker); return ok && *m == *o }

type rangeSlice struct {
	start, end int32
	sub        string
}

type rangeMasker struct{ slices []rangeSlice }

func (m *rangeMasker) Equal(other Masker) bool {
	o, ok := other.(*rangeMasker)
	return ok && slices.Equal(m.slices, o.slices)
}

func clampIndex(length, val int32) int32 {
	if val >= 0 {
		return val
	}
	return max(0, length+val+1)
}

// formatRanges resolves negative indexes against length and merges overlapping
// slices. It reports false when a slice with a negative index covers nothing,
// as the value is too short to keep the parts the slice leaves visible.
func (m *rangeMasker) formatRanges(length int32) ([]rangeSlice, bool) {
	clamped := make([]rangeSlice, len(m.slices))
	for i, r := range m.slices {
		start, end := clampIndex(length, r.start), clampIndex(length, r.end)
		if start >= end && (r.start < 0 || r.end < 0) {
			return nil, false
		}
		if start > end {
			end = start + 1
		}
		clamped[i] = rangeSlice{start: start, end: end, sub: r.sub}
	}
	slices.SortStableFunc(clamped, func(a, b rangeSlice) int { return cmp.Compare(a.start, b.start) })
	var merged []rangeSlice
	for _, r := range clamped {
		if n := len(merged); n > 0 && merged[n-1].end > r.start {
			merged[n-1].end = max(merged[n-1].end, r.end)
		} else {
			merged = append(merged, r)
		}
	}
	return merged, true
}

func applyRanges[T ~byte | ~rune](m *rangeMasker, s []T, conv func(string) []T) []T {
	ranges, ok := m.formatRanges(int32(len(s)))
	if !ok {
		return conv(DefaultFullMaskSubstitution)
	}
	var ret []T
	prevEnd := 0
	for _, r := range ranges {
		if prevEnd >= len(s) {
			break
		}
		end := min(len(s), int(r.start))
		ret = append(ret, s[prevEnd:end]...)
		if end == len(s) {
			return ret
		}
		ret = append(ret, conv(r.sub)...)
		prevEnd = min(len(s), int(r.end))
	}
	return append(ret, s[prevEnd:]...)
}

func (m *rangeMasker) Mask(v *v1pb.RowValue) *v1pb.RowValue {
	if len(m.slices) == 0 {
		return v
	}
	return maskRowValue(m, v, DefaultFullMaskSubstitution,
		func(s string) string {
			return string(applyRanges(m, []rune(s), func(x string) []rune { return []rune(x) }))
		},
		func(b []byte) []byte { return applyRanges(m, b, func(x string) []byte { return []byte(x) }) },
	)
}

type defaultRangeMasker struct{}

func (defaultRangeMasker) Equal(other Masker) bool { _, ok := other.(defaultRangeMasker); return ok }

func (m defaultRangeMasker) Mask(v *v1pb.RowValue) *v1pb.RowValue {
	return maskRowValue(m, v, DefaultFullMaskSubstitution,
		func(s string) string { return "**" + string(middle([]rune(s))) + "**" },
		func(b []byte) []byte { return slices.Concat([]byte("**"), middle(b), []byte("**")) },
	)
}

func middle[T ~byte | ~rune](s []T) []T {
	switch n := len(s); {
	case n < 2:
		return []T{}
	case n < 4:
		return s[1:2]
	default:
		return s[n/4 : n/4*3]
	}
}

type hashMasker struct {
	sha256 bool
	salt   string
}

func (m *hashMasker) Equal(other Masker) bool { o, ok := other.(*hashMasker); return ok && *m == *o }

func (m *hashMasker) Mask(v *v1pb.RowValue) *v1pb.RowValue {
	return maskRowValue(m, v, DefaultFullMaskSubstitution, func(s string) string {
		if m.sha256 {
			h := sha256.New()
			_, _ = h.Write([]byte(m.salt))
			_, _ = h.Write([]byte(s))
			return hex.EncodeToString(h.Sum(nil))
		}
		sum := md5.Sum([]byte(s + m.salt))
		return hex.EncodeToString(sum[:])
	}, nil)
}

type innerOuterMasker struct {
	prefixLen, suffixLen int32
	maskType             storepb.Algorithm_InnerOuterMask_MaskType
	sub                  string
}

func newInnerOuterMasker(t storepb.Algorithm_InnerOuterMask_MaskType, prefixLen, suffixLen int32, sub string) (*innerOuterMasker, error) {
	if t != storepb.Algorithm_InnerOuterMask_INNER && t != storepb.Algorithm_InnerOuterMask_OUTER {
		return nil, errors.Errorf("invalid masker type %s", t)
	}
	return &innerOuterMasker{prefixLen: prefixLen, suffixLen: suffixLen, maskType: t, sub: cmp.Or(sub, "*")}, nil
}

func (m *innerOuterMasker) Equal(other Masker) bool {
	o, ok := other.(*innerOuterMasker)
	return ok && *m == *o
}

func (m *innerOuterMasker) Mask(v *v1pb.RowValue) *v1pb.RowValue {
	if !MasksValues(m) {
		return v
	}
	return maskRowValue(m, v, cmp.Or(strings.Repeat(m.sub, 6), DefaultFullMaskSubstitution), func(s string) string {
		runes := []rune(s)
		if m.prefixLen < 0 || m.suffixLen < 0 || int64(m.prefixLen)+int64(m.suffixLen) >= int64(len(runes)) {
			return DefaultFullMaskSubstitution
		}
		pre, suf := int(m.prefixLen), int(m.suffixLen)
		switch m.maskType {
		case storepb.Algorithm_InnerOuterMask_INNER:
			return string(runes[:pre]) + strings.Repeat(m.sub, len(runes)-pre-suf) + string(runes[len(runes)-suf:])
		case storepb.Algorithm_InnerOuterMask_OUTER:
			return strings.Repeat(m.sub, pre) + string(runes[pre:len(runes)-suf]) + strings.Repeat(m.sub, suf)
		default:
			return DefaultFullMaskSubstitution
		}
	}, nil)
}

func stringRow(s string) *v1pb.RowValue {
	return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s}}
}

func maskRowValue(m Masker, v *v1pb.RowValue, nullBoolSub string, maskStr func(string) string, maskBytes func([]byte) []byte) *v1pb.RowValue {
	if v == nil {
		return nil
	}
	switch k := v.Kind.(type) {
	case *v1pb.RowValue_NullValue, *v1pb.RowValue_BoolValue:
		return stringRow(nullBoolSub)
	case *v1pb.RowValue_BytesValue:
		if maskBytes != nil {
			return &v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: maskBytes(k.BytesValue)}}
		}
		return stringRow(maskStr(string(k.BytesValue)))
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_ValueValue{ValueValue: maskProtoValue(m, k.ValueValue)}}
	case *v1pb.RowValue_StringValue:
		return stringRow(maskStr(k.StringValue))
	case *v1pb.RowValue_Int32Value:
		return stringRow(maskStr(strconv.FormatInt(int64(k.Int32Value), 10)))
	case *v1pb.RowValue_Int64Value:
		return stringRow(maskStr(strconv.FormatInt(k.Int64Value, 10)))
	case *v1pb.RowValue_Uint32Value:
		return stringRow(maskStr(strconv.FormatUint(uint64(k.Uint32Value), 10)))
	case *v1pb.RowValue_Uint64Value:
		return stringRow(maskStr(strconv.FormatUint(k.Uint64Value, 10)))
	case *v1pb.RowValue_FloatValue:
		return stringRow(maskStr(strconv.FormatFloat(float64(k.FloatValue), 'f', -1, 32)))
	case *v1pb.RowValue_DoubleValue:
		return stringRow(maskStr(strconv.FormatFloat(k.DoubleValue, 'f', -1, 64)))
	case *v1pb.RowValue_TimestampValue:
		return stringRow(maskStr(k.TimestampValue.GetGoogleTimestamp().AsTime().Format("2006-01-02 15:04:05.000000")))
	case *v1pb.RowValue_TimestampTzValue:
		t := k.TimestampTzValue.GetGoogleTimestamp().AsTime()
		z := time.FixedZone(k.TimestampTzValue.GetZone(), int(k.TimestampTzValue.GetOffset()))
		return stringRow(maskStr(t.In(z).Format(time.RFC3339Nano)))
	default:
		return nil
	}
}

func maskProtoValue(m Masker, value *structpb.Value) *structpb.Value {
	if value == nil || !MasksValues(m) {
		return proto.CloneOf(value)
	}
	maskScalar := func(rv *v1pb.RowValue) *structpb.Value {
		return structpb.NewStringValue(m.Mask(rv).GetStringValue())
	}
	switch k := value.Kind.(type) {
	case *structpb.Value_NullValue:
		return maskScalar(&v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{NullValue: k.NullValue}})
	case *structpb.Value_NumberValue:
		return maskScalar(&v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: k.NumberValue}})
	case *structpb.Value_StringValue:
		return maskScalar(stringRow(k.StringValue))
	case *structpb.Value_BoolValue:
		return maskScalar(&v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: k.BoolValue}})
	case *structpb.Value_StructValue:
		if k.StructValue == nil {
			return &structpb.Value{Kind: &structpb.Value_StructValue{}}
		}
		fields := make(map[string]*structpb.Value, len(k.StructValue.Fields))
		for name, field := range k.StructValue.Fields {
			fields[name] = maskProtoValue(m, field)
		}
		return &structpb.Value{Kind: &structpb.Value_StructValue{StructValue: &structpb.Struct{Fields: fields}}}
	case *structpb.Value_ListValue:
		if k.ListValue == nil {
			return &structpb.Value{Kind: &structpb.Value_ListValue{}}
		}
		vals := make([]*structpb.Value, len(k.ListValue.Values))
		for i, elem := range k.ListValue.Values {
			vals[i] = maskProtoValue(m, elem)
		}
		return &structpb.Value{Kind: &structpb.Value_ListValue{ListValue: &structpb.ListValue{Values: vals}}}
	default:
		return nil
	}
}

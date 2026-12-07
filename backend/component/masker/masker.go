package masker

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// MaskData is the data to be masked.
type MaskData struct {
	// Data is the data to be masked.
	Data *v1pb.RowValue
}

// Masker is the interface that masks the data.
type Masker interface {
	Mask(data *MaskData) *v1pb.RowValue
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

// MasksValues reports whether m can change a value. A nil masker, NoneMasker,
// a range masker with no slice, and an outer masker with zero prefix and suffix
// lengths return every value unchanged.
func MasksValues(m Masker) bool {
	if m == nil {
		return false
	}
	switch m := m.(type) {
	case *NoneMasker:
		return false
	case *RangeMasker:
		return m.enableMask()
	case *InnerOuterMasker:
		return m.enableMask()
	default:
		return true
	}
}

// MasksEveryValue reports whether m is a full mask, the only masker that hides
// every value: it puts its substitution in place of each value, NULL included.
func MasksEveryValue(m Masker) bool {
	_, full := m.(*FullMasker)
	return full
}

// NoneMasker is the masker that does not mask the data.
type NoneMasker struct{}

// NewNoneMasker returns a new NoneMasker.
func NewNoneMasker() *NoneMasker {
	return &NoneMasker{}
}

// Mask implements Masker.Mask.
func (*NoneMasker) Mask(data *MaskData) *v1pb.RowValue {
	return noneMask(data)
}

// Equal implements Masker.Equal.
func (*NoneMasker) Equal(other Masker) bool {
	_, ok := other.(*NoneMasker)
	return ok
}

func noneMask(data *MaskData) *v1pb.RowValue {
	return data.Data
}

// FullMasker is the masker that masks the data with `substitution`.
type FullMasker struct {
	substitution string
}

// NewFullMasker returns a new FullMasker. An empty substitution defaults to DefaultFullMaskSubstitution.
func NewFullMasker(substitution string) *FullMasker {
	if substitution == "" {
		substitution = DefaultFullMaskSubstitution
	}
	return &FullMasker{
		substitution: substitution,
	}
}

// DefaultFullMaskSubstitution is what a full mask puts in place of a value when
// no substitution is configured. It is the one mask output fixed in code rather
// than chosen by an admin or derived from the value, which is what lets
// maskedWriteRefusal recognize it.
const DefaultFullMaskSubstitution = "******"

// NewDefaultFullMasker returns a new FullMasker with default substitution(`******`).
func NewDefaultFullMasker() *FullMasker {
	return &FullMasker{
		substitution: DefaultFullMaskSubstitution,
	}
}

// Mask implements Masker.Mask.
func (m *FullMasker) Mask(*MaskData) *v1pb.RowValue {
	sub := m.substitution
	if sub == "" {
		sub = DefaultFullMaskSubstitution
	}
	return &v1pb.RowValue{
		Kind: &v1pb.RowValue_StringValue{
			StringValue: sub,
		},
	}
}

// Equal implements Masker.Equal.
func (m *FullMasker) Equal(other Masker) bool {
	o, ok := other.(*FullMasker)
	if !ok {
		return false
	}
	subA := m.substitution
	if subA == "" {
		subA = DefaultFullMaskSubstitution
	}
	subB := o.substitution
	if subB == "" {
		subB = DefaultFullMaskSubstitution
	}
	return subA == subB
}

type MaskRangeSlice struct {
	// Start is the start index of the range.
	Start int32
	// End is the end index of the range.
	End int32
	// Substitution is the substitution string.
	Substitution string
}

// RangeMasker is the masker that masks the left and right quarters with "**".
type RangeMasker struct {
	// MaskRangeSlice is the slice of the range to be masked.
	MaskRangeSlice []*MaskRangeSlice
}

// NewRangeMasker returns a new RangeMasker.
func NewRangeMasker(maskRangeSlice []*MaskRangeSlice) *RangeMasker {
	return &RangeMasker{
		MaskRangeSlice: maskRangeSlice,
	}
}

// Equal implements Masker.Equal.
func (m *RangeMasker) Equal(other Masker) bool {
	o, ok := other.(*RangeMasker)
	if !ok || len(m.MaskRangeSlice) != len(o.MaskRangeSlice) {
		return false
	}
	for i := range m.MaskRangeSlice {
		a, b := m.MaskRangeSlice[i], o.MaskRangeSlice[i]
		if (a == nil) != (b == nil) {
			return false
		}
		if a != nil && *a != *b {
			return false
		}
	}
	return true
}

func (m *RangeMasker) enableMask() bool {
	return len(m.MaskRangeSlice) > 0
}

func getValidRangeValue(length, val int32) int32 {
	if val >= 0 {
		return val
	}
	resp := length + val + 1
	if resp < 0 {
		return 0
	}
	return resp
}

func (m *RangeMasker) formatRanges(maxLength int32) []*MaskRangeSlice {
	// Merge the overlapping ranges.
	var mergedMaskRangeSlice []*MaskRangeSlice

	for _, maskRange := range m.MaskRangeSlice {
		start := getValidRangeValue(maxLength, maskRange.Start)
		end := getValidRangeValue(maxLength, maskRange.End)

		if start > end {
			end = start + 1
		}

		if len(mergedMaskRangeSlice) == 0 {
			mergedMaskRangeSlice = append(mergedMaskRangeSlice, &MaskRangeSlice{
				Start:        start,
				End:          end,
				Substitution: maskRange.Substitution,
			})
			continue
		}
		lastMaskRange := mergedMaskRangeSlice[len(mergedMaskRangeSlice)-1]
		if lastMaskRange.End >= start {
			mergedMaskRangeSlice[len(mergedMaskRangeSlice)-1].End = end
		} else {
			mergedMaskRangeSlice = append(mergedMaskRangeSlice, &MaskRangeSlice{
				Start:        start,
				End:          end,
				Substitution: maskRange.Substitution,
			})
		}
	}

	slices.SortStableFunc(mergedMaskRangeSlice, func(a, b *MaskRangeSlice) int {
		if a.Start < b.Start {
			return -1
		} else if a.Start > b.Start {
			return 1
		}
		return 0
	})

	return mergedMaskRangeSlice
}

// Mask implements Masker.Mask.
func (m *RangeMasker) Mask(data *MaskData) *v1pb.RowValue {
	if !m.enableMask() {
		return noneMask(data)
	}

	fRune := func(s []rune) []rune {
		maskRangeSlice := m.formatRanges(int32(len(s)))

		var ret []rune
		prevEnd := 0
		for _, maskRange := range maskRangeSlice {
			// First, append the unmasked part.
			begin, end := prevEnd, int(maskRange.Start)
			if begin >= len(s) {
				// If the begin index is out of range, we should stop the masking.
				break
			}
			// To avoid the panic of slice out of range when end is greater than len(s).
			if end > len(s) {
				end = len(s)
			}
			ret = append(ret, s[begin:end]...)
			// If the end index is out of range, we should stop the masking.
			if end == len(s) {
				prevEnd = end
				break
			}
			// Second, append the masked part.
			ret = append(ret, []rune(maskRange.Substitution)...)

			// Goto the next unmasked part start index.
			end = min(len(s), int(maskRange.End))
			prevEnd = end
		}
		if prevEnd < len(s) {
			ret = append(ret, s[prevEnd:]...)
		}
		return ret
	}

	fBytes := func(s []byte) []byte {
		maskRangeSlice := m.formatRanges(int32(len(s)))

		var ret []byte
		prevEnd := 0
		for _, maskRange := range maskRangeSlice {
			// First, append the unmasked part.
			begin, end := prevEnd, int(maskRange.Start)
			if begin >= len(s) {
				// If the begin index is out of range, we should stop the masking.
				break
			}
			// To avoid the panic of slice out of range when end is greater than len(s).
			if end > len(s) {
				end = len(s)
			}
			ret = append(ret, s[begin:end]...)
			// If the end index is out of range, we should stop the masking.
			if end == len(s) {
				prevEnd = end
				break
			}
			// Second, append the masked part.
			ret = append(ret, []byte(maskRange.Substitution)...)

			// Goto the next unmasked part start index.
			end = min(len(s), int(maskRange.End))
			prevEnd = end
		}
		if prevEnd < len(s) {
			ret = append(ret, s[prevEnd:]...)
		}
		return ret
	}

	switch kind := data.Data.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		if kind.NullValue == structpb.NullValue_NULL_VALUE {
			return &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: DefaultFullMaskSubstitution,
				},
			}
		}
	case *v1pb.RowValue_BoolValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: DefaultFullMaskSubstitution,
			},
		}
	case *v1pb.RowValue_BytesValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_BytesValue{
				BytesValue: fBytes(kind.BytesValue),
			},
		}
	case *v1pb.RowValue_DoubleValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64)))),
			},
		}
	case *v1pb.RowValue_FloatValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 64)))),
			},
		}
	case *v1pb.RowValue_Int32Value:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatInt(int64(kind.Int32Value), 10)))),
			},
		}
	case *v1pb.RowValue_Int64Value:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatInt(kind.Int64Value, 10)))),
			},
		}
	case *v1pb.RowValue_StringValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(kind.StringValue))),
			},
		}
	case *v1pb.RowValue_Uint32Value:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatUint(uint64(kind.Uint32Value), 10)))),
			},
		}
	case *v1pb.RowValue_Uint64Value:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(strconv.FormatUint(kind.Uint64Value, 10)))),
			},
		}
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_ValueValue{
				ValueValue: maskProtoValue(m, kind.ValueValue),
			},
		}
	case *v1pb.RowValue_TimestampValue:
		s := kind.TimestampValue.GoogleTimestamp.AsTime().Format("2006-01-02 15:04:05.000000")
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(s))),
			},
		}
	case *v1pb.RowValue_TimestampTzValue:
		t := kind.TimestampTzValue.GoogleTimestamp.AsTime()
		z := time.FixedZone(kind.TimestampTzValue.GetZone(), int(kind.TimestampTzValue.GetOffset()))
		s := t.In(z).Format(time.RFC3339Nano)
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(fRune([]rune(s))),
			},
		}
	default:
	}
	return nil
}

// DefaultRangeMasker is the masker that masks the left and right quarters with "**".
type DefaultRangeMasker struct{}

// NewDefaultRangeMasker returns a new DefaultRangeMasker.
func NewDefaultRangeMasker() *DefaultRangeMasker {
	return &DefaultRangeMasker{}
}

// Equal implements Masker.Equal.
func (*DefaultRangeMasker) Equal(other Masker) bool {
	_, ok := other.(*DefaultRangeMasker)
	return ok
}

// Mask implements Masker.Mask.
func (*DefaultRangeMasker) Mask(data *MaskData) *v1pb.RowValue {
	paddingAsterisk := func(t string) string {
		return fmt.Sprintf("**%s**", t)
	}
	var stringValue string
	switch kind := data.Data.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		if kind.NullValue == structpb.NullValue_NULL_VALUE {
			return &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: DefaultFullMaskSubstitution,
				},
			}
		}
	case *v1pb.RowValue_BoolValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: DefaultFullMaskSubstitution,
			},
		}
	case *v1pb.RowValue_BytesValue:
		bytesValue := append([]byte{'*', '*'}, middle([]byte(kind.BytesValue))...)
		bytesValue = append(bytesValue, []byte{'*', '*'}...)
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_BytesValue{
				BytesValue: bytesValue,
			},
		}
	case *v1pb.RowValue_DoubleValue:
		stringValue = string(middle([]byte(strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64))))
	case *v1pb.RowValue_FloatValue:
		stringValue = string(middle([]byte(strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 64))))
	case *v1pb.RowValue_Int32Value:
		stringValue = string(middle([]byte(strconv.FormatInt(int64(kind.Int32Value), 10))))
	case *v1pb.RowValue_Int64Value:
		stringValue = string(middle([]byte(strconv.FormatInt(kind.Int64Value, 10))))
	case *v1pb.RowValue_StringValue:
		stringValue = string(middle([]rune(kind.StringValue)))
	case *v1pb.RowValue_Uint32Value:
		stringValue = string(middle([]byte(strconv.FormatUint(uint64(kind.Uint32Value), 10))))
	case *v1pb.RowValue_Uint64Value:
		stringValue = string(middle([]byte(strconv.FormatUint(kind.Uint64Value, 10))))
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_ValueValue{
				ValueValue: maskProtoValue(&DefaultRangeMasker{}, kind.ValueValue),
			},
		}
	case *v1pb.RowValue_TimestampValue:
		s := kind.TimestampValue.GoogleTimestamp.AsTime().Format("2006-01-02 15:04:05.000000")
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string((middle([]byte(s)))),
			},
		}
	case *v1pb.RowValue_TimestampTzValue:
		t := kind.TimestampTzValue.GoogleTimestamp.AsTime()
		z := time.FixedZone(kind.TimestampTzValue.GetZone(), int(kind.TimestampTzValue.GetOffset()))
		s := t.In(z).Format(time.RFC3339Nano)
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(middle([]byte(s))),
			},
		}
	default:
	}

	return &v1pb.RowValue{
		Kind: &v1pb.RowValue_StringValue{
			StringValue: paddingAsterisk(stringValue),
		},
	}
}

// middle will get the middle part of the given slice.
func middle[T ~byte | ~rune](str []T) []T {
	if len(str) == 0 || len(str) == 1 {
		return []T{}
	}
	if len(str) == 2 || len(str) == 3 {
		return str[len(str)/2 : len(str)/2+1]
	}

	if len(str)%4 != 0 {
		str = str[:len(str)/4*4]
	}

	var ret []T
	ret = append(ret, str[len(str)/4:len(str)/2]...)
	ret = append(ret, str[len(str)/2:len(str)/4*3]...)
	return ret
}

// MD5Masker is the masker that masks the data with their MD5 hash.
type MD5Masker struct {
	salt string
}

// NewMD5Masker returns a new MD5Masker.
func NewMD5Masker(salt string) *MD5Masker {
	return &MD5Masker{
		salt: salt,
	}
}

// Equal implements Masker.Equal.
func (m *MD5Masker) Equal(other Masker) bool {
	o, ok := other.(*MD5Masker)
	if !ok {
		return false
	}
	return m.salt == o.salt
}

// Mask implements Masker.Mask.
func (m *MD5Masker) Mask(data *MaskData) *v1pb.RowValue {
	f := func(s string) string {
		h := md5.New()
		if _, err := h.Write([]byte(s + m.salt)); err != nil {
			slog.Error("Failed to write to md5 hash: %v", log.BBError(err))
		}
		return fmt.Sprintf("%x", h.Sum(nil))
	}

	var stringValue string
	switch kind := data.Data.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		if kind.NullValue == structpb.NullValue_NULL_VALUE {
			return &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: DefaultFullMaskSubstitution,
				},
			}
		}
	case *v1pb.RowValue_BoolValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: DefaultFullMaskSubstitution,
			},
		}
	case *v1pb.RowValue_BytesValue:
		stringValue = f(string(kind.BytesValue))
	case *v1pb.RowValue_DoubleValue:
		stringValue = f(strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64))
	case *v1pb.RowValue_FloatValue:
		stringValue = f(strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 64))
	case *v1pb.RowValue_Int32Value:
		stringValue = f(strconv.FormatInt(int64(kind.Int32Value), 10))
	case *v1pb.RowValue_Int64Value:
		stringValue = f(strconv.FormatInt(kind.Int64Value, 10))
	case *v1pb.RowValue_StringValue:
		stringValue = f(kind.StringValue)
	case *v1pb.RowValue_Uint32Value:
		stringValue = f(strconv.FormatUint(uint64(kind.Uint32Value), 10))
	case *v1pb.RowValue_Uint64Value:
		stringValue = f(strconv.FormatUint(kind.Uint64Value, 10))
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_ValueValue{
				ValueValue: maskProtoValue(m, kind.ValueValue),
			},
		}
	case *v1pb.RowValue_TimestampValue:
		s := kind.TimestampValue.GoogleTimestamp.AsTime().Format("2006-01-02 15:04:05.000000")
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: f(s),
			},
		}
	case *v1pb.RowValue_TimestampTzValue:
		t := kind.TimestampTzValue.GoogleTimestamp.AsTime()
		z := time.FixedZone(kind.TimestampTzValue.GetZone(), int(kind.TimestampTzValue.GetOffset()))
		s := t.In(z).Format(time.RFC3339Nano)
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: f(s),
			},
		}
	default:
	}

	return &v1pb.RowValue{
		Kind: &v1pb.RowValue_StringValue{
			StringValue: stringValue,
		},
	}
}

// SHA256Masker masks values with their lowercase hex-encoded SHA-256 digest
// using a per-query random salt.
type SHA256Masker struct {
	salt []byte
}

// NewSHA256Masker returns a new SHA256Masker using a copy of salt.
func NewSHA256Masker(salt []byte) *SHA256Masker {
	copied := make([]byte, len(salt))
	copy(copied, salt)
	return &SHA256Masker{
		salt: copied,
	}
}

// Equal implements Masker.Equal.
func (m *SHA256Masker) Equal(other Masker) bool {
	o, ok := other.(*SHA256Masker)
	if !ok {
		return false
	}
	return bytes.Equal(m.salt, o.salt)
}

// Mask implements Masker.Mask.
func (m *SHA256Masker) Mask(data *MaskData) *v1pb.RowValue {
	f := func(s string) string {
		h := sha256.New()
		_, _ = h.Write(m.salt)
		_, _ = h.Write([]byte(s))
		return fmt.Sprintf("%x", h.Sum(nil))
	}

	var stringValue string
	switch kind := data.Data.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		if kind.NullValue == structpb.NullValue_NULL_VALUE {
			return &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: DefaultFullMaskSubstitution,
				},
			}
		}
	case *v1pb.RowValue_BoolValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: DefaultFullMaskSubstitution,
			},
		}
	case *v1pb.RowValue_BytesValue:
		stringValue = f(string(kind.BytesValue))
	case *v1pb.RowValue_DoubleValue:
		stringValue = f(strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64))
	case *v1pb.RowValue_FloatValue:
		stringValue = f(strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 64))
	case *v1pb.RowValue_Int32Value:
		stringValue = f(strconv.FormatInt(int64(kind.Int32Value), 10))
	case *v1pb.RowValue_Int64Value:
		stringValue = f(strconv.FormatInt(kind.Int64Value, 10))
	case *v1pb.RowValue_StringValue:
		stringValue = f(kind.StringValue)
	case *v1pb.RowValue_Uint32Value:
		stringValue = f(strconv.FormatUint(uint64(kind.Uint32Value), 10))
	case *v1pb.RowValue_Uint64Value:
		stringValue = f(strconv.FormatUint(kind.Uint64Value, 10))
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_ValueValue{
				ValueValue: maskProtoValue(m, kind.ValueValue),
			},
		}
	case *v1pb.RowValue_TimestampValue:
		s := kind.TimestampValue.GoogleTimestamp.AsTime().Format("2006-01-02 15:04:05.000000")
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: f(s),
			},
		}
	case *v1pb.RowValue_TimestampTzValue:
		t := kind.TimestampTzValue.GoogleTimestamp.AsTime()
		z := time.FixedZone(kind.TimestampTzValue.GetZone(), int(kind.TimestampTzValue.GetOffset()))
		s := t.In(z).Format(time.RFC3339Nano)
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: f(s),
			},
		}
	default:
	}

	return &v1pb.RowValue{
		Kind: &v1pb.RowValue_StringValue{
			StringValue: stringValue,
		},
	}
}

func rowValueToProtoValue(res *v1pb.RowValue) *structpb.Value {
	if res == nil {
		return nil
	}
	switch k := res.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		return &structpb.Value{
			Kind: &structpb.Value_NullValue{
				NullValue: k.NullValue,
			},
		}
	case *v1pb.RowValue_DoubleValue:
		return structpb.NewNumberValue(k.DoubleValue)
	case *v1pb.RowValue_FloatValue:
		return structpb.NewNumberValue(float64(k.FloatValue))
	case *v1pb.RowValue_Int32Value:
		return structpb.NewNumberValue(float64(k.Int32Value))
	case *v1pb.RowValue_Int64Value:
		return structpb.NewNumberValue(float64(k.Int64Value))
	case *v1pb.RowValue_Uint32Value:
		return structpb.NewNumberValue(float64(k.Uint32Value))
	case *v1pb.RowValue_Uint64Value:
		return structpb.NewNumberValue(float64(k.Uint64Value))
	case *v1pb.RowValue_StringValue:
		return structpb.NewStringValue(k.StringValue)
	case *v1pb.RowValue_BoolValue:
		return structpb.NewBoolValue(k.BoolValue)
	case *v1pb.RowValue_ValueValue:
		return k.ValueValue
	default:
		return nil
	}
}

func maskProtoValue(m Masker, value *structpb.Value) *structpb.Value {
	if value == nil {
		return nil
	}
	switch kindValue := value.Kind.(type) {
	case *structpb.Value_NullValue:
		return rowValueToProtoValue(m.Mask(&MaskData{
			Data: &v1pb.RowValue{
				Kind: &v1pb.RowValue_NullValue{
					NullValue: kindValue.NullValue,
				},
			},
		}))
	case *structpb.Value_NumberValue:
		return rowValueToProtoValue(m.Mask(&MaskData{
			Data: &v1pb.RowValue{
				Kind: &v1pb.RowValue_DoubleValue{
					DoubleValue: kindValue.NumberValue,
				},
			},
		}))
	case *structpb.Value_StringValue:
		return rowValueToProtoValue(m.Mask(&MaskData{
			Data: &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: kindValue.StringValue,
				},
			},
		}))
	case *structpb.Value_BoolValue:
		return rowValueToProtoValue(m.Mask(&MaskData{
			Data: &v1pb.RowValue{
				Kind: &v1pb.RowValue_BoolValue{
					BoolValue: kindValue.BoolValue,
				},
			},
		}))
	case *structpb.Value_StructValue:
		v := proto.CloneOf(value)
		//nolint
		f := v.Kind.(*structpb.Value_StructValue)
		if f.StructValue != nil {
			for field, value := range f.StructValue.Fields {
				f.StructValue.Fields[field] = maskProtoValue(m, value)
			}
		}
		return v
	case *structpb.Value_ListValue:
		v := proto.CloneOf(value)
		//nolint
		l := v.Kind.(*structpb.Value_ListValue)
		if l.ListValue != nil {
			for i, value := range l.ListValue.Values {
				l.ListValue.Values[i] = maskProtoValue(m, value)
			}
		}
		return v
	}
	return nil
}

func NewInnerOuterMasker(storeMaskerType storepb.Algorithm_InnerOuterMask_MaskType, prefixLen, suffixLen int32, substitution string) (*InnerOuterMasker, error) {
	var maskerType int32
	switch storeMaskerType {
	case storepb.Algorithm_InnerOuterMask_INNER:
		maskerType = InnerOuterMaskerTypeInner
	case storepb.Algorithm_InnerOuterMask_OUTER:
		maskerType = InnerOuterMaskerTypeOuter
	default:
		return nil, errors.Errorf("invalid masker type %s", storeMaskerType)
	}

	if substitution == "" {
		substitution = "*"
	}

	return &InnerOuterMasker{
		maskerType:   int32(maskerType),
		prefixLen:    prefixLen,
		suffixLen:    suffixLen,
		substitution: substitution,
	}, nil
}

type InnerOuterMaskerType = int32

const (
	InnerOuterMaskerTypeInner InnerOuterMaskerType = 1
	InnerOuterMaskerTypeOuter InnerOuterMaskerType = 2
)

type InnerOuterMasker struct {
	prefixLen    int32
	suffixLen    int32
	maskerType   InnerOuterMaskerType
	substitution string
}

func (m *InnerOuterMasker) enableMask() bool {
	return m.maskerType != InnerOuterMaskerTypeOuter || m.prefixLen != 0 || m.suffixLen != 0
}

// Mask implements Masker.
func (m *InnerOuterMasker) Mask(data *MaskData) *v1pb.RowValue {
	if !m.enableMask() {
		return noneMask(data)
	}
	unmaskedData := ""
	isDataNullOrBool := false
	switch kind := data.Data.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		isDataNullOrBool = true
	case *v1pb.RowValue_BoolValue:
		isDataNullOrBool = true
	case *v1pb.RowValue_BytesValue:
		unmaskedData = string(kind.BytesValue)
	case *v1pb.RowValue_DoubleValue:
		unmaskedData = strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64)
	case *v1pb.RowValue_FloatValue:
		unmaskedData = strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 64)
	case *v1pb.RowValue_Int32Value:
		unmaskedData = strconv.FormatInt(int64(kind.Int32Value), 10)
	case *v1pb.RowValue_Int64Value:
		unmaskedData = strconv.FormatInt(kind.Int64Value, 10)
	case *v1pb.RowValue_StringValue:
		unmaskedData = kind.StringValue
	case *v1pb.RowValue_Uint32Value:
		unmaskedData = strconv.FormatUint(uint64(kind.Uint32Value), 10)
	case *v1pb.RowValue_Uint64Value:
		unmaskedData = strconv.FormatUint(kind.Uint64Value, 10)
	case *v1pb.RowValue_ValueValue:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_ValueValue{
				ValueValue: maskProtoValue(m, kind.ValueValue),
			},
		}
	case *v1pb.RowValue_TimestampValue:
		s := kind.TimestampValue.GoogleTimestamp.AsTime().Format("2006-01-02 15:04:05.000000")
		unmaskedData = s
	case *v1pb.RowValue_TimestampTzValue:
		t := kind.TimestampTzValue.GoogleTimestamp.AsTime()
		z := time.FixedZone(kind.TimestampTzValue.GetZone(), int(kind.TimestampTzValue.GetOffset()))
		s := t.In(z).Format(time.RFC3339Nano)
		unmaskedData = s
	default:
	}
	if isDataNullOrBool {
		sub := strings.Repeat(m.substitution, 6)
		if sub == "" {
			sub = DefaultFullMaskSubstitution
		}
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: sub,
			},
		}
	}

	runes := []rune(unmaskedData)
	// Fall back to full mask whenever margins are negative, cover the entire value,
	// or the mask type is unknown, so plaintext is never leaked.
	if m.isMarginNegative() || int64(m.prefixLen)+int64(m.suffixLen) >= int64(len(runes)) {
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: DefaultFullMaskSubstitution,
			},
		}
	}

	var maskedData string
	switch m.maskerType {
	case InnerOuterMaskerTypeInner:
		maskedData = m.maskInner(runes)
	case InnerOuterMaskerTypeOuter:
		maskedData = m.maskOuter(runes)
	default:
		maskedData = DefaultFullMaskSubstitution
	}

	return &v1pb.RowValue{
		Kind: &v1pb.RowValue_StringValue{
			StringValue: maskedData,
		},
	}
}

// Equal implements Masker.Equal.
func (m *InnerOuterMasker) Equal(other Masker) bool {
	o, ok := other.(*InnerOuterMasker)
	if !ok {
		return false
	}
	return m.prefixLen == o.prefixLen &&
		m.suffixLen == o.suffixLen &&
		m.maskerType == o.maskerType &&
		m.substitution == o.substitution
}

func (m *InnerOuterMasker) isMarginNegative() bool {
	return m.prefixLen < 0 || m.suffixLen < 0
}

func (m *InnerOuterMasker) maskInner(data []rune) string {
	maskedData := ""
	maxSuffixLen := len(data) - int(m.prefixLen)
	if maskLen := maxSuffixLen - int(m.suffixLen); maskLen > 0 {
		builder := strings.Builder{}
		if _, err := builder.WriteString(string(data[:m.prefixLen])); err != nil {
			return ""
		}
		if _, err := builder.WriteString(strings.Repeat(m.substitution, maskLen)); err != nil {
			return ""
		}
		if _, err := builder.WriteString(string(data[m.prefixLen+int32(maskLen):])); err != nil {
			return ""
		}
		maskedData = builder.String()
	} else {
		maskedData = string(data)
	}
	return maskedData
}

func (m *InnerOuterMasker) maskOuter(data []rune) string {
	maskedData := ""
	maxSuffixLen := len(data) - int(m.prefixLen)
	if dataLen := maxSuffixLen - int(m.suffixLen); dataLen > 0 {
		builder := strings.Builder{}
		dataStartIdx := m.prefixLen
		dataEndIdx := m.prefixLen + int32(dataLen)
		if _, err := builder.WriteString(strings.Repeat(m.substitution, int(m.prefixLen))); err != nil {
			return ""
		}
		if _, err := builder.WriteString(string(data[dataStartIdx:dataEndIdx])); err != nil {
			return ""
		}
		if _, err := builder.WriteString(strings.Repeat(m.substitution, int(m.suffixLen))); err != nil {
			return ""
		}
		maskedData = builder.String()
	} else {
		maskedData = strings.Repeat(m.substitution, len(data))
	}
	return maskedData
}

var _ Masker = (*InnerOuterMasker)(nil)

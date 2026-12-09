package masker

import (
	"fmt"
	"slices"

	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

const (
	DefaultSemanticTypeID        = "bb.default"
	DefaultPartialSemanticTypeID = "bb.default-partial"

	EmailSemanticTypeID       = "bb.email"
	PhoneSemanticTypeID       = "bb.phone"
	PersonNameSemanticTypeID  = "bb.person_name"
	AddressSemanticTypeID     = "bb.address"
	BirthDateSemanticTypeID   = "bb.birth_date"
	NationalIDSemanticTypeID  = "bb.national_id"
	CreditCardSemanticTypeID  = "bb.credit_card"
	BankAccountSemanticTypeID = "bb.bank_account"
	IPAddressSemanticTypeID   = "bb.ip_address"
	SecretSemanticTypeID      = "bb.secret"
	SensitiveSemanticTypeID   = "bb.sensitive"
)

var builtinTypeTemplates = []*storepb.SemanticTypeSetting_SemanticType{
	{Id: EmailSemanticTypeID, Title: "Email"},
	{Id: PhoneSemanticTypeID, Title: "Phone"},
	{Id: PersonNameSemanticTypeID, Title: "Person Name"},
	{Id: AddressSemanticTypeID, Title: "Address"},
	{Id: BirthDateSemanticTypeID, Title: "Birth Date"},
	{Id: NationalIDSemanticTypeID, Title: "National ID"},
	{Id: CreditCardSemanticTypeID, Title: "Credit Card"},
	{Id: BankAccountSemanticTypeID, Title: "Bank Account"},
	{Id: IPAddressSemanticTypeID, Title: "IP Address"},
	{Id: SecretSemanticTypeID, Title: "Secret"},
	{Id: SensitiveSemanticTypeID, Title: "Sensitive"},
	{Id: DefaultSemanticTypeID, Title: "Default", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}},
	{Id: DefaultPartialSemanticTypeID, Title: "Default Partial", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{}}}},
}

// IsBuiltinSemanticTypeID reports whether id is a reserved built-in semantic type ID.
func IsBuiltinSemanticTypeID(id string) bool {
	return slices.ContainsFunc(builtinTypeTemplates, func(t *storepb.SemanticTypeSetting_SemanticType) bool { return t.Id == id })
}

// IsLegacyBuiltinSemanticTypeID reports whether id is a legacy built-in carrying an embedded algorithm.
func IsLegacyBuiltinSemanticTypeID(id string) bool {
	return id == DefaultSemanticTypeID || id == DefaultPartialSemanticTypeID
}

// WithBuiltinSemanticTypes returns stored custom types followed by built-in types,
// dropping any stored entry that collides with a built-in ID.
func WithBuiltinSemanticTypes(stored []*storepb.SemanticTypeSetting_SemanticType) []*storepb.SemanticTypeSetting_SemanticType {
	builtins := builtinSemanticTypes()
	types := make([]*storepb.SemanticTypeSetting_SemanticType, 0, len(stored)+len(builtins))
	for _, st := range stored {
		if !IsBuiltinSemanticTypeID(st.GetId()) {
			types = append(types, st)
		}
	}
	return append(types, builtins...)
}

func builtinSemanticTypes() []*storepb.SemanticTypeSetting_SemanticType {
	out := make([]*storepb.SemanticTypeSetting_SemanticType, len(builtinTypeTemplates))
	for i, tmpl := range builtinTypeTemplates {
		out[i] = proto.CloneOf(tmpl)
	}
	return out
}

func defaultInnerRule(id, title, semanticType string, prefix int32) *storepb.MaskingRulePolicy_MaskingRule {
	return &storepb.MaskingRulePolicy_MaskingRule{
		Id:        id,
		Condition: &expr.Expr{Title: title, Expression: fmt.Sprintf(`resource.semantic_type == %q`, semanticType)},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
			Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: prefix, SuffixLen: 4, Substitution: "*",
		}}},
	}
}

// DefaultMaskingRules returns the default workspace MaskingRulePolicy rules seeded for new workspaces.
func DefaultMaskingRules() []*storepb.MaskingRulePolicy_MaskingRule {
	return []*storepb.MaskingRulePolicy_MaskingRule{
		defaultInnerRule("bb-default-email", "Mask Email", EmailSemanticTypeID, 2),
		defaultInnerRule("bb-default-phone", "Mask Phone", PhoneSemanticTypeID, 0),
		defaultInnerRule("bb-default-credit-card", "Mask Credit Card", CreditCardSemanticTypeID, 0),
		defaultInnerRule("bb-default-bank-account", "Mask Bank Account", BankAccountSemanticTypeID, 0),
		{
			Id:        "bb-default-semantic-type",
			Condition: &expr.Expr{Title: "Mask All Tagged Columns", Expression: `resource.semantic_type != ""`},
			Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: DefaultFullMaskSubstitution}}},
		},
	}
}

// ForSemanticType returns the masker that semanticType applies to a column.
func ForSemanticType(semanticType *storepb.SemanticTypeSetting_SemanticType, querySalt []byte) (Masker, error) {
	switch semanticType.GetId() {
	case DefaultSemanticTypeID:
		return NewDefaultFullMasker(), nil
	case DefaultPartialSemanticTypeID:
		return defaultRangeMasker{}, nil
	default:
		return ForAlgorithm(semanticType.GetAlgorithm(), querySalt)
	}
}

// ForAlgorithm returns the masker that algorithm configures. No algorithm masks nothing.
func ForAlgorithm(algorithm *storepb.Algorithm, querySalt []byte) (Masker, error) {
	switch m := algorithm.GetMask().(type) {
	case *storepb.Algorithm_FullMask_:
		return newFullMasker(m.FullMask.GetSubstitution()), nil
	case *storepb.Algorithm_RangeMask_:
		raw := m.RangeMask.GetSlices()
		out := make([]rangeSlice, len(raw))
		for i, sl := range raw {
			out[i] = rangeSlice{start: sl.GetStart(), end: sl.GetEnd(), sub: sl.GetSubstitution()}
		}
		return &rangeMasker{slices: out}, nil
	case *storepb.Algorithm_Md5Mask:
		return &hashMasker{sha256: false, salt: m.Md5Mask.GetSalt()}, nil
	case *storepb.Algorithm_InnerOuterMask_:
		io := m.InnerOuterMask
		return newInnerOuterMasker(io.GetType(), io.GetPrefixLen(), io.GetSuffixLen(), io.GetSubstitution())
	case *storepb.Algorithm_Sha256Mask:
		return &hashMasker{sha256: true, salt: string(querySalt)}, nil
	default:
		return NewNoneMasker(), nil
	}
}

// AlgorithmName names the kind of masking algorithm configures, as masking reasons show it.
func AlgorithmName(algorithm *storepb.Algorithm) string {
	if algorithm == nil {
		return ""
	}
	switch algorithm.Mask.(type) {
	case *storepb.Algorithm_FullMask_:
		return "Full mask"
	case *storepb.Algorithm_RangeMask_:
		return "Partial mask"
	case *storepb.Algorithm_Md5Mask:
		return "Hash (MD5)"
	case *storepb.Algorithm_InnerOuterMask_:
		return "Inner/Outer mask"
	case *storepb.Algorithm_Sha256Mask:
		return "Hash (SHA-256)"
	default:
		return "Unknown"
	}
}

// ValidateRangeSliceBounds validates start and end bounds of a RangeMask slice.
func ValidateRangeSliceBounds(start, end int32) error {
	if (start >= 0) == (end >= 0) && start >= end {
		return errors.Errorf("must have start (%d) less than end (%d)", start, end)
	}
	if start < 0 && end >= 0 {
		return errors.Errorf("cannot have negative start (%d) with non-negative end (%d)", start, end)
	}
	return nil
}

// ValidateAlgorithmWithHint validates a masking algorithm and returns a
// human-readable problem clause and remediation hint when invalid.
func ValidateAlgorithmWithHint(alg *storepb.Algorithm) (problem, hint string) {
	const algHint = "set algorithm.fullMask, algorithm.rangeMask, algorithm.innerOuterMask, or algorithm.sha256Mask"
	if alg == nil || alg.GetMask() == nil {
		return "has no algorithm", algHint
	}
	switch m := alg.GetMask().(type) {
	case *storepb.Algorithm_FullMask_:
		if m.FullMask == nil {
			return "fullMask must be set", algHint
		}
		if len(m.FullMask.GetSubstitution()) > 16 {
			return "fullMask.substitution exceeds the 16-byte limit", "use a substitution of at most 16 bytes, or leave it empty for the default ******"
		}
	case *storepb.Algorithm_RangeMask_:
		if m.RangeMask == nil || len(m.RangeMask.GetSlices()) == 0 {
			return "rangeMask has no slices", "add at least one slice with start, end and substitution, or use fullMask, innerOuterMask, or sha256Mask"
		}
		for j, sl := range m.RangeMask.GetSlices() {
			if sl == nil {
				return fmt.Sprintf("rangeMask slice %d is empty", j+1), "give each slice start, end and substitution"
			}
			if err := ValidateRangeSliceBounds(sl.Start, sl.End); err != nil {
				h := "ensure start is less than end in each rangeMask slice"
				if sl.Start < 0 && sl.End >= 0 {
					h = "use non-negative bounds or negative bounds for both start and end"
				}
				return fmt.Sprintf("rangeMask slice %d %s", j+1, err), h
			}
		}
	case *storepb.Algorithm_InnerOuterMask_:
		io := m.InnerOuterMask
		switch {
		case io == nil:
			return "innerOuterMask must be set", algHint
		case io.Type != storepb.Algorithm_InnerOuterMask_INNER && io.Type != storepb.Algorithm_InnerOuterMask_OUTER:
			return "innerOuterMask.type must be INNER or OUTER", "set innerOuterMask.type to INNER or OUTER"
		case io.PrefixLen < 0 || io.SuffixLen < 0:
			return "innerOuterMask prefixLen and suffixLen must be non-negative", "set prefixLen and suffixLen to 0 or greater"
		case io.Type == storepb.Algorithm_InnerOuterMask_OUTER && io.PrefixLen == 0 && io.SuffixLen == 0:
			return "outer innerOuterMask requires prefixLen or suffixLen greater than 0", "set prefixLen or suffixLen to at least 1, or use INNER or fullMask"
		case io.Substitution == "":
			return "innerOuterMask.substitution cannot be empty", `set innerOuterMask.substitution to a non-empty string of at most 16 bytes (e.g. "*")`
		case len(io.Substitution) > 16:
			return "innerOuterMask.substitution exceeds the 16-byte limit", "use a substitution of at most 16 bytes"
		default:
		}
	case *storepb.Algorithm_Md5Mask:
		if m.Md5Mask == nil {
			return "md5Mask must be set", algHint
		}
	case *storepb.Algorithm_Sha256Mask:
		if m.Sha256Mask == nil {
			return "sha256Mask must be set", algHint
		}
	default:
		return "has an unsupported algorithm", algHint
	}
	return "", ""
}

// ValidateAlgorithm validates a store masking algorithm on new or modified configs.
func ValidateAlgorithm(alg *storepb.Algorithm) error {
	if problem, _ := ValidateAlgorithmWithHint(alg); problem != "" {
		return errors.New(problem)
	}
	return nil
}

// AlgorithmFromV1 converts a v1 API Algorithm proto to a store Algorithm proto,
// preserving nil inner submessages and slice elements so validation rejects them.
func AlgorithmFromV1(a *v1pb.Algorithm) *storepb.Algorithm {
	if a == nil {
		return nil
	}
	out := &storepb.Algorithm{}
	switch m := a.Mask.(type) {
	case *v1pb.Algorithm_FullMask_:
		if m.FullMask != nil {
			out.Mask = &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: m.FullMask.Substitution}}
		} else {
			out.Mask = &storepb.Algorithm_FullMask_{}
		}
	case *v1pb.Algorithm_Md5Mask:
		if m.Md5Mask != nil {
			out.Mask = &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: m.Md5Mask.Salt}}
		} else {
			out.Mask = &storepb.Algorithm_Md5Mask{}
		}
	case *v1pb.Algorithm_RangeMask_:
		if m.RangeMask != nil {
			outSlices := make([]*storepb.Algorithm_RangeMask_Slice, len(m.RangeMask.Slices))
			for i, sl := range m.RangeMask.Slices {
				if sl != nil {
					outSlices[i] = &storepb.Algorithm_RangeMask_Slice{Start: sl.Start, End: sl.End, Substitution: sl.Substitution}
				}
			}
			out.Mask = &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{Slices: outSlices}}
		} else {
			out.Mask = &storepb.Algorithm_RangeMask_{}
		}
	case *v1pb.Algorithm_InnerOuterMask_:
		if io := m.InnerOuterMask; io != nil {
			out.Mask = &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
				PrefixLen: io.PrefixLen, SuffixLen: io.SuffixLen,
				Type: storepb.Algorithm_InnerOuterMask_MaskType(io.Type), Substitution: io.Substitution,
			}}
		} else {
			out.Mask = &storepb.Algorithm_InnerOuterMask_{}
		}
	case *v1pb.Algorithm_Sha256Mask:
		if m.Sha256Mask != nil {
			out.Mask = &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}
		} else {
			out.Mask = &storepb.Algorithm_Sha256Mask{}
		}
	default:
	}
	return out
}

// AlgorithmToV1 converts a store Algorithm proto to a v1 API Algorithm proto.
func AlgorithmToV1(a *storepb.Algorithm) *v1pb.Algorithm {
	if a == nil {
		return nil
	}
	out := &v1pb.Algorithm{}
	switch m := a.Mask.(type) {
	case *storepb.Algorithm_FullMask_:
		out.Mask = &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: m.FullMask.GetSubstitution()}}
	case *storepb.Algorithm_Md5Mask:
		out.Mask = &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: m.Md5Mask.GetSalt()}}
	case *storepb.Algorithm_RangeMask_:
		raw := m.RangeMask.GetSlices()
		outSlices := make([]*v1pb.Algorithm_RangeMask_Slice, 0, len(raw))
		for _, sl := range raw {
			if sl != nil {
				outSlices = append(outSlices, &v1pb.Algorithm_RangeMask_Slice{Start: sl.Start, End: sl.End, Substitution: sl.Substitution})
			}
		}
		out.Mask = &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: outSlices}}
	case *storepb.Algorithm_InnerOuterMask_:
		io := m.InnerOuterMask
		out.Mask = &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			PrefixLen: io.GetPrefixLen(), SuffixLen: io.GetSuffixLen(),
			Type: v1pb.Algorithm_InnerOuterMask_MaskType(io.GetType()), Substitution: io.GetSubstitution(),
		}}
	case *storepb.Algorithm_Sha256Mask:
		out.Mask = &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}
	default:
	}
	return out
}

func SemanticTypeFromV1(t *v1pb.SemanticTypeSetting_SemanticType) *storepb.SemanticTypeSetting_SemanticType {
	if t == nil {
		return nil
	}
	return &storepb.SemanticTypeSetting_SemanticType{
		Id: t.Id, Title: t.Title, Description: t.Description, Algorithm: AlgorithmFromV1(t.Algorithm), Icon: t.Icon,
	}
}

func SemanticTypeSettingFromV1(s *v1pb.SemanticTypeSetting) *storepb.SemanticTypeSetting {
	if s == nil {
		return nil
	}
	out := make([]*storepb.SemanticTypeSetting_SemanticType, len(s.Types))
	for i, t := range s.Types {
		out[i] = SemanticTypeFromV1(t)
	}
	return &storepb.SemanticTypeSetting{Types: out}
}

func SemanticTypeSettingToV1(s *storepb.SemanticTypeSetting) *v1pb.SemanticTypeSetting {
	if s == nil {
		return nil
	}
	out := make([]*v1pb.SemanticTypeSetting_SemanticType, 0, len(s.Types))
	for _, t := range s.Types {
		if t != nil {
			out = append(out, &v1pb.SemanticTypeSetting_SemanticType{
				Id: t.Id, Title: t.Title, Description: t.Description, Algorithm: AlgorithmToV1(t.Algorithm), Icon: t.Icon,
			})
		}
	}
	return &v1pb.SemanticTypeSetting{Types: out}
}

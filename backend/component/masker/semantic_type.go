package masker

import (
	"fmt"

	"google.golang.org/genproto/googleapis/type/expr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// The built-in semantic types' IDs.
const (
	// Legacy built-in semantic types with embedded algorithms.
	DefaultSemanticTypeID        = "bb.default"
	DefaultPartialSemanticTypeID = "bb.default-partial"

	// Built-in entity semantic types without embedded algorithms.
	EmailSemanticTypeID      = "bb.email"
	PhoneSemanticTypeID      = "bb.phone"
	SSNSemanticTypeID        = "bb.ssn"
	CreditCardSemanticTypeID = "bb.credit_card"
	IPAddressSemanticTypeID  = "bb.ip_address"
	FullNameSemanticTypeID   = "bb.full_name"
	AddressSemanticTypeID    = "bb.address"
	BirthDateSemanticTypeID  = "bb.birth_date"
	SecretSemanticTypeID     = "bb.secret"
	SensitiveSemanticTypeID  = "bb.sensitive"
)

// IsBuiltinSemanticTypeID reports whether id is a reserved built-in semantic type ID.
func IsBuiltinSemanticTypeID(id string) bool {
	switch id {
	case DefaultSemanticTypeID,
		DefaultPartialSemanticTypeID,
		EmailSemanticTypeID,
		PhoneSemanticTypeID,
		SSNSemanticTypeID,
		CreditCardSemanticTypeID,
		IPAddressSemanticTypeID,
		FullNameSemanticTypeID,
		AddressSemanticTypeID,
		BirthDateSemanticTypeID,
		SecretSemanticTypeID,
		SensitiveSemanticTypeID:
		return true
	default:
		return false
	}
}

// IsLegacyBuiltinSemanticTypeID reports whether id is one of the legacy v0 built-ins
// that carry an embedded masking algorithm.
func IsLegacyBuiltinSemanticTypeID(id string) bool {
	return id == DefaultSemanticTypeID || id == DefaultPartialSemanticTypeID
}

// WithBuiltinSemanticTypes returns the workspace's semantic types as masking
// reads them: the stored types and the built-in ones. A stored type with a
// built-in ID is dropped.
func WithBuiltinSemanticTypes(stored []*storepb.SemanticTypeSetting_SemanticType) []*storepb.SemanticTypeSetting_SemanticType {
	builtins := builtinSemanticTypes()
	types := make([]*storepb.SemanticTypeSetting_SemanticType, 0, len(stored)+len(builtins))
	for _, semanticType := range stored {
		if !IsBuiltinSemanticTypeID(semanticType.GetId()) {
			types = append(types, semanticType)
		}
	}
	return append(types, builtins...)
}

func builtinSemanticTypes() []*storepb.SemanticTypeSetting_SemanticType {
	return []*storepb.SemanticTypeSetting_SemanticType{
		{Id: EmailSemanticTypeID, Title: "Email"},
		{Id: PhoneSemanticTypeID, Title: "Phone"},
		{Id: SSNSemanticTypeID, Title: "SSN"},
		{Id: CreditCardSemanticTypeID, Title: "Credit Card"},
		{Id: IPAddressSemanticTypeID, Title: "IP Address"},
		{Id: FullNameSemanticTypeID, Title: "Full Name"},
		{Id: AddressSemanticTypeID, Title: "Address"},
		{Id: BirthDateSemanticTypeID, Title: "Birth Date"},
		{Id: SecretSemanticTypeID, Title: "Secret"},
		{Id: SensitiveSemanticTypeID, Title: "Sensitive"},
		{
			Id:    DefaultSemanticTypeID,
			Title: "Default",
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_FullMask_{
					FullMask: &storepb.Algorithm_FullMask{},
				},
			},
		},
		{
			Id:    DefaultPartialSemanticTypeID,
			Title: "Default Partial",
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_RangeMask_{
					RangeMask: &storepb.Algorithm_RangeMask{},
				},
			},
		},
	}
}

// DefaultMaskingRules returns the default workspace MaskingRulePolicy rules
// seeded for new workspaces.
func DefaultMaskingRules() []*storepb.MaskingRulePolicy_MaskingRule {
	return []*storepb.MaskingRulePolicy_MaskingRule{
		{
			Id: "bb-default-email",
			Condition: &expr.Expr{
				Title:      "Mask Email",
				Expression: fmt.Sprintf(`resource.semantic_type == %q`, EmailSemanticTypeID),
			},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_InnerOuterMask_{
					InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
						Type:         storepb.Algorithm_InnerOuterMask_INNER,
						PrefixLen:    2,
						SuffixLen:    4,
						Substitution: "*",
					},
				},
			},
		},
		{
			Id: "bb-default-phone",
			Condition: &expr.Expr{
				Title:      "Mask Phone",
				Expression: fmt.Sprintf(`resource.semantic_type == %q`, PhoneSemanticTypeID),
			},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_InnerOuterMask_{
					InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
						Type:         storepb.Algorithm_InnerOuterMask_INNER,
						PrefixLen:    0,
						SuffixLen:    4,
						Substitution: "*",
					},
				},
			},
		},
		{
			Id: "bb-default-credit-card",
			Condition: &expr.Expr{
				Title:      "Mask Credit Card",
				Expression: fmt.Sprintf(`resource.semantic_type == %q`, CreditCardSemanticTypeID),
			},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_InnerOuterMask_{
					InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
						Type:         storepb.Algorithm_InnerOuterMask_INNER,
						PrefixLen:    0,
						SuffixLen:    4,
						Substitution: "*",
					},
				},
			},
		},
		{
			Id: "bb-default-semantic-type",
			Condition: &expr.Expr{
				Title:      "Mask All Tagged Columns",
				Expression: `resource.semantic_type != ""`,
			},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_FullMask_{
					FullMask: &storepb.Algorithm_FullMask{
						Substitution: DefaultFullMaskSubstitution,
					},
				},
			},
		},
	}
}

// ForSemanticType returns the masker that semanticType applies to a column. A
// legacy built-in type masks by its ID: Default Partial stores a range mask
// with no slices, and masks with the default ranges.
func ForSemanticType(semanticType *storepb.SemanticTypeSetting_SemanticType) (Masker, error) {
	return ForSemanticTypeWithSalt(semanticType, nil)
}

// ForSemanticTypeWithSalt returns the masker that semanticType applies to a column,
// passing querySalt to SHA256Masker when configured.
func ForSemanticTypeWithSalt(semanticType *storepb.SemanticTypeSetting_SemanticType, querySalt []byte) (Masker, error) {
	switch semanticType.GetId() {
	case DefaultSemanticTypeID:
		return NewDefaultFullMasker(), nil
	case DefaultPartialSemanticTypeID:
		return NewDefaultRangeMasker(), nil
	default:
		return ForAlgorithm(semanticType.GetAlgorithm(), querySalt)
	}
}

// ForAlgorithm returns the masker that algorithm configures. No algorithm masks
// nothing.
func ForAlgorithm(algorithm *storepb.Algorithm, querySalt []byte) (Masker, error) {
	switch m := algorithm.GetMask().(type) {
	case *storepb.Algorithm_FullMask_:
		return NewFullMasker(m.FullMask.Substitution), nil
	case *storepb.Algorithm_RangeMask_:
		slices := make([]*MaskRangeSlice, 0, len(m.RangeMask.Slices))
		for _, slice := range m.RangeMask.Slices {
			slices = append(slices, &MaskRangeSlice{Start: slice.Start, End: slice.End, Substitution: slice.Substitution})
		}
		return NewRangeMasker(slices), nil
	case *storepb.Algorithm_Md5Mask:
		return NewMD5Masker(m.Md5Mask.Salt), nil
	case *storepb.Algorithm_InnerOuterMask_:
		return NewInnerOuterMasker(m.InnerOuterMask.Type, m.InnerOuterMask.PrefixLen, m.InnerOuterMask.SuffixLen, m.InnerOuterMask.Substitution)
	case *storepb.Algorithm_Sha256Mask:
		return NewSHA256Masker(querySalt), nil
	default:
		return NewNoneMasker(), nil
	}
}

// AlgorithmName names the kind of masking algorithm configures, as masking
// reasons show it.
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

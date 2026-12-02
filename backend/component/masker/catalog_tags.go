package masker

import (
	"strings"

	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/type/expr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Catalog tag keys. Keys starting with BuiltinTagPrefix are reserved for
// built-in tags; custom tag keys contain no ".".
const (
	BuiltinTagPrefix    = "bb."
	SemanticTypeTagKey  = "bb.semantic_type"
	LevelTagKey         = "bb.level"
	reservedCustomTagID = "bb"
)

// Built-in semantic type IDs.
const (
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

// IsBuiltinSemanticTypeID reports whether id is in the reserved "bb." namespace.
func IsBuiltinSemanticTypeID(id string) bool {
	return strings.HasPrefix(id, BuiltinTagPrefix)
}

// IsValidCustomTagKey reports whether key may name a custom tag.
func IsValidCustomTagKey(key string) bool {
	return key != "" && key != reservedCustomTagID && !strings.Contains(key, ".")
}

// BuiltinSemanticTypes returns the read-only built-in semantic types.
func BuiltinSemanticTypes() []*storepb.CatalogTagSetting_SemanticType {
	return []*storepb.CatalogTagSetting_SemanticType{
		{Id: EmailSemanticTypeID, Title: "Email", Description: "Email address", Icon: "📧"},
		{Id: PhoneSemanticTypeID, Title: "Phone", Description: "Phone number", Icon: "📞"},
		{Id: SSNSemanticTypeID, Title: "SSN", Description: "Social security or national identification number", Icon: "🪪"},
		{Id: CreditCardSemanticTypeID, Title: "Credit Card", Description: "Payment card number", Icon: "💳"},
		{Id: IPAddressSemanticTypeID, Title: "IP Address", Description: "IPv4 or IPv6 address", Icon: "🌐"},
		{Id: FullNameSemanticTypeID, Title: "Full Name", Description: "Person name", Icon: "👤"},
		{Id: AddressSemanticTypeID, Title: "Address", Description: "Postal address", Icon: "🏠"},
		{Id: BirthDateSemanticTypeID, Title: "Birth Date", Description: "Date of birth", Icon: "🎂"},
		{Id: SecretSemanticTypeID, Title: "Secret", Description: "Password, token, or key", Icon: "🔑"},
		{Id: SensitiveSemanticTypeID, Title: "Sensitive", Description: "Other sensitive data", Icon: "🔒"},
	}
}

// WithBuiltinSemanticTypes returns the built-in semantic types followed by the
// stored custom ones. A stored type in the "bb." namespace is dropped.
func WithBuiltinSemanticTypes(stored []*storepb.CatalogTagSetting_SemanticType) []*storepb.CatalogTagSetting_SemanticType {
	types := BuiltinSemanticTypes()
	for _, semanticType := range stored {
		if !IsBuiltinSemanticTypeID(semanticType.GetId()) {
			types = append(types, semanticType)
		}
	}
	return types
}

// DefaultLevels returns the sensitivity levels a new workspace starts with.
func DefaultLevels() []*storepb.CatalogTagSetting_Level {
	return []*storepb.CatalogTagSetting_Level{
		{Level: 1, Title: "Level 1"},
		{Level: 2, Title: "Level 2"},
		{Level: 3, Title: "Level 3"},
		{Level: 4, Title: "Level 4"},
	}
}

// DefaultMaskingRules returns the rules that mask the built-in semantic types:
// inner masks that keep the part of a value a reader recognizes it by, then a
// full mask for any other tagged column. An inner mask hides a value too short
// to keep its margins entirely.
func DefaultMaskingRules() []*storepb.MaskingRulePolicy_MaskingRule {
	inner := func(prefixLen, suffixLen int32) *storepb.MaskingAlgorithm {
		return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_InnerOuterMask_{InnerOuterMask: &storepb.MaskingAlgorithm_InnerOuterMask{
			Type:         storepb.MaskingAlgorithm_InnerOuterMask_INNER,
			PrefixLen:    prefixLen,
			SuffixLen:    suffixLen,
			Substitution: "*",
		}}}
	}
	return []*storepb.MaskingRulePolicy_MaskingRule{
		NewMaskingRule("Email", `resource.tags.bb.semantic_type == "`+EmailSemanticTypeID+`"`, inner(1, 4)),
		NewMaskingRule("Phone", `resource.tags.bb.semantic_type == "`+PhoneSemanticTypeID+`"`, inner(0, 4)),
		NewMaskingRule("Credit card", `resource.tags.bb.semantic_type == "`+CreditCardSemanticTypeID+`"`, inner(0, 4)),
		NewMaskingRule("Any semantic type", `resource.tags.bb.semantic_type != ""`, FullMaskAlgorithm()),
	}
}

// NewMaskingRule returns a rule with a fresh ID.
func NewMaskingRule(title, expression string, algorithm *storepb.MaskingAlgorithm) *storepb.MaskingRulePolicy_MaskingRule {
	return &storepb.MaskingRulePolicy_MaskingRule{
		Id:        uuid.NewString(),
		Condition: &expr.Expr{Title: title, Expression: expression},
		Algorithm: algorithm,
	}
}

// FullMaskAlgorithm returns a full mask with the default substitution.
func FullMaskAlgorithm() *storepb.MaskingAlgorithm {
	return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_FullMask_{FullMask: &storepb.MaskingAlgorithm_FullMask{}}}
}

// RevealAlgorithm returns the algorithm that leaves values unmasked.
func RevealAlgorithm() *storepb.MaskingAlgorithm {
	return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_Reveal_{Reveal: &storepb.MaskingAlgorithm_Reveal{}}}
}

package v1

import (
	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// ConvertToV1PBSQLReviewRules converts store SQL review rules to v1 API format.
func ConvertToV1PBSQLReviewRules(ruleList []*storepb.SQLReviewRule) []*v1pb.SQLReviewRule {
	var rules []*v1pb.SQLReviewRule
	for _, rule := range ruleList {
		level := v1pb.SQLReviewRule_LEVEL_UNSPECIFIED
		switch rule.Level {
		case storepb.SQLReviewRule_ERROR:
			level = v1pb.SQLReviewRule_ERROR
		case storepb.SQLReviewRule_WARNING:
			level = v1pb.SQLReviewRule_WARNING
		default:
		}

		v1Rule := &v1pb.SQLReviewRule{
			Level:  level,
			Type:   v1pb.SQLReviewRule_Type(rule.Type),
			Engine: convertToEngine(rule.Engine),
		}

		// Convert typed payload from store to v1 API
		switch payload := rule.Payload.(type) {
		case *storepb.SQLReviewRule_NamingPayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_NamingPayload{
				NamingPayload: &v1pb.SQLReviewRule_NamingRulePayload{
					MaxLength: payload.NamingPayload.MaxLength,
					Format:    payload.NamingPayload.Format,
				},
			}
		case *storepb.SQLReviewRule_NumberPayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_NumberPayload{
				NumberPayload: &v1pb.SQLReviewRule_NumberRulePayload{
					Number: payload.NumberPayload.Number,
				},
			}
		case *storepb.SQLReviewRule_StringArrayPayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_StringArrayPayload{
				StringArrayPayload: &v1pb.SQLReviewRule_StringArrayRulePayload{
					List: payload.StringArrayPayload.List,
				},
			}
		case *storepb.SQLReviewRule_CommentConventionPayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_CommentConventionPayload{
				CommentConventionPayload: &v1pb.SQLReviewRule_CommentConventionRulePayload{
					Required:  payload.CommentConventionPayload.Required,
					MaxLength: payload.CommentConventionPayload.MaxLength,
				},
			}
		case *storepb.SQLReviewRule_NamingCasePayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_NamingCasePayload{
				NamingCasePayload: &v1pb.SQLReviewRule_NamingCaseRulePayload{
					Upper: payload.NamingCasePayload.Upper,
				},
			}
		case *storepb.SQLReviewRule_StringPayload:
			v1Rule.Payload = &v1pb.SQLReviewRule_StringPayload{
				StringPayload: &v1pb.SQLReviewRule_StringRulePayload{
					Value: payload.StringPayload.Value,
				},
			}
		default:
		}

		rules = append(rules, v1Rule)
	}

	return rules
}

// ConvertToSQLReviewRules converts v1 API SQL review rules to store format.
func ConvertToSQLReviewRules(rules []*v1pb.SQLReviewRule) ([]*storepb.SQLReviewRule, error) {
	var ruleList []*storepb.SQLReviewRule
	for _, rule := range rules {
		var level storepb.SQLReviewRule_Level
		switch rule.Level {
		case v1pb.SQLReviewRule_ERROR:
			level = storepb.SQLReviewRule_ERROR
		case v1pb.SQLReviewRule_WARNING:
			level = storepb.SQLReviewRule_WARNING
		default:
			return nil, errors.Errorf("invalid rule level %v", rule.Level)
		}

		storeRule := &storepb.SQLReviewRule{
			Type:   storepb.SQLReviewRule_Type(rule.Type),
			Level:  level,
			Engine: convertEngine(rule.Engine),
		}

		// Convert typed payload from v1 API to store
		switch payload := rule.Payload.(type) {
		case *v1pb.SQLReviewRule_NamingPayload:
			storeRule.Payload = &storepb.SQLReviewRule_NamingPayload{
				NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{
					MaxLength: payload.NamingPayload.MaxLength,
					Format:    payload.NamingPayload.Format,
				},
			}
		case *v1pb.SQLReviewRule_NumberPayload:
			storeRule.Payload = &storepb.SQLReviewRule_NumberPayload{
				NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{
					Number: payload.NumberPayload.Number,
				},
			}
		case *v1pb.SQLReviewRule_StringArrayPayload:
			storeRule.Payload = &storepb.SQLReviewRule_StringArrayPayload{
				StringArrayPayload: &storepb.SQLReviewRule_StringArrayRulePayload{
					List: payload.StringArrayPayload.List,
				},
			}
		case *v1pb.SQLReviewRule_CommentConventionPayload:
			storeRule.Payload = &storepb.SQLReviewRule_CommentConventionPayload{
				CommentConventionPayload: &storepb.SQLReviewRule_CommentConventionRulePayload{
					Required:  payload.CommentConventionPayload.Required,
					MaxLength: payload.CommentConventionPayload.MaxLength,
				},
			}
		case *v1pb.SQLReviewRule_NamingCasePayload:
			storeRule.Payload = &storepb.SQLReviewRule_NamingCasePayload{
				NamingCasePayload: &storepb.SQLReviewRule_NamingCaseRulePayload{
					Upper: payload.NamingCasePayload.Upper,
				},
			}
		case *v1pb.SQLReviewRule_StringPayload:
			storeRule.Payload = &storepb.SQLReviewRule_StringPayload{
				StringPayload: &storepb.SQLReviewRule_StringRulePayload{
					Value: payload.StringPayload.Value,
				},
			}
		default:
		}

		ruleList = append(ruleList, storeRule)
	}

	return ruleList, nil
}

func convertToV1RolloutPolicyPayload(payloadStr string) (*v1pb.Policy_RolloutPolicy, error) {
	p := &v1pb.RolloutPolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payloadStr), p); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal rollout policy payload")
	}
	return &v1pb.Policy_RolloutPolicy{
		RolloutPolicy: p,
	}, nil
}

func convertToStorePBRolloutPolicy(policy *v1pb.RolloutPolicy) *storepb.RolloutPolicy {
	return &storepb.RolloutPolicy{
		Automatic: policy.Automatic,
		Roles:     policy.Roles,
	}
}

func convertToV1PBQueryDataPolicy(payloadStr string) (*v1pb.Policy_QueryDataPolicy, error) {
	payload := &storepb.QueryDataPolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payloadStr), payload); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal query data policy payload")
	}
	return &v1pb.Policy_QueryDataPolicy{
		QueryDataPolicy: &v1pb.QueryDataPolicy{
			MaximumResultRows:    payload.MaximumResultRows,
			DisableCopyData:      payload.DisableCopyData,
			AllowAdminDataSource: payload.AllowAdminDataSource,
			DisableDownload:      payload.DisableDownload,
		},
	}, nil
}

// convertToQueryDataPolicyPayload rejects disable_export=true so stale configs learn the
// setting is gone; false is accepted and dropped.
func convertToQueryDataPolicyPayload(policy *v1pb.QueryDataPolicy) (*storepb.QueryDataPolicy, error) {
	if policy.GetDisableExport() { //nolint:staticcheck // The deprecated field is read only to reject it.
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("disable_export is removed. Export requires the bb.sql.export permission; to require approval for export, assign roles without it.")) //nolint:revive // The message is an API contract.
	}
	return &storepb.QueryDataPolicy{
		MaximumResultRows:    policy.GetMaximumResultRows(),
		DisableCopyData:      policy.GetDisableCopyData(),
		AllowAdminDataSource: policy.GetAllowAdminDataSource(),
		DisableDownload:      policy.GetDisableDownload(),
	}, nil
}

func convertToV1PBReviewRulePolicy(payloadStr string) (*v1pb.Policy_ReviewRulePolicy, error) {
	payload := &storepb.ReviewRulePolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payloadStr), payload); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal review rule policy payload")
	}
	rules := make([]v1pb.ReviewRuleType, 0, len(payload.Rules))
	for _, rule := range payload.Rules {
		rules = append(rules, v1pb.ReviewRuleType(rule))
	}
	return &v1pb.Policy_ReviewRulePolicy{
		ReviewRulePolicy: &v1pb.ReviewRulePolicy{Rules: rules},
	}, nil
}

// convertToStorePBReviewRulePolicy casts each rule across the two mirrored
// enums; TestReviewRuleTypeEnumsMirror holds their numbering together.
func convertToStorePBReviewRulePolicy(policy *v1pb.ReviewRulePolicy) *storepb.ReviewRulePolicy {
	rules := make([]storepb.ReviewRuleType, 0, len(policy.GetRules()))
	for _, rule := range policy.GetRules() {
		rules = append(rules, storepb.ReviewRuleType(rule))
	}
	return &storepb.ReviewRulePolicy{Rules: rules}
}

func convertToV1PBReviewAIPolicy(payloadStr string) (*v1pb.Policy_ReviewAiPolicy, error) {
	payload := &storepb.ReviewAIPolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payloadStr), payload); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal AI review policy payload")
	}
	return &v1pb.Policy_ReviewAiPolicy{
		ReviewAiPolicy: &v1pb.ReviewAIPolicy{Content: payload.Content},
	}, nil
}

func convertToStorePBReviewAIPolicy(policy *v1pb.ReviewAIPolicy) *storepb.ReviewAIPolicy {
	return &storepb.ReviewAIPolicy{Content: policy.GetContent()}
}

func convertToStorePBMskingRulePolicy(policy *v1pb.MaskingRulePolicy) *storepb.MaskingRulePolicy {
	var rules []*storepb.MaskingRulePolicy_MaskingRule
	for _, rule := range policy.Rules {
		rules = append(rules, &storepb.MaskingRulePolicy_MaskingRule{
			Id: rule.Id,
			Condition: &expr.Expr{
				Title:       rule.Condition.Title,
				Expression:  rule.Condition.Expression,
				Description: rule.Condition.Description,
				Location:    rule.Condition.Location,
			},
			Algorithm: convertToStoreMaskingAlgorithm(rule.GetAlgorithm()),
		})
	}

	return &storepb.MaskingRulePolicy{
		Rules: rules,
	}
}

func convertToV1PBMaskingRulePolicy(policy *storepb.MaskingRulePolicy) *v1pb.MaskingRulePolicy {
	var rules []*v1pb.MaskingRulePolicy_MaskingRule
	for _, rule := range policy.Rules {
		rules = append(rules, &v1pb.MaskingRulePolicy_MaskingRule{
			Id: rule.Id,
			Condition: &expr.Expr{
				Title:       rule.Condition.Title,
				Expression:  rule.Condition.Expression,
				Description: rule.Condition.Description,
				Location:    rule.Condition.Location,
			},
			Algorithm: convertToV1MaskingAlgorithm(rule.GetAlgorithm()),
		})
	}

	return &v1pb.MaskingRulePolicy{
		Rules: rules,
	}
}

func convertToStoreMaskingAlgorithm(algorithm *v1pb.MaskingAlgorithm) *storepb.MaskingAlgorithm {
	if algorithm == nil {
		return nil
	}
	result := &storepb.MaskingAlgorithm{}
	switch mask := algorithm.GetMask().(type) {
	case *v1pb.MaskingAlgorithm_FullMask_:
		result.Mask = &storepb.MaskingAlgorithm_FullMask_{FullMask: &storepb.MaskingAlgorithm_FullMask{
			Substitution: mask.FullMask.GetSubstitution(),
		}}
	case *v1pb.MaskingAlgorithm_RangeMask_:
		rangeMask := &storepb.MaskingAlgorithm_RangeMask{}
		for _, slice := range mask.RangeMask.GetSlices() {
			rangeMask.Slices = append(rangeMask.Slices, &storepb.MaskingAlgorithm_RangeMask_Slice{
				Start:        slice.GetStart(),
				End:          slice.GetEnd(),
				Substitution: slice.GetSubstitution(),
			})
		}
		result.Mask = &storepb.MaskingAlgorithm_RangeMask_{RangeMask: rangeMask}
	case *v1pb.MaskingAlgorithm_Sha256Mask:
		result.Mask = &storepb.MaskingAlgorithm_Sha256Mask{Sha256Mask: &storepb.MaskingAlgorithm_SHA256Mask{
			Salt: mask.Sha256Mask.GetSalt(),
		}}
	case *v1pb.MaskingAlgorithm_InnerOuterMask_:
		result.Mask = &storepb.MaskingAlgorithm_InnerOuterMask_{InnerOuterMask: &storepb.MaskingAlgorithm_InnerOuterMask{
			PrefixLen:    mask.InnerOuterMask.GetPrefixLen(),
			SuffixLen:    mask.InnerOuterMask.GetSuffixLen(),
			Type:         storepb.MaskingAlgorithm_InnerOuterMask_MaskType(mask.InnerOuterMask.GetType()),
			Substitution: mask.InnerOuterMask.GetSubstitution(),
		}}
	case *v1pb.MaskingAlgorithm_DefaultPartialMask_:
		result.Mask = &storepb.MaskingAlgorithm_DefaultPartialMask_{DefaultPartialMask: &storepb.MaskingAlgorithm_DefaultPartialMask{}}
	case *v1pb.MaskingAlgorithm_Reveal_:
		result.Mask = &storepb.MaskingAlgorithm_Reveal_{Reveal: &storepb.MaskingAlgorithm_Reveal{}}
	default:
	}
	return result
}

func convertToV1MaskingAlgorithm(algorithm *storepb.MaskingAlgorithm) *v1pb.MaskingAlgorithm {
	if algorithm == nil {
		return nil
	}
	result := &v1pb.MaskingAlgorithm{}
	switch mask := algorithm.GetMask().(type) {
	case *storepb.MaskingAlgorithm_FullMask_:
		result.Mask = &v1pb.MaskingAlgorithm_FullMask_{FullMask: &v1pb.MaskingAlgorithm_FullMask{
			Substitution: mask.FullMask.GetSubstitution(),
		}}
	case *storepb.MaskingAlgorithm_RangeMask_:
		rangeMask := &v1pb.MaskingAlgorithm_RangeMask{}
		for _, slice := range mask.RangeMask.GetSlices() {
			rangeMask.Slices = append(rangeMask.Slices, &v1pb.MaskingAlgorithm_RangeMask_Slice{
				Start:        slice.GetStart(),
				End:          slice.GetEnd(),
				Substitution: slice.GetSubstitution(),
			})
		}
		result.Mask = &v1pb.MaskingAlgorithm_RangeMask_{RangeMask: rangeMask}
	case *storepb.MaskingAlgorithm_Sha256Mask:
		result.Mask = &v1pb.MaskingAlgorithm_Sha256Mask{Sha256Mask: &v1pb.MaskingAlgorithm_SHA256Mask{
			Salt: mask.Sha256Mask.GetSalt(),
		}}
	case *storepb.MaskingAlgorithm_InnerOuterMask_:
		result.Mask = &v1pb.MaskingAlgorithm_InnerOuterMask_{InnerOuterMask: &v1pb.MaskingAlgorithm_InnerOuterMask{
			PrefixLen:    mask.InnerOuterMask.GetPrefixLen(),
			SuffixLen:    mask.InnerOuterMask.GetSuffixLen(),
			Type:         v1pb.MaskingAlgorithm_InnerOuterMask_MaskType(mask.InnerOuterMask.GetType()),
			Substitution: mask.InnerOuterMask.GetSubstitution(),
		}}
	case *storepb.MaskingAlgorithm_DefaultPartialMask_:
		result.Mask = &v1pb.MaskingAlgorithm_DefaultPartialMask_{DefaultPartialMask: &v1pb.MaskingAlgorithm_DefaultPartialMask{}}
	case *storepb.MaskingAlgorithm_Reveal_:
		result.Mask = &v1pb.MaskingAlgorithm_Reveal_{Reveal: &v1pb.MaskingAlgorithm_Reveal{}}
	default:
	}
	return result
}

func convertToStorePBMaskingExemptionPolicyPayload(policy *v1pb.MaskingExemptionPolicy) (*storepb.MaskingExemptionPolicy, error) {
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	for _, exemption := range policy.Exemptions {
		var members []string
		for _, v1Member := range exemption.Members {
			member, err := convertToStoreIamPolicyMember(v1Member)
			if err != nil {
				return nil, err
			}
			members = append(members, member)
		}
		exemptions = append(exemptions, &storepb.MaskingExemptionPolicy_Exemption{
			Members: members,
			Condition: &expr.Expr{
				Title:       exemption.Condition.Title,
				Expression:  exemption.Condition.Expression,
				Description: exemption.Condition.Description,
				Location:    exemption.Condition.Location,
			},
		})
	}

	return &storepb.MaskingExemptionPolicy{
		Exemptions: exemptions,
	}, nil
}

func convertToV1PBMaskingExemptionPolicyPayload(policy *storepb.MaskingExemptionPolicy) *v1pb.MaskingExemptionPolicy {
	var exemptions []*v1pb.MaskingExemptionPolicy_Exemption
	for _, exemption := range policy.Exemptions {
		var members []string
		for _, storeMember := range exemption.Members {
			memberInBinding := convertToV1MemberInBinding(storeMember)
			if memberInBinding == "" {
				continue
			}
			members = append(members, memberInBinding)
		}

		if len(members) == 0 {
			continue
		}

		exemptions = append(exemptions, &v1pb.MaskingExemptionPolicy_Exemption{
			Members: members,
			Condition: &expr.Expr{
				Title:       exemption.Condition.Title,
				Expression:  exemption.Condition.Expression,
				Description: exemption.Condition.Description,
				Location:    exemption.Condition.Location,
			},
		})
	}

	return &v1pb.MaskingExemptionPolicy{
		Exemptions: exemptions,
	}
}

func convertV1PBToStorePBPolicyType(pType v1pb.PolicyType) (storepb.Policy_Type, error) {
	switch pType {
	case v1pb.PolicyType_ROLLOUT_POLICY:
		return storepb.Policy_ROLLOUT, nil
	case v1pb.PolicyType_TAG:
		return storepb.Policy_TAG, nil
	case v1pb.PolicyType_MASKING_RULE:
		return storepb.Policy_MASKING_RULE, nil
	case v1pb.PolicyType_MASKING_EXEMPTION:
		return storepb.Policy_MASKING_EXEMPTION, nil
	case v1pb.PolicyType_DATA_QUERY:
		return storepb.Policy_QUERY_DATA, nil
	case v1pb.PolicyType_REVIEW_RULE:
		return storepb.Policy_REVIEW_RULE, nil
	case v1pb.PolicyType_REVIEW_AI:
		return storepb.Policy_REVIEW_AI, nil
	default:
	}
	return storepb.Policy_TYPE_UNSPECIFIED, errors.Errorf("invalid policy type %v", pType)
}

func convertStorePBToV1PBPolicyType(pType storepb.Policy_Type) v1pb.PolicyType {
	switch pType {
	case storepb.Policy_ROLLOUT:
		return v1pb.PolicyType_ROLLOUT_POLICY
	case storepb.Policy_TAG:
		return v1pb.PolicyType_TAG
	case storepb.Policy_MASKING_RULE:
		return v1pb.PolicyType_MASKING_RULE
	case storepb.Policy_MASKING_EXEMPTION:
		return v1pb.PolicyType_MASKING_EXEMPTION
	case storepb.Policy_QUERY_DATA:
		return v1pb.PolicyType_DATA_QUERY
	case storepb.Policy_REVIEW_RULE:
		return v1pb.PolicyType_REVIEW_RULE
	case storepb.Policy_REVIEW_AI:
		return v1pb.PolicyType_REVIEW_AI
	default:
	}
	return v1pb.PolicyType_POLICY_TYPE_UNSPECIFIED
}

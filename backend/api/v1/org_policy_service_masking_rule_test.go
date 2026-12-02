package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func sha256Rule(id, salt string) *v1pb.MaskingRulePolicy_MaskingRule {
	return &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        id,
		Condition: &expr.Expr{Expression: `resource.tags.bb.semantic_type == "bb.email"`},
		Algorithm: &v1pb.MaskingAlgorithm{Mask: &v1pb.MaskingAlgorithm_Sha256Mask{Sha256Mask: &v1pb.MaskingAlgorithm_SHA256Mask{Salt: salt}}},
	}
}

func maskingRulePolicy(rules ...*v1pb.MaskingRulePolicy_MaskingRule) *v1pb.Policy {
	return &v1pb.Policy{
		Type:   v1pb.PolicyType_MASKING_RULE,
		Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}},
	}
}

func TestMaskingSaltsForMCP(t *testing.T) {
	t.Parallel()
	policy := maskingRulePolicy(sha256Rule("a", "secret"))
	stripMaskingSaltsForMCP(context.Background(), policy)
	require.Equal(t, "secret", policy.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetSha256Mask().GetSalt(), "the console reads the salt")

	stripMaskingSaltsForMCP(mcpSessionContext(), policy)
	require.NotNil(t, policy.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetSha256Mask())
	require.Empty(t, policy.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetSha256Mask().GetSalt())
}

func TestKeepStoredMaskingSalts(t *testing.T) {
	t.Parallel()
	stored, err := protojson.Marshal(convertToStorePBMskingRulePolicy(maskingRulePolicy(sha256Rule("a", "stored-a"), sha256Rule("b", "stored-b")).GetMaskingRulePolicy()))
	require.NoError(t, err)

	update := maskingRulePolicy(sha256Rule("a", ""), sha256Rule("b", "new-b"), sha256Rule("c", ""))
	got, err := keepStoredMaskingSalts(string(stored), update)
	require.NoError(t, err)
	rules := got.GetMaskingRulePolicy().GetRules()
	require.Equal(t, "stored-a", rules[0].GetAlgorithm().GetSha256Mask().GetSalt(), "an empty salt keeps the stored one")
	require.Equal(t, "new-b", rules[1].GetAlgorithm().GetSha256Mask().GetSalt(), "a sent salt replaces the stored one")
	require.Empty(t, rules[2].GetAlgorithm().GetSha256Mask().GetSalt(), "a new rule has no stored salt")
	require.Empty(t, update.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetSha256Mask().GetSalt(), "the request is not modified")
}

func TestValidateMaskingRulePolicyPayload(t *testing.T) {
	t.Parallel()
	require.NoError(t, validatePolicyPayload(storepb.Policy_MASKING_RULE, maskingRulePolicy(sha256Rule("a", ""))))

	noAlgorithm := sha256Rule("a", "")
	noAlgorithm.Algorithm = nil
	emptyRange := sha256Rule("a", "")
	emptyRange.Algorithm = &v1pb.MaskingAlgorithm{Mask: &v1pb.MaskingAlgorithm_RangeMask_{RangeMask: &v1pb.MaskingAlgorithm_RangeMask{}}}
	badCondition := sha256Rule("a", "")
	badCondition.Condition = &expr.Expr{Expression: `resource.tags.bb.unknown == 1`}
	for name, policy := range map[string]*v1pb.Policy{
		"missing algorithm": maskingRulePolicy(noAlgorithm),
		"empty range mask":  maskingRulePolicy(emptyRange),
		"duplicate id":      maskingRulePolicy(sha256Rule("a", ""), sha256Rule("a", "")),
		"unknown tag":       maskingRulePolicy(badCondition),
	} {
		require.Error(t, validatePolicyPayload(storepb.Policy_MASKING_RULE, policy), name)
	}
}

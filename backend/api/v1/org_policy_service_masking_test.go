package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

func TestPreserveMaskingRuleSalts(t *testing.T) {
	t.Parallel()

	md5Rule := func(id, expression, salt string) *storepb.MaskingRulePolicy_MaskingRule {
		return &storepb.MaskingRulePolicy_MaskingRule{
			Id:        id,
			Condition: &expr.Expr{Expression: expression},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: salt}},
			},
		}
	}
	incomingMD5Rule := func(id, expression string) *v1pb.MaskingRulePolicy_MaskingRule {
		return &v1pb.MaskingRulePolicy_MaskingRule{
			Id:        id,
			Condition: &expr.Expr{Expression: expression},
			Algorithm: &v1pb.Algorithm{
				Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}},
			},
		}
	}

	t.Run("carries forward salts by id and disambiguates duplicate ids by condition", func(t *testing.T) {
		t.Parallel()
		existing := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				md5Rule("r1", `resource.column_name == "email"`, "salt-email"),
				md5Rule("r2", `resource.column_name == "phone"`, "salt-phone"),
				md5Rule("dup", `resource.column_name == "a"`, "salt-a"),
				md5Rule("dup", `resource.column_name == "b"`, "salt-b"),
				md5Rule("", `resource.column_name == "legacy_no_id"`, "salt-legacy"),
			},
		}
		incoming := &v1pb.MaskingRulePolicy{
			Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
				incomingMD5Rule("r1", `resource.column_name == "email"`),
				incomingMD5Rule("r2", `resource.column_name == "mobile"`),
				incomingMD5Rule("dup", `resource.column_name == "a"`),
				incomingMD5Rule("dup", `resource.column_name == "b"`),
				incomingMD5Rule("migrated-id", `resource.column_name == "legacy_no_id"`),
				incomingMD5Rule("brand-new", `resource.column_name == "email"`),
			},
		}

		preserveMaskingRuleSalts(existing, incoming)

		require.Equal(t, "salt-email", incoming.Rules[0].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "salt-phone", incoming.Rules[1].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "salt-a", incoming.Rules[2].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "salt-b", incoming.Rules[3].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "salt-legacy", incoming.Rules[4].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Empty(t, incoming.Rules[5].GetAlgorithm().GetMd5Mask().GetSalt())
	})

	t.Run("explicit non-empty incoming salt is preserved", func(t *testing.T) {
		t.Parallel()
		existing := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			md5Rule("r1", `resource.column_name == "email"`, "old-salt"),
		}}
		rotated := incomingMD5Rule("r1", `resource.column_name == "email"`)
		rotated.Algorithm.GetMd5Mask().Salt = "rotated-salt"
		incoming := &v1pb.MaskingRulePolicy{Rules: []*v1pb.MaskingRulePolicy_MaskingRule{rotated}}
		preserveMaskingRuleSalts(existing, incoming)
		require.Equal(t, "rotated-salt", incoming.Rules[0].GetAlgorithm().GetMd5Mask().GetSalt())
	})
}

func TestOrgPolicyServiceMaskingRuleSaltPreservationAndStripping(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	iamManager := iam.NewManager(stores, false)
	service := NewOrgPolicyService(stores, newEnterpriseLicenseService(ctx, t, stores), iamManager)

	const secretSalt = "secret-md5-salt-c1"
	workspaceName := common.FormatWorkspace("default")
	policyName := workspaceName + "/policies/masking_rule"

	created, err := service.CreatePolicy(ctx, &v1pb.CreatePolicyRequest{
		Parent: workspaceName,
		Policy: &v1pb.Policy{
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: []*v1pb.MaskingRulePolicy_MaskingRule{{
						Id:        "legacy-md5-1",
						Condition: &expr.Expr{Title: "Legacy MD5", Expression: `resource.column_name == "ssn"`},
						Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: secretSalt}}},
					}},
				},
			},
		},
	})
	a.NoError(err)
	a.Equal(secretSalt, created.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())

	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{
		DelegatedGrant: &common.DelegatedGrant{},
	})

	mcpGot, err := service.GetPolicy(mcpCtx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	mcpRules := mcpGot.GetMaskingRulePolicy().GetRules()
	a.Len(mcpRules, 1)
	a.Empty(mcpRules[0].GetAlgorithm().GetMd5Mask().GetSalt())

	sibling := &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "new-sha256-1",
		Condition: &expr.Expr{Title: "Email hash", Expression: `resource.column_name == "email"`},
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	}
	updatePolicy := func(callCtx context.Context, rules []*v1pb.MaskingRulePolicy_MaskingRule) (*v1pb.Policy, error) {
		resp, err := service.UpdatePolicy(callCtx, &v1pb.UpdatePolicyRequest{
			Policy: &v1pb.Policy{
				Name:   policyName,
				Type:   v1pb.PolicyType_MASKING_RULE,
				Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
		})
		if err != nil {
			return nil, err
		}
		return resp, nil
	}

	// MCP update carries the stored salt forward without leaking it in the response.
	mcpUpdated, err := updatePolicy(mcpCtx, append(mcpRules, sibling))
	a.NoError(err)
	a.Len(mcpUpdated.GetMaskingRulePolicy().GetRules(), 2)
	a.Empty(mcpUpdated.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
	rawMCPResp, err := protojson.Marshal(mcpUpdated)
	a.NoError(err)
	a.NotContains(string(rawMCPResp), secretSalt)

	consoleGot, err := service.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	storedRules := consoleGot.GetMaskingRulePolicy().GetRules()
	a.Len(storedRules, 2)
	a.Equal(secretSalt, storedRules[0].GetAlgorithm().GetMd5Mask().GetSalt())
	a.NotNil(storedRules[1].GetAlgorithm().GetSha256Mask())

	// An MCP update that resends the untouched md5 rule without its sibling keeps the salt.
	mcpGot, err = service.GetPolicy(mcpCtx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	_, err = updatePolicy(mcpCtx, mcpGot.GetMaskingRulePolicy().GetRules()[:1])
	a.NoError(err)
	consoleGot, err = service.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	a.Len(consoleGot.GetMaskingRulePolicy().GetRules(), 1)
	a.Equal(secretSalt, consoleGot.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())

	// Non-MCP update with empty salt explicitly clears the stored salt.
	clearedRules := []*v1pb.MaskingRulePolicy_MaskingRule{
		{
			Id:        "legacy-md5-1",
			Condition: &expr.Expr{Title: "Legacy MD5", Expression: `resource.column_name == "ssn"`},
			Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: ""}}},
		},
		sibling,
	}
	consoleUpdated, err := updatePolicy(ctx, clearedRules)
	a.NoError(err)
	a.Empty(consoleUpdated.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
	consoleAfterClear, err := service.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	a.Empty(consoleAfterClear.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
}

func TestOrgPolicyServicePreservesUntouchedPreV11MaskingRules(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	iamManager := iam.NewManager(stores, false)
	service := NewOrgPolicyService(stores, newEnterpriseLicenseService(ctx, t, stores), iamManager)

	const longSub = "12345678901234567" // 17 bytes (> 16-byte v1.1 limit)
	workspaceName := common.FormatWorkspace("default")
	policyName := workspaceName + "/policies/masking_rule"
	cond := &expr.Expr{Expression: `resource.environment_id == "prod"`}

	// Seed pre-v1.1 rules directly in Postgres (bypassing v1.1 API validation).
	payloadBytes, err := protojson.Marshal(&storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{Id: "v0-long-full", Condition: cond, Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: longSub}}}},
			{Id: "v0-empty-range", Condition: cond, Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{RangeMask: &storepb.Algorithm_RangeMask{}}}},
			{Id: "v0-outer-zero", Condition: cond, Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_OUTER}}}},
		},
	})
	a.NoError(err)
	_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace:    "default",
		ResourceType: storepb.Policy_WORKSPACE,
		Resource:     workspaceName,
		Type:         storepb.Policy_MASKING_RULE,
		Enforce:      true,
		Payload:      string(payloadBytes),
	})
	a.NoError(err)

	got, err := service.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	existingRules := got.GetMaskingRulePolicy().GetRules()
	a.Len(existingRules, 3)

	update := func(rules []*v1pb.MaskingRulePolicy_MaskingRule) error {
		_, err := service.UpdatePolicy(ctx, &v1pb.UpdatePolicyRequest{
			Policy: &v1pb.Policy{
				Name:   policyName,
				Type:   v1pb.PolicyType_MASKING_RULE,
				Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
		})
		return err
	}

	// Untouched pre-v1.1 rules do not block adding a valid sibling rule.
	sibling := &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "new-valid",
		Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	}
	a.NoError(update(append(existingRules, sibling)))

	// Adding a new rule with an invalid algorithm is still rejected.
	err = update(append(existingRules, &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "new-invalid",
		Condition: cond,
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: longSub}}},
	}))
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	// Modifying an existing pre-v1.1 rule's algorithm to a different invalid algorithm is rejected.
	err = update([]*v1pb.MaskingRulePolicy_MaskingRule{{
		Id:        "v0-long-full",
		Condition: cond,
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: longSub + "!"}}},
	}})
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestValidateMaskingRulePolicyPayload(t *testing.T) {
	t.Parallel()
	makePolicy := func(rules ...*v1pb.MaskingRulePolicy_MaskingRule) *v1pb.Policy {
		return &v1pb.Policy{
			Type:   v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}},
		}
	}
	ruleWithAlg := func(alg *v1pb.Algorithm) *v1pb.MaskingRulePolicy_MaskingRule {
		return &v1pb.MaskingRulePolicy_MaskingRule{
			Id:        "r1",
			Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`},
			Algorithm: alg,
		}
	}

	require.NoError(t, validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r1",
		Condition: &expr.Expr{Expression: `resource.schema_name == "pii" && resource.semantic_type == "bb.email"`},
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	})))
	require.NoError(t, validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:           "r2",
		Condition:    &expr.Expr{Expression: `resource.environment_id == "prod"`},
		SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests legacy semantic_type rules
	})))
	require.NoError(t, validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r3",
		Condition: &expr.Expr{Expression: `resource.environment_id == "dev"`},
	})))

	// Reject duplicate rule ids, which salt carry-forward and MCP edits key on.
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(
		&v1pb.MaskingRulePolicy_MaskingRule{Id: "dup", Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`}},
		&v1pb.MaskingRulePolicy_MaskingRule{Id: "dup", Condition: &expr.Expr{Expression: `resource.environment_id == "dev"`}},
	))))

	// Reject conditions that do not evaluate to a bool.
	for _, nonBool := range []string{`resource.column_name`, `"prod"`, `resource.classification_level + 1`} {
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(
			&v1pb.MaskingRulePolicy_MaskingRule{Id: "r1", Condition: &expr.Expr{Expression: nonBool}},
		))), nonBool)
	}

	// Reject mutual exclusion and invalid algorithms at the policy layer.
	for _, invalid := range []*v1pb.MaskingRulePolicy_MaskingRule{
		{
			Id:           "both",
			Condition:    &expr.Expr{Expression: `true`},
			SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests rejecting both fields
			Algorithm:    &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{}}},
		},
		ruleWithAlg(&v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{}}}),
		ruleWithAlg(&v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{
			Slices: []*v1pb.Algorithm_RangeMask_Slice{{Start: 5, End: 2, Substitution: "*"}},
		}}}),
		ruleWithAlg(&v1pb.Algorithm{Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			Type: v1pb.Algorithm_InnerOuterMask_OUTER, Substitution: "*",
		}}}),
		ruleWithAlg(&v1pb.Algorithm{Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			Type: v1pb.Algorithm_InnerOuterMask_INNER, PrefixLen: 1, SuffixLen: 1,
		}}}),
	} {
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(invalid))))
	}

	// Converter preserves legacy semantic_type vs algorithm verbatim without rewriting.
	v1Pol := &v1pb.MaskingRulePolicy{
		Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
			{
				Id:           "legacy",
				Condition:    &expr.Expr{Title: "Legacy", Expression: `resource.environment_id == "prod"`},
				SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests verbatim legacy round-trip
			},
			{
				Id:        "modern",
				Condition: &expr.Expr{Title: "Modern", Expression: `resource.semantic_type == "bb.email"`},
				Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
			},
		},
	}
	roundTripped := convertToV1PBMaskingRulePolicy(convertToStorePBMaskingRulePolicy(v1Pol))
	require.Len(t, roundTripped.Rules, 2)
	require.Equal(t, masker.DefaultSemanticTypeID, roundTripped.Rules[0].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.Nil(t, roundTripped.Rules[0].GetAlgorithm())
	require.Empty(t, roundTripped.Rules[1].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.NotNil(t, roundTripped.Rules[1].GetAlgorithm().GetSha256Mask())
}

func TestPolicyWritesOverMCP(t *testing.T) {
	t.Parallel()
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	iamManager := iam.NewManager(stores, false)
	licenses := newEnterpriseLicenseService(ctx, t, stores)
	forms := newMCPForms(stores, licenses, iamManager, &config.Profile{}, nil)
	service := forms.policies
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})

	workspaceName := common.FormatWorkspace("default")
	name := workspaceName + "/policies/data_query"
	policy := func(limit int32) *v1pb.Policy {
		return &v1pb.Policy{Name: name, Type: v1pb.PolicyType_DATA_QUERY, Policy: &v1pb.Policy_QueryDataPolicy{QueryDataPolicy: &v1pb.QueryDataPolicy{MaximumResultRows: limit}}}
	}
	create := &v1pb.CreatePolicyRequest{Parent: workspaceName, Policy: policy(100)}
	_, err := service.CreatePolicy(mcpCtx, create)
	require.NoError(t, err)

	_, err = service.CreatePolicy(mcpCtx, create)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err), err)
	require.ErrorContains(t, err, "UpdatePolicy")
	_, _, err = forms.describe(mcpCtx, v1connect.OrgPolicyServiceCreatePolicyProcedure, create)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err), "refused before the user is asked")
	_, err = service.CreatePolicy(ctx, create)
	require.NoError(t, err, "another API caller still replaces it")

	update := &v1pb.UpdatePolicyRequest{Policy: policy(200), UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"query_data_policy"}}}
	confirm := func(request *v1pb.UpdatePolicyRequest) context.Context {
		_, shown, err := forms.describe(mcpCtx, v1connect.OrgPolicyServiceUpdatePolicyProcedure, request)
		require.NoError(t, err)
		decision := auth.MCPConfirmedDecision{Procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, Request: auth.MCPRequestDigest(request)}
		if shown != nil {
			decision.Digest = auth.MCPValueDigest(shown)
		}
		return auth.WithMCPConfirmedDecision(mcpCtx, decision)
	}
	confirmed := confirm(update)
	_, err = service.UpdatePolicy(ctx, &v1pb.UpdatePolicyRequest{Policy: policy(300), UpdateMask: update.GetUpdateMask()})
	require.NoError(t, err)
	_, err = service.UpdatePolicy(confirmed, update)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
	saved, err := service.UpdatePolicy(confirm(update), update)
	require.NoError(t, err)
	require.Equal(t, int32(200), saved.GetQueryDataPolicy().GetMaximumResultRows())

	// Nothing is stored for the workspace's rollout, whose read returns a
	// default, and one is stored while the user is asked.
	rollout := &v1pb.Policy{Name: "environments/prod/policies/rollout_policy", Type: v1pb.PolicyType_ROLLOUT_POLICY, Policy: &v1pb.Policy_RolloutPolicy{RolloutPolicy: &v1pb.RolloutPolicy{Automatic: true}}}
	first := &v1pb.UpdatePolicyRequest{Policy: rollout, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"rollout_policy"}}, AllowMissing: true}
	confirmed = confirm(first)
	_, err = service.CreatePolicy(ctx, &v1pb.CreatePolicyRequest{Parent: "environments/prod", Policy: &v1pb.Policy{Type: v1pb.PolicyType_ROLLOUT_POLICY, Policy: &v1pb.Policy_RolloutPolicy{RolloutPolicy: &v1pb.RolloutPolicy{}}}})
	require.NoError(t, err)
	_, err = service.UpdatePolicy(confirmed, first)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
	_, err = service.UpdatePolicy(confirm(first), first)
	require.NoError(t, err)
}

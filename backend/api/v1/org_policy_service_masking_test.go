package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestPreserveMaskingRuleSalts(t *testing.T) {
	t.Parallel()

	md5Rule := func(id, expression, salt string) *storepb.MaskingRulePolicy_MaskingRule {
		return &storepb.MaskingRulePolicy_MaskingRule{
			Id:        id,
			Condition: &expr.Expr{Expression: expression},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_Md5Mask{
					Md5Mask: &storepb.Algorithm_MD5Mask{Salt: salt},
				},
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
		incoming := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				// Untouched rule with stripped salt.
				md5Rule("r1", `resource.column_name == "email"`, ""),
				// Same id with edited condition and empty salt carries forward via id.
				md5Rule("r2", `resource.column_name == "mobile"`, ""),
				// Duplicate id rules disambiguated by (id, expression).
				md5Rule("dup", `resource.column_name == "a"`, ""),
				md5Rule("dup", `resource.column_name == "b"`, ""),
				// Legacy stored rule without id matched by expression.
				md5Rule("migrated-id", `resource.column_name == "legacy_no_id"`, ""),
				// Brand-new rule with new id does not inherit salt from another id-bearing rule.
				md5Rule("brand-new", `resource.column_name == "email"`, ""),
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
		existing := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				md5Rule("r1", `resource.column_name == "email"`, "old-salt"),
			},
		}
		incoming := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				md5Rule("r1", `resource.column_name == "email"`, "rotated-salt"),
			},
		}
		preserveMaskingRuleSalts(existing, incoming)
		require.Equal(t, "rotated-salt", incoming.Rules[0].GetAlgorithm().GetMd5Mask().GetSalt())
	})
}

func TestOrgPolicyServiceMaskingRuleSaltPreservationAndStripping(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	iamManager, err := iam.NewManager(stores, nil, false)
	a.NoError(err)
	service := NewOrgPolicyService(stores, newEnterpriseLicenseService(ctx, t, stores), iamManager)

	const secretSalt = "secret-md5-salt-c1"
	workspaceName := common.FormatWorkspace("default")
	policyName := workspaceName + "/policies/masking_rule"

	// Create policy with a legacy md5_mask rule carrying a secret salt (console/non-MCP caller).
	created, err := service.CreatePolicy(ctx, connect.NewRequest(&v1pb.CreatePolicyRequest{
		Parent: workspaceName,
		Policy: &v1pb.Policy{
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
						{
							Id:        "legacy-md5-1",
							Condition: &expr.Expr{Title: "Legacy MD5", Expression: `resource.column_name == "ssn"`},
							Algorithm: &v1pb.Algorithm{
								Mask: &v1pb.Algorithm_Md5Mask{
									Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: secretSalt},
								},
							},
						},
					},
				},
			},
		},
	}))
	a.NoError(err)
	a.Equal(secretSalt, created.Msg.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())

	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{
		DelegatedGrant: &common.DelegatedGrant{},
	})

	// MCP GetPolicy strips the stored salt.
	mcpGot, err := service.GetPolicy(mcpCtx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
	a.NoError(err)
	mcpRules := mcpGot.Msg.GetMaskingRulePolicy().GetRules()
	a.Len(mcpRules, 1)
	a.Empty(mcpRules[0].GetAlgorithm().GetMd5Mask().GetSalt())

	// MCP UpdatePolicy passes the stripped legacy rule back alongside a new sibling rule.
	sibling := &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "new-sha256-1",
		Condition: &expr.Expr{Title: "Email hash", Expression: `resource.column_name == "email"`},
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}},
		},
	}
	mcpUpdated, err := service.UpdatePolicy(mcpCtx, connect.NewRequest(&v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: policyName,
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: append(mcpRules, sibling),
				},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	}))
	a.NoError(err)

	// MCP UpdatePolicy response must not leak the salt.
	a.Len(mcpUpdated.Msg.GetMaskingRulePolicy().GetRules(), 2)
	a.Empty(mcpUpdated.Msg.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
	rawMCPResp, err := protojson.Marshal(mcpUpdated.Msg)
	a.NoError(err)
	a.NotContains(string(rawMCPResp), secretSalt)

	// Non-MCP GetPolicy proves Postgres retained the original salt and saved the sibling rule.
	consoleGot, err := service.GetPolicy(ctx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
	a.NoError(err)
	storedRules := consoleGot.Msg.GetMaskingRulePolicy().GetRules()
	a.Len(storedRules, 2)
	a.Equal(secretSalt, storedRules[0].GetAlgorithm().GetMd5Mask().GetSalt())
	a.NotNil(storedRules[1].GetAlgorithm().GetSha256Mask())

	// Non-MCP UpdatePolicy with empty salt explicitly clears the stored salt (does not carry forward).
	clearedRules := []*v1pb.MaskingRulePolicy_MaskingRule{
		{
			Id:        "legacy-md5-1",
			Condition: &expr.Expr{Title: "Legacy MD5", Expression: `resource.column_name == "ssn"`},
			Algorithm: &v1pb.Algorithm{
				Mask: &v1pb.Algorithm_Md5Mask{
					Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: ""},
				},
			},
		},
		sibling,
	}
	consoleUpdated, err := service.UpdatePolicy(ctx, connect.NewRequest(&v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: policyName,
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: clearedRules},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	}))
	a.NoError(err)
	a.Empty(consoleUpdated.Msg.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
	consoleAfterClear, err := service.GetPolicy(ctx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
	a.NoError(err)
	a.Empty(consoleAfterClear.Msg.GetMaskingRulePolicy().GetRules()[0].GetAlgorithm().GetMd5Mask().GetSalt())
}

func TestValidateStoreAlgorithmRangeMask(t *testing.T) {
	t.Parallel()

	makeRange := func(slices ...*storepb.Algorithm_RangeMask_Slice) *storepb.Algorithm {
		return &storepb.Algorithm{
			Mask: &storepb.Algorithm_RangeMask_{
				RangeMask: &storepb.Algorithm_RangeMask{Slices: slices},
			},
		}
	}

	cases := []struct {
		name    string
		alg     *storepb.Algorithm
		wantErr bool
	}{
		{
			name:    "nil range mask",
			alg:     &storepb.Algorithm{Mask: &storepb.Algorithm_RangeMask_{}},
			wantErr: true,
		},
		{
			name:    "zero slices",
			alg:     makeRange(),
			wantErr: true,
		},
		{
			name:    "nil slice entry",
			alg:     makeRange(nil),
			wantErr: true,
		},
		{
			name:    "inverted non-negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 4, End: 2, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "equal non-negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 2, End: 2, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "zero-width bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 0, End: 0, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "inverted negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -1, End: -4, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "equal negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -2, End: -2, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "negative start with non-negative end",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -1, End: 2, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "negative start with zero end",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -2, End: 0, Substitution: "*"}),
			wantErr: true,
		},
		{
			name:    "valid non-negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"}),
			wantErr: false,
		},
		{
			name:    "valid non-negative start with negative end",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: 0, End: -4, Substitution: "*"}),
			wantErr: false,
		},
		{
			name:    "valid negative bounds",
			alg:     makeRange(&storepb.Algorithm_RangeMask_Slice{Start: -4, End: -1, Substitution: "*"}),
			wantErr: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateStoreAlgorithm(tc.alg)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}

	// Verify masking rule policy validation rejects 0-slice and inverted RangeMask via v1pb.
	makePolicy := func(alg *v1pb.Algorithm) *v1pb.Policy {
		return &v1pb.Policy{
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
						{
							Id:        "r1",
							Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`},
							Algorithm: alg,
						},
					},
				},
			},
		}
	}
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.Algorithm{
		Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{}},
	}))))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.Algorithm{
		Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{
			Slices: []*v1pb.Algorithm_RangeMask_Slice{{Start: 5, End: 2, Substitution: "*"}},
		}},
	}))))

	// InnerOuterMask validation rejects OUTER (0, 0) and empty substitution while allowing valid margins.
	makeInnerOuter := func(t storepb.Algorithm_InnerOuterMask_MaskType, prefix, suffix int32, sub string) *storepb.Algorithm {
		return &storepb.Algorithm{
			Mask: &storepb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
					Type:         t,
					PrefixLen:    prefix,
					SuffixLen:    suffix,
					Substitution: sub,
				},
			},
		}
	}
	require.ErrorContains(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*")), "greater than 0")
	require.ErrorContains(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_OUTER, 1, 0, "")), "cannot be empty")
	require.ErrorContains(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, "")), "cannot be empty")
	require.NoError(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_OUTER, 1, 0, "*")))
	require.NoError(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_OUTER, 0, 1, "*")))
	require.NoError(t, validateStoreAlgorithm(makeInnerOuter(storepb.Algorithm_InnerOuterMask_INNER, 0, 0, "*")))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.Algorithm{
		Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			Type:         v1pb.Algorithm_InnerOuterMask_OUTER,
			PrefixLen:    0,
			SuffixLen:    0,
			Substitution: "*",
		}},
	}))))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.Algorithm{
		Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			Type:         v1pb.Algorithm_InnerOuterMask_INNER,
			PrefixLen:    1,
			SuffixLen:    1,
			Substitution: "",
		}},
	}))))
}

func TestValidateMaskingRulePolicyPayload(t *testing.T) {
	t.Parallel()
	makePolicy := func(rules ...*v1pb.MaskingRulePolicy_MaskingRule) *v1pb.Policy {
		return &v1pb.Policy{
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules},
			},
		}
	}

	// Valid v1.1 algorithm rule using resource.semantic_type and resource.schema_name.
	err := validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r1",
		Condition: &expr.Expr{Expression: `resource.schema_name == "pii" && resource.semantic_type == "bb.email"`},
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	}))
	require.NoError(t, err)

	// Valid legacy semantic_type rule.
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:           "r2",
		Condition:    &expr.Expr{Expression: `resource.environment_id == "prod"`},
		SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests legacy semantic_type rules
	}))
	require.NoError(t, err)

	// Valid legacy empty-both rule (falls through to column-level evaluation).
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r3",
		Condition: &expr.Expr{Expression: `resource.environment_id == "dev"`},
	}))
	require.NoError(t, err)

	// Reject setting both algorithm and semantic_type on the same rule.
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:           "r4",
		Condition:    &expr.Expr{Expression: `true`},
		SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests rejecting both fields
		Algorithm:    &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{}}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Exact round-trip: converter preserves semantic_type vs algorithm verbatim without rewriting.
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
	roundTripped := convertToV1PBMaskingRulePolicy(convertToStorePBMskingRulePolicy(v1Pol))
	require.Len(t, roundTripped.Rules, 2)
	require.Equal(t, masker.DefaultSemanticTypeID, roundTripped.Rules[0].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.Nil(t, roundTripped.Rules[0].GetAlgorithm())
	require.Empty(t, roundTripped.Rules[1].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.NotNil(t, roundTripped.Rules[1].GetAlgorithm().GetSha256Mask())
}

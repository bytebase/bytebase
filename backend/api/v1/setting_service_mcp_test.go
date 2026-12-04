package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetSettingForMCPSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const salt = "mcp-test-salt-7f3a"
	// With the cache on, a read that blanked the cached value would show in the
	// console read that follows it.
	db, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	for _, setting := range []*store.SettingMessage{
		{Name: storepb.SettingName_WORKSPACE_APPROVAL, Value: &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
			Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
			Condition: &expr.Expr{Expression: "true"},
			Template:  &storepb.ApprovalTemplate{Title: "Fallback Rule", Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
		}}}},
		{Name: storepb.SettingName_ENVIRONMENT, Value: &storepb.EnvironmentSetting{Environments: []*storepb.EnvironmentSetting_Environment{
			{Id: "prod", Title: "Prod"},
		}}},
		{Name: storepb.SettingName_SEMANTIC_TYPES, Value: &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{
			{Id: "hashed", Title: "Hashed", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: salt}}}},
			{Id: "full", Title: "Full", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "***"}}}},
		}}},
		{Name: storepb.SettingName_DATA_CLASSIFICATION, Value: &storepb.DataClassificationSetting{Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{
			{Id: "default", Title: "Default"},
		}}},
	} {
		setting.Workspace = "default"
		_, err := stores.UpsertSetting(ctx, setting)
		require.NoError(t, err)
	}
	for email, role := range map[string]string{
		"admin@example.com":  "roles/workspaceAdmin",
		"dba@example.com":    "roles/workspaceDBA",
		"member@example.com": "roles/workspaceMember",
	} {
		_, err := stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{common.FormatUserEmail(email)}})
			return nil
		})
		require.NoError(t, err)
	}
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &SettingService{store: stores, iamManager: iamManager, profile: &config.Profile{}}

	get := func(email string, mcp bool, name v1pb.Setting_SettingName) (*v1pb.Setting, error) {
		authCtx := &common.AuthContext{}
		if mcp {
			authCtx.DelegatedGrant = &common.DelegatedGrant{}
		}
		callerCtx := context.WithValue(ctx, common.AuthContextKey, authCtx)
		callerCtx = context.WithValue(callerCtx, common.WorkspaceIDContextKey, "default")
		callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: email})
		resp, err := service.GetSetting(callerCtx, connect.NewRequest(&v1pb.GetSettingRequest{Name: common.SettingNamePrefix + name.String()}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}

	t.Run("each reader holds the permission the console asks for", func(t *testing.T) {
		t.Parallel()
		for _, mcp := range []bool{true, false} {
			for _, name := range []v1pb.Setting_SettingName{
				v1pb.Setting_WORKSPACE_APPROVAL, v1pb.Setting_ENVIRONMENT, v1pb.Setting_SEMANTIC_TYPES, v1pb.Setting_DATA_CLASSIFICATION,
			} {
				for _, email := range []string{"admin@example.com", "dba@example.com"} {
					_, err := get(email, mcp, name)
					require.NoError(t, err, "%s reading %v (MCP: %v)", email, name, mcp)
				}
				_, err := get("member@example.com", mcp, name)
				if name == v1pb.Setting_ENVIRONMENT {
					require.NoError(t, err, "a workspace member reads the environments (MCP: %v)", mcp)
					continue
				}
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "member reading %v (MCP: %v)", name, mcp)
				require.ErrorContains(t, err, `user does not have permission "bb.settings.get"`)
			}
		}
	})

	t.Run("an MCP session never receives the masking salt", func(t *testing.T) {
		t.Parallel()
		setting, err := get("admin@example.com", true, v1pb.Setting_SEMANTIC_TYPES)
		require.NoError(t, err)
		types := setting.GetValue().GetSemanticType().GetTypes()
		require.Len(t, types, 2)
		require.NotNil(t, types[0].GetAlgorithm().GetMd5Mask(), "the MD5 mask stays visible, without its salt")
		require.Empty(t, types[0].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "***", types[1].GetAlgorithm().GetFullMask().GetSubstitution(), "other masks are not secret")
		serialized, err := protojson.Marshal(setting)
		require.NoError(t, err)
		require.NotContains(t, string(serialized), salt)

		console, err := get("admin@example.com", false, v1pb.Setting_SEMANTIC_TYPES)
		require.NoError(t, err)
		require.Equal(t, salt, console.GetValue().GetSemanticType().GetTypes()[0].GetAlgorithm().GetMd5Mask().GetSalt(),
			"the console's semantic-type editor writes the salt back, so it still reads it")
	})
}

func TestSemanticTypesSettingV11ValidationAndTerraformRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{
			Role:    "roles/workspaceAdmin",
			Members: []string{common.FormatUserEmail("admin@example.com")},
		})
		return nil
	})
	require.NoError(t, err)
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &SettingService{store: stores, iamManager: iamManager, profile: &config.Profile{}}

	callerCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{})
	callerCtx = context.WithValue(callerCtx, common.WorkspaceIDContextKey, "default")
	callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: "admin@example.com"})

	update := func(types ...*v1pb.SemanticTypeSetting_SemanticType) error {
		_, err := service.UpdateSetting(callerCtx, connect.NewRequest(&v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
				Value: &v1pb.SettingValue{
					Value: &v1pb.SettingValue_SemanticType{
						SemanticType: &v1pb.SemanticTypeSetting{Types: types},
					},
				},
			},
		}))
		return err
	}

	// Reject reserved built-in bb.* IDs.
	for _, reserved := range []string{
		masker.DefaultSemanticTypeID,
		masker.DefaultPartialSemanticTypeID,
		masker.EmailSemanticTypeID,
		masker.PhoneSemanticTypeID,
		masker.SSNSemanticTypeID,
		masker.CreditCardSemanticTypeID,
		masker.IPAddressSemanticTypeID,
		masker.FullNameSemanticTypeID,
		masker.AddressSemanticTypeID,
		masker.BirthDateSemanticTypeID,
		masker.SecretSemanticTypeID,
		masker.SensitiveSemanticTypeID,
	} {
		err := update(&v1pb.SemanticTypeSetting_SemanticType{Id: reserved, Title: "Collision"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), reserved)
	}

	// Validate algorithm when provided.
	err = update(&v1pb.SemanticTypeSetting_SemanticType{
		Id:    "bad-inner",
		Title: "Bad Inner",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{Type: v1pb.Algorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Accept custom type with algorithm == nil alongside legacy custom type with algorithm,
	// and GetSetting returns ONLY the stored custom types (no built-in injection).
	err = update(
		&v1pb.SemanticTypeSetting_SemanticType{Id: "customer_id", Title: "Customer ID"},
		&v1pb.SemanticTypeSetting_SemanticType{
			Id:    "legacy_ssn",
			Title: "Legacy SSN",
			Algorithm: &v1pb.Algorithm{
				Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "***"}},
			},
		},
	)
	require.NoError(t, err)

	got, err := service.GetSetting(callerCtx, connect.NewRequest(&v1pb.GetSettingRequest{
		Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
	}))
	require.NoError(t, err)
	gotTypes := got.Msg.GetValue().GetSemanticType().GetTypes()
	require.Len(t, gotTypes, 2)
	require.Equal(t, "customer_id", gotTypes[0].GetId())
	require.Nil(t, gotTypes[0].GetAlgorithm())
	require.Equal(t, "legacy_ssn", gotTypes[1].GetId())
	require.Equal(t, "***", gotTypes[1].GetAlgorithm().GetFullMask().GetSubstitution())
}

func TestSemanticTypesSettingV0BackwardCompatibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{
			Role:    "roles/workspaceAdmin",
			Members: []string{common.FormatUserEmail("admin@example.com")},
		})
		return nil
	})
	require.NoError(t, err)
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &SettingService{store: stores, iamManager: iamManager, profile: &config.Profile{}}

	callerCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{})
	callerCtx = context.WithValue(callerCtx, common.WorkspaceIDContextKey, "default")
	callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: "admin@example.com"})

	update := func(types ...*v1pb.SemanticTypeSetting_SemanticType) error {
		_, err := service.UpdateSetting(callerCtx, connect.NewRequest(&v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
				Value: &v1pb.SettingValue{
					Value: &v1pb.SettingValue_SemanticType{
						SemanticType: &v1pb.SemanticTypeSetting{Types: types},
					},
				},
			},
		}))
		return err
	}

	const longSub = "12345678901234567" // 17 bytes (> 16-byte v1.1 limit)

	// Seed pre-v1.1 stored custom types directly in Postgres (bypassing v1.1 API validation).
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Workspace: "default",
		Name:      storepb.SettingName_SEMANTIC_TYPES,
		Value: &storepb.SemanticTypeSetting{
			Types: []*storepb.SemanticTypeSetting_SemanticType{
				{
					Id:    "v0_long_full",
					Title: "V0 Long Full",
					Algorithm: &storepb.Algorithm{
						Mask: &storepb.Algorithm_FullMask_{
							FullMask: &storepb.Algorithm_FullMask{Substitution: longSub},
						},
					},
				},
				{
					Id:    "v0_long_inner",
					Title: "V0 Long Inner",
					Algorithm: &storepb.Algorithm{
						Mask: &storepb.Algorithm_InnerOuterMask_{
							InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
								Type:         storepb.Algorithm_InnerOuterMask_INNER,
								PrefixLen:    1,
								SuffixLen:    1,
								Substitution: longSub,
							},
						},
					},
				},
				{
					Id:    "v0_empty_range",
					Title: "V0 Empty Range",
					Algorithm: &storepb.Algorithm{
						Mask: &storepb.Algorithm_RangeMask_{
							RangeMask: &storepb.Algorithm_RangeMask{},
						},
					},
				},
				{
					Id:    "v0_outer_zero",
					Title: "V0 Outer Zero",
					Algorithm: &storepb.Algorithm{
						Mask: &storepb.Algorithm_InnerOuterMask_{
							InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
								Type:         storepb.Algorithm_InnerOuterMask_OUTER,
								PrefixLen:    0,
								SuffixLen:    0,
								Substitution: "",
							},
						},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	v0LongFull := &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "v0_long_full",
		Title: "V0 Long Full",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_FullMask_{
				FullMask: &v1pb.Algorithm_FullMask{Substitution: longSub},
			},
		},
	}
	v0LongInner := &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "v0_long_inner",
		Title: "V0 Long Inner",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
					Type:         v1pb.Algorithm_InnerOuterMask_INNER,
					PrefixLen:    1,
					SuffixLen:    1,
					Substitution: longSub,
				},
			},
		},
	}
	v0EmptyRange := &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "v0_empty_range",
		Title: "V0 Empty Range",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_RangeMask_{
				RangeMask: &v1pb.Algorithm_RangeMask{},
			},
		},
	}
	v0OuterZero := &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "v0_outer_zero",
		Title: "V0 Outer Zero",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
					Type:         v1pb.Algorithm_InnerOuterMask_OUTER,
					PrefixLen:    0,
					SuffixLen:    0,
					Substitution: "",
				},
			},
		},
	}

	// (a) Empty algorithm message `{}` normalizes to nil and succeeds alongside untouched v0 types.
	emptyAlgType := &v1pb.SemanticTypeSetting_SemanticType{
		Id:        "empty_alg",
		Title:     "Empty Algorithm",
		Algorithm: &v1pb.Algorithm{},
	}
	require.NoError(t, update(v0LongFull, v0LongInner, v0EmptyRange, v0OuterZero, emptyAlgType))

	got, err := service.GetSetting(callerCtx, connect.NewRequest(&v1pb.GetSettingRequest{
		Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
	}))
	require.NoError(t, err)
	gotTypes := got.Msg.GetValue().GetSemanticType().GetTypes()
	require.Len(t, gotTypes, 5)
	require.Equal(t, "empty_alg", gotTypes[4].GetId())
	require.Nil(t, gotTypes[4].GetAlgorithm(), "empty algorithm {} must normalize to nil")

	// (b) Creating a new type with >16-byte substitution is still rejected.
	err = update(v0LongFull, &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "new_long_full",
		Title: "New Long Full",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_FullMask_{
				FullMask: &v1pb.Algorithm_FullMask{Substitution: longSub},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Modifying an existing v0 type's algorithm to a different >16-byte substitution is rejected.
	err = update(&v1pb.SemanticTypeSetting_SemanticType{
		Id:    "v0_long_full",
		Title: "V0 Long Full",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_FullMask_{
				FullMask: &v1pb.Algorithm_FullMask{Substitution: longSub + "!"},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// New semantic types with OUTER (0, 0) or empty InnerOuterMask substitution are rejected.
	err = update(v0OuterZero, &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "new_outer_zero",
		Title: "New Outer Zero",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
					Type:         v1pb.Algorithm_InnerOuterMask_OUTER,
					PrefixLen:    0,
					SuffixLen:    0,
					Substitution: "*",
				},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	err = update(v0OuterZero, &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "new_empty_io_sub",
		Title: "New Empty IO Sub",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_InnerOuterMask_{
				InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
					Type:         v1pb.Algorithm_InnerOuterMask_INNER,
					PrefixLen:    1,
					SuffixLen:    1,
					Substitution: "",
				},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Creating a new type with 0-slice RangeMask is rejected.
	err = update(v0LongFull, &v1pb.SemanticTypeSetting_SemanticType{
		Id:    "new_empty_range",
		Title: "New Empty Range",
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_RangeMask_{
				RangeMask: &v1pb.Algorithm_RangeMask{},
			},
		},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

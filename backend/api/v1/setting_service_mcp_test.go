package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func setupSemanticTypeTestService(t *testing.T, enableCache bool, roles map[string]string) (*SettingService, *store.Store) {
	t.Helper()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDBWithCache(t, enableCache)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	for email, role := range roles {
		_, err := stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{common.FormatUserEmail(email)}})
			return nil
		})
		require.NoError(t, err)
	}
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	return &SettingService{store: stores, iamManager: iamManager, profile: &config.Profile{}}, stores
}

func settingCallerContext(email string, mcp bool) context.Context {
	authCtx := &common.AuthContext{}
	if mcp {
		authCtx.DelegatedGrant = &common.DelegatedGrant{}
	}
	ctx := context.WithValue(context.Background(), common.AuthContextKey, authCtx)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
	return context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: email})
}

func updateSemanticTypes(callerCtx context.Context, service *SettingService, types ...*v1pb.SemanticTypeSetting_SemanticType) error {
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

func TestGetSettingForMCPSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const salt = "mcp-test-salt-7f3a"
	// Cache stays on to verify stripping an MCP response does not mutate the cached value.
	service, stores := setupSemanticTypeTestService(t, true, map[string]string{
		"admin@example.com":  "roles/workspaceAdmin",
		"dba@example.com":    "roles/workspaceDBA",
		"member@example.com": "roles/workspaceMember",
	})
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

	get := func(email string, mcp bool, name v1pb.Setting_SettingName) (*v1pb.Setting, error) {
		resp, err := service.GetSetting(settingCallerContext(email, mcp), connect.NewRequest(&v1pb.GetSettingRequest{
			Name: common.SettingNamePrefix + name.String(),
		}))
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
		require.NotNil(t, types[0].GetAlgorithm().GetMd5Mask())
		require.Empty(t, types[0].GetAlgorithm().GetMd5Mask().GetSalt())
		require.Equal(t, "***", types[1].GetAlgorithm().GetFullMask().GetSubstitution())
		serialized, err := protojson.Marshal(setting)
		require.NoError(t, err)
		require.NotContains(t, string(serialized), salt)

		console, err := get("admin@example.com", false, v1pb.Setting_SEMANTIC_TYPES)
		require.NoError(t, err)
		require.Equal(t, salt, console.GetValue().GetSemanticType().GetTypes()[0].GetAlgorithm().GetMd5Mask().GetSalt())
	})
}

func TestSemanticTypesSettingV11ValidationAndTerraformRoundTrip(t *testing.T) {
	t.Parallel()
	service, _ := setupSemanticTypeTestService(t, false, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	callerCtx := settingCallerContext("admin@example.com", false)

	for _, reserved := range []string{
		masker.DefaultSemanticTypeID, masker.DefaultPartialSemanticTypeID,
		masker.EmailSemanticTypeID, masker.PhoneSemanticTypeID,
		masker.PersonNameSemanticTypeID, masker.AddressSemanticTypeID,
		masker.BirthDateSemanticTypeID, masker.NationalIDSemanticTypeID,
		masker.CreditCardSemanticTypeID, masker.BankAccountSemanticTypeID,
		masker.IPAddressSemanticTypeID, masker.SecretSemanticTypeID,
		masker.SensitiveSemanticTypeID,
	} {
		err := updateSemanticTypes(callerCtx, service, &v1pb.SemanticTypeSetting_SemanticType{Id: reserved, Title: "Collision"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), reserved)
	}

	// The empty id is the untagged-column sentinel.
	err := updateSemanticTypes(callerCtx, service, &v1pb.SemanticTypeSetting_SemanticType{Id: "", Title: "Untagged"})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	err = updateSemanticTypes(callerCtx, service, &v1pb.SemanticTypeSetting_SemanticType{
		Id: "bad-inner", Title: "Bad Inner",
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_InnerOuterMask_{
			InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{Type: v1pb.Algorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED},
		}},
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Custom type without algorithm coexists with legacy custom type, and GetSetting returns only custom types.
	err = updateSemanticTypes(callerCtx, service,
		&v1pb.SemanticTypeSetting_SemanticType{Id: "customer_id", Title: "Customer ID"},
		&v1pb.SemanticTypeSetting_SemanticType{
			Id: "legacy_ssn", Title: "Legacy SSN",
			Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "***"}}},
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
	service, stores := setupSemanticTypeTestService(t, false, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	callerCtx := settingCallerContext("admin@example.com", false)

	const longSub = "12345678901234567" // 17 bytes (> 16-byte v1.1 limit)
	st := func(id, title string, alg *v1pb.Algorithm) *v1pb.SemanticTypeSetting_SemanticType {
		return &v1pb.SemanticTypeSetting_SemanticType{Id: id, Title: title, Algorithm: alg}
	}
	fullMask := func(sub string) *v1pb.Algorithm {
		return &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: sub}}}
	}
	ioMask := func(kind v1pb.Algorithm_InnerOuterMask_MaskType, pre, suf int32, sub string) *v1pb.Algorithm {
		return &v1pb.Algorithm{Mask: &v1pb.Algorithm_InnerOuterMask_{
			InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{Type: kind, PrefixLen: pre, SuffixLen: suf, Substitution: sub},
		}}
	}
	emptyRange := &v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{}}}

	v0LongFull := st("v0_long_full", "V0 Long Full", fullMask(longSub))
	v0LongInner := st("v0_long_inner", "V0 Long Inner", ioMask(v1pb.Algorithm_InnerOuterMask_INNER, 1, 1, longSub))
	v0EmptyRange := st("v0_empty_range", "V0 Empty Range", emptyRange)
	v0OuterZero := st("v0_outer_zero", "V0 Outer Zero", ioMask(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, ""))

	// Seed pre-v1.1 custom types directly in Postgres (bypassing v1.1 API validation).
	_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{
		Workspace: "default",
		Name:      storepb.SettingName_SEMANTIC_TYPES,
		Value: masker.SemanticTypeSettingFromV1(&v1pb.SemanticTypeSetting{
			Types: []*v1pb.SemanticTypeSetting_SemanticType{v0LongFull, v0LongInner, v0EmptyRange, v0OuterZero},
		}),
	})
	require.NoError(t, err)

	// Empty algorithm `{}` normalizes to nil and succeeds alongside untouched v0 types.
	require.NoError(t, updateSemanticTypes(callerCtx, service,
		v0LongFull, v0LongInner, v0EmptyRange, v0OuterZero, st("empty_alg", "Empty Algorithm", &v1pb.Algorithm{}),
	))
	got, err := service.GetSetting(callerCtx, connect.NewRequest(&v1pb.GetSettingRequest{
		Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
	}))
	require.NoError(t, err)
	gotTypes := got.Msg.GetValue().GetSemanticType().GetTypes()
	require.Len(t, gotTypes, 5)
	require.Equal(t, "empty_alg", gotTypes[4].GetId())
	require.Nil(t, gotTypes[4].GetAlgorithm())

	// New or modified invalid algorithms are still rejected.
	for _, invalid := range [][]*v1pb.SemanticTypeSetting_SemanticType{
		{v0LongFull, st("new_long_full", "New Long Full", fullMask(longSub))},
		{st("v0_long_full", "V0 Long Full", fullMask(longSub+"!"))},
		{v0OuterZero, st("new_outer_zero", "New Outer Zero", ioMask(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*"))},
		{v0OuterZero, st("new_empty_io_sub", "New Empty IO Sub", ioMask(v1pb.Algorithm_InnerOuterMask_INNER, 1, 1, ""))},
		{v0LongFull, st("new_empty_range", "New Empty Range", emptyRange)},
	} {
		err := updateSemanticTypes(callerCtx, service, invalid...)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
}

func TestUpdateMCPSettingAuditsTheLockedRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, stores := setupSemanticTypeTestService(t, true, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	var audited []*anypb.Any
	callerCtx := withSetServiceData(settingCallerContext("admin@example.com", false), func(a *anypb.Any) { audited = append(audited, a) })
	save := func(capability v1pb.MCPSetting_Capability) {
		t.Helper()
		_, err := service.UpdateSetting(callerCtx, connect.NewRequest(&v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name:  common.SettingNamePrefix + v1pb.Setting_MCP.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{Capability: capability}}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.mcp.capability"}},
		}))
		require.NoError(t, err)
	}

	save(v1pb.MCPSetting_DISABLED)
	require.Empty(t, audited, "a save that creates the row has no before-image")
	_, err := stores.GetSetting(ctx, "default", storepb.SettingName_MCP)
	require.NoError(t, err)
	// Another save lands after UpdateSetting's cached read and before the lock.
	_, err = stores.GetDB().ExecContext(ctx, `UPDATE setting SET value = '{"capability":"READ_ONLY"}' WHERE workspace = 'default' AND name = 'MCP'`)
	require.NoError(t, err)

	save(v1pb.MCPSetting_READ_WRITE)
	require.NotEmpty(t, audited)
	before := &v1pb.Setting{}
	require.NoError(t, audited[len(audited)-1].UnmarshalTo(before))
	require.Equal(t, v1pb.MCPSetting_READ_ONLY, before.GetValue().GetMcp().GetCapability(), "the before-image is the row the save locked")
}

func TestUpdateMCPSettingProjectScope(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, stores := setupSemanticTypeTestService(t, true, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('alpha', 'default', 'Alpha'), ('beta', 'default', 'Beta');`)
	require.NoError(t, err)
	callerCtx := settingCallerContext("admin@example.com", false)
	save := func(setting *v1pb.MCPSetting, paths ...string) (*v1pb.MCPSetting, error) {
		resp, err := service.UpdateSetting(callerCtx, connect.NewRequest(&v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name:  common.SettingNamePrefix + v1pb.Setting_MCP.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: setting}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
		}))
		if err != nil {
			return nil, err
		}
		return resp.Msg.GetValue().GetMcp(), nil
	}

	_, err = save(&v1pb.MCPSetting{})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	row, err := stores.GetSetting(ctx, "default", storepb.SettingName_MCP)
	require.NoError(t, err)
	require.Nil(t, row, "a save that names no field must not create a row")

	got, err := save(&v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/alpha"}},
		"value.mcp.project_scope", "value.mcp.allowed_projects")
	require.NoError(t, err)
	require.Equal(t, v1pb.MCPSetting_READ_WRITE, got.Capability, "no stored row starts from Read-write")
	require.Equal(t, v1pb.MCPSetting_SELECTED_PROJECTS, got.ProjectScope)
	require.Equal(t, []string{"projects/alpha"}, got.AllowedProjects)

	stored, err := stores.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_PROJECT_LIMITED, stored.Capability, "releases that do not know the limit refuse MCP")

	got, err = save(&v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY}, "value.mcp.capability")
	require.NoError(t, err)
	require.Equal(t, v1pb.MCPSetting_READ_ONLY, got.Capability)
	require.Equal(t, []string{"projects/alpha"}, got.AllowedProjects, "a mode-only save keeps the list")

	info := actuatorMCPSetting(ctx, stores, "default")
	require.Equal(t, v1pb.MCPSetting_READ_ONLY, info.Capability)
	require.Equal(t, v1pb.MCPSetting_SELECTED_PROJECTS, info.ProjectScope)
	require.Empty(t, info.AllowedProjects, "every member reads actuator info")

	_, err = save(&v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/missing"}},
		"value.mcp.project_scope", "value.mcp.allowed_projects")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	got, err = save(&v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS}, "value.mcp.project_scope")
	require.NoError(t, err)
	require.Equal(t, v1pb.MCPSetting_ALL_PROJECTS, got.ProjectScope)
	require.Empty(t, got.AllowedProjects)
}

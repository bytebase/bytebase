package v1

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

func setupSemanticTypeTestService(t *testing.T, roles map[string]string) (*SettingService, *store.Store) {
	t.Helper()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	for email, role := range roles {
		_, err := stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{common.FormatUserEmail(email)}})
			return nil
		})
		require.NoError(t, err)
	}
	iamManager := iam.NewManager(stores, false)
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
	_, err := service.UpdateSetting(callerCtx, &v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
			Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_SemanticType{
					SemanticType: &v1pb.SemanticTypeSetting{Types: types},
				},
			},
		},
	})
	return err
}

func TestGetSettingForMCPSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const salt = "mcp-test-salt-7f3a"
	service, stores := setupSemanticTypeTestService(t, map[string]string{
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
		resp, err := service.GetSetting(settingCallerContext(email, mcp), &v1pb.GetSettingRequest{
			Name: common.SettingNamePrefix + name.String(),
		})
		if err != nil {
			return nil, err
		}
		return resp, nil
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
	service, _ := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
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

	got, err := service.GetSetting(callerCtx, &v1pb.GetSettingRequest{
		Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
	})
	require.NoError(t, err)
	gotTypes := got.GetValue().GetSemanticType().GetTypes()
	require.Len(t, gotTypes, 2)
	require.Equal(t, "customer_id", gotTypes[0].GetId())
	require.Nil(t, gotTypes[0].GetAlgorithm())
	require.Equal(t, "legacy_ssn", gotTypes[1].GetId())
	require.Equal(t, "***", gotTypes[1].GetAlgorithm().GetFullMask().GetSubstitution())
}

func TestSemanticTypesSettingV0BackwardCompatibility(t *testing.T) {
	t.Parallel()
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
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
	got, err := service.GetSetting(callerCtx, &v1pb.GetSettingRequest{
		Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
	})
	require.NoError(t, err)
	gotTypes := got.GetValue().GetSemanticType().GetTypes()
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
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	var audited []*anypb.Any
	callerCtx := withSetServiceData(settingCallerContext("admin@example.com", false), func(a *anypb.Any) { audited = append(audited, a) })
	save := func(capability v1pb.MCPSetting_Capability) {
		t.Helper()
		_, err := service.UpdateSetting(callerCtx, &v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name:  common.SettingNamePrefix + v1pb.Setting_MCP.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{Capability: capability}}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.mcp.capability"}},
		})
		require.NoError(t, err)
	}

	save(v1pb.MCPSetting_DISABLED)
	require.Empty(t, audited, "a save that creates the row has no before-image")
	_, err := stores.GetSetting(ctx, "default", storepb.SettingName_MCP)
	require.NoError(t, err)
	// Another save lands after UpdateSetting's first read and before the lock.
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
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('alpha', 'default', 'Alpha'), ('beta', 'default', 'Beta');`)
	require.NoError(t, err)
	callerCtx := settingCallerContext("admin@example.com", false)
	save := func(setting *v1pb.MCPSetting, paths ...string) (*v1pb.MCPSetting, error) {
		resp, err := service.UpdateSetting(callerCtx, &v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name:  common.SettingNamePrefix + v1pb.Setting_MCP.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: setting}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
		})
		if err != nil {
			return nil, err
		}
		return resp.GetValue().GetMcp(), nil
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

	stored, err := stores.GetMCPSettings(ctx, "default")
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

func TestUpdateMCPSettingCustomized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO project (resource_id, workspace, name) VALUES ('alpha', 'default', 'Alpha')`)
	require.NoError(t, err)
	var audited []*anypb.Any
	callerCtx := withSetServiceData(settingCallerContext("admin@example.com", false), func(a *anypb.Any) { audited = append(audited, a) })
	save := func(validateOnly bool, setting *v1pb.MCPSetting, paths ...string) (*v1pb.MCPSetting, error) {
		resp, err := service.UpdateSetting(callerCtx, &v1pb.UpdateSettingRequest{
			AllowMissing: true,
			ValidateOnly: validateOnly,
			Setting: &v1pb.Setting{
				Name:  common.SettingNamePrefix + v1pb.Setting_MCP.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: setting}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
		})
		if err != nil {
			return nil, err
		}
		return resp.GetValue().GetMcp(), nil
	}
	list := func(rows ...v1pb.MCPSetting_Customized_Row) *v1pb.MCPSetting_Customized {
		return &v1pb.MCPSetting_Customized{AllowedRows: rows}
	}
	const (
		workspace = v1pb.MCPSetting_Customized_READ_WORKSPACE
		propose   = v1pb.MCPSetting_Customized_PROPOSE_CHANGES
		mode      = "value.mcp.capability"
		listPath  = "value.mcp.customized"
	)

	for name, tc := range map[string]struct {
		setting *v1pb.MCPSetting
		paths   []string
		says    string
	}{
		"no list, and none stored":       {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED}, []string{mode}, "customized"},
		"an empty list":                  {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list()}, []string{mode, listPath}, "READ_WORKSPACE"},
		"a list without the basics":      {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list(propose)}, []string{mode, listPath}, "READ_WORKSPACE"},
		"a row that is not one":          {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list(workspace, 999)}, []string{mode, listPath}, "999"},
		"an unspecified row":             {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list(workspace, 0)}, []string{mode, listPath}, "ROW_UNSPECIFIED"},
		"a list under Read-only":         {&v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY, Customized: list(workspace)}, []string{mode, listPath}, "CUSTOMIZED"},
		"a list alone, under Read-write": {&v1pb.MCPSetting{Customized: list(workspace)}, []string{listPath}, "CUSTOMIZED"},
	} {
		_, err := save(false, tc.setting, tc.paths...)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), name)
		require.ErrorContains(t, err, tc.says, name)
	}

	// Proposing works with reading changes, which is off: the page advises, and
	// the API saves it.
	want := []v1pb.MCPSetting_Customized_Row{workspace, propose}
	got, err := save(true, &v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list(want...)}, mode, listPath)
	require.NoError(t, err)
	require.Equal(t, want, got.GetCustomized().GetAllowedRows())
	stored, err := stores.GetSetting(ctx, "default", storepb.SettingName_MCP)
	require.NoError(t, err)
	require.Nil(t, stored, "a check saves nothing")

	got, err = save(false, &v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED, Customized: list(propose, workspace, propose)}, mode, listPath)
	require.NoError(t, err)
	require.Equal(t, v1pb.MCPSetting_CUSTOMIZED, got.GetCapability())
	require.Equal(t, want, got.GetCustomized().GetAllowedRows(), "a row is stored once, in one order")

	got, err = save(false, &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/alpha"}},
		"value.mcp.project_scope", "value.mcp.allowed_projects")
	require.NoError(t, err)
	require.Equal(t, v1pb.MCPSetting_CUSTOMIZED, got.GetCapability(), "a save of the projects keeps the mode")
	require.Equal(t, want, got.GetCustomized().GetAllowedRows(), "and its list")

	for _, other := range []v1pb.MCPSetting_Capability{v1pb.MCPSetting_DISABLED, v1pb.MCPSetting_READ_WRITE} {
		got, err = save(false, &v1pb.MCPSetting{Capability: other}, mode)
		require.NoError(t, err)
		require.Equal(t, other, got.GetCapability())
		require.Equal(t, want, got.GetCustomized().GetAllowedRows(), "another mode keeps the list")
	}

	got, err = save(false, &v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED}, mode)
	require.NoError(t, err)
	require.Equal(t, want, got.GetCustomized().GetAllowedRows(), "coming back uses the stored list")
	require.Equal(t, []string{"projects/alpha"}, got.GetAllowedProjects())

	_, err = save(false, &v1pb.MCPSetting{Customized: list(workspace)}, listPath)
	require.NoError(t, err)
	before := &v1pb.Setting{}
	require.NoError(t, audited[len(audited)-1].UnmarshalTo(before))
	require.Equal(t, want, before.GetValue().GetMcp().GetCustomized().GetAllowedRows(), "the audit log has the list before the change")
}

func TestListSettingsForMCPSessions(t *testing.T) {
	t.Parallel()
	const salt = "mcp-test-salt-7f3a"
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	for name, value := range map[storepb.SettingName]proto.Message{
		storepb.SettingName_MCP: &storepb.MCPSetting{},
		storepb.SettingName_AI:  &storepb.AISetting{ApiKey: "test-secret-ai"},
		storepb.SettingName_EMAIL: &storepb.EmailSetting{Type: storepb.EmailSetting_SMTP, Config: &storepb.EmailSetting_Smtp{
			Smtp: &storepb.EmailSetting_SMTPConfig{Host: "smtp.example.com", Password: "test-secret-mail"},
		}},
		storepb.SettingName_WORKSPACE_PROFILE: &storepb.WorkspaceProfileSetting{DirectorySyncTokenHash: "test-secret-sync"},
		storepb.SettingName_APP_IM: &storepb.AppIMSetting{Settings: []*storepb.AppIMSetting_IMSetting{{
			Type: storepb.WebhookType_SLACK, Payload: &storepb.AppIMSetting_IMSetting_Slack{Slack: &storepb.AppIMSetting_Slack{Token: "test-secret-chat"}},
		}}},
		storepb.SettingName_SEMANTIC_TYPES: &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{md5SemanticType(salt)}},
	} {
		_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: name, Workspace: "default", Value: value})
		require.NoError(t, err)
	}
	list := func(mcp bool) (names []string, serialized string) {
		resp, err := service.ListSettings(settingCallerContext("admin@example.com", mcp), &v1pb.ListSettingsRequest{})
		require.NoError(t, err)
		for _, setting := range resp.GetSettings() {
			names = append(names, setting.GetName())
		}
		encoded, err := protojson.Marshal(resp)
		require.NoError(t, err)
		return names, string(encoded)
	}

	names, serialized := list(true)
	require.NotContains(t, names, "settings/MCP")
	require.Contains(t, names, "settings/SEMANTIC_TYPES")
	require.NotContains(t, serialized, salt)
	require.NotContains(t, serialized, "test-secret")

	names, serialized = list(false)
	require.Contains(t, names, "settings/MCP")
	require.Contains(t, serialized, salt)
	require.NotContains(t, serialized, "test-secret")
}

func md5SemanticType(salt string) *storepb.SemanticTypeSetting_SemanticType {
	return &storepb.SemanticTypeSetting_SemanticType{
		Id: "hashed", Title: "Hashed", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: salt}}},
	}
}

func TestMCPWriteOfSemanticTypesKeepsTheSalt(t *testing.T) {
	t.Parallel()
	const salt = "mcp-test-salt-7f3a"
	hashed := func(title, salt string) *v1pb.SemanticTypeSetting_SemanticType {
		return &v1pb.SemanticTypeSetting_SemanticType{
			Id: "hashed", Title: title, Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: salt}}},
		}
	}
	for name, tc := range map[string]struct {
		mcp  bool
		sent string
		want string
	}{
		"MCP sends back what it read": {true, "", salt},
		"MCP sets a salt":             {true, "another", "another"},
		"the console clears it":       {false, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
			_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{
				Name: storepb.SettingName_SEMANTIC_TYPES, Workspace: "default",
				Value: &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{md5SemanticType(salt)}},
			})
			require.NoError(t, err)

			resp, err := service.UpdateSetting(settingCallerContext("admin@example.com", tc.mcp), &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{
				Name:  "settings/SEMANTIC_TYPES",
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_SemanticType{SemanticType: &v1pb.SemanticTypeSetting{Types: []*v1pb.SemanticTypeSetting_SemanticType{hashed("Renamed", tc.sent)}}}},
			}})
			require.NoError(t, err)
			if tc.mcp {
				require.Empty(t, resp.GetValue().GetSemanticType().GetTypes()[0].GetAlgorithm().GetMd5Mask().GetSalt())
			}
			setting, err := stores.GetSetting(context.Background(), "default", storepb.SettingName_SEMANTIC_TYPES)
			require.NoError(t, err)
			types, ok := setting.Value.(*storepb.SemanticTypeSetting)
			require.True(t, ok)
			require.Equal(t, "Renamed", types.GetTypes()[0].GetTitle())
			require.Equal(t, tc.want, types.GetTypes()[0].GetAlgorithm().GetMd5Mask().GetSalt())
		})
	}
}

func TestMCPWriteOfSemanticTypesKeepsASaltChangedWhileItWaits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, stores := setupSemanticTypeTestService(t, map[string]string{"admin@example.com": "roles/workspaceAdmin"})
	stored := func(salt string) *store.SettingMessage {
		return &store.SettingMessage{Name: storepb.SettingName_SEMANTIC_TYPES, Workspace: "default", Value: &storepb.SemanticTypeSetting{
			Types: []*storepb.SemanticTypeSetting_SemanticType{md5SemanticType(salt)},
		}}
	}
	_, err := stores.UpsertSetting(ctx, stored("old"))
	require.NoError(t, err)
	tx, err := stores.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	rotated, err := protojson.Marshal(stored("rotated").Value)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE setting SET value = $1 WHERE name = 'SEMANTIC_TYPES'`, string(rotated))
	require.NoError(t, err)
	saved := make(chan error, 1)
	go func() {
		_, err := service.UpdateSetting(settingCallerContext("admin@example.com", true), &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{
			Name: "settings/SEMANTIC_TYPES",
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_SemanticType{SemanticType: &v1pb.SemanticTypeSetting{Types: []*v1pb.SemanticTypeSetting_SemanticType{{
				Id: "hashed", Title: "Renamed", Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}},
			}}}}},
		}})
		saved <- err
	}()
	waitForOneLocked(t, stores)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-saved)
	setting, err := stores.GetSetting(ctx, "default", storepb.SettingName_SEMANTIC_TYPES)
	require.NoError(t, err)
	types, ok := setting.Value.(*storepb.SemanticTypeSetting)
	require.True(t, ok)
	require.Equal(t, "Renamed", types.GetTypes()[0].GetTitle())
	require.Equal(t, "rotated", types.GetTypes()[0].GetAlgorithm().GetMd5Mask().GetSalt())
}

// environmentSettingFixture stores two environments, and an instance and its
// database in each.
func environmentSettingFixture(t *testing.T) (*SettingService, *store.Store) {
	t.Helper()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('hr', 'default', 'HR');
		INSERT INTO instance (resource_id, workspace, environment) VALUES ('test-pg', 'default', 'test'), ('prod-pg', 'default', 'prod');
		INSERT INTO db (instance, project, name, environment) VALUES ('test-pg', 'hr', 'app', 'test'), ('prod-pg', 'hr', 'app', 'prod');`)
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_ENVIRONMENT, Workspace: "default", Value: &storepb.EnvironmentSetting{
		Environments: []*storepb.EnvironmentSetting_Environment{{Id: "test", Title: "Test"}, {Id: "prod", Title: "Prod"}},
	}})
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/workspaceAdmin", Members: []string{common.FormatUserEmail("admin@example.com")}})
		return nil
	})
	require.NoError(t, err)
	return &SettingService{store: stores, profile: &config.Profile{}, licenseService: newEnterpriseLicenseService(ctx, t, stores), iamManager: iam.NewManager(stores, false)}, stores
}

func TestRemovingAnEnvironment(t *testing.T) {
	t.Parallel()
	removeTest := &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{
		Name: "settings/ENVIRONMENT",
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Environment{Environment: &v1pb.EnvironmentSetting{
			Environments: []*v1pb.EnvironmentSetting_Environment{{Id: "prod", Title: "Prod"}},
		}}},
	}}
	// holds returns the environments, and those of the instance and the database
	// that started in test.
	holds := func(t *testing.T, stores *store.Store) (ids []string, instance, database string) {
		ctx := context.Background()
		environments, err := stores.GetEnvironment(ctx, "default")
		require.NoError(t, err)
		for _, environment := range environments.GetEnvironments() {
			ids = append(ids, environment.GetId())
		}
		var instanceEnvironment, databaseEnvironment sql.NullString
		require.NoError(t, stores.GetDB().QueryRowContext(ctx, `
			SELECT instance.environment, db.environment FROM instance JOIN db ON db.instance = instance.resource_id WHERE instance.resource_id = 'test-pg'`,
		).Scan(&instanceEnvironment, &databaseEnvironment))
		return ids, instanceEnvironment.String, databaseEnvironment.String
	}
	requireUntouched := func(t *testing.T, stores *store.Store, environments ...string) {
		t.Helper()
		ids, instance, database := holds(t, stores)
		require.Equal(t, environments, ids)
		require.Equal(t, "test", instance)
		require.Equal(t, "test", database)
	}

	t.Run("validating it changes nothing", func(t *testing.T) {
		t.Parallel()
		service, stores := environmentSettingFixture(t)
		request := proto.CloneOf(removeTest)
		request.ValidateOnly = true
		_, err := service.UpdateSetting(settingCallerContext("admin@example.com", false), request)
		require.NoError(t, err)
		requireUntouched(t, stores, "test", "prod")
	})

	t.Run("it clears the environment of what was in it", func(t *testing.T) {
		t.Parallel()
		service, stores := environmentSettingFixture(t)
		_, err := service.UpdateSetting(settingCallerContext("admin@example.com", false), removeTest)
		require.NoError(t, err)
		ids, instance, database := holds(t, stores)
		require.Equal(t, []string{"prod"}, ids)
		require.Empty(t, instance)
		require.Empty(t, database)
	})

	t.Run("a confirmation covers only the environments shown", func(t *testing.T) {
		t.Parallel()
		service, stores := environmentSettingFixture(t)
		callerCtx := settingCallerContext("admin@example.com", true)
		shown, err := service.GetSetting(callerCtx, &v1pb.GetSettingRequest{Name: "settings/ENVIRONMENT"})
		require.NoError(t, err)
		confirmed := auth.WithMCPConfirmedDecision(callerCtx, auth.MCPConfirmedDecision{
			Procedure: v1connect.SettingServiceUpdateSettingProcedure,
			Request:   auth.MCPRequestDigest(removeTest),
			Digest:    auth.MCPValueDigest(shown),
		})
		_, err = stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_ENVIRONMENT, Workspace: "default", Value: &storepb.EnvironmentSetting{
			Environments: []*storepb.EnvironmentSetting_Environment{{Id: "test", Title: "Test"}, {Id: "prod", Title: "Prod"}, {Id: "staging", Title: "Staging"}},
		}})
		require.NoError(t, err)

		_, err = service.UpdateSetting(confirmed, removeTest)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
		require.ErrorContains(t, err, "changed after the user was asked")
		requireUntouched(t, stores, "test", "prod", "staging")
	})

	t.Run("a change saved while it waits leaves everything as it was", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		service, stores := environmentSettingFixture(t)
		callerCtx := settingCallerContext("admin@example.com", true)
		shown, err := service.GetSetting(callerCtx, &v1pb.GetSettingRequest{Name: "settings/ENVIRONMENT"})
		require.NoError(t, err)
		confirmed := auth.WithMCPConfirmedDecision(callerCtx, auth.MCPConfirmedDecision{
			Procedure: v1connect.SettingServiceUpdateSettingProcedure,
			Request:   auth.MCPRequestDigest(removeTest),
			Digest:    auth.MCPValueDigest(shown),
		})
		tx, err := stores.GetDB().BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `UPDATE setting SET value = '{"environments": [{"id": "test", "title": "Renamed"}, {"id": "prod", "title": "Prod"}]}' WHERE name = 'ENVIRONMENT'`)
		require.NoError(t, err)
		saved := make(chan error, 1)
		go func() {
			_, err := service.UpdateSetting(confirmed, removeTest)
			saved <- err
		}()
		waitForOneLocked(t, stores)
		require.NoError(t, tx.Commit())
		require.ErrorContains(t, <-saved, "changed after the user was asked")
		requireUntouched(t, stores, "test", "prod")
	})

	t.Run("an environment added while it waits is cleared too", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		service, stores := environmentSettingFixture(t)
		tx, err := stores.GetDB().BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `
			UPDATE setting SET value = '{"environments": [{"id": "test", "title": "Test"}, {"id": "prod", "title": "Prod"}, {"id": "staging", "title": "Staging"}]}' WHERE name = 'ENVIRONMENT';
			UPDATE instance SET environment = 'staging' WHERE resource_id = 'test-pg';
			UPDATE db SET environment = 'staging' WHERE instance = 'test-pg'`)
		require.NoError(t, err)
		saved := make(chan error, 1)
		go func() {
			_, err := service.UpdateSetting(settingCallerContext("admin@example.com", false), removeTest)
			saved <- err
		}()
		waitForOneLocked(t, stores)
		require.NoError(t, tx.Commit())
		require.NoError(t, <-saved)
		ids, instance, database := holds(t, stores)
		require.Equal(t, []string{"prod"}, ids)
		require.Empty(t, instance)
		require.Empty(t, database)
	})
}

func TestMCPConfirmationOfASettingThatIsReplacedWhole(t *testing.T) {
	t.Parallel()
	callerCtx := overMCP(settingCallerContext("admin@example.com", true))
	for name, tc := range map[string]struct {
		request       *v1pb.UpdateSettingRequest
		before, since proto.Message
	}{
		"semantic types": {
			request: &v1pb.UpdateSettingRequest{AllowMissing: true, Setting: &v1pb.Setting{Name: "settings/SEMANTIC_TYPES", Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_SemanticType{SemanticType: &v1pb.SemanticTypeSetting{Types: []*v1pb.SemanticTypeSetting_SemanticType{{Id: "mine", Title: "Mine"}}}},
			}}},
			before: &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{md5SemanticType("salt")}},
			since:  &storepb.SemanticTypeSetting{Types: []*storepb.SemanticTypeSetting_SemanticType{md5SemanticType("salt"), {Id: "theirs", Title: "Theirs"}}},
		},
		"data classification": {
			request: &v1pb.UpdateSettingRequest{AllowMissing: true, Setting: &v1pb.Setting{Name: "settings/DATA_CLASSIFICATION", Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_DataClassification{DataClassification: &v1pb.DataClassificationSetting{}},
			}}},
			since: &storepb.DataClassificationSetting{Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{Id: "theirs", Title: "Theirs"}}},
		},
		"approval rules": {
			request: &v1pb.UpdateSettingRequest{AllowMissing: true, Setting: &v1pb.Setting{Name: "settings/WORKSPACE_APPROVAL", Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_WorkspaceApproval{WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{}},
			}}},
			before: &storepb.WorkspaceApprovalSetting{},
			since: &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
				Source: storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, Condition: &expr.Expr{Expression: "true"},
				Template: &storepb.ApprovalTemplate{Title: "Theirs", Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, stores := environmentSettingFixture(t)
			forms := newMCPForms(stores, service.licenseService, service.iamManager, service.profile, nil)
			settingName, err := convertStringToSettingName(strings.TrimPrefix(tc.request.GetSetting().GetName(), "settings/"))
			require.NoError(t, err)
			save := func(value proto.Message) {
				_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: settingName, Workspace: "default", Value: value})
				require.NoError(t, err)
			}
			stored := func() proto.Message {
				setting, err := stores.GetSetting(context.Background(), "default", settingName)
				require.NoError(t, err)
				return setting.Value
			}
			// confirm is what the user agrees to now.
			confirm := func() context.Context {
				_, shown, err := forms.describe(callerCtx, v1connect.SettingServiceUpdateSettingProcedure, tc.request)
				require.NoError(t, err)
				return auth.WithMCPConfirmedDecision(callerCtx, auth.MCPConfirmedDecision{
					Procedure: v1connect.SettingServiceUpdateSettingProcedure,
					Request:   auth.MCPRequestDigest(tc.request),
					Digest:    auth.MCPValueDigest(shown),
				})
			}
			if tc.before != nil {
				save(tc.before)
			}
			confirmed := confirm()
			save(tc.since)
			_, err = service.UpdateSetting(confirmed, tc.request)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
			require.True(t, proto.Equal(tc.since, stored()), "the other admin's edit stands")

			validate := proto.CloneOf(tc.request)
			validate.ValidateOnly = true
			_, err = service.UpdateSetting(confirm(), validate)
			require.NoError(t, err)
			require.True(t, proto.Equal(tc.since, stored()), "validating saves nothing")

			_, err = service.UpdateSetting(confirm(), tc.request)
			require.NoError(t, err)
			require.False(t, proto.Equal(tc.since, stored()))
		})
	}
}

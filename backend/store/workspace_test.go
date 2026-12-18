package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"

	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
)

func TestCreateWorkspaceInitializesDefaults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, stores, _ := testcontainer.NewMetadataDB(t)

	const workspaceID = "workspace-defaults"
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID,
		AdditionalSettings: []store.AdditionalSetting{{
			Name:    storepb.SettingName_AI,
			Payload: &storepb.AISetting{},
		}},
	}, "admin@example.com")
	require.NoError(t, err)

	settings, err := stores.ListSettings(ctx, &store.FindSettingMessage{Workspace: workspaceID})
	require.NoError(t, err)
	var names []storepb.SettingName
	for _, setting := range settings {
		names = append(names, setting.Name)
	}
	for _, name := range []storepb.SettingName{
		storepb.SettingName_SYSTEM,
		storepb.SettingName_APP_IM,
		storepb.SettingName_DATA_CLASSIFICATION,
		storepb.SettingName_WORKSPACE_APPROVAL,
		storepb.SettingName_WORKSPACE_PROFILE,
		storepb.SettingName_ENVIRONMENT,
		storepb.SettingName_MCP,
		storepb.SettingName_AI,
	} {
		require.Truef(t, slices.Contains(names, name), "missing setting %s", name)
	}

	mcpSetting, err := stores.GetSetting(ctx, workspaceID, storepb.SettingName_MCP)
	require.NoError(t, err)
	mcp, ok := mcpSetting.Value.(*storepb.MCPSetting)
	require.True(t, ok)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, mcp.Capability)

	environmentSetting, err := stores.GetSetting(ctx, workspaceID, storepb.SettingName_ENVIRONMENT)
	require.NoError(t, err)
	environments, ok := environmentSetting.Value.(*storepb.EnvironmentSetting)
	require.True(t, ok)
	require.Equal(t, []string{"test", "prod"}, []string{
		environments.Environments[0].Id,
		environments.Environments[1].Id,
	})

	defaultProjectID := common.DefaultProjectID(workspaceID)
	project, err := stores.GetProject(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceID: &defaultProjectID})
	require.NoError(t, err)
	require.NotNil(t, project)

	maskingRulePolicy, err := stores.GetMaskingRulePolicy(ctx, workspaceID)
	require.NoError(t, err)
	require.Len(t, maskingRulePolicy.GetRules(), len(masker.DefaultMaskingRules()))
	require.Equal(t, masker.DefaultMaskingRules()[0].GetId(), maskingRulePolicy.GetRules()[0].GetId())
	last := len(masker.DefaultMaskingRules()) - 1
	require.Equal(t, masker.DefaultMaskingRules()[last].GetCondition().GetExpression(), maskingRulePolicy.GetRules()[last].GetCondition().GetExpression())
}

// TestCreateWorkspaceSwitchesEveryReviewRuleOn pins that a new workspace has
// its own review rule policy row, which the workspace SQL Review page updates
// rather than creates, and that each workspace gets exactly one.
func TestCreateWorkspaceSwitchesEveryReviewRuleOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, stores, _ := testcontainer.NewMetadataDB(t)

	workspaceIDs := []string{"review-rules-a", "review-rules-b"}
	for _, workspaceID := range workspaceIDs {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, "admin@example.com")
		require.NoError(t, err)
	}

	for _, workspaceID := range workspaceIDs {
		resourceType := storepb.Policy_WORKSPACE
		policyType := storepb.Policy_REVIEW_RULE
		policies, err := stores.ListPolicies(ctx, &store.FindPolicyMessage{
			Workspace:    workspaceID,
			ResourceType: &resourceType,
			Resource:     new(common.FormatWorkspace(workspaceID)),
			Type:         &policyType,
			ShowAll:      true,
		})
		require.NoError(t, err)
		require.Len(t, policies, 1)
		require.True(t, policies[0].Enforce)
		require.False(t, policies[0].InheritFromParent)
		rules := &storepb.ReviewRulePolicy{}
		require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(policies[0].Payload), rules))
		require.Equal(t, store.GetDefaultReviewRulePolicy().Rules, rules.Rules)
	}
}

func TestListWorkspacesByEmailEvaluatesBindingConditions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)

	const email = "member@example.com"
	activeCondition := `request.time < timestamp("2099-01-01T00:00:00Z")`
	expiredCondition := `request.time < timestamp("2000-01-01T00:00:00Z")`
	tests := []struct {
		workspace  string
		memberType string
		condition  string
		want       bool
	}{
		{workspace: "active-direct", memberType: "direct", condition: activeCondition, want: true},
		{workspace: "expired-direct", memberType: "direct", condition: expiredCondition},
		{workspace: "active-group", memberType: "group", condition: activeCondition, want: true},
		{workspace: "expired-group", memberType: "group", condition: expiredCondition},
		{workspace: "active-all-users", memberType: "allUsers", condition: activeCondition, want: true},
		{workspace: "expired-all-users", memberType: "allUsers", condition: expiredCondition},
	}

	var want []string
	for _, test := range tests {
		_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ($1)`, test.workspace)
		require.NoError(t, err)

		member := common.FormatUserEmail(email)
		switch test.memberType {
		case "group":
			group, err := stores.CreateGroup(ctx, &store.GroupMessage{
				Workspace: test.workspace,
				Email:     test.workspace + "@example.com",
				Title:     test.workspace,
				Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{{
					Member: common.FormatUserEmail(email),
					Role:   storepb.GroupMember_MEMBER,
				}}},
			})
			require.NoError(t, err)
			member = common.FormatGroupEmail(group.Email)
		case "allUsers":
			member = common.AllUsers
		default:
			require.Equal(t, "direct", test.memberType)
		}

		payload, err := protojson.Marshal(&storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role:      "roles/workspaceMember",
			Members:   []string{member},
			Condition: &expr.Expr{Expression: test.condition},
		}}})
		require.NoError(t, err)
		_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
			Workspace:         test.workspace,
			Resource:          common.FormatWorkspace(test.workspace),
			ResourceType:      storepb.Policy_WORKSPACE,
			Payload:           string(payload),
			Type:              storepb.Policy_IAM,
			InheritFromParent: false,
			Enforce:           true,
		})
		require.NoError(t, err)
		if test.want {
			want = append(want, test.workspace)
		}
	}

	workspaces, err := stores.ListWorkspacesByEmail(ctx, &store.FindWorkspaceMessage{
		Email:          email,
		IncludeAllUser: true,
	})
	require.NoError(t, err)
	got := make([]string, 0, len(workspaces))
	for _, workspace := range workspaces {
		got = append(got, workspace.ResourceID)
	}
	slices.Sort(got)
	slices.Sort(want)
	require.Equal(t, want, got)

	for _, test := range tests {
		workspace, err := stores.FindWorkspace(ctx, &store.FindWorkspaceMessage{
			WorkspaceID:    &test.workspace,
			Email:          email,
			IncludeAllUser: true,
		})
		require.NoError(t, err)
		if test.want {
			require.NotNil(t, workspace)
		} else {
			require.Nil(t, workspace)
		}
	}
}

func TestLookupsHonorWorkspace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-a'), ('ws-b');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'ws-a', 'Project A');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'ws-a');
		INSERT INTO db (instance, name, project) VALUES ('instance-a', 'db', 'project-a');
		INSERT INTO db_schema (instance, db_name) VALUES ('instance-a', 'db');
	`)
	require.NoError(t, err)

	// The owner's first read caches the schema, and its second shows that the
	// other workspace's miss leaves the entry usable.
	for _, tc := range []struct {
		workspace string
		found     bool
	}{{"ws-a", true}, {"ws-b", false}, {"ws-a", true}} {
		project, err := s.GetProject(ctx, &store.FindProjectMessage{Workspace: tc.workspace, ResourceID: new("project-a")})
		require.NoError(t, err)
		require.Equal(t, tc.found, project != nil, "project from %s", tc.workspace)

		instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: tc.workspace, ResourceID: new("instance-a")})
		require.NoError(t, err)
		require.Equal(t, tc.found, instance != nil, "instance from %s", tc.workspace)

		schema, err := s.GetDBSchemaSnapshot(ctx, tc.workspace, "instance-a", "db")
		require.NoError(t, err)
		require.Equal(t, tc.found, schema != nil, "schema from %s", tc.workspace)
	}
}

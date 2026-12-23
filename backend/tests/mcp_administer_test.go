package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestMCPAdministersTheApprovalRulesAfterAConfirmation drives
// administer_workspace over a live session: call_api is refused, the tool asks
// once per change, and the rules the user confirmed are stored. The second
// change runs over a stored rule with no approvers, so the rules the tool shows
// and the rules the handler locks must agree for that shape too.
func TestMCPAdministersTheApprovalRulesAfterAConfirmation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	const approvalName = "settings/WORKSPACE_APPROVAL"
	stored := func() []*v1pb.WorkspaceApprovalSetting_Rule {
		setting, err := ctl.settingServiceClient.GetSetting(ctx, connect.NewRequest(&v1pb.GetSettingRequest{Name: approvalName}))
		a.NoError(err)
		return setting.Msg.GetValue().GetWorkspaceApproval().GetRules()
	}
	body := func(rules []*v1pb.WorkspaceApprovalSetting_Rule) map[string]any {
		encoded, err := protojson.Marshal(&v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{
			Name:  approvalName,
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_WorkspaceApproval{WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{Rules: rules}}},
		}})
		a.NoError(err)
		var decoded map[string]any
		a.NoError(json.Unmarshal(encoded, &decoded))
		return decoded
	}
	rule := func(title, condition string, roles ...string) *v1pb.WorkspaceApprovalSetting_Rule {
		return &v1pb.WorkspaceApprovalSetting_Rule{
			Source:    v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
			Condition: &expr.Expr{Expression: condition},
			Template:  &v1pb.ApprovalTemplate{Title: title, Flow: &v1pb.ApprovalFlow{Roles: roles}},
		}
	}
	administer := func(rules []*v1pb.WorkspaceApprovalSetting_Rule) (bool, string) {
		return callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
			"operationId": "SettingService/UpdateSetting",
			"body":        body(rules),
		})
	}

	seeded := stored()
	a.NotEmpty(seeded, "a new workspace stores the Fallback Rule")
	withTest := append(append([]*v1pb.WorkspaceApprovalSetting_Rule{}, seeded...), rule("Test", `resource.environment_id == "test"`))

	direct := callAPIOnSession(ctx, t, session, "SettingService/UpdateSetting", body(withTest))
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "administer_workspace")
	a.Len(stored(), len(seeded), "call_api changed nothing")

	failed, text := administer(withTest)
	a.False(failed, text)
	a.Contains(text, "Applied")
	a.Equal(int32(1), asked.Load())
	a.Len(stored(), len(withTest))

	withProd := append(stored(), rule("Prod", `resource.environment_id == "prod"`, "roles/workspaceDBA"))
	failed, text = administer(withProd)
	a.False(failed, text)
	a.Contains(text, "Applied")
	a.Equal(int32(2), asked.Load())
	after := stored()
	a.Len(after, len(withProd))
	a.Equal(`resource.environment_id == "prod"`, after[len(after)-1].GetCondition().GetExpression())
}

// TestMCPAdministersTheMaskingRulesAfterAConfirmation drives administer_workspace's
// masking entry over a live session: call_api is refused, the first save on a
// workspace with no masking rules creates the policy through allowMissing, and
// a second change over the stored rules is stored as confirmed.
func TestMCPAdministersTheMaskingRulesAfterAConfirmation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: "workspaces/-"}))
	a.NoError(err)
	policyName := workspace.Msg.GetName() + "/policies/masking_rule"
	stored := func() ([]*v1pb.MaskingRulePolicy_MaskingRule, bool) {
		policy, err := ctl.orgPolicyServiceClient.GetPolicy(ctx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil, false
		}
		a.NoError(err)
		return policy.Msg.GetMaskingRulePolicy().GetRules(), true
	}
	body := func(allowMissing bool, rules ...*v1pb.MaskingRulePolicy_MaskingRule) map[string]any {
		encoded, err := protojson.Marshal(&v1pb.UpdatePolicyRequest{
			Policy: &v1pb.Policy{Name: policyName, Type: v1pb.PolicyType_MASKING_RULE,
				Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}}},
			AllowMissing: allowMissing,
		})
		a.NoError(err)
		var decoded map[string]any
		a.NoError(json.Unmarshal(encoded, &decoded))
		return decoded
	}
	rule := func(id, title, condition string, alg *v1pb.Algorithm) *v1pb.MaskingRulePolicy_MaskingRule {
		return &v1pb.MaskingRulePolicy_MaskingRule{Id: id, Condition: &expr.Expr{Expression: condition, Title: title}, Algorithm: alg}
	}
	fullMask := &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "******"}}}
	sha256Mask := &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}}
	administer := func(body map[string]any) (bool, string) {
		return callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
			"operationId": "OrgPolicyService/UpdatePolicy",
			"body":        body,
		})
	}

	seededCount := len(masker.DefaultMaskingRules())
	seeded, found := stored()
	a.True(found, "a new workspace seeds default masking rules")
	a.Len(seeded, seededCount)
	prod := rule("6f1d2c3b-4a5e-4f60-8b7c-9d0e1f2a3b4c", "Personal data in prod",
		`resource.environment_id == "prod" && resource.column_name in ["birth_date", "gender", "amount"]`, fullMask)

	direct := callAPIOnSession(ctx, t, session, "OrgPolicyService/UpdatePolicy", body(false, append(seeded, prod)...))
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "administer_workspace")
	afterDirect, _ := stored()
	a.Len(afterDirect, seededCount, "call_api changed nothing")

	failed, text := administer(body(false, append(seeded, prod)...))
	a.False(failed, text)
	a.Contains(text, "Applied")
	a.Equal(int32(1), asked.Load())
	rules, found := stored()
	a.True(found)
	a.Len(rules, seededCount+1)
	a.NotNil(rules[seededCount].GetAlgorithm().GetFullMask())

	test := rule("0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d", "Test", `resource.environment_id == "test"`, sha256Mask)
	failed, text = administer(body(false, append(rules, test)...))
	a.False(failed, text)
	a.Contains(text, "Applied")
	a.Equal(int32(2), asked.Load())
	rules, _ = stored()
	a.Len(rules, seededCount+2)
	a.Equal(`resource.environment_id == "test"`, rules[seededCount+1].GetCondition().GetExpression())
	a.NotNil(rules[seededCount+1].GetAlgorithm().GetSha256Mask())
}

// TestMCPAdministerMaskingRulesPreservesLegacyMD5Salt verifies that updating a
// sibling masking rule through MCP administer_workspace preserves the stored
// md5_mask.salt in Postgres while never leaking the salt to the MCP session.
func TestMCPAdministerMaskingRulesPreservesLegacyMD5Salt(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	const secretSalt = "legacy-md5-secret-salt-9b2e"

	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: "workspaces/-"}))
	a.NoError(err)
	policyName := workspace.Msg.GetName() + "/policies/masking_rule"

	// Seed a legacy md5_mask rule with a secret salt via the non-MCP API.
	existingResp, err := ctl.orgPolicyServiceClient.GetPolicy(ctx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
	a.NoError(err)
	legacyRule := &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "11111111-2222-4333-8444-555555555555",
		Condition: &expr.Expr{Title: "Legacy SSN MD5", Expression: `resource.column_name == "legacy_ssn"`},
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_Md5Mask{
				Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: secretSalt},
			},
		},
	}
	seededRules := append(existingResp.Msg.GetMaskingRulePolicy().GetRules(), legacyRule)
	_, err = ctl.orgPolicyServiceClient.UpdatePolicy(ctx, connect.NewRequest(&v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: policyName,
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: seededRules},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	}))
	a.NoError(err)

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	// MCP GetPolicy returns the rules with the MD5 salt stripped.
	mcpRead := callAPIOnSession(ctx, t, session, "OrgPolicyService/GetPolicy", map[string]any{"name": policyName})
	a.Equal(http.StatusOK, mcpRead.Status, mcpRead.Error)
	a.NotContains(mcpRead.RawResponse, secretSalt, "MCP GetPolicy must not leak md5_mask.salt")

	var mcpPolicy v1pb.Policy
	a.NoError(common.ProtojsonUnmarshaler.Unmarshal([]byte(mcpRead.RawResponse), &mcpPolicy))
	mcpRules := mcpPolicy.GetMaskingRulePolicy().GetRules()
	a.Len(mcpRules, len(seededRules))
	a.Empty(mcpRules[len(mcpRules)-1].GetAlgorithm().GetMd5Mask().GetSalt())

	// Append a sibling rule and apply through administer_workspace.
	sibling := &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "66666666-7777-4888-8999-aaaaaaaaaaaa",
		Condition: &expr.Expr{Title: "Prod email", Expression: `resource.environment_id == "prod" && resource.column_name == "email"`},
		Algorithm: &v1pb.Algorithm{
			Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}},
		},
	}
	encoded, err := protojson.Marshal(&v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: policyName,
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: append(mcpRules, sibling)},
			},
		},
	})
	a.NoError(err)
	var updateBody map[string]any
	a.NoError(json.Unmarshal(encoded, &updateBody))

	failed, text := callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
		"operationId": "OrgPolicyService/UpdatePolicy",
		"body":        updateBody,
	})
	a.False(failed, text)
	a.Contains(text, "Applied")
	a.NotContains(text, secretSalt)
	a.Equal(int32(1), asked.Load())

	// Non-MCP GetPolicy verifies Postgres retained the secret salt on the untouched legacy rule.
	afterResp, err := ctl.orgPolicyServiceClient.GetPolicy(ctx, connect.NewRequest(&v1pb.GetPolicyRequest{Name: policyName}))
	a.NoError(err)
	afterRules := afterResp.Msg.GetMaskingRulePolicy().GetRules()
	a.Len(afterRules, len(seededRules)+1)
	a.Equal(legacyRule.Id, afterRules[len(seededRules)-1].GetId())
	a.Equal(secretSalt, afterRules[len(seededRules)-1].GetAlgorithm().GetMd5Mask().GetSalt())
	a.Equal(sibling.Id, afterRules[len(seededRules)].GetId())
	a.NotNil(afterRules[len(seededRules)].GetAlgorithm().GetSha256Mask())

	// Subsequent MCP GetPolicy still strips the salt.
	mcpReadAfter := callAPIOnSession(ctx, t, session, "OrgPolicyService/GetPolicy", map[string]any{"name": policyName})
	a.Equal(http.StatusOK, mcpReadAfter.Status, mcpReadAfter.Error)
	a.NotContains(mcpReadAfter.RawResponse, secretSalt)
}

// TestMCPAddsAPostgreSQLInstanceAfterAConfirmation provisions a server of its
// own: the entry refuses sync_databases, so an instance on sharedPgTarget would
// sync every other test's databases.
func TestMCPAddsAPostgreSQLInstanceAfterAConfirmation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))
	pg := provisionPgInstance(t)
	createPgDatabase(t, pg, "hr_staging")

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	const instanceID = "mcp-added-staging"
	instanceName := ctl.project.Name + "/instances/" + instanceID
	body := func(password string) map[string]any {
		dataSource := pg.adminDataSource()
		dataSource.Password = password
		encoded, err := protojson.Marshal(&v1pb.CreateInstanceRequest{
			Parent:     &ctl.project.Name,
			InstanceId: instanceID,
			Instance: &v1pb.Instance{
				Title:       "Staging",
				Engine:      v1pb.Engine_POSTGRES,
				Environment: new("environments/test"),
				Activation:  true,
				DataSources: []*v1pb.DataSource{dataSource},
			},
		})
		a.NoError(err)
		var decoded map[string]any
		a.NoError(json.Unmarshal(encoded, &decoded))
		return decoded
	}
	administer := func(body map[string]any) (bool, string) {
		return callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
			"operationId": "InstanceService/CreateInstance",
			"body":        body,
		})
	}
	added := func() bool {
		_, err := ctl.instanceServiceClient.GetInstance(ctx, connect.NewRequest(&v1pb.GetInstanceRequest{Name: instanceName}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			return false
		}
		a.NoError(err)
		return true
	}

	direct := callAPIOnSession(ctx, t, session, "InstanceService/CreateInstance", body("root-password"))
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "administer_workspace")
	a.False(added(), "call_api added nothing")

	failed, text := administer(body("not-the-password"))
	a.True(failed, text)
	a.Contains(text, "CONNECTION_TEST_FAILED")
	a.Contains(text, "password authentication failed")
	a.NotContains(text, "not-the-password")
	a.Equal(int32(1), asked.Load())
	a.False(added(), "a failed connection test adds nothing")

	failed, text = administer(body("root-password"))
	a.False(failed, text)
	a.Contains(text, `Added: instance "`+instanceID+`" in project "`+strings.TrimPrefix(ctl.project.Name, "projects/")+`", environment "test".`)
	a.Contains(text, "Bytebase synced its databases into the project.")
	a.NotContains(text, "root-password")
	a.Equal(int32(2), asked.Load())
	a.True(added())
	database, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: instanceName + "/databases/hr_staging"}))
	a.NoError(err)
	a.Equal(ctl.project.Name, database.Msg.Project)
	a.Equal("environments/test", database.Msg.GetEffectiveEnvironment())
}

func TestMCPCreatesAWorkloadIdentityAfterAConfirmation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	projectID := strings.TrimPrefix(ctl.project.Name, "projects/")
	email := "deploy-ci@" + projectID + ".workload.bytebase.com"
	member := "workloadIdentity:" + email
	body := map[string]any{
		"parent":             ctl.project.Name,
		"workloadIdentityId": "deploy-ci",
		"workloadIdentity": map[string]any{
			"title": "Deploy CI",
			"workloadIdentityConfig": map[string]any{
				"providerType":   "GITHUB",
				"subjectPattern": "repo:acme-corp/deploy:*",
			},
		},
	}
	created := func() *v1pb.WorkloadIdentity {
		resp, err := ctl.workloadIdentityServiceClient.GetWorkloadIdentity(ctx, connect.NewRequest(&v1pb.GetWorkloadIdentityRequest{Name: "workloadIdentities/" + email}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil
		}
		a.NoError(err)
		return resp.Msg
	}
	granted := func() bool {
		policy, err := ctl.projectServiceClient.GetIamPolicy(ctx, connect.NewRequest(&v1pb.GetIamPolicyRequest{Resource: ctl.project.Name}))
		a.NoError(err)
		for _, binding := range policy.Msg.Bindings {
			if binding.Role == "roles/gitopsServiceAgent" && binding.GetCondition().GetExpression() == "" && slices.Contains(binding.Members, member) {
				return true
			}
		}
		return false
	}

	direct := callAPIOnSession(ctx, t, session, "WorkloadIdentityService/CreateWorkloadIdentity", body)
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "administer_workspace")
	a.Nil(created(), "call_api created nothing")

	policy, err := ctl.projectServiceClient.GetIamPolicy(ctx, connect.NewRequest(&v1pb.GetIamPolicyRequest{Resource: ctl.project.Name}))
	a.NoError(err)
	policy.Msg.Bindings = append(policy.Msg.Bindings, &v1pb.Binding{Role: "roles/projectOwner", Members: []string{member}})
	encoded, err := protojson.Marshal(&v1pb.SetIamPolicyRequest{Resource: ctl.project.Name, Policy: policy.Msg})
	a.NoError(err)
	var grantBody map[string]any
	a.NoError(json.Unmarshal(encoded, &grantBody))
	grant := callAPIOnSession(ctx, t, session, "ProjectService/SetIamPolicy", grantBody)
	a.Equal(http.StatusForbidden, grant.Status, grant.Error)
	a.Contains(grant.Error, "administer_workspace")

	failed, text := callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
		"operationId": "WorkloadIdentityService/CreateWorkloadIdentity",
		"body":        body,
	})
	a.False(failed, text)
	a.Contains(text, `Created: workload identity "`+email+`" in project "`+projectID+`", with the GitOps Service Agent role there.`)
	a.Equal(int32(1), asked.Load())
	identity := created()
	a.NotNil(identity)
	a.Equal("https://token.actions.githubusercontent.com", identity.GetWorkloadIdentityConfig().GetIssuerUrl())
	a.Equal([]string{"bytebase"}, identity.GetWorkloadIdentityConfig().GetAllowedAudiences())
	a.Equal("repo:acme-corp/deploy:*", identity.GetWorkloadIdentityConfig().GetSubjectPattern())
	a.True(granted(), "the identity holds the GitOps Service Agent role with no condition")

	listed := callAPIOnSession(ctx, t, session, "WorkloadIdentityService/ListWorkloadIdentities", map[string]any{"parent": ctl.project.Name})
	a.Equal(http.StatusOK, listed.Status, listed.Error)
	a.Contains(listed.RawResponse, email, "the reads are served, so the agent sees what exists")

	// The files for the identity: a database in prod gives one deploy job.
	instance := createPgInstance(ctx, t, ctl, "mcp-gitops")
	databaseName := generateRandomString("gitopsdb")
	a.NoError(ctl.createDatabase(ctx, ctl.project, instance, nil, databaseName, ""))
	database := instance.Name + "/databases/" + databaseName

	failed, text = callToolOnSession(ctx, t, session, "get_gitops_workflow", map[string]any{
		"project":          projectID,
		"targets":          []string{database},
		"workloadIdentity": email,
	})
	a.False(failed, text)
	for _, want := range []string{
		`GitOps workflow files for project "` + projectID + `", for GitHub Actions.`,
		"Deploy order: prod (1 database).",
		`whose subject pattern is "repo:acme-corp/deploy:*"`,
		"Its roles in the project: GitOps Service Agent.",
		"=== .github/workflows/bytebase-review.yml ===",
		"=== .github/workflows/bytebase-deploy.yml ===",
		`BYTEBASE_URL: "` + ctl.profile.ExternalURL + `"`,
		"BYTEBASE_WORKLOAD_IDENTITY: " + email,
		"--targets=" + database + " \\",
		"  deploy-to-prod:",
	} {
		a.Contains(text, want)
	}

	failed, text = callToolOnSession(ctx, t, session, "get_gitops_workflow", map[string]any{
		"project":          projectID,
		"targets":          []string{instance.Name + "/databases/missing"},
		"workloadIdentity": email,
	})
	a.True(failed, text)
	a.Contains(text, "INVALID_TARGETS")
}

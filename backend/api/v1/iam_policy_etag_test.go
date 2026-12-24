package v1

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// GetIamPolicy hands the etag back inside the policy, so the round-trip a
// read-modify-write performs carries it in `policy.etag` and leaves the request
// field empty. Reading only the request field discarded it, and two admins
// editing permissions at once silently lost one edit.
func TestRequestedIamPolicyEtag(t *testing.T) {
	testCases := []struct {
		name        string
		request     *v1pb.SetIamPolicyRequest
		want        string
		wantInvalid bool
	}{
		{
			name:    "round-tripped inside the policy",
			request: &v1pb.SetIamPolicyRequest{Policy: &v1pb.IamPolicy{Etag: "1756000000000"}},
			want:    "1756000000000",
		},
		{
			name:    "set on the request",
			request: &v1pb.SetIamPolicyRequest{Etag: "1756000000000", Policy: &v1pb.IamPolicy{}},
			want:    "1756000000000",
		},
		{
			name:    "both, agreeing",
			request: &v1pb.SetIamPolicyRequest{Etag: "1756000000000", Policy: &v1pb.IamPolicy{Etag: "1756000000000"}},
			want:    "1756000000000",
		},
		{
			name:        "both, disagreeing",
			request:     &v1pb.SetIamPolicyRequest{Etag: "1756000000000", Policy: &v1pb.IamPolicy{Etag: "1756000000001"}},
			wantInvalid: true,
		},
		{
			name:    "neither, so no check is asked for",
			request: &v1pb.SetIamPolicyRequest{Policy: &v1pb.IamPolicy{}},
			want:    "",
		},
		{
			name:    "no policy at all",
			request: &v1pb.SetIamPolicyRequest{},
			want:    "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a := require.New(t)
			etag, err := requestedIamPolicyEtag(tc.request)
			if tc.wantInvalid {
				a.Error(err)
				a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
				return
			}
			a.NoError(err)
			a.Equal(tc.want, etag)
		})
	}
}

// The workspace a SetIamPolicy call writes comes from the token, but the audit
// log records the resource the caller named. Accepting a name that points
// somewhere else would attribute a real permission change to the wrong
// workspace, so the two have to agree.
func TestWorkspaceResourceMatches(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name     string
		resource string
		want     bool
	}{
		{name: "the caller's own workspace", resource: "workspaces/ws-a", want: true},
		{name: "unset", resource: "", want: true},
		{name: "the console's placeholder", resource: "workspaces/-", want: true},
		{name: "another workspace", resource: "workspaces/ws-b", want: false},
		{name: "not a workspace at all", resource: "projects/ws-a", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, workspaceResourceMatches(tc.resource, "ws-a"))
		})
	}
}

func TestMCPConfirmationOfRoleAssignments(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	iamManager := iam.NewManager(stores, false)
	profile := &config.Profile{}
	licenses := newEnterpriseLicenseService(ctx, t, stores)
	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO principal (name, email, password_hash) VALUES ('Alice', 'alice@example.com', 'unused'), ('Bob', 'bob@example.com', 'unused')`)
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "default", Value: &storepb.WorkspaceProfileSetting{}})
	require.NoError(t, err)
	forms := newMCPForms(stores, licenses, iamManager, profile, nil)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})

	for _, tc := range []struct {
		resource, procedure, role string
		resourceType              storepb.Policy_Resource
		set                       func(context.Context, *v1pb.SetIamPolicyRequest) (*v1pb.IamPolicy, error)
	}{
		{"projects/project-a", v1connect.ProjectServiceSetIamPolicyProcedure, "roles/projectOwner", storepb.Policy_PROJECT, forms.projects.SetIamPolicy},
		{"workspaces/default", v1connect.WorkspaceServiceSetIamPolicyProcedure, "roles/workspaceAdmin", storepb.Policy_WORKSPACE, forms.workspaces.SetIamPolicy},
	} {
		grant := func(email string) {
			_, err := stores.PatchIamPolicy(ctx, "default", tc.resourceType, tc.resource, func(policy *storepb.IamPolicy) error {
				policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: tc.role, Members: []string{common.FormatUserEmail(email)}, Condition: &expr.Expr{}})
				return nil
			})
			require.NoError(t, err)
		}
		grant("alice@example.com")
		// The request carries no etag, so only the confirmation guards it.
		request := &v1pb.SetIamPolicyRequest{Resource: tc.resource, Policy: &v1pb.IamPolicy{Bindings: []*v1pb.Binding{{Role: tc.role, Members: []string{"user:alice@example.com"}}}}}
		confirm := func() context.Context {
			_, shown, err := forms.describe(mcpCtx, tc.procedure, request)
			require.NoError(t, err)
			return auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{
				Procedure: tc.procedure, Request: auth.MCPRequestDigest(request), Digest: auth.MCPValueDigest(shown),
			})
		}
		confirmed := confirm()
		grant("bob@example.com")
		_, err := tc.set(confirmed, request)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%s: %v", tc.resource, err)

		saved, err := tc.set(confirm(), request)
		require.NoError(t, err, tc.resource)
		require.Len(t, saved.GetBindings(), 1, tc.resource)
	}
}

// What an update replaces, or whether it creates, may change after the user
// answers. The handler refuses it then, and saves it once they confirm again.
func TestMCPConfirmationOfUpdates(t *testing.T) {
	t.Parallel()
	ctx, forms := newConsoleParityFixture(t)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	forms.profile.ExternalURL = "https://bb.example.com"
	exec := func(statement string) {
		_, err := forms.store.GetDB().ExecContext(ctx, statement)
		require.NoError(t, err, statement)
	}
	const (
		sources    = `{"title": "Prod", "engine": "POSTGRES", "syncDatabases": {"databases": ["%s"]}, "dataSources": [{"id": "admin", "type": "ADMIN", "host": "db.example.com", "extraConnectionParameters": {"a": "%s"}}]}`
		identity   = `{"providerType": "GITHUB", "issuerUrl": "https://token.actions.githubusercontent.com", "allowedAudiences": ["%s"], "subjectPattern": "repo:acme@1/app:*"}`
		provider   = `{"issuer": "https://okta.example.com", "clientId": "%s", "clientSecret": "s", "fieldMapping": {"identifier": "email"}}`
		reviewRule = `{"sqlReviewRules": [{"type": "TABLE_REQUIRE_PK", "level": "%s", "engine": "POSTGRES"}]}`
	)
	exec(fmt.Sprintf(`
		INSERT INTO db_group (project, resource_id, name, expression) VALUES ('project-a', 'all', 'All', '{"expression": "true"}');
		INSERT INTO review_config (id, workspace, name, payload) VALUES ('rules', 'default', 'Rules', '%s');
		INSERT INTO project_webhook (resource_id, project, payload) VALUES ('hook', 'project-a', '{"type": "SLACK", "title": "Hook", "url": "https://hooks.slack.com/services/x", "activities": ["ISSUE_CREATED"]}');
		INSERT INTO workload_identity (workspace, name, email, config) VALUES ('default', 'CI', 'ci@workload.bytebase.com', '%s');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-c', 'default', 'Project C');
		INSERT INTO db (instance, name, project) VALUES ('prod', 'app', 'project-a');
		INSERT INTO service_account (email, name, workspace, service_key_hash) VALUES ('ci@service.bytebase.com', 'CI', 'default', 'x');
		UPDATE instance SET metadata = '%s' WHERE resource_id = 'prod'`,
		fmt.Sprintf(reviewRule, "ERROR"), fmt.Sprintf(identity, "bytebase"), fmt.Sprintf(sources, "a", "1")))

	mask := func(paths ...string) *fieldmaskpb.FieldMask { return &fieldmaskpb.FieldMask{Paths: paths} }
	sharer := func(allowMissing bool) *v1pb.UpdateRoleRequest {
		return &v1pb.UpdateRoleRequest{Role: &v1pb.Role{Name: "roles/sharer", Permissions: []string{"bb.roles.list"}}, UpdateMask: mask("permissions"), AllowMissing: allowMissing}
	}
	syncing := func(database string) *v1pb.UpdateInstanceRequest {
		return &v1pb.UpdateInstanceRequest{Instance: &v1pb.Instance{Name: "instances/prod", SyncDatabases: &v1pb.SyncDatabases{Databases: []string{database}}}, UpdateMask: mask("sync_databases")}
	}
	renaming := func(label string) *v1pb.UpdateDatabaseRequest {
		return &v1pb.UpdateDatabaseRequest{Database: &v1pb.Database{Name: "instances/prod/databases/app", Labels: map[string]string{"team": label}}, UpdateMask: mask("labels")}
	}
	savingSetting := func(name string, value *v1pb.SettingValue, path, change string) updateCase {
		return confirmedUpdate(name+" "+path, v1connect.SettingServiceUpdateSettingProcedure, forms.settings.UpdateSetting,
			&v1pb.UpdateSettingRequest{AllowMissing: true, Setting: &v1pb.Setting{Name: "settings/" + name, Value: value}, UpdateMask: mask(path)},
			`INSERT INTO setting (workspace, name, value) VALUES ('default', '`+name+`', '`+change+`') ON CONFLICT (workspace, name) DO UPDATE SET value = EXCLUDED.value`)
	}
	exec(`INSERT INTO setting (workspace, name, value) VALUES ('default', 'APP_IM', '{"settings": [{"type": "FEISHU", "feishu": {"appId": "a", "appSecret": "s"}}]}'),
		('default', 'EMAIL', '{"from": "bb@example.com", "type": "SMTP", "smtp": {"host": "smtp.example.com", "port": 25}}'),
		('default', 'EXPORT', '{"sharepoint": {"tenantId": "44444444-4444-4444-4444-444444444444", "clientId": "33333333-3333-3333-3333-333333333333", "clientSecret": "s"}}')
		ON CONFLICT (workspace, name) DO UPDATE SET value = EXCLUDED.value`)
	cases := []updateCase{
		savingSetting("WORKSPACE_PROFILE", &v1pb.SettingValue{Value: &v1pb.SettingValue_WorkspaceProfile{WorkspaceProfile: &v1pb.WorkspaceProfileSetting{Domains: []string{"mine.example.com"}}}},
			"value.workspace_profile.domains", `{"domains": ["theirs.example.com"]}`),
		savingSetting("APP_IM", &v1pb.SettingValue{Value: &v1pb.SettingValue_AppIm{AppIm: &v1pb.AppIMSetting{}}},
			"value.app_im.feishu", `{"settings": [{"type": "FEISHU", "feishu": {"appId": "a", "appSecret": "s"}}, {"type": "SLACK", "slack": {"token": "theirs"}}]}`),
		savingSetting("AI", &v1pb.SettingValue{Value: &v1pb.SettingValue_Ai{Ai: &v1pb.AISetting{Endpoint: "https://mine.example.com"}}},
			"value.ai.endpoint", `{"endpoint": "https://theirs.example.com"}`),
		savingSetting("EXPORT", &v1pb.SettingValue{Value: &v1pb.SettingValue_Export{Export: &v1pb.ExportSetting{Sharepoint: &v1pb.SharePointSetting{TenantId: "11111111-1111-1111-1111-111111111111"}}}},
			"value.export.sharepoint.tenant_id", `{"sharepoint": {"tenantId": "22222222-2222-2222-2222-222222222222", "clientId": "33333333-3333-3333-3333-333333333333", "clientSecret": "s"}}`),
		savingSetting("EMAIL", &v1pb.SettingValue{Value: &v1pb.SettingValue_Email{Email: &v1pb.EmailSetting{From: "mine@example.com"}}},
			"value.email.from", `{"from": "theirs@example.com", "type": "SMTP", "smtp": {"host": "smtp.example.com", "port": 25}}`),
		confirmedUpdate("a group's members", v1connect.GroupServiceUpdateGroupProcedure, forms.userGroups.UpdateGroup,
			&v1pb.UpdateGroupRequest{Group: &v1pb.Group{Name: "groups/admins@example.com", Members: []*v1pb.GroupMember{{Member: "users/creator@example.com", Role: v1pb.GroupMember_OWNER}, {Member: "users/bob@example.com", Role: v1pb.GroupMember_MEMBER}}}, UpdateMask: mask("members")},
			`UPDATE user_group SET payload = '{"members": [{"member": "users/creator@example.com", "role": "MEMBER"}]}' WHERE email = 'admins@example.com'`),
		confirmedUpdate("a role's permissions", v1connect.RoleServiceUpdateRoleProcedure, forms.roles.UpdateRole, sharer(false),
			`UPDATE role SET permissions = '{"permissions": ["bb.projects.get"]}' WHERE resource_id = 'sharer'`),
		confirmedUpdate("a sign-in provider's configuration", v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure, forms.providers.UpdateIdentityProvider,
			&v1pb.UpdateIdentityProviderRequest{IdentityProvider: &v1pb.IdentityProvider{Name: "idps/okta", Type: v1pb.IdentityProviderType_OIDC, Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_OidcConfig{OidcConfig: &v1pb.OIDCIdentityProviderConfig{
				Issuer: "https://okta.example.com", ClientId: "mine", ClientSecret: "s", Scopes: []string{"openid"}, FieldMapping: &v1pb.FieldMapping{Identifier: "email"},
			}}}}, UpdateMask: mask("config")},
			fmt.Sprintf(`UPDATE idp SET config = '`+provider+`' WHERE resource_id = 'okta'`, "theirs")),
		confirmedUpdate("a review config's rules", v1connect.ReviewConfigServiceUpdateReviewConfigProcedure, forms.reviews.UpdateReviewConfig,
			&v1pb.UpdateReviewConfigRequest{ReviewConfig: &v1pb.ReviewConfig{Name: "reviewConfigs/rules", Rules: []*v1pb.SQLReviewRule{{Type: v1pb.SQLReviewRule_TABLE_NO_FOREIGN_KEY, Level: v1pb.SQLReviewRule_ERROR, Engine: v1pb.Engine_POSTGRES}}}, UpdateMask: mask("rules")},
			fmt.Sprintf(`UPDATE review_config SET payload = '`+reviewRule+`' WHERE id = 'rules'`, "WARNING")),
		confirmedUpdate("a workload identity's configuration", v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure, forms.workloads.UpdateWorkloadIdentity,
			&v1pb.UpdateWorkloadIdentityRequest{WorkloadIdentity: &v1pb.WorkloadIdentity{Name: "workloadIdentities/ci@workload.bytebase.com", WorkloadIdentityConfig: &v1pb.WorkloadIdentityConfig{
				ProviderType: v1pb.WorkloadIdentityConfig_GITHUB, IssuerUrl: "https://token.actions.githubusercontent.com", AllowedAudiences: []string{"mine"}, SubjectPattern: "repo:acme@1/app:*",
			}}, UpdateMask: mask("workload_identity_config")},
			fmt.Sprintf(`UPDATE workload_identity SET config = '`+identity+`' WHERE email = 'ci@workload.bytebase.com'`, "theirs")),
		confirmedUpdate("a database group's condition", v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure, forms.groups.UpdateDatabaseGroup,
			&v1pb.UpdateDatabaseGroupRequest{DatabaseGroup: &v1pb.DatabaseGroup{Name: "projects/project-a/databaseGroups/all", DatabaseExpr: &expr.Expr{Expression: `resource.environment_id == "prod"`}}, UpdateMask: mask("database_expr")},
			`UPDATE db_group SET expression = '{"expression": "false"}' WHERE resource_id = 'all'`),
		confirmedUpdate("what a webhook reports", v1connect.ProjectServiceUpdateWebhookProcedure, forms.projects.UpdateWebhook,
			&v1pb.UpdateWebhookRequest{Webhook: &v1pb.Webhook{Name: "projects/project-a/webhooks/hook", NotificationTypes: []v1pb.Activity_Type{v1pb.Activity_PIPELINE_FAILED}}, UpdateMask: mask("notification_type")},
			`UPDATE project_webhook SET payload = jsonb_set(payload, '{activities}', '["ISSUE_APPROVED"]') WHERE resource_id = 'hook'`),
		confirmedUpdate("the databases an instance syncs", v1connect.InstanceServiceUpdateInstanceProcedure, forms.instances.UpdateInstance, syncing("mine"),
			fmt.Sprintf(`UPDATE instance SET metadata = '`+sources+`' WHERE resource_id = 'prod'`, "theirs", "1")),
		confirmedUpdate("the databases instances sync", v1connect.InstanceServiceBatchUpdateInstancesProcedure, forms.instances.BatchUpdateInstances,
			&v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{syncing("again")}},
			fmt.Sprintf(`UPDATE instance SET metadata = '`+sources+`' WHERE resource_id = 'prod'`, "theirs again", "1")),
		confirmedUpdate("a data source's parameters", v1connect.InstanceServiceUpdateDataSourceProcedure, forms.instances.UpdateDataSource,
			&v1pb.UpdateDataSourceRequest{Name: "instances/prod", DataSource: &v1pb.DataSource{Id: "admin", ExtraConnectionParameters: map[string]string{"b": "2"}}, UpdateMask: mask("extra_connection_parameters")},
			fmt.Sprintf(`UPDATE instance SET metadata = '`+sources+`' WHERE resource_id = 'prod'`, "a", "theirs")),
		confirmedUpdate("a database's labels", v1connect.DatabaseServiceUpdateDatabaseProcedure, forms.databases.UpdateDatabase, renaming("mine"),
			`UPDATE db SET metadata = '{"labels": {"team": "theirs"}}' WHERE instance = 'prod' AND name = 'app'`),
		confirmedUpdate("a database's project", v1connect.DatabaseServiceUpdateDatabaseProcedure, forms.databases.UpdateDatabase,
			&v1pb.UpdateDatabaseRequest{Database: &v1pb.Database{Name: "instances/prod/databases/app", Project: "projects/project-b"}, UpdateMask: mask("project")},
			`UPDATE db SET project = 'project-c' WHERE instance = 'prod' AND name = 'app'`),
		confirmedUpdate("a database's environment", v1connect.DatabaseServiceUpdateDatabaseProcedure, forms.databases.UpdateDatabase,
			&v1pb.UpdateDatabaseRequest{Database: &v1pb.Database{Name: "instances/prod/databases/app"}, UpdateMask: mask("environment")},
			`UPDATE db SET environment = 'prod' WHERE instance = 'prod' AND name = 'app'`),
		confirmedUpdate("databases' labels", v1connect.DatabaseServiceBatchUpdateDatabasesProcedure, forms.databases.BatchUpdateDatabases,
			&v1pb.BatchUpdateDatabasesRequest{Parent: "-", Requests: []*v1pb.UpdateDatabaseRequest{renaming("again")}},
			`UPDATE db SET metadata = '{"labels": {"team": "theirs again"}}' WHERE instance = 'prod' AND name = 'app'`),
		confirmedUpdate("whether a project needs approval", v1connect.ProjectServiceUpdateProjectProcedure, forms.projects.UpdateProject,
			&v1pb.UpdateProjectRequest{Project: &v1pb.Project{Name: "projects/project-a"}, UpdateMask: mask("require_issue_approval")},
			`UPDATE project SET setting = setting || '{"requireIssueApproval": true}' WHERE resource_id = 'project-a'`),
		confirmedUpdate("a service account's title", v1connect.ServiceAccountServiceUpdateServiceAccountProcedure, forms.accounts.UpdateServiceAccount,
			&v1pb.UpdateServiceAccountRequest{ServiceAccount: &v1pb.ServiceAccount{Name: "serviceAccounts/ci@service.bytebase.com", Title: "Mine"}, UpdateMask: mask("title", "service_key")},
			`UPDATE service_account SET name = 'Theirs' WHERE email = 'ci@service.bytebase.com'`),
		confirmedUpdate("a role deleted meanwhile", v1connect.RoleServiceUpdateRoleProcedure, forms.roles.UpdateRole, sharer(true), `DELETE FROM role WHERE resource_id = 'sharer'`),
	}
	covered := map[string]bool{
		// Other tests cover these.
		"settings/WORKSPACE_APPROVAL": true, "settings/ENVIRONMENT": true, "settings/SEMANTIC_TYPES": true, "settings/DATA_CLASSIFICATION": true,
		v1connect.OrgPolicyServiceUpdatePolicyProcedure:                true,
		v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure: true,
		// A workspace's title and logo are saved without asking.
		v1connect.WorkspaceServiceUpdateWorkspaceProcedure: true,
	}
	for _, tc := range cases {
		covered[tc.procedure] = true
		if request, ok := tc.request.(*v1pb.UpdateSettingRequest); ok {
			covered[request.GetSetting().GetName()] = true
		}
	}
	for name := range mcpSettingTexts {
		require.True(t, covered["settings/"+name.String()], "%s has no case here", name)
	}
	for procedure := range mcpGeneralForms {
		require.Contains(t, mcpSaveChecks, procedure)
		if strings.Contains(procedure, "/Update") || strings.Contains(procedure, "/BatchUpdate") {
			require.True(t, covered[procedure], "%s has no case here", procedure)
		}
	}
	confirm := func(tc updateCase) context.Context {
		change, stored, err := forms.describe(mcpCtx, tc.procedure, tc.request)
		require.NoError(t, err, tc.name)
		require.NotNil(t, change, tc.name)
		digest := mcpChangeDigest(change, tc.request, stored)
		confirmed, err := confirmMCPChange(auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{
			Procedure: tc.procedure, Actions: change.Actions, Request: auth.MCPRequestDigest(tc.request), Digest: digest,
		}), tc.procedure, tc.request, change, stored)
		require.NoError(t, err, tc.name)
		return confirmed
	}
	for _, tc := range cases {
		confirmed := confirm(tc)
		exec(tc.change)
		err := tc.call(confirmed)
		require.ErrorContains(t, err, "changed after the user was asked", tc.name)
		require.NoError(t, tc.call(confirm(tc)), tc.name)
	}

	// A field the mask does not name may change, unless the write would undo it.
	domains := cases[0]
	confirmed := confirm(domains)
	exec(`UPDATE setting SET value = value || '{"disallowSignup": true}' WHERE workspace = 'default' AND name = 'WORKSPACE_PROFILE'`)
	require.NoError(t, domains.call(confirmed))
	for _, tc := range []struct{ procedure, name, lock, change string }{
		{v1connect.ProjectServiceUpdateProjectProcedure, "project", `project WHERE resource_id = 'project-a'`, `project SET setting = setting || '{"allowSelfApproval": true}' WHERE resource_id = 'project-a'`},
		{v1connect.ProjectServiceUpdateWebhookProcedure, "webhook", `project_webhook WHERE resource_id = 'hook'`, `project_webhook SET payload = payload || '{"directMessage": true}' WHERE resource_id = 'hook'`},
	} {
		saving := cases[slices.IndexFunc(cases, func(c updateCase) bool { return c.procedure == tc.procedure })]
		confirmed := confirm(saving)
		tx, err := forms.store.GetDB().BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, "SELECT 1 FROM "+tc.lock+" FOR UPDATE")
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- saving.call(confirmed) }()
		waitForOneLocked(t, forms.store)
		_, err = tx.ExecContext(ctx, "UPDATE "+tc.change)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		require.ErrorContains(t, <-done, "changed after the user was asked", tc.name)
	}

	// The mail server is merged onto the row the save locks.
	mail := cases[slices.IndexFunc(cases, func(c updateCase) bool { return strings.HasPrefix(c.name, "EMAIL") })]
	confirmed = confirm(mail)
	tx, err := forms.store.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE setting SET value = jsonb_set(value, '{smtp,host}', '"moved.example.com"') WHERE workspace = 'default' AND name = 'EMAIL'`)
	require.NoError(t, err)
	done := make(chan error, 1)
	var before *anypb.Any
	go func() { done <- mail.call(withSetServiceData(confirmed, func(a *anypb.Any) { before = a })) }()
	waitForOneLocked(t, forms.store)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-done)
	saved, err := forms.store.GetSetting(ctx, "default", storepb.SettingName_EMAIL)
	require.NoError(t, err)
	require.Equal(t, "moved.example.com", messageAs[*storepb.EmailSetting](saved.Value).GetSmtp().GetHost())
	audited := &v1pb.Setting{}
	require.NoError(t, before.UnmarshalTo(audited))
	require.Equal(t, "moved.example.com", audited.GetValue().GetEmail().GetSmtp().GetHost(), "the audit log has the value that was replaced")

	twice := renaming("mine")
	_, _, err = forms.describe(mcpCtx, v1connect.DatabaseServiceBatchUpdateDatabasesProcedure, &v1pb.BatchUpdateDatabasesRequest{Parent: "-", Requests: []*v1pb.UpdateDatabaseRequest{twice, twice}})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), err)
	require.ErrorContains(t, err, "twice")

	// A data source with nothing in the masked field reads like no data source.
	replace := &v1pb.UpdateDataSourceRequest{Name: "instances/prod", DataSource: &v1pb.DataSource{Id: "reader", ExtraConnectionParameters: map[string]string{"b": "2"}}, UpdateMask: mask("extra_connection_parameters")}
	exec(`UPDATE instance SET metadata = jsonb_set(metadata, '{dataSources}', metadata->'dataSources' || '[{"id": "reader", "type": "READ_ONLY", "host": "db.example.com"}]') WHERE resource_id = 'prod'`)
	_, shown, err := forms.describe(mcpCtx, v1connect.InstanceServiceUpdateDataSourceProcedure, replace)
	require.NoError(t, err)
	gone := updateAsConfirmed(auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{Request: auth.MCPRequestDigest(replace), Digest: auth.MCPValueDigest(shown)}),
		replace.GetUpdateMask().GetPaths(), storedDataSourceIn("reader"))
	instance, err := forms.store.GetInstanceByResourceID(ctx, "prod")
	require.NoError(t, err)
	require.NoError(t, gone(instance))
	instance.Metadata.DataSources = instance.Metadata.DataSources[:1]
	require.ErrorContains(t, gone(instance), "changed after the user was asked")

	// The role is confirmed as a create, and exists by the time it is saved.
	exec(`DELETE FROM role WHERE resource_id = 'sharer'`)
	_, stored, err := forms.describe(mcpCtx, v1connect.RoleServiceUpdateRoleProcedure, sharer(true))
	require.NoError(t, err)
	require.Nil(t, stored)
	exec(`INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('default', 'sharer', 'Theirs', '', '{}')`)
	_, err = forms.roles.UpdateRole(auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{Request: auth.MCPRequestDigest(sharer(true))}), sharer(true))
	require.ErrorContains(t, err, "changed after the user was asked")
}

type updateCase struct {
	name, procedure string
	request         proto.Message
	// change is what someone else saves while the user is asked.
	change string
	call   func(context.Context) error
}

func confirmedUpdate[Req, Res any](name, procedure string, handler func(context.Context, *Req) (*Res, error), request *Req, change string) updateCase {
	return updateCase{name, procedure, messageAs[proto.Message](request), change, func(ctx context.Context) error {
		_, err := handler(ctx, request)
		return err
	}}
}

// waitForOneLocked waits until one query waits for a lock.
func waitForOneLocked(t *testing.T, stores *store.Store) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := stores.GetDB().QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting == 1
	}, 10*time.Second, 10*time.Millisecond)
}

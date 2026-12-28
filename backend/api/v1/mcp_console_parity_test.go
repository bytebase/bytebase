package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// creator@example.com is the workspace's only admin, through the group admins.
func newConsoleParityFixture(t *testing.T) (context.Context, *mcpForms) {
	t.Helper()
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO principal (name, email, password_hash) VALUES ('Bob', 'bob@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'default', '{"title": "Prod", "engine": "POSTGRES"}');
		INSERT INTO idp (workspace, resource_id, name, domain, type, config) VALUES ('default', 'okta', 'Okta', '', 'OIDC', '{"issuer": "https://okta.example.com", "clientId": "c", "clientSecret": "s", "fieldMapping": {"identifier": "email"}}');`)
	require.NoError(t, err)
	for _, setting := range []struct {
		name  storepb.SettingName
		value proto.Message
	}{
		{storepb.SettingName_WORKSPACE_PROFILE, &storepb.WorkspaceProfileSetting{DisallowPasswordSignin: true}},
		{storepb.SettingName_ENVIRONMENT, &storepb.EnvironmentSetting{Environments: []*storepb.EnvironmentSetting_Environment{{Id: "prod", Title: "Prod"}}}},
		{storepb.SettingName_AI, &storepb.AISetting{Enabled: true, Provider: storepb.AISetting_OPEN_AI, Endpoint: "https://ai.example.com", ApiKey: "stored", Model: "m"}},
	} {
		_, err := stores.UpsertSetting(ctx, &store.SettingMessage{Workspace: "default", Name: setting.name, Value: setting.value})
		require.NoError(t, err)
	}
	_, err = stores.CreateGroup(ctx, &store.GroupMessage{Workspace: "default", Email: "admins@example.com", Title: "Admins", Payload: &storepb.GroupPayload{
		Members: []*storepb.GroupMember{{Member: "users/creator@example.com", Role: storepb.GroupMember_OWNER}},
	}})
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, "workspaces/default", func(policy *storepb.IamPolicy) error {
		policy.Bindings = []*storepb.Binding{{Role: "roles/workspaceAdmin", Members: []string{"groups/admins@example.com"}}}
		return nil
	})
	require.NoError(t, err)
	_, err = stores.CreateRole(ctx, &store.RoleMessage{Workspace: "default", ResourceID: "sharer", Name: "Sharer", Permissions: map[permission.Permission]bool{permission.SavedQueriesSetIamPolicy: true}})
	require.NoError(t, err)
	return ctx, newMCPForms(stores, newEnterpriseLicenseService(ctx, t, stores), iam.NewManager(stores, false), &config.Profile{}, nil)
}

func TestMCPRefusesWhatTheConsoleDoesNotOffer(t *testing.T) {
	t.Parallel()
	ctx, forms := newConsoleParityFixture(t)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})

	mask := func(paths ...string) *fieldmaskpb.FieldMask { return &fieldmaskpb.FieldMask{Paths: paths} }
	setting := func(name string, value *v1pb.SettingValue, paths ...string) *v1pb.UpdateSettingRequest {
		request := &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/" + name, Value: value}}
		if len(paths) > 0 {
			request.UpdateMask = mask(paths...)
		}
		return request
	}
	profile := func(path string, profile *v1pb.WorkspaceProfileSetting) *v1pb.UpdateSettingRequest {
		return setting("WORKSPACE_PROFILE", &v1pb.SettingValue{Value: &v1pb.SettingValue_WorkspaceProfile{WorkspaceProfile: profile}}, "value.workspace_profile."+path)
	}
	idle := func(d time.Duration) *v1pb.UpdateSettingRequest {
		return profile("inactive_session_timeout", &v1pb.WorkspaceProfileSetting{InactiveSessionTimeout: durationpb.New(d)})
	}
	rotation := func(d time.Duration) *v1pb.UpdateSettingRequest {
		return profile("password_restriction", &v1pb.WorkspaceProfileSetting{PasswordRestriction: &v1pb.WorkspaceProfileSetting_PasswordRestriction{MinLength: 8, PasswordRotation: durationpb.New(d)}})
	}
	environments := func(ids ...string) *v1pb.UpdateSettingRequest {
		value := &v1pb.EnvironmentSetting{}
		for _, id := range ids {
			value.Environments = append(value.Environments, &v1pb.EnvironmentSetting_Environment{Id: id, Title: id})
		}
		return setting("ENVIRONMENT", &v1pb.SettingValue{Value: &v1pb.SettingValue_Environment{Environment: value}})
	}
	ai := func(ai *v1pb.AISetting, paths ...string) *v1pb.UpdateSettingRequest {
		return setting("AI", &v1pb.SettingValue{Value: &v1pb.SettingValue_Ai{Ai: ai}}, paths...)
	}
	oidc := func(change func(*v1pb.OIDCIdentityProviderConfig)) *v1pb.IdentityProvider {
		config := &v1pb.OIDCIdentityProviderConfig{Issuer: "https://sso.example.com", ClientId: "c", ClientSecret: "s", Scopes: []string{"openid"}, FieldMapping: &v1pb.FieldMapping{Identifier: "email"}}
		change(config)
		return &v1pb.IdentityProvider{Name: "idps/okta", Title: "Okta", Type: v1pb.IdentityProviderType_OIDC, Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_OidcConfig{OidcConfig: config}}}
	}
	complete := func(*v1pb.OIDCIdentityProviderConfig) {}
	noSecret := func(config *v1pb.OIDCIdentityProviderConfig) { config.ClientSecret = "" }
	group := func(members ...string) *v1pb.Group {
		group := &v1pb.Group{Name: "groups/admins@example.com", Email: "admins@example.com", Title: "Admins"}
		for _, member := range members {
			group.Members = append(group.Members, &v1pb.GroupMember{Member: member, Role: v1pb.GroupMember_OWNER})
		}
		return group
	}
	renamed := group()
	renamed.Email = "new@example.com"
	instance := func(interval time.Duration) *v1pb.Instance {
		return &v1pb.Instance{Name: "instances/prod", SyncInterval: durationpb.New(interval)}
	}
	project := func(change func(*v1pb.Project)) *v1pb.Project {
		project := &v1pb.Project{Name: "projects/new", Title: "New"}
		change(project)
		return project
	}
	forceLabels := func(name string, labels ...*v1pb.Label) *v1pb.UpdateProjectRequest {
		return &v1pb.UpdateProjectRequest{Project: &v1pb.Project{Name: name, ForceIssueLabels: true, IssueLabels: labels}, UpdateMask: mask("force_issue_labels", "issue_labels")}
	}

	const (
		createIDP     = v1connect.IdentityProviderServiceCreateIdentityProviderProcedure
		updateIDP     = v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure
		testIDP       = v1connect.IdentityProviderServiceTestIdentityProviderProcedure
		updateSetting = v1connect.SettingServiceUpdateSettingProcedure
		updateGroup   = v1connect.GroupServiceUpdateGroupProcedure
		createProject = v1connect.ProjectServiceCreateProjectProcedure
		updateProject = v1connect.ProjectServiceUpdateProjectProcedure
		updateRole    = v1connect.RoleServiceUpdateRoleProcedure
		updateOne     = v1connect.InstanceServiceUpdateInstanceProcedure
	)
	for _, tc := range []struct {
		name      string
		procedure string
		request   proto.Message
		// refused is part of the refusal, or empty for a request that is served.
		refused string
	}{
		{"delete the last sign-in provider", v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure, &v1pb.DeleteIdentityProviderRequest{Name: "idps/okta"}, "no way to sign in"},

		{"create a provider with every field", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "sso", IdentityProvider: oidc(complete)}, ""},
		{"create a provider with no secret", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "sso", IdentityProvider: oidc(noSecret)}, "client_secret"},
		{"create a provider with no issuer", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "sso", IdentityProvider: oidc(func(c *v1pb.OIDCIdentityProviderConfig) { c.Issuer = "" })}, "issuer"},
		{"create a provider with no user mapping", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "sso", IdentityProvider: oidc(func(c *v1pb.OIDCIdentityProviderConfig) { c.FieldMapping = nil })}, "field_mapping.identifier"},
		{"create an LDAP provider with no base DN", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "ldap", IdentityProvider: &v1pb.IdentityProvider{Title: "LDAP", Type: v1pb.IdentityProviderType_LDAP, Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_LdapConfig{LdapConfig: &v1pb.LDAPIdentityProviderConfig{
			Host: "ldap.example.com", Port: 389, BindDn: "cn=b", BindPassword: "p", UserFilter: "(uid=%s)", FieldMapping: &v1pb.FieldMapping{Identifier: "uid"},
		}}}}}, "base_dn"},
		{"create an OAuth provider with no token URL", createIDP, &v1pb.CreateIdentityProviderRequest{IdentityProviderId: "oauth", IdentityProvider: &v1pb.IdentityProvider{Title: "OAuth", Type: v1pb.IdentityProviderType_OAUTH2, Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_Oauth2Config{Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
			AuthUrl: "https://a.example.com", UserInfoUrl: "https://u.example.com", ClientId: "c", ClientSecret: "s", Scopes: []string{"email"}, FieldMapping: &v1pb.FieldMapping{Identifier: "email"},
		}}}}}, "token_url"},
		{"change a provider and keep its secret", updateIDP, &v1pb.UpdateIdentityProviderRequest{IdentityProvider: oidc(noSecret), UpdateMask: mask("config")}, ""},
		{"change a provider to no client ID", updateIDP, &v1pb.UpdateIdentityProviderRequest{IdentityProvider: oidc(func(c *v1pb.OIDCIdentityProviderConfig) { c.ClientId = "" }), UpdateMask: mask("config")}, "client_id"},
		{"change a provider's title alone", updateIDP, &v1pb.UpdateIdentityProviderRequest{IdentityProvider: &v1pb.IdentityProvider{Name: "idps/okta", Title: "New"}, UpdateMask: mask("title")}, ""},
		{"an update that creates a provider with no secret", updateIDP, &v1pb.UpdateIdentityProviderRequest{IdentityProvider: func() *v1pb.IdentityProvider {
			provider := oidc(noSecret)
			provider.Name = "idps/new"
			return provider
		}(), UpdateMask: mask("title"), AllowMissing: true}, "client_secret"},

		{"test a provider with every field", testIDP, &v1pb.TestIdentityProviderRequest{IdentityProvider: oidc(noSecret)}, ""},
		{"test a provider with no user mapping", testIDP, &v1pb.TestIdentityProviderRequest{IdentityProvider: oidc(func(c *v1pb.OIDCIdentityProviderConfig) { c.FieldMapping = nil })}, "field_mapping.identifier"},

		{"change a group's email", updateGroup, &v1pb.UpdateGroupRequest{Group: renamed, UpdateMask: mask("email")}, "lose the roles"},
		{"send a group's email unchanged", updateGroup, &v1pb.UpdateGroupRequest{Group: group(), UpdateMask: mask("email")}, ""},
		{"add a member who is no user", updateGroup, &v1pb.UpdateGroupRequest{Group: group("users/creator@example.com", "users/nobody@example.com"), UpdateMask: mask("members")}, "nobody@example.com"},
		{"add a member who is a user", updateGroup, &v1pb.UpdateGroupRequest{Group: group("users/creator@example.com", "users/bob@example.com"), UpdateMask: mask("members")}, ""},
		{"create a group with a member who is no user", v1connect.GroupServiceCreateGroupProcedure, &v1pb.CreateGroupRequest{GroupEmail: "dba@example.com", Group: group("users/nobody@example.com")}, "nobody@example.com"},
		{"hand the only admin group to another user", updateGroup, &v1pb.UpdateGroupRequest{Group: group("users/bob@example.com"), UpdateMask: mask("members")}, ""},
		{"empty the only admin group", updateGroup, &v1pb.UpdateGroupRequest{Group: group(), UpdateMask: mask("members")}, "at least one admin"},
		{"delete the only admin group", v1connect.GroupServiceDeleteGroupProcedure, &v1pb.DeleteGroupRequest{Name: "groups/admins@example.com"}, "at least one admin"},

		{"an idle timeout of 14 minutes", updateSetting, idle(14 * time.Minute), "15 minutes"},
		{"an idle timeout of 15 minutes", updateSetting, idle(15 * time.Minute), ""},
		{"no idle timeout", updateSetting, idle(0), ""},
		{"a password rotation of 23 hours", updateSetting, rotation(23 * time.Hour), "one day"},
		{"a password rotation of a day", updateSetting, rotation(24 * time.Hour), ""},
		{"no password rotation", updateSetting, rotation(0), ""},

		{"remove the last environment", updateSetting, environments(), "at least one environment"},
		{"replace the last environment", updateSetting, environments("staging"), ""},

		{"a new AI provider with the stored key", updateSetting, ai(&v1pb.AISetting{Provider: v1pb.AISetting_GEMINI}, "value.ai.provider"), "key"},
		{"a new AI provider with its own key", updateSetting, ai(&v1pb.AISetting{Provider: v1pb.AISetting_GEMINI, ApiKey: "new"}, "value.ai.provider", "value.ai.api_key"), ""},
		{"the same AI provider with a new model", updateSetting, ai(&v1pb.AISetting{Provider: v1pb.AISetting_OPEN_AI, Model: "m2"}, "value.ai.provider", "value.ai.model"), ""},

		{"require issue labels with none", updateProject, forceLabels("projects/project-a"), "no issue label"},
		{"require issue labels with one", updateProject, forceLabels("projects/project-a", &v1pb.Label{Value: "bug"}), ""},

		{"create a role with no permissions", v1connect.RoleServiceCreateRoleProcedure, &v1pb.CreateRoleRequest{RoleId: "r", Role: &v1pb.Role{Title: "R"}}, "permission"},
		{"create a role with a permission", v1connect.RoleServiceCreateRoleProcedure, &v1pb.CreateRoleRequest{RoleId: "r", Role: &v1pb.Role{Title: "R", Permissions: []string{"bb.projects.get"}}}, ""},
		{"take every permission from a role", updateRole, &v1pb.UpdateRoleRequest{Role: &v1pb.Role{Name: "roles/r"}, UpdateMask: mask("permissions")}, "permission"},
		{"rename a role", updateRole, &v1pb.UpdateRoleRequest{Role: &v1pb.Role{Name: "roles/r", Title: "R"}, UpdateMask: mask("title")}, ""},

		{"sync every 29 minutes", updateOne, &v1pb.UpdateInstanceRequest{Instance: instance(29 * time.Minute), UpdateMask: mask("sync_interval")}, "30 minutes"},
		{"sync every 30 minutes", updateOne, &v1pb.UpdateInstanceRequest{Instance: instance(30 * time.Minute), UpdateMask: mask("sync_interval")}, ""},
		{"no scheduled sync", updateOne, &v1pb.UpdateInstanceRequest{Instance: instance(0), UpdateMask: mask("sync_interval")}, ""},
		{"a short interval outside the mask", updateOne, &v1pb.UpdateInstanceRequest{Instance: instance(time.Minute), UpdateMask: mask("title")}, ""},
		{"a batch with a short interval", v1connect.InstanceServiceBatchUpdateInstancesProcedure, &v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{{Instance: instance(time.Minute), UpdateMask: mask("sync_interval")}}}, "30 minutes"},
		{"create an instance with a short interval", v1connect.InstanceServiceCreateInstanceProcedure, &v1pb.CreateInstanceRequest{InstanceId: "new", Instance: instance(time.Minute)}, "30 minutes"},

		{"replace every data source of an instance", updateOne, &v1pb.UpdateInstanceRequest{Instance: instance(0), UpdateMask: mask("data_sources")}, "UpdateDataSource"},
		{"deactivate yourself", v1connect.UserServiceDeleteUserProcedure, &v1pb.DeleteUserRequest{Name: "users/creator@example.com"}, "yourself"},
		{"deactivate someone else", v1connect.UserServiceDeleteUserProcedure, &v1pb.DeleteUserRequest{Name: "users/bob@example.com"}, ""},

		{"create a project with fields it saves", createProject, &v1pb.CreateProjectRequest{ProjectId: "new", Project: project(func(p *v1pb.Project) { p.Labels = map[string]string{"team": "hr"} })}, ""},
		{"create a project with fields it drops", createProject, &v1pb.CreateProjectRequest{ProjectId: "new", Project: project(func(p *v1pb.Project) {
			p.IssueLabels = []*v1pb.Label{{Value: "bug"}}
			p.ExecutionRetryPolicy = &v1pb.Project_ExecutionRetryPolicy{MaximumRetries: 3}
		})}, "issue_labels, execution_retry_policy"},
	} {
		err := forms.refuseWhatTheConsoleDoesNotOffer(mcpCtx, tc.procedure, tc.request)
		if tc.refused == "" {
			require.NoError(t, err, tc.name)
			continue
		}
		require.ErrorContains(t, err, tc.refused, tc.name)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), tc.name)
		require.NoError(t, forms.refuseWhatTheConsoleDoesNotOffer(ctx, tc.procedure, tc.request), "%s: another API caller is not refused", tc.name)
	}

	// With password sign-in on, people can still sign in without a provider.
	_, err := forms.store.UpsertSetting(ctx, &store.SettingMessage{Workspace: "default", Name: storepb.SettingName_WORKSPACE_PROFILE, Value: &storepb.WorkspaceProfileSetting{}})
	require.NoError(t, err)
	require.NoError(t, forms.refuseWhatTheConsoleDoesNotOffer(mcpCtx, v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure, &v1pb.DeleteIdentityProviderRequest{Name: "idps/okta"}))
}

// A policy may know a group by its ID as well as by its email, and an admin may
// leave the workspace between the user's answer and the write.
func TestMCPKeepsAWorkspaceAdmin(t *testing.T) {
	t.Parallel()
	ctx, forms := newConsoleParityFixture(t)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	admins, err := forms.store.GetGroupByName(ctx, "default", "groups/admins@example.com")
	require.NoError(t, err)
	_, err = forms.store.CreateGroup(ctx, &store.GroupMessage{Workspace: "default", ID: "synced", Title: "Synced", Payload: admins.Payload})
	require.NoError(t, err)
	setAdmins := func(members ...string) {
		_, err := forms.store.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, "workspaces/default", func(policy *storepb.IamPolicy) error {
			policy.Bindings = []*storepb.Binding{{Role: "roles/workspaceAdmin", Members: members}}
			return nil
		})
		require.NoError(t, err)
	}

	for _, tc := range []struct{ name, group, member string }{
		{"known by its email", "groups/admins@example.com", "groups/admins@example.com"},
		{"known by its ID", "groups/admins@example.com", "groups/" + admins.ID},
		{"with no email", "groups/synced", "groups/synced"},
	} {
		empty := &v1pb.UpdateGroupRequest{Group: &v1pb.Group{Name: tc.group}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"members"}}}
		remove := &v1pb.DeleteGroupRequest{Name: tc.group}
		setAdmins(tc.member, "users/bob@example.com")
		require.NoError(t, forms.refuseWhatTheConsoleDoesNotOffer(mcpCtx, v1connect.GroupServiceUpdateGroupProcedure, empty), tc.name)

		setAdmins(tc.member)
		require.ErrorContains(t, forms.refuseWhatTheConsoleDoesNotOffer(mcpCtx, v1connect.GroupServiceUpdateGroupProcedure, empty), "at least one admin", tc.name)
		require.ErrorContains(t, forms.refuseWhatTheConsoleDoesNotOffer(mcpCtx, v1connect.GroupServiceDeleteGroupProcedure, remove), "at least one admin", tc.name)
		_, err := forms.userGroups.UpdateGroup(mcpCtx, empty)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%s: %v", tc.name, err)
		_, err = forms.userGroups.DeleteGroup(mcpCtx, remove)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%s: %v", tc.name, err)
	}

	// The handler's own check passes, since Bob is an admin through a group,
	// and Bob leaves the group while the write waits.
	for _, tc := range []struct {
		name, lock string
		write      func() error
	}{
		{"a workspace policy", `SELECT 1 FROM policy WHERE workspace = 'default' AND resource_type = 'WORKSPACE' AND type = 'IAM' FOR UPDATE`, func() error {
			_, err := forms.workspaces.SetIamPolicy(mcpCtx, &v1pb.SetIamPolicyRequest{Resource: "workspaces/default", Policy: &v1pb.IamPolicy{
				Bindings: []*v1pb.Binding{{Role: "roles/workspaceAdmin", Members: []string{"group:bobs@example.com"}}},
			}})
			return err
		}},
		{"a deactivated user", `SELECT 1 FROM principal WHERE email = 'creator@example.com' FOR UPDATE`, func() error {
			_, err := forms.users.DeleteUser(mcpCtx, &v1pb.DeleteUserRequest{Name: "users/creator@example.com"})
			return err
		}},
	} {
		_, err := forms.store.GetDB().ExecContext(ctx, `
			INSERT INTO user_group (workspace, id, email, name, payload) VALUES ('default', 'bobs', 'bobs@example.com', 'Bobs', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}')
			ON CONFLICT (id) DO UPDATE SET payload = EXCLUDED.payload`)
		require.NoError(t, err)
		setAdmins("users/creator@example.com", "groups/bobs@example.com")
		tx, err := forms.store.GetDB().BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, tc.lock)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- tc.write() }()
		waitForOneLocked(t, forms.store)
		_, err = tx.ExecContext(ctx, `UPDATE user_group SET payload = '{}' WHERE id = 'bobs'`)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		err = <-done
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%s: %v", tc.name, err)
		require.ErrorContains(t, err, "at least one admin", tc.name)
	}

	_, err = forms.userGroups.DeleteGroup(ctx, &v1pb.DeleteGroupRequest{Name: "groups/synced"})
	require.NoError(t, err, "another API caller is not refused")
}

// The console lists only the user's own saved queries and the shared ones, and
// opens any other from its link for someone whose role covers the project.
func TestMCPSavedQueriesFollowTheConsole(t *testing.T) {
	t.Parallel()
	ctx, forms := newConsoleParityFixture(t)
	service := forms.savedQueries
	_, err := forms.store.CreateRole(ctx, &store.RoleMessage{Workspace: "default", ResourceID: "librarian", Name: "Librarian", Permissions: map[permission.Permission]bool{
		permission.SavedQueriesCreate: true, permission.SavedQueriesSearch: true, permission.SavedQueriesGet: true, permission.SavedQueriesUpdate: true,
		permission.SavedQueriesDelete: true, permission.SavedQueriesGetIamPolicy: true, permission.SavedQueriesSetIamPolicy: true,
	}})
	require.NoError(t, err)
	_, err = forms.store.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, "projects/project-a", func(policy *storepb.IamPolicy) error {
		policy.Bindings = []*storepb.Binding{{Role: "roles/librarian", Members: []string{"users/creator@example.com", "users/bob@example.com"}}}
		return nil
	})
	require.NoError(t, err)
	bob := context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "bob@example.com", Name: "Bob"})
	const parent = "projects/project-a"
	create := func(ctx context.Context, title, member string) string {
		created, err := service.CreateSavedQuery(ctx, &v1pb.CreateSavedQueryRequest{Parent: parent, SavedQuery: &v1pb.SavedQuery{Title: title, Folder: title, Content: []byte("SELECT 1")}})
		require.NoError(t, err)
		if member != "" {
			policy, err := service.GetSavedQueryPolicy(ctx, &v1pb.GetSavedQueryPolicyRequest{Resource: created.Name})
			require.NoError(t, err)
			policy.Bindings = []*v1pb.SavedQueryBinding{{Level: v1pb.SavedQueryBinding_VIEWER, Members: []string{member}}}
			_, err = service.SetSavedQueryPolicy(ctx, &v1pb.SetSavedQueryPolicyRequest{Resource: created.Name, Policy: policy})
			require.NoError(t, err)
		}
		return created.Name
	}
	requests := []struct {
		name string
		send func(ctx context.Context, name string) error
	}{
		{"read", func(ctx context.Context, name string) error {
			_, err := service.GetSavedQuery(ctx, &v1pb.GetSavedQueryRequest{Name: name})
			return err
		}},
		{"change", func(ctx context.Context, name string) error {
			_, err := service.UpdateSavedQuery(ctx, &v1pb.UpdateSavedQueryRequest{SavedQuery: &v1pb.SavedQuery{Name: name, Content: []byte("SELECT 2")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}}})
			return err
		}},
		{"star", func(ctx context.Context, name string) error {
			_, err := service.UpdateSavedQueryStar(ctx, &v1pb.UpdateSavedQueryStarRequest{Name: name, Starred: true})
			return err
		}},
		{"see who has it", func(ctx context.Context, name string) error {
			_, err := service.GetSavedQueryPolicy(ctx, &v1pb.GetSavedQueryPolicyRequest{Resource: name})
			return err
		}},
		{"share", func(ctx context.Context, name string) error {
			policy, err := service.GetSavedQueryPolicy(bob, &v1pb.GetSavedQueryPolicyRequest{Resource: name})
			if err != nil {
				return err
			}
			_, err = service.SetSavedQueryPolicy(ctx, &v1pb.SetSavedQueryPolicyRequest{Resource: name, Policy: policy})
			return err
		}},
		{"delete", func(ctx context.Context, name string) error {
			_, err := service.DeleteSavedQuery(ctx, &v1pb.DeleteSavedQueryRequest{Name: name})
			return err
		}},
	}
	search := func(ctx context.Context) (titles, folders []string) {
		found, err := service.SearchSavedQueries(ctx, &v1pb.SearchSavedQueriesRequest{Parent: parent})
		require.NoError(t, err)
		for _, savedQuery := range found.SavedQueries {
			titles = append(titles, savedQuery.Title)
		}
		tree, err := service.SearchSavedQueryFolders(ctx, &v1pb.SearchSavedQueryFoldersRequest{Parent: parent})
		require.NoError(t, err)
		return titles, tree.Folders
	}
	overMCP := &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}}
	for _, caller := range []struct {
		name          string
		ctx           context.Context
		findsUnshared bool
	}{
		{"over MCP", context.WithValue(ctx, common.AuthContextKey, overMCP), false},
		{"another API caller", ctx, true},
	} {
		_, err := forms.store.GetDB().ExecContext(ctx, `DELETE FROM saved_query`)
		require.NoError(t, err)
		unshared := create(bob, "unshared", "")
		readable := []string{create(ctx, "own", ""), create(bob, "shared", "user:creator@example.com"), create(bob, "grouped", "group:admins@example.com")}
		visible := []string{"own", "shared", "grouped"}
		if caller.findsUnshared {
			visible = append(visible, "unshared")
		}
		titles, folders := search(caller.ctx)
		require.ElementsMatch(t, visible, titles, caller.name)
		require.ElementsMatch(t, visible, folders, caller.name)

		for _, request := range requests {
			carol := context.WithValue(caller.ctx, common.UserContextKey, &store.UserMessage{Email: "carol@example.com", Name: "Carol"})
			err := request.send(carol, unshared)
			require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "%s: %s an unshared one without the role: %v", caller.name, request.name, err)
			require.NoError(t, request.send(caller.ctx, unshared), "%s: %s an unshared one", caller.name, request.name)
			if request.name == "share" {
				continue
			}
			for _, name := range readable {
				require.NoError(t, request.send(caller.ctx, name), "%s: %s %s", caller.name, request.name, name)
			}
		}
	}
}

func TestMCPSavedQueryAnswersLeaveOutSQLThatMayNotBeRead(t *testing.T) {
	t.Parallel()
	ctx, forms := newConsoleParityFixture(t)
	service := forms.savedQueries
	const statement = "SELECT salary FROM employee"
	created, err := service.CreateSavedQuery(ctx, &v1pb.CreateSavedQueryRequest{Parent: "projects/project-a", SavedQuery: &v1pb.SavedQuery{Title: "Salaries", Content: []byte(statement)}})
	require.NoError(t, err)

	overMCP := func(rows ...auth.MCPRow) context.Context {
		return withMCPSettings(
			context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}}),
			&storepb.MCPSetting{
				Capability: storepb.MCPSetting_CUSTOMIZED,
				Customized: &storepb.MCPSetting_Customized{AllowedRows: append(rows, storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_MANAGE_SAVED_QUERIES)},
			})
	}
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"read-only queries off", overMCP(), ""},
		{"read-only queries on", overMCP(storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES), statement},
		{"another API caller", ctx, statement},
	} {
		t.Run(tc.name, func(t *testing.T) {
			renamed, err := service.UpdateSavedQuery(tc.ctx, &v1pb.UpdateSavedQueryRequest{
				SavedQuery: &v1pb.SavedQuery{Name: created.Name, Title: tc.name},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			})
			require.NoError(t, err)
			starred, err := service.UpdateSavedQueryStar(tc.ctx, &v1pb.UpdateSavedQueryStarRequest{Name: created.Name, Starred: true})
			require.NoError(t, err)
			for _, answer := range []*v1pb.SavedQuery{renamed, starred} {
				require.Equal(t, tc.want, string(answer.Content))
				require.Equal(t, tc.name, answer.Title)
				require.Equal(t, int64(len(statement)), answer.ContentSize)
			}
			stored, err := service.GetSavedQuery(ctx, &v1pb.GetSavedQueryRequest{Name: created.Name})
			require.NoError(t, err)
			require.Equal(t, statement, string(stored.Content))
		})
	}
}

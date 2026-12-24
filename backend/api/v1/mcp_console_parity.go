package v1

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

const (
	minMCPIdleTimeout      = time.Hour
	minMCPPasswordRotation = 24 * time.Hour
	minMCPSyncInterval     = 30 * time.Minute
)

// mcpParityCheck returns why a request over MCP is refused, or "".
type mcpParityCheck func(ctx context.Context, f *mcpForms, request proto.Message) (string, error)

func parityOf[R proto.Message](check func(ctx context.Context, f *mcpForms, request R) (string, error)) mcpParityCheck {
	return func(ctx context.Context, f *mcpForms, request proto.Message) (string, error) {
		typed, ok := request.(R)
		if !ok {
			return "", connect.Errorf(connect.CodeInternal, "a console check got %T", request)
		}
		return check(ctx, f, typed)
	}
}

// mcpConsoleParity holds the safeguards that the console's pages apply and the
// API does not. Only MCP requests pass through it, so other API callers keep
// what they can do today.
var mcpConsoleParity = map[string]mcpParityCheck{
	v1connect.SavedQueryServiceSetSavedQueryPolicyProcedure:          parityOf(refuseBlindSharing),
	v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure: parityOf(refuseRemovingLastSignIn),
	v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: parityOf(refuseIncompleteNewProvider),
	v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: parityOf(refuseIncompleteProvider),
	v1connect.GroupServiceCreateGroupProcedure:                       parityOf(refuseNewGroupOfNonUsers),
	v1connect.GroupServiceUpdateGroupProcedure:                       parityOf(refuseGroupUpdate),
	v1connect.GroupServiceDeleteGroupProcedure:                       parityOf(refuseDeletingAdminGroup),
	v1connect.SettingServiceUpdateSettingProcedure:                   parityOf(refuseSettingUpdate),
	v1connect.ProjectServiceCreateProjectProcedure:                   parityOf(refuseNewProject),
	v1connect.ProjectServiceUpdateProjectProcedure:                   parityOf(refuseProjectUpdate),
	v1connect.RoleServiceCreateRoleProcedure:                         parityOf(refuseNewEmptyRole),
	v1connect.RoleServiceUpdateRoleProcedure:                         parityOf(refuseEmptyRole),
	v1connect.InstanceServiceCreateInstanceProcedure:                 parityOf(refuseNewInstance),
	v1connect.InstanceServiceUpdateInstanceProcedure:                 parityOf(refuseInstanceUpdate),
	v1connect.InstanceServiceBatchUpdateInstancesProcedure:           parityOf(refuseInstanceUpdates),
	v1connect.UserServiceDeleteUserProcedure:                         parityOf(refuseDeactivatingYourself),
}

// refuseWhatTheConsoleDoesNotOffer runs before a form is described, so nobody is
// asked about a request that would be refused.
func (f *mcpForms) refuseWhatTheConsoleDoesNotOffer(ctx context.Context, procedure string, request proto.Message) error {
	check, ok := mcpConsoleParity[procedure]
	if !ok || !mcpSession(ctx) {
		return nil
	}
	reason, err := check(ctx, f, request)
	if err != nil {
		return err
	}
	if reason != "" {
		return connect.NewError(connect.CodeFailedPrecondition, reason)
	}
	return nil
}

func refuseBlindSharing(ctx context.Context, f *mcpForms, r *v1pb.SetSavedQueryPolicyRequest) (string, error) {
	user, ok := GetUserFromContext(ctx)
	projectID, id, err := common.GetProjectIDSavedQueryID(r.GetResource())
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if !ok {
		return "", nil
	}
	savedQuery, err := f.store.GetSavedQuery(ctx, &store.FindSavedQueryMessage{
		ProjectIDs:     []string{projectID},
		Workspace:      common.GetWorkspaceIDFromContext(ctx),
		ResourceID:     &id,
		PrincipalEmail: user.Email,
	})
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get saved query: %v", err).WithCause(err)
	}
	if savedQuery == nil {
		return "", nil
	}
	canShare, err := f.savedQueries.hasSavedQueryPermission(ctx, user, savedQuery, permission.SavedQueriesSetIamPolicy)
	if err != nil || !canShare {
		// The handler hides that the saved query exists.
		return "", err
	}
	canRead, err := f.savedQueries.hasSavedQueryPermission(ctx, user, savedQuery, permission.SavedQueriesGetIamPolicy)
	if err != nil || canRead {
		return "", err
	}
	return "you may not read who it is shared with, so sharing it here would replace a list you cannot see", nil
}

func refuseRemovingLastSignIn(ctx context.Context, f *mcpForms, r *v1pb.DeleteIdentityProviderRequest) (string, error) {
	id, err := common.GetIdentityProviderID(r.GetName())
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	providers, err := f.store.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{Workspace: &workspaceID})
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to list identity providers: %v", err).WithCause(err)
	}
	if len(providers) != 1 || providers[0].ResourceID != id {
		return "", nil
	}
	restriction, err := getAccountRestriction(ctx, f.store, f.licenseService, f.profile.SaaS, workspaceID)
	if err != nil {
		return "", err
	}
	if !restriction.DisallowPasswordSignin || restriction.AllowEmailCodeSignin {
		return "", nil
	}
	return "this is the last sign-in provider, and password and email-code sign-in are off, so people would have no way to sign in; turn one of them on first", nil
}

func refuseIncompleteNewProvider(_ context.Context, _ *mcpForms, r *v1pb.CreateIdentityProviderRequest) (string, error) {
	return incompleteProvider(r.GetIdentityProvider(), true, true), nil
}

func refuseIncompleteProvider(ctx context.Context, f *mcpForms, r *v1pb.UpdateIdentityProviderRequest) (string, error) {
	provider, paths := r.GetIdentityProvider(), r.GetUpdateMask().GetPaths()
	_, err := f.providers.getIdentityProviderMessage(ctx, provider.GetName())
	if err != nil {
		if connect.CodeOf(err) != connect.CodeNotFound {
			return "", err
		}
		if !r.GetAllowMissing() {
			return "", nil
		}
		return incompleteProvider(provider, true, true), nil
	}
	if slices.Contains(paths, "title") && provider.GetTitle() == "" {
		return missingProviderFields([]string{"title"}), nil
	}
	if slices.Contains(paths, "config") {
		return incompleteProvider(provider, false, false), nil
	}
	return "", nil
}

// incompleteProvider names the fields the console requires and provider leaves
// out. An update keeps a secret that is not sent, so only a create needs one.
func incompleteProvider(provider *v1pb.IdentityProvider, withTitle, creates bool) string {
	var missing []string
	need := func(name string, set bool) {
		if !set {
			missing = append(missing, name)
		}
	}
	if withTitle {
		need("title", provider.GetTitle() != "")
	}
	var mapping *v1pb.FieldMapping
	switch config := provider.GetConfig().GetConfig().(type) {
	case *v1pb.IdentityProviderConfig_Oauth2Config:
		c := config.Oauth2Config
		mapping = c.GetFieldMapping()
		need("client_id", c.GetClientId() != "")
		need("client_secret", c.GetClientSecret() != "" || !creates)
		need("auth_url", c.GetAuthUrl() != "")
		need("token_url", c.GetTokenUrl() != "")
		need("user_info_url", c.GetUserInfoUrl() != "")
		need("scopes", len(c.GetScopes()) > 0 || !creates)
	case *v1pb.IdentityProviderConfig_OidcConfig:
		c := config.OidcConfig
		mapping = c.GetFieldMapping()
		need("client_id", c.GetClientId() != "")
		need("client_secret", c.GetClientSecret() != "" || !creates)
		need("issuer", c.GetIssuer() != "")
		need("scopes", len(c.GetScopes()) > 0 || !creates)
	case *v1pb.IdentityProviderConfig_LdapConfig:
		c := config.LdapConfig
		mapping = c.GetFieldMapping()
		need("host", c.GetHost() != "")
		need("port", c.GetPort() != 0)
		need("bind_dn", c.GetBindDn() != "")
		need("bind_password", c.GetBindPassword() != "" || !creates)
		need("base_dn", c.GetBaseDn() != "")
		need("user_filter", c.GetUserFilter() != "")
	default:
		// The handler refuses a provider with no config.
		return ""
	}
	need("field_mapping.identifier", mapping.GetIdentifier() != "")
	return missingProviderFields(missing)
}

func missingProviderFields(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return "sign-in would fail without these fields of the provider: " + strings.Join(missing, ", ")
}

func refuseNewGroupOfNonUsers(ctx context.Context, f *mcpForms, r *v1pb.CreateGroupRequest) (string, error) {
	return f.nonUserMember(ctx, r.GetGroup().GetMembers(), nil)
}

func refuseGroupUpdate(ctx context.Context, f *mcpForms, r *v1pb.UpdateGroupRequest) (string, error) {
	group, err := f.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), r.GetGroup().GetName())
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get group: %v", err).WithCause(err)
	}
	if group == nil {
		if !r.GetAllowMissing() {
			return "", nil
		}
		return f.nonUserMember(ctx, r.GetGroup().GetMembers(), nil)
	}
	paths := r.GetUpdateMask().GetPaths()
	if slices.Contains(paths, "email") && r.GetGroup().GetEmail() != group.Email {
		return "a group's roles are stored under its email, so with a new email it would lose the roles it has; create a new group and give it the roles instead", nil
	}
	if !slices.Contains(paths, "members") {
		return "", nil
	}
	if reason, err := f.nonUserMember(ctx, r.GetGroup().GetMembers(), group); reason != "" || err != nil {
		return reason, err
	}
	members := make([]string, 0, len(r.GetGroup().GetMembers()))
	for _, member := range r.GetGroup().GetMembers() {
		members = append(members, member.GetMember())
	}
	return f.noAdminLeft(ctx, group, members)
}

func refuseDeletingAdminGroup(ctx context.Context, f *mcpForms, r *v1pb.DeleteGroupRequest) (string, error) {
	group, err := f.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), r.GetName())
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get group: %v", err).WithCause(err)
	}
	if group == nil {
		return "", nil
	}
	return f.noAdminLeft(ctx, group, nil)
}

// nonUserMember refuses a member who is not a user and is not already in stored.
// On Bytebase Cloud a group may name people who have not signed up yet.
func (f *mcpForms) nonUserMember(ctx context.Context, members []*v1pb.GroupMember, stored *store.GroupMessage) (string, error) {
	if f.profile.SaaS {
		return "", nil
	}
	for _, member := range members {
		name := member.GetMember()
		if stored != nil && slices.ContainsFunc(stored.Payload.GetMembers(), func(m *storepb.GroupMember) bool { return m.GetMember() == name }) {
			continue
		}
		if email, err := common.GetUserEmail(name); err == nil {
			user, err := f.store.GetUserByEmail(ctx, email)
			if err != nil {
				return "", connect.Errorf(connect.CodeInternal, "failed to get user: %v", err).WithCause(err)
			}
			if user != nil {
				continue
			}
		}
		return "there is no user " + name + ", and whoever signs up with that email later would get the group's roles; create the user first", nil
	}
	return "", nil
}

const onlyAdminsReason = "this group holds the workspace's only admins, and the workspace must have at least one admin"

// groupMemberNames are the names a policy may know group by: its email, and the
// ID that directory sync and groups with no email use.
func groupMemberNames(group *store.GroupMessage) []string {
	names := []string{common.FormatGroupEmail(group.ID)}
	if group.Email != "" {
		names = append(names, common.FormatGroupEmail(group.Email))
	}
	return names
}

func containsAny(members, names []string) bool {
	return slices.ContainsFunc(members, func(member string) bool { return slices.Contains(names, member) })
}

// noAdminLeft refuses a change that leaves group with only members and the
// workspace with no admin.
func (f *mcpForms) noAdminLeft(ctx context.Context, group *store.GroupMessage, members []string) (string, error) {
	policy, err := f.store.GetWorkspaceIamPolicy(ctx, group.Workspace)
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get workspace IAM policy: %v", err).WithCause(err)
	}
	names, givesAdmin := groupMemberNames(group), false
	after := proto.CloneOf(policy.Policy)
	for _, binding := range after.GetBindings() {
		if binding.GetRole() != common.FormatRole(store.WorkspaceAdminRole) || !containsAny(binding.GetMembers(), names) {
			continue
		}
		givesAdmin = true
		binding.Members = append(slices.DeleteFunc(binding.Members, func(m string) bool { return slices.Contains(names, m) }), members...)
	}
	if !givesAdmin {
		return "", nil
	}
	admins, err := utils.UsersByRoleInIAMPolicy(ctx, f.store, group.Workspace, store.WorkspaceAdminRole, !f.profile.SaaS, after)
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to find the workspace admins: %v", err).WithCause(err)
	}
	if containsActiveEndUser(admins) {
		return "", nil
	}
	return onlyAdminsReason, nil
}

func refuseSettingUpdate(ctx context.Context, f *mcpForms, r *v1pb.UpdateSettingRequest) (string, error) {
	value, paths := r.GetSetting().GetValue(), r.GetUpdateMask().GetPaths()
	switch strings.TrimPrefix(r.GetSetting().GetName(), common.SettingNamePrefix) {
	case storepb.SettingName_WORKSPACE_PROFILE.String():
		profile := value.GetWorkspaceProfile()
		if slices.Contains(paths, "value.workspace_profile.inactive_session_timeout") && shorterThan(profile.GetInactiveSessionTimeout(), minMCPIdleTimeout) {
			return "an idle timeout must be at least one hour, or 0 to turn it off", nil
		}
		if slices.Contains(paths, "value.workspace_profile.password_restriction") && shorterThan(profile.GetPasswordRestriction().GetPasswordRotation(), minMCPPasswordRotation) {
			return "a password rotation must be at least one day, or 0 to turn it off", nil
		}
	case storepb.SettingName_ENVIRONMENT.String():
		if len(value.GetEnvironment().GetEnvironments()) == 0 {
			return "a workspace keeps at least one environment, since removing the last one clears the environment of every database and instance", nil
		}
	case storepb.SettingName_AI.String():
		if !slices.Contains(paths, "value.ai.provider") || (slices.Contains(paths, "value.ai.api_key") && value.GetAi().GetApiKey() != "") {
			return "", nil
		}
		setting, err := f.store.GetSetting(ctx, common.GetWorkspaceIDFromContext(ctx), storepb.SettingName_AI)
		if err != nil {
			return "", connect.Errorf(connect.CodeInternal, "failed to get the AI setting: %v", err).WithCause(err)
		}
		if setting == nil {
			return "", nil
		}
		stored, ok := setting.Value.(*storepb.AISetting)
		if ok && stored.GetApiKey() != "" && int32(stored.GetProvider()) != int32(value.GetAi().GetProvider()) {
			return "a new AI provider needs its own key, or the old provider's key would be sent to it", nil
		}
	default:
	}
	return "", nil
}

// shorterThan reports whether d sets a limit below minimum. Zero sets none.
func shorterThan(d *durationpb.Duration, minimum time.Duration) bool {
	return d.AsDuration() > 0 && d.AsDuration() < minimum
}

// projectCreateSaves are the fields that creating a project saves. Any other
// would be dropped without a word.
var projectCreateSaves = []string{
	"name", "title", "enforce_issue_title", "postgres_database_tenant_mode", "allow_self_approval", "ci_sampling_size",
	"parallel_tasks_per_rollout", "labels", "enforce_sql_review", "require_issue_approval", "require_plan_check_no_error",
	"allow_request_role", "allow_just_in_time_access", "allow_last_plan_editor_approval",
}

func refuseNewProject(_ context.Context, _ *mcpForms, r *v1pb.CreateProjectRequest) (string, error) {
	project := r.GetProject()
	if project == nil {
		return "", nil
	}
	var dropped []string
	reflected := project.ProtoReflect()
	fields := reflected.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		name := string(field.Name())
		if !reflected.Has(field) || slices.Contains(projectCreateSaves, name) || (name == "state" && project.GetState() == v1pb.State_ACTIVE) {
			continue
		}
		dropped = append(dropped, name)
	}
	if len(dropped) == 0 {
		return "", nil
	}
	return "creating a project does not save these fields: " + strings.Join(dropped, ", ") + "; create it without them, then change the project", nil
}

func refuseProjectUpdate(ctx context.Context, f *mcpForms, r *v1pb.UpdateProjectRequest) (string, error) {
	paths := r.GetUpdateMask().GetPaths()
	forces, labels := slices.Contains(paths, "force_issue_labels"), slices.Contains(paths, "issue_labels")
	if !forces && !labels {
		return "", nil
	}
	projectID, err := common.GetProjectID(r.GetProject().GetName())
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	stored, err := f.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get project: %v", err).WithCause(err)
	}
	if stored == nil {
		return "", nil
	}
	forced, count := stored.Setting.GetForceIssueLabels(), len(stored.Setting.GetIssueLabels())
	if forces {
		forced = r.GetProject().GetForceIssueLabels()
	}
	if labels {
		count = len(r.GetProject().GetIssueLabels())
	}
	if forced && count == 0 {
		return "the project would require a label on every issue and has no issue label to pick, so nobody could create an issue", nil
	}
	return "", nil
}

const emptyRoleReason = "a role needs at least one permission"

func refuseNewEmptyRole(_ context.Context, _ *mcpForms, r *v1pb.CreateRoleRequest) (string, error) {
	if len(r.GetRole().GetPermissions()) == 0 {
		return emptyRoleReason, nil
	}
	return "", nil
}

func refuseEmptyRole(ctx context.Context, f *mcpForms, r *v1pb.UpdateRoleRequest) (string, error) {
	if len(r.GetRole().GetPermissions()) > 0 {
		return "", nil
	}
	if slices.Contains(r.GetUpdateMask().GetPaths(), "permissions") {
		return emptyRoleReason, nil
	}
	if !r.GetAllowMissing() {
		return "", nil
	}
	stored, err := storedRole(ctx, f, r.GetRole().GetName())
	if err != nil || stored != nil {
		return "", err
	}
	return emptyRoleReason, nil
}

const shortSyncReason = "a sync interval must be at least 30 minutes, or 0 to turn it off"

func refuseNewInstance(_ context.Context, _ *mcpForms, r *v1pb.CreateInstanceRequest) (string, error) {
	if shorterThan(r.GetInstance().GetSyncInterval(), minMCPSyncInterval) {
		return shortSyncReason, nil
	}
	return "", nil
}

func refuseInstanceUpdate(ctx context.Context, f *mcpForms, r *v1pb.UpdateInstanceRequest) (string, error) {
	paths := r.GetUpdateMask().GetPaths()
	tooShort := shorterThan(r.GetInstance().GetSyncInterval(), minMCPSyncInterval)
	if tooShort && slices.Contains(paths, "sync_interval") {
		return shortSyncReason, nil
	}
	dataSources := slices.Contains(paths, "data_sources")
	if !dataSources && (!tooShort || !r.GetAllowMissing()) {
		return "", nil
	}
	stored, err := storedInstance(ctx, f, r.GetInstance().GetName())
	if err != nil {
		return "", err
	}
	if stored == nil {
		if tooShort && r.GetAllowMissing() {
			return shortSyncReason, nil
		}
		return "", nil
	}
	if dataSources {
		return "this would replace every data source of the instance, and drop the secrets that are not sent again; use InstanceService/AddDataSource, UpdateDataSource or RemoveDataSource", nil
	}
	return "", nil
}

func refuseInstanceUpdates(ctx context.Context, f *mcpForms, r *v1pb.BatchUpdateInstancesRequest) (string, error) {
	for _, update := range r.GetRequests() {
		if reason, err := refuseInstanceUpdate(ctx, f, update); reason != "" || err != nil {
			return reason, err
		}
	}
	return "", nil
}

func refuseDeactivatingYourself(ctx context.Context, _ *mcpForms, r *v1pb.DeleteUserRequest) (string, error) {
	email, err := common.GetUserEmail(r.GetName())
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	user, ok := GetUserFromContext(ctx)
	if !ok || !strings.EqualFold(email, user.Email) {
		return "", nil
	}
	return "you cannot deactivate yourself; another admin can", nil
}

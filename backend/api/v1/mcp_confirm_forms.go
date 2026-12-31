package v1

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	annotationsproto "google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpForms says what the confirmation form of each request shows. It reads what
// is stored through the services' own Get methods, so a form shows a value as
// the API returns it, with secrets blanked.
type mcpForms struct {
	store          *store.Store
	licenseService *enterprise.LicenseService
	profile        *config.Profile

	projects   *ProjectService
	instances  *InstanceService
	databases  *DatabaseService
	groups     *DatabaseGroupService
	userGroups *GroupService
	roles      *RoleService
	accounts   *ServiceAccountService
	workloads  *WorkloadIdentityService
	users      *UserService
	providers  *IdentityProviderService
	policies   *OrgPolicyService
	settings   *SettingService
	reviews    *ReviewConfigService
	catalogs   *DatabaseCatalogService
	workspaces *WorkspaceService
	grants     *AccessGrantService

	savedQueries *SavedQueryService
}

func newMCPForms(stores *store.Store, licenseService *enterprise.LicenseService, iamManager *iam.Manager, profile *config.Profile, sampleManager sample.Manager) *mcpForms {
	return &mcpForms{
		store:          stores,
		licenseService: licenseService,
		profile:        profile,
		projects:       &ProjectService{store: stores, profile: profile, iamManager: iamManager, licenseService: licenseService},
		instances:      &InstanceService{store: stores, profile: profile, licenseService: licenseService, sampleManager: sampleManager},
		databases:      &DatabaseService{store: stores, profile: profile, iamManager: iamManager},
		groups:         &DatabaseGroupService{store: stores, licenseService: licenseService},
		userGroups:     &GroupService{store: stores, iamManager: iamManager, licenseService: licenseService},
		roles:          &RoleService{store: stores, licenseService: licenseService},
		accounts:       &ServiceAccountService{store: stores, profile: profile},
		workloads:      &WorkloadIdentityService{store: stores, profile: profile},
		users:          &UserService{store: stores, licenseService: licenseService, profile: profile, iamManager: iamManager},
		providers:      &IdentityProviderService{store: stores, licenseService: licenseService, profile: profile},
		policies:       NewOrgPolicyService(stores, licenseService, iamManager),
		settings:       NewSettingService(stores, profile, licenseService, iamManager),
		reviews:        &ReviewConfigService{store: stores},
		catalogs:       &DatabaseCatalogService{store: stores},
		workspaces:     &WorkspaceService{store: stores, iamManager: iamManager, profile: profile, licenseService: licenseService},
		grants:         &AccessGrantService{store: stores, licenseService: licenseService},
		savedQueries:   NewSavedQueryService(stores, iamManager),
	}
}

// mcpFormBuilder collects what one request's form shows.
type mcpFormBuilder struct {
	*mcpForms
	change *auth.MCPChange
	// kinds are what the request does. A form changes them when stored data
	// decides, such as an update that creates.
	kinds mcpRequestKinds
	// stored is what the request replaces: a whole value, or the fields an update
	// names.
	stored proto.Message
	// showQuiet describes an update that alone would not ask, in a batch that
	// does.
	showQuiet bool
}

func (b *mcpFormBuilder) title(verb, format string, args ...any) {
	b.change.Verb, b.change.Title = verb, fmt.Sprintf(format, args...)
}

// fact adds a line that may go under the choice, minor one that may go there
// uncounted, and lead one that stays in the message.
func (b *mcpFormBuilder) fact(format string, args ...any) {
	b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: fmt.Sprintf(format, args...)})
}

func (b *mcpFormBuilder) minor(format string, args ...any) {
	b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: fmt.Sprintf(format, args...), Minor: true})
}

func (b *mcpFormBuilder) lead(format string, args ...any) {
	b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: fmt.Sprintf(format, args...), Leads: true})
}

type mcpFormOf func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error

// formOf is a form for one request type.
func formOf[R proto.Message](describe func(ctx context.Context, b *mcpFormBuilder, request R) error) mcpFormOf {
	return func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error {
		typed, ok := request.(R)
		if !ok {
			return connect.Errorf(connect.CodeInternal, "a confirmation form got %T", request)
		}
		return describe(ctx, b, typed)
	}
}

// checkHandlerPermission checks, before the user is asked, a permission that the
// ACL interceptor leaves to the handler. What is missing is left to the form.
func (f *mcpForms) checkHandlerPermission(ctx context.Context, request proto.Message) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	require := func(perm permission.Permission) error {
		user, ok := GetUserFromContext(ctx)
		if !ok {
			return connect.NewError(connect.CodeInternal, "user not found")
		}
		ok, err := f.userGroups.iamManager.CheckPermission(ctx, perm, user, workspaceID)
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
		}
		if !ok {
			return permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", perm))
		}
		return nil
	}
	requireInGroup := func(name string, perm, missing permission.Permission) error {
		group, err := f.store.GetGroupByName(ctx, workspaceID, name)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		if group == nil {
			return require(missing)
		}
		user, ok := GetUserFromContext(ctx)
		if !ok {
			return connect.NewError(connect.CodeInternal, "user not found")
		}
		return f.userGroups.checkPermission(ctx, group, user, perm)
	}
	requireForPolicy := func(parent string, policyType v1pb.PolicyType, perm func(policyPermSet) permission.Permission) error {
		resourceType, _, err := common.GetPolicyResourceTypeAndResource(parent)
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		storeType, err := convertV1PBToStorePBPolicyType(policyType)
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		return f.policies.checkPolicyPermission(ctx, perm(policyPermissions(storeType)), &store.PolicyMessage{ResourceType: resourceType, Resource: parent})
	}
	create := func(p policyPermSet) permission.Permission { return p.create }

	switch r := request.(type) {
	case *v1pb.UpdateGroupRequest:
		return requireInGroup(r.GetGroup().GetName(), permission.GroupsUpdate, permission.GroupsCreate)
	case *v1pb.DeleteGroupRequest:
		return requireInGroup(r.GetName(), permission.GroupsDelete, permission.GroupsDelete)
	case *v1pb.DeleteUserRequest:
		return require(permission.UsersDelete)
	case *v1pb.UndeleteUserRequest:
		return require(permission.UsersUndelete)
	case *v1pb.UpdateSettingRequest:
		name, err := convertStringToSettingName(strings.TrimPrefix(r.GetSetting().GetName(), common.SettingNamePrefix))
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		return f.settings.checkSettingPermission(ctx, settingUpdatePermission(name))
	case *v1pb.CreatePolicyRequest:
		return requireForPolicy(r.GetParent(), r.GetPolicy().GetType(), create)
	case *v1pb.UpdatePolicyRequest:
		policy, parent, err := f.policies.findPolicyMessage(ctx, r.GetPolicy().GetName())
		if connect.CodeOf(err) == connect.CodeNotFound && r.GetAllowMissing() {
			return requireForPolicy(parent, r.GetPolicy().GetType(), create)
		}
		if err != nil {
			return err
		}
		return f.policies.checkPolicyPermission(ctx, policyPermissions(policy.Type).update, policy)
	case *v1pb.DeletePolicyRequest:
		policy, _, err := f.policies.findPolicyMessage(ctx, r.GetName())
		if err != nil {
			return err
		}
		return f.policies.checkPolicyPermission(ctx, policyPermissions(policy.Type).del, policy)
	default:
		return nil
	}
}

// describe returns what the form for request shows, or nil when the request
// asks nothing or a tool with a form of its own has confirmed it.
func (f *mcpForms) describe(ctx context.Context, procedure string, request proto.Message) (*auth.MCPChange, proto.Message, error) {
	form, ok := mcpGeneralForms[procedure]
	if !ok {
		return nil, nil, nil
	}
	if confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx); ok && confirmed.Procedure == procedure && confirmed.Request == nil && !confirmed.Unasked {
		return nil, nil, nil
	}
	for _, one := range append(batchItems(request), request) {
		if err := refuseMissingContents(one); err != nil {
			return nil, nil, err
		}
	}
	b := &mcpFormBuilder{mcpForms: f, change: &auth.MCPChange{}, kinds: mcpRequestKindTable[procedure](request)}
	if err := form(ctx, b, request); err != nil {
		return nil, nil, err
	}
	b.change.Actions = append(b.kinds.actions(), actionsOf(b.kinds.oneOf)...)
	if len(b.change.Actions) == 0 {
		return nil, nil, nil
	}
	if err := refuseMCPFormRows(ctx, procedure, b.change.Actions); err != nil {
		return nil, nil, err
	}
	if err := f.checkSave(ctx, procedure, request); err != nil {
		return nil, nil, err
	}
	if _, only := validateOnlyField(request); only {
		b.lead("This only checks the request: nothing is saved.")
	}
	if err := b.warn(ctx, procedure, request); err != nil {
		return nil, nil, err
	}
	return b.change, b.stored, nil
}

// refuseMCPFormRows refuses a change that uses a row that is off, before its
// contents are checked or anyone is asked. A tool that previews its own form
// names the actions that form covers.
func refuseMCPFormRows(ctx context.Context, procedure string, actions []auth.MCPAction) error {
	if covered := auth.MCPFormPreviewActions(ctx); len(covered) > 0 {
		actions = covered
	}
	return refuseMCPActions(ctx, procedure, actions)
}

// mcpAsksWithGeneralForm reports whether an unconfirmed request to procedure is
// refused past the gate, with its form. Any other request that asks must be
// refused at the gate.
func mcpAsksWithGeneralForm(procedure string) bool {
	_, ok := mcpGeneralForms[procedure]
	return ok
}

// mcpGeneralForms has a form for every method that can ask and that no tool of
// its own covers whole. TestMCPGeneralFormsCoverWhatAsks holds it to the
// request table.
var mcpGeneralForms map[string]mcpFormOf

func init() {
	mcpGeneralForms = map[string]mcpFormOf{
		v1connect.ProjectServiceCreateProjectProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.CreateProjectRequest) error {
			if stored, err := storedProject(ctx, b.mcpForms, common.FormatProject(r.GetProjectId())); err == nil && stored != nil {
				return connect.Errorf(connect.CodeAlreadyExists, "project %q exists already", r.GetProjectId())
			}
			b.title("Create", "Create %s", resourceText("project", common.FormatProject(r.GetProjectId())))
			for _, setting := range projectSettingsOff(r.GetProject()) {
				b.lead("%s: off", capitalizeFirst(fieldLabel(setting)))
			}
			return b.fields(r.GetProject(), nil, nil, consoleProjectSettings...)
		}),
		// The permission check refuses a project that does not exist, so this never creates one.
		v1connect.ProjectServiceUpdateProjectProcedure: updateForm("project", storedProject, nil),
		v1connect.ProjectServiceDeleteProjectProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteProjectRequest) error {
			return b.projectRemoval(ctx, []string{r.GetName()}, r.GetPurge())
		}),
		v1connect.ProjectServiceBatchDeleteProjectsProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.BatchDeleteProjectsRequest) error {
			return b.projectRemoval(ctx, r.GetNames(), r.GetPurge())
		}),
		v1connect.ProjectServiceUndeleteProjectProcedure: namedForm("Restore", "project", storedProject),
		v1connect.ProjectServiceAddWebhookProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.AddWebhookRequest) error {
			b.title("Add webhook", "Add a webhook to %s", resourceText("project", r.GetProject()))
			return b.fields(r.GetWebhook(), nil, nil)
		}),
		v1connect.ProjectServiceUpdateWebhookProcedure: updateForm("webhook", storedWebhook, always(manageProjects).of),
		v1connect.ProjectServiceRemoveWebhookProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.RemoveWebhookRequest) error {
			b.title("Delete", "Delete %s", resourceText("webhook", r.GetWebhook().GetName()))
			stored, err := storedWebhook(ctx, b.mcpForms, r.GetWebhook().GetName())
			if err != nil {
				return err
			}
			webhook, ok := stored.(*v1pb.Webhook)
			if !ok {
				return notFoundToChange("webhook", r.GetWebhook().GetName())
			}
			b.fact("Title: %q", webhook.GetTitle())
			return nil
		}),
		v1connect.ProjectServiceTestWebhookProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.TestWebhookRequest) error {
			b.title("Send", "Send a test message from %s", resourceText("project", r.GetProject()))
			return b.fields(r.GetWebhook(), nil, nil)
		}),
		v1connect.ProjectServiceSetIamPolicyProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.SetIamPolicyRequest) error {
			b.kinds = mcpRequestKinds{all: []mcpRequestKind{manageUsers}}
			if err := refuseMCPFormRows(ctx, v1connect.ProjectServiceSetIamPolicyProcedure, b.kinds.actions()); err != nil {
				return err
			}
			b.title("Save", "Change who holds which role in %s", resourceText("project", r.GetResource()))
			stored, err := fetchStored(ctx, b.projects.GetIamPolicy, &v1pb.GetIamPolicyRequest{Resource: r.GetResource()})
			if err != nil {
				return err
			}
			return b.members(ctx, r, stored)
		}),
		v1connect.WorkspaceServiceSetIamPolicyProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.SetIamPolicyRequest) error {
			b.title("Save", "Change who holds which role in the workspace")
			stored, err := fetchStored(ctx, b.workspaces.GetIamPolicy, &v1pb.GetIamPolicyRequest{Resource: r.GetResource()})
			if err != nil {
				return err
			}
			return b.members(ctx, r, stored)
		}),

		v1connect.InstanceServiceCreateInstanceProcedure: createForm("instance", "instance_id", storedInstance, func(ctx context.Context, f *mcpForms, m proto.Message) (string, error) {
			r := messageAs[*v1pb.CreateInstanceRequest](m)
			if _, err := f.instances.getProjectInstanceParent(ctx, r.Parent); err != nil {
				return "", err
			}
			return getRequestResource(m, v1connect.InstanceServiceCreateInstanceProcedure), nil
		}),
		v1connect.InstanceServiceUpdateInstanceProcedure:       updateForm("instance", storedInstance, always(manageInstances).of),
		v1connect.InstanceServiceBatchUpdateInstancesProcedure: batchUpdateForm("instance", storedInstance, always(manageInstances).of),
		v1connect.InstanceServiceDeleteInstanceProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteInstanceRequest) error {
			instance, err := getInstanceMessageForLifecycle(ctx, b.store, r.GetName())
			if err != nil {
				return err
			}
			if instance.Deleted && !r.GetPurge() {
				return connect.Errorf(connect.CodeFailedPrecondition, "%s is already archived", resourceText("instance", r.GetName()))
			}
			b.removal([]string{r.GetName()}, "instance", r.GetPurge())
			return nil
		}),
		v1connect.InstanceServiceUndeleteInstanceProcedure: namedForm("Restore", "instance", storedArchivedInstance),
		v1connect.InstanceServiceAddDataSourceProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.AddDataSourceRequest) error {
			b.title("Add", "Add a data source to %s", resourceText("instance", r.GetName()))
			return b.fields(r.GetDataSource(), nil, nil)
		}),
		v1connect.InstanceServiceUpdateDataSourceProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateDataSourceRequest) error {
			stored, err := b.storedDataSource(ctx, r.GetName(), r.GetDataSource().GetId())
			if err != nil {
				return err
			}
			if stored == nil && r.GetAllowMissing() {
				b.title("Add", "Add data source %q to %s", r.GetDataSource().GetId(), resourceText("instance", r.GetName()))
				return b.fields(r.GetDataSource(), nil, nil)
			}
			if stored != nil {
				b.stored = onlyFields(stored, r.GetUpdateMask().GetPaths())
			}
			b.title("Save", "Change data source %q of %s", r.GetDataSource().GetId(), resourceText("instance", r.GetName()))
			return b.fields(r.GetDataSource(), stored, r.GetUpdateMask().GetPaths())
		}),
		v1connect.InstanceServiceRemoveDataSourceProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.RemoveDataSourceRequest) error {
			stored, err := b.storedDataSource(ctx, r.GetName(), r.GetDataSource().GetId())
			if err != nil {
				return err
			}
			if stored == nil {
				return notFoundToChange("data source", r.GetDataSource().GetId())
			}
			b.title("Remove", "Remove data source %q of %s", r.GetDataSource().GetId(), resourceText("instance", r.GetName()))
			return nil
		}),
		v1connect.InstanceServiceListInstanceDatabaseProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.ListInstanceDatabaseRequest) error {
			b.title("Connect", "Connect to a server to list its databases")
			return b.fields(r.GetInstance(), nil, nil)
		}),
		v1connect.InstanceServiceImportInstancesProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.ImportInstancesRequest) error {
			if _, err := b.instances.getProjectInstanceParent(ctx, r.Parent); err != nil {
				return err
			}
			b.title("Import", "Import instances into %s", resourceText("project", r.GetParent()))
			return b.fields(r, nil, nil, "parent")
		}),
		v1connect.InstanceServicePrepareSampleProjectInstanceProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.PrepareSampleProjectInstanceRequest) error {
			b.title("Create", "Create the sample instance in %s", resourceText("project", r.GetParent()))
			return nil
		}),

		v1connect.DatabaseServiceUpdateDatabaseProcedure:       updateForm("database", storedDatabase, nil),
		v1connect.DatabaseServiceBatchUpdateDatabasesProcedure: batchUpdateForm("database", storedDatabase, nil),
		v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure: createForm("database group", "database_group_id", storedDatabaseGroup, nameOf(func(r *v1pb.CreateDatabaseGroupRequest) string {
			return r.GetParent() + "/" + common.DatabaseGroupNamePrefix + r.GetDatabaseGroupId()
		})),
		v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure: updateForm("database group", storedDatabaseGroup, always(manageDatabases).of),
		v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure: namedForm("Delete", "database group", storedDatabaseGroup),

		v1connect.ServiceAccountServiceCreateServiceAccountProcedure: createForm("service account", "service_account_id", storedServiceAccount, func(_ context.Context, f *mcpForms, m proto.Message) (string, error) {
			r := messageAs[*v1pb.CreateServiceAccountRequest](m)
			_, err := f.accounts.parentProject(r.GetParent())
			return common.ServiceAccountNamePrefix + common.BuildServiceAccountEmail(r.GetServiceAccountId(), projectOf(r.GetParent())), err
		}),
		v1connect.ServiceAccountServiceUpdateServiceAccountProcedure:   updateForm("service account", storedServiceAccount, nil),
		v1connect.ServiceAccountServiceDeleteServiceAccountProcedure:   namedForm("Deactivate", "service account", storedServiceAccount),
		v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure: namedForm("Restore", "service account", storedServiceAccount),
		v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure: createForm("workload identity", "workload_identity_id", storedWorkloadIdentity, func(ctx context.Context, f *mcpForms, m proto.Message) (string, error) {
			r := messageAs[*v1pb.CreateWorkloadIdentityRequest](m)
			_, err := f.workloads.parentProject(ctx, r.GetParent())
			if err == nil {
				err = checkWorkloadIdentityID(r.GetWorkloadIdentityId())
			}
			return common.WorkloadIdentityNamePrefix + common.BuildWorkloadIdentityEmail(r.GetWorkloadIdentityId(), projectOf(r.GetParent())), err
		}),
		v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure:   updateForm("workload identity", storedWorkloadIdentity, nil),
		v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure:   namedForm("Deactivate", "workload identity", storedWorkloadIdentity),
		v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure: namedForm("Restore", "workload identity", storedWorkloadIdentity),

		v1connect.UserServiceDeleteUserProcedure:   namedForm("Deactivate", "user", storedUser),
		v1connect.UserServiceUndeleteUserProcedure: namedForm("Restore", "user", storedUser),
		v1connect.GroupServiceCreateGroupProcedure: createForm("group", "group_email", storedGroup, nameOf(func(r *v1pb.CreateGroupRequest) string {
			return common.GroupPrefix + r.GetGroupEmail()
		})),
		v1connect.GroupServiceUpdateGroupProcedure: updateForm("group", storedGroup, always(manageUsers).of),
		v1connect.GroupServiceDeleteGroupProcedure: namedForm("Delete", "group", storedGroup),
		v1connect.RoleServiceCreateRoleProcedure: createForm("role", "role_id", storedRole, nameOf(func(r *v1pb.CreateRoleRequest) string {
			return common.FormatRole(r.GetRoleId())
		})),
		v1connect.RoleServiceUpdateRoleProcedure: updateForm("role", storedRole, always(manageCustomRoles).of),
		v1connect.RoleServiceDeleteRoleProcedure: namedForm("Delete", "role", storedRole),

		v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: createForm("sign-in provider", "identity_provider_id", storedProvider, nameOf(func(r *v1pb.CreateIdentityProviderRequest) string {
			return common.IdentityProviderNamePrefix + r.GetIdentityProviderId()
		})),
		v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: updateForm("sign-in provider", storedProvider, always(manageSignIn).of),
		v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure: namedForm("Delete", "sign-in provider", storedProvider),
		v1connect.IdentityProviderServiceTestIdentityProviderProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.TestIdentityProviderRequest) error {
			b.title("Connect", "Test the connection of a sign-in provider")
			return b.fields(r.GetIdentityProvider(), nil, nil)
		}),
		v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, _ *v1pb.RotateDirectorySyncTokenRequest) error {
			b.title("Replace", "Replace the directory sync token")
			return nil
		}),
		v1connect.WorkspaceServiceUpdateWorkspaceProcedure: updateForm("workspace", storedWorkspace, nil),

		v1connect.SettingServiceTestEmailSettingProcedure: formOf(func(_ context.Context, b *mcpFormBuilder, r *v1pb.TestEmailSettingRequest) error {
			b.title("Send", "Send a test email")
			return b.fields(r, nil, nil)
		}),
		v1connect.SettingServiceUpdateSettingProcedure: formOf(describeSetting),

		v1connect.ReviewConfigServiceCreateReviewConfigProcedure: createForm("SQL review config", "review_config.name", storedReviewConfig, nameOf(func(r *v1pb.CreateReviewConfigRequest) string {
			return r.GetReviewConfig().GetName()
		})),
		v1connect.ReviewConfigServiceUpdateReviewConfigProcedure:       updateForm("SQL review config", storedReviewConfig, always(manageChangePolicies).of),
		v1connect.ReviewConfigServiceDeleteReviewConfigProcedure:       namedForm("Delete", "SQL review config", storedReviewConfig),
		v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure: formOf(describeCatalog),
		v1connect.OrgPolicyServiceCreatePolicyProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.CreatePolicyRequest) error {
			policy := proto.CloneOf(r.GetPolicy())
			policy.Name = r.GetParent() + "/" + common.PolicyNamePrefix + strings.ToLower(policy.GetType().String())
			if _, _, err := b.policies.findPolicyMessage(ctx, policy.GetName()); connect.CodeOf(err) != connect.CodeNotFound {
				return cmp.Or(err, errPolicyExists(ctx, r.GetParent(), policy.GetType()))
			}
			return b.policy(ctx, policy, nil)
		}),
		v1connect.OrgPolicyServiceUpdatePolicyProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdatePolicyRequest) error {
			_, _, err := b.policies.findPolicyMessage(ctx, r.GetPolicy().GetName())
			switch {
			case err == nil:
				return b.policy(ctx, r.GetPolicy(), r.GetUpdateMask().GetPaths())
			case connect.CodeOf(err) == connect.CodeNotFound && r.GetAllowMissing():
				return b.policy(ctx, r.GetPolicy(), nil)
			default:
				return err
			}
		}),
		v1connect.OrgPolicyServiceDeletePolicyProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeletePolicyRequest) error {
			if _, _, err := b.policies.findPolicyMessage(ctx, r.GetName()); err != nil {
				return err
			}
			parent, _, _ := strings.Cut(r.GetName(), "/"+common.PolicyNamePrefix)
			policyType := auth.PolicyTypeInName(r.GetName())
			b.title("Remove", "Remove the %s of %s", policyText(policyType), policyParentText(parent))
			if policyType == v1pb.PolicyType_REVIEW_RULE {
				return b.reviewRules(ctx, parent, nil)
			}
			return nil
		}),
		v1connect.AccessGrantServiceActivateAccessGrantProcedure: formOf(func(ctx context.Context, b *mcpFormBuilder, r *v1pb.ActivateAccessGrantRequest) error {
			stored, err := fetchStored(ctx, b.grants.GetAccessGrant, &v1pb.GetAccessGrantRequest{Name: r.GetName()})
			if err != nil {
				return err
			}
			b.title("Reactivate", "Reactivate an access grant")
			b.accessGrant(stored, strings.TrimPrefix(stored.GetCreator(), common.UserNamePrefix))
			return nil
		}),
	}
}

func (k mcpKindsOf) of(resource proto.Message) mcpRequestKinds { return k(resource) }

// fetchStored calls a service's own read. A resource that is not stored is nil.
func fetchStored[Req, Res any](ctx context.Context, get func(context.Context, *Req) (*Res, error), request *Req) (*Res, error) {
	response, err := get(ctx, request)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// storedReader reads a resource by name, as nil when nothing has that name.
type storedReader func(ctx context.Context, f *mcpForms, name string) (proto.Message, error)

func orMissing[M proto.Message](message M, err error) (proto.Message, error) {
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return message, nil
}

func storedProject(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.projects.GetProject, &v1pb.GetProjectRequest{Name: name}))
}

func storedInstance(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.instances.GetInstance, &v1pb.GetInstanceRequest{Name: name}))
}

// storedArchivedInstance also finds an instance whose project is archived, as
// restoring one does.
func storedArchivedInstance(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	instance, err := getInstanceMessageForLifecycle(ctx, f.store, name)
	if err != nil {
		return orMissing[*v1pb.Instance](nil, err)
	}
	return convertToV1Instance(instance), nil
}

func storedDatabase(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.databases.GetDatabase, &v1pb.GetDatabaseRequest{Name: name}))
}

func storedDatabaseGroup(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.groups.GetDatabaseGroup, &v1pb.GetDatabaseGroupRequest{Name: name}))
}

func storedUser(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.users.GetUser, &v1pb.GetUserRequest{Name: name}))
}

func storedServiceAccount(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.accounts.GetServiceAccount, &v1pb.GetServiceAccountRequest{Name: name}))
}

func storedWorkloadIdentity(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.workloads.GetWorkloadIdentity, &v1pb.GetWorkloadIdentityRequest{Name: name}))
}

func storedGroup(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.userGroups.GetGroup, &v1pb.GetGroupRequest{Name: name}))
}

func storedRole(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.roles.GetRole, &v1pb.GetRoleRequest{Name: name}))
}

func storedProvider(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.providers.GetIdentityProvider, &v1pb.GetIdentityProviderRequest{Name: name}))
}

func storedReviewConfig(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.reviews.GetReviewConfig, &v1pb.GetReviewConfigRequest{Name: name}))
}

func storedWorkspace(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	return orMissing(fetchStored(ctx, f.workspaces.GetWorkspace, &v1pb.GetWorkspaceRequest{Name: name}))
}

func storedWebhook(ctx context.Context, f *mcpForms, name string) (proto.Message, error) {
	project, _, ok := strings.Cut(name, "/"+common.WebhookIDPrefix)
	if !ok {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "%q names no webhook", name)
	}
	stored, err := fetchStored(ctx, f.projects.GetProject, &v1pb.GetProjectRequest{Name: project})
	if err != nil {
		return nil, err
	}
	for _, webhook := range stored.GetWebhooks() {
		if webhook.GetName() == name {
			return webhook, nil
		}
	}
	return nil, nil
}

func (f *mcpForms) storedDataSource(ctx context.Context, instance, id string) (proto.Message, error) {
	stored, err := fetchStored(ctx, f.instances.GetInstance, &v1pb.GetInstanceRequest{Name: instance})
	if err != nil {
		return nil, err
	}
	for _, dataSource := range stored.GetDataSources() {
		if dataSource.GetId() == id {
			return dataSource, nil
		}
	}
	return nil, nil
}

// createForm describes a create from every field the request sets.
// idField is where the request has the new resource's ID.
func createForm(noun, idField string, read storedReader, nameOf resourceNamer) mcpFormOf {
	return func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error {
		resource, _ := requestResource(request)
		name, err := nameOf(ctx, b.mcpForms, request)
		if err != nil {
			return err
		}
		if id := shortResourceName(noun, name); id == "" || strings.HasPrefix(id, "@") {
			return connect.Errorf(connect.CodeInvalidArgument, "the new %s has no ID: send one as %s", noun, idField)
		}
		stored, err := read(ctx, b.mcpForms, name)
		if err != nil {
			return err
		}
		if stored != nil {
			return connect.Errorf(connect.CodeAlreadyExists, "%s exists already", resourceText(noun, name))
		}
		b.title("Create", "Create %s", resourceText(noun, name))
		return b.fields(resource, nil, nil)
	}
}

// updateForm describes an update against what is stored, or the create it
// becomes when nothing is and the request allows that. createKinds is nil for a
// method that never creates.
func updateForm(noun string, read storedReader, createKinds func(resource proto.Message) mcpRequestKinds) mcpFormOf {
	return func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error {
		resource, name := requestResource(request)
		stored, err := read(ctx, b.mcpForms, name)
		if err != nil {
			return err
		}
		if stored == nil {
			if createKinds == nil || !allowsMissing(request) {
				// The handler says what is missing, as it does for the console.
				b.kinds = mcpRequestKinds{}
				return nil
			}
			b.kinds = createKinds(resource)
			b.title("Create", "Create %s", resourceText(noun, name))
			return b.fields(resource, nil, nil)
		}
		b.stored = onlyFields(stored, updatePaths(request))
		if len(b.kinds.actions()) == 0 && !b.showQuiet {
			return nil
		}
		if noun == "workspace" {
			b.title("Save", "Change the workspace")
		} else {
			b.title("Save", "Change %s", resourceText(noun, name))
		}
		return b.fields(resource, stored, updatePaths(request))
	}
}

// batchUpdateForm lists each change once, with the items it is made to.
func batchUpdateForm(noun string, read storedReader, createKinds func(resource proto.Message) mcpRequestKinds) mcpFormOf {
	return func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error {
		items := batchItems(request)
		// Once one item asks, the form shows them all.
		asks := func(item proto.Message) bool {
			return len(itemKinds(item, b.kinds).actions()) > 0 || allowsMissing(item)
		}
		showQuiet := slices.ContainsFunc(items, asks)
		var kinds mcpRequestKinds
		var changes []auth.MCPFact
		alike := map[string][]string{}
		instances, databases := &v1pb.BatchUpdateInstancesResponse{}, &v1pb.BatchUpdateDatabasesResponse{}
		named := map[string]bool{}
		for _, item := range items {
			_, name := requestResource(item)
			if named[name] {
				// The second update would replace what the first one saved, which the
				// form does not show.
				return connect.Errorf(connect.CodeInvalidArgument, "%q is in the batch twice: put its changes in one request", name)
			}
			named[name] = true
			one := &mcpFormBuilder{mcpForms: b.mcpForms, change: &auth.MCPChange{}, kinds: itemKinds(item, b.kinds), showQuiet: showQuiet}
			if err := updateForm(noun, read, createKinds)(ctx, one, item); err != nil {
				return err
			}
			kinds = kinds.and(one.kinds)
			instances.Instances = append(instances.Instances, cmp.Or(messageAs[*v1pb.Instance](one.stored), &v1pb.Instance{}))
			databases.Databases = append(databases.Databases, cmp.Or(messageAs[*v1pb.Database](one.stored), &v1pb.Database{}))
			if one.change.Title == "" {
				continue
			}
			if len(items) == 1 {
				b.change.Verb, b.change.Title, changes = one.change.Verb, one.change.Title, one.change.Facts
				continue
			}
			if one.change.Verb == "Create" {
				one.change.Facts = append([]auth.MCPFact{{Text: "Creates", Leads: true}}, one.change.Facts...)
			}
			for _, fact := range one.change.Facts {
				if len(alike[fact.Text]) == 0 {
					changes = append(changes, fact)
				}
				alike[fact.Text] = append(alike[fact.Text], strconv.Quote(shortResourceName(noun, name)))
			}
		}
		b.kinds = kinds
		b.stored = databases
		if noun == "instance" {
			b.stored = instances
		}
		if len(items) == 1 && b.change.Title != "" {
			b.change.Facts = append(b.change.Facts, changes...)
			return nil
		}
		b.title("Save", "Change %s", countOf(len(items), noun))
		for _, change := range changes {
			on := alike[change.Text]
			joined := " on "
			if change.Text == "Creates" {
				joined = " "
			}
			change.Text += joined + countOf(len(on), noun)
			change.Items = on
			b.change.Facts = append(b.change.Facts, change)
		}
		return nil
	}
}

func itemKinds(item proto.Message, batch mcpRequestKinds) mcpRequestKinds {
	if _, ok := item.(*v1pb.UpdateInstanceRequest); ok {
		return byMask(manageInstances, quietInstanceFields...)(item)
	}
	return batch
}

// namedForm is the form of a request that names one resource and nothing else.
func namedForm(verb, noun string, read storedReader) mcpFormOf {
	return func(ctx context.Context, b *mcpFormBuilder, request proto.Message) error {
		reflected := request.ProtoReflect()
		field := reflected.Descriptor().Fields().ByName("name")
		if field == nil {
			return connect.Errorf(connect.CodeInternal, "%T names no resource", request)
		}
		name := reflected.Get(field).String()
		stored, err := read(ctx, b.mcpForms, name)
		if err != nil {
			return err
		}
		if stored == nil {
			return notFoundToChange(noun, name)
		}
		if state, ok := stored.(interface{ GetState() v1pb.State }); ok {
			switch deleted := state.GetState() == v1pb.State_DELETED; {
			case verb == "Restore" && !deleted:
				return connect.Errorf(connect.CodeFailedPrecondition, "%s is already active", resourceText(noun, name))
			case verb == "Deactivate" && deleted:
				return connect.Errorf(connect.CodeFailedPrecondition, "%s is already deactivated", resourceText(noun, name))
			default:
			}
		}
		b.title(verb, "%s %s", verb, resourceText(noun, name))
		return nil
	}
}

func notFoundToChange(noun, name string) error {
	return connect.Errorf(connect.CodeNotFound, "%s not found", resourceText(noun, name))
}

// resourceNamer names what a request creates, or refuses a request whose parent
// or environment the handler would refuse.
type resourceNamer func(ctx context.Context, f *mcpForms, request proto.Message) (string, error)

func nameOf[R proto.Message](name func(request R) string) resourceNamer {
	return func(_ context.Context, _ *mcpForms, request proto.Message) (string, error) {
		return name(messageAs[R](request)), nil
	}
}

// projectRemoval refuses to archive an archived project. The save skips one, so
// the form would name a project that does not change.
func (b *mcpFormBuilder) projectRemoval(ctx context.Context, names []string, purge bool) error {
	for _, name := range names {
		project, err := b.projects.getProjectMessage(ctx, name)
		if err != nil {
			return err
		}
		if project.Deleted && !purge {
			return connect.Errorf(connect.CodeFailedPrecondition, "%s is already archived", resourceText("project", name))
		}
	}
	b.removal(names, "project", purge)
	return nil
}

func (b *mcpFormBuilder) removal(names []string, noun string, purge bool) {
	verb := "Archive"
	if purge {
		verb = "Delete"
	}
	if len(names) == 1 {
		b.title(verb, "%s %s", verb, resourceText(noun, names[0]))
	} else {
		b.title(verb, "%s %s", verb, countOf(len(names), noun))
		var quoted []string
		for _, name := range names {
			quoted = append(quoted, strconv.Quote(shortResourceName(noun, name)))
		}
		b.lead("%s", strings.Join(quoted, ", "))
	}
	if purge {
		b.lead("This cannot be undone.")
	}
}

// fields adds a line for each field requested changes, leaving out those in
// skip.
func (b *mcpFormBuilder) fields(requested, stored proto.Message, paths []string, skip ...string) error {
	requested = withoutFields(requested, skip)
	if stored != nil {
		stored = withoutFields(stored, skip)
	}
	facts, err := changedFields(requested, stored, paths)
	if err != nil {
		return err
	}
	b.change.Facts = append(b.change.Facts, facts...)
	return nil
}

func withoutFields(message proto.Message, names []string) proto.Message {
	if len(names) == 0 {
		return message
	}
	message = proto.Clone(message)
	for _, name := range names {
		message.ProtoReflect().Clear(message.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name)))
	}
	return message
}

// members describes a whole policy sent in place of the stored one, by who
// gains and who loses which role.
func (b *mcpFormBuilder) members(ctx context.Context, request *v1pb.SetIamPolicyRequest, stored *v1pb.IamPolicy) error {
	check, err := iamPolicyCheck(ctx, b.store, !b.profile.SaaS, request)
	if err != nil {
		return err
	}
	previous, err := convertToStoreIamPolicy(stored)
	if err != nil {
		return err
	}
	if err := check(previous); err != nil {
		return err
	}
	if _, err := convertToStoreIamPolicy(request.GetPolicy()); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	// The handler reads the policy without its etag.
	replaced := proto.CloneOf(stored)
	replaced.Etag = ""
	b.stored = replaced
	type grant struct{ role, condition string }
	holders := func(policy *v1pb.IamPolicy) (map[grant][]string, []grant) {
		held := map[grant][]string{}
		var order []grant
		for _, binding := range policy.GetBindings() {
			key := grant{binding.GetRole(), binding.GetCondition().GetExpression()}
			if _, ok := held[key]; !ok {
				order = append(order, key)
			}
			for _, member := range binding.GetMembers() {
				if !slices.Contains(held[key], member) {
					held[key] = append(held[key], member)
				}
			}
		}
		return held, order
	}
	before, beforeOrder := holders(stored)
	after, afterOrder := holders(request.GetPolicy())
	line := func(verb, link string, key grant, members []string) {
		if len(members) == 0 {
			return
		}
		names := make([]string, len(members))
		for i, member := range members {
			names[i] = memberText(member)
		}
		where := ""
		if key.condition != "" {
			where = " when " + mcpConditionText(conditionOf(key.condition))
		}
		b.lead("%s %s %s %s%s", verb, strings.Join(names, ", "), link, roleText(key.role), where)
	}
	for _, key := range afterOrder {
		line("Gives", "the role", key, missingFrom(after[key], before[key]))
	}
	for _, key := range beforeOrder {
		line("Takes from", "the role", key, missingFrom(before[key], after[key]))
	}
	if len(b.change.Facts) == 0 {
		b.fact("No one gains or loses a role.")
	}
	return nil
}

// policy describes a change of the stored policy, or without paths the policy a
// request creates, against the default it takes the place of.
func (b *mcpFormBuilder) policy(ctx context.Context, policy *v1pb.Policy, paths []string) error {
	parent, _, _ := strings.Cut(policy.GetName(), "/"+common.PolicyNamePrefix)
	what := policyText(auth.PolicyTypeInName(policy.GetName()))
	inEffect, err := orMissing(fetchStored(ctx, b.policies.GetPolicy, &v1pb.GetPolicyRequest{Name: policy.GetName()}))
	if err != nil {
		return err
	}
	reviewRules := auth.PolicyTypeInName(policy.GetName()) == v1pb.PolicyType_REVIEW_RULE
	if paths == nil {
		b.title("Save", "Set the %s of %s", what, policyParentText(parent))
		if reviewRules {
			return b.reviewRules(ctx, parent, policy.GetReviewRulePolicy())
		}
		return b.fields(policy, inEffect, nil, "name", "type", "enforce", "resource_type")
	}
	b.stored = inEffect
	b.title("Save", "Change the %s of %s", what, policyParentText(parent))
	stored := messageAs[*v1pb.Policy](inEffect)
	enforced := stored.GetEnforce()
	if slices.Contains(paths, "enforce") {
		enforced = policy.GetEnforce()
	}
	// The rules in effect say what a new list does, unless the policy is off.
	shown := slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		return path == "type" || (reviewRules && enforced && path == "review_rule_policy")
	})
	if reviewRules {
		rules := stored.GetReviewRulePolicy()
		if slices.Contains(paths, "review_rule_policy") {
			rules = policy.GetReviewRulePolicy()
		}
		if !enforced {
			rules = nil
		}
		if err := b.reviewRules(ctx, parent, rules); err != nil || len(shown) == 0 {
			return err
		}
	}
	return b.fields(policy, inEffect, shown)
}

// reviewRules says which rules go on and off when parent's own policy becomes
// own, or goes away when own is nil. The nearest policy decides alone, so rules
// can change that the request does not name.
func (b *mcpFormBuilder) reviewRules(ctx context.Context, parent string, own *v1pb.ReviewRulePolicy) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	// No project has an empty ID, so this reads the workspace's.
	before, err := b.store.GetEffectiveReviewRulePolicy(ctx, workspaceID, "")
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	after := store.GetDefaultReviewRulePolicy()
	if project := projectOf(parent); project != "" {
		after = before
		if before, err = b.store.GetEffectiveReviewRulePolicy(ctx, workspaceID, project); err != nil {
			return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
	}
	names := func(rules []storepb.ReviewRuleType) []string {
		var names []string
		for _, rule := range rules {
			names = append(names, rule.String())
		}
		return names
	}
	was, is := names(before.GetRules()), names(after.GetRules())
	if own != nil {
		is = nil
		for _, rule := range own.GetRules() {
			is = append(is, rule.String())
		}
		if syntax := storepb.ReviewRuleType_SYNTAX.String(); !slices.Contains(is, syntax) {
			b.lead("Turns every review rule off, because %s is off.", syntax)
			if len(is) > 0 {
				b.fact("Lists: %s", strings.Join(is, ", "))
			}
			return nil
		}
	}
	off, on := missingFrom(was, is), missingFrom(is, was)
	if len(off) > 0 {
		b.lead("Turns off %s.", strings.Join(off, ", "))
	}
	if len(on) > 0 {
		b.fact("Turns on %s.", strings.Join(on, ", "))
	}
	if len(off)+len(on) == 0 {
		b.fact("The same rules stay on.")
	}
	return nil
}

// accessGrant says what grant opens, and to whom.
func (b *mcpFormBuilder) accessGrant(grant *v1pb.AccessGrant, person string) {
	b.accessTargets(grant, person)
	ends := "never"
	if grant.GetExpireTime() != nil {
		ends = grant.GetExpireTime().AsTime().UTC().Format("2006-01-02 15:04 MST")
	} else if grant.GetTtl() != nil {
		ends = readableMCPDuration(grant.GetTtl().AsDuration()) + " after it is granted"
	}
	b.lead("Unmasked: %s. Export: %s. Ends: %s.", yesOrNo(grant.GetUnmask()), yesOrNo(grant.GetExport()), ends)
	b.accessQuery(grant)
}

// accessTargets says where grant applies, and to whom unless person is empty.
// Both share one line of the message, and move under the choice when their names
// do not fit it.
func (b *mcpFormBuilder) accessTargets(grant *v1pb.AccessGrant, person string) {
	const line = 70
	var names []string
	for _, target := range grant.GetTargets() {
		names = append(names, strconv.Quote(target))
	}
	text, count := "On "+strings.Join(names, ", "), "On "+countOf(len(names), "database")
	if person != "" {
		names = append([]string{strconv.Quote(person)}, names...)
		text, count = "For "+names[0]+", on "+strings.Join(names[1:], ", "), "For 1 person, on "+countOf(len(names)-1, "database")
	}
	if len(text) <= line {
		b.lead("%s", text)
	} else {
		b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: count, Leads: true, Items: names})
	}
}

func (b *mcpFormBuilder) accessQuery(grant *v1pb.AccessGrant) {
	if grant.GetSchema() != "" {
		b.fact("Schema: %q", grant.GetSchema())
	}
	if grant.GetContainer() != "" {
		b.fact("Container: %q", grant.GetContainer())
	}
	b.fact("Query: %q", grant.GetQuery())
}

func yesOrNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// requestResource returns the resource a request carries, and its name.
func requestResource(request proto.Message) (resource proto.Message, name string) {
	reflected := request.ProtoReflect()
	fields := reflected.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if field.Kind() != protoreflect.MessageKind || field.IsList() || field.IsMap() || field.Message().FullName() == (&fieldmaskpb.FieldMask{}).ProtoReflect().Descriptor().FullName() {
			continue
		}
		resource := reflected.Get(field).Message()
		if named := resource.Descriptor().Fields().ByName("name"); named != nil {
			name = resource.Get(named).String()
		}
		return resource.Interface(), name
	}
	return request, ""
}

// refuseMissingContents refuses a request with no value for a message its API
// requires. A handler may read one without looking.
func refuseMissingContents(request proto.Message) error {
	reflected := request.ProtoReflect()
	fields := reflected.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if field.Kind() == protoreflect.MessageKind && !field.IsList() && !field.IsMap() && !reflected.Has(field) &&
			hasFieldBehavior(field, annotationsproto.FieldBehavior_REQUIRED) {
			return connect.Errorf(connect.CodeInvalidArgument, "%s must be set", field.Name())
		}
	}
	return nil
}

func batchItems(request proto.Message) []proto.Message {
	reflected := request.ProtoReflect()
	field := reflected.Descriptor().Fields().ByName("requests")
	if field == nil {
		return nil
	}
	list := reflected.Get(field).List()
	items := make([]proto.Message, 0, list.Len())
	for i := range list.Len() {
		items = append(items, list.Get(i).Message().Interface())
	}
	return items
}

func allowsMissing(request proto.Message) bool {
	allowed, ok := request.(interface{ GetAllowMissing() bool })
	return ok && allowed.GetAllowMissing()
}

func updatePaths(request proto.Message) []string {
	masked, ok := request.(interface {
		GetUpdateMask() *fieldmaskpb.FieldMask
	})
	if !ok {
		return nil
	}
	return masked.GetUpdateMask().GetPaths()
}

func projectOf(parent string) string {
	projectID, _ := common.GetProjectID(parent)
	return projectID
}

// resourceText names a resource as a person would: its kind and its ID, and
// the project that owns it.
func resourceText(noun, name string) string {
	text := fmt.Sprintf("%s %q", noun, shortResourceName(noun, name))
	if rest, ok := strings.CutPrefix(name, common.ProjectNamePrefix); ok && noun != "database" {
		if project, _, owned := strings.Cut(rest, "/"); owned {
			text += fmt.Sprintf(" of project %q", project)
		}
	}
	return text
}

// shortResourceName is the last part of a name. A database keeps its instance,
// since many instances hold one of the same name.
func shortResourceName(noun, name string) string {
	if noun == "database" {
		return name
	}
	return name[strings.LastIndex(name, "/")+1:]
}

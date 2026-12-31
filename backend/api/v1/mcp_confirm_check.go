package v1

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/api/auth"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// errChecksPassed ends a save that ran only for its checks.
var errChecksPassed = store.ErrNotCommitted

// endOfChecks stands in a save after every check that Bytebase can make by
// itself. It returns an error when the save runs only for its checks, before the
// user is asked about it. Nothing above it may write or reach a server that the
// request or a stored setting names. A save whose write makes checks of its own
// has none: that write rolls back, as [store.WithoutCommit] says.
func endOfChecks(ctx context.Context) error {
	if checkingOnly(ctx) {
		return errChecksPassed
	}
	return nil
}

func checkingOnly(ctx context.Context) bool {
	return store.IsWithoutCommit(ctx)
}

// mcpSaveCheck runs the save a request asks for, up to its [endOfChecks].
type mcpSaveCheck func(ctx context.Context, f *mcpForms, request proto.Message) error

func checkOf[Req, Res any](save func(f *mcpForms) func(context.Context, *Req) (*Res, error)) mcpSaveCheck {
	return func(ctx context.Context, f *mcpForms, request proto.Message) error {
		typed, ok := any(request).(*Req)
		if !ok {
			return connect.Errorf(connect.CodeInternal, "a check got %T", request)
		}
		_, err := save(f)(ctx, typed)
		return err
	}
}

// eachItem checks a batch, and then each of its items, since the save of a
// batch ends at the first item's checks.
func eachItem(batch, item mcpSaveCheck) mcpSaveCheck {
	return func(ctx context.Context, f *mcpForms, request proto.Message) error {
		result := batch(ctx, f, request)
		if result != nil && !errors.Is(result, errChecksPassed) {
			return result
		}
		for _, one := range batchItems(request) {
			if err := item(ctx, f, one); err != nil && !errors.Is(err, errChecksPassed) {
				return err
			}
		}
		return result
	}
}

var (
	checkInstanceUpdate = checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateInstanceRequest) (*v1pb.Instance, error) {
		return f.instances.UpdateInstance
	})
	checkDatabaseUpdate = checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateDatabaseRequest) (*v1pb.Database, error) {
		return f.databases.UpdateDatabase
	})
)

// checkBatchedInstanceUpdate passes over the limits, the last check of the save:
// BatchUpdateInstances counts its items together, and one item may free what
// another uses.
func checkBatchedInstanceUpdate(ctx context.Context, f *mcpForms, request proto.Message) error {
	err := checkInstanceUpdate(ctx, f, request)
	var limit *store.CapacityError
	if errors.As(err, &limit) {
		return errChecksPassed
	}
	return err
}

// mcpSaveChecks holds the check of every method with a form.
var mcpSaveChecks = map[string]mcpSaveCheck{
	v1connect.ProjectServiceCreateProjectProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateProjectRequest) (*v1pb.Project, error) {
		return f.projects.CreateProject
	}),
	v1connect.ProjectServiceUpdateProjectProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateProjectRequest) (*v1pb.Project, error) {
		return f.projects.UpdateProject
	}),
	v1connect.ProjectServiceDeleteProjectProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteProjectRequest) (*emptypb.Empty, error) {
		return f.projects.DeleteProject
	}),
	v1connect.ProjectServiceBatchDeleteProjectsProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.BatchDeleteProjectsRequest) (*emptypb.Empty, error) {
		return f.projects.BatchDeleteProjects
	}),
	v1connect.ProjectServiceUndeleteProjectProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UndeleteProjectRequest) (*v1pb.Project, error) {
		return f.projects.UndeleteProject
	}),
	v1connect.ProjectServiceAddWebhookProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.AddWebhookRequest) (*v1pb.Project, error) {
		return f.projects.AddWebhook
	}),
	v1connect.ProjectServiceUpdateWebhookProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateWebhookRequest) (*v1pb.Project, error) {
		return f.projects.UpdateWebhook
	}),
	v1connect.ProjectServiceRemoveWebhookProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.RemoveWebhookRequest) (*v1pb.Project, error) {
		return f.projects.RemoveWebhook
	}),

	v1connect.InstanceServiceCreateInstanceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateInstanceRequest) (*v1pb.Instance, error) {
		return f.instances.CreateInstance
	}),
	v1connect.InstanceServiceUpdateInstanceProcedure: checkInstanceUpdate,
	v1connect.InstanceServiceDeleteInstanceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteInstanceRequest) (*emptypb.Empty, error) {
		return f.instances.DeleteInstance
	}),
	v1connect.InstanceServiceUndeleteInstanceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UndeleteInstanceRequest) (*v1pb.Instance, error) {
		return f.instances.UndeleteInstance
	}),
	v1connect.InstanceServiceAddDataSourceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.AddDataSourceRequest) (*v1pb.Instance, error) {
		return f.instances.AddDataSource
	}),
	v1connect.InstanceServiceUpdateDataSourceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateDataSourceRequest) (*v1pb.Instance, error) {
		return f.instances.UpdateDataSource
	}),
	v1connect.InstanceServiceRemoveDataSourceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.RemoveDataSourceRequest) (*v1pb.Instance, error) {
		return f.instances.RemoveDataSource
	}),
	v1connect.InstanceServiceBatchUpdateInstancesProcedure: eachItem(checkOf(func(f *mcpForms) func(context.Context, *v1pb.BatchUpdateInstancesRequest) (*v1pb.BatchUpdateInstancesResponse, error) {
		return f.instances.BatchUpdateInstances
	}), checkBatchedInstanceUpdate),

	v1connect.DatabaseServiceUpdateDatabaseProcedure: checkDatabaseUpdate,
	v1connect.DatabaseServiceBatchUpdateDatabasesProcedure: eachItem(checkOf(func(f *mcpForms) func(context.Context, *v1pb.BatchUpdateDatabasesRequest) (*v1pb.BatchUpdateDatabasesResponse, error) {
		return f.databases.BatchUpdateDatabases
	}), checkDatabaseUpdate),
	v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateDatabaseGroupRequest) (*v1pb.DatabaseGroup, error) {
		return f.groups.CreateDatabaseGroup
	}),
	v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateDatabaseGroupRequest) (*v1pb.DatabaseGroup, error) {
		return f.groups.UpdateDatabaseGroup
	}),
	v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteDatabaseGroupRequest) (*emptypb.Empty, error) {
		return f.groups.DeleteDatabaseGroup
	}),

	v1connect.ServiceAccountServiceCreateServiceAccountProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateServiceAccountRequest) (*v1pb.ServiceAccount, error) {
		return f.accounts.CreateServiceAccount
	}),
	v1connect.ServiceAccountServiceUpdateServiceAccountProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateServiceAccountRequest) (*v1pb.ServiceAccount, error) {
		return f.accounts.UpdateServiceAccount
	}),
	v1connect.ServiceAccountServiceDeleteServiceAccountProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteServiceAccountRequest) (*emptypb.Empty, error) {
		return f.accounts.DeleteServiceAccount
	}),
	v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UndeleteServiceAccountRequest) (*v1pb.ServiceAccount, error) {
		return f.accounts.UndeleteServiceAccount
	}),
	v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
		return f.workloads.CreateWorkloadIdentity
	}),
	v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
		return f.workloads.UpdateWorkloadIdentity
	}),
	v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteWorkloadIdentityRequest) (*emptypb.Empty, error) {
		return f.workloads.DeleteWorkloadIdentity
	}),
	v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UndeleteWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
		return f.workloads.UndeleteWorkloadIdentity
	}),

	v1connect.UserServiceDeleteUserProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteUserRequest) (*emptypb.Empty, error) {
		return f.users.DeleteUser
	}),
	v1connect.UserServiceUndeleteUserProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UndeleteUserRequest) (*v1pb.User, error) {
		return f.users.UndeleteUser
	}),
	v1connect.GroupServiceCreateGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateGroupRequest) (*v1pb.Group, error) {
		return f.userGroups.CreateGroup
	}),
	v1connect.GroupServiceUpdateGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateGroupRequest) (*v1pb.Group, error) {
		return f.userGroups.UpdateGroup
	}),
	v1connect.GroupServiceDeleteGroupProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteGroupRequest) (*emptypb.Empty, error) {
		return f.userGroups.DeleteGroup
	}),
	v1connect.RoleServiceCreateRoleProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateRoleRequest) (*v1pb.Role, error) {
		return f.roles.CreateRole
	}),
	v1connect.RoleServiceUpdateRoleProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateRoleRequest) (*v1pb.Role, error) {
		return f.roles.UpdateRole
	}),
	v1connect.RoleServiceDeleteRoleProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteRoleRequest) (*emptypb.Empty, error) {
		return f.roles.DeleteRole
	}),

	v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateIdentityProviderRequest) (*v1pb.IdentityProvider, error) {
		return f.providers.CreateIdentityProvider
	}),
	v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateIdentityProviderRequest) (*v1pb.IdentityProvider, error) {
		return f.providers.UpdateIdentityProvider
	}),
	v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteIdentityProviderRequest) (*emptypb.Empty, error) {
		return f.providers.DeleteIdentityProvider
	}),
	v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.RotateDirectorySyncTokenRequest) (*v1pb.RotateDirectorySyncTokenResponse, error) {
		return f.workspaces.RotateDirectorySyncToken
	}),
	v1connect.WorkspaceServiceUpdateWorkspaceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateWorkspaceRequest) (*v1pb.Workspace, error) {
		return f.workspaces.UpdateWorkspace
	}),

	v1connect.ReviewConfigServiceCreateReviewConfigProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreateReviewConfigRequest) (*v1pb.ReviewConfig, error) {
		return f.reviews.CreateReviewConfig
	}),
	v1connect.ReviewConfigServiceUpdateReviewConfigProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateReviewConfigRequest) (*v1pb.ReviewConfig, error) {
		return f.reviews.UpdateReviewConfig
	}),
	v1connect.ReviewConfigServiceDeleteReviewConfigProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeleteReviewConfigRequest) (*emptypb.Empty, error) {
		return f.reviews.DeleteReviewConfig
	}),
	v1connect.OrgPolicyServiceCreatePolicyProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.CreatePolicyRequest) (*v1pb.Policy, error) {
		return f.policies.CreatePolicy
	}),
	v1connect.OrgPolicyServiceUpdatePolicyProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdatePolicyRequest) (*v1pb.Policy, error) {
		return f.policies.UpdatePolicy
	}),
	v1connect.OrgPolicyServiceDeletePolicyProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.DeletePolicyRequest) (*emptypb.Empty, error) {
		return f.policies.DeletePolicy
	}),
	v1connect.AccessGrantServiceActivateAccessGrantProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.ActivateAccessGrantRequest) (*v1pb.AccessGrant, error) {
		return f.grants.ActivateAccessGrant
	}),
	v1connect.SettingServiceUpdateSettingProcedure: checkSetting,

	v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.UpdateDatabaseCatalogRequest) (*v1pb.DatabaseCatalog, error) {
		return f.catalogs.UpdateDatabaseCatalog
	}),
	v1connect.ProjectServiceSetIamPolicyProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.SetIamPolicyRequest) (*v1pb.IamPolicy, error) {
		return f.projects.SetIamPolicy
	}),
	v1connect.WorkspaceServiceSetIamPolicyProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.SetIamPolicyRequest) (*v1pb.IamPolicy, error) {
		return f.workspaces.SetIamPolicy
	}),
	v1connect.ProjectServiceTestWebhookProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.TestWebhookRequest) (*v1pb.TestWebhookResponse, error) {
		return f.projects.TestWebhook
	}),
	v1connect.IdentityProviderServiceTestIdentityProviderProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.TestIdentityProviderRequest) (*v1pb.TestIdentityProviderResponse, error) {
		return f.providers.TestIdentityProvider
	}),
	v1connect.SettingServiceTestEmailSettingProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.TestEmailSettingRequest) (*v1pb.TestEmailSettingResponse, error) {
		return f.settings.TestEmailSetting
	}),
	v1connect.InstanceServiceImportInstancesProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.ImportInstancesRequest) (*v1pb.ImportInstancesResponse, error) {
		return f.instances.ImportInstances
	}),
	v1connect.InstanceServiceListInstanceDatabaseProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.ListInstanceDatabaseRequest) (*v1pb.ListInstanceDatabaseResponse, error) {
		return f.instances.ListInstanceDatabase
	}),
	v1connect.InstanceServicePrepareSampleProjectInstanceProcedure: checkOf(func(f *mcpForms) func(context.Context, *v1pb.PrepareSampleProjectInstanceRequest) (*v1pb.Instance, error) {
		return f.instances.PrepareSampleProjectInstance
	}),
}

// checkSetting uses the setting's own validate_only.
func checkSetting(ctx context.Context, f *mcpForms, request proto.Message) error {
	update := proto.CloneOf(messageAs[*v1pb.UpdateSettingRequest](request))
	update.ValidateOnly = true
	if _, err := f.settings.UpdateSetting(ctx, update); err != nil {
		return err
	}
	return errChecksPassed
}

// checkSave refuses, before the user is asked, what the save would refuse. A
// save that finds nothing to do is refused too.
func (f *mcpForms) checkSave(ctx context.Context, procedure string, request proto.Message) error {
	check, ok := mcpSaveChecks[procedure]
	if !ok {
		return connect.Errorf(connect.CodeInternal, "%s has no check before its form", procedure)
	}
	ctx = store.WithoutCommit(ctx)
	// The answer covers the save, and the audit log describes it.
	ctx = auth.WithoutMCPConfirmedDecision(ctx)
	ctx = withSetServiceData(ctx, func(*anypb.Any) {})
	_, validateOnly := validateOnlyField(request)
	var limit *store.CapacityError
	switch err := check(ctx, f, withoutValidateOnly(request)); {
	case errors.Is(err, errChecksPassed):
		return nil
	case validateOnly && errors.As(err, &limit):
		// Only a save counts against a limit.
		return nil
	case err != nil:
		return err
	default:
		return connect.NewError(connect.CodeFailedPrecondition, "this is already as the request asks")
	}
}

func validateOnlyField(request proto.Message) (protoreflect.FieldDescriptor, bool) {
	field := request.ProtoReflect().Descriptor().Fields().ByName("validate_only")
	return field, field != nil && request.ProtoReflect().Get(field).Bool()
}

// withoutValidateOnly returns a copy, as a save may edit its request. Clearing
// the field keeps the check from testing a connection.
func withoutValidateOnly(request proto.Message) proto.Message {
	request = proto.Clone(request)
	if field, set := validateOnlyField(request); set {
		request.ProtoReflect().Clear(field)
	}
	return request
}

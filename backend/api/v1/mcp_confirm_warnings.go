package v1

import (
	"context"

	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// mcpWarnings adds to a form what the change does beyond the fields it names.
// Each sentence appears only when it is true of the request, stays in the
// message, and fits one line where it can. docs/design/mcp-wider-read-write.md
// lists them under "What the forms warn about".
var mcpWarnings = map[string]mcpFormOf{
	v1connect.InstanceServiceCreateInstanceProcedure:                   formOf(warnNewInstance),
	v1connect.InstanceServiceUpdateInstanceProcedure:                   formOf(warnInstanceUpdate),
	v1connect.InstanceServiceBatchUpdateInstancesProcedure:             formOf(warnInstanceBatchUpdate),
	v1connect.InstanceServiceDeleteInstanceProcedure:                   formOf(warnInstanceDeletion),
	v1connect.InstanceServiceUndeleteInstanceProcedure:                 formOf(warnRestoredInstance),
	v1connect.InstanceServiceUpdateDataSourceProcedure:                 formOf(warnDataSourceUpdate),
	v1connect.InstanceServiceRemoveDataSourceProcedure:                 formOf(warnRemovedDataSource),
	v1connect.InstanceServiceImportInstancesProcedure:                  formOf(warnImportedInstances),
	v1connect.InstanceServicePrepareSampleProjectInstanceProcedure:     formOf(warnSampleInstance),
	v1connect.ProjectServiceDeleteProjectProcedure:                     formOf(warnProjectDeletion),
	v1connect.ProjectServiceBatchDeleteProjectsProcedure:               formOf(warnProjectBatchDeletion),
	v1connect.ProjectServiceUndeleteProjectProcedure:                   formOf(warnRestoredProject),
	v1connect.DatabaseServiceUpdateDatabaseProcedure:                   formOf(warnDatabaseUpdate),
	v1connect.DatabaseServiceBatchUpdateDatabasesProcedure:             formOf(warnDatabaseBatchUpdate),
	v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure:         formOf(warnDatabaseGroupUpdate),
	v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure:         formOf(warnDatabaseGroupDeletion),
	v1connect.ReviewConfigServiceDeleteReviewConfigProcedure:           formOf(warnReviewConfigDeletion),
	v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure:     formOf(warnCatalog),
	v1connect.ProjectServiceCreateProjectProcedure:                     formOf(warnNewProject),
	v1connect.ProjectServiceUpdateProjectProcedure:                     formOf(warnProjectUpdate),
	v1connect.SettingServiceUpdateSettingProcedure:                     formOf(warnSetting),
	v1connect.SettingServiceTestEmailSettingProcedure:                  formOf(warnTestEmail),
	v1connect.IdentityProviderServiceCreateIdentityProviderProcedure:   formOf(warnNewProvider),
	v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure:   formOf(warnProviderUpdate),
	v1connect.IdentityProviderServiceTestIdentityProviderProcedure:     formOf(warnTestProvider),
	v1connect.ProjectServiceSetIamPolicyProcedure:                      formOf(warnProjectMembers),
	v1connect.WorkspaceServiceSetIamPolicyProcedure:                    formOf(warnWorkspaceMembers),
	v1connect.GroupServiceUpdateGroupProcedure:                         formOf(warnGroupUpdate),
	v1connect.GroupServiceDeleteGroupProcedure:                         formOf(warnGroupDeletion),
	v1connect.RoleServiceUpdateRoleProcedure:                           formOf(warnRoleUpdate),
	v1connect.UserServiceUndeleteUserProcedure:                         formOf(warnRestoredUser),
	v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure:     formOf(warnRestoredServiceAccount),
	v1connect.ServiceAccountServiceCreateServiceAccountProcedure:       formOf(warnNewServiceAccount),
	v1connect.ServiceAccountServiceUpdateServiceAccountProcedure:       formOf(warnServiceAccountUpdate),
	v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure: formOf(warnRestoredWorkloadIdentity),
	v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure:   formOf(warnNewWorkloadIdentity),
	v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure:   formOf(warnWorkloadIdentityUpdate),
	v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure:        formOf(warnDirectorySyncToken),
}

func (b *mcpFormBuilder) warn(ctx context.Context, procedure string, request proto.Message) error {
	if warning, ok := mcpWarnings[procedure]; ok {
		return warning(ctx, b, request)
	}
	return nil
}

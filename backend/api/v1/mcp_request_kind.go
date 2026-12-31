package v1

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	celast "github.com/google/cel-go/common/ast"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

type mcpRow = auth.MCPRow

const mcpAccessPolicyWayOut = "A workspace admin changes it in the Bytebase console, under Settings, MCP"

const (
	mcpRowReadSchemas       = storepb.MCPSetting_Customized_READ_SCHEMAS
	mcpRowRunQueries        = storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES
	mcpRowReadChanges       = storepb.MCPSetting_Customized_READ_CHANGES
	mcpRowReadWorkspace     = storepb.MCPSetting_Customized_READ_WORKSPACE
	mcpRowReadAuditLog      = storepb.MCPSetting_Customized_READ_AUDIT_LOG
	mcpRowReadPolicies      = storepb.MCPSetting_Customized_READ_POLICIES
	mcpRowRunStatements     = storepb.MCPSetting_Customized_RUN_DML_DDL
	mcpRowExport            = storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS
	mcpRowSavedQueries      = storepb.MCPSetting_Customized_MANAGE_SAVED_QUERIES
	mcpRowPropose           = storepb.MCPSetting_Customized_PROPOSE_CHANGES
	mcpRowRollOut           = storepb.MCPSetting_Customized_ROLL_OUT_CHANGES
	mcpRowApprove           = storepb.MCPSetting_Customized_DECIDE_ISSUES
	mcpRowRequestAccess     = storepb.MCPSetting_Customized_REQUEST_ACCESS
	mcpRowDataAccess        = storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS
	mcpRowInstances         = storepb.MCPSetting_Customized_MANAGE_INSTANCES
	mcpRowDatabases         = storepb.MCPSetting_Customized_MANAGE_DATABASES
	mcpRowProjects          = storepb.MCPSetting_Customized_MANAGE_PROJECTS
	mcpRowAccounts          = storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS
	mcpRowWorkspaceSettings = storepb.MCPSetting_Customized_MANAGE_WORKSPACE_SETTINGS
	mcpRowConnectedServices = storepb.MCPSetting_Customized_MANAGE_CONNECTED_SERVICES
	mcpRowUsers             = storepb.MCPSetting_Customized_MANAGE_USERS
	mcpRowCustomRoles       = storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES
	mcpRowSignIn            = storepb.MCPSetting_Customized_MANAGE_SIGN_IN
	mcpRowChangePolicies    = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES
	mcpRowDataPolicies      = storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES
)

// mcpRequestKind is one thing a request does: the row that allows it, and the
// action the user confirms, or no action when it runs without asking.
type mcpRequestKind struct {
	row    mcpRow
	action auth.MCPAction
	// ownForm marks a kind that counts only when a tool's own form or
	// confirmation names the action.
	ownForm bool
}

// mcpRequestKinds is what a request does, as far as the request says.
type mcpRequestKinds struct {
	// all are what the request does.
	all []mcpRequestKind
	// oneOf are kinds of which one is enough, or of which stored data settles
	// one. A confirmation covers at least one, and what reads the stored data
	// checks that it covers the right ones.
	oneOf []mcpRequestKind
	// later are what the handler may still ask under, once it has read stored
	// data. TestMCPHandlersThatAskHoldTheRowOfWhatTheyShow reads them.
	later []mcpRequestKind
	// alwaysAsks is set where the handler asks about every such request, so the
	// gate holds it to what the form shows before the handler answers anything.
	alwaysAsks bool
	// refused is why no confirmation serves the request, and wayOut what to do
	// instead.
	refused, wayOut string
}

func (k mcpRequestKinds) and(other mcpRequestKinds) mcpRequestKinds {
	if k.refused != "" {
		return k
	}
	if other.refused != "" {
		return other
	}
	for _, kind := range other.all {
		if !slices.Contains(k.all, kind) {
			k.all = append(k.all, kind)
		}
	}
	k.oneOf = append(k.oneOf, other.oneOf...)
	k.later = append(k.later, other.later...)
	return k
}

// under drops from oneOf the ownForm kinds whose action ctx does not name.
func (k mcpRequestKinds) under(ctx context.Context) mcpRequestKinds {
	named := auth.MCPFormPreviewActions(ctx)
	if confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx); ok {
		named = append(slices.Clone(named), confirmed.Actions...)
	}
	k.oneOf = slices.DeleteFunc(slices.Clone(k.oneOf), func(kind mcpRequestKind) bool {
		return kind.ownForm && !slices.Contains(named, kind.action)
	})
	return k
}

// actions returns what the user must confirm, without repeats.
func (k mcpRequestKinds) actions() []auth.MCPAction {
	return actionsOf(k.all)
}

func actionsOf(kinds []mcpRequestKind) []auth.MCPAction {
	var actions []auth.MCPAction
	for _, kind := range kinds {
		if kind.action != "" && !slices.Contains(actions, kind.action) {
			actions = append(actions, kind.action)
		}
	}
	return actions
}

func quietKind(row mcpRow) mcpRequestKind { return mcpRequestKind{row: row} }

func asksUnder(action auth.MCPAction) mcpRequestKind {
	return mcpRequestKind{row: action.Row(), action: action}
}

var (
	manageDataAccess     = asksUnder(auth.MCPActionManageDataAccess)
	manageInstances      = asksUnder(auth.MCPActionManageInstances)
	manageDatabases      = asksUnder(auth.MCPActionManageDatabases)
	manageProjects       = asksUnder(auth.MCPActionManageProjects)
	manageAccounts       = asksUnder(auth.MCPActionManageServiceAccounts)
	manageWorkspace      = asksUnder(auth.MCPActionManageWorkspaceSettings)
	manageServices       = asksUnder(auth.MCPActionManageConnectedServices)
	manageUsers          = asksUnder(auth.MCPActionManageUsers)
	manageCustomRoles    = asksUnder(auth.MCPActionManageCustomRoles)
	manageSignIn         = asksUnder(auth.MCPActionManageSignIn)
	manageChangePolicies = asksUnder(auth.MCPActionManageChangePolicies)
	manageDataPolicies   = asksUnder(auth.MCPActionManageDataPolicies)
	decideIssues         = asksUnder(auth.MCPActionDecideIssues)
	rollOutChanges       = asksUnder(auth.MCPActionRollOutChanges)
	runStatements        = asksUnder(auth.MCPActionRunDMLDDL)
	grantWithoutRule     = asksUnder(auth.MCPActionRequestAccess)
)

type mcpKindsOf func(msg any) mcpRequestKinds

func always(kinds ...mcpRequestKind) mcpKindsOf {
	return func(any) mcpRequestKinds { return mcpRequestKinds{all: kinds} }
}

func inRow(row mcpRow) mcpKindsOf { return always(quietKind(row)) }

// settledLater is for a method whose handler decides, from stored data, whether
// the request asks under kinds. The gate serves it, and the handler refuses it
// without a confirmation.
func settledLater(row mcpRow, kinds ...mcpRequestKind) mcpKindsOf {
	return func(any) mcpRequestKinds {
		return mcpRequestKinds{all: []mcpRequestKind{quietKind(row)}, later: kinds}
	}
}

// runTasksKinds is settledLater for a request that always asks.
func runTasksKinds(msg any) mcpRequestKinds {
	kinds := settledLater(mcpRowRollOut, rollOutChanges)(msg)
	kinds.alwaysAsks = true
	return kinds
}

// createIssueKinds tells a role request from another issue.
func createIssueKinds(msg any) mcpRequestKinds {
	r, ok := msg.(interface{ GetIssue() *v1pb.Issue })
	if ok && r.GetIssue().GetType() == v1pb.Issue_ROLE_GRANT {
		return settledLater(mcpRowRequestAccess, grantWithoutRule)(msg)
	}
	return inRow(mcpRowPropose)(msg)
}

// updateIssueKinds is createIssueKinds for an update that may create the issue.
// The handler checks the row for editing one that is stored.
func updateIssueKinds(msg any) mcpRequestKinds {
	if r, ok := msg.(*v1pb.UpdateIssueRequest); ok && r.GetAllowMissing() {
		return createIssueKinds(msg)
	}
	return inRow(mcpRowPropose)(msg)
}

// oneOfKinds is for a method that any one of kinds allows, or that uses the one
// stored data settles.
func oneOfKinds(kinds ...mcpRequestKind) mcpKindsOf {
	return func(any) mcpRequestKinds { return mcpRequestKinds{oneOf: kinds} }
}

// readsSavedQueries shows a saved query's SQL and runs nothing, so managing saved
// queries is enough.
var readsSavedQueries = oneOfKinds(quietKind(mcpRowRunQueries), quietKind(mcpRowSavedQueries))

// byMask asks under kind unless the mask names only quiet fields. An empty mask
// and a field added later ask.
func byMask(kind mcpRequestKind, quiet ...string) mcpKindsOf {
	return func(msg any) mcpRequestKinds {
		m, ok := msg.(interface{ GetUpdateMask() *fieldmaskpb.FieldMask })
		if !ok {
			return mcpRequestKinds{all: []mcpRequestKind{kind}}
		}
		return maskedKinds(m.GetUpdateMask().GetPaths(), kind, func(path string) mcpRequestKind {
			if slices.Contains(quiet, path) {
				return quietKind(kind.row)
			}
			return kind
		})
	}
}

func maskedKinds(paths []string, unnamed mcpRequestKind, of func(path string) mcpRequestKind) mcpRequestKinds {
	if len(paths) == 0 {
		return mcpRequestKinds{all: []mcpRequestKind{unnamed}}
	}
	var kinds mcpRequestKinds
	for _, path := range paths {
		kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{of(path)}})
	}
	return kinds
}

func refusedKind(reason, wayOut string) mcpRequestKinds {
	return mcpRequestKinds{refused: reason, wayOut: wayOut}
}

var quietInstanceFields = []string{"title", "external_link", "sync_interval", "labels"}

// mcpRequestKindTable says what a request to each method MCP serves does. The
// gate refuses a method with no entry, and TestMCPRequestKindTable holds it to
// the proto annotations.
var mcpRequestKindTable = map[string]mcpKindsOf{
	v1connect.DatabaseServiceGetDatabaseMetadataProcedure:       inRow(mcpRowReadSchemas),
	v1connect.DatabaseServiceGetDatabaseSchemaProcedure:         inRow(mcpRowReadSchemas),
	v1connect.DatabaseServiceGetDatabaseSDLSchemaProcedure:      inRow(mcpRowReadSchemas),
	v1connect.DatabaseServiceGetSchemaStringProcedure:           inRow(mcpRowReadSchemas),
	v1connect.SQLServiceQueryProcedure:                          settledLater(mcpRowRunQueries, runStatements),
	v1connect.QueryHistoryServiceSearchQueryHistoriesProcedure:  inRow(mcpRowRunQueries),
	v1connect.QueryHistoryServiceGetQueryHistoryProcedure:       inRow(mcpRowRunQueries),
	v1connect.SQLServiceSearchQueryHistoriesProcedure:           inRow(mcpRowRunQueries),
	v1connect.SQLServiceGetQueryHistoryProcedure:                inRow(mcpRowRunQueries),
	v1connect.SavedQueryServiceGetSavedQueryProcedure:           readsSavedQueries,
	v1connect.SavedQueryServiceSearchSavedQueriesProcedure:      readsSavedQueries,
	v1connect.SavedQueryServiceSearchSavedQueryFoldersProcedure: readsSavedQueries,
	v1connect.SavedQueryServiceGetSavedQueryPolicyProcedure:     readsSavedQueries,

	v1connect.IssueServiceGetIssueProcedure:                   inRow(mcpRowReadChanges),
	v1connect.IssueServiceListIssuesProcedure:                 inRow(mcpRowReadChanges),
	v1connect.IssueServiceSearchIssuesProcedure:               inRow(mcpRowReadChanges),
	v1connect.IssueServiceListIssueCommentsProcedure:          inRow(mcpRowReadChanges),
	v1connect.IssueServiceGetIssueCommentProcedure:            inRow(mcpRowReadChanges),
	v1connect.IssueServiceGetReviewRunProcedure:               inRow(mcpRowReadChanges),
	v1connect.PlanServiceGetPlanProcedure:                     inRow(mcpRowReadChanges),
	v1connect.PlanServiceListPlansProcedure:                   inRow(mcpRowReadChanges),
	v1connect.PlanServiceGetPlanCheckRunProcedure:             inRow(mcpRowReadChanges),
	v1connect.RolloutServiceGetRolloutProcedure:               inRow(mcpRowReadChanges),
	v1connect.RolloutServiceListRolloutsProcedure:             inRow(mcpRowReadChanges),
	v1connect.RolloutServiceListTaskRunsProcedure:             inRow(mcpRowReadChanges),
	v1connect.RolloutServiceGetTaskRunProcedure:               inRow(mcpRowReadChanges),
	v1connect.RolloutServiceGetTaskRunLogProcedure:            inRow(mcpRowReadChanges),
	v1connect.RolloutServiceGetTaskRunSessionProcedure:        inRow(mcpRowReadChanges),
	v1connect.RolloutServicePreviewTaskRunRollbackProcedure:   inRow(mcpRowReadChanges),
	v1connect.ReleaseServiceGetReleaseProcedure:               inRow(mcpRowReadChanges),
	v1connect.ReleaseServiceListReleasesProcedure:             inRow(mcpRowReadChanges),
	v1connect.ReleaseServiceListReleaseCategoriesProcedure:    inRow(mcpRowReadChanges),
	v1connect.ChangelogServiceListChangelogsProcedure:         changelogKinds,
	v1connect.ChangelogServiceGetChangelogProcedure:           changelogKinds,
	v1connect.RevisionServiceListRevisionsProcedure:           inRow(mcpRowReadChanges),
	v1connect.RevisionServiceGetRevisionProcedure:             inRow(mcpRowReadChanges),
	v1connect.SheetServiceGetSheetProcedure:                   inRow(mcpRowReadChanges),
	v1connect.AccessGrantServiceGetAccessGrantProcedure:       inRow(mcpRowReadChanges),
	v1connect.AccessGrantServiceListAccessGrantsProcedure:     inRow(mcpRowReadChanges),
	v1connect.AccessGrantServiceSearchMyAccessGrantsProcedure: inRow(mcpRowReadChanges),

	v1connect.InstanceRoleServiceListInstanceRolesProcedure:   inRow(mcpRowReadWorkspace),
	v1connect.ProjectServiceGetProjectProcedure:               inRow(mcpRowReadWorkspace),
	v1connect.ProjectServiceBatchGetProjectsProcedure:         inRow(mcpRowReadWorkspace),
	v1connect.ProjectServiceListProjectsProcedure:             inRow(mcpRowReadWorkspace),
	v1connect.ProjectServiceSearchProjectsProcedure:           inRow(mcpRowReadWorkspace),
	v1connect.InstanceServiceGetInstanceProcedure:             inRow(mcpRowReadWorkspace),
	v1connect.InstanceServiceListInstancesProcedure:           inRow(mcpRowReadWorkspace),
	v1connect.DatabaseServiceGetDatabaseProcedure:             inRow(mcpRowReadWorkspace),
	v1connect.DatabaseServiceBatchGetDatabasesProcedure:       inRow(mcpRowReadWorkspace),
	v1connect.DatabaseServiceListDatabasesProcedure:           listDatabasesKinds,
	v1connect.DatabaseServiceSearchDatabasesProcedure:         listDatabasesKinds,
	v1connect.DatabaseGroupServiceListDatabaseGroupsProcedure: inRow(mcpRowReadWorkspace),
	v1connect.DatabaseGroupServiceGetDatabaseGroupProcedure:   inRow(mcpRowReadWorkspace),
	v1connect.ActuatorServiceGetActuatorInfoProcedure:         inRow(mcpRowReadWorkspace),
	v1connect.AuthServiceGetAuthenticationInfoProcedure:       inRow(mcpRowReadWorkspace),
	v1connect.UserServiceGetCurrentUserProcedure:              inRow(mcpRowReadWorkspace),
	v1connect.WorkspaceServiceGetWorkspaceProcedure:           inRow(mcpRowReadWorkspace),
	v1connect.WorkspaceServiceListWorkspacesProcedure:         inRow(mcpRowReadWorkspace),
	v1connect.SubscriptionServiceGetSubscriptionProcedure:     inRow(mcpRowReadWorkspace),

	v1connect.AuditLogServiceSearchAuditLogsProcedure: inRow(mcpRowReadAuditLog),
	v1connect.AuditLogServiceExportAuditLogsProcedure: inRow(mcpRowReadAuditLog),
	// Other people's queries, as the audit log shows them.
	v1connect.QueryHistoryServiceListQueryHistoriesProcedure: inRow(mcpRowReadAuditLog),
	v1connect.SQLServiceListQueryHistoriesProcedure:          inRow(mcpRowReadAuditLog),

	v1connect.ProjectServiceGetIamPolicyProcedure:                    inRow(mcpRowReadPolicies),
	v1connect.WorkspaceServiceGetIamPolicyProcedure:                  inRow(mcpRowReadPolicies),
	v1connect.GroupServiceGetGroupProcedure:                          inRow(mcpRowReadPolicies),
	v1connect.GroupServiceBatchGetGroupsProcedure:                    inRow(mcpRowReadPolicies),
	v1connect.GroupServiceListGroupsProcedure:                        inRow(mcpRowReadPolicies),
	v1connect.GroupServiceSearchGroupsProcedure:                      inRow(mcpRowReadPolicies),
	v1connect.RoleServiceListRolesProcedure:                          inRow(mcpRowReadPolicies),
	v1connect.RoleServiceGetRoleProcedure:                            inRow(mcpRowReadPolicies),
	v1connect.OrgPolicyServiceGetPolicyProcedure:                     inRow(mcpRowReadPolicies),
	v1connect.OrgPolicyServiceListPoliciesProcedure:                  inRow(mcpRowReadPolicies),
	v1connect.SettingServiceGetSettingProcedure:                      inRow(mcpRowReadPolicies),
	v1connect.SettingServiceListSettingsProcedure:                    inRow(mcpRowReadPolicies),
	v1connect.ReviewConfigServiceListReviewConfigsProcedure:          inRow(mcpRowReadPolicies),
	v1connect.ReviewConfigServiceGetReviewConfigProcedure:            inRow(mcpRowReadPolicies),
	v1connect.DatabaseCatalogServiceGetDatabaseCatalogProcedure:      inRow(mcpRowReadPolicies),
	v1connect.CelServiceBatchParseProcedure:                          inRow(mcpRowReadPolicies),
	v1connect.CelServiceBatchDeparseProcedure:                        inRow(mcpRowReadPolicies),
	v1connect.UserServiceGetUserProcedure:                            inRow(mcpRowReadPolicies),
	v1connect.UserServiceBatchGetUsersProcedure:                      inRow(mcpRowReadPolicies),
	v1connect.UserServiceListUsersProcedure:                          inRow(mcpRowReadPolicies),
	v1connect.ServiceAccountServiceGetServiceAccountProcedure:        inRow(mcpRowReadPolicies),
	v1connect.ServiceAccountServiceListServiceAccountsProcedure:      inRow(mcpRowReadPolicies),
	v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure:    inRow(mcpRowReadPolicies),
	v1connect.WorkloadIdentityServiceListWorkloadIdentitiesProcedure: inRow(mcpRowReadPolicies),
	v1connect.IdentityProviderServiceGetIdentityProviderProcedure:    inRow(mcpRowReadPolicies),
	v1connect.IdentityProviderServiceListIdentityProvidersProcedure:  inRow(mcpRowReadPolicies),

	v1connect.SQLServiceExportProcedure: always(quietKind(mcpRowExport), quietKind(mcpRowRunQueries)),

	v1connect.SavedQueryServiceCreateSavedQueryProcedure:     inRow(mcpRowSavedQueries),
	v1connect.SavedQueryServiceUpdateSavedQueryProcedure:     inRow(mcpRowSavedQueries),
	v1connect.SavedQueryServiceUpdateSavedQueryStarProcedure: inRow(mcpRowSavedQueries),
	v1connect.SavedQueryServiceMoveMySavedQueriesProcedure:   inRow(mcpRowSavedQueries),
	v1connect.SavedQueryServiceDeleteSavedQueryProcedure:     inRow(mcpRowSavedQueries),
	v1connect.SavedQueryServiceSetSavedQueryPolicyProcedure:  inRow(mcpRowSavedQueries),

	v1connect.SheetServiceCreateSheetProcedure:             inRow(mcpRowPropose),
	v1connect.SheetServiceBatchCreateSheetsProcedure:       inRow(mcpRowPropose),
	v1connect.PlanServiceCreatePlanProcedure:               inRow(mcpRowPropose),
	v1connect.PlanServiceUpdatePlanProcedure:               inRow(mcpRowPropose),
	v1connect.PlanServiceRunPlanChecksProcedure:            inRow(mcpRowPropose),
	v1connect.PlanServiceCancelPlanCheckRunProcedure:       inRow(mcpRowPropose),
	v1connect.IssueServiceCreateIssueProcedure:             createIssueKinds,
	v1connect.IssueServiceUpdateIssueProcedure:             updateIssueKinds,
	v1connect.IssueServiceCreateIssueCommentProcedure:      createIssueCommentKinds,
	v1connect.IssueServiceUpdateIssueCommentProcedure:      updateIssueCommentKinds,
	v1connect.IssueServiceBatchUpdateIssuesStatusProcedure: inRow(mcpRowPropose),
	v1connect.IssueServiceRequestIssueProcedure:            oneOfKinds(quietKind(mcpRowPropose), quietKind(mcpRowRequestAccess)),
	v1connect.IssueServiceRunReviewProcedure:               inRow(mcpRowPropose),
	v1connect.IssueServiceRetryIssueApprovalProcedure:      oneOfKinds(quietKind(mcpRowPropose), quietKind(mcpRowRequestAccess)),
	v1connect.ReleaseServiceCreateReleaseProcedure:         inRow(mcpRowPropose),
	v1connect.ReleaseServiceUpdateReleaseProcedure:         inRow(mcpRowPropose),
	v1connect.ReleaseServiceDeleteReleaseProcedure:         inRow(mcpRowPropose),
	v1connect.ReleaseServiceUndeleteReleaseProcedure:       inRow(mcpRowPropose),
	v1connect.ReleaseServiceCheckReleaseProcedure:          checkReleaseKinds,
	// A new revision is checked against the versions recorded so far.
	v1connect.RevisionServiceBatchCreateRevisionsProcedure: always(quietKind(mcpRowPropose), quietKind(mcpRowReadChanges)),
	v1connect.RevisionServiceDeleteRevisionProcedure:       inRow(mcpRowPropose),
	v1connect.DatabaseServiceDiffSchemaProcedure:           diffSchemaKinds,
	v1connect.DatabaseServiceDiffMetadataProcedure:         always(quietKind(mcpRowPropose), quietKind(mcpRowReadSchemas)),
	v1connect.RolloutServiceCreateRolloutProcedure:         settledLater(mcpRowRollOut, rollOutChanges),
	v1connect.RolloutServiceBatchRunTasksProcedure:         runTasksKinds,
	v1connect.RolloutServiceBatchSkipTasksProcedure:        inRow(mcpRowRollOut),
	v1connect.RolloutServiceBatchCancelTaskRunsProcedure:   inRow(mcpRowRollOut),

	v1connect.IssueServiceApproveIssueProcedure: always(decideIssues),
	v1connect.IssueServiceRejectIssueProcedure:  always(decideIssues),

	v1connect.AccessGrantServiceCreateAccessGrantProcedure:   settledLater(mcpRowRequestAccess, grantWithoutRule),
	v1connect.AccessGrantServiceRevokeAccessGrantProcedure:   inRow(mcpRowDataAccess),
	v1connect.AccessGrantServiceActivateAccessGrantProcedure: always(manageDataAccess),

	v1connect.InstanceServiceSyncInstanceProcedure:                 inRow(mcpRowInstances),
	v1connect.InstanceServiceBatchSyncInstancesProcedure:           inRow(mcpRowInstances),
	v1connect.InstanceServiceCreateInstanceProcedure:               always(manageInstances),
	v1connect.InstanceServiceUpdateInstanceProcedure:               byMask(manageInstances, quietInstanceFields...),
	v1connect.InstanceServiceBatchUpdateInstancesProcedure:         batchUpdateInstancesKinds,
	v1connect.InstanceServiceDeleteInstanceProcedure:               always(manageInstances),
	v1connect.InstanceServiceUndeleteInstanceProcedure:             always(manageInstances),
	v1connect.InstanceServiceAddDataSourceProcedure:                always(manageInstances),
	v1connect.InstanceServiceUpdateDataSourceProcedure:             always(manageInstances),
	v1connect.InstanceServiceRemoveDataSourceProcedure:             always(manageInstances),
	v1connect.InstanceServiceListInstanceDatabaseProcedure:         listInstanceDatabaseKinds,
	v1connect.InstanceServiceDiscoverNeonBranchesProcedure:         inRow(mcpRowInstances),
	v1connect.InstanceServiceImportInstancesProcedure:              always(manageInstances),
	v1connect.InstanceServicePrepareSampleProjectInstanceProcedure: always(manageInstances),

	v1connect.DatabaseServiceSyncDatabaseProcedure:             inRow(mcpRowDatabases),
	v1connect.DatabaseServiceBatchSyncDatabasesProcedure:       inRow(mcpRowDatabases),
	v1connect.DatabaseServiceUpdateDatabaseProcedure:           always(manageDatabases),
	v1connect.DatabaseServiceBatchUpdateDatabasesProcedure:     always(manageDatabases),
	v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure: always(manageDatabases),
	v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure: always(manageDatabases),
	v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure: always(manageDatabases),

	v1connect.ProjectServiceCreateProjectProcedure:       createProjectKinds,
	v1connect.ProjectServiceUpdateProjectProcedure:       updateProjectKinds,
	v1connect.ProjectServiceDeleteProjectProcedure:       always(manageProjects),
	v1connect.ProjectServiceBatchDeleteProjectsProcedure: always(manageProjects),
	v1connect.ProjectServiceUndeleteProjectProcedure:     always(manageProjects),
	v1connect.ProjectServiceAddWebhookProcedure:          always(manageProjects),
	v1connect.ProjectServiceUpdateWebhookProcedure:       byMask(manageProjects, "title"),
	v1connect.ProjectServiceRemoveWebhookProcedure:       always(manageProjects),
	v1connect.ProjectServiceTestWebhookProcedure:         always(manageProjects),
	// The first is a change of members, the second the role a new CI identity is
	// created with.
	v1connect.ProjectServiceSetIamPolicyProcedure: oneOfKinds(manageUsers,
		mcpRequestKind{row: mcpRowAccounts, action: auth.MCPActionManageServiceAccounts, ownForm: true}),

	v1connect.ServiceAccountServiceCreateServiceAccountProcedure:       always(manageAccounts),
	v1connect.ServiceAccountServiceUpdateServiceAccountProcedure:       byMask(manageAccounts, "title"),
	v1connect.ServiceAccountServiceDeleteServiceAccountProcedure:       always(manageAccounts),
	v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure:     always(manageAccounts),
	v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure:   always(manageAccounts),
	v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure:   byMask(manageAccounts, "title"),
	v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure:   always(manageAccounts),
	v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure: always(manageAccounts),

	v1connect.UserServiceDeleteUserProcedure:        always(manageUsers),
	v1connect.UserServiceUndeleteUserProcedure:      always(manageUsers),
	v1connect.GroupServiceCreateGroupProcedure:      always(manageUsers),
	v1connect.GroupServiceUpdateGroupProcedure:      always(manageUsers),
	v1connect.GroupServiceDeleteGroupProcedure:      always(manageUsers),
	v1connect.WorkspaceServiceSetIamPolicyProcedure: always(manageUsers),

	v1connect.RoleServiceCreateRoleProcedure: always(manageCustomRoles),
	v1connect.RoleServiceUpdateRoleProcedure: always(manageCustomRoles),
	v1connect.RoleServiceDeleteRoleProcedure: always(manageCustomRoles),

	v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: always(manageSignIn),
	v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: always(manageSignIn),
	v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure: always(manageSignIn),
	v1connect.IdentityProviderServiceTestIdentityProviderProcedure:   testIdentityProviderKinds,
	v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure:      always(manageSignIn),

	v1connect.WorkspaceServiceUpdateWorkspaceProcedure: byMask(manageWorkspace, "title", "logo"),
	v1connect.SettingServiceTestEmailSettingProcedure:  always(manageServices),
	v1connect.SettingServiceUpdateSettingProcedure:     updateSettingKinds,

	v1connect.ReviewConfigServiceCreateReviewConfigProcedure:       always(manageChangePolicies),
	v1connect.ReviewConfigServiceUpdateReviewConfigProcedure:       always(manageChangePolicies),
	v1connect.ReviewConfigServiceDeleteReviewConfigProcedure:       always(manageChangePolicies),
	v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure: always(manageDataPolicies),
	v1connect.OrgPolicyServiceCreatePolicyProcedure:                createPolicyKinds,
	v1connect.OrgPolicyServiceUpdatePolicyProcedure:                updatePolicyKinds,
	v1connect.OrgPolicyServiceDeletePolicyProcedure:                deletePolicyKinds,
}

// listDatabasesKinds adds the schemas row to a filter by table, whose matches
// tell which tables a database has. The handler refuses a filter it cannot parse.
func listDatabasesKinds(msg any) mcpRequestKinds {
	kinds := inRow(mcpRowReadWorkspace)(msg)
	r, ok := msg.(interface{ GetFilter() string })
	if !ok || r.GetFilter() == "" {
		return kinds
	}
	filter, err := common.ParseCELFilter(r.GetFilter())
	if err != nil {
		return kinds
	}
	byTable := false
	celast.PostOrderVisit(filter.NativeRep().Expr(), celast.NewExprVisitor(func(expr celast.Expr) {
		byTable = byTable || expr.Kind() == celast.IdentKind && expr.AsIdent() == "table"
	}))
	if byTable {
		return kinds.and(inRow(mcpRowReadSchemas)(msg))
	}
	return kinds
}

// changelogKinds adds the schemas row to a read that returns the schema.
func changelogKinds(msg any) mcpRequestKinds {
	kinds := inRow(mcpRowReadChanges)(msg)
	if r, ok := msg.(interface{ GetView() v1pb.ChangelogView }); ok && r.GetView() == v1pb.ChangelogView_CHANGELOG_VIEW_FULL {
		return kinds.and(inRow(mcpRowReadSchemas)(msg))
	}
	return kinds
}

// checkReleaseKinds has the rows of what the check returns: the schema and the
// revisions. A versioned release's SQL also runs through the database's EXPLAIN.
func checkReleaseKinds(msg any) mcpRequestKinds {
	kinds := always(quietKind(mcpRowPropose), quietKind(mcpRowReadSchemas), quietKind(mcpRowReadChanges))(msg)
	if r, ok := msg.(*v1pb.CheckReleaseRequest); ok && r.GetRelease().GetType() == v1pb.Release_DECLARATIVE {
		return kinds
	}
	return kinds.and(inRow(mcpRowRunQueries)(msg))
}

// diffSchemaKinds adds the changelogs' row to a diff that shows a changelog's
// schema.
func diffSchemaKinds(msg any) mcpRequestKinds {
	kinds := always(quietKind(mcpRowPropose), quietKind(mcpRowReadSchemas))(msg)
	if r, ok := msg.(*v1pb.DiffSchemaRequest); ok && (r.GetChangelog() != "" || strings.Contains(r.GetName(), "/"+common.ChangelogPrefix)) {
		return kinds.and(inRow(mcpRowReadChanges)(msg))
	}
	return kinds
}

// createIssueCommentKinds adds the row of plans and issues to a comment that is
// checked against a stored statement or thread.
func createIssueCommentKinds(msg any) mcpRequestKinds {
	kinds := inRow(mcpRowPropose)(msg)
	comment := messageAs[*v1pb.CreateIssueCommentRequest](msg).GetIssueComment()
	if comment.GetStatementAnchor() != nil || comment.GetRoot() != "" {
		return kinds.and(inRow(mcpRowReadChanges)(msg))
	}
	return kinds
}

func updateIssueCommentKinds(msg any) mcpRequestKinds {
	kinds := inRow(mcpRowPropose)(msg)
	request := messageAs[*v1pb.UpdateIssueCommentRequest](msg)
	if request.GetAllowMissing() {
		kinds = kinds.and(createIssueCommentKinds(&v1pb.CreateIssueCommentRequest{IssueComment: request.GetIssueComment()}))
	}
	if slices.Contains(request.GetUpdateMask().GetPaths(), "thread_state") {
		kinds = kinds.and(inRow(mcpRowReadChanges)(msg))
	}
	return kinds
}

func batchUpdateInstancesKinds(msg any) mcpRequestKinds {
	request, ok := msg.(*v1pb.BatchUpdateInstancesRequest)
	if !ok || len(request.GetRequests()) == 0 {
		return mcpRequestKinds{all: []mcpRequestKind{manageInstances}}
	}
	var kinds mcpRequestKinds
	for _, item := range request.GetRequests() {
		kinds = kinds.and(byMask(manageInstances, quietInstanceFields...)(item))
	}
	return kinds
}

func listInstanceDatabaseKinds(msg any) mcpRequestKinds {
	if request, ok := msg.(*v1pb.ListInstanceDatabaseRequest); ok && request.Instance == nil {
		return mcpRequestKinds{all: []mcpRequestKind{quietKind(mcpRowInstances)}}
	}
	return mcpRequestKinds{all: []mcpRequestKind{manageInstances}}
}

// projectFieldKind is the kind of changing one project field.
func projectFieldKind(path string) mcpRequestKind {
	switch path {
	case "title", "labels", "issue_labels", "execution_retry_policy", "parallel_tasks_per_rollout":
		return quietKind(mcpRowProjects)
	case "allow_just_in_time_access":
		return manageDataPolicies
	default:
		return manageProjects
	}
}

func updateProjectKinds(msg any) mcpRequestKinds {
	request, ok := msg.(*v1pb.UpdateProjectRequest)
	if !ok {
		return mcpRequestKinds{all: []mcpRequestKind{manageProjects}}
	}
	return maskedKinds(request.GetUpdateMask().GetPaths(), manageProjects, projectFieldKind)
}

// updateSettingKinds judges a setting by its name, and the workspace profile
// and the approval rules by what the request changes in them.
func updateSettingKinds(msg any) mcpRequestKinds {
	request, ok := msg.(*v1pb.UpdateSettingRequest)
	if !ok {
		return refusedKind("its request could not be read as a setting", mcpConsoleWayOut)
	}
	name, err := common.GetSettingName(request.GetSetting().GetName())
	if err != nil {
		return refusedKind("the request names no setting", mcpConsoleWayOut)
	}
	switch v1pb.Setting_SettingName(v1pb.Setting_SettingName_value[name]) {
	case v1pb.Setting_WORKSPACE_APPROVAL:
		return mcpRequestKinds{oneOf: []mcpRequestKind{manageChangePolicies, manageDataPolicies}}
	case v1pb.Setting_ENVIRONMENT:
		return mcpRequestKinds{all: []mcpRequestKind{manageChangePolicies}}
	case v1pb.Setting_SEMANTIC_TYPES, v1pb.Setting_DATA_CLASSIFICATION:
		return mcpRequestKinds{all: []mcpRequestKind{manageDataPolicies}}
	case v1pb.Setting_AI, v1pb.Setting_APP_IM, v1pb.Setting_EMAIL, v1pb.Setting_EXPORT:
		return mcpRequestKinds{all: []mcpRequestKind{manageServices}}
	case v1pb.Setting_WORKSPACE_PROFILE:
		paths := request.GetUpdateMask().GetPaths()
		if len(paths) == 0 {
			return mcpRequestKinds{all: []mcpRequestKind{manageWorkspace, manageSignIn, manageDataPolicies}}
		}
		return maskedKinds(paths, manageWorkspace, workspaceProfileFieldKind)
	case v1pb.Setting_MCP:
		return refusedKind("the MCP access policy is not changed over MCP", mcpAccessPolicyWayOut)
	default:
		return refusedKind("MCP does not know the setting it names", mcpConsoleWayOut)
	}
}

func workspaceProfileFieldKind(path string) mcpRequestKind {
	switch strings.TrimPrefix(path, "value.workspace_profile.") {
	case "sql_result_size", "query_timeout", "maximum_request_expiration", "maximum_role_expiration", "watermark":
		return manageDataPolicies
	case "disallow_signup", "require_mfa", "disallow_password_signin", "allow_email_code_signin", "password_restriction",
		"domains", "enforce_identity_domain", "refresh_token_duration", "inactive_session_timeout":
		return manageSignIn
	default:
		return manageWorkspace
	}
}

func policyKinds(policyType v1pb.PolicyType) mcpRequestKinds {
	switch policyType {
	case v1pb.PolicyType_TAG, v1pb.PolicyType_REVIEW_RULE, v1pb.PolicyType_REVIEW_AI, v1pb.PolicyType_ROLLOUT_POLICY:
		return mcpRequestKinds{all: []mcpRequestKind{manageChangePolicies}}
	case v1pb.PolicyType_MASKING_RULE, v1pb.PolicyType_DATA_QUERY:
		return mcpRequestKinds{all: []mcpRequestKind{manageDataPolicies}}
	case v1pb.PolicyType_MASKING_EXEMPTION:
		return mcpRequestKinds{all: []mcpRequestKind{manageDataAccess}}
	default:
		return refusedKind("the request names no policy type MCP knows", mcpConsoleWayOut)
	}
}

// messageAs is msg as T, or no message when it is another type.
func messageAs[T any](msg any) T {
	typed, ok := msg.(T)
	if !ok {
		var none T
		return none
	}
	return typed
}

func createPolicyKinds(msg any) mcpRequestKinds {
	request := messageAs[*v1pb.CreatePolicyRequest](msg)
	return policyKinds(request.GetPolicy().GetType())
}

func updatePolicyKinds(msg any) mcpRequestKinds {
	request := messageAs[*v1pb.UpdatePolicyRequest](msg)
	named := auth.PolicyTypeInName(request.GetPolicy().GetName())
	if body := request.GetPolicy().GetType(); body != v1pb.PolicyType_POLICY_TYPE_UNSPECIFIED && body != named {
		return refusedKind("its policy name and its policy type name two types", "Send the type that the policy's name ends in")
	}
	return policyKinds(named)
}

func deletePolicyKinds(msg any) mcpRequestKinds {
	request := messageAs[*v1pb.DeletePolicyRequest](msg)
	return policyKinds(auth.PolicyTypeInName(request.GetName()))
}

// consoleProjectSettings are on for a project the console creates and off in the
// API. administer_workspace and call_api turn on each one a request leaves out.
var consoleProjectSettings = []string{
	"enforce_issue_title", "enforce_sql_review", "require_issue_approval", "require_plan_check_no_error", "allow_request_role",
}

// projectSettingsOff returns the consoleProjectSettings that project has off.
func projectSettingsOff(project *v1pb.Project) []protoreflect.FieldDescriptor {
	var off []protoreflect.FieldDescriptor
	reflected := project.ProtoReflect()
	for _, name := range consoleProjectSettings {
		if field := reflected.Descriptor().Fields().ByName(protoreflect.Name(name)); !reflected.Get(field).Bool() {
			off = append(off, field)
		}
	}
	return off
}

// createProjectKinds asks when the new project differs from one the console
// makes.
func createProjectKinds(msg any) mcpRequestKinds {
	request := messageAs[*v1pb.CreateProjectRequest](msg)
	project := request.GetProject()
	kinds := mcpRequestKinds{all: []mcpRequestKind{quietKind(mcpRowProjects)}}
	if len(projectSettingsOff(project)) > 0 {
		kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{manageProjects}})
	}
	if project == nil {
		return kinds
	}
	project.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if name := string(field.Name()); name != "name" && !slices.Contains(consoleProjectSettings, name) {
			kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{projectFieldKind(name)}})
		}
		return true
	})
	return kinds
}

// testIdentityProviderKinds serves the connection test of an LDAP provider. The
// others need a person's sign-in, and so does an LDAP login test.
func testIdentityProviderKinds(msg any) mcpRequestKinds {
	request, ok := msg.(*v1pb.TestIdentityProviderRequest)
	if !ok || request.GetOauth2Context().GetCode() != "" || request.GetOidcContext().GetCode() != "" ||
		request.GetLdapContext().GetUsername() != "" || request.GetLdapContext().GetPassword() != "" {
		return refusedKind("it carries a person's sign-in", "Test the provider's sign-in in the Bytebase console, or test only an LDAP provider's connection by leaving the sign-in out")
	}
	return mcpRequestKinds{all: []mcpRequestKind{manageSignIn}}
}

// refuseByRequestRow refuses a request that uses a row this connection may not,
// before anything asks the user. When stored data settles which row a request
// uses, one of them is enough here and what reads the data checks the right one.
func refuseByRequestRow(ctx context.Context, procedure string, msg any) error {
	kindsOf, ok := mcpRequestKindTable[procedure]
	if !ok {
		return nil
	}
	kinds := kindsOf(msg).under(ctx)
	if kinds.refused != "" {
		return nil
	}
	if err := refuseMCPRows(ctx, procedure, rowsOf(kinds.all)...); err != nil {
		return err
	}
	if len(kinds.oneOf) > 0 {
		if err := refuseMCP(ctx, func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal {
			return auth.RefuseMCPRowChoice(settings, scope, procedure, rowsOf(kinds.oneOf)...)
		}); err != nil {
			return err
		}
	}
	if len(kinds.actions())+len(actionsOf(kinds.oneOf)) == 0 && !kinds.alwaysAsks {
		return nil
	}
	return refuseMCPConfirmation(ctx, procedure, msg)
}

// refuseMCPConfirmation refuses a request that asks where the session may not
// read what its form shows. It holds the question and the confirmed write alike,
// since the policy can change while the form is open.
func refuseMCPConfirmation(ctx context.Context, procedure string, msg any) error {
	step, _ := auth.MCPConfirmingStep(procedure, msg)
	return refuseMCP(ctx, func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal {
		return auth.RefuseMCPStep(settings, scope, procedure, step)
	})
}

// refuseMCPRows returns the denial for the first row this connection may not
// use, under the settings the gate resolved for the request. It marks the denial
// for the audit stream, since the gate does not see one made after it.
func refuseMCPRows(ctx context.Context, procedure string, rows ...mcpRow) error {
	return refuseMCP(ctx, func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal {
		return auth.RefuseMCPRows(settings, scope, procedure, rows...)
	})
}

func refuseMCP(ctx context.Context, refuse func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal) error {
	settings, ok := mcpSettingsFromContext(ctx)
	if !ok {
		return errMCPSettingsMissing()
	}
	if refusal := refuse(settings, mcpGrantScope(ctx)); refusal != nil {
		common.SetPermissionDenied(ctx)
		return connect.NewError(connect.CodePermissionDenied, refusal.Reason)
	}
	return nil
}

// mcpRowAllowed reports whether the session may use row, and refuses nothing.
func mcpRowAllowed(ctx context.Context, row mcpRow) bool {
	settings, ok := mcpSettingsFromContext(ctx)
	return ok && slices.Contains(auth.MCPAllowedRows(settings, mcpGrantScope(ctx)), row)
}

// changeContentsError reports an error worked out from what a stored plan or
// request for access holds, such as its SQL or its targets. A session that may
// not read those is not told what it says.
func changeContentsError(ctx context.Context, code connect.Code, what string, err error) error {
	if _, overMCP := mcpSettingsFromContext(ctx); overMCP && !mcpRowAllowed(ctx, mcpRowReadChanges) {
		return connect.Errorf(code, "%s. The reason is left out, since it can quote what is stored. Reading that uses %q, which this workspace's MCP access policy does not allow", what, auth.MCPRowLabel(mcpRowReadChanges)).WithCause(err)
	}
	return connect.Errorf(code, "%s: %v", what, err).WithCause(err)
}

// retryApprovalError is approvalRulesError for a stored issue, where any other
// cause is about what the issue holds.
func retryApprovalError(ctx context.Context, err error) error {
	const what = "approval finding still failing"
	if broken := (*review.RuleError)(nil); errors.As(err, &broken) {
		return approvalRulesError(ctx, connect.CodeFailedPrecondition, what, err)
	}
	return changeContentsError(ctx, connect.CodeFailedPrecondition, what, err)
}

// approvalRulesError reports approval rules that could not be evaluated. A
// session that may not read the rules is told where a broken one is fixed, not
// what it says. Any other cause is the request's own, or the server's.
func approvalRulesError(ctx context.Context, code connect.Code, what string, err error) error {
	broken := (*review.RuleError)(nil)
	if _, overMCP := mcpSettingsFromContext(ctx); overMCP && errors.As(err, &broken) && !mcpRowAllowed(ctx, mcpRowReadPolicies) {
		return connect.Errorf(code, "%s: a stored approval rule is broken. A workspace admin fixes it in the Bytebase console", what).WithCause(err)
	}
	return connect.Errorf(code, "%s: %v", what, err).WithCause(err)
}

// mcpStepName returns what to call for step, and whether the session may.
func mcpStepName(ctx context.Context, step auth.MCPStep) (string, bool) {
	settings, ok := mcpSettingsFromContext(ctx)
	if !ok {
		return "", false
	}
	return auth.MCPStepName(settings, mcpGrantScope(ctx), step)
}

// refuseMCPIssueRow holds an MCP session's request to have issue approved to the
// row of what the issue asks for, whatever the request calls it.
func refuseMCPIssueRow(ctx context.Context, procedure string, issue *store.IssueMessage) error {
	if !mcpSession(ctx) {
		return nil
	}
	switch issue.Type {
	case storepb.Issue_ROLE_GRANT, storepb.Issue_ACCESS_GRANT:
		return refuseMCPRows(ctx, procedure, mcpRowRequestAccess)
	default:
		return refuseMCPRows(ctx, procedure, mcpRowPropose)
	}
}

// refuseMCPLookupOfOthers holds an MCP session's request that looks up someone
// other than the caller to the row that reads users: its answer says whether there
// is such a user, and may say which roles they hold.
func refuseMCPLookupOfOthers(ctx context.Context, procedure, email string) error {
	if !mcpSession(ctx) {
		return nil
	}
	if caller, ok := GetUserFromContext(ctx); ok && strings.EqualFold(email, caller.Email) {
		return nil
	}
	return refuseMCPRows(ctx, procedure, mcpRowReadPolicies)
}

// refuseMCPRoleRequestForOthers is refuseMCPLookupOfOthers for a role request.
func refuseMCPRoleRequestForOthers(ctx context.Context, procedure string, issue *v1pb.Issue) error {
	if issue.GetType() != v1pb.Issue_ROLE_GRANT {
		return nil
	}
	// The handler refuses a name that has no email.
	if email, err := common.GetUserEmail(issue.GetRoleGrant().GetUser()); err == nil {
		return refuseMCPLookupOfOthers(ctx, procedure, email)
	}
	return nil
}

// refuseMCPActions is refuseMCPRows for the rows actions belong to.
func refuseMCPActions(ctx context.Context, procedure string, actions []auth.MCPAction) error {
	rows := make([]mcpRow, 0, len(actions))
	for _, action := range actions {
		rows = append(rows, action.Row())
	}
	return refuseMCPRows(ctx, procedure, rows...)
}

func rowsOf(kinds []mcpRequestKind) []mcpRow {
	rows := make([]mcpRow, 0, len(kinds))
	for _, kind := range kinds {
		rows = append(rows, kind.row)
	}
	return rows
}

// refuseByRequestKind applies the table: it refuses what no confirmation serves,
// and what asks without a confirmation for this request and its actions.
func refuseByRequestKind(ctx context.Context, procedure string, msg any) error {
	kindsOf, ok := mcpRequestKindTable[procedure]
	if !ok {
		return requestRefused(procedure, "MCP does not know what it changes", mcpConsoleWayOut)
	}
	kinds := kindsOf(msg).under(ctx)
	if kinds.refused != "" {
		return requestRefused(procedure, kinds.refused, kinds.wayOut)
	}
	required, choices := kinds.actions(), actionsOf(kinds.oneOf)
	if len(required) == 0 && len(choices) == 0 {
		return nil
	}
	if auth.IsMCPFormPreview(ctx) && mcpAsksWithGeneralForm(procedure) {
		return nil
	}
	if confirmedOverMCP(ctx, procedure, msg, required, choices) {
		return nil
	}
	return refuseUnconfirmed(ctx, procedure, msg, append(required, choices...))
}

// confirmedOverMCP reports whether the context carries the user's confirmation
// of this request, for every required action and for one of choices. call_api
// reaches the same procedures but cannot set a context value.
func confirmedOverMCP(ctx context.Context, procedure string, msg any, required, choices []auth.MCPAction) bool {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok || confirmed.Unasked || confirmed.Procedure != procedure {
		return false
	}
	for _, action := range required {
		if !slices.Contains(confirmed.Actions, action) {
			return false
		}
	}
	if len(choices) > 0 && !slices.ContainsFunc(choices, func(action auth.MCPAction) bool { return slices.Contains(confirmed.Actions, action) }) {
		return false
	}
	if confirmed.Request != nil {
		request, ok := msg.(proto.Message)
		return ok && bytes.Equal(confirmed.Request, auth.MCPRequestDigest(request))
	}
	resourceOf, ok := mcpConfirmedResources[procedure]
	return ok && confirmed.Resource != "" && confirmed.Resource == resourceOf(msg)
}

// refuseUnconfirmed names the tool that asks the user. refuseByRequestRow has
// refused a request that tool may not ask about.
func refuseUnconfirmed(ctx context.Context, procedure string, msg any, actions []auth.MCPAction) error {
	step, own := auth.MCPConfirmingStep(procedure, msg)
	wayOut := "Send the same operation and body with the %s tool, which asks the user to confirm"
	if own {
		wayOut = "Use the %s tool, which asks the user to confirm"
	}
	tool, ok := mcpStepName(ctx, step)
	if !ok {
		return refuseMCPConfirmation(ctx, procedure, msg)
	}
	labels := make([]string, 0, len(actions))
	for _, action := range actions {
		labels = append(labels, fmt.Sprintf("%q", action.Label()))
	}
	return requestRefused(procedure, "the user confirms it first in the MCP client, under "+strings.Join(labels, " or ")+", and this request carries no such confirmation",
		fmt.Sprintf(wayOut, tool))
}

// mcpConfirmedResources name the resource a request changes, for the tools that
// build their own request and confirm the resource it names.
var mcpConfirmedResources = map[string]func(msg any) string{
	v1connect.IssueServiceApproveIssueProcedure: func(msg any) string {
		request := messageAs[*v1pb.ApproveIssueRequest](msg)
		return request.GetName()
	},
	v1connect.IssueServiceRejectIssueProcedure: func(msg any) string {
		request := messageAs[*v1pb.RejectIssueRequest](msg)
		return request.GetName()
	},
	v1connect.ProjectServiceUpdateProjectProcedure: func(msg any) string {
		request := messageAs[*v1pb.UpdateProjectRequest](msg)
		return request.GetProject().GetName()
	},
	v1connect.OrgPolicyServiceUpdatePolicyProcedure: func(msg any) string {
		request := messageAs[*v1pb.UpdatePolicyRequest](msg)
		return request.GetPolicy().GetName()
	},
	v1connect.SettingServiceUpdateSettingProcedure: func(msg any) string {
		request := messageAs[*v1pb.UpdateSettingRequest](msg)
		return request.GetSetting().GetName()
	},
	v1connect.InstanceServiceCreateInstanceProcedure: func(msg any) string {
		request := messageAs[*v1pb.CreateInstanceRequest](msg)
		return getRequestResource(request, v1connect.InstanceServiceCreateInstanceProcedure)
	},
	// The identity a create adds, not its parent, so a confirmation covers that
	// one identity.
	v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure: func(msg any) string {
		request := messageAs[*v1pb.CreateWorkloadIdentityRequest](msg)
		projectID, _ := common.GetProjectID(request.GetParent())
		return common.FormatWorkloadIdentityEmail(common.BuildWorkloadIdentityEmail(request.GetWorkloadIdentityId(), projectID))
	},
	v1connect.ProjectServiceSetIamPolicyProcedure: func(msg any) string {
		request := messageAs[*v1pb.SetIamPolicyRequest](msg)
		return request.GetResource()
	},
}

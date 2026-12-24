package v1

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"connectrpc.com/connect/v2"
	celast "github.com/google/cel-go/common/ast"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpProjectLimitEntry is what the project limit does for one method MCP
// serves. Every project a request resolves to must be allowed (R1); the entry
// adds what the resolver cannot see.
type mcpProjectLimitEntry struct {
	// workspace allows the request to resolve to the workspace: a list
	// filtered on the way out (R2) or workspace configuration (R3).
	workspace bool
	// projects returns project names that are not resource names, or that
	// must name a project: a workload identity's email, a required parent.
	projects func(msg any) []string
	// reaches returns what the request reaches according to stored data (R4).
	reaches storedReach
	// refused, when set, is why the method is refused under selected projects,
	// up to the project the limit's cause completes.
	refused string
	// filter removes items of projects not allowed from the response (R2) and
	// returns their names.
	filter func(resp any, allowed func(project string) bool) (hidden []string)
	// changes returns the targets of a change, held by R7.
	changes changeTargets
}

const (
	mcpNewInstanceReason   = "a new instance can hold databases of a project"
	mcpNewConnectionReason = "a new connection can reach databases of a project"
)

var (
	mcpLimitProject   = mcpProjectLimitEntry{}
	mcpLimitWorkspace = mcpProjectLimitEntry{workspace: true}
	mcpLimitInstance  = mcpProjectLimitEntry{workspace: true, reaches: namedInstanceReach}
	// mcpLimitAccount is for a service account or workload identity, whose
	// project is in its email.
	mcpLimitAccount = mcpProjectLimitEntry{workspace: true, projects: accountProject}
	// mcpLimitParentProject is for a list of other people's activity, which must
	// be held to one project.
	mcpLimitParentProject = mcpProjectLimitEntry{workspace: true, projects: requiredParentProject}
)

// mcpProjectLimitTable has one entry for every method MCP serves (READ or
// WRITE). TestMCPProjectLimitTableCoversServedMethods holds it to the proto
// annotations, so a method without an entry is refused (R6).
var mcpProjectLimitTable = map[string]mcpProjectLimitEntry{
	v1connect.AccessGrantServiceGetAccessGrantProcedure:       mcpLimitProject,
	v1connect.AccessGrantServiceListAccessGrantsProcedure:     {workspace: true, filter: filterAccessGrants},
	v1connect.AccessGrantServiceCreateAccessGrantProcedure:    mcpLimitProject,
	v1connect.AccessGrantServiceRevokeAccessGrantProcedure:    mcpLimitProject,
	v1connect.AccessGrantServiceSearchMyAccessGrantsProcedure: {workspace: true, filter: filterAccessGrants},
	v1connect.AccessGrantServiceActivateAccessGrantProcedure:  mcpLimitProject,

	v1connect.ActuatorServiceGetActuatorInfoProcedure:              mcpLimitWorkspace,
	v1connect.AuditLogServiceSearchAuditLogsProcedure:              mcpLimitParentProject,
	v1connect.AuditLogServiceExportAuditLogsProcedure:              mcpLimitParentProject,
	v1connect.AuthServiceGetAuthenticationInfoProcedure:            mcpLimitWorkspace,
	v1connect.CelServiceBatchParseProcedure:                        mcpLimitWorkspace,
	v1connect.CelServiceBatchDeparseProcedure:                      mcpLimitWorkspace,
	v1connect.ChangelogServiceListChangelogsProcedure:              mcpLimitProject,
	v1connect.ChangelogServiceGetChangelogProcedure:                mcpLimitProject,
	v1connect.DatabaseCatalogServiceGetDatabaseCatalogProcedure:    mcpLimitProject,
	v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure: mcpLimitProject,
	v1connect.DatabaseGroupServiceListDatabaseGroupsProcedure:      mcpLimitProject,
	v1connect.DatabaseGroupServiceGetDatabaseGroupProcedure:        mcpLimitProject,
	v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure:     mcpLimitProject,
	v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure:     mcpLimitProject,
	v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure:     mcpLimitProject,

	v1connect.DatabaseServiceGetDatabaseProcedure: mcpLimitProject,
	// Under instances/{i} the parent resolves to the workspace; every name
	// still resolves to its database's project.
	v1connect.DatabaseServiceBatchGetDatabasesProcedure:    mcpLimitWorkspace,
	v1connect.DatabaseServiceListDatabasesProcedure:        {workspace: true, filter: filterDatabases},
	v1connect.DatabaseServiceSearchDatabasesProcedure:      {workspace: true, filter: filterDatabases},
	v1connect.DatabaseServiceSyncDatabaseProcedure:         mcpLimitProject,
	v1connect.DatabaseServiceBatchSyncDatabasesProcedure:   mcpLimitProject,
	v1connect.DatabaseServiceGetDatabaseMetadataProcedure:  mcpLimitProject,
	v1connect.DatabaseServiceGetDatabaseSchemaProcedure:    mcpLimitProject,
	v1connect.DatabaseServiceGetDatabaseSDLSchemaProcedure: mcpLimitProject,
	v1connect.DatabaseServiceDiffSchemaProcedure:           mcpLimitProject,
	v1connect.DatabaseServiceDiffMetadataProcedure:         mcpLimitProject,
	v1connect.DatabaseServiceGetSchemaStringProcedure:      mcpLimitProject,
	v1connect.DatabaseServiceUpdateDatabaseProcedure:       mcpLimitProject,
	v1connect.DatabaseServiceBatchUpdateDatabasesProcedure: mcpLimitWorkspace,

	v1connect.GroupServiceGetGroupProcedure:       mcpLimitWorkspace,
	v1connect.GroupServiceBatchGetGroupsProcedure: mcpLimitWorkspace,
	v1connect.GroupServiceListGroupsProcedure:     mcpLimitWorkspace,
	v1connect.GroupServiceSearchGroupsProcedure:   mcpLimitWorkspace,
	v1connect.GroupServiceCreateGroupProcedure:    mcpLimitWorkspace,
	v1connect.GroupServiceUpdateGroupProcedure:    mcpLimitWorkspace,
	v1connect.GroupServiceDeleteGroupProcedure:    mcpLimitWorkspace,

	v1connect.IdentityProviderServiceGetIdentityProviderProcedure:    mcpLimitWorkspace,
	v1connect.IdentityProviderServiceListIdentityProvidersProcedure:  mcpLimitWorkspace,
	v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: mcpLimitWorkspace,
	v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: mcpLimitWorkspace,
	v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure: mcpLimitWorkspace,
	v1connect.IdentityProviderServiceTestIdentityProviderProcedure:   mcpLimitWorkspace,

	v1connect.InstanceRoleServiceListInstanceRolesProcedure: mcpLimitWorkspace,

	v1connect.InstanceServiceGetInstanceProcedure:        mcpLimitWorkspace,
	v1connect.InstanceServiceListInstancesProcedure:      mcpLimitWorkspace,
	v1connect.InstanceServiceCreateInstanceProcedure:     {refused: mcpNewInstanceReason},
	v1connect.InstanceServiceSyncInstanceProcedure:       mcpLimitInstance,
	v1connect.InstanceServiceBatchSyncInstancesProcedure: {workspace: true, reaches: batchSyncReach},
	v1connect.InstanceServiceUpdateInstanceProcedure:     {workspace: true, reaches: updateInstanceReach},
	// The parent names the collection; each instance is judged by its own name.
	v1connect.InstanceServiceBatchUpdateInstancesProcedure:         {workspace: true, reaches: updateInstanceReach},
	v1connect.InstanceServiceDeleteInstanceProcedure:               {workspace: true, reaches: deleteInstanceReach},
	v1connect.InstanceServiceUndeleteInstanceProcedure:             mcpLimitInstance,
	v1connect.InstanceServiceAddDataSourceProcedure:                {refused: mcpNewConnectionReason},
	v1connect.InstanceServiceUpdateDataSourceProcedure:             {refused: mcpNewConnectionReason},
	v1connect.InstanceServiceRemoveDataSourceProcedure:             mcpLimitInstance,
	v1connect.InstanceServiceListInstanceDatabaseProcedure:         {workspace: true, reaches: listInstanceDatabaseReach},
	v1connect.InstanceServiceDiscoverNeonBranchesProcedure:         {refused: "it lists servers that can hold databases of a project"},
	v1connect.InstanceServiceImportInstancesProcedure:              {refused: mcpNewInstanceReason},
	v1connect.InstanceServicePrepareSampleProjectInstanceProcedure: {refused: mcpNewInstanceReason},

	v1connect.IssueServiceGetIssueProcedure:                mcpLimitProject,
	v1connect.IssueServiceCreateIssueProcedure:             {changes: createIssueTargets},
	v1connect.IssueServiceListIssuesProcedure:              {workspace: true, filter: filterIssues},
	v1connect.IssueServiceSearchIssuesProcedure:            {workspace: true, projects: parentProject, filter: filterIssues},
	v1connect.IssueServiceUpdateIssueProcedure:             {changes: updateIssueTargets},
	v1connect.IssueServiceListIssueCommentsProcedure:       mcpLimitProject,
	v1connect.IssueServiceGetIssueCommentProcedure:         mcpLimitProject,
	v1connect.IssueServiceCreateIssueCommentProcedure:      mcpLimitProject,
	v1connect.IssueServiceUpdateIssueCommentProcedure:      {changes: updateIssueCommentTargets},
	v1connect.IssueServiceBatchUpdateIssuesStatusProcedure: {changes: batchUpdateIssuesStatusTargets},
	v1connect.IssueServiceApproveIssueProcedure:            {changes: approveIssueTargets},
	v1connect.IssueServiceRejectIssueProcedure:             mcpLimitProject,
	v1connect.IssueServiceRequestIssueProcedure:            mcpLimitProject,
	v1connect.IssueServiceGetReviewRunProcedure:            mcpLimitProject,
	v1connect.IssueServiceRunReviewProcedure:               {changes: runReviewTargets},
	v1connect.IssueServiceRetryIssueApprovalProcedure:      {changes: retryIssueApprovalTargets},

	v1connect.OrgPolicyServiceGetPolicyProcedure:    mcpLimitWorkspace,
	v1connect.OrgPolicyServiceListPoliciesProcedure: {workspace: true, filter: filterPolicies},
	v1connect.OrgPolicyServiceUpdatePolicyProcedure: mcpLimitWorkspace,
	v1connect.OrgPolicyServiceCreatePolicyProcedure: mcpLimitWorkspace,
	v1connect.OrgPolicyServiceDeletePolicyProcedure: mcpLimitWorkspace,

	v1connect.PlanServiceGetPlanProcedure:            mcpLimitProject,
	v1connect.PlanServiceListPlansProcedure:          {workspace: true, filter: filterPlans},
	v1connect.PlanServiceCreatePlanProcedure:         {changes: createPlanTargets},
	v1connect.PlanServiceUpdatePlanProcedure:         {changes: updatePlanTargets},
	v1connect.PlanServiceGetPlanCheckRunProcedure:    mcpLimitProject,
	v1connect.PlanServiceRunPlanChecksProcedure:      {changes: runPlanChecksTargets},
	v1connect.PlanServiceCancelPlanCheckRunProcedure: mcpLimitProject,

	v1connect.ProjectServiceGetProjectProcedure: mcpLimitProject,
	// An empty batch resolves to the workspace and returns nothing.
	v1connect.ProjectServiceBatchGetProjectsProcedure:    mcpLimitWorkspace,
	v1connect.ProjectServiceListProjectsProcedure:        {workspace: true, filter: filterProjects},
	v1connect.ProjectServiceSearchProjectsProcedure:      {workspace: true, filter: filterProjects},
	v1connect.ProjectServiceUpdateProjectProcedure:       mcpLimitProject,
	v1connect.ProjectServiceGetIamPolicyProcedure:        mcpLimitProject,
	v1connect.ProjectServiceSetIamPolicyProcedure:        mcpLimitProject,
	v1connect.ProjectServiceCreateProjectProcedure:       mcpLimitWorkspace,
	v1connect.ProjectServiceDeleteProjectProcedure:       {reaches: deleteProjectsReach},
	v1connect.ProjectServiceBatchDeleteProjectsProcedure: {workspace: true, reaches: deleteProjectsReach},
	v1connect.ProjectServiceUndeleteProjectProcedure:     {changes: waitingTaskRunTargets},
	v1connect.ProjectServiceAddWebhookProcedure:          mcpLimitProject,
	v1connect.ProjectServiceUpdateWebhookProcedure:       mcpLimitProject,
	v1connect.ProjectServiceRemoveWebhookProcedure:       mcpLimitProject,
	v1connect.ProjectServiceTestWebhookProcedure:         mcpLimitProject,

	v1connect.QueryHistoryServiceSearchQueryHistoriesProcedure: mcpLimitParentProject,
	v1connect.QueryHistoryServiceGetQueryHistoryProcedure:      {workspace: true, projects: requiredNameProject},
	v1connect.QueryHistoryServiceListQueryHistoriesProcedure:   mcpLimitParentProject,
	v1connect.SQLServiceSearchQueryHistoriesProcedure:          mcpLimitParentProject,
	v1connect.SQLServiceGetQueryHistoryProcedure:               {workspace: true, projects: requiredNameProject},
	v1connect.SQLServiceListQueryHistoriesProcedure:            mcpLimitParentProject,

	v1connect.ReleaseServiceGetReleaseProcedure:            mcpLimitProject,
	v1connect.ReleaseServiceListReleasesProcedure:          mcpLimitProject,
	v1connect.ReleaseServiceCreateReleaseProcedure:         mcpLimitProject,
	v1connect.ReleaseServiceUpdateReleaseProcedure:         mcpLimitProject,
	v1connect.ReleaseServiceDeleteReleaseProcedure:         mcpLimitProject,
	v1connect.ReleaseServiceUndeleteReleaseProcedure:       mcpLimitProject,
	v1connect.ReleaseServiceCheckReleaseProcedure:          {changes: checkReleaseTargets},
	v1connect.ReleaseServiceListReleaseCategoriesProcedure: mcpLimitProject,

	v1connect.ReviewConfigServiceListReviewConfigsProcedure:  mcpLimitWorkspace,
	v1connect.ReviewConfigServiceGetReviewConfigProcedure:    mcpLimitWorkspace,
	v1connect.ReviewConfigServiceCreateReviewConfigProcedure: mcpLimitWorkspace,
	v1connect.ReviewConfigServiceUpdateReviewConfigProcedure: mcpLimitWorkspace,
	v1connect.ReviewConfigServiceDeleteReviewConfigProcedure: mcpLimitWorkspace,

	v1connect.RevisionServiceListRevisionsProcedure:        mcpLimitProject,
	v1connect.RevisionServiceGetRevisionProcedure:          mcpLimitProject,
	v1connect.RevisionServiceBatchCreateRevisionsProcedure: mcpLimitProject,
	v1connect.RevisionServiceDeleteRevisionProcedure:       mcpLimitProject,

	v1connect.RoleServiceListRolesProcedure:  mcpLimitWorkspace,
	v1connect.RoleServiceGetRoleProcedure:    mcpLimitWorkspace,
	v1connect.RoleServiceCreateRoleProcedure: mcpLimitWorkspace,
	v1connect.RoleServiceUpdateRoleProcedure: mcpLimitWorkspace,
	v1connect.RoleServiceDeleteRoleProcedure: mcpLimitWorkspace,

	v1connect.RolloutServiceGetRolloutProcedure:             mcpLimitProject,
	v1connect.RolloutServiceListRolloutsProcedure:           mcpLimitProject,
	v1connect.RolloutServiceCreateRolloutProcedure:          {changes: createRolloutTargets},
	v1connect.RolloutServiceListTaskRunsProcedure:           mcpLimitProject,
	v1connect.RolloutServiceGetTaskRunProcedure:             mcpLimitProject,
	v1connect.RolloutServiceGetTaskRunLogProcedure:          mcpLimitProject,
	v1connect.RolloutServiceBatchRunTasksProcedure:          {changes: batchRunTasksTargets},
	v1connect.RolloutServiceBatchSkipTasksProcedure:         mcpLimitProject,
	v1connect.RolloutServiceBatchCancelTaskRunsProcedure:    mcpLimitProject,
	v1connect.RolloutServicePreviewTaskRunRollbackProcedure: mcpLimitProject,
	v1connect.RolloutServiceGetTaskRunSessionProcedure:      {reaches: taskRunSessionReach},

	v1connect.SavedQueryServiceCreateSavedQueryProcedure:        mcpLimitProject,
	v1connect.SavedQueryServiceGetSavedQueryProcedure:           mcpLimitProject,
	v1connect.SavedQueryServiceSearchSavedQueriesProcedure:      mcpLimitProject,
	v1connect.SavedQueryServiceSearchSavedQueryFoldersProcedure: mcpLimitProject,
	v1connect.SavedQueryServiceUpdateSavedQueryProcedure:        mcpLimitProject,
	v1connect.SavedQueryServiceUpdateSavedQueryStarProcedure:    mcpLimitProject,
	v1connect.SavedQueryServiceMoveMySavedQueriesProcedure:      mcpLimitProject,
	v1connect.SavedQueryServiceDeleteSavedQueryProcedure:        mcpLimitProject,
	v1connect.SavedQueryServiceListSavedQueriesProcedure:        mcpLimitParentProject,
	v1connect.SavedQueryServiceGetSavedQueryPolicyProcedure:     mcpLimitProject,
	v1connect.SavedQueryServiceSetSavedQueryPolicyProcedure:     mcpLimitProject,

	v1connect.ServiceAccountServiceCreateServiceAccountProcedure:   mcpLimitWorkspace,
	v1connect.ServiceAccountServiceListServiceAccountsProcedure:    mcpLimitWorkspace,
	v1connect.ServiceAccountServiceGetServiceAccountProcedure:      mcpLimitAccount,
	v1connect.ServiceAccountServiceUpdateServiceAccountProcedure:   mcpLimitAccount,
	v1connect.ServiceAccountServiceDeleteServiceAccountProcedure:   mcpLimitAccount,
	v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure: mcpLimitAccount,

	v1connect.SettingServiceGetSettingProcedure:       mcpLimitWorkspace,
	v1connect.SettingServiceUpdateSettingProcedure:    {workspace: true, reaches: removedEnvironmentReach},
	v1connect.SettingServiceListSettingsProcedure:     mcpLimitWorkspace,
	v1connect.SettingServiceTestEmailSettingProcedure: mcpLimitWorkspace,

	v1connect.SheetServiceCreateSheetProcedure:       mcpLimitProject,
	v1connect.SheetServiceBatchCreateSheetsProcedure: mcpLimitProject,
	v1connect.SheetServiceGetSheetProcedure:          mcpLimitProject,

	v1connect.SQLServiceQueryProcedure:  mcpLimitProject,
	v1connect.SQLServiceExportProcedure: mcpLimitProject,

	v1connect.SubscriptionServiceGetSubscriptionProcedure: mcpLimitWorkspace,

	v1connect.UserServiceGetCurrentUserProcedure: mcpLimitWorkspace,
	v1connect.UserServiceGetUserProcedure:        mcpLimitWorkspace,
	v1connect.UserServiceBatchGetUsersProcedure:  mcpLimitWorkspace,
	v1connect.UserServiceListUsersProcedure:      mcpLimitWorkspace,
	v1connect.UserServiceDeleteUserProcedure:     mcpLimitWorkspace,
	v1connect.UserServiceUndeleteUserProcedure:   mcpLimitWorkspace,

	v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure:   mcpLimitWorkspace,
	v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure:      mcpLimitAccount,
	v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure:   mcpLimitAccount,
	v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure:   mcpLimitAccount,
	v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure: mcpLimitAccount,
	v1connect.WorkloadIdentityServiceListWorkloadIdentitiesProcedure:   mcpLimitWorkspace,

	v1connect.WorkspaceServiceGetWorkspaceProcedure:             mcpLimitWorkspace,
	v1connect.WorkspaceServiceListWorkspacesProcedure:           mcpLimitWorkspace,
	v1connect.WorkspaceServiceGetIamPolicyProcedure:             mcpLimitWorkspace,
	v1connect.WorkspaceServiceSetIamPolicyProcedure:             mcpLimitWorkspace,
	v1connect.WorkspaceServiceUpdateWorkspaceProcedure:          mcpLimitWorkspace,
	v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure: mcpLimitWorkspace,
}

// mcpProjectLimitInterceptor holds MCP to the projects the workspace allows.
// Under all projects it does nothing and reads nothing.
type mcpProjectLimitInterceptor struct {
	store *store.Store
}

// NewMCPProjectLimitInterceptor returns the project limit for the internal MCP
// chain.
func NewMCPProjectLimitInterceptor(stores *store.Store) connect.ServerInterceptor {
	return (&mcpProjectLimitInterceptor{store: stores}).intercept
}

func (in *mcpProjectLimitInterceptor) intercept(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		limit, err := mcpProjectLimitFromContext(ctx)
		if err != nil {
			return err
		}
		if limit == nil {
			return next(ctx, spec, stream)
		}
		var entry mcpProjectLimitEntry
		var request any
		return next(ctx, spec, &common.HookedStream{
			ServerStream: stream,
			OnReceive: func(msg any) error {
				var err error
				entry, err = in.check(ctx, limit, spec.Procedure, msg)
				if connect.CodeOf(err) == connect.CodePermissionDenied {
					common.SetPermissionDenied(ctx)
				}
				request = msg
				return err
			},
			OnSend: func(resp any) error {
				if entry.filter == nil {
					return nil
				}
				hidden := entry.filter(resp, limit.allows)
				if info, ok := connect.CallInfoForServerContext(ctx); ok {
					for _, name := range hidden {
						info.ResponseHeader().Add(auth.MCPHiddenNameHeader, url.PathEscape(name))
						info.ResponseHeader().Set(auth.MCPHiddenCauseHeader, strconv.Itoa(int(limit.cause)))
					}
					if note := limit.listNote(entry, request); note != "" {
						info.ResponseHeader().Set(auth.MCPProjectLimitNoteHeader, note)
					}
				}
				return nil
			},
		})
	}
}

// mcpProjectLimit is the set of projects a request may reach: the ones both the
// workspace's setting and the connection's grant allow.
type mcpProjectLimit struct {
	workspace string
	projects  []string
	cause     auth.MCPProjectLimitCause
}

// newMCPProjectLimit returns the limit settings and a grant's projects make
// together, or nil when neither limits. grantProjects is nil for a grant that
// follows the workspace.
func newMCPProjectLimit(workspace string, settings *storepb.MCPSetting, grantProjects []string) *mcpProjectLimit {
	allowed, limited := store.MCPAllowedProjects(settings)
	switch {
	case !limited && grantProjects == nil:
		return nil
	case !limited:
		return &mcpProjectLimit{workspace: workspace, projects: grantProjects, cause: auth.MCPProjectsLimitedByGrant}
	case grantProjects == nil:
		return &mcpProjectLimit{workspace: workspace, projects: allowed, cause: auth.MCPProjectsLimitedByWorkspace}
	default:
		both := []string{}
		for _, project := range allowed {
			if slices.Contains(grantProjects, project) {
				both = append(both, project)
			}
		}
		return &mcpProjectLimit{workspace: workspace, projects: both, cause: auth.MCPProjectsLimitedByEither}
	}
}

func (l *mcpProjectLimit) allows(projectID string) bool {
	return slices.Contains(l.projects, projectID)
}

// mcpProjectLimitFromContext returns the limit the MCP gate admitted this
// request under, or nil when neither the workspace nor the grant sets one.
func mcpProjectLimitFromContext(ctx context.Context) (*mcpProjectLimit, error) {
	settings, ok := mcpSettingsFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal,
			"this MCP request cannot be checked against the projects MCP may reach, so it fails closed")
	}
	return newMCPProjectLimit(common.GetWorkspaceIDFromContext(ctx), settings, mcpGrantProjects(ctx)), nil
}

// listNote tells the agent that the list it asked for leaves out projects, or
// is empty for a list held to one project, which is complete, and for any
// other method.
func (l *mcpProjectLimit) listNote(e mcpProjectLimitEntry, msg any) string {
	if e.filter == nil || len(parentProject(msg)) > 0 {
		return ""
	}
	limits := l.cause.Limits()
	return strings.ToUpper(limits[:1]) + limits[1:] + ", so this list may be incomplete. Tell the user. " + l.cause.WayOut() + "."
}

// NewMCPProjectLimitCheck returns the interceptor's check, for an MCP tool that
// refuses a write before it asks the user to confirm it.
func NewMCPProjectLimitCheck(stores *store.Store) func(ctx context.Context, workspace string, settings *storepb.MCPSetting, grantProjects []string, procedure string, request proto.Message) error {
	in := &mcpProjectLimitInterceptor{store: stores}
	return func(ctx context.Context, workspace string, settings *storepb.MCPSetting, grantProjects []string, procedure string, request proto.Message) error {
		ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspace)
		limit := newMCPProjectLimit(workspace, settings, grantProjects)
		if limit == nil {
			return nil
		}
		_, err := in.check(ctx, limit, procedure, request)
		return err
	}
}

func (l *mcpProjectLimit) refusal(procedure string) error {
	return l.refusalBecause(procedure, "it reaches a project", l.cause.WayOut())
}

// refusalBecause takes a reason that ends in a project, which the limit's cause
// completes.
func (l *mcpProjectLimit) refusalBecause(procedure, reason, wayOut string) error {
	return connect.Errorf(connect.CodePermissionDenied,
		"%s is not available to this MCP session because %s %s. %s",
		procedure, reason, l.cause.KeptOut(), wayOut)
}

func (in *mcpProjectLimitInterceptor) check(ctx context.Context, limit *mcpProjectLimit, procedure string, msg any) (mcpProjectLimitEntry, error) {
	entry, ok := mcpProjectLimitTable[procedure]
	if !ok {
		return entry, limit.refusal(procedure)
	}
	if entry.refused != "" {
		return entry, limit.refusalBecause(procedure, entry.refused, limit.cause.WayOutOfAnyLimit())
	}
	resources, err := populateRawResources(ctx, in.store, msg, procedure)
	if err != nil {
		return entry, resourceResolutionConnectError(err)
	}
	for _, resource := range resources {
		switch resource.Type {
		case common.ResourceTypeProject:
			if !limit.allows(resource.ID) {
				return entry, limit.refusal(procedure)
			}
		default:
			if !entry.workspace {
				return entry, limit.refusal(procedure)
			}
		}
	}
	names := append(filterTermProjects(msg), namedProjects(msg)...)
	if entry.projects != nil {
		names = append(names, entry.projects(msg)...)
	}
	for _, name := range names {
		if !limit.allows(name) {
			return entry, limit.refusal(procedure)
		}
	}
	if entry.reaches != nil {
		reach, err := entry.reaches(ctx, in.store, msg)
		if err != nil {
			return entry, err
		}
		if err := in.checkReach(ctx, limit, procedure, reach); err != nil {
			return entry, err
		}
	}
	if entry.changes != nil {
		targets, err := entry.changes(ctx, in.store, msg)
		if err != nil {
			return entry, err
		}
		if err := in.checkChangeTargets(ctx, limit, procedure, targets); err != nil {
			return entry, err
		}
	}
	return entry, nil
}

// projectOfName returns the project ID a resource name starts with, or "" for
// a name outside projects. The wildcard "-" is returned as is and matches no
// allowed project.
func projectOfName(name string) string {
	rest, ok := strings.CutPrefix(name, common.ProjectNamePrefix)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

func parentProject(msg any) []string {
	m, ok := msg.(interface{ GetParent() string })
	if !ok {
		return nil
	}
	// projects/- lists across projects and is filtered on the way out.
	if id := projectOfName(m.GetParent()); id != "" && id != "-" {
		return []string{id}
	}
	return nil
}

func requiredParentProject(msg any) []string {
	m, ok := msg.(interface{ GetParent() string })
	if !ok {
		return []string{""}
	}
	return []string{projectOfName(m.GetParent())}
}

func requiredNameProject(msg any) []string {
	m, ok := msg.(interface{ GetName() string })
	if !ok {
		return []string{""}
	}
	return []string{projectOfName(m.GetName())}
}

// namedProjects returns the project of every resource name anywhere in a
// request. Many handlers read a nested name's ID or hash under the request's
// own project and drop the project it carries; R1 still holds the request to
// it. The wildcard projects/- names none.
func namedProjects(msg any) []string {
	m, ok := msg.(proto.Message)
	if !ok {
		return nil
	}
	var projects []string
	add := func(name string) {
		// Free text (a comment, a title) can start like a name, but a project
		// ID never holds a space.
		if id := projectOfName(name); id != "" && id != "-" && !strings.ContainsFunc(id, unicode.IsSpace) {
			projects = append(projects, id)
		}
	}
	var walk func(protoreflect.Message)
	walk = func(m protoreflect.Message) {
		m.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
			visit := func(v protoreflect.Value) {
				switch {
				case field.Kind() == protoreflect.StringKind:
					add(v.String())
				case field.Kind() == protoreflect.MessageKind || field.Kind() == protoreflect.GroupKind:
					walk(v.Message())
				default:
				}
			}
			switch {
			case field.IsList():
				list := value.List()
				for i := 0; i < list.Len(); i++ {
					visit(list.Get(i))
				}
			case field.IsMap():
				value.Map().Range(func(_ protoreflect.MapKey, v protoreflect.Value) bool {
					if field.MapValue().Kind() == protoreflect.MessageKind {
						walk(v.Message())
					} else if field.MapValue().Kind() == protoreflect.StringKind {
						add(v.String())
					}
					return true
				})
			default:
				visit(value)
			}
			return true
		})
	}
	walk(m.ProtoReflect())
	return projects
}

// accountProject returns the project the email of a service account or workload
// identity names; a workspace account names none.
func accountProject(msg any) []string {
	var name string
	switch r := msg.(type) {
	case *v1pb.UpdateServiceAccountRequest:
		name = r.GetServiceAccount().GetName()
	case *v1pb.UpdateWorkloadIdentityRequest:
		name = r.GetWorkloadIdentity().GetName()
	case interface{ GetName() string }:
		name = r.GetName()
	default:
		return []string{""}
	}
	_, domain, ok := strings.Cut(name, "@")
	if !ok {
		return nil
	}
	for _, suffix := range []string{common.ServiceAccountSuffix, common.WorkloadIdentitySuffix} {
		if projectID, ok := strings.CutSuffix(domain, "."+suffix); ok {
			return []string{projectID}
		}
	}
	return nil
}

// filterTermProjects returns the projects a request's `filter` names in a
// `project` term, in any list that takes one.
func filterTermProjects(msg any) []string {
	pm, ok := msg.(proto.Message)
	if !ok {
		return nil
	}
	mr := pm.ProtoReflect()
	field := mr.Descriptor().Fields().ByName("filter")
	if field == nil || field.Kind() != protoreflect.StringKind || field.IsList() {
		return nil
	}
	filter := mr.Get(field).String()
	if filter == "" {
		return nil
	}
	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		// The handler refuses a filter it cannot parse.
		return nil
	}
	var projects []string
	var walk func(expr celast.Expr)
	walk = func(expr celast.Expr) {
		if expr.Kind() != celast.CallKind {
			return
		}
		call := expr.AsCall()
		if variable, value := getVariableAndValueFromExpr(expr); variable == "project" {
			values := []any{value}
			if list, ok := value.([]any); ok {
				values = list
			}
			for _, v := range values {
				if s, ok := v.(string); ok {
					projects = append(projects, projectOfName(s))
				}
			}
		}
		for _, arg := range call.Args() {
			walk(arg)
		}
	}
	walk(ast.NativeRep().Expr())
	return projects
}

// hideExcluded removes the items of projects not allowed and returns their
// names.
func hideExcluded[T interface{ GetName() string }](items *[]T, projectOf func(T) string, allowed func(string) bool) []string {
	var hidden []string
	*items = slices.DeleteFunc(*items, func(item T) bool {
		if allowed(projectOf(item)) {
			return false
		}
		hidden = append(hidden, item.GetName())
		return true
	})
	return hidden
}

// projectInName returns the project ID an item's own name starts with.
func projectInName[T interface{ GetName() string }](item T) string {
	return projectOfName(item.GetName())
}

func filterProjects(resp any, allowed func(string) bool) []string {
	switch r := resp.(type) {
	case *v1pb.ListProjectsResponse:
		return hideExcluded(&r.Projects, projectInName, allowed)
	case *v1pb.SearchProjectsResponse:
		return hideExcluded(&r.Projects, projectInName, allowed)
	default:
		return nil
	}
}

func filterDatabases(resp any, allowed func(string) bool) []string {
	projectOf := func(d *v1pb.Database) string { return projectOfName(d.GetProject()) }
	switch r := resp.(type) {
	case *v1pb.ListDatabasesResponse:
		return hideExcluded(&r.Databases, projectOf, allowed)
	case *v1pb.SearchDatabasesResponse:
		return hideExcluded(&r.Databases, projectOf, allowed)
	default:
		return nil
	}
}

func filterIssues(resp any, allowed func(string) bool) []string {
	switch r := resp.(type) {
	case *v1pb.ListIssuesResponse:
		return hideExcluded(&r.Issues, projectInName, allowed)
	case *v1pb.SearchIssuesResponse:
		return hideExcluded(&r.Issues, projectInName, allowed)
	default:
		return nil
	}
}

// filterPolicies keeps workspace and environment policies, and project and
// database policies of allowed projects.
func filterPolicies(resp any, allowed func(string) bool) []string {
	r, ok := resp.(*v1pb.ListPoliciesResponse)
	if !ok {
		return nil
	}
	return hideExcluded(&r.Policies, projectInName, func(id string) bool { return id == "" || allowed(id) })
}

func filterPlans(resp any, allowed func(string) bool) []string {
	if r, ok := resp.(*v1pb.ListPlansResponse); ok {
		return hideExcluded(&r.Plans, projectInName, allowed)
	}
	return nil
}

func filterAccessGrants(resp any, allowed func(string) bool) []string {
	switch r := resp.(type) {
	case *v1pb.ListAccessGrantsResponse:
		return hideExcluded(&r.AccessGrants, projectInName, allowed)
	case *v1pb.SearchMyAccessGrantsResponse:
		return hideExcluded(&r.AccessGrants, projectInName, allowed)
	default:
		return nil
	}
}

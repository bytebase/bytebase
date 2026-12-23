package v1

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/gosimple/slug"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/utils"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	webhookplugin "github.com/bytebase/bytebase/backend/plugin/webhook"
	"github.com/bytebase/bytebase/backend/store"
)

// ProjectService implements the project service.
type ProjectService struct {
	v1connect.UnimplementedProjectServiceHandler
	store          *store.Store
	profile        *config.Profile
	iamManager     *iam.Manager
	sampleManager  sample.Manager
	licenseService *enterprise.LicenseService
	// newSharePointClient is sharepoint.NewClient when nil.
	newSharePointClient func(sharepoint.Config) (sharepoint.Client, error)
}

// NewProjectService creates a new ProjectService.
func NewProjectService(
	store *store.Store,
	profile *config.Profile,
	iamManager *iam.Manager,
	sampleManager sample.Manager,
	licenseService *enterprise.LicenseService,
) *ProjectService {
	return &ProjectService{
		store:          store,
		profile:        profile,
		iamManager:     iamManager,
		sampleManager:  sampleManager,
		licenseService: licenseService,
	}
}

// GetProject gets a project.
func (s *ProjectService) GetProject(ctx context.Context, req *connect.Request[v1pb.GetProjectRequest]) (*connect.Response[v1pb.Project], error) {
	project, err := s.getProjectMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}
	return s.projectResponse(ctx, project)
}

// BatchGetProjects gets projects in batch.
func (s *ProjectService) BatchGetProjects(ctx context.Context, req *connect.Request[v1pb.BatchGetProjectsRequest]) (*connect.Response[v1pb.BatchGetProjectsResponse], error) {
	var projects []*store.ProjectMessage
	for _, name := range req.Msg.Names {
		project, err := s.getProjectMessage(ctx, name)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	v1Projects, err := s.convertToProjects(ctx, projects)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.BatchGetProjectsResponse{Projects: v1Projects}), nil
}

// ListProjects lists all projects.
func (s *ProjectService) ListProjects(ctx context.Context, req *connect.Request[v1pb.ListProjectsRequest]) (*connect.Response[v1pb.ListProjectsResponse], error) {
	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.Msg.PageToken,
		limit:   int(req.Msg.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindProjectMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ShowDeleted: req.Msg.ShowDeleted,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
	}
	filterQ, err := store.GetListProjectFilter(common.GetWorkspaceIDFromContext(ctx), req.Msg.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.FilterQ = filterQ

	orderByKeys, err := store.GetProjectOrders(req.Msg.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.OrderByKeys = orderByKeys

	projects, err := s.store.ListProjects(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	nextPageToken := ""
	if len(projects) == limitPlusOne {
		projects = projects[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to marshal next page token"))
		}
	}

	v1Projects, err := s.convertToProjects(ctx, projects)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.ListProjectsResponse{
		Projects:      v1Projects,
		NextPageToken: nextPageToken,
	}), nil
}

// mcpProjects returns the projects the workspace limits MCP to, and whether it
// does. It leaves out the ones the user cannot get, so that the page token does
// not tell them a project they cannot see is on the list.
func (s *ProjectService) mcpProjects(ctx context.Context, user *store.UserMessage) ([]string, bool, error) {
	settings, err := s.store.GetMCPSettings(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, false, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to read the MCP setting"))
	}
	if store.MCPMode(settings) == storepb.MCPSetting_CAPABILITY_UNSPECIFIED {
		return nil, true, nil
	}
	projects, limited := store.MCPAllowedProjects(settings)
	if !limited {
		return nil, false, nil
	}
	granted, err := s.iamManager.GetProjectsWithPermission(ctx, permission.ProjectsGet, user, common.GetWorkspaceIDFromContext(ctx), projects)
	if err != nil {
		return nil, false, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to check permission"))
	}
	var visible []string
	for _, project := range projects {
		if granted[project] {
			visible = append(visible, project)
		}
	}
	return visible, true, nil
}

// SearchProjects searches all projects on which the user has bb.projects.get permission.
func (s *ProjectService) SearchProjects(ctx context.Context, req *connect.Request[v1pb.SearchProjectsRequest]) (*connect.Response[v1pb.SearchProjectsResponse], error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.Msg.PageToken,
		limit:   int(req.Msg.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindProjectMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ShowDeleted: req.Msg.ShowDeleted,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
	}
	filterQ, err := store.GetListProjectFilter(common.GetWorkspaceIDFromContext(ctx), req.Msg.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.FilterQ = filterQ
	if req.Msg.McpOnly {
		projects, limited, err := s.mcpProjects(ctx, user)
		if err != nil {
			return nil, err
		}
		// The store takes no IDs as every project.
		if limited && len(projects) == 0 {
			return connect.NewResponse(&v1pb.SearchProjectsResponse{}), nil
		}
		find.ResourceIDs = projects
	}

	orderByKeys, err := store.GetProjectOrders(req.Msg.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.OrderByKeys = orderByKeys

	projects, err := s.store.ListProjects(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	nextPageToken := ""
	if len(projects) == limitPlusOne {
		projects = projects[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to marshal next page token"))
		}
	}

	projectIDs := make([]string, 0, len(projects))
	for _, project := range projects {
		projectIDs = append(projectIDs, project.ResourceID)
	}
	granted, err := s.iamManager.GetProjectsWithPermission(ctx, permission.ProjectsGet, user, common.GetWorkspaceIDFromContext(ctx), projectIDs)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to check permission"))
	}

	projects = slices.DeleteFunc(projects, func(p *store.ProjectMessage) bool { return !granted[p.ResourceID] })
	v1Projects, err := s.convertToProjects(ctx, projects)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.SearchProjectsResponse{
		Projects:      v1Projects,
		NextPageToken: nextPageToken,
	}), nil
}

// CreateProject creates a project.
func (s *ProjectService) CreateProject(ctx context.Context, req *connect.Request[v1pb.CreateProjectRequest]) (*connect.Response[v1pb.Project], error) {
	if !common.IsValidResourceID(req.Msg.ProjectId) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid project ID %v", req.Msg.ProjectId))
	}
	if req.Msg.ProjectId == "default" || strings.HasPrefix(req.Msg.ProjectId, "default-") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("project ID %q is reserved", req.Msg.ProjectId))
	}

	if req.Msg.Project != nil && req.Msg.Project.Labels != nil {
		if err := validateLabels(req.Msg.Project.Labels); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	if req.Msg.Project != nil {
		if err := validateIssueLabels(req.Msg.Project.IssueLabels); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	projectMessage := convertToProjectMessage(req.Msg.ProjectId, req.Msg.Project)

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	projectMessage.Workspace = workspaceID

	setting, err := s.store.GetDataClassificationSetting(ctx, workspaceID)
	if err != nil {
		slog.Error("failed to find classification setting", log.BBError(err))
	}
	if setting != nil && len(setting.Configs) != 0 {
		projectMessage.Setting.DataClassificationConfigId = setting.Configs[0].Id
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}
	project, err := s.store.CreateProject(ctx,
		projectMessage,
		user,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.Errorf("project ID %q already exists", req.Msg.ProjectId))
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

// UpdateProject updates a project.
func (s *ProjectService) UpdateProject(ctx context.Context, req *connect.Request[v1pb.UpdateProjectRequest]) (*connect.Response[v1pb.Project], error) {
	if req.Msg.Project == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("project must be set"))
	}
	if req.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("update_mask must be set"))
	}

	project, err := s.getProjectMessage(ctx, req.Msg.Project.Name)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound && req.Msg.AllowMissing {
			// When allow_missing is true and project doesn't exist, create a new one
			projectID, perr := common.GetProjectID(req.Msg.Project.Name)
			if perr != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, perr)
			}

			return s.CreateProject(ctx, connect.NewRequest(&v1pb.CreateProjectRequest{
				Project:   req.Msg.Project,
				ProjectId: projectID,
			}))
		}
		return nil, err
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", req.Msg.Project.Name))
	}
	if common.IsDefaultProject(project.Workspace, project.ResourceID) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default project cannot be updated"))
	}

	patch := &store.UpdateProjectMessage{
		ResourceID: project.ResourceID,
		Workspace:  project.Workspace,
	}

	projectSettings := proto.CloneOf(project.Setting)
	for _, path := range req.Msg.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Title = &req.Msg.Project.Title
		case "data_classification_config_id":
			setting, err := s.store.GetDataClassificationSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to get data classification setting"))
			}
			existConfig := false
			for _, config := range setting.Configs {
				if config.Id == req.Msg.Project.DataClassificationConfigId {
					existConfig = true
					break
				}
			}
			if !existConfig {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("data classification %s not exists", req.Msg.Project.DataClassificationConfigId))
			}
			projectSettings.DataClassificationConfigId = req.Msg.Project.DataClassificationConfigId
			patch.Setting = projectSettings
		case "issue_labels":
			if err := validateIssueLabels(req.Msg.Project.IssueLabels); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			var issueLabels []*storepb.Label
			for _, label := range req.Msg.Project.IssueLabels {
				issueLabels = append(issueLabels, &storepb.Label{
					Value: label.Value,
					Color: label.Color,
					Group: label.Group,
				})
			}
			projectSettings.IssueLabels = issueLabels
			patch.Setting = projectSettings
		case "force_issue_labels":
			projectSettings.ForceIssueLabels = req.Msg.Project.ForceIssueLabels
			patch.Setting = projectSettings
		case "enforce_issue_title":
			projectSettings.EnforceIssueTitle = req.Msg.Project.EnforceIssueTitle
			patch.Setting = projectSettings
		case "enforce_sql_review":
			projectSettings.EnforceSqlReview = req.Msg.Project.EnforceSqlReview
			patch.Setting = projectSettings
		case "postgres_database_tenant_mode":
			projectSettings.PostgresDatabaseTenantMode = req.Msg.Project.PostgresDatabaseTenantMode
			patch.Setting = projectSettings
		case "allow_self_approval":
			projectSettings.AllowSelfApproval = req.Msg.Project.AllowSelfApproval
			patch.Setting = projectSettings
		case "execution_retry_policy":
			projectSettings.ExecutionRetryPolicy = convertToStoreExecutionRetryPolicy(req.Msg.Project.ExecutionRetryPolicy)
			patch.Setting = projectSettings
		case "ci_sampling_size":
			projectSettings.CiSamplingSize = req.Msg.Project.CiSamplingSize
			patch.Setting = projectSettings
		case "parallel_tasks_per_rollout":
			projectSettings.ParallelTasksPerRollout = req.Msg.Project.ParallelTasksPerRollout
			patch.Setting = projectSettings
		case "require_issue_approval":
			projectSettings.RequireIssueApproval = req.Msg.Project.RequireIssueApproval
			patch.Setting = projectSettings
		case "require_plan_check_no_error":
			projectSettings.RequirePlanCheckNoError = req.Msg.Project.RequirePlanCheckNoError
			patch.Setting = projectSettings
		case "allow_request_role":
			projectSettings.AllowRequestRole = req.Msg.Project.AllowRequestRole
			patch.Setting = projectSettings
		case "allow_just_in_time_access":
			projectSettings.AllowJustInTimeAccess = req.Msg.Project.AllowJustInTimeAccess
			patch.Setting = projectSettings
		case "allow_last_plan_editor_approval":
			projectSettings.AllowLastPlanEditorApproval = req.Msg.Project.AllowLastPlanEditorApproval
			patch.Setting = projectSettings
		case "labels":
			if err := validateLabels(req.Msg.Project.Labels); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			projectSettings.Labels = req.Msg.Project.Labels
			patch.Setting = projectSettings
		case "export_setting":
			rawURL := strings.TrimSpace(req.Msg.Project.GetExportSetting().GetSharepoint().GetUrl())
			if rawURL == "" {
				projectSettings.ExportSetting = nil
			} else {
				canonicalURL, err := s.resolveSharePointDestination(ctx, project.Workspace, rawURL)
				if err != nil {
					return nil, err
				}
				projectSettings.ExportSetting = &storepb.Project_ExportSetting{
					Sharepoint: &storepb.Project_SharePointDestination{Url: canonicalURL},
				}
			}
			patch.Setting = projectSettings
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf(`unsupport update_mask "%s"`, path))
		}
	}

	if err := s.store.UpdateProjects(ctx, patch); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	project, err = s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &patch.ResourceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

func (s *ProjectService) resolveSharePointDestination(ctx context.Context, workspaceID, rawURL string) (string, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT); err != nil {
		return "", featureAccessError(err)
	}
	setting, err := s.store.GetExportSetting(ctx, workspaceID)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get export setting"))
	}
	newClient := s.newSharePointClient
	if newClient == nil {
		newClient = sharepoint.NewClient
	}
	return resolveSharePointURL(ctx, rawURL, setting.GetSharepoint(), newClient)
}

// resolveSharePointURL normalizes rawURL and resolves it with the workspace's
// SharePoint application, returning the canonical URL. Resolving proves only
// that the destination is readable, not that exports can be written to it.
func resolveSharePointURL(ctx context.Context, rawURL string, setting *storepb.SharePointSetting, newClient func(sharepoint.Config) (sharepoint.Client, error)) (string, error) {
	canonicalURL, err := sharepoint.NormalizeURL(rawURL)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err)
	}
	if setting.GetTenantId() == "" || setting.GetClientId() == "" || setting.GetClientSecret() == "" {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("SharePoint is not configured for this workspace"))
	}
	client, err := newClient(sharepoint.Config{
		TenantID:     setting.GetTenantId(),
		ClientID:     setting.GetClientId(),
		ClientSecret: setting.GetClientSecret(),
	})
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create SharePoint client"))
	}
	if _, err := client.Resolve(ctx, canonicalURL); err != nil {
		switch {
		case errors.Is(err, sharepoint.ErrNotFoundOrNoAccess):
			return "", connect.NewError(connect.CodeFailedPrecondition, sharepoint.ErrNotFoundOrNoAccess)
		case errors.Is(err, sharepoint.ErrCredential):
			return "", connect.NewError(connect.CodeFailedPrecondition, sharepoint.ErrCredential)
		default:
			return "", connect.NewError(connect.CodeUnavailable, errors.Wrap(err, "failed to resolve the SharePoint destination"))
		}
	}
	return canonicalURL, nil
}

// DeleteProject deletes a project.
func (s *ProjectService) DeleteProject(ctx context.Context, req *connect.Request[v1pb.DeleteProjectRequest]) (*connect.Response[emptypb.Empty], error) {
	project, err := s.getProjectMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}

	// Handle purge (hard delete)
	if req.Msg.Purge {
		if common.IsDefaultProject(project.Workspace, project.ResourceID) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default project cannot be purged"))
		}
		if !project.Deleted {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("project %q must be archived before it can be deleted", req.Msg.Name))
		}

		if s.sampleManager != nil {
			if err := s.sampleManager.HandleProjectPurge(ctx, project.Workspace, project.ResourceID); err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to clean up sample project"))
			}
		}

		// Permanently delete the project and all related resources (moves databases to default project)
		if err := s.store.DeleteProjects(ctx, project.Workspace, project.ResourceID); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to purge project"))
		}

		return connect.NewResponse(&emptypb.Empty{}), nil
	}

	// Regular soft delete (archive) flow
	if common.IsDefaultProject(project.Workspace, project.ResourceID) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default project cannot be deleted"))
	}
	// Idempotent: if already deleted, return success
	if project.Deleted {
		return connect.NewResponse(&emptypb.Empty{}), nil
	}

	// For archive (soft delete), just mark the project as deleted without touching databases or issues
	if err := s.store.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: project.ResourceID,
		Workspace:  project.Workspace,
		Delete:     &deletePatch,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&emptypb.Empty{}), nil
}

// UndeleteProject undeletes a project.
func (s *ProjectService) UndeleteProject(ctx context.Context, req *connect.Request[v1pb.UndeleteProjectRequest]) (*connect.Response[v1pb.Project], error) {
	project, err := s.getProjectMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}
	// Idempotent: if already active, return the project
	if !project.Deleted {
		return s.projectResponse(ctx, project)
	}

	if err := s.store.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: project.ResourceID,
		Workspace:  project.Workspace,
		Delete:     &undeletePatch,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	project, err = s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &project.ResourceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

// BatchDeleteProjects deletes multiple projects in batch.
func (s *ProjectService) BatchDeleteProjects(ctx context.Context, request *connect.Request[v1pb.BatchDeleteProjectsRequest]) (*connect.Response[emptypb.Empty], error) {
	if len(request.Msg.Names) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("names cannot be empty"))
	}

	// Handle purge (hard delete)
	if request.Msg.Purge {
		var projectsToPurge []*store.ProjectMessage
		for _, name := range request.Msg.Names {
			project, err := s.getProjectMessage(ctx, name)
			if err != nil {
				return nil, err
			}
			if common.IsDefaultProject(project.Workspace, project.ResourceID) {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default project cannot be purged"))
			}
			projectsToPurge = append(projectsToPurge, project)
		}

		for _, project := range projectsToPurge {
			if !project.Deleted {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("project %q must be archived before it can be deleted", project.GetName()))
			}
		}

		// Sample cleanup runs first and outside the purge transaction because it
		// releases resources outside the metadata database that no rollback can
		// restore. It leaves the project rows untouched, so a failure here still
		// purges nothing.
		resourceIDs := make([]string, 0, len(projectsToPurge))
		for _, project := range projectsToPurge {
			if s.sampleManager != nil {
				if err := s.sampleManager.HandleProjectPurge(ctx, project.Workspace, project.ResourceID); err != nil {
					return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to clean up sample project %q", project.Title))
				}
			}
			resourceIDs = append(resourceIDs, project.ResourceID)
		}

		// Permanently delete all projects in one transaction (moves databases to
		// default project), so a failure partway leaves every project intact
		// instead of irreversibly purging the ones already reached.
		if err := s.store.DeleteProjects(ctx, common.GetWorkspaceIDFromContext(ctx), resourceIDs...); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to purge projects"))
		}
		return connect.NewResponse(&emptypb.Empty{}), nil
	}

	// Regular soft delete (archive) flow
	// Phase 1: Load all projects and check permissions
	var projects []*store.ProjectMessage
	for _, name := range request.Msg.Names {
		project, err := s.getProjectMessage(ctx, name)
		if err != nil {
			return nil, err
		}
		if common.IsDefaultProject(project.Workspace, project.ResourceID) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("default project cannot be deleted"))
		}
		// Idempotent: skip already deleted projects
		if project.Deleted {
			continue
		}
		projects = append(projects, project)
	}

	// Phase 2: Mark all projects as deleted (soft delete/archive)
	// No need to check for databases or issues - they remain in the archived project
	var updatePatches []*store.UpdateProjectMessage
	for _, project := range projects {
		updatePatches = append(updatePatches, &store.UpdateProjectMessage{
			ResourceID: project.ResourceID,
			Workspace:  project.Workspace,
			Delete:     &deletePatch,
		})
	}

	if len(updatePatches) > 0 {
		if err := s.store.UpdateProjects(ctx, updatePatches...); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}

	return connect.NewResponse(&emptypb.Empty{}), nil
}

// GetIamPolicy returns the IAM policy for a project.
func (s *ProjectService) GetIamPolicy(ctx context.Context, req *connect.Request[v1pb.GetIamPolicyRequest]) (*connect.Response[v1pb.IamPolicy], error) {
	projectID, err := common.GetProjectID(req.Msg.Resource)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("cannot found project %s", projectID))
	}

	policy, err := s.store.GetProjectIamPolicy(ctx, workspaceID, project.ResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	iamPolicy, err := convertToV1IamPolicy(policy)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(iamPolicy), nil
}

// SetIamPolicy sets the IAM policy for a project.
func (s *ProjectService) SetIamPolicy(ctx context.Context, req *connect.Request[v1pb.SetIamPolicyRequest]) (*connect.Response[v1pb.IamPolicy], error) {
	projectID, err := common.GetProjectID(req.Msg.Resource)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", req.Msg.Resource))
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", req.Msg.Resource))
	}

	// The etag is compared only in the write below, against the locked row.
	// Comparing it here too would add a second answer to the same question from
	// a read the write does not hold, and only the locked one decides.
	expectedEtag, err := requestedIamPolicyEtag(req.Msg)
	if err != nil {
		return nil, err
	}

	validateReplaced, err := validateIAMPolicy(ctx, s.store, !s.profile.SaaS, req.Msg)
	if err != nil {
		return nil, err
	}

	policy, err := convertToStoreIamPolicy(req.Msg.Policy)
	if err != nil {
		return nil, err
	}

	replaced, iamPolicyMessage, err := s.store.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace:        workspaceID,
		ResourceType:     storepb.Policy_PROJECT,
		Resource:         common.FormatProject(project.ResourceID),
		Policy:           policy,
		ExpectedEtag:     expectedEtag,
		ValidateReplaced: validateReplaced,
	})
	if err != nil {
		if errors.Is(err, store.ErrIamPolicyEtagMismatch) {
			return nil, connect.NewError(connect.CodeAborted, errors.Errorf("there is concurrent update to the project iam policy, please refresh and try again"))
		}
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, connectErr
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if setServiceData, ok := getSetServiceDataFromContext(ctx); ok {
		deltas := findIamPolicyDeltas(replaced.Policy, iamPolicyMessage.Policy)
		p, err := convertToProtoAny(deltas)
		if err != nil {
			slog.Warn("audit: failed to convert to anypb.Any")
		}
		setServiceData(p)
	}

	iamPolicy, err := convertToV1IamPolicy(iamPolicyMessage)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(iamPolicy), nil
}

type bindMapKey struct {
	User string
	Role string
}

type condMap map[string]bool

func findIamPolicyDeltas(oriIamPolicy *storepb.IamPolicy, newIamPolicy *storepb.IamPolicy) []*v1pb.BindingDelta {
	var deltas []*v1pb.BindingDelta
	oriBindMap := make(map[bindMapKey]condMap)
	newBindMap := make(map[bindMapKey]condMap)

	// build map.
	for _, binding := range oriIamPolicy.Bindings {
		if binding.Condition == nil {
			continue
		}
		for _, mem := range binding.Members {
			key := bindMapKey{
				User: mem,
				Role: binding.Role,
			}

			exprBytes, err := protojson.Marshal(binding.Condition)
			if err != nil {
				return nil
			}
			expr := string(exprBytes)
			if condMap, ok := oriBindMap[key]; ok && condMap != nil {
				if _, ok := condMap[expr]; ok {
					continue
				}
				oriBindMap[key][expr] = true
				continue
			}
			condMap := make(condMap)
			condMap[expr] = true
			oriBindMap[key] = condMap
		}
	}

	// find added items.
	for _, binding := range newIamPolicy.Bindings {
		for _, mem := range binding.Members {
			key := bindMapKey{
				User: mem,
				Role: binding.Role,
			}
			exprBytes, err := protojson.Marshal(binding.Condition)
			if err != nil {
				return nil
			}
			expr := string(exprBytes)

			// ensure the array is unique.
			if condMap, ok := newBindMap[key]; ok && condMap != nil {
				if _, ok := condMap[expr]; ok {
					continue
				}
			}
			tmpCondMap := make(condMap)
			tmpCondMap[expr] = true
			newBindMap[key] = tmpCondMap

			if condMap, ok := oriBindMap[key]; ok && condMap != nil {
				if _, ok := condMap[expr]; ok {
					delete(oriBindMap[key], expr)
					continue
				}
			}
			deltas = append(deltas, &v1pb.BindingDelta{
				Action:    v1pb.BindingDelta_ADD,
				Member:    mem,
				Role:      binding.Role,
				Condition: binding.Condition,
			})
		}
	}

	// find removed items.
	for bindMapKey, condMap := range oriBindMap {
		for cond := range condMap {
			expr := &expr.Expr{}
			if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(cond), expr); err != nil {
				return nil
			}
			deltas = append(deltas, &v1pb.BindingDelta{
				Action:    v1pb.BindingDelta_REMOVE,
				Member:    bindMapKey.User,
				Role:      bindMapKey.Role,
				Condition: expr,
			})
		}
	}

	return deltas
}

// AddWebhook adds a webhook to a given project.
func (s *ProjectService) AddWebhook(ctx context.Context, req *connect.Request[v1pb.AddWebhookRequest]) (*connect.Response[v1pb.Project], error) {
	projectID, err := common.GetProjectID(req.Msg.Project)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", req.Msg.Project))
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", req.Msg.Project))
	}

	if _, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, err
	}

	create, err := convertToStoreProjectWebhookMessage(req.Msg.Webhook)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// Validate webhook URL against allowed domains
	if err := webhookplugin.ValidateWebhookURL(create.Payload.GetType(), create.Payload.GetUrl()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid webhook URL"))
	}

	if _, err := s.store.CreateProjectWebhook(ctx, project.ResourceID, create); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	project, err = s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

// UpdateWebhook updates a webhook.
func (s *ProjectService) UpdateWebhook(ctx context.Context, req *connect.Request[v1pb.UpdateWebhookRequest]) (*connect.Response[v1pb.Project], error) {
	projectID, webhookID, err := common.GetProjectIDWebhookID(req.Msg.Webhook.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", projectID))
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", projectID))
	}

	if _, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, err
	}

	webhook, err := s.store.GetProjectWebhook(ctx, &store.FindProjectWebhookMessage{
		ProjectID:  &project.ResourceID,
		ResourceID: &webhookID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if webhook == nil {
		if req.Msg.AllowMissing {
			// When allow_missing is true and webhook doesn't exist, create a new one
			// Call AddWebhook instead since we're creating a new webhook
			return s.AddWebhook(ctx, connect.NewRequest(&v1pb.AddWebhookRequest{
				Project: fmt.Sprintf("projects/%s", project.ResourceID),
				Webhook: req.Msg.Webhook,
			}))
		}
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("webhook %q not found", webhookID))
	}

	// Start with existing webhook payload
	// nolint:revive
	updatedPayload := proto.Clone(webhook.Payload).(*storepb.ProjectWebhook)

	for _, path := range req.Msg.UpdateMask.Paths {
		switch path {
		case "type":
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("type cannot be updated"))
		case "title":
			updatedPayload.Title = req.Msg.Webhook.Title
		case "url":
			updatedPayload.Url = req.Msg.Webhook.Url
			// Validate webhook URL against allowed domains
			if err := webhookplugin.ValidateWebhookURL(updatedPayload.Type, updatedPayload.Url); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid webhook URL"))
			}
		case "notification_type":
			types, err := convertToStoreActivityTypes(req.Msg.Webhook.NotificationTypes)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			if len(types) == 0 {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("notification types should not be empty"))
			}
			updatedPayload.Activities = types
		case "direct_message":
			updatedPayload.DirectMessage = req.Msg.Webhook.DirectMessage
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid field %q", path))
		}
	}

	update := &store.UpdateProjectWebhookMessage{
		Payload: updatedPayload,
	}

	if _, err := s.store.UpdateProjectWebhook(ctx, webhook.ResourceID, update); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	project, err = s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

// RemoveWebhook removes a webhook from a given project.
func (s *ProjectService) RemoveWebhook(ctx context.Context, req *connect.Request[v1pb.RemoveWebhookRequest]) (*connect.Response[v1pb.Project], error) {
	projectID, webhookID, err := common.GetProjectIDWebhookID(req.Msg.Webhook.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", webhookID))
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", projectID))
	}

	webhook, err := s.store.GetProjectWebhook(ctx, &store.FindProjectWebhookMessage{
		ProjectID:  &project.ResourceID,
		ResourceID: &webhookID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if webhook == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("webhook %q not found", webhookID))
	}

	if err := s.store.DeleteProjectWebhook(ctx, webhook.ResourceID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	project, err = s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  workspaceID,
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.projectResponse(ctx, project)
}

// storedWebhookURL reads back the URL of a saved webhook, for the one caller
// that needs it: TestWebhook, when the client has no URL to send because the
// read path does not return one. The URL is used to post the test notification
// and is never returned, and the caller already holds bb.projects.update on the
// project, which is what it takes to set that URL in the first place.
//
// The webhook has to belong to the project the request named. The ACL runs
// against that project, so without this check a caller holding the permission
// on one project could make the server post through another project's webhook.
func (s *ProjectService) storedWebhookURL(ctx context.Context, projectID, webhookName string) (string, error) {
	nameProjectID, webhookID, err := common.GetProjectIDWebhookID(webhookName)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid webhook name"))
	}
	if nameProjectID != projectID {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.Errorf("webhook %q does not belong to project %q", webhookName, projectID))
	}
	webhook, err := s.store.GetProjectWebhook(ctx, &store.FindProjectWebhookMessage{
		ProjectID:  &projectID,
		ResourceID: &webhookID,
	})
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, err)
	}
	if webhook == nil {
		return "", connect.NewError(connect.CodeNotFound, errors.Errorf("webhook %q not found", webhookID))
	}
	return webhook.Payload.GetUrl(), nil
}

// TestWebhook tests a webhook.
func (s *ProjectService) TestWebhook(ctx context.Context, req *connect.Request[v1pb.TestWebhookRequest]) (*connect.Response[v1pb.TestWebhookResponse], error) {
	externalURL, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}

	projectID, err := common.GetProjectID(req.Msg.Project)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", req.Msg.Project))
	}
	if project.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q has been deleted", req.Msg.Project))
	}

	webhook, err := convertToStoreProjectWebhookMessage(req.Msg.Webhook)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// Reads leave a saved webhook's URL empty, so a client testing one cannot
	// send the real URL: it never had it. An empty URL on a request that names
	// a webhook means "the one already stored", and that is what gets posted
	// to. Testing a URL the caller typed still works unchanged, which is what
	// the create form does.
	urlFromStore := false
	if webhook.Payload.GetUrl() == "" && req.Msg.Webhook.GetName() != "" {
		storedURL, err := s.storedWebhookURL(ctx, project.ResourceID, req.Msg.Webhook.GetName())
		if err != nil {
			return nil, err
		}
		webhook.Payload.Url = storedURL
		urlFromStore = true
	}

	// Validate webhook URL against allowed domains
	if err := webhookplugin.ValidateWebhookURL(webhook.Payload.GetType(), webhook.Payload.GetUrl()); err != nil {
		if urlFromStore {
			// The validator withholds the URL but names its hostname, and the
			// caller chose the type it was validated against, so echoing that
			// message would let anyone read a stored webhook's host back by
			// testing it as the wrong type. For a Teams webhook that host is
			// per-customer. The type is the actionable half and the only half
			// they supplied.
			return nil, connect.NewError(connect.CodeInvalidArgument,
				errors.Errorf("the stored webhook URL is not a valid %s webhook URL", webhook.Payload.GetType()))
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid webhook URL"))
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}

	userMessage, err := s.store.GetUserByEmail(ctx, user.Email)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get user"))
	}
	if userMessage == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found for email %q", user.Email))
	}

	resp := &v1pb.TestWebhookResponse{}
	err = webhookplugin.Post(
		webhook.Payload.GetType(),
		webhookplugin.Context{
			URL:         webhook.Payload.GetUrl(),
			Level:       webhookplugin.WebhookInfo,
			EventType:   storepb.Activity_ISSUE_CREATED.String(),
			Title:       fmt.Sprintf("Test webhook %q", webhook.Payload.GetTitle()),
			TitleZh:     fmt.Sprintf("测试 webhook %q", webhook.Payload.GetTitle()),
			Description: "This is a test",
			Link:        fmt.Sprintf("%s/projects/%s/webhooks/%s", externalURL, project.ResourceID, fmt.Sprintf("%s-%s", slug.Make(webhook.Payload.GetTitle()), webhook.ResourceID)),
			ActorName:   userMessage.Name,
			ActorEmail:  userMessage.Email,
			Issue: &webhookplugin.Issue{
				Name:        "Test issue",
				Description: "This is a test issue",
				Creator: webhookplugin.Creator{
					Name:  userMessage.Name,
					Email: userMessage.Email,
				},
			},

			Project: &webhookplugin.Project{
				Name:  common.FormatProject(project.ResourceID),
				Title: project.Title,
			},
		},
	)
	if err != nil {
		// Most posters wrap their failure with the URL they posted to, and this
		// response is the one place that error reaches a caller. A caller who
		// typed the URL gets the message in full; one testing a stored URL gets
		// the status code and nothing else.
		if urlFromStore {
			resp.Error = storedWebhookDeliveryFailure(err)
		} else {
			resp.Error = err.Error()
		}
	}

	return connect.NewResponse(resp), nil
}

func (s *ProjectService) getProjectMessage(ctx context.Context, name string) (*store.ProjectMessage, error) {
	projectID, err := common.GetProjectID(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	find := &store.FindProjectMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ResourceID:  &projectID,
		ShowDeleted: true,
	}
	project, err := s.store.GetProject(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", name))
	}

	return project, nil
}

// convertToProjects converts the projects, loading their webhooks in one query.
func (s *ProjectService) convertToProjects(ctx context.Context, projects []*store.ProjectMessage) ([]*v1pb.Project, error) {
	// An empty ProjectIDs would match every webhook.
	if len(projects) == 0 {
		return nil, nil
	}
	var projectIDs []string
	for _, project := range projects {
		projectIDs = append(projectIDs, project.ResourceID)
	}
	webhooks, err := s.store.ListProjectWebhooks(ctx, &store.FindProjectWebhookMessage{ProjectIDs: projectIDs})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list project webhooks"))
	}
	webhooksByProject := make(map[string][]*store.ProjectWebhookMessage)
	for _, webhook := range webhooks {
		webhooksByProject[webhook.ProjectID] = append(webhooksByProject[webhook.ProjectID], webhook)
	}
	var v1Projects []*v1pb.Project
	for _, project := range projects {
		v1Projects = append(v1Projects, convertToProject(project, webhooksByProject[project.ResourceID]))
	}
	return v1Projects, nil
}

func (s *ProjectService) projectResponse(ctx context.Context, project *store.ProjectMessage) (*connect.Response[v1pb.Project], error) {
	v1Projects, err := s.convertToProjects(ctx, []*store.ProjectMessage{project})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v1Projects[0]), nil
}

// bindingKey identifies a binding by its role and condition. A missing
// condition and an empty one are the same key, as the IAM policy converters
// store and return them.
type bindingKey struct {
	role        string
	title       string
	description string
	expression  string
}

func newBindingKey(role string, condition *expr.Expr) bindingKey {
	return bindingKey{
		role:        role,
		title:       condition.GetTitle(),
		description: condition.GetDescription(),
		expression:  condition.GetExpression(),
	}
}

// requestedIamPolicyEtag reads the etag the caller presented. GetIamPolicy
// returns the etag inside the policy, so a read-modify-write round-trips it
// there; the request field carries the same value for a caller that sets it
// explicitly. Either alone is honored, and an empty etag asks for no check at
// all. Two that disagree name two different reads, which no caller can mean.
func requestedIamPolicyEtag(msg *v1pb.SetIamPolicyRequest) (string, error) {
	policyEtag := msg.GetPolicy().GetEtag()
	if msg.Etag != "" && policyEtag != "" && msg.Etag != policyEtag {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.Errorf("request etag %q and policy etag %q disagree", msg.Etag, policyEtag))
	}
	if msg.Etag != "" {
		return msg.Etag, nil
	}
	return policyEtag, nil
}

// validateIAMPolicy checks what a SetIamPolicy request can be checked against
// before the write, and returns the check that compares it with the policy it
// replaces. The write runs that check under its row lock, since a policy read
// earlier can change before the write lands.
func validateIAMPolicy(
	ctx context.Context,
	stores *store.Store,
	allowAllUsers bool,
	msg *v1pb.SetIamPolicyRequest,
) (func(previous *storepb.IamPolicy) error, error) {
	if msg.Policy == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("IAM Policy is required"))
	}
	if len(msg.Policy.Bindings) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("IAM Binding is empty"))
	}

	workspaceProfileSetting, err := stores.GetWorkspaceProfileSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("failed to get workspace profile setting"))
	}
	var maximumRoleExpiration *durationpb.Duration
	if workspaceProfileSetting != nil {
		maximumRoleExpiration = workspaceProfileSetting.MaximumRoleExpiration
	}

	roleMessages, err := stores.ListRoles(ctx, &store.FindRoleMessage{Workspace: common.GetWorkspaceIDFromContext(ctx)})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list roles"))
	}

	return func(previous *storepb.IamPolicy) error {
		bindings, err := bindingsGainingMembers(msg.Policy.Bindings, previous, allowAllUsers)
		if err != nil {
			return err
		}
		return validateBindings(msg.Resource, bindings, roleMessages, maximumRoleExpiration)
	}, nil
}

// bindingsGainingMembers returns the bindings in request that gain a member
// over previous. A binding that gains none is not validated again, so a policy
// sent back as it was stored still saves after the rules tighten, and allUsers
// is refused only where it is added.
func bindingsGainingMembers(request []*v1pb.Binding, previous *storepb.IamPolicy, allowAllUsers bool) ([]*v1pb.Binding, error) {
	storedMembers := make(map[bindingKey]map[string]bool)
	for _, binding := range previous.GetBindings() {
		key := newBindingKey(binding.Role, binding.Condition)
		if storedMembers[key] == nil {
			storedMembers[key] = make(map[string]bool)
		}
		for _, member := range binding.Members {
			storedMembers[key][convertToV1MemberInBinding(member)] = true
		}
	}

	var gaining []*v1pb.Binding
	for _, binding := range request {
		stored := storedMembers[newBindingKey(binding.Role, binding.Condition)]
		var added []string
		for _, member := range binding.Members {
			if !stored[member] {
				added = append(added, member)
			}
		}
		if len(added) == 0 {
			continue
		}
		if !allowAllUsers && slices.Contains(added, common.AllUsers) {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				errors.New("allUsers is not allowed in workspace IAM policy in SaaS mode, add members explicitly"))
		}
		gaining = append(gaining, binding)
	}
	return gaining, nil
}

func validateBindings(
	parent string,
	bindings []*v1pb.Binding,
	roles []*store.RoleMessage,
	maximumRoleExpiration *durationpb.Duration,
) error {
	existingRoles := make(map[string]bool)
	for _, role := range roles {
		existingRoles[common.FormatRole(role.ResourceID)] = true
	}

	for _, binding := range bindings {
		if binding.Role == "" {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("IAM Binding role is required"))
		}
		if !existingRoles[binding.Role] {
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("IAM Binding role %s does not exist", binding.Role))
		}

		if !strings.HasPrefix(parent, common.ProjectNamePrefix) {
			continue
		}

		if _, err := common.ValidateProjectMemberCELExpr(binding.Condition); err != nil {
			return err
		}

		if binding.Role != fmt.Sprintf("roles/%s", store.ProjectOwnerRole) && maximumRoleExpiration != nil {
			// Only validate when maximumRoleExpiration is set and the role is not project owner.
			if err := validateExpirationInExpression(binding.GetCondition().GetExpression(), maximumRoleExpiration); err != nil {
				return connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to validate expiration for binding %v", binding.Role))
			}
		}
	}
	return nil
}

// validateExpirationInExpression validates the IAM policy expression.
// Currently only validate the following expression:
// * request.time < timestamp("2021-01-01T00:00:00Z")
//
// Other expressions will be ignored.
func validateExpirationInExpression(expr string, maximumExpiration *durationpb.Duration) error {
	if maximumExpiration == nil {
		return nil
	}
	if !strings.Contains(expr, "request.time") {
		return errors.Errorf("request.time is required")
	}
	e, err := cel.NewEnv()
	if err != nil {
		return errors.Wrap(err, "failed to create cel environment")
	}
	ast, iss := e.Parse(expr)
	if iss != nil {
		return errors.Wrap(iss.Err(), "failed to parse expression")
	}

	var validator func(expr celast.Expr) error

	validator = func(expr celast.Expr) error {
		switch expr.Kind() {
		case celast.CallKind:
			functionName := expr.AsCall().FunctionName()
			switch functionName {
			case "_||_":
				for _, arg := range expr.AsCall().Args() {
					err := validator(arg)
					if err != nil {
						return err
					}
				}
				return nil
			case "_&&_":
				for _, arg := range expr.AsCall().Args() {
					err := validator(arg)
					if err != nil {
						return err
					}
				}
				return nil
			// Only handle "request.time < timestamp("2021-01-01T00:00:00Z").
			case "_<_":
				var value string
				for _, arg := range expr.AsCall().Args() {
					switch arg.Kind() {
					case celast.SelectKind:
						variable := fmt.Sprintf("%s.%s", arg.AsSelect().Operand().AsIdent(), arg.AsSelect().FieldName())
						if variable != "request.time" {
							return errors.Errorf("unexpected variable %v", variable)
						}
					case celast.CallKind:
						functionName := arg.AsCall().FunctionName()
						if functionName != "timestamp" {
							return errors.Errorf("unexpected function %v", functionName)
						}
						if len(arg.AsCall().Args()) != 1 {
							return errors.Errorf("unexpected number of arguments %d", len(arg.AsCall().Args()))
						}
						valueArg := arg.AsCall().Args()[0]
						if valueArg.Kind() != celast.LiteralKind {
							return errors.Errorf("unexpected argument kind %v", valueArg.Kind())
						}
						lit, ok := valueArg.AsLiteral().Value().(string)
						if !ok {
							return errors.Errorf("expect string, got %T, hint: filter literals should be string", arg.AsLiteral().Value())
						}
						value = lit
					default:
						// Other arg kinds
					}
				}

				t, err := time.Parse(time.RFC3339, value)
				if err != nil {
					return errors.Errorf("failed to parse time %v, error: %v", value, err)
				}
				maxExpirationTime := time.Now().Add(maximumExpiration.AsDuration())
				if t.After(maxExpirationTime) {
					return errors.Errorf("time %s exceeds maximum role expiration %s", t.Format(time.DateTime), maxExpirationTime.Format(time.DateTime))
				}
				return nil
			default:
				// Ignore other functions.
				return nil
			}
		default:
			// Ignore other kinds.
			return nil
		}
	}

	return validator(ast.NativeRep().Expr())
}

func validateMember(member string) error {
	if member == common.AllUsers {
		return nil
	}

	validPrefixes := []string{
		common.UserBindingPrefix,
		common.GroupBindingPrefix,
		common.ServiceAccountBindingPrefix,
		common.WorkloadIdentityBindingPrefix,
	}
	for _, prefix := range validPrefixes {
		if strings.HasPrefix(member, prefix) && len(member[len(prefix):]) > 0 {
			return nil
		}
	}
	return errors.Errorf("invalid member %s", member)
}

func validateIssueLabels(labels []*v1pb.Label) error {
	for _, label := range labels {
		if label.Color != nil && !isOpaqueColor(label.Color) {
			return errors.Errorf("issue label %q color invalid", label.Value)
		}
	}
	return nil
}

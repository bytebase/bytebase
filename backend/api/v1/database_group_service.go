package v1

import (
	"context"
	"fmt"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// DatabaseGroupService implements the database group service.
type DatabaseGroupService struct {
	v1connect.UnimplementedDatabaseGroupServiceHandler
	store          *store.Store
	licenseService *enterprise.LicenseService
}

// NewDatabaseGroupService creates a new DatabaseGroupService.
func NewDatabaseGroupService(store *store.Store, licenseService *enterprise.LicenseService) *DatabaseGroupService {
	return &DatabaseGroupService{
		store:          store,
		licenseService: licenseService,
	}
}

// CreateDatabaseGroup creates a database group.
func (s *DatabaseGroupService) CreateDatabaseGroup(ctx context.Context, req *v1pb.CreateDatabaseGroupRequest) (*v1pb.DatabaseGroup, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATABASE_GROUPS); err != nil {
		return nil, featureAccessError(err)
	}
	projectResourceID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", req.Parent)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q has been deleted", req.Parent)
	}

	if !common.IsValidResourceID(req.DatabaseGroupId) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid database group id %q", req.DatabaseGroupId)
	}
	if req.DatabaseGroup.Title == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "database group database placeholder is required")
	}
	if req.DatabaseGroup.DatabaseExpr == nil || req.DatabaseGroup.DatabaseExpr.Expression == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "database group database expression is required")
	}
	if _, err := common.ValidateGroupCELExpr(req.DatabaseGroup.DatabaseExpr.Expression); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid database group expression: %v", err).WithCause(err)
	}

	storeDatabaseGroup := &store.DatabaseGroupMessage{
		ResourceID: req.DatabaseGroupId,
		ProjectID:  project.ResourceID,
		Title:      req.DatabaseGroup.Title,
		Expression: req.DatabaseGroup.DatabaseExpr,
	}
	if req.ValidateOnly {
		result, err := convertStoreToV1DatabaseGroupWithView(ctx, s.store, storeDatabaseGroup, projectResourceID, v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL)
		if err != nil {
			return nil, err
		}
		return result, nil
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	databaseGroup, err := s.store.CreateDatabaseGroup(ctx, storeDatabaseGroup)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	result, err := convertStoreToV1DatabaseGroupWithView(ctx, s.store, databaseGroup, projectResourceID, v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateDatabaseGroup updates a database group.
func (s *DatabaseGroupService) UpdateDatabaseGroup(ctx context.Context, req *v1pb.UpdateDatabaseGroupRequest) (*v1pb.DatabaseGroup, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATABASE_GROUPS); err != nil {
		return nil, featureAccessError(err)
	}
	projectResourceID, databaseGroupResourceID, err := common.GetProjectIDDatabaseGroupID(req.DatabaseGroup.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectResourceID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q has been deleted", projectResourceID)
	}

	existedDatabaseGroup, err := s.store.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: []string{project.ResourceID},
		ResourceID: &databaseGroupResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if existedDatabaseGroup == nil {
		if req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			return s.CreateDatabaseGroup(ctx, &v1pb.CreateDatabaseGroupRequest{
				Parent:          common.FormatProject(project.ResourceID),
				DatabaseGroupId: databaseGroupResourceID,
				DatabaseGroup:   req.DatabaseGroup,
			})
		}
		return nil, connect.Errorf(connect.CodeNotFound, "database group %q not found", databaseGroupResourceID)
	}

	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}
	updateDatabaseGroup := store.UpdateDatabaseGroupMessage{
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.GetPaths(), func(previous *store.DatabaseGroupMessage) proto.Message {
			return &v1pb.DatabaseGroup{Name: req.DatabaseGroup.Name, Title: previous.Title, DatabaseExpr: previous.Expression}
		}),
	}
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "title":
			if req.DatabaseGroup.Title == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, "database group database placeholder is required")
			}
			updateDatabaseGroup.Title = &req.DatabaseGroup.Title
		case "database_expr":
			if req.DatabaseGroup.DatabaseExpr == nil || req.DatabaseGroup.DatabaseExpr.Expression == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, "database group expr is required")
			}
			if _, err := common.ValidateGroupCELExpr(req.DatabaseGroup.DatabaseExpr.Expression); err != nil {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid database group expression: %v", err).WithCause(err)
			}
			updateDatabaseGroup.Expression = req.DatabaseGroup.DatabaseExpr
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported path: %q", path)
		}
	}
	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	databaseGroup, err := s.store.UpdateDatabaseGroup(ctx, existedDatabaseGroup.ProjectID, existedDatabaseGroup.ResourceID, &updateDatabaseGroup)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error { return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err) })
	}
	result, err := convertStoreToV1DatabaseGroupWithView(ctx, s.store, databaseGroup, projectResourceID, v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteDatabaseGroup deletes a database group.
func (s *DatabaseGroupService) DeleteDatabaseGroup(ctx context.Context, req *v1pb.DeleteDatabaseGroupRequest) (*emptypb.Empty, error) {
	projectResourceID, databaseGroupResourceID, err := common.GetProjectIDDatabaseGroupID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectResourceID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q has been deleted", projectResourceID)
	}
	existedDatabaseGroup, err := s.store.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: []string{project.ResourceID},
		ResourceID: &databaseGroupResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if existedDatabaseGroup == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "database group %q not found", databaseGroupResourceID)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	err = s.store.DeleteDatabaseGroup(ctx, existedDatabaseGroup.ProjectID, existedDatabaseGroup.ResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

// ListDatabaseGroups lists database groups.
func (s *DatabaseGroupService) ListDatabaseGroups(ctx context.Context, req *v1pb.ListDatabaseGroupsRequest) (*v1pb.ListDatabaseGroupsResponse, error) {
	projectResourceID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectResourceID)
	}

	databaseGroups, err := s.store.ListDatabaseGroups(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: []string{project.ResourceID},
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list database groups: %v", err).WithCause(err)
	}

	var allProjectDatabases []*store.DatabaseMessage
	if req.View == v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL {
		allProjectDatabases, err = s.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: &projectResourceID})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
	}

	var apiDatabaseGroups []*v1pb.DatabaseGroup
	for _, databaseGroup := range databaseGroups {
		group, err := convertStoreToV1DatabaseGroup(ctx, databaseGroup, projectResourceID, allProjectDatabases)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to convert database group %q: %v", databaseGroup.ResourceID, err).WithCause(err)
		}
		apiDatabaseGroups = append(apiDatabaseGroups, group)
	}
	return &v1pb.ListDatabaseGroupsResponse{
		DatabaseGroups: apiDatabaseGroups,
	}, nil
}

// GetDatabaseGroup gets a database group.
func (s *DatabaseGroupService) GetDatabaseGroup(ctx context.Context, req *v1pb.GetDatabaseGroupRequest) (*v1pb.DatabaseGroup, error) {
	result, err := getDatabaseGroupByName(ctx, s.store, req.Name, req.View)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func getDatabaseGroupByName(ctx context.Context, stores *store.Store, databaseGroupName string, view v1pb.DatabaseGroupView) (*v1pb.DatabaseGroup, error) {
	projectResourceID, databaseGroupResourceID, err := common.GetProjectIDDatabaseGroupID(databaseGroupName)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	project, err := stores.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectResourceID)
	}
	databaseGroup, err := stores.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: []string{project.ResourceID},
		ResourceID: &databaseGroupResourceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if databaseGroup == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "database group %q not found", databaseGroupResourceID)
	}
	return convertStoreToV1DatabaseGroupWithView(ctx, stores, databaseGroup, projectResourceID, view)
}

func convertStoreToV1DatabaseGroupWithView(ctx context.Context, stores *store.Store, databaseGroup *store.DatabaseGroupMessage, projectResourceID string, view v1pb.DatabaseGroupView) (*v1pb.DatabaseGroup, error) {
	var allProjectDatabases []*store.DatabaseMessage
	if view == v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL {
		databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: &projectResourceID})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		allProjectDatabases = databases
	}

	return convertStoreToV1DatabaseGroup(ctx, databaseGroup, projectResourceID, allProjectDatabases)
}

func convertStoreToV1DatabaseGroup(
	ctx context.Context,
	databaseGroup *store.DatabaseGroupMessage,
	projectResourceID string,
	databases []*store.DatabaseMessage,
) (*v1pb.DatabaseGroup, error) {
	ret := &v1pb.DatabaseGroup{
		Name:         fmt.Sprintf("%s/%s%s", common.FormatProject(projectResourceID), common.DatabaseGroupNamePrefix, databaseGroup.ResourceID),
		Title:        databaseGroup.Title,
		DatabaseExpr: databaseGroup.Expression,
	}

	matches, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, databaseGroup, databases)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get matched databases for group %v with error: %v", ret.Name, err.Error())
	}
	for _, database := range matches {
		ret.MatchedDatabases = append(ret.MatchedDatabases, &v1pb.DatabaseGroup_Database{
			Name: database.ResourceName(),
		})
	}
	return ret, nil
}

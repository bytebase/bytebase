package v1

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	celoverloads "github.com/google/cel-go/common/overloads"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

// DatabaseService implements the database service.
type DatabaseService struct {
	v1connect.UnimplementedDatabaseServiceHandler
	store          *store.Store
	schemaSyncer   *schemasync.Syncer
	profile        *config.Profile
	iamManager     *iam.Manager
	licenseService *enterprise.LicenseService
}

// NewDatabaseService creates a new DatabaseService.
func NewDatabaseService(store *store.Store, schemaSyncer *schemasync.Syncer, profile *config.Profile, iamManager *iam.Manager, licenseService *enterprise.LicenseService) *DatabaseService {
	return &DatabaseService{
		store:          store,
		schemaSyncer:   schemaSyncer,
		profile:        profile,
		iamManager:     iamManager,
		licenseService: licenseService,
	}
}

func formatDatabaseResourceName(instance *store.InstanceMessage, database *store.DatabaseMessage) string {
	if instance.ProjectID != nil {
		return common.FormatProjectDatabase(*instance.ProjectID, database.InstanceID, database.DatabaseName)
	}
	return common.FormatDatabase(database.InstanceID, database.DatabaseName)
}

func (s *DatabaseService) getInstanceForDatabaseResource(ctx context.Context, projectID *string, instanceID string) (*store.InstanceMessage, error) {
	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &instanceID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get instance")
	}
	if instance == nil {
		return nil, errors.Errorf("instance %q not found", instanceID)
	}
	if err := validateInstanceOwner(projectID, instanceID, instance.ProjectID); err != nil {
		return nil, err
	}
	if err := ensureProjectInstanceIsActive(ctx, s.store, instance); err != nil {
		return nil, err
	}
	return instance, nil
}

// validateInstanceOwner checks that a resource name addresses the instance through the project that owns it, if any.
func validateInstanceOwner(projectID *string, instanceID string, ownerProjectID *string) error {
	if projectID == nil && ownerProjectID != nil {
		return errors.Errorf("instance %q must be addressed through its project", instanceID)
	}
	if projectID != nil && (ownerProjectID == nil || *projectID != *ownerProjectID) {
		return errors.Errorf("project in database resource name does not own instance %q", instanceID)
	}
	return nil
}

func (s *DatabaseService) findDatabaseForResource(
	ctx context.Context,
	projectID *string,
	instanceID,
	databaseID string,
	showDeleted bool,
) (*store.DatabaseMessage, *store.InstanceMessage, error) {
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &instanceID,
		DatabaseName: &databaseID,
		ShowDeleted:  showDeleted,
	})
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to get database")
	}
	if database == nil {
		return nil, nil, nil
	}
	instance, err := s.getInstanceForDatabaseResource(ctx, projectID, instanceID)
	if err != nil {
		return nil, nil, err
	}
	return database, instance, nil
}

// validateDatabaseOwner checks the owner of the database's instance as
// findDatabaseForResource does. It reads each project once: activeProjects
// records the ones already checked.
func (s *DatabaseService) validateDatabaseOwner(ctx context.Context, projectID *string, database *store.DatabaseMessage, activeProjects map[string]bool) error {
	if err := validateInstanceOwner(projectID, database.InstanceID, database.InstanceProjectID); err != nil {
		return err
	}
	if projectID == nil || activeProjects[*projectID] {
		return nil
	}
	if err := ensureProjectIsActive(ctx, s.store, *projectID); err != nil {
		return err
	}
	activeProjects[*projectID] = true
	return nil
}

// listDatabasesByName reads the named databases in one query. Malformed names
// and missing databases have no entry.
func listDatabasesByName(ctx context.Context, stores *store.Store, names []string, showDeleted bool) (map[store.DatabaseKey]*store.DatabaseMessage, error) {
	keys := []store.DatabaseKey{}
	for _, name := range names {
		if _, instanceID, databaseID, err := common.GetDatabaseResourceName(name); err == nil {
			keys = append(keys, store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseID})
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		Keys:        &keys,
		ShowDeleted: showDeleted,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get databases")
	}
	databaseByKey := map[store.DatabaseKey]*store.DatabaseMessage{}
	for _, database := range databases {
		databaseByKey[store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = database
	}
	return databaseByKey, nil
}

// listDatabaseInstances reads the instance of every database in one query, keyed by instance ID.
func listDatabaseInstances(ctx context.Context, stores *store.Store, databases []*store.DatabaseMessage) (map[string]*store.InstanceMessage, error) {
	instanceIDs := []string{}
	for _, database := range databases {
		instanceIDs = append(instanceIDs, database.InstanceID)
	}
	instances, err := stores.ListInstances(ctx, &store.FindInstanceMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ResourceIDs: &instanceIDs,
		ShowDeleted: true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list instances")
	}
	instanceByID := map[string]*store.InstanceMessage{}
	for _, instance := range instances {
		instanceByID[instance.ResourceID] = instance
	}
	for _, instanceID := range instanceIDs {
		if instanceByID[instanceID] == nil {
			return nil, errors.Errorf("instance %q not found", instanceID)
		}
	}
	return instanceByID, nil
}

// GetDatabase gets a database.
func (s *DatabaseService) GetDatabase(ctx context.Context, req *connect.Request[v1pb.GetDatabaseRequest]) (*connect.Response[v1pb.Database], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(req.Msg.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Name))
	}
	databaseMessage, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if databaseMessage == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Name))
	}
	activated := s.licenseService.InstanceActivation(ctx, common.GetWorkspaceIDFromContext(ctx))
	return connect.NewResponse(convertToDatabase(databaseMessage, instance, activated)), nil
}

type databaseParent struct {
	projectID  *string
	instanceID *string
}

func (s *DatabaseService) parseDatabaseParent(ctx context.Context, parent string, allowProjectOnly bool) (*databaseParent, error) {
	if parent == "-" {
		return &databaseParent{}, nil
	}
	if projectID, instanceID, err := common.GetProjectIDInstanceID(parent); err == nil {
		if _, err := s.getInstanceForDatabaseResource(ctx, &projectID, instanceID); err != nil {
			return nil, err
		}
		return &databaseParent{projectID: &projectID, instanceID: &instanceID}, nil
	}
	if instanceID, err := common.GetInstanceID(parent); err == nil {
		if _, err := s.getInstanceForDatabaseResource(ctx, nil, instanceID); err != nil {
			return nil, err
		}
		return &databaseParent{instanceID: &instanceID}, nil
	}
	if allowProjectOnly {
		if projectID, err := common.GetProjectID(parent); err == nil {
			return &databaseParent{projectID: &projectID}, nil
		}
	}
	return nil, errors.Errorf("invalid parent %q", parent)
}

func validateDatabaseParent(projectID *string, instanceID, databaseID string, database *store.DatabaseMessage, parent *databaseParent) error {
	if parent.instanceID != nil && instanceID != *parent.instanceID {
		return errors.Errorf("database %q does not belong to parent instance", databaseID)
	}
	if parent.projectID != nil {
		if projectID != nil && *projectID != *parent.projectID {
			return errors.Errorf("database %q does not belong to parent project", databaseID)
		}
		if database.ProjectID != *parent.projectID {
			return errors.Errorf("database %q does not belong to parent project", databaseID)
		}
	}
	return nil
}

func (s *DatabaseService) BatchGetDatabases(ctx context.Context, req *connect.Request[v1pb.BatchGetDatabasesRequest]) (*connect.Response[v1pb.BatchGetDatabasesResponse], error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}

	parent, err := s.parseDatabaseParent(ctx, req.Msg.Parent, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	found, err := listDatabasesByName(ctx, s.store, req.Msg.Names, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	instances, err := listDatabaseInstances(ctx, s.store, slices.Collect(maps.Values(found)))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	databases := make([]*v1pb.Database, 0, len(req.Msg.Names))
	// The databases of one request usually share a project, so each project is checked once.
	granted, activeProjects := map[string]bool{}, map[string]bool{}
	activated := s.licenseService.InstanceActivation(ctx, common.GetWorkspaceIDFromContext(ctx))
	for _, name := range req.Msg.Names {
		projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", name))
		}
		databaseMessage := found[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseID}]
		if databaseMessage == nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", name))
		}
		if err := s.validateDatabaseOwner(ctx, projectID, databaseMessage, activeProjects); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if err := validateDatabaseParent(projectID, instanceID, databaseID, databaseMessage, parent); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if _, checked := granted[databaseMessage.ProjectID]; !checked {
			ok, err := s.iamManager.CheckPermission(ctx, permission.DatabasesGet, user, common.GetWorkspaceIDFromContext(ctx), databaseMessage.ProjectID)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err.Error()))
			}
			granted[databaseMessage.ProjectID] = ok
		}
		if !granted[databaseMessage.ProjectID] {
			// Same code and message as a missing database: a different one would
			// tell the caller a database exists in a project they cannot see. The
			// mark records the refusal the caller is not told about.
			common.SetPermissionDenied(ctx)
			return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", name))
		}
		databases = append(databases, convertToDatabase(databaseMessage, instances[instanceID], activated))
	}
	return connect.NewResponse(&v1pb.BatchGetDatabasesResponse{Databases: databases}), nil
}

func getVariableAndValueFromExpr(expr celast.Expr) (string, any) {
	var variable string
	var value any
	for _, arg := range expr.AsCall().Args() {
		switch arg.Kind() {
		case celast.IdentKind:
			variable = arg.AsIdent()
		case celast.SelectKind:
			// Handle member selection like "labels.environment"
			sel := arg.AsSelect()
			if sel.Operand().Kind() == celast.IdentKind {
				variable = fmt.Sprintf("%s.%s", sel.Operand().AsIdent(), sel.FieldName())
			}
		case celast.LiteralKind:
			value = arg.AsLiteral().Value()
		case celast.ListKind:
			list := []any{}
			for _, e := range arg.AsList().Elements() {
				if e.Kind() == celast.LiteralKind {
					list = append(list, e.AsLiteral().Value())
				}
			}
			value = list
		default:
		}
	}
	return variable, value
}

func getSubConditionFromExpr(expr celast.Expr, getFilter func(expr celast.Expr) (string, error), join string) (string, error) {
	var args []string
	for _, arg := range expr.AsCall().Args() {
		s, err := getFilter(arg)
		if err != nil {
			return "", err
		}
		args = append(args, "("+s+")")
	}
	return strings.Join(args, fmt.Sprintf(" %s ", join)), nil
}

// ListDatabases lists all databases.
func (s *DatabaseService) ListDatabases(ctx context.Context, req *connect.Request[v1pb.ListDatabasesRequest]) (*connect.Response[v1pb.ListDatabasesResponse], error) {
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

	find := &store.FindDatabaseMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ShowDeleted: req.Msg.ShowDeleted,
	}

	orderByKeys, err := store.GetDatabaseOrders(req.Msg.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.OrderByKeys = orderByKeys

	filterQ, err := store.GetListDatabaseFilter(common.GetWorkspaceIDFromContext(ctx), req.Msg.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	find.FilterQ = filterQ

	if projectID, instanceID, err := common.GetProjectIDInstanceID(req.Msg.Parent); err == nil {
		if _, err := s.getInstanceForDatabaseResource(ctx, &projectID, instanceID); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		ok, err := s.iamManager.CheckPermission(ctx, permission.InstancesGet, user, common.GetWorkspaceIDFromContext(ctx), projectID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err))
		}
		if !ok {
			return nil, permissionDeniedError(ctx, errors.Errorf("user does not have permission %q in %q", permission.InstancesGet, req.Msg.Parent))
		}
		find.InstanceID = &instanceID
	} else if projectID, err := common.GetProjectID(req.Msg.Parent); err == nil {
		project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
			Workspace:  common.GetWorkspaceIDFromContext(ctx),
			ResourceID: &projectID,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if project == nil || project.Deleted {
			return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", req.Msg.Parent))
		}
		ok, err := s.iamManager.CheckPermission(ctx, permission.DatabasesList, user, common.GetWorkspaceIDFromContext(ctx), projectID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err))
		}
		if !ok {
			return nil, permissionDeniedError(ctx, errors.Errorf("user does not have permission %q in %q", permission.DatabasesList, req.Msg.Parent))
		}
		find.ProjectID = &projectID
	} else if _, err := common.GetWorkspaceID(req.Msg.Parent); err == nil {
		ok, err := s.iamManager.CheckPermission(ctx, permission.DatabasesList, user, common.GetWorkspaceIDFromContext(ctx))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err.Error()))
		}
		if !ok {
			return nil, permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", permission.DatabasesList))
		}
	} else if instanceID, err := common.GetInstanceID(req.Msg.Parent); err == nil {
		if _, err := s.getInstanceForDatabaseResource(ctx, nil, instanceID); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		ok, err := s.iamManager.CheckPermission(ctx, permission.InstancesGet, user, common.GetWorkspaceIDFromContext(ctx))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err.Error()))
		}
		if !ok {
			return nil, permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", permission.InstancesGet))
		}
		find.InstanceID = &instanceID
	} else {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid parent %q", req.Msg.Parent))
	}

	databases, nextPageToken, err := s.listDatabasePage(ctx, find, offset)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.ListDatabasesResponse{
		Databases:     databases,
		NextPageToken: nextPageToken,
	}), nil
}

// SearchDatabases searches the databases of every project where the caller holds bb.databases.get.
func (s *DatabaseService) SearchDatabases(ctx context.Context, req *connect.Request[v1pb.SearchDatabasesRequest]) (*connect.Response[v1pb.SearchDatabasesResponse], error) {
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

	filterQ, err := store.GetListDatabaseFilter(common.GetWorkspaceIDFromContext(ctx), req.Msg.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// A search filters by the get permission, as Google's projects.search does, while ListDatabases checks bb.databases.list on its parent.
	projectIDs, err := getProjectIDsSearchFilter(ctx, user, permission.DatabasesGet, s.iamManager, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get projectIDs"))
	}

	databases, nextPageToken, err := s.listDatabasePage(ctx, &store.FindDatabaseMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		FilterQ:    filterQ,
		ProjectIDs: projectIDs,
	}, offset)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.SearchDatabasesResponse{
		Databases:     databases,
		NextPageToken: nextPageToken,
	}), nil
}

// listDatabasePage lists the page of find that offset names and converts it.
func (s *DatabaseService) listDatabasePage(ctx context.Context, find *store.FindDatabaseMessage, offset *pageOffset) ([]*v1pb.Database, string, error) {
	limitPlusOne := offset.limit + 1
	find.Limit = &limitPlusOne
	find.Offset = &offset.offset
	databaseMessages, err := s.store.ListDatabases(ctx, find)
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInternal, errors.Errorf("%v", err.Error()))
	}

	nextPageToken := ""
	if len(databaseMessages) == limitPlusOne {
		databaseMessages = databaseMessages[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, "", connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to marshal next page token"))
		}
	}

	instances, err := listDatabaseInstances(ctx, s.store, databaseMessages)
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to convert database"))
	}
	var databases []*v1pb.Database
	activated := s.licenseService.InstanceActivation(ctx, find.Workspace)
	for _, databaseMessage := range databaseMessages {
		databases = append(databases, convertToDatabase(databaseMessage, instances[databaseMessage.InstanceID], activated))
	}
	return databases, nextPageToken, nil
}

// UpdateDatabase updates a database.
func (s *DatabaseService) UpdateDatabase(ctx context.Context, req *connect.Request[v1pb.UpdateDatabaseRequest]) (*connect.Response[v1pb.Database], error) {
	if req.Msg.Database == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("database must be set"))
	}
	if len(req.Msg.GetUpdateMask().GetPaths()) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("update_mask must be set"))
	}

	projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(req.Msg.Database.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Database.Name))
	}
	databaseMessage, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if databaseMessage == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Database.Name))
	}
	if databaseMessage.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q was deleted", req.Msg.Database.Name))
	}

	var project *store.ProjectMessage
	patch := &store.UpdateDatabaseMessage{
		InstanceID:   databaseMessage.InstanceID,
		DatabaseName: databaseMessage.DatabaseName,
	}
	for _, path := range req.Msg.UpdateMask.Paths {
		switch path {
		case "project":
			projectID, err := common.GetProjectID(req.Msg.Database.Project)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
			}
			project, err = s.store.GetProject(ctx, &store.FindProjectMessage{
				Workspace:   common.GetWorkspaceIDFromContext(ctx),
				ResourceID:  &projectID,
				ShowDeleted: true,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("%v", err.Error()))
			}
			if project == nil {
				return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %q not found", projectID))
			}
			if project.Deleted {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("project %q is deleted", projectID))
			}
			if instance.ProjectID != nil && project.ResourceID != *instance.ProjectID {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("database on project instance %q cannot move from project %q", instance.ResourceID, *instance.ProjectID))
			}
			patch.ProjectID = &project.ResourceID
		case "labels":
			patch.MetadataUpdates = append(patch.MetadataUpdates, func(dm *storepb.DatabaseMetadata) {
				dm.Labels = req.Msg.Database.Labels
			})
		case "environment":
			if req.Msg.Database.Environment != nil && *req.Msg.Database.Environment != "" {
				environmentID, err := common.GetEnvironmentID(*req.Msg.Database.Environment)
				if err != nil {
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
				}
				environment, err := s.store.GetEnvironmentByID(ctx, common.GetWorkspaceIDFromContext(ctx), environmentID)
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, errors.Errorf("%v", err.Error()))
				}
				if environment == nil {
					return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("environment %q not found", environmentID))
				}
				patch.EnvironmentID = &environmentID
			} else {
				patch.EnvironmentID = new("")
			}
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported update mask path %q", path))
		}
	}

	updatedDatabase, err := s.store.UpdateDatabase(ctx, patch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("%v", err.Error()))
	}

	activated := s.licenseService.InstanceActivation(ctx, common.GetWorkspaceIDFromContext(ctx))
	return connect.NewResponse(convertToDatabase(updatedDatabase, instance, activated)), nil
}

// SyncDatabase syncs the schema of a database.
func (s *DatabaseService) SyncDatabase(ctx context.Context, req *connect.Request[v1pb.SyncDatabaseRequest]) (*connect.Response[v1pb.SyncDatabaseResponse], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(req.Msg.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Name))
	}
	databaseMessage, _, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if databaseMessage == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Name))
	}
	if databaseMessage.Deleted {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q was deleted", req.Msg.Name))
	}
	if err := s.schemaSyncer.SyncDatabaseSchema(ctx, databaseMessage); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.SyncDatabaseResponse{}), nil
}

// BatchSyncDatabases sync multiply database asynchronously.
func (s *DatabaseService) BatchSyncDatabases(ctx context.Context, req *connect.Request[v1pb.BatchSyncDatabasesRequest]) (*connect.Response[v1pb.BatchSyncDatabasesResponse], error) {
	parent, err := s.parseDatabaseParent(ctx, req.Msg.Parent, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	found, err := listDatabasesByName(ctx, s.store, req.Msg.Names, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	activeProjects := map[string]bool{}
	databases := make([]*store.DatabaseMessage, 0, len(req.Msg.Names))
	for _, name := range req.Msg.Names {
		projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", name))
		}
		databaseMessage := found[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseID}]
		if databaseMessage == nil {
			continue
		}
		if err := s.validateDatabaseOwner(ctx, projectID, databaseMessage, activeProjects); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if err := validateDatabaseParent(projectID, instanceID, databaseID, databaseMessage, parent); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		databases = append(databases, databaseMessage)
	}
	for _, database := range databases {
		s.schemaSyncer.SyncDatabaseAsync(database)
	}
	return connect.NewResponse(&v1pb.BatchSyncDatabasesResponse{}), nil
}

// BatchUpdateDatabases updates databases in batch.
func (s *DatabaseService) BatchUpdateDatabases(ctx context.Context, req *connect.Request[v1pb.BatchUpdateDatabasesRequest]) (*connect.Response[v1pb.BatchUpdateDatabasesResponse], error) {
	parent, err := s.parseDatabaseParent(ctx, req.Msg.Parent, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	var names []string
	for _, updateReq := range req.Msg.GetRequests() {
		names = append(names, updateReq.GetDatabase().GetName())
	}
	found, err := listDatabasesByName(ctx, s.store, names, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	activeProjects := map[string]bool{}
	for _, updateReq := range req.Msg.GetRequests() {
		if updateReq.Database == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("database must be set"))
		}
		projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(updateReq.Database.Name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", updateReq.Database.Name))
		}
		database := found[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseID}]
		if database == nil {
			continue
		}
		if err := s.validateDatabaseOwner(ctx, projectID, database, activeProjects); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if err := validateDatabaseParent(projectID, instanceID, databaseID, database, parent); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	response := &v1pb.BatchUpdateDatabasesResponse{}
	for _, updateReq := range req.Msg.GetRequests() {
		updated, err := s.UpdateDatabase(ctx, connect.NewRequest(updateReq))
		if err != nil {
			return nil, err
		}
		response.Databases = append(response.Databases, updated.Msg)
	}
	return connect.NewResponse(response), nil
}

func getDatabaseMetadataFilter(filter string) (*metadataFilter, error) {
	if filter == "" {
		return nil, nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	var getFilter func(expr celast.Expr) error
	metaFilter := &metadataFilter{}

	getFilter = func(expr celast.Expr) error {
		switch expr.Kind() {
		case celast.CallKind:
			functionName := expr.AsCall().FunctionName()
			switch functionName {
			case celoperators.LogicalAnd:
				for _, arg := range expr.AsCall().Args() {
					if err := getFilter(arg); err != nil {
						return err
					}
				}
				return nil
			case celoverloads.Contains:
				variable := expr.AsCall().Target().AsIdent()
				if variable != "table" {
					return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupport variable %v", variable))
				}
				args := expr.AsCall().Args()
				if len(args) != 1 {
					return connect.NewError(connect.CodeInvalidArgument, errors.Errorf(`invalid args for %q`, variable))
				}
				value := args[0].AsLiteral().Value()
				strValue, ok := value.(string)
				if !ok {
					return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("expect string, got %T, hint: filter literals should be string", value))
				}
				metaFilter.table = &tableMetadataFilter{
					name:     strings.ToLower(strValue),
					wildcard: true,
				}
				return nil
			case celoperators.Equals:
				variable, value := getVariableAndValueFromExpr(expr)
				strValue, ok := value.(string)
				if !ok {
					return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unexpected string but found %q", value))
				}
				switch variable {
				case "schema":
					metaFilter.schema = new(strings.ToLower(strValue))
				case "table":
					metaFilter.table = &tableMetadataFilter{
						name: strings.ToLower(strValue),
					}
				default:
					return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupport variable %v", variable))
				}
				return nil
			default:
				return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unexpected function %v", functionName))
			}
		default:
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unexpected expr kind %v", expr.Kind()))
		}
	}

	if err := getFilter(ast.NativeRep().Expr()); err != nil {
		return nil, err
	}

	return metaFilter, nil
}

// getOrSyncDBSchema returns the stored schema of the database, synced first if
// there is none. Errors call the database name.
func (s *DatabaseService) getOrSyncDBSchema(ctx context.Context, database *store.DatabaseMessage, name string) (*store.DatabaseMetadata, error) {
	find := &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	}
	dbMetadata, err := s.store.GetDBSchema(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New(err.Error()))
	}
	if dbMetadata != nil {
		return dbMetadata, nil
	}
	if err := s.schemaSyncer.SyncDatabaseSchema(ctx, database); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to sync database schema for database %q, error %v", name, err))
	}
	dbMetadata, err = s.store.GetDBSchema(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New(err.Error()))
	}
	if dbMetadata == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database schema %q not found", name))
	}
	return dbMetadata, nil
}

// GetDatabaseMetadata gets the metadata of a database.
func (s *DatabaseService) GetDatabaseMetadata(ctx context.Context, req *connect.Request[v1pb.GetDatabaseMetadataRequest]) (*connect.Response[v1pb.DatabaseMetadata], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.Name, common.MetadataSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Name))
	}
	database, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Name))
	}
	dbMetadata, err := s.getOrSyncDBSchema(ctx, database, req.Msg.Name)
	if err != nil {
		return nil, err
	}

	filter, err := getDatabaseMetadataFilter(req.Msg.Filter)
	if err != nil {
		return nil, err
	}
	v1pbMetadata := convertStoreDatabaseMetadata(dbMetadata.GetProto(), filter, int(req.Msg.Limit))
	v1pbMetadata.Name = formatDatabaseResourceName(instance, database) + common.MetadataSuffix

	return connect.NewResponse(v1pbMetadata), nil
}

// GetDatabaseSchema gets the schema of a database.
func (s *DatabaseService) GetDatabaseSchema(ctx context.Context, req *connect.Request[v1pb.GetDatabaseSchemaRequest]) (*connect.Response[v1pb.DatabaseSchema], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.Name, common.SchemaSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
	}
	database, _, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", databaseID))
	}
	dbMetadata, err := s.getOrSyncDBSchema(ctx, database, databaseID)
	if err != nil {
		return nil, err
	}
	schemaString := string(dbMetadata.GetRawDump())
	return connect.NewResponse(&v1pb.DatabaseSchema{Schema: schemaString}), nil
}

// GetDatabaseSDLSchema gets the SDL schema of a database.
func (s *DatabaseService) GetDatabaseSDLSchema(ctx context.Context, req *connect.Request[v1pb.GetDatabaseSDLSchemaRequest]) (*connect.Response[v1pb.DatabaseSDLSchema], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.Name, common.SDLSchemaSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
	}

	database, _, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", databaseID))
	}
	dbMetadata, err := s.getOrSyncDBSchema(ctx, database, databaseID)
	if err != nil {
		return nil, err
	}

	metadata := dbMetadata.GetProto()
	if metadata == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("database metadata not found for database %q", databaseID))
	}

	if _, ok := parser.Capability[omnianalysis.SDLMigrator](database.Engine); !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("SDL schema export is not supported for engine %s", database.Engine))
	}

	format := req.Msg.Format
	if format == v1pb.GetDatabaseSDLSchemaRequest_SDL_FORMAT_UNSPECIFIED {
		format = v1pb.GetDatabaseSDLSchemaRequest_SINGLE_FILE
	}

	switch format {
	case v1pb.GetDatabaseSDLSchemaRequest_SINGLE_FILE:
		return s.getSingleFileSDL(database.Engine, dbMetadata)
	case v1pb.GetDatabaseSDLSchemaRequest_MULTI_FILE:
		return s.getMultiFileSDL(database.Engine, metadata)
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported SDL format: %v", format))
	}
}

// DiffSchema diff the database schema.
func (s *DatabaseService) DiffSchema(ctx context.Context, req *connect.Request[v1pb.DiffSchemaRequest]) (*connect.Response[v1pb.DiffSchemaResponse], error) {
	if err := s.validateDiffSchemaTargetProject(ctx, req.Msg); err != nil {
		return nil, err
	}

	instance, err := s.getDiffSchemaInstance(ctx, req.Msg)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get engine"))
	}

	// PG/CockroachDB/MySQL raw schema text still needs the omni SDL diff path. Metadata
	// targets such as changelogs use parser.DiffMigration's metadata path.
	if shouldDiffSchemaViaSDL(instance.Metadata.GetEngine(), req.Msg) {
		migrationSQL, err := s.diffSchemaViaSDL(ctx, req.Msg, instance)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to compute schema diff"))
		}
		return connect.NewResponse(&v1pb.DiffSchemaResponse{Diff: migrationSQL}), nil
	}

	// Metadata-backed diff path.
	sourceDBSchema, err := s.getSourceDBMetadata(ctx, req.Msg)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get source schema"))
	}
	targetDBSchema, err := s.getTargetDBMetadata(ctx, req.Msg)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get target schema"))
	}
	migrationSQL, err := parser.DiffMigration(instance.Metadata.GetEngine(), sourceDBSchema, targetDBSchema, instance.Metadata.GetVersion())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to compute schema diff"))
	}
	return connect.NewResponse(&v1pb.DiffSchemaResponse{Diff: migrationSQL}), nil
}

// DiffMetadata generates migration statements from the database's current
// schema (read from the store) to the given target metadata. The engine and
// object case sensitivity come from the database's instance.
func (s *DatabaseService) DiffMetadata(ctx context.Context, req *connect.Request[v1pb.DiffMetadataRequest]) (*connect.Response[v1pb.DiffMetadataResponse], error) {
	request := req.Msg
	if request.TargetMetadata == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("target_metadata is required"))
	}
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	_, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if instance == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("instance %q not found", instanceID))
	}
	engine := instance.Metadata.GetEngine()
	if !engines.Supports(engine, engines.DiffMetadata) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported engine: %v", engine))
	}

	sourceDBSchema, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: databaseID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database schema"))
	}
	if sourceDBSchema == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("schema not found for database %q; sync the database first", request.Name))
	}

	storeTargetMetadata := convertV1DatabaseMetadata(sourceDBSchema.GetProto(), request.TargetMetadata)
	targetDBSchema := store.NewDatabaseMetadata(storeTargetMetadata, nil, nil, engine, store.IsObjectCaseSensitive(instance))

	migrationSQL, err := parser.DiffMigration(engine, sourceDBSchema, targetDBSchema, instance.Metadata.GetVersion())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to compute diff between source and target schemas"))
	}

	return connect.NewResponse(&v1pb.DiffMetadataResponse{
		Diff: migrationSQL,
	}), nil
}

// validateDiffSchemaTargetProject confines the changelog target to the source's
// project. The ACL interceptor authorizes request.name only, so nothing else
// checks the changelog.
func (s *DatabaseService) validateDiffSchemaTargetProject(ctx context.Context, request *v1pb.DiffSchemaRequest) error {
	changelog := request.GetChangelog()
	if changelog == "" {
		return nil
	}
	source, err := s.getDiffSchemaDatabase(ctx, request.GetName())
	if err != nil {
		return err
	}
	if source == nil {
		return connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", request.GetName()))
	}
	target, err := s.getDiffSchemaDatabase(ctx, changelog)
	if err != nil {
		return err
	}
	return checkDiffSchemaTargetProject(source.ProjectID, target, changelog)
}

// checkDiffSchemaTargetProject confines a changelog target to the source
// database's project. The ACL interceptor authorizes request.name only, so without this
// a changelog under another project's database would hand over that project's
// schema. One error for a missing and a foreign changelog: a distinct one
// would confirm what lives in a project the caller cannot see.
func checkDiffSchemaTargetProject(projectID string, target *store.DatabaseMessage, changelog string) error {
	if target == nil || target.ProjectID != projectID {
		return connect.NewError(connect.CodeNotFound, errors.Errorf("changelog %q not found", changelog))
	}
	return nil
}

// getDiffSchemaDatabase resolves the database behind a DiffSchema name, which
// may name a database or one of its changelogs. Returns nil, not an error, when
// the database does not exist.
func (s *DatabaseService) getDiffSchemaDatabase(ctx context.Context, name string) (*store.DatabaseMessage, error) {
	// Not a "changelogs/" substring test: an instance or project may be named
	// `changelogs`. Segment counts make exactly one form parse.
	_, instanceID, databaseName, _, err := common.GetDatabaseChangelogResourceName(name)
	if err != nil {
		if _, instanceID, databaseName, err = common.GetDatabaseResourceName(name); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", name))
		}
	}
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &instanceID,
		DatabaseName: &databaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database %q", name))
	}
	return database, nil
}

// shouldDiffSchemaViaSDL reports whether a raw-schema-text DiffSchema target, detected by
// oneof presence, should take the omni SDL diff path, which only engines that export SDL
// have. Changelog targets fall through to the metadata diff.
func shouldDiffSchemaViaSDL(engine storepb.Engine, req *v1pb.DiffSchemaRequest) bool {
	if _, ok := parser.Capability[omnianalysis.SDLMigrator](engine); !ok {
		return false
	}
	_, ok := req.GetTarget().(*v1pb.DiffSchemaRequest_Schema)
	return ok
}

// diffSchemaViaSDL diffs against the request's schema text, where an empty text is an
// empty schema. MySQL rejects a server older than 8.0.
func (s *DatabaseService) diffSchemaViaSDL(ctx context.Context, req *v1pb.DiffSchemaRequest, instance *store.InstanceMessage) (string, error) {
	sourceMetadata, err := s.getSourceDBMetadata(ctx, req)
	if err != nil {
		return "", err
	}
	return parser.SDLMigration(instance.Metadata.GetEngine(), req.GetSchema(), sourceMetadata, instance.Metadata.GetVersion())
}

// getChangelogMetadata returns the schema a changelog recorded, or the
// database's current one if it recorded none.
func (s *DatabaseService) getChangelogMetadata(ctx context.Context, name string) (*store.DatabaseMetadata, error) {
	projectID, instanceID, databaseID, changelogID, err := common.GetDatabaseChangelogResourceName(name)
	if err != nil {
		return nil, err
	}
	instance, err := s.getInstanceForDatabaseResource(ctx, projectID, instanceID)
	if err != nil {
		return nil, err
	}
	changelog, err := s.store.GetChangelog(ctx, &store.FindChangelogMessage{
		InstanceID:   instanceID,
		DatabaseName: &databaseID,
		ResourceID:   &changelogID,
	})
	if err != nil {
		return nil, err
	}
	if changelog == nil {
		return nil, errors.Errorf("changelog %q not found", changelogID)
	}
	if changelog.SyncHistory == nil {
		return s.getStoredMetadata(ctx, instanceID, databaseID)
	}
	syncHistory, err := s.store.GetSyncHistory(ctx, *changelog.SyncHistory)
	if err != nil {
		return nil, err
	}
	if syncHistory == nil {
		return nil, errors.Errorf("sync history %s not found", *changelog.SyncHistory)
	}
	return store.NewDatabaseMetadata(
		syncHistory.Metadata,
		[]byte(syncHistory.Schema),
		&storepb.DatabaseConfig{},
		instance.Metadata.GetEngine(),
		store.IsObjectCaseSensitive(instance),
	), nil
}

func (s *DatabaseService) getStoredMetadata(ctx context.Context, instanceID, databaseID string) (*store.DatabaseMetadata, error) {
	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: databaseID,
	})
	if err != nil {
		return nil, err
	}
	if dbMetadata == nil {
		return nil, errors.Errorf("database schema not found for %s/%s", instanceID, databaseID)
	}
	return dbMetadata, nil
}

func (s *DatabaseService) getSourceDBMetadata(ctx context.Context, request *v1pb.DiffSchemaRequest) (*store.DatabaseMetadata, error) {
	if strings.Contains(request.Name, common.ChangelogPrefix) {
		return s.getChangelogMetadata(ctx, request.Name)
	}

	projectID, instanceID, databaseID, err := common.GetDatabaseResourceName(request.Name)
	if err != nil {
		return nil, err
	}
	if _, err := s.getInstanceForDatabaseResource(ctx, projectID, instanceID); err != nil {
		return nil, err
	}
	return s.getStoredMetadata(ctx, instanceID, databaseID)
}

func (s *DatabaseService) getTargetDBMetadata(ctx context.Context, request *v1pb.DiffSchemaRequest) (*store.DatabaseMetadata, error) {
	// If the change history id is set, use the schema of the change history as the target.
	if changelog := request.GetChangelog(); changelog != "" {
		return s.getChangelogMetadata(ctx, changelog)
	}

	// If schema is provided, we need to parse it using GetDatabaseMetadata
	schemaStr := request.GetSchema()
	if schemaStr != "" {
		instance, err := s.getDiffSchemaInstance(ctx, request)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get engine")
		}
		engine := instance.Metadata.GetEngine()

		// Parse the schema string into metadata
		metadata, err := parser.GetDatabaseMetadata(engine, schemaStr)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to parse target schema")
		}

		// Create DatabaseSchema from the parsed metadata
		return store.NewDatabaseMetadata(
			metadata,
			[]byte(schemaStr),
			&storepb.DatabaseConfig{},
			engine,
			store.IsObjectCaseSensitive(instance),
		), nil
	}

	return nil, errors.Errorf("must set the schema or change history id as the target")
}

// getDiffSchemaInstance returns the instance of the database or changelog the
// DiffSchema request names.
func (s *DatabaseService) getDiffSchemaInstance(ctx context.Context, request *v1pb.DiffSchemaRequest) (*store.InstanceMessage, error) {
	var projectID *string
	var instanceID string
	var err error
	if strings.Contains(request.Name, common.ChangelogPrefix) {
		projectID, instanceID, _, _, err = common.GetDatabaseChangelogResourceName(request.Name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
		}
	} else {
		projectID, instanceID, _, err = common.GetDatabaseResourceName(request.Name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%v", err.Error()))
		}
	}
	instance, err := s.getInstanceForDatabaseResource(ctx, projectID, instanceID)
	if err != nil {
		return nil, err
	}
	if instance == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("instance %q not found", instanceID))
	}

	return instance, nil
}

func convertToDatabase(database *store.DatabaseMessage, instance *store.InstanceMessage, activated func(*store.InstanceMessage) bool) *v1pb.Database {
	return &v1pb.Database{
		Name:                 formatDatabaseResourceName(instance, database),
		State:                convertDeletedToState(database.Deleted),
		SuccessfulSyncTime:   database.Metadata.GetLastSyncTime(),
		Project:              common.FormatProject(database.ProjectID),
		Environment:          buildEnvironmentName(database.EnvironmentID),
		EffectiveEnvironment: buildEnvironmentName(database.EffectiveEnvironmentID),
		Release:              database.Metadata.GetRelease(),
		Labels:               database.Metadata.Labels,
		InstanceResource:     convertToV1InstanceResource(instance, activated(instance)),
		BackupAvailable:      database.Metadata.GetBackupAvailable(),
		SyncStatus:           convertSyncStatus(database.Metadata.GetSyncStatus()),
		SyncError:            database.Metadata.GetSyncError(),
	}
}

func convertSyncStatus(status storepb.SyncStatus) v1pb.SyncStatus {
	switch status {
	case storepb.SyncStatus_SYNC_STATUS_OK:
		return v1pb.SyncStatus_OK
	case storepb.SyncStatus_SYNC_STATUS_FAILED:
		return v1pb.SyncStatus_FAILED
	default:
		return v1pb.SyncStatus_SYNC_STATUS_UNSPECIFIED
	}
}

type tableMetadataFilter struct {
	name     string
	wildcard bool
}

type metadataFilter struct {
	schema *string // exact match
	table  *tableMetadataFilter
}

func (s *DatabaseService) GetSchemaString(ctx context.Context, req *connect.Request[v1pb.GetSchemaStringRequest]) (*connect.Response[v1pb.GetSchemaStringResponse], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.Name, common.SchemaStringSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Name))
	}
	database, _, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Name))
	}
	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: databaseID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("Failed to get database schema: %v", err))
	}

	switch req.Msg.Type {
	case v1pb.GetSchemaStringRequest_OBJECT_TYPE_UNSPECIFIED:
		if req.Msg.Metadata == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("metadata is required"))
		}
		var stored *metadatapb.DatabaseSchemaMetadata
		if dbMetadata != nil {
			stored = dbMetadata.GetProto()
		}
		storeSchema := convertV1DatabaseMetadata(stored, req.Msg.Metadata)
		s, err := parser.GetDatabaseDefinition(database.Engine, storeSchema)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("Failed to get database schema: %v", err))
		}
		return connect.NewResponse(&v1pb.GetSchemaStringResponse{SchemaString: s}), nil
	case v1pb.GetSchemaStringRequest_DATABASE:
		metadata := dbMetadata.GetProto()
		s, err := parser.GetDatabaseDefinition(database.Engine, metadata)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("Failed to get database schema: %v", err))
		}
		return connect.NewResponse(&v1pb.GetSchemaStringResponse{SchemaString: s}), nil
	default:
	}

	schemaName, object := req.Msg.Schema, req.Msg.Object
	schemaMetadata := dbMetadata.Schema(schemaName)
	if schemaMetadata == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("schema %q not found", schemaName))
	}
	definitions := parser.Definitions(database.Engine)
	var definition string
	found, supported := true, false
	switch req.Msg.Type {
	case v1pb.GetSchemaStringRequest_SCHEMA:
		if supported = definitions.Schema != nil; supported {
			definition, err = definitions.Schema(schemaMetadata.Proto())
		}
	case v1pb.GetSchemaStringRequest_TABLE:
		table := schemaMetadata.Table(object)
		if found, supported = table != nil, definitions.Table != nil; found && supported {
			sequences := sequencesOwnedBy(schemaMetadata.Proto(), object, dbMetadata.GetIsObjectCaseSensitive())
			definition, err = definitions.Table(schemaName, table, sequences)
		}
	case v1pb.GetSchemaStringRequest_VIEW:
		view := schemaMetadata.View(object)
		if found, supported = view != nil, definitions.View != nil; found && supported {
			definition, err = definitions.View(schemaName, view)
		}
	case v1pb.GetSchemaStringRequest_MATERIALIZED_VIEW:
		view := schemaMetadata.MaterializedView(object)
		if found, supported = view != nil, definitions.MaterializedView != nil; found && supported {
			definition, err = definitions.MaterializedView(schemaName, view)
		}
	case v1pb.GetSchemaStringRequest_FUNCTION:
		functions := schemaMetadata.Proto().GetFunctions()
		i := slices.IndexFunc(functions, func(f *metadatapb.FunctionMetadata) bool { return f.Name == object })
		if found, supported = i >= 0, definitions.Function != nil; found && supported {
			definition, err = definitions.Function(schemaName, functions[i])
		}
	case v1pb.GetSchemaStringRequest_PROCEDURE:
		procedure := schemaMetadata.Procedure(object)
		if found, supported = procedure != nil, definitions.Procedure != nil; found && supported {
			definition, err = definitions.Procedure(schemaName, procedure)
		}
	case v1pb.GetSchemaStringRequest_SEQUENCE:
		sequence := schemaMetadata.Sequence(object)
		if found, supported = sequence != nil, definitions.Sequence != nil; found && supported {
			definition, err = definitions.Sequence(schemaName, sequence)
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported schema type %v", req.Msg.Type))
	}
	kind := strings.ReplaceAll(strings.ToLower(req.Msg.Type.String()), "_", " ")
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("%s %q not found", kind, object))
	}
	if !supported {
		err = errors.Errorf("engine %s is not supported", database.Engine)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("Failed to get %s schema: %v", kind, err))
	}
	return connect.NewResponse(&v1pb.GetSchemaStringResponse{SchemaString: definition}), nil
}

func sequencesOwnedBy(schema *metadatapb.SchemaMetadata, table string, caseSensitive bool) []*metadatapb.SequenceMetadata {
	var sequences []*metadatapb.SequenceMetadata
	for _, sequence := range schema.GetSequences() {
		if sequence.OwnerTable == table || (!caseSensitive && strings.EqualFold(sequence.OwnerTable, table)) {
			sequences = append(sequences, sequence)
		}
	}
	return sequences
}

func (*DatabaseService) getSingleFileSDL(engine storepb.Engine, metadata *store.DatabaseMetadata) (*connect.Response[v1pb.DatabaseSDLSchema], error) {
	sdlText, err := parser.MetadataToSDL(engine, metadata)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate SDL schema: %v", err))
	}

	return connect.NewResponse(&v1pb.DatabaseSDLSchema{
		Schema:      []byte(sdlText),
		ContentType: "text/plain; charset=utf-8",
	}), nil
}

func (*DatabaseService) getMultiFileSDL(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) (*connect.Response[v1pb.DatabaseSDLSchema], error) {
	files, err := parser.GetMultiFileDatabaseDefinition(engine, metadata)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate multi-file SDL schema: %v", err))
	}

	// Create ZIP archive
	var buf bytes.Buffer
	zipWriter := zip.NewWriter(&buf)

	for _, file := range files {
		writer, err := zipWriter.Create(file.Path)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to create zip entry %s: %v", file.Path, err))
		}
		if _, err := writer.Write([]byte(file.Text)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to write content to %s: %v", file.Path, err))
		}
	}

	if err := zipWriter.Close(); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to close zip writer: %v", err))
	}

	return connect.NewResponse(&v1pb.DatabaseSDLSchema{
		Schema:      buf.Bytes(),
		ContentType: "application/zip",
	}), nil
}

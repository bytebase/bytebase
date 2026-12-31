package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// RoleService implements the role service.
type RoleService struct {
	v1connect.UnimplementedRoleServiceHandler
	store          *store.Store
	licenseService *enterprise.LicenseService
}

// NewRoleService returns a new instance of the role service.
func NewRoleService(store *store.Store, licenseService *enterprise.LicenseService) *RoleService {
	return &RoleService{
		store:          store,
		licenseService: licenseService,
	}
}

// ListRoles lists roles.
func (s *RoleService) ListRoles(ctx context.Context, _ *v1pb.ListRolesRequest) (*v1pb.ListRolesResponse, error) {
	roleMessages, err := s.store.ListRoles(ctx, &store.FindRoleMessage{Workspace: common.GetWorkspaceIDFromContext(ctx)})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list roles: %v", err).WithCause(err)
	}
	return &v1pb.ListRolesResponse{
		Roles: convertToRoles(roleMessages),
	}, nil
}

// GetRole gets a role.
func (s *RoleService) GetRole(ctx context.Context, req *v1pb.GetRoleRequest) (*v1pb.Role, error) {
	roleName := req.Name
	roleID, err := common.GetRoleID(roleName)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	role, err := s.store.GetRole(ctx, &store.FindRoleMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &roleID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get role: %v", err).WithCause(err)
	}
	if role != nil {
		return convertToRole(role), nil
	}
	if predefinedRole := s.getBuildinRole(roleID); predefinedRole != nil {
		return convertToRole(predefinedRole), nil
	}
	return nil, connect.Errorf(connect.CodeNotFound, "role not found: %s", roleID)
}

func (*RoleService) getBuildinRole(roleID string) *store.RoleMessage {
	return store.GetPredefinedRole(roleID)
}

// CreateRole creates a new role.
func (s *RoleService) CreateRole(ctx context.Context, req *v1pb.CreateRoleRequest) (*v1pb.Role, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_CUSTOM_ROLES); err != nil {
		return nil, featureAccessError(err)
	}

	if predefinedRole := s.getBuildinRole(req.RoleId); predefinedRole != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "role %s is a built-in role", req.RoleId)
	}

	if err := validateResourceID(req.RoleId); err != nil {
		return nil, err
	}

	permissions := make(map[permission.Permission]bool)
	for _, v := range req.GetRole().GetPermissions() {
		permissions[permission.Permission(v)] = true
	}
	create := &store.RoleMessage{
		Workspace:   workspaceID,
		ResourceID:  req.RoleId,
		Name:        req.Role.Title,
		Description: req.Role.Description,
		Permissions: permissions,
	}
	if ok := permission.Exists(req.Role.Permissions...); !ok {
		invalidPerms := []string{}
		for _, p := range req.Role.Permissions {
			if !permission.Exist(p) {
				invalidPerms = append(invalidPerms, p)
			}
		}
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid permissions: %v", invalidPerms)
	}
	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	roleMessage, err := s.store.CreateRole(ctx, create)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.Errorf(connect.CodeAlreadyExists, "role ID %q already exists", req.RoleId)
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to create role: %v", err).WithCause(err)
	}
	return convertToRole(roleMessage), nil
}

// UpdateRole updates an existing role.
func (s *RoleService) UpdateRole(ctx context.Context, req *v1pb.UpdateRoleRequest) (*v1pb.Role, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_CUSTOM_ROLES); err != nil {
		return nil, featureAccessError(err)
	}
	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}
	roleID, err := common.GetRoleID(req.Role.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if predefinedRole := s.getBuildinRole(roleID); predefinedRole != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "cannot change the build-in role %s", req.Role.Name)
	}
	role, err := s.store.GetRole(ctx, &store.FindRoleMessage{Workspace: workspaceID, ResourceID: &roleID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get role: %v", err).WithCause(err)
	}
	if role == nil {
		if req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			return s.CreateRole(ctx, &v1pb.CreateRoleRequest{
				Role:   req.Role,
				RoleId: roleID,
			})
		}
		return nil, connect.Errorf(connect.CodeNotFound, "role not found: %s", roleID)
	}
	patch := &store.UpdateRoleMessage{
		ResourceID:       roleID,
		Workspace:        workspaceID,
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.Paths, func(previous *store.RoleMessage) proto.Message { return convertToRole(previous) }),
	}
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Name = &req.Role.Title
		case "description":
			patch.Description = &req.Role.Description
		case "permissions":
			permissions := make(map[permission.Permission]bool)
			for _, v := range req.GetRole().GetPermissions() {
				permissions[permission.Permission(v)] = true
			}
			patch.Permissions = &permissions
			if ok := permission.Exists(req.Role.Permissions...); !ok {
				invalidPerms := []string{}
				for _, p := range req.Role.Permissions {
					if !permission.Exist(p) {
						invalidPerms = append(invalidPerms, p)
					}
				}
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid permissions: %v", invalidPerms)
			}
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path: %s", path)
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	roleMessage, err := s.store.UpdateRole(ctx, patch)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error {
			return connect.Errorf(connect.CodeInternal, "failed to update role: %v", err).WithCause(err)
		})
	}
	return convertToRole(roleMessage), nil
}

// DeleteRole deletes an existing role.
func (s *RoleService) DeleteRole(ctx context.Context, req *v1pb.DeleteRoleRequest) (*emptypb.Empty, error) {
	roleID, err := common.GetRoleID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if predefinedRole := s.getBuildinRole(roleID); predefinedRole != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "cannot delete the build-in role %s", req.Name)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	role, err := s.store.GetRole(ctx, &store.FindRoleMessage{Workspace: workspaceID, ResourceID: &roleID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get role: %v", err).WithCause(err)
	}
	if role == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "role not found: %s", roleID)
	}

	usedByResources, err := s.store.GetResourcesUsedByRole(ctx, workspaceID, req.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check if the role is used: %v", err).WithCause(err)
	}
	if len(usedByResources) > 0 {
		usedBy := []string{}
		for i, usedResource := range usedByResources {
			if i >= 10 {
				// Limit the message length.
				break
			}
			if usedResource.Resource != "" {
				usedBy = append(usedBy, usedResource.Resource)
			} else if usedResource.ResourceType == storepb.Policy_WORKSPACE {
				usedBy = append(usedBy, "workspace")
			}
		}
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "cannot delete because role %s is used by resources: %s", common.FormatRole(roleID), strings.Join(usedBy, ","))
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := s.store.DeleteRole(ctx, workspaceID, roleID); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete role: %v", err).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

func convertToRoles(roles []*store.RoleMessage) []*v1pb.Role {
	result := make([]*v1pb.Role, 0, len(roles))
	for _, role := range roles {
		result = append(result, convertToRole(role))
	}
	return result
}

func convertToRole(role *store.RoleMessage) *v1pb.Role {
	var permissions []string
	for p := range role.Permissions {
		permissions = append(permissions, p)
	}
	slices.Sort(permissions)
	roleType := v1pb.Role_CUSTOM
	if role.Predefined {
		roleType = v1pb.Role_BUILT_IN
	}
	return &v1pb.Role{
		Name:        common.FormatRole(role.ResourceID),
		Title:       role.Name,
		Description: role.Description,
		Permissions: permissions,
		Type:        roleType,
	}
}

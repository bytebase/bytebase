package v1

import (
	"context"
	"sync"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// GroupService implements the group service.
type GroupService struct {
	v1connect.UnimplementedGroupServiceHandler
	store          *store.Store
	iamManager     *iam.Manager
	licenseService *enterprise.LicenseService
}

// NewGroupService creates a new GroupService.
func NewGroupService(store *store.Store, iamManager *iam.Manager, licenseService *enterprise.LicenseService) *GroupService {
	return &GroupService{
		store:          store,
		iamManager:     iamManager,
		licenseService: licenseService,
	}
}

// GetGroup gets a group.
func (s *GroupService) GetGroup(ctx context.Context, req *v1pb.GetGroupRequest) (*v1pb.Group, error) {
	group, err := s.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if group == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "cannot found the group %v", req.Name)
	}

	if err := s.checkGroupPermission(ctx, group); err != nil {
		return nil, err
	}

	result, err := s.convertToV1Group(group)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// BatchGetGroups get groups in batch.
func (s *GroupService) BatchGetGroups(ctx context.Context, request *v1pb.BatchGetGroupsRequest) (*v1pb.BatchGetGroupsResponse, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	groups, err := s.store.BatchGetGroupsByName(ctx, workspaceID, request.Names)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	// One check answers for every group the user is not a member of.
	canGetAny := sync.OnceValues(func() (bool, error) {
		return s.iamManager.CheckPermission(ctx, permission.GroupsGet, user, workspaceID)
	})
	response := &v1pb.BatchGetGroupsResponse{}
	for _, name := range request.Names {
		// Missing and forbidden answer alike: a different code would tell the
		// caller a group exists that they may not read.
		notFound := connect.Errorf(connect.CodeNotFound, "group %q not found", name)
		group := groups[name]
		if group == nil {
			return nil, notFound
		}
		if getMemberInGroup(user, group) == nil {
			ok, err := canGetAny()
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
			}
			if !ok {
				common.SetPermissionDenied(ctx)
				return nil, notFound
			}
		}
		v1Group, err := s.convertToV1Group(group)
		if err != nil {
			return nil, err
		}
		response.Groups = append(response.Groups, v1Group)
	}
	return response, nil
}

// ListGroups lists all groups.
func (s *GroupService) ListGroups(ctx context.Context, request *v1pb.ListGroupsRequest) (*v1pb.ListGroupsResponse, error) {
	groups, nextPageToken, err := s.readGroupPage(ctx, request, nil)
	if err != nil {
		return nil, err
	}
	return &v1pb.ListGroupsResponse{Groups: groups, NextPageToken: nextPageToken}, nil
}

// SearchGroups searches the groups the caller can read, under the same rule as checkGroupPermission.
func (s *GroupService) SearchGroups(ctx context.Context, request *v1pb.SearchGroupsRequest) (*v1pb.SearchGroupsResponse, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	ok, err := s.iamManager.CheckPermission(ctx, permission.GroupsGet, user, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
	}
	var member *string
	if !ok {
		userName := common.FormatUserEmail(user.Email)
		member = &userName
	}

	groups, nextPageToken, err := s.readGroupPage(ctx, request, member)
	if err != nil {
		return nil, err
	}
	return &v1pb.SearchGroupsResponse{Groups: groups, NextPageToken: nextPageToken}, nil
}

type groupPageRequest interface {
	GetPageSize() int32
	GetPageToken() string
	GetFilter() string
}

// readGroupPage returns one page of groups and the next page token. A non-nil
// member keeps only the groups that member belongs to.
func (s *GroupService) readGroupPage(ctx context.Context, request groupPageRequest, member *string) ([]*v1pb.Group, string, error) {
	offset, err := parseLimitAndOffset(&pageSize{
		token:   request.GetPageToken(),
		limit:   int(request.GetPageSize()),
		maximum: 1000,
	})
	if err != nil {
		return nil, "", err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindGroupMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		Member:    member,
		Limit:     &limitPlusOne,
		Offset:    &offset.offset,
	}
	filterQ, err := store.GetListGroupFilter(find, request.GetFilter())
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	find.FilterQ = filterQ

	groupMessages, err := s.store.ListGroups(ctx, find)
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	nextPageToken := ""
	if len(groupMessages) == limitPlusOne {
		groupMessages = groupMessages[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, "", connect.Errorf(connect.CodeInternal, "failed to marshal next page token: %v", err).WithCause(err)
		}
	}

	var groups []*v1pb.Group
	for _, groupMessage := range groupMessages {
		group, err := s.convertToV1Group(groupMessage)
		if err != nil {
			return nil, "", err
		}
		groups = append(groups, group)
	}
	return groups, nextPageToken, nil
}

// CreateGroup creates a group.
func (s *GroupService) CreateGroup(ctx context.Context, req *v1pb.CreateGroupRequest) (*v1pb.Group, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_USER_GROUPS); err != nil {
		return nil, featureAccessError(err)
	}
	groupMessage, err := convertToGroupMessage(req)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	if err := validateEmailWithDomains(ctx, s.licenseService, s.store, common.GetWorkspaceIDFromContext(ctx), groupMessage.Email, true); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid email %q: %v", groupMessage.Email, err).WithCause(err)
	}

	groupMessage.Workspace = common.GetWorkspaceIDFromContext(ctx)

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	group, err := s.store.CreateGroup(ctx, groupMessage)
	if err != nil {
		return nil, membershipWriteError(err)
	}

	result, err := s.convertToV1Group(group)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateGroup updates a group.
func (s *GroupService) UpdateGroup(ctx context.Context, req *v1pb.UpdateGroupRequest) (*v1pb.Group, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_USER_GROUPS); err != nil {
		return nil, featureAccessError(err)
	}

	group, err := s.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), req.Group.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	if group == nil {
		if req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			groupEmail, err := common.GetGroupEmail(req.Group.Name)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			// Checked here, not by the ACL interceptor: UpdateGroup is CUSTOM-authed,
			// and the CreateGroup call below is in-process, so neither path reaches
			// the interceptor. No group exists yet, so no owner bypass applies.
			ok, err := s.iamManager.CheckPermission(ctx, permission.GroupsCreate, user, common.GetWorkspaceIDFromContext(ctx))
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
			}
			if !ok {
				return nil, permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", permission.GroupsCreate))
			}
			return s.CreateGroup(ctx, &v1pb.CreateGroupRequest{
				Group:      req.Group,
				GroupEmail: groupEmail,
			})
		}
		return nil, connect.Errorf(connect.CodeNotFound, "group %q not found", req.Group.Name)
	}
	if group.Payload.Source != "" {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "not support update external group %q", req.Group.Name)
	}

	if err := s.checkPermission(ctx, group, user, permission.GroupsUpdate); err != nil {
		return nil, err
	}

	patch := &store.UpdateGroupMessage{
		ID:        group.ID,
		Workspace: group.Workspace,
		KeepAdmin: mcpSession(ctx),
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.Paths, func(previous *store.GroupMessage) proto.Message {
			return convertToV1StoredGroup(previous)
		}),
	}
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "email":
			patch.Email = &req.Group.Email
		case "title":
			patch.Title = &req.Group.Title
		case "description":
			patch.Description = &req.Group.Description
		case "members":
			if group.Payload.Source != "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, "cannot change members for external group")
			}
			payload, err := convertToGroupPayload(req.Group)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			patch.Payload = payload
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, `unsupported update_mask "%s"`, path)
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	groupMessage, err := s.store.UpdateGroup(ctx, patch)
	if err != nil {
		return nil, groupWriteError(err)
	}

	result, err := s.convertToV1Group(groupMessage)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteGroup deletes a group.
func (s *GroupService) DeleteGroup(ctx context.Context, req *v1pb.DeleteGroupRequest) (*emptypb.Empty, error) {
	group, err := s.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if group == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "cannot found the group %v", req.Name)
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	if err := s.checkPermission(ctx, group, user, permission.GroupsDelete); err != nil {
		return nil, err
	}

	deleteGroup := s.store.DeleteGroup
	if mcpSession(ctx) {
		deleteGroup = s.store.DeleteGroupKeepingAdmin
	}
	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := deleteGroup(ctx, group.Workspace, group.ID); err != nil {
		return nil, groupWriteError(err)
	}

	return &emptypb.Empty{}, nil
}

func (s *GroupService) checkPermission(ctx context.Context, group *store.GroupMessage, user *store.UserMessage, permission string) error {
	member := getMemberInGroup(user, group)
	if member != nil && member.Role == storepb.GroupMember_OWNER {
		return nil
	}

	ok, err := s.iamManager.CheckPermission(ctx, permission, user, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
	}
	if !ok {
		return permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", permission))
	}
	return nil
}

func convertToGroupPayload(group *v1pb.Group) (*storepb.GroupPayload, error) {
	payload := &storepb.GroupPayload{}
	for _, member := range group.Members {
		m := &storepb.GroupMember{
			Member: member.Member,
		}
		switch member.Role {
		case v1pb.GroupMember_MEMBER:
			m.Role = storepb.GroupMember_MEMBER
		case v1pb.GroupMember_OWNER:
			m.Role = storepb.GroupMember_OWNER
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupport group member role %v", member.Role)
		}
		payload.Members = append(payload.Members, m)
	}
	return payload, nil
}

func convertToGroupMessage(request *v1pb.CreateGroupRequest) (*store.GroupMessage, error) {
	if request.GroupEmail == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "missing group_email in the request")
	}

	groupMessage := &store.GroupMessage{
		Email:       request.GroupEmail,
		Title:       request.Group.Title,
		Description: request.Group.Description,
		Payload:     &storepb.GroupPayload{},
	}

	payload, err := convertToGroupPayload(request.Group)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	groupMessage.Payload = payload
	return groupMessage, nil
}

func (*GroupService) convertToV1Group(groupMessage *store.GroupMessage) (*v1pb.Group, error) {
	if groupMessage == nil {
		return nil, connect.NewError(connect.CodeNotFound, "cannot found group")
	}
	return convertToV1StoredGroup(groupMessage), nil
}

func groupWriteError(err error) error {
	if errors.Is(err, store.ErrNoAdminLeft) {
		return connect.NewError(connect.CodeFailedPrecondition, onlyAdminsReason)
	}
	return storeUpdateError(err, membershipWriteError)
}

func convertToV1StoredGroup(groupMessage *store.GroupMessage) *v1pb.Group {
	group := &v1pb.Group{
		Name:        utils.FormatGroupName(groupMessage),
		Title:       groupMessage.Title,
		Description: groupMessage.Description,
		Source:      groupMessage.Payload.Source,
		Email:       groupMessage.Email,
	}

	for _, member := range groupMessage.Payload.Members {
		m := &v1pb.GroupMember{
			Member: member.Member,
			Role:   v1pb.GroupMember_ROLE_UNSPECIFIED,
		}
		switch member.Role {
		case storepb.GroupMember_MEMBER:
			m.Role = v1pb.GroupMember_MEMBER
		case storepb.GroupMember_OWNER:
			m.Role = v1pb.GroupMember_OWNER
		default:
		}
		group.Members = append(group.Members, m)
	}

	return group
}

func (s *GroupService) checkGroupPermission(ctx context.Context, group *store.GroupMessage) error {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeInternal, "user not found")
	}

	if getMemberInGroup(user, group) == nil {
		ok, err := s.iamManager.CheckPermission(ctx, permission.GroupsGet, user, common.GetWorkspaceIDFromContext(ctx))
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to check permission with error: %v", err.Error())
		}
		if !ok {
			err := permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", permission.GroupsGet))
			if detail, detailErr := connectproto.NewErrorDetail(&v1pb.PermissionDeniedDetail{
				Method:              currentProcedure(ctx),
				RequiredPermissions: []string{string(permission.GroupsGet)},
			}); detailErr == nil {
				err = err.WithDetail(detail)
			}
			return err
		}
	}

	return nil
}

func getMemberInGroup(user *store.UserMessage, group *store.GroupMessage) *storepb.GroupMember {
	userName := common.FormatUserEmail(user.Email)
	for _, member := range group.Payload.Members {
		if member.Member == userName {
			return member
		}
	}
	return nil
}

package v1

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect/v2"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// ServiceAccountService implements the service account service.
type ServiceAccountService struct {
	v1connect.UnimplementedServiceAccountServiceHandler
	store   *store.Store
	profile *config.Profile
}

// NewServiceAccountService creates a new ServiceAccountService.
func NewServiceAccountService(store *store.Store, profile *config.Profile) *ServiceAccountService {
	return &ServiceAccountService{
		store:   store,
		profile: profile,
	}
}

// parentProject returns the project that parent names, or nil for the workspace.
func (s *ServiceAccountService) parentProject(parent string) (*string, error) {
	// Parse parent to determine workspace vs project level
	var projectID *string
	switch {
	case strings.HasPrefix(parent, common.ProjectNamePrefix):
		// project-level service account: parent = "projects/{project}"
		pid, err := common.GetProjectID(parent)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent %q: %v", parent, err).WithCause(err)
		}
		projectID = &pid
	case strings.HasPrefix(parent, common.WorkspacePrefix):
		// workspace-level service account: parent = "workspaces/{id}"
		// projectID remains nil
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent format %q, expected projects/{project} or workspaces/{id}", parent)
	}

	if projectID == nil && s.profile.SaaS {
		return nil, connect.NewError(connect.CodeInvalidArgument, "donot support create workload identity in workspace")
	}
	return projectID, nil
}

// CreateServiceAccount creates a new service account.
func (s *ServiceAccountService) CreateServiceAccount(ctx context.Context, request *v1pb.CreateServiceAccountRequest) (*v1pb.ServiceAccount, error) {
	projectID, err := s.parentProject(request.Parent)
	if err != nil {
		return nil, err
	}

	serviceAccountID := request.ServiceAccountId
	if serviceAccountID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "service_account_id is required")
	}

	sa := request.ServiceAccount
	if sa == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "service_account is required")
	}

	// Build email using helper function
	projectIDStr := ""
	if projectID != nil {
		projectIDStr = *projectID
	}
	email := common.BuildServiceAccountEmail(serviceAccountID, projectIDStr)
	if err := validateServiceAccountEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("service account", email, err).Error())
	}

	// Check for duplicate email
	existingSA, err := s.store.GetServiceAccount(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check for existing service account: %v", err).WithCause(err)
	}
	if existingSA != nil {
		return nil, connect.Errorf(connect.CodeAlreadyExists, "service account with email %q already exists", email)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Generate service key
	keyRandom, err := common.RandomString(20)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "failed to generate service key")
	}
	serviceKey := fmt.Sprintf("%s%s", common.ServiceAccountAccessKeyPrefix, keyRandom)

	// Hash the service key as password
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(serviceKey), bcrypt.DefaultCost)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to hash service key: %v", err).WithCause(err)
	}

	createdSA, err := s.store.CreateServiceAccount(ctx, &store.CreateServiceAccountMessage{
		Workspace:      common.GetWorkspaceIDFromContext(ctx),
		Email:          email,
		Name:           sa.Title,
		ServiceKeyHash: string(passwordHash),
		Project:        projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create service account: %v", err).WithCause(err)
	}

	// Convert to API response and include service key
	result := convertToServiceAccount(createdSA)
	result.ServiceKey = serviceKey

	return result, nil
}

// GetServiceAccount gets a service account by name.
func (s *ServiceAccountService) GetServiceAccount(ctx context.Context, request *v1pb.GetServiceAccountRequest) (*v1pb.ServiceAccount, error) {
	email, err := common.GetServiceAccountEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateServiceAccountEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("service account", email, err).Error())
	}

	sa, err := s.store.GetServiceAccount(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get service account: %v", err).WithCause(err)
	}
	if sa == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q not found", email)
	}

	return convertToServiceAccount(sa), nil
}

// ListServiceAccounts lists service accounts.
func (s *ServiceAccountService) ListServiceAccounts(ctx context.Context, request *v1pb.ListServiceAccountsRequest) (*v1pb.ListServiceAccountsResponse, error) {
	// Parse parent to determine workspace vs project level
	var projectID *string
	parent := request.Parent
	switch {
	case strings.HasPrefix(parent, common.ProjectNamePrefix):
		// project-level service account: parent = "projects/{project}"
		pid, err := common.GetProjectID(parent)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent %q: %v", parent, err).WithCause(err)
		}
		projectID = &pid
	case strings.HasPrefix(parent, common.WorkspacePrefix):
		// workspace-level list: parent = "workspaces/{id}"
		// use empty string to filter workspace-level SAs
		projectID = new("")
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent format %q, expected projects/{project} or workspaces/{id}", parent)
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   request.PageToken,
		limit:   int(request.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	filterResult, err := store.GetAccountListFilter(request.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	// List service accounts using the store method with project filtering
	sas, err := s.store.ListServiceAccounts(ctx, &store.FindServiceAccountMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		Project:     projectID,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
		ShowDeleted: request.ShowDeleted,
		FilterQ:     filterResult.Query,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list service accounts: %v", err).WithCause(err)
	}

	nextPageToken := ""
	if len(sas) == limitPlusOne {
		sas = sas[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to marshal next page token: %v", err).WithCause(err)
		}
	}

	response := &v1pb.ListServiceAccountsResponse{
		NextPageToken: nextPageToken,
	}
	for _, sa := range sas {
		response.ServiceAccounts = append(response.ServiceAccounts, convertToServiceAccount(sa))
	}

	return response, nil
}

// UpdateServiceAccount updates a service account.
func (s *ServiceAccountService) UpdateServiceAccount(ctx context.Context, request *v1pb.UpdateServiceAccountRequest) (*v1pb.ServiceAccount, error) {
	if request.ServiceAccount == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "service_account is required")
	}
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask is required")
	}

	email, err := common.GetServiceAccountEmail(request.ServiceAccount.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateServiceAccountEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("service account", email, err).Error())
	}

	sa, err := s.store.GetServiceAccount(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get service account: %v", err).WithCause(err)
	}
	if sa == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q not found", email)
	}
	if sa.MemberDeleted {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q has been deleted", email)
	}

	var newServiceKey string
	var rotateKey bool
	patch := &store.UpdateServiceAccountMessage{
		ValidateReplaced: updateAsConfirmed(ctx, request.UpdateMask.Paths, func(previous *store.ServiceAccountMessage) proto.Message {
			return convertToServiceAccount(previous)
		}),
	}

	for _, path := range request.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Name = &request.ServiceAccount.Title
		case "service_key":
			rotateKey = true
		default:
			// Ignore unknown fields
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if rotateKey {
		keyRandom, err := common.RandomString(20)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, "failed to generate service key")
		}
		newServiceKey = fmt.Sprintf("%s%s", common.ServiceAccountAccessKeyPrefix, keyRandom)

		passwordHash, err := bcrypt.GenerateFromPassword([]byte(newServiceKey), bcrypt.DefaultCost)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to hash service key: %v", err).WithCause(err)
		}
		patch.ServiceKeyHash = new(string(passwordHash))
	}
	updatedSA, err := s.store.UpdateServiceAccount(ctx, sa, patch)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error {
			return connect.Errorf(connect.CodeInternal, "failed to update service account: %v", err).WithCause(err)
		})
	}

	if patch.ServiceKeyHash != nil {
		clearLoginAttempt(ctx, s.store, updatedSA.Email, storepb.LoginAttemptKind_PASSWORD)
	}

	result := convertToServiceAccount(updatedSA)
	if newServiceKey != "" {
		result.ServiceKey = newServiceKey
	}

	return result, nil
}

// DeleteServiceAccount deletes a service account.
func (s *ServiceAccountService) DeleteServiceAccount(ctx context.Context, request *v1pb.DeleteServiceAccountRequest) (*emptypb.Empty, error) {
	email, err := common.GetServiceAccountEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateServiceAccountEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("service account", email, err).Error())
	}

	sa, err := s.store.GetServiceAccount(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get service account: %v", err).WithCause(err)
	}
	if sa == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q not found", email)
	}
	if sa.MemberDeleted {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q has been deleted", email)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Soft delete
	if err := s.store.DeleteServiceAccount(ctx, sa); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete service account: %v", err).WithCause(err)
	}

	return &emptypb.Empty{}, nil
}

// UndeleteServiceAccount restores a deleted service account.
func (s *ServiceAccountService) UndeleteServiceAccount(ctx context.Context, request *v1pb.UndeleteServiceAccountRequest) (*v1pb.ServiceAccount, error) {
	email, err := common.GetServiceAccountEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateServiceAccountEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("service account", email, err).Error())
	}

	sa, err := s.store.GetServiceAccount(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get service account: %v", err).WithCause(err)
	}
	if sa == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "service account %q not found", email)
	}
	if !sa.MemberDeleted {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "service account %q is already active", email)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Restore
	restoredSA, err := s.store.UndeleteServiceAccount(ctx, sa)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to undelete service account: %v", err).WithCause(err)
	}

	return convertToServiceAccount(restoredSA), nil
}

// convertToServiceAccount converts a store.ServiceAccountMessage to a v1pb.ServiceAccount.
// Note: service_key is NOT populated by this function; it should only be returned on create/rotate.
func convertToServiceAccount(sa *store.ServiceAccountMessage) *v1pb.ServiceAccount {
	return &v1pb.ServiceAccount{
		Name:       common.FormatServiceAccountEmail(sa.Email),
		State:      convertDeletedToState(sa.MemberDeleted),
		Email:      sa.Email,
		Title:      sa.Name,
		CreateTime: timestamppb.New(sa.CreatedAt),
	}
}

package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
	"github.com/bytebase/bytebase/backend/store"
)

// WorkloadIdentityService implements the workload identity service.
type WorkloadIdentityService struct {
	v1connect.UnimplementedWorkloadIdentityServiceHandler
	store   *store.Store
	profile *config.Profile
}

// NewWorkloadIdentityService creates a new WorkloadIdentityService.
func NewWorkloadIdentityService(store *store.Store, profile *config.Profile) *WorkloadIdentityService {
	return &WorkloadIdentityService{
		store:   store,
		profile: profile,
	}
}

// parentProject returns the project that parent names, or nil for the workspace.
func (s *WorkloadIdentityService) parentProject(ctx context.Context, parent string) (*string, error) {
	// Parse parent to determine workspace vs project level
	var projectID *string
	switch {
	case strings.HasPrefix(parent, common.ProjectNamePrefix):
		// project-level workload identity: parent = "projects/{project}"
		pid, err := common.GetProjectID(parent)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent %q: %v", parent, err).WithCause(err)
		}
		if err := s.checkActiveProject(ctx, pid); err != nil {
			return nil, err
		}
		projectID = &pid
	case strings.HasPrefix(parent, common.WorkspacePrefix):
		// workspace-level workload identity: parent = "workspaces/{id}"
		// projectID remains nil
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent format %q, expected projects/{project} or workspaces/{id}", parent)
	}

	if projectID == nil && s.profile.SaaS {
		return nil, connect.NewError(connect.CodeInvalidArgument, "donot support create workload identity in workspace")
	}
	return projectID, nil
}

// checkWorkloadIdentityID refuses an ID with a "/". The identity's name,
// workloadIdentities/{email}, is split on it, so such an identity could be
// signed in as but never read, updated or deleted.
func checkWorkloadIdentityID(id string) error {
	if strings.Contains(id, "/") {
		return connect.Errorf(connect.CodeInvalidArgument, "workload_identity_id %q must not contain \"/\"", id)
	}
	return nil
}

// CreateWorkloadIdentity creates a new workload identity.
func (s *WorkloadIdentityService) CreateWorkloadIdentity(ctx context.Context, request *v1pb.CreateWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
	projectID, err := s.parentProject(ctx, request.Parent)
	if err != nil {
		return nil, err
	}

	workloadIdentityID := request.WorkloadIdentityId
	if workloadIdentityID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "workload_identity_id is required")
	}
	if err := checkWorkloadIdentityID(workloadIdentityID); err != nil {
		return nil, err
	}

	wi := request.WorkloadIdentity
	if wi == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "workload_identity is required")
	}

	// Build email using helper function
	projectIDStr := ""
	if projectID != nil {
		projectIDStr = *projectID
	}
	email := common.BuildWorkloadIdentityEmail(workloadIdentityID, projectIDStr)
	if err := validateWorkloadIdentityEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("workload identity", email, err).Error())
	}

	// Check for duplicate email
	existingWI, err := s.store.GetWorkloadIdentity(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check for existing workload identity: %v", err).WithCause(err)
	}
	if existingWI != nil {
		return nil, connect.Errorf(connect.CodeAlreadyExists, "workload identity with email %q already exists", email)
	}

	// Convert API workload identity config to store workload identity config
	if wi.WorkloadIdentityConfig == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "workload_identity_config is required")
	}
	storeConfig := convertToStoreWorkloadIdentityConfig(wi.WorkloadIdentityConfig)
	if err := validateWorkloadIdentityConfig(storeConfig); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid workload_identity_config: %v", err).WithCause(err)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Create the workload identity
	createdWI, err := s.store.CreateWorkloadIdentity(ctx, &store.CreateWorkloadIdentityMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		Email:     email,
		Name:      wi.Title,
		Project:   projectID,
		Config:    storeConfig,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create workload identity: %v", err).WithCause(err)
	}

	return convertToWorkloadIdentity(createdWI), nil
}

// checkActiveProject refuses a project that is missing or archived. The ACL
// refuses a missing project, and another workspace's, before the handler, but it
// lets an archived project through and authorizes "projects/-" at workspace
// scope.
func (s *WorkloadIdentityService) checkActiveProject(ctx context.Context, projectID string) error {
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get project %q: %v", projectID, err).WithCause(err)
	}
	if project == nil || project.Deleted {
		return connect.Errorf(connect.CodeNotFound, "project %q not found", common.FormatProject(projectID))
	}
	return nil
}

// GetWorkloadIdentity gets a workload identity by name.
func (s *WorkloadIdentityService) GetWorkloadIdentity(ctx context.Context, request *v1pb.GetWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
	email, err := common.GetWorkloadIdentityEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateWorkloadIdentityEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("workload identity", email, err).Error())
	}

	wi, err := s.store.GetWorkloadIdentity(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get workload identity: %v", err).WithCause(err)
	}
	if wi == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q not found", email)
	}

	return convertToWorkloadIdentity(wi), nil
}

// ListWorkloadIdentities lists workload identities.
func (s *WorkloadIdentityService) ListWorkloadIdentities(ctx context.Context, request *v1pb.ListWorkloadIdentitiesRequest) (*v1pb.ListWorkloadIdentitiesResponse, error) {
	// Parse parent to determine workspace vs project level
	var projectID *string
	parent := request.Parent
	switch {
	case strings.HasPrefix(parent, common.ProjectNamePrefix):
		// project-level workload identity: parent = "projects/{project}"
		pid, err := common.GetProjectID(parent)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid parent %q: %v", parent, err).WithCause(err)
		}
		projectID = &pid
	case strings.HasPrefix(parent, common.WorkspacePrefix):
		// workspace-level list: parent = "workspaces/{id}"
		// use empty string to filter workspace-level WIs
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

	// List workload identities using the store method with project filtering
	wis, err := s.store.ListWorkloadIdentities(ctx, &store.FindWorkloadIdentityMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		Project:     projectID,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
		ShowDeleted: request.ShowDeleted,
		FilterQ:     filterResult.Query,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list workload identities: %v", err).WithCause(err)
	}

	nextPageToken := ""
	if len(wis) == limitPlusOne {
		wis = wis[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to marshal next page token: %v", err).WithCause(err)
		}
	}

	response := &v1pb.ListWorkloadIdentitiesResponse{
		NextPageToken: nextPageToken,
	}
	for _, wi := range wis {
		response.WorkloadIdentities = append(response.WorkloadIdentities, convertToWorkloadIdentity(wi))
	}

	return response, nil
}

// UpdateWorkloadIdentity updates a workload identity.
func (s *WorkloadIdentityService) UpdateWorkloadIdentity(ctx context.Context, request *v1pb.UpdateWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
	if request.WorkloadIdentity == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "workload_identity is required")
	}
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask is required")
	}

	email, err := common.GetWorkloadIdentityEmail(request.WorkloadIdentity.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateWorkloadIdentityEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("workload identity", email, err).Error())
	}

	wi, err := s.store.GetWorkloadIdentity(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get workload identity: %v", err).WithCause(err)
	}
	if wi == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q not found", email)
	}
	if wi.MemberDeleted {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q has been deleted", email)
	}

	patch := &store.UpdateWorkloadIdentityMessage{
		ValidateReplaced: updateAsConfirmed(ctx, request.UpdateMask.Paths, func(previous *store.WorkloadIdentityMessage) proto.Message {
			return convertToWorkloadIdentity(previous)
		}),
	}

	for _, path := range request.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Name = &request.WorkloadIdentity.Title
		case "workload_identity_config":
			// An empty config is an identity nothing can authenticate as.
			if request.WorkloadIdentity.WorkloadIdentityConfig == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, "workload_identity_config is required")
			}
			storeConfig := convertToStoreWorkloadIdentityConfig(request.WorkloadIdentity.WorkloadIdentityConfig)
			if err := validateWorkloadIdentityConfig(storeConfig); err != nil {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid workload_identity_config: %v", err).WithCause(err)
			}
			patch.Config = storeConfig
		default:
			// Ignore unknown fields
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	updatedWI, err := s.store.UpdateWorkloadIdentity(ctx, wi, patch)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error {
			return connect.Errorf(connect.CodeInternal, "failed to update workload identity: %v", err).WithCause(err)
		})
	}

	return convertToWorkloadIdentity(updatedWI), nil
}

// DeleteWorkloadIdentity deletes a workload identity.
func (s *WorkloadIdentityService) DeleteWorkloadIdentity(ctx context.Context, request *v1pb.DeleteWorkloadIdentityRequest) (*emptypb.Empty, error) {
	email, err := common.GetWorkloadIdentityEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateWorkloadIdentityEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("workload identity", email, err).Error())
	}

	wi, err := s.store.GetWorkloadIdentity(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get workload identity: %v", err).WithCause(err)
	}
	if wi == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q not found", email)
	}
	if wi.MemberDeleted {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q has been deleted", email)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Soft delete
	if err := s.store.DeleteWorkloadIdentity(ctx, wi); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete workload identity: %v", err).WithCause(err)
	}

	return &emptypb.Empty{}, nil
}

// UndeleteWorkloadIdentity restores a deleted workload identity.
func (s *WorkloadIdentityService) UndeleteWorkloadIdentity(ctx context.Context, request *v1pb.UndeleteWorkloadIdentityRequest) (*v1pb.WorkloadIdentity, error) {
	email, err := common.GetWorkloadIdentityEmail(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateWorkloadIdentityEmail(email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, invalidAccountEmailError("workload identity", email, err).Error())
	}

	wi, err := s.store.GetWorkloadIdentity(ctx, common.GetWorkspaceIDFromContext(ctx), email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get workload identity: %v", err).WithCause(err)
	}
	if wi == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q not found", email)
	}
	if !wi.MemberDeleted {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "workload identity %q is already active", email)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	// Restore
	restoredWI, err := s.store.UndeleteWorkloadIdentity(ctx, wi)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to undelete workload identity: %v", err).WithCause(err)
	}

	return convertToWorkloadIdentity(restoredWI), nil
}

// validateWorkloadIdentityConfig judges the configuration as it will be
// stored, so the caller converts first: every comparison at the exchange is
// exact, and the stored form is the one it compares.
func validateWorkloadIdentityConfig(config *storepb.WorkloadIdentityConfig) error {
	if config == nil {
		return nil
	}

	switch config.ProviderType {
	case storepb.WorkloadIdentityConfig_GITHUB,
		storepb.WorkloadIdentityConfig_GITLAB,
		storepb.WorkloadIdentityConfig_OIDC:
	case storepb.WorkloadIdentityConfig_PROVIDER_TYPE_UNSPECIFIED:
		return errors.New("provider_type is required")
	default:
		return errors.New("provider_type is invalid")
	}

	// Every provider reaches the same token exchange, so every provider needs
	// the same binding: an issuer whose keys can be fetched, an audience the
	// token has to name, and a subject it has to match.
	if config.IssuerUrl == "" {
		return errors.New("issuer_url is required")
	}
	if err := wif.ValidateIssuerURL(config.IssuerUrl); err != nil {
		return err
	}
	if config.JwksUrl != "" {
		if err := wif.ValidateJWKSURL(config.JwksUrl); err != nil {
			return err
		}
	}
	if len(config.AllowedAudiences) == 0 {
		return errors.New("allowed_audiences is required")
	}
	for _, audience := range config.AllowedAudiences {
		if audience == "" {
			return errors.New("allowed_audiences must not contain an empty value")
		}
	}
	return wif.ValidateSubjectPattern(config.SubjectPattern)
}

// convertToWorkloadIdentity converts a store.WorkloadIdentityMessage to a v1pb.WorkloadIdentity.
func convertToWorkloadIdentity(wi *store.WorkloadIdentityMessage) *v1pb.WorkloadIdentity {
	result := &v1pb.WorkloadIdentity{
		Name:       common.FormatWorkloadIdentityEmail(wi.Email),
		State:      convertDeletedToState(wi.MemberDeleted),
		Email:      wi.Email,
		Title:      wi.Name,
		CreateTime: timestamppb.New(wi.CreatedAt),
	}

	// Convert workload identity config
	if wi.Config != nil {
		result.WorkloadIdentityConfig = convertToAPIWorkloadIdentityConfig(wi.Config)
	}

	return result
}

// convertToStoreWorkloadIdentityConfig converts API WorkloadIdentityConfig to store WorkloadIdentityConfig.
func convertToStoreWorkloadIdentityConfig(config *v1pb.WorkloadIdentityConfig) *storepb.WorkloadIdentityConfig {
	if config == nil {
		return nil
	}

	// Normalized here for every provider, and validated in this form: every
	// comparison at the exchange is exact, so a value that reaches the column
	// untrimmed could never match a token.
	allowedAudiences := make([]string, len(config.AllowedAudiences))
	for i, audience := range config.AllowedAudiences {
		allowedAudiences[i] = strings.TrimSpace(audience)
	}
	issuerURL := strings.TrimSpace(config.IssuerUrl)
	jwksURL := strings.TrimSpace(config.JwksUrl)
	subjectPattern := strings.TrimSpace(config.SubjectPattern)

	return &storepb.WorkloadIdentityConfig{
		ProviderType:     storepb.WorkloadIdentityConfig_ProviderType(config.ProviderType),
		IssuerUrl:        issuerURL,
		AllowedAudiences: allowedAudiences,
		SubjectPattern:   subjectPattern,
		JwksUrl:          jwksURL,
	}
}

// convertToAPIWorkloadIdentityConfig converts store WorkloadIdentityConfig to API WorkloadIdentityConfig.
func convertToAPIWorkloadIdentityConfig(config *storepb.WorkloadIdentityConfig) *v1pb.WorkloadIdentityConfig {
	if config == nil {
		return nil
	}
	return &v1pb.WorkloadIdentityConfig{
		ProviderType:     v1pb.WorkloadIdentityConfig_ProviderType(config.ProviderType),
		IssuerUrl:        config.IssuerUrl,
		AllowedAudiences: config.AllowedAudiences,
		SubjectPattern:   config.SubjectPattern,
		JwksUrl:          config.JwksUrl,
	}
}

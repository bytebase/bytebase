package v1

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/review"
	"github.com/bytebase/bytebase/backend/component/webhook"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// AccessGrantService implements the access grant service.
type AccessGrantService struct {
	v1connect.UnimplementedAccessGrantServiceHandler
	store          *store.Store
	licenseService *enterprise.LicenseService
	webhookManager *webhook.Manager
	bus            *bus.Bus
}

// NewAccessGrantService returns a new access grant service instance.
func NewAccessGrantService(store *store.Store, licenseService *enterprise.LicenseService, webhookManager *webhook.Manager, bus *bus.Bus) *AccessGrantService {
	return &AccessGrantService{
		store:          store,
		licenseService: licenseService,
		webhookManager: webhookManager,
		bus:            bus,
	}
}

// GetAccessGrant gets an access grant by name.
func (s *AccessGrantService) GetAccessGrant(ctx context.Context, request *v1pb.GetAccessGrantRequest) (*v1pb.AccessGrant, error) {
	req := request
	projectID, accessGrantID, err := common.GetProjectIDAccessGrantID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	grant, err := s.store.GetAccessGrant(ctx, &store.FindAccessGrantMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ID:        &accessGrantID,
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get access grant: %v", err).WithCause(err)
	}
	if grant == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "access grant %q not found", req.Name)
	}

	return convertToAccessGrant(grant), nil
}

// ListAccessGrants lists access grants in a project.
func (s *AccessGrantService) ListAccessGrants(ctx context.Context, request *v1pb.ListAccessGrantsRequest) (*v1pb.ListAccessGrantsResponse, error) {
	req := request
	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.PageToken,
		limit:   int(req.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindAccessGrantMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: &projectID,
		Limit:     &limitPlusOne,
		Offset:    &offset.offset,
	}

	if req.Filter != "" {
		filterQ, err := store.GetListAccessGrantFilter(req.Filter)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		find.FilterQ = filterQ
	}

	orderByKeys, err := store.GetAccessGrantOrders(req.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	find.OrderByKeys = orderByKeys

	grants, err := s.store.ListAccessGrants(ctx, find)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list access grants: %v", err).WithCause(err)
	}

	resp := &v1pb.ListAccessGrantsResponse{}
	if len(grants) == limitPlusOne {
		nextPageToken, err := offset.getNextPageToken()
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		resp.NextPageToken = nextPageToken
		grants = grants[:offset.limit]
	}
	for _, grant := range grants {
		resp.AccessGrants = append(resp.AccessGrants, convertToAccessGrant(grant))
	}

	return resp, nil
}

// CreateAccessGrant creates an access grant.
func (s *AccessGrantService) CreateAccessGrant(ctx context.Context, request *v1pb.CreateAccessGrantRequest) (*v1pb.AccessGrant, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_JIT); err != nil {
		return nil, featureAccessError(err)
	}
	req := request
	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	ag := req.AccessGrant
	if ag == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "access_grant is required")
	}
	if len(ag.Targets) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "targets is required")
	}
	if ag.Query == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "query is required")
	}
	if ag.Reason == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "reason is required")
	}

	// Validate every target before creating any access-grant or issue rows.
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, engine, err := s.validateAccessGrantTargets(ctx, projectID, ag.Targets)
	if err != nil {
		return nil, err
	}
	if err := refuseAccessGrantWithoutJIT(project); err != nil {
		return nil, err
	}
	if ok, err := isReadOnlyStatementForAccessGrant(ctx, engine, ag.Query); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid query: %v", err).WithCause(err)
	} else if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only read-only statements are allowed in access grants")
	}

	// Derive the creator from the authenticated caller. The client-supplied
	// creator field is OUTPUT_ONLY and must never be trusted, otherwise any
	// caller could forge grants and issues attributed to an arbitrary identity.
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user not found")
	}
	creatorEmail := user.Email

	var expireTime *time.Time
	var requestedDuration *durationpb.Duration
	switch exp := ag.Expiration.(type) {
	case *v1pb.AccessGrant_ExpireTime:
		if exp.ExpireTime == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "expire_time is required")
		}
		expireTime = new(exp.ExpireTime.AsTime())
	case *v1pb.AccessGrant_Ttl:
		if exp.Ttl == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "ttl is required")
		}
		// Store the requested duration; expire_time will be computed at activation time.
		requestedDuration = exp.Ttl
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "expiration (expire_time or ttl) is required")
	}

	// Enforce the workspace maximum request expiration cap on the requested access
	// window, matching the request-role flow and the client-side cap.
	workspaceProfileSetting, err := s.store.GetWorkspaceProfileSetting(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "failed to get workspace profile setting")
	}
	if maximumRequestExpiration := workspaceProfileSetting.GetMaximumRequestExpiration(); maximumRequestExpiration != nil {
		maxExpireTime := time.Now().Add(maximumRequestExpiration.AsDuration())
		if (expireTime != nil && expireTime.After(maxExpireTime)) ||
			(requestedDuration != nil && requestedDuration.AsDuration() > maximumRequestExpiration.AsDuration()) {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "expiration exceeds maximum access grant expiration %s", maximumRequestExpiration.AsDuration())
		}
	}

	payload := &storepb.AccessGrantPayload{
		Targets:           ag.Targets,
		Query:             ag.Query,
		Unmask:            ag.Unmask,
		Export:            ag.Export,
		Reason:            ag.Reason,
		RequestedDuration: requestedDuration,
		Schema:            ag.Schema,
		Container:         ag.Container,
	}
	// Decided once and saved on the issue: the workflow skips a done finding, so
	// a later rule edit cannot change whether this request waits for a person.
	approval, riskLevel, err := review.EvaluateAccessGrantApproval(ctx, s.store, project, payload)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to evaluate the approval rules for this access grant: %v", err).WithCause(err)
	}
	if err := confirmUnattendedAccess(ctx, v1connect.AccessGrantServiceCreateAccessGrantProcedure, req, approval, ag); err != nil {
		return nil, err
	}

	grant, err := s.store.CreateAccessGrant(ctx, &store.AccessGrantMessage{
		ProjectID:  projectID,
		Creator:    creatorEmail,
		Status:     storepb.AccessGrant_PENDING,
		ExpireTime: expireTime,
		Payload:    payload,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create access grant: %v", err).WithCause(err)
	}

	issue, err := s.store.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    projectID,
		CreatorEmail: creatorEmail,
		Title:        fmt.Sprintf("Access grant request by %s", creatorEmail),
		Type:         storepb.Issue_ACCESS_GRANT,
		Description:  ag.Reason,
		Payload: &storepb.Issue{
			Approval:      approval,
			RiskLevel:     riskLevel,
			AccessGrantId: grant.ID,
		},
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create issue: %v", err).WithCause(err)
	}

	grant.Payload.IssueId = int64(issue.UID)
	grant, err = s.store.UpdateAccessGrant(ctx, grant.ID, &store.UpdateAccessGrantMessage{
		Payload: grant.Payload,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to update access grant payload: %v", err).WithCause(err)
	}

	issue, err = startIssueWorkflow(ctx, s.store, s.webhookManager, s.licenseService, s.bus, project, creatorEmail, creatorEmail, issue)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	// A saved finding emits no approval event, so notify the approvers here.
	review.NotifyApprovalRequested(ctx, s.store, s.webhookManager, issue, project)
	if issue.Status == storepb.Issue_DONE {
		grant, err = s.store.GetAccessGrant(ctx, &store.FindAccessGrantMessage{
			Workspace: common.GetWorkspaceIDFromContext(ctx),
			ID:        &grant.ID,
		})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get access grant %v: %v", grant.ID, err).WithCause(err)
		}
	}

	return convertToAccessGrant(grant), nil
}

// confirmUnattendedAccess asks the user before an MCP request for grant that
// counts as approved with no person involved: an approved grant takes effect at
// once.
func confirmUnattendedAccess(ctx context.Context, procedure string, request proto.Message, approval *storepb.IssuePayloadApproval, grant *v1pb.AccessGrant) error {
	approved, err := utils.CheckApprovalApproved(approval)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check the approval finding: %v", err).WithCause(err)
	}
	if !mcpSession(ctx) {
		return nil
	}
	if !approved {
		return refuseAnsweredRequest(ctx)
	}
	if err := refuseMCPConfirmation(ctx, procedure, request); err != nil {
		return err
	}
	b := &mcpFormBuilder{change: &auth.MCPChange{Actions: []auth.MCPAction{auth.MCPActionRequestAccess}}}
	what := "access"
	if grant.GetUnmask() {
		what = "unmasked access"
	}
	if grant.GetExport() {
		what += " with export"
	}
	b.title("Request access", "Request %s", what)
	ends := mcpNeverEnds
	if grant.GetExpireTime() != nil {
		ends = mcpEndsAt(grant.GetExpireTime().AsTime())
	} else if grant.GetTtl() != nil {
		ends = mcpEndsAfter(grant.GetTtl().AsDuration())
	}
	b.lead("%s %s", mcpGrantedWithoutApproval, ends)
	b.accessTargets(grant, "")
	b.accessQuery(grant)
	_, err = confirmMCPChange(ctx, procedure, request, b.change, nil)
	return err
}

// refuseAccessGrantWithoutJIT refuses a request in a project that does not allow
// just-in-time access: SQLService.preCheckAccess ignores every grant there.
func refuseAccessGrantWithoutJIT(project *store.ProjectMessage) error {
	if project.Setting.GetAllowJustInTimeAccess() {
		return nil
	}
	return connect.Errorf(connect.CodeFailedPrecondition,
		`just-in-time access is off for project %q, so an access grant there would not apply; `+
			`a project owner can turn on "Allow access grants" in the project settings`, project.ResourceID)
}

// validateAccessGrantTargets returns the project and the engine of the first target.
func (s *AccessGrantService) validateAccessGrantTargets(ctx context.Context, projectID string, targets []string) (*store.ProjectMessage, storepb.Engine, error) {
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, 0, connect.Errorf(connect.CodeInternal, "failed to get project %q: %v", projectID, err).WithCause(err)
	}
	if project == nil || project.Deleted {
		return nil, 0, connect.Errorf(connect.CodeNotFound, "project %q not found", projectID)
	}

	databases, err := listDatabasesByName(ctx, s.store, targets, false)
	if err != nil {
		return nil, 0, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	var engine storepb.Engine
	for i, target := range targets {
		targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(target)
		if err != nil {
			return nil, 0, connect.Errorf(connect.CodeInvalidArgument, "invalid target %q: %v", target, err).WithCause(err)
		}
		if targetProjectID != nil && *targetProjectID != projectID {
			return nil, 0, connect.Errorf(connect.CodeNotFound, "database %q not found in project %q", target, projectID)
		}
		database := databases[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName}]
		if database == nil || database.ProjectID != projectID {
			return nil, 0, connect.Errorf(connect.CodeNotFound, "database %q not found in project %q", target, projectID)
		}
		if validateInstanceOwner(targetProjectID, instanceID, database.InstanceProjectID) != nil {
			return nil, 0, connect.Errorf(connect.CodeInvalidArgument, "target %q is not canonical for its instance", target)
		}
		if i == 0 {
			engine = database.Engine
		}
	}
	return project, engine, nil
}

// ActivateAccessGrant activates a revoked access grant whose request was approved.
func (s *AccessGrantService) ActivateAccessGrant(ctx context.Context, request *v1pb.ActivateAccessGrantRequest) (*v1pb.AccessGrant, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_JIT); err != nil {
		return nil, featureAccessError(err)
	}

	grant, err := getAccessGrant(ctx, s.store, request.Name)
	if err != nil {
		return nil, err
	}
	if err := s.refuseUnapprovedActivation(ctx, grant); err != nil {
		return nil, err
	}
	if grant.Status != storepb.AccessGrant_ACTIVE {
		if err := endOfChecks(ctx); err != nil {
			return nil, err
		}
		grant, err = activateAccessGrant(ctx, s.store, request.Name, false /* do not refresh expire time */)
		if err != nil {
			return nil, err
		}
	}

	return convertToAccessGrant(grant), nil
}

// refuseUnapprovedActivation refuses to activate a grant that has expired or
// that nobody approved. A revoked grant may never have been approved, so its
// request's approval decides.
func (s *AccessGrantService) refuseUnapprovedActivation(ctx context.Context, grant *store.AccessGrantMessage) error {
	if grant.ExpireTime != nil && !grant.ExpireTime.After(time.Now()) {
		return connect.NewError(connect.CodeFailedPrecondition, "the access grant has expired, so request a new one")
	}
	switch grant.Status {
	case storepb.AccessGrant_ACTIVE:
		return nil
	case storepb.AccessGrant_PENDING:
		return connect.NewError(connect.CodeFailedPrecondition, "the access grant is waiting for approval")
	default:
	}
	var approved bool
	if issueUID := grant.Payload.GetIssueId(); issueUID != 0 {
		issue, err := s.store.GetIssue(ctx, &store.FindIssueMessage{
			Workspace:  common.GetWorkspaceIDFromContext(ctx),
			ProjectIDs: []string{grant.ProjectID},
			UID:        &issueUID,
		})
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to get the access grant's request: %v", err).WithCause(err)
		}
		if issue != nil && issue.Payload.GetAccessGrantId() == grant.ID {
			approved, err = utils.CheckIssueApproved(issue)
			if err != nil {
				return connect.Errorf(connect.CodeInternal, "failed to check the approval of the access grant's request: %v", err).WithCause(err)
			}
		}
	}
	if !approved {
		return connect.NewError(connect.CodeFailedPrecondition, "the request for this access grant was not approved")
	}
	return nil
}

func getAccessGrant(ctx context.Context, stores *store.Store, accessGrantName string) (*store.AccessGrantMessage, error) {
	projectID, accessGrantID, err := common.GetProjectIDAccessGrantID(accessGrantName)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	grant, err := stores.GetAccessGrant(ctx, &store.FindAccessGrantMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ID:        &accessGrantID,
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get access grant: %v", err).WithCause(err)
	}
	if grant == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "access grant %q not found", accessGrantName)
	}
	return grant, nil
}

func activateAccessGrant(ctx context.Context, stores *store.Store, accessGrantName string, refreshExpireTime bool) (*store.AccessGrantMessage, error) {
	grant, err := getAccessGrant(ctx, stores, accessGrantName)
	if err != nil {
		return nil, err
	}

	update := &store.UpdateAccessGrantMessage{
		Status: new(storepb.AccessGrant_ACTIVE),
	}

	// If the grant was created with a TTL, compute expire_time at activation time.
	if refreshExpireTime && grant.Payload != nil && grant.Payload.RequestedDuration != nil {
		update.ExpireTime = new(time.Now().Add(grant.Payload.RequestedDuration.AsDuration()))
	}

	updated, err := stores.UpdateAccessGrant(ctx, grant.ID, update)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to activate access grant: %v", err).WithCause(err)
	}

	return updated, nil
}

// RevokeAccessGrant revokes an active access grant.
func (s *AccessGrantService) RevokeAccessGrant(ctx context.Context, request *v1pb.RevokeAccessGrantRequest) (*v1pb.AccessGrant, error) {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_JIT); err != nil {
		return nil, featureAccessError(err)
	}
	req := request
	projectID, accessGrantID, err := common.GetProjectIDAccessGrantID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	grant, err := s.store.GetAccessGrant(ctx, &store.FindAccessGrantMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ID:        &accessGrantID,
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get access grant: %v", err).WithCause(err)
	}
	if grant == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "access grant %q not found", req.Name)
	}
	if grant.Status != storepb.AccessGrant_ACTIVE {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "access grant %q is not in ACTIVE status", req.Name)
	}

	updated, err := s.store.UpdateAccessGrant(ctx, accessGrantID, &store.UpdateAccessGrantMessage{
		Status: new(storepb.AccessGrant_REVOKED),
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to revoke access grant: %v", err).WithCause(err)
	}

	return convertToAccessGrant(updated), nil
}

// SearchMyAccessGrants searches access grants created by the caller.
func (s *AccessGrantService) SearchMyAccessGrants(ctx context.Context, request *v1pb.SearchMyAccessGrantsRequest) (*v1pb.SearchMyAccessGrantsResponse, error) {
	req := request
	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user not found")
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.PageToken,
		limit:   int(req.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindAccessGrantMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: &projectID,
		Creator:   &user.Email,
		Limit:     &limitPlusOne,
		Offset:    &offset.offset,
	}

	if req.Filter != "" {
		filterQ, err := store.GetListAccessGrantFilter(req.Filter)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		find.FilterQ = filterQ
	}

	orderByKeys, err := store.GetAccessGrantOrders(req.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	find.OrderByKeys = orderByKeys

	grants, err := s.store.ListAccessGrants(ctx, find)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to search access grants: %v", err).WithCause(err)
	}

	resp := &v1pb.SearchMyAccessGrantsResponse{}
	if len(grants) == limitPlusOne {
		nextPageToken, err := offset.getNextPageToken()
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		resp.NextPageToken = nextPageToken
		grants = grants[:offset.limit]
	}
	for _, grant := range grants {
		resp.AccessGrants = append(resp.AccessGrants, convertToAccessGrant(grant))
	}

	return resp, nil
}

func convertToAccessGrant(msg *store.AccessGrantMessage) *v1pb.AccessGrant {
	ag := &v1pb.AccessGrant{
		Name:       common.FormatAccessGrant(msg.ProjectID, msg.ID),
		Creator:    common.FormatUserEmail(msg.Creator),
		Status:     convertToAccessGrantStatus(msg.Status),
		CreateTime: timestamppb.New(msg.CreatedAt),
		UpdateTime: timestamppb.New(msg.UpdatedAt),
	}
	if msg.ExpireTime != nil {
		ag.Expiration = &v1pb.AccessGrant_ExpireTime{ExpireTime: timestamppb.New(*msg.ExpireTime)}
	}
	if p := msg.Payload; p != nil {
		ag.Targets = p.Targets
		ag.Query = p.Query
		ag.Unmask = p.Unmask
		ag.Export = p.Export
		ag.Reason = p.Reason
		ag.Schema = p.Schema
		ag.Container = p.Container
		if p.IssueId != 0 {
			ag.Issue = common.FormatIssue(msg.ProjectID, p.IssueId)
		}
		if ag.Expiration == nil && p.RequestedDuration != nil {
			ag.Expiration = &v1pb.AccessGrant_Ttl{
				Ttl: p.RequestedDuration,
			}
		}
	}
	return ag
}

func convertToAccessGrantStatus(status storepb.AccessGrant_Status) v1pb.AccessGrant_Status {
	switch status {
	case storepb.AccessGrant_PENDING:
		return v1pb.AccessGrant_PENDING
	case storepb.AccessGrant_ACTIVE:
		return v1pb.AccessGrant_ACTIVE
	case storepb.AccessGrant_REVOKED:
		return v1pb.AccessGrant_REVOKED
	default:
		return v1pb.AccessGrant_STATUS_UNSPECIFIED
	}
}

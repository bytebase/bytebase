package v1

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/review"
	"github.com/bytebase/bytebase/backend/component/webhook"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// ApproveIssue approves the approval flow of the issue.
func (s *IssueService) ApproveIssue(ctx context.Context, req *v1pb.ApproveIssueRequest) (*v1pb.Issue, error) {
	return s.reviewIssue(ctx, req.Name, req.Comment, review.ActionApprove)
}

// RejectIssue rejects an issue.
func (s *IssueService) RejectIssue(ctx context.Context, req *v1pb.RejectIssueRequest) (*v1pb.Issue, error) {
	return s.reviewIssue(ctx, req.Name, req.Comment, review.ActionReject)
}

// RequestIssue requests an issue after rejection.
func (s *IssueService) RequestIssue(ctx context.Context, req *v1pb.RequestIssueRequest) (*v1pb.Issue, error) {
	return s.reviewIssue(ctx, req.Name, req.Comment, review.ActionRequest)
}

func (s *IssueService) reviewIssue(ctx context.Context, name, comment string, action review.Action) (*v1pb.Issue, error) {
	projectID, issueUID, err := common.GetProjectIDIssueUID(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	if mcpSession(ctx) {
		issue, err := s.store.GetIssue(ctx, &store.FindIssueMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectIDs: []string{projectID}, UID: &issueUID})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get issue: %v", err).WithCause(err)
		}
		// The workflow answers for a missing issue. It checks the creator last, and
		// both the row's refusal and its own tell about an issue the caller may not read.
		switch {
		case issue == nil:
		case action != review.ActionRequest:
			err = refuseUnsupportedMCPIssueType(ctx, issue.Type)
		case !canRequestIssue(issue.CreatorEmail, user):
			err = connect.NewError(connect.CodePermissionDenied, "cannot request issues because you are not the issue creator")
		default:
			err = refuseMCPIssueRow(ctx, v1connect.IssueServiceRequestIssueProcedure, issue)
		}
		if err != nil {
			return nil, err
		}
	}
	result, err := s.reviewWorkflow.ReviewIssue(ctx, review.IssueInput{
		Workspace:           common.GetWorkspaceIDFromContext(ctx),
		ProjectID:           projectID,
		IssueUID:            issueUID,
		Actor:               user,
		Action:              action,
		Comment:             comment,
		ConfirmedUpdateTime: confirmedUpdateTime(ctx),
	})
	if err != nil {
		return nil, mapReviewError(ctx, err, action)
	}

	createRollout := false
	for _, event := range result.Events {
		switch event := event.(type) {
		case review.IssueCommentEvent:
			if _, err := s.store.CreateIssueComments(ctx, event.ActorEmail, &store.IssueCommentMessage{
				ProjectID: result.Issue.ProjectID,
				IssueUID:  result.Issue.UID,
				Payload: &storepb.IssueCommentPayload{
					Comment: event.Comment,
					Event: &storepb.IssueCommentPayload_Approval_{
						Approval: &storepb.IssueCommentPayload_Approval{Status: event.ApprovalStatus},
					},
				},
			}); err != nil {
				slog.Warn("failed to create issue comment", log.BBError(err))
			}
		case review.ApprovalRequestedEvent:
			review.NotifyApprovalRequested(ctx, s.store, s.webhookManager, result.Issue, result.Project)
		case review.IssueApprovedEvent:
			review.NotifyIssueApproved(ctx, s.store, s.webhookManager, result.Issue, result.Project, user)
		case review.IssueSentBackEvent:
			creator, err := s.store.GetAccountByEmail(ctx, result.Issue.CreatorEmail)
			if err != nil {
				slog.Warn("failed to get issue creator", log.BBError(err))
				return nil, connect.Errorf(connect.CodeInternal, "failed to get issue creator: %v", err).WithCause(err)
			}
			s.webhookManager.CreateEvent(ctx, &webhook.Event{
				Type:    storepb.Activity_ISSUE_SENT_BACK,
				Project: webhook.NewProject(result.Project),
				SentBack: &webhook.EventIssueSentBack{
					Approver: &webhook.User{Name: user.Name, Email: user.Email, Phone: user.Phone},
					Creator:  &webhook.User{Name: creator.Name, Email: creator.Email, Phone: creator.Phone},
					Issue:    webhook.NewIssue(result.Issue),
					Reason:   comment,
				},
			})
		case review.CompleteAccessRequestEvent:
			completed, err := completeAccessRequestIssue(ctx, s.store, user.Email, result.Issue)
			if err != nil {
				slog.Debug("failed to complete role grant issue", log.BBError(err))
			} else {
				result.Issue = completed
			}
		case review.CreateRolloutEvent:
			createRollout = true
		default:
			return nil, connect.Errorf(connect.CodeInternal, "unexpected review event %T", event)
		}
	}

	converted, err := s.convertToIssue(result.Issue)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert to issue: %v", err).WithCause(err)
	}
	if createRollout && result.Issue.PlanUID != nil {
		s.bus.RolloutCreationChan <- bus.PlanRef{ProjectID: result.Issue.ProjectID, PlanID: *result.Issue.PlanUID}
	}
	return converted, nil
}

// confirmedUpdateTime returns the issue version an MCP confirmation applies
// to. The MCP gate has checked that it names this procedure and issue.
func confirmedUpdateTime(ctx context.Context) *time.Time {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok {
		return nil
	}
	return &confirmed.IssueUpdateTime
}

// refuseUnsupportedMCPIssueType is the allow-list of issue types an MCP session
// decides. The gate has checked the confirmation, but it sees only the issue's
// name and not its type.
func refuseUnsupportedMCPIssueType(ctx context.Context, issueType storepb.Issue_Type) error {
	if !mcpSession(ctx) {
		return nil
	}
	switch issueType {
	case storepb.Issue_DATABASE_CHANGE, storepb.Issue_ACCESS_GRANT, storepb.Issue_ROLE_GRANT:
		return nil
	default:
		return permissionDeniedError(ctx, errors.New("an MCP session may not decide an issue of this type. "+mcpConsoleWayOut))
	}
}

func mapReviewError(ctx context.Context, err error, action review.Action) error {
	var workflowErr *review.Error
	if !errors.As(err, &workflowErr) {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	switch workflowErr.Code {
	case review.ErrorNotFound:
		return connect.NewError(connect.CodeNotFound, workflowErr.Error()).WithCause(workflowErr)
	case review.ErrorInvalidAction:
		return connect.NewError(connect.CodeInvalidArgument, workflowErr.Error()).WithCause(workflowErr)
	case review.ErrorFailedPrecondition:
		return connect.NewError(connect.CodeFailedPrecondition, workflowErr.Error()).WithCause(workflowErr)
	case review.ErrorPermissionDenied:
		// ApproveIssue and RejectIssue carry no permission option, so the
		// approver-role check is the method's only permission check. The other
		// two refusals with this code are a project self-approval setting and
		// an issue-ownership rule, which the design leaves unmarked.
		if workflowErr.Reason == review.ReasonApproverRoleRequired {
			return permissionDeniedError(ctx, workflowErr)
		}
		return connect.NewError(connect.CodePermissionDenied, workflowErr.Error()).WithCause(workflowErr)
	case review.ErrorConflict:
		verb := "request issue"
		switch action {
		case review.ActionApprove:
			verb = "approve"
		case review.ActionReject:
			verb = "reject"
		case review.ActionRequest:
		default:
			return connect.Errorf(connect.CodeInternal, "unexpected review action %d", action)
		}
		cause := "approval finding is stale"
		if workflowErr.Reason == review.ReasonChangedSinceConfirmed {
			cause = "the issue changed after the decision was confirmed"
		}
		return connect.Errorf(connect.CodeFailedPrecondition, "cannot %s because %s", verb, cause)
	default:
		return connect.NewError(connect.CodeInternal, workflowErr.Error()).WithCause(workflowErr)
	}
}

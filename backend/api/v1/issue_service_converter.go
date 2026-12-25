package v1

import (
	"log/slog"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// convertToIssues converts a page the store has already filtered. Nothing may be
// dropped here: the page token is minted from the row count the store returned.
func (s *IssueService) convertToIssues(issues []*store.IssueMessage) ([]*v1pb.Issue, error) {
	var converted []*v1pb.Issue
	for _, issue := range issues {
		v1Issue, err := s.convertToIssue(issue)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to convert to issue")
		}
		converted = append(converted, v1Issue)
	}
	return converted, nil
}

// nolint:unparam
func (*IssueService) convertToIssue(issue *store.IssueMessage) (*v1pb.Issue, error) {
	issuePayload := issue.Payload

	roleGrant := issuePayload.RoleGrant
	// A completed request shows its stored condition, which is what it granted.
	if issue.Status != storepb.Issue_DONE {
		limited, err := roleGrantWithEnd(issue)
		if err != nil {
			// One unreadable condition must not fail a whole list. Completing the
			// request stops on the same error, so it never grants the role.
			slog.Warn("failed to limit role grant", slog.String("issue", common.FormatIssue(issue.ProjectID, issue.UID)), log.BBError(err))
		} else {
			roleGrant = limited
		}
	}

	issueV1 := &v1pb.Issue{
		Name:        common.FormatIssue(issue.ProjectID, issue.UID),
		Title:       issue.Title,
		Description: issue.Description,
		Type:        convertToIssueType(issue.Type),
		Status:      convertToIssueStatus(issue.Status),
		Creator:     common.FormatUserEmail(issue.CreatorEmail),
		CreateTime:  timestamppb.New(issue.CreatedAt),
		UpdateTime:  timestamppb.New(issue.UpdatedAt),
		RoleGrant:   convertToRoleGrant(roleGrant),
		Labels:      issuePayload.Labels,
		Draft:       issuePayload.GetDraft(),
	}

	if issuePayload.AccessGrantId != "" {
		issueV1.AccessGrant = common.FormatAccessGrant(issue.ProjectID, issuePayload.AccessGrantId)
	}

	if issue.PlanUID != nil {
		issueV1.Plan = common.FormatPlan(issue.ProjectID, *issue.PlanUID)
	}

	approval := issuePayload.GetApproval()
	issueV1.RiskLevel = convertToIssueRiskLevel(issuePayload.GetRiskLevel())
	if template := approval.GetApprovalTemplate(); template != nil {
		issueV1.ApprovalTemplate = convertToApprovalTemplate(template)
	}
	for _, approver := range approval.GetApprovers() {
		convertedApprover := &v1pb.Issue_Approver{
			Status:    v1pb.Issue_Approver_Status(approver.GetStatus()),
			Principal: approver.GetPrincipal(),
		}
		issueV1.Approvers = append(issueV1.Approvers, convertedApprover)
	}
	issueV1.ApprovalStatus = store.ComputeApprovalStatus(approval)

	return issueV1, nil
}

func convertToIssueType(t storepb.Issue_Type) v1pb.Issue_Type {
	switch t {
	case storepb.Issue_DATABASE_CHANGE:
		return v1pb.Issue_DATABASE_CHANGE
	case storepb.Issue_ROLE_GRANT:
		return v1pb.Issue_ROLE_GRANT
	case storepb.Issue_ACCESS_GRANT:
		return v1pb.Issue_ACCESS_GRANT
	default:
		return v1pb.Issue_TYPE_UNSPECIFIED
	}
}

func convertToAPIIssueType(t v1pb.Issue_Type) (storepb.Issue_Type, error) {
	switch t {
	case v1pb.Issue_DATABASE_CHANGE:
		return storepb.Issue_DATABASE_CHANGE, nil
	case v1pb.Issue_ROLE_GRANT:
		return storepb.Issue_ROLE_GRANT, nil
	case v1pb.Issue_ACCESS_GRANT:
		return storepb.Issue_ACCESS_GRANT, nil
	default:
		return storepb.Issue_ISSUE_TYPE_UNSPECIFIED, errors.Errorf("invalid issue type %v", t)
	}
}

func convertToAPIIssueStatus(status v1pb.IssueStatus) (storepb.Issue_Status, error) {
	switch status {
	case v1pb.IssueStatus_OPEN:
		return storepb.Issue_OPEN, nil
	case v1pb.IssueStatus_DONE:
		return storepb.Issue_DONE, nil
	case v1pb.IssueStatus_CANCELED:
		return storepb.Issue_CANCELED, nil
	default:
		return storepb.Issue_ISSUE_STATUS_UNSPECIFIED, errors.Errorf("invalid issue status %v", status)
	}
}

func convertToIssueStatus(status storepb.Issue_Status) v1pb.IssueStatus {
	switch status {
	case storepb.Issue_OPEN:
		return v1pb.IssueStatus_OPEN
	case storepb.Issue_DONE:
		return v1pb.IssueStatus_DONE
	case storepb.Issue_CANCELED:
		return v1pb.IssueStatus_CANCELED
	default:
		return v1pb.IssueStatus_ISSUE_STATUS_UNSPECIFIED
	}
}

func convertToAPIRiskLevel(riskLevel v1pb.RiskLevel) (storepb.RiskLevel, error) {
	switch riskLevel {
	case v1pb.RiskLevel_LOW:
		return storepb.RiskLevel_LOW, nil
	case v1pb.RiskLevel_MODERATE:
		return storepb.RiskLevel_MODERATE, nil
	case v1pb.RiskLevel_HIGH:
		return storepb.RiskLevel_HIGH, nil
	default:
		return storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.Errorf("invalid risk level %v", riskLevel)
	}
}

func convertToIssueRiskLevel(riskLevel storepb.RiskLevel) v1pb.RiskLevel {
	switch riskLevel {
	case storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED:
		return v1pb.RiskLevel_RISK_LEVEL_UNSPECIFIED
	case storepb.RiskLevel_LOW:
		return v1pb.RiskLevel_LOW
	case storepb.RiskLevel_MODERATE:
		return v1pb.RiskLevel_MODERATE
	case storepb.RiskLevel_HIGH:
		return v1pb.RiskLevel_HIGH
	default:
		return v1pb.RiskLevel_RISK_LEVEL_UNSPECIFIED
	}
}

func convertToApprovalTemplate(template *storepb.ApprovalTemplate) *v1pb.ApprovalTemplate {
	return &v1pb.ApprovalTemplate{
		Flow:        convertToApprovalFlow(template.Flow),
		Title:       template.Title,
		Description: template.Description,
	}
}

func convertToApprovalFlow(flow *storepb.ApprovalFlow) *v1pb.ApprovalFlow {
	return &v1pb.ApprovalFlow{
		Roles: flow.Roles,
	}
}

func convertToRoleGrant(v *storepb.RoleGrant) *v1pb.RoleGrant {
	if v == nil {
		return nil
	}
	return &v1pb.RoleGrant{
		Role:       v.Role,
		User:       v.User,
		Condition:  v.Condition,
		Expiration: v.Expiration,
	}
}

func convertToIssueComments(issueName string, issueComments []*store.IssueCommentMessage) []*v1pb.IssueComment {
	var res []*v1pb.IssueComment
	for _, ic := range issueComments {
		res = append(res, convertToIssueComment(issueName, ic))
	}
	return res
}

// convertToIssueCommentReviewMetadata casts across the mirrored store and v1
// enums; TestReviewRuleTypeEnumsMirror holds the rule numbering together.
func convertToIssueCommentReviewMetadata(metadata *storepb.IssueCommentPayload_ReviewMetadata) *v1pb.IssueComment_ReviewMetadata {
	return &v1pb.IssueComment_ReviewMetadata{
		RuleType:   v1pb.ReviewRuleType(metadata.RuleType),
		Priority:   v1pb.IssueComment_ReviewMetadata_Priority(metadata.Priority),
		Targets:    metadata.Targets,
		Superseded: metadata.Superseded,
		Attempt:    metadata.Attempt,
		Codes:      metadata.Codes,
		Title:      metadata.Title,
	}
}

func convertToIssueComment(issueName string, ic *store.IssueCommentMessage) *v1pb.IssueComment {
	r := &v1pb.IssueComment{
		Comment:    ic.Payload.Comment,
		CreateTime: timestamppb.New(ic.CreatedAt),
		UpdateTime: timestamppb.New(ic.UpdatedAt),
		Name:       common.FormatIssueComment(issueName, ic.ResourceID),
	}
	// A review result or run completion has no creator: the review posted it.
	if ic.CreatorEmail != "" {
		r.Creator = common.FormatUserEmail(ic.CreatorEmail)
	}

	if ic.ParentID != nil {
		root := common.FormatIssueComment(issueName, *ic.ParentID)
		r.Root = &root
	}
	if ic.ThreadState != nil {
		state := v1pb.IssueComment_OPEN
		if *ic.ThreadState == store.ThreadStateResolved {
			state = v1pb.IssueComment_RESOLVED
		}
		r.ThreadState = &state
	}
	if anchor := ic.Payload.GetStatementAnchor(); anchor != nil {
		r.StatementAnchor = &v1pb.StatementAnchor{
			Spec:          anchor.SpecId,
			SheetSha256:   anchor.SheetSha256,
			StartPosition: convertToPosition(anchor.StartPosition),
			EndPosition:   convertToPosition(anchor.EndPosition),
		}
	}
	if metadata := ic.Payload.GetReviewMetadata(); metadata != nil {
		r.ReviewMetadata = convertToIssueCommentReviewMetadata(metadata)
	}

	switch e := ic.Payload.Event.(type) {
	case *storepb.IssueCommentPayload_Approval_:
		r.Event = convertToIssueCommentEventApproval(e)
	case *storepb.IssueCommentPayload_IssueUpdate_:
		r.Event = convertToIssueCommentEventIssueUpdate(e)
	case *storepb.IssueCommentPayload_ReviewSubmission_:
		r.Event = &v1pb.IssueComment_ReviewSubmission_{
			ReviewSubmission: &v1pb.IssueComment_ReviewSubmission{},
		}
	case *storepb.IssueCommentPayload_ReviewRunCompletion_:
		completion := e.ReviewRunCompletion
		r.Event = &v1pb.IssueComment_ReviewRunCompletion_{
			ReviewRunCompletion: &v1pb.IssueComment_ReviewRunCompletion{
				Attempt:         completion.Attempt,
				PostedCount:     completion.PostedCount,
				KeptCount:       completion.KeptCount,
				SupersededCount: completion.SupersededCount,
			},
		}
	case *storepb.IssueCommentPayload_PlanUpdate_:
		projectID, _, _ := common.GetProjectIDIssueUID(issueName)
		r.Event = convertToIssueCommentEventPlanUpdate(projectID, e)
	default:
	}

	return r
}

func convertToIssueCommentEventApproval(a *storepb.IssueCommentPayload_Approval_) *v1pb.IssueComment_Approval_ {
	return &v1pb.IssueComment_Approval_{
		Approval: &v1pb.IssueComment_Approval{
			Status: convertToIssueCommentEventApprovalStatus(a.Approval.Status),
		},
	}
}

func convertToIssueCommentEventIssueUpdate(u *storepb.IssueCommentPayload_IssueUpdate_) *v1pb.IssueComment_IssueUpdate_ {
	return &v1pb.IssueComment_IssueUpdate_{
		IssueUpdate: &v1pb.IssueComment_IssueUpdate{
			FromTitle:       u.IssueUpdate.FromTitle,
			ToTitle:         u.IssueUpdate.ToTitle,
			FromDescription: u.IssueUpdate.FromDescription,
			ToDescription:   u.IssueUpdate.ToDescription,
			FromStatus:      convertToIssueCommentEventIssueUpdateStatus(u.IssueUpdate.FromStatus),
			ToStatus:        convertToIssueCommentEventIssueUpdateStatus(u.IssueUpdate.ToStatus),
			FromLabels:      u.IssueUpdate.FromLabels,
			ToLabels:        u.IssueUpdate.ToLabels,
		},
	}
}

func convertToIssueCommentEventIssueUpdateStatus(s *storepb.Issue_Status) *v1pb.IssueStatus {
	if s == nil {
		return nil
	}
	var is v1pb.IssueStatus
	switch *s {
	case storepb.Issue_CANCELED:
		is = v1pb.IssueStatus_CANCELED
	case storepb.Issue_DONE:
		is = v1pb.IssueStatus_DONE
	case storepb.Issue_OPEN:
		is = v1pb.IssueStatus_OPEN
	case storepb.Issue_ISSUE_STATUS_UNSPECIFIED:
		is = v1pb.IssueStatus_ISSUE_STATUS_UNSPECIFIED
	default:
		is = v1pb.IssueStatus_ISSUE_STATUS_UNSPECIFIED
	}
	return &is
}

func convertToIssueCommentEventApprovalStatus(s storepb.IssuePayloadApproval_Approver_Status) v1pb.IssueComment_Approval_Status {
	switch s {
	case storepb.IssuePayloadApproval_Approver_APPROVED:
		return v1pb.IssueComment_Approval_APPROVED
	case storepb.IssuePayloadApproval_Approver_PENDING:
		return v1pb.IssueComment_Approval_PENDING
	case storepb.IssuePayloadApproval_Approver_REJECTED:
		return v1pb.IssueComment_Approval_REJECTED
	case storepb.IssuePayloadApproval_Approver_STATUS_UNSPECIFIED:
		return v1pb.IssueComment_Approval_STATUS_UNSPECIFIED
	default:
		return v1pb.IssueComment_Approval_STATUS_UNSPECIFIED
	}
}

func convertToIssueCommentEventPlanUpdate(projectID string, u *storepb.IssueCommentPayload_PlanUpdate_) *v1pb.IssueComment_PlanUpdate_ {
	return &v1pb.IssueComment_PlanUpdate_{
		PlanUpdate: &v1pb.IssueComment_PlanUpdate{
			FromSpecs: convertToPlanSpecs(projectID, u.PlanUpdate.GetFromSpecs()),
			ToSpecs:   convertToPlanSpecs(projectID, u.PlanUpdate.GetToSpecs()),
		},
	}
}

package v1

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// The condition of a role grant is the only thing that ends its access. The
// duration next to it chooses the approvers, so a request is filed with a
// condition that ends no later than its duration.

// roleGrantEndTolerance absorbs the fraction of a second lost by a client that
// sends an end in milliseconds and the duration in whole seconds. The maximum
// role expiration allows it too, or it would refuse an end kept here.
const roleGrantEndTolerance = time.Second

const (
	mcpGrantedWithoutApproval = "It will be granted without approval."
	mcpNeverEnds              = "It never ends."
	// mcpMayNotEnd is for a condition whose end cannot be read from it, which may
	// leave some of the access for good.
	mcpMayNotEnd = "It may never end (see condition)."
)

func mcpEndsAt(end time.Time) string {
	return fmt.Sprintf("It ends %s.", end.UTC().Format("2006-01-02 15:04 MST"))
}

func mcpEndsAfter(d time.Duration) string {
	return fmt.Sprintf("It ends after %s.", readableMCPDuration(d))
}

// The default project's settings cannot be changed, so its switch says nothing
// about what a project owner wants.
func refuseRoleGrantWithoutProjectSwitch(project *store.ProjectMessage) error {
	if project.Setting.GetAllowRequestRole() || common.IsDefaultProject(project.Workspace, project.ResourceID) {
		return nil
	}
	return connect.Errorf(connect.CodeFailedPrecondition,
		`role requests are off for project %q; a project owner can turn on "Allow request role" in the project settings`, project.ResourceID)
}

// endConditionAfter returns the condition of a request filed now, limited to
// end by the duration.
func endConditionAfter(condition *expr.Expr, duration *durationpb.Duration, now time.Time) (*expr.Expr, error) {
	if duration == nil {
		return condition, nil
	}
	if err := duration.CheckValid(); err != nil {
		return nil, errors.Wrap(err, "invalid role grant expiration")
	}
	if duration.AsDuration() <= 0 {
		return nil, errors.New("role grant expiration must be positive")
	}

	return limitConditionEnd(condition, now.Add(duration.AsDuration()))
}

// roleGrantWithEnd returns the issue's role grant with the end its duration
// sets, counted from when it was filed. A request filed before the server
// limited conditions is stored without that end.
func roleGrantWithEnd(issue *store.IssueMessage) (*storepb.RoleGrant, error) {
	roleGrant := issue.Payload.GetRoleGrant()
	if roleGrant.GetExpiration() == nil {
		return roleGrant, nil
	}
	condition, err := limitConditionEnd(roleGrant.Condition, issue.CreatedAt.Add(roleGrant.Expiration.AsDuration()))
	if err != nil {
		return nil, err
	}
	limited := proto.CloneOf(roleGrant)
	limited.Condition = condition
	return limited, nil
}

// limitConditionEnd returns the condition, limited to end at the given time
// unless it already ends by then.
func limitConditionEnd(condition *expr.Expr, limit time.Time) (*expr.Expr, error) {
	expression := condition.GetExpression()
	if expression != "" {
		// Parsing the expression on its own also refuses text such as
		// `a) || (b`, which would escape the parentheses added below.
		end, ok, err := iam.ConditionEnd(expression)
		if err != nil {
			return nil, err
		}
		if ok && !end.After(limit.Add(roleGrantEndTolerance)) {
			return condition, nil
		}
	}

	limited := &expr.Expr{}
	if condition != nil {
		limited = proto.CloneOf(condition)
	}
	limited.Expression = fmt.Sprintf(`%s < timestamp("%s")`, common.CELAttributeRequestTime, limit.UTC().Format(time.RFC3339))
	if expression != "" {
		// The newline ends a trailing comment.
		limited.Expression = fmt.Sprintf("(%s\n) && %s", expression, limited.Expression)
	}
	if _, err := common.ValidateProjectMemberCELExpr(limited); err != nil {
		return nil, errors.Wrap(err, "failed to add the expiration to the role grant condition")
	}
	return limited, nil
}

// refuseAnsweredRequest refuses a request that asks nothing when the user has
// answered a form about it: the answer was to something else.
func refuseAnsweredRequest(ctx context.Context) error {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if auth.IsMCPAnswered(ctx) || (ok && !confirmed.Unasked) {
		return noLongerAsks()
	}
	return nil
}

// confirmUnattendedRole asks the user before an MCP request for grant that no
// person has to approve: the role is then given at once. ends says when it ends.
func (s *IssueService) confirmUnattendedRole(ctx context.Context, procedure string, request proto.Message, approval *storepb.IssuePayloadApproval, issue *store.IssueMessage, condition *expr.Expr, ends string) error {
	approved, err := utils.CheckApprovalApproved(approval)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check the approval finding: %v", err).WithCause(err)
	}
	if !approved {
		return refuseAnsweredRequest(ctx)
	}
	if mcpSession(ctx) {
		if err := refuseMCPConfirmation(ctx, procedure, request); err != nil {
			return err
		}
	}
	grant := issue.Payload.GetRoleGrant()
	b := &mcpFormBuilder{change: &auth.MCPChange{Actions: []auth.MCPAction{auth.MCPActionRequestAccess}}}
	b.title("Request role", "Request role %s in project %q", roleText(grant.GetRole()), issue.ProjectID)
	email := strings.TrimPrefix(grant.GetUser(), common.UserNamePrefix)
	if caller, ok := GetUserFromContext(ctx); !ok || caller.Email != email {
		b.change.Title += fmt.Sprintf(" for %q", email)
	}
	b.lead("%s %s", mcpGrantedWithoutApproval, ends)
	warning, err := s.iamManager.DataChangeWarning(ctx, common.GetWorkspaceIDFromContext(ctx), &iam.RoleGrant{Role: grant.GetRole(), Condition: condition.GetExpression()})
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if warning != "" {
		b.lead("%s", warning)
	}
	// The message points to a condition whose end it cannot give, so the condition
	// needs no line that counts it.
	b.minor("Condition: %s", mcpConditionText(condition))
	b.minor("Issue title: %q", issue.Title)
	if issue.Description != "" {
		b.minor("Issue description: %s", mcpIssueText(issue.Description))
	}
	if labels := issue.Payload.GetLabels(); len(labels) > 0 {
		b.minor("Issue labels: %q", labels)
	}
	_, err = confirmMCPChange(ctx, procedure, request, b.change, nil)
	return err
}

// mcpIssueText quotes the start of an issue's own text. It changes nothing about
// what is granted, so a long one must not leave the form without room: 100
// characters take four of its ten rows even where each is two columns wide.
func mcpIssueText(text string) string {
	const shown = 100
	start, cut := common.TruncateString(text, shown)
	if !cut {
		return strconv.Quote(text)
	}
	return fmt.Sprintf("%q… (the first %d of %d characters)", start, shown, utf8.RuneCountInString(text))
}

// roleEndText says when the access under a role's condition ends.
func roleEndText(expression string) (string, error) {
	if expression == "" {
		return mcpNeverEnds, nil
	}
	end, ok, err := iam.ConditionEnd(expression)
	switch {
	case err != nil:
		return "", err
	case ok:
		return mcpEndsAt(end), nil
	case strings.Contains(expression, common.CELAttributeRequestTime):
		return mcpMayNotEnd, nil
	default:
		return mcpNeverEnds, nil
	}
}

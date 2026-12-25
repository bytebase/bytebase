package v1

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/overloads"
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
	mcpMayNotEnd = "It may never end."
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
		end, ok, err := conditionEnd(expression)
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

// conditionEnd returns a time after which the condition is never true. It
// reports false when it cannot find one, which callers must treat as no end.
func conditionEnd(expression string) (time.Time, bool, error) {
	env, err := common.IAMConditionCELEnv()
	if err != nil {
		return time.Time{}, false, errors.Wrap(err, "failed to create cel environment")
	}
	ast, iss := env.Parse(expression)
	if iss.Err() != nil {
		return time.Time{}, false, errors.Wrap(iss.Err(), "failed to parse expression")
	}
	end, ok := exprEnd(ast.NativeRep().Expr())
	return end, ok, nil
}

// confirmUnattendedRole asks the user before an MCP request for grant that no
// person has to approve: the role is then given at once. ends says when it ends.
func (s *IssueService) confirmUnattendedRole(ctx context.Context, procedure string, request proto.Message, approval *storepb.IssuePayloadApproval, issue *store.IssueMessage, condition *expr.Expr, ends string) error {
	approved, err := utils.CheckApprovalApproved(approval)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check the approval finding: %v", err).WithCause(err)
	}
	if !approved {
		if auth.IsMCPAnswered(ctx) {
			return noLongerAsks()
		}
		return nil
	}
	grant := issue.Payload.GetRoleGrant()
	b := &mcpFormBuilder{change: &auth.MCPChange{Actions: []auth.MCPAction{auth.MCPActionRequestProjectRoles}}}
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
	if ends == mcpMayNotEnd {
		b.fact("Condition: %s", mcpConditionText(condition))
	} else {
		b.minor("Condition: %s", mcpConditionText(condition))
	}
	b.minor("Issue title: %q", issue.Title)
	if issue.Description != "" {
		b.minor("Issue description: %q", issue.Description)
	}
	if labels := issue.Payload.GetLabels(); len(labels) > 0 {
		b.minor("Issue labels: %q", labels)
	}
	_, err = confirmMCPChange(ctx, procedure, request, b.change, nil)
	return err
}

// roleEndText says when the access under a role's condition ends.
func roleEndText(expression string) (string, error) {
	if expression == "" {
		return mcpNeverEnds, nil
	}
	end, ok, err := conditionEnd(expression)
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

func exprEnd(e celast.Expr) (time.Time, bool) {
	if e.Kind() != celast.CallKind {
		return time.Time{}, false
	}
	args := e.AsCall().Args()
	switch e.AsCall().FunctionName() {
	case operators.LogicalAnd:
		var earliest time.Time
		found := false
		for _, arg := range args {
			if end, ok := exprEnd(arg); ok && (!found || end.Before(earliest)) {
				earliest, found = end, true
			}
		}
		return earliest, found
	case operators.LogicalOr:
		var latest time.Time
		for _, arg := range args {
			end, ok := exprEnd(arg)
			if !ok {
				return time.Time{}, false
			}
			if end.After(latest) {
				latest = end
			}
		}
		return latest, true
	case operators.Less, operators.LessEquals:
		return upperBound(args[0], args[1])
	case operators.Greater, operators.GreaterEquals:
		return upperBound(args[1], args[0])
	default:
		return time.Time{}, false
	}
}

// upperBound reads request.time on the lower side and timestamp("...") on the
// upper side of a comparison.
func upperBound(lower, upper celast.Expr) (time.Time, bool) {
	if lower.Kind() != celast.SelectKind || lower.AsSelect().Operand().Kind() != celast.IdentKind ||
		lower.AsSelect().Operand().AsIdent()+"."+lower.AsSelect().FieldName() != common.CELAttributeRequestTime {
		return time.Time{}, false
	}
	if upper.Kind() != celast.CallKind || upper.AsCall().IsMemberFunction() ||
		upper.AsCall().FunctionName() != overloads.TypeConvertTimestamp || len(upper.AsCall().Args()) != 1 {
		return time.Time{}, false
	}
	literal := upper.AsCall().Args()[0]
	if literal.Kind() != celast.LiteralKind {
		return time.Time{}, false
	}
	value, ok := literal.AsLiteral().Value().(string)
	if !ok {
		return time.Time{}, false
	}
	end, err := time.Parse(time.RFC3339, value)
	return end, err == nil
}

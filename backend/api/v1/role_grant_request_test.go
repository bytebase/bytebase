package v1

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

const day = 24 * time.Hour

func roleGrantRequest(role, condition string, duration *durationpb.Duration) *v1pb.CreateIssueRequest {
	return &v1pb.CreateIssueRequest{
		Parent: "projects/project-a",
		Issue: &v1pb.Issue{
			Title: "role request",
			Type:  v1pb.Issue_ROLE_GRANT,
			RoleGrant: &v1pb.RoleGrant{
				Role:       role,
				User:       "users/creator@example.com",
				Condition:  &expr.Expr{Title: "kept title", Expression: condition},
				Expiration: duration,
			},
		},
	}
}

func endsIn(d time.Duration) string {
	return fmt.Sprintf(`request.time < timestamp("%s")`, time.Now().Add(d).UTC().Format(time.RFC3339))
}

// The cases share the workspace's maximum, so they run one at a time.
func TestRoleGrantRequestEnd(t *testing.T) {
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	service := newIssueServiceForTest(t, stores)
	service.licenseService = newEnterpriseLicenseService(ctx, t, stores)
	project := &store.ProjectMessage{ResourceID: "project-a", Setting: &storepb.Project{AllowRequestRole: true}}

	const developer, owner = "roles/projectDeveloper", "roles/projectOwner"
	const scope = `resource.database == "instances/prod/databases/a"`
	const never = time.Duration(0)
	for _, tc := range []struct {
		name      string
		role      string
		condition string
		duration  *durationpb.Duration
		maximum   time.Duration
		end       time.Duration
		unchanged bool
		wantErr   string
	}{
		{name: "no duration and no end", end: never, unchanged: true},
		{name: "only a duration", duration: durationpb.New(day), end: day},
		{name: "a duration on a scoped request", condition: scope, duration: durationpb.New(day), end: day},
		{name: "a duration binds every alternative", condition: scope + ` || resource.environment_id == "prod"`, duration: durationpb.New(day), end: day},
		{name: "a duration on only one timed alternative", condition: endsIn(12*time.Hour) + " || " + scope, duration: durationpb.New(day), end: day},
		{name: "the duration is earlier than the condition's end", condition: endsIn(30 * day), duration: durationpb.New(day), end: day},
		{name: "the condition's end is earlier than the duration", condition: endsIn(12 * time.Hour), duration: durationpb.New(day), end: 12 * time.Hour, unchanged: true},
		{name: "the console sends both", condition: endsIn(day) + " && " + scope, duration: durationpb.New(day - time.Second), end: day, unchanged: true},
		{name: "both, over 100,000 characters", condition: endsIn(day) + ` && resource.database in ["` + strings.Repeat(`instances/prod/databases/a", "`, 4000) + `"]`, duration: durationpb.New(day), end: day, unchanged: true},
		{name: "a condition that ends in a comment", condition: scope + " // scoped", duration: durationpb.New(day), end: day},
		{name: "only an end", condition: endsIn(30 * day), end: 30 * day, unchanged: true},
		{name: "zero duration", duration: durationpb.New(0), wantErr: "must be positive"},
		{name: "negative duration", duration: durationpb.New(-day), wantErr: "must be positive"},
		{name: "a condition that is valid only once wrapped", condition: scope + `) || (` + scope, duration: durationpb.New(day), wantErr: "found issues"},

		{name: "maximum: a duration within it", duration: durationpb.New(day), maximum: 7 * day, end: day},
		{name: "maximum: a duration within it, a later end", condition: endsIn(30 * day), duration: durationpb.New(day), maximum: 7 * day, end: day},
		{name: "maximum: a duration equal to it, an end just past both", condition: endsIn(7*day + 30*time.Second), duration: durationpb.New(7 * day), maximum: 7 * day, end: 7 * day},
		{name: "maximum: a duration over it", duration: durationpb.New(30 * day), maximum: 7 * day, wantErr: "maximum role expiration"},
		{name: "maximum: no duration and no end", maximum: 7 * day, wantErr: "maximum role expiration"},
		{name: "maximum: project owner is exempt", role: owner, maximum: 7 * day, end: never, unchanged: true},
		{name: "maximum: project owner keeps the duration", role: owner, duration: durationpb.New(30 * day), maximum: 7 * day, end: 30 * day},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := &storepb.WorkspaceProfileSetting{}
			if tc.maximum != 0 {
				profile.MaximumRoleExpiration = durationpb.New(tc.maximum)
			}
			_, err := stores.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "default", Value: profile})
			require.NoError(t, err)
			role := tc.role
			if role == "" {
				role = developer
			}

			issue, err := service.buildIssueMessage(ctx, project, "creator@example.com", roleGrantRequest(role, tc.condition, tc.duration), nil)
			if tc.wantErr != "" {
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			condition := issue.Payload.GetRoleGrant().GetCondition()
			require.Equal(t, "kept title", condition.GetTitle())
			if tc.unchanged {
				require.Equal(t, tc.condition, condition.GetExpression())
			}

			// The scope clauses stay unknown to the evaluation, so it answers
			// whether the grant can still apply at that time.
			appliesIn := func(d time.Duration) bool {
				applies, err := common.EvalBindingCondition(condition.GetExpression(), time.Now().Add(d))
				require.NoError(t, err)
				return applies
			}
			if tc.end == never {
				require.True(t, appliesIn(50*365*day))
				return
			}
			require.True(t, appliesIn(tc.end-2*time.Minute))
			require.False(t, appliesIn(tc.end+2*time.Minute))
		})
	}
}

func TestRoleGrantRequestNeedsProjectSwitch(t *testing.T) {
	t.Parallel()
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	service := newIssueServiceForTest(t, stores)
	service.licenseService = newEnterpriseLicenseService(ctx, t, stores)
	request := roleGrantRequest("roles/projectDeveloper", "", nil)

	_, err := service.CreateIssue(ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "Allow request role")

	// UpdateIssue files the issue it does not find.
	request.Issue.Name = "projects/project-a/issues/999"
	_, err = service.UpdateIssue(ctx, connect.NewRequest(&v1pb.UpdateIssueRequest{
		Issue:        request.Issue,
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		AllowMissing: true,
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	issues, err := stores.ListIssues(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}})
	require.NoError(t, err)
	require.Empty(t, issues)
}

func TestRoleGrantRequestEndAtMaximum(t *testing.T) {
	t.Parallel()
	maximum := durationpb.New(7 * day)
	endsPastMaximum := func(d time.Duration) *expr.Expr {
		return &expr.Expr{Expression: fmt.Sprintf(`request.time < timestamp("%s")`, time.Now().Add(7*day+d).UTC().Format(time.RFC3339Nano))}
	}

	condition := endsPastMaximum(900 * time.Millisecond)
	kept, err := endConditionAfter(condition, maximum, time.Now())
	require.NoError(t, err)
	require.Equal(t, condition.Expression, kept.Expression)
	require.NoError(t, validateExpirationInExpression(kept.Expression, maximum))

	require.ErrorContains(t, validateExpirationInExpression(endsPastMaximum(30*time.Second).Expression, maximum), "exceeds maximum role expiration")
}

func TestRoleGrantRequestInDefaultProject(t *testing.T) {
	t.Parallel()
	require.NoError(t, refuseRoleGrantWithoutProjectSwitch(&store.ProjectMessage{
		Workspace:  "default",
		ResourceID: common.DefaultProjectID("default"),
		Setting:    &storepb.Project{},
	}))
}

// Requests filed before the server limited their conditions can still be
// waiting for approval.
func TestStoredRoleGrantRequestEnd(t *testing.T) {
	t.Parallel()
	ctx := issueServiceTestContext()
	stores := setupIssueServiceTestStore(ctx, t)
	service := newIssueServiceForTest(t, stores)
	filed := time.Now().Add(-2 * day).UTC().Truncate(time.Second)
	endsAt := func(d time.Duration) string {
		return fmt.Sprintf(`request.time < timestamp("%s")`, filed.Add(d).Format(time.RFC3339))
	}
	const scope = `resource.database == "instances/prod/databases/a"`

	for i, tc := range []struct {
		name      string
		status    storepb.Issue_Status
		condition string
		duration  time.Duration
		want      string
		granted   string
	}{
		{name: "no end", duration: 3 * day, want: endsAt(3 * day)},
		{name: "no end on a scoped request", condition: scope, duration: 3 * day, want: "(" + scope + "\n) && " + endsAt(3*day)},
		{name: "an end after the duration", condition: endsAt(900 * day), duration: 3 * day, want: "(" + endsAt(900*day) + "\n) && " + endsAt(3*day)},
		{name: "an end that limits nothing", condition: endsAt(day) + " || true", duration: 3 * day, want: "(" + endsAt(day) + " || true\n) && " + endsAt(3*day)},
		{name: "an end within the duration", condition: endsAt(day), duration: 3 * day, want: endsAt(day)},
		{name: "no duration", condition: scope, want: scope},
		{name: "a negative duration", duration: -day, want: endsAt(-day)},
		{name: "canceled", status: storepb.Issue_CANCELED, duration: 3 * day, want: endsAt(3 * day)},
		{name: "completed", status: storepb.Issue_DONE, condition: scope, duration: 3 * day, want: scope, granted: "(" + scope + "\n) && " + endsAt(3*day)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			role := fmt.Sprintf("roles/custom%d", i)
			status := tc.status
			if status == storepb.Issue_ISSUE_STATUS_UNSPECIFIED {
				status = storepb.Issue_OPEN
			}
			roleGrant := &storepb.RoleGrant{
				Role:      role,
				User:      common.FormatUserEmail("creator@example.com"),
				Condition: &expr.Expr{Description: "the reason", Expression: tc.condition},
			}
			if tc.duration != 0 {
				roleGrant.Expiration = durationpb.New(tc.duration)
			}
			created, err := stores.CreateIssue(ctx, &store.IssueMessage{
				ProjectID:    "project-a",
				CreatorEmail: "creator@example.com",
				Title:        tc.name,
				Type:         storepb.Issue_ROLE_GRANT,
				Payload:      &storepb.Issue{RoleGrant: roleGrant},
			})
			require.NoError(t, err)
			_, err = stores.GetDB().ExecContext(ctx, "UPDATE issue SET created_at = $1, status = $2 WHERE project = 'project-a' AND id = $3", filed, status.String(), created.UID)
			require.NoError(t, err)

			shown := func() *expr.Expr {
				issue, err := service.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: common.FormatIssue("project-a", created.UID)}))
				require.NoError(t, err)
				return issue.Msg.GetRoleGrant().GetCondition()
			}
			require.Equal(t, tc.want, shown().GetExpression())

			// A request can be closed before it is approved, and still approved.
			wantGranted := tc.granted
			if wantGranted == "" {
				wantGranted = tc.want
			}
			issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{Workspace: "default", ProjectIDs: []string{"project-a"}, UID: &created.UID})
			require.NoError(t, err)
			_, err = completeAccessRequestIssue(ctx, stores, "creator@example.com", issue)
			require.NoError(t, err)
			policy, err := stores.GetProjectIamPolicy(ctx, "default", "project-a")
			require.NoError(t, err)
			var granted []string
			for _, binding := range policy.Policy.GetBindings() {
				if binding.Role == role {
					granted = append(granted, binding.GetCondition().GetExpression())
				}
			}
			require.Equal(t, []string{wantGranted}, granted)
			require.Equal(t, wantGranted, shown().GetExpression())
			require.Equal(t, "the reason", shown().GetDescription())
		})
	}
}

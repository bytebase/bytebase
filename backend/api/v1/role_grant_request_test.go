package v1

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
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

	_, err := service.CreateIssue(ctx, request)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "Allow request role")

	// UpdateIssue files the issue it does not find.
	request.Issue.Name = "projects/project-a/issues/999"
	_, err = service.UpdateIssue(ctx, &v1pb.UpdateIssueRequest{
		Issue:        request.Issue,
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		AllowMissing: true,
	})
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
				issue, err := service.GetIssue(ctx, &v1pb.GetIssueRequest{Name: common.FormatIssue("project-a", created.UID)})
				require.NoError(t, err)
				return issue.GetRoleGrant().GetCondition()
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

type mcpRoleRequests struct {
	ctx     context.Context
	stores  *store.Store
	service *IssueService
}

func newMCPRoleRequests(t *testing.T, rules ...*storepb.WorkspaceApprovalSetting_Rule) *mcpRoleRequests {
	t.Helper()
	console := issueServiceTestContext()
	stores := setupIssueServiceTestStore(console, t)
	service := newIssueServiceForTest(t, stores)
	service.licenseService = newEnterpriseLicenseService(console, t, stores)
	_, err := stores.GetDB().ExecContext(console, `
		INSERT INTO principal (name, email, password_hash) VALUES ('bob', 'bob@example.com', 'unused');
		UPDATE project SET setting = '{"allowRequestRole": true}' WHERE resource_id = 'project-a';`)
	require.NoError(t, err)
	r := &mcpRoleRequests{
		ctx:    overMCP(console),
		stores: stores, service: service,
	}
	_, err = stores.UpsertSetting(console, &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "default", Value: &storepb.WorkspaceProfileSetting{}})
	require.NoError(t, err)
	r.setRules(t, rules...)
	return r
}

func (r *mcpRoleRequests) setRules(t *testing.T, rules ...*storepb.WorkspaceApprovalSetting_Rule) {
	t.Helper()
	_, err := r.stores.UpsertSetting(r.ctx, &store.SettingMessage{
		Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: &storepb.WorkspaceApprovalSetting{Rules: rules},
	})
	require.NoError(t, err)
}

func (r *mcpRoleRequests) issues(t *testing.T) []*store.IssueMessage {
	t.Helper()
	issues, err := r.stores.ListIssues(r.ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}})
	require.NoError(t, err)
	return issues
}

func (r *mcpRoleRequests) bindings(t *testing.T) []*storepb.Binding {
	t.Helper()
	policy, err := r.stores.GetProjectIamPolicy(r.ctx, "default", "project-a")
	require.NoError(t, err)
	return policy.Policy.GetBindings()
}

func (r *mcpRoleRequests) confirmed(procedure string, request proto.Message, change *auth.MCPChange) context.Context {
	return auth.WithMCPConfirmedDecision(r.ctx, auth.MCPConfirmedDecision{
		Procedure: procedure, Request: auth.MCPRequestDigest(request), Actions: change.Actions, Digest: change.Digest,
	})
}

func roleRule(condition string, approvers ...string) *storepb.WorkspaceApprovalSetting_Rule {
	return &storepb.WorkspaceApprovalSetting_Rule{
		Source: storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, Condition: &expr.Expr{Expression: condition},
		Template: &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: approvers}},
	}
}

func TestMCPRoleRequestEndInForm(t *testing.T) {
	t.Parallel()
	const scope = `resource.environment_id == "prod"`
	const fixed = `request.time < timestamp("2099-01-02T03:04:05Z")`
	r := newMCPRoleRequests(t)
	for _, tc := range []struct {
		name, condition string
		duration        *durationpb.Duration
		ends            string
	}{
		{"no duration and no end", "", nil, "It never ends."},
		{"a scoped request", scope, nil, "It never ends."},
		{"a duration on a scoped request", scope, durationpb.New(day), "It ends after 1 day."},
		{"only an end", fixed, nil, "It ends 2099-01-02 03:04 UTC."},
		{"a duration earlier than the end", fixed, durationpb.New(12 * time.Hour), "It ends after 12 hours."},
		{"an end the server does not read", `request.time < timestamp("2099-01-02T03:04:05Z") || ` + scope, nil, "It may never end (see condition)."},
		{"a start and no end", `request.time > timestamp("2020-01-01T00:00:00Z")`, nil, "It may never end (see condition)."},
	} {
		request := roleGrantRequest("roles/projectViewer", tc.condition, tc.duration)
		_, err := r.service.CreateIssue(r.ctx, request)
		first := changeToConfirm(t, err)
		require.Contains(t, first.Facts, auth.MCPFact{Text: "It will be granted without approval. " + tc.ends, Leads: true}, tc.name)
		// A form with a two-line title has room only for lines like these.
		for _, fact := range first.Facts {
			require.True(t, fact.Minor || fact.Leads && len(fact.Text) <= 70, "%s: %s", tc.name, fact.Text)
		}
		_, err = r.service.CreateIssue(auth.WithMCPAnswered(r.ctx), request)
		require.Equal(t, first.Digest, changeToConfirm(t, err).Digest, tc.name)
	}
}

func TestMCPRoleRequestWithALongDescription(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t)
	request := roleGrantRequest("roles/projectViewer", "", nil)
	request.Issue.Description = strings.Repeat("é", 5000)
	_, err := r.service.CreateIssue(r.ctx, request)
	require.Contains(t, changeToConfirm(t, err).Facts, auth.MCPFact{
		Text: `Issue description: "` + strings.Repeat("é", 100) + `"… (the first 100 of 5000 characters)`, Minor: true,
	})
}

func TestMCPRoleRequestAfterItsRuleChanged(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t)
	request := roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day))
	_, err := r.service.CreateIssue(r.ctx, request)
	change := changeToConfirm(t, err)

	// The answer was to a role given with no approval, not to a request for it.
	r.setRules(t, roleRule("true", "roles/projectOwner"))
	for _, ctx := range []context.Context{auth.WithMCPAnswered(r.ctx), r.confirmed(v1connect.IssueServiceCreateIssueProcedure, request, change)} {
		_, err = r.service.CreateIssue(ctx, request)
		require.Empty(t, changeToConfirm(t, err).Digest)
		require.Empty(t, r.issues(t))
	}

	r.setRules(t, roleRule("no_such_variable == 1", "roles/projectOwner"))
	for _, ctx := range []context.Context{r.ctx, r.confirmed(v1connect.IssueServiceCreateIssueProcedure, request, change)} {
		_, err = r.service.CreateIssue(ctx, request)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		require.ErrorContains(t, err, "it was not filed")
	}
	require.Empty(t, r.issues(t))
	require.Empty(t, r.bindings(t))
}

func TestMCPRoleRequestFiledByAnUpdate(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t)
	request := &v1pb.UpdateIssueRequest{
		Issue:        roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day)).Issue,
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		AllowMissing: true,
	}
	request.Issue.Name = "projects/project-a/issues/999"

	_, err := r.service.UpdateIssue(r.ctx, request)
	change := changeToConfirm(t, err)
	require.Equal(t, `Request role "projectDeveloper" in project "project-a"`, change.Title)
	require.Empty(t, r.issues(t))
	confirmed := r.confirmed(v1connect.IssueServiceUpdateIssueProcedure, request, change)
	_, err = r.service.UpdateIssue(confirmed, request)
	require.NoError(t, err)
	require.Len(t, r.bindings(t), 1)

	// Another issue took the name after the user was asked.
	issues := r.issues(t)
	require.Len(t, issues, 1)
	taken := proto.CloneOf(request)
	taken.Issue.Name = common.FormatIssue("project-a", int64(issues[0].UID))
	taken.Issue.Title = "retitled"
	_, err = r.service.UpdateIssue(auth.WithMCPAnswered(r.ctx), taken)
	require.Empty(t, changeToConfirm(t, err).Digest)
	_, err = r.service.UpdateIssue(r.confirmed(v1connect.IssueServiceUpdateIssueProcedure, taken, change), taken)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, "role request", r.issues(t)[0].Title)
	_, err = r.service.UpdateIssue(r.ctx, taken)
	require.NoError(t, err, "an edit does not ask")
}

// A role request for someone else says whether that user exists.
func TestMCPRoleRequestForSomeoneElseReadsUsers(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t, roleRule("true", "roles/projectOwner"))
	withoutUsers := withMCPSettings(r.ctx, customizedCeiling(mcpRowsWithout(mcpRowReadPolicies)...).setting)
	for name, file := range map[string]func(ctx context.Context, user string) error{
		"created": func(ctx context.Context, user string) error {
			request := roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day))
			request.Issue.RoleGrant.User = user
			_, err := r.service.CreateIssue(ctx, request)
			return err
		},
		"created by an update": func(ctx context.Context, user string) error {
			issue := roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day)).Issue
			issue.Name, issue.RoleGrant.User = "projects/project-a/issues/999", user
			_, err := r.service.UpdateIssue(ctx, &v1pb.UpdateIssueRequest{Issue: issue, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}, AllowMissing: true})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := len(r.issues(t))
			known, unknown := file(withoutUsers, "users/bob@example.com"), file(withoutUsers, "users/nobody@example.com")
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(known), known)
			require.ErrorContains(t, known, `"`+auth.MCPRowLabel(mcpRowReadPolicies)+`"`)
			require.EqualError(t, unknown, known.Error())
			require.Len(t, r.issues(t), before)

			require.Equal(t, connect.CodeNotFound, connect.CodeOf(file(r.ctx, "users/nobody@example.com")))
			require.NoError(t, file(r.ctx, "users/bob@example.com"))
			require.NoError(t, file(withoutUsers, "users/creator@example.com"), "the caller")
			require.Len(t, r.issues(t), before+2)
		})
	}
}

// A filter on a user must not tell whether there is one, or which roles they hold.
func TestMCPIssueFiltersOnSomeoneElseReadUsers(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t, roleRule("true", "roles/projectOwner"))
	_, err := r.service.CreateIssue(r.ctx, roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day)))
	require.NoError(t, err)
	withoutUsers := withMCPSettings(r.ctx, customizedCeiling(mcpRowsWithout(mcpRowReadPolicies)...).setting)
	for name, find := range map[string]func(ctx context.Context, filter string) (int, error){
		"ListIssues": func(ctx context.Context, filter string) (int, error) {
			resp, err := r.service.ListIssues(ctx, &v1pb.ListIssuesRequest{Parent: "projects/project-a", Filter: filter})
			return len(resp.GetIssues()), err
		},
		"SearchIssues": func(ctx context.Context, filter string) (int, error) {
			resp, err := r.service.SearchIssues(ctx, &v1pb.SearchIssuesRequest{Parent: "projects/project-a", Filter: filter})
			return len(resp.GetIssues()), err
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, ctx := range []context.Context{r.ctx, withoutUsers} {
				for filter, want := range map[string]int{
					`creator == "users/creator@example.com"`: 1,
					`creator == "users/Creator@Example.com"`: 1,
					`creator == "users/bob@example.com"`:     0,
					`creator == "users/nobody@example.com"`:  0,
				} {
					got, err := find(ctx, filter)
					require.NoError(t, err, filter)
					require.Equal(t, want, got, filter)
				}
				_, err := find(ctx, `current_approver == "users/creator@example.com"`)
				require.NoError(t, err, "the caller")
			}
			const known, unknown = `current_approver == "users/bob@example.com"`, `current_approver == "users/nobody@example.com"`
			_, err := find(r.ctx, known)
			require.NoError(t, err)
			_, err = find(r.ctx, unknown)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

			_, refused := find(withoutUsers, known)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(refused), refused)
			require.ErrorContains(t, refused, `"`+auth.MCPRowLabel(mcpRowReadPolicies)+`"`)
			_, err = find(withoutUsers, unknown)
			require.EqualError(t, err, refused.Error())
		})
	}
}

// What the user answered about a role request says nothing about a change that
// the same method files.
func TestMCPAnswerFilesNoOtherIssue(t *testing.T) {
	t.Parallel()
	r := newMCPRoleRequests(t)
	change := func() *v1pb.Issue {
		plan, err := r.stores.CreatePlan(r.ctx, &store.PlanMessage{ProjectID: "project-a", Creator: "alice@example.com", Name: "a change", Config: &storepb.PlanConfig{}}, "alice@example.com")
		require.NoError(t, err)
		return &v1pb.Issue{Title: "a change", Type: v1pb.Issue_DATABASE_CHANGE, Plan: common.FormatPlan("project-a", plan.UID)}
	}
	created, named := change(), change()
	named.Name = "projects/project-a/issues/999"
	for name, file := range map[string]func(ctx context.Context) error{
		"created": func(ctx context.Context) error {
			_, err := r.service.CreateIssue(ctx, &v1pb.CreateIssueRequest{Parent: "projects/project-a", Issue: created})
			return err
		},
		"created by an update": func(ctx context.Context) error {
			_, err := r.service.UpdateIssue(ctx, &v1pb.UpdateIssueRequest{Issue: named, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}, AllowMissing: true})
			return err
		},
	} {
		before := len(r.issues(t))
		require.Empty(t, changeToConfirm(t, file(auth.WithMCPAnswered(r.ctx))).Digest, name)
		require.Len(t, r.issues(t), before, name)
		require.NoError(t, file(r.ctx), name)
		require.Len(t, r.issues(t), before+1, name)
	}
}

func TestMCPRoleRequestWaitsForItsApprover(t *testing.T) {
	t.Parallel()
	// Nobody holds the approver's role, and the request still waits.
	r := newMCPRoleRequests(t, roleRule("true", "roles/projectOwner"))

	issue, err := r.service.CreateIssue(r.ctx, roleGrantRequest("roles/projectDeveloper", "", durationpb.New(day)))
	require.NoError(t, err)
	require.Equal(t, v1pb.IssueStatus_OPEN, issue.Status)
	require.Equal(t, v1pb.ApprovalStatus_PENDING, issue.ApprovalStatus)
	require.Empty(t, r.bindings(t))

	stored := r.issues(t)
	require.Len(t, stored, 1)
	require.True(t, stored[0].Payload.GetApproval().GetApprovalFindingDone())
	require.Equal(t, []string{"roles/projectOwner"}, stored[0].Payload.GetApproval().GetApprovalTemplate().GetFlow().GetRoles())
}

func TestMCPRoleRequestAsksWhenNoOneApprovesIt(t *testing.T) {
	t.Parallel()
	for name, rules := range map[string][]*storepb.WorkspaceApprovalSetting_Rule{
		"no rule":                       nil,
		"a rule that names no approver": {roleRule("true")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newMCPRoleRequests(t, rules...)
			request := roleGrantRequest("roles/sqlEditorUser", "", durationpb.New(7*day))
			request.Issue.RoleGrant.User = "users/bob@example.com"

			_, err := r.service.CreateIssue(r.ctx, request)
			change := changeToConfirm(t, err)
			require.Equal(t, `Request role "sqlEditorUser" in project "project-a" for "bob@example.com"`, change.Title)
			require.Equal(t, []auth.MCPAction{auth.MCPActionRequestAccess}, change.Actions)
			require.Equal(t, []auth.MCPFact{
				{Text: "It will be granted without approval. It ends after 7 days.", Leads: true},
				{Text: "SQL Editor lets them change data without approval in any environment.", Leads: true},
				{Text: `Condition: no condition (title "kept title")`, Minor: true},
				{Text: `Issue title: "role request"`, Minor: true},
			}, change.Facts)
			require.Empty(t, r.issues(t))
			require.Empty(t, r.bindings(t))

			wider := proto.CloneOf(request)
			wider.Issue.RoleGrant.Role = "roles/projectOwner"
			_, err = r.service.CreateIssue(r.confirmed(v1connect.IssueServiceCreateIssueProcedure, request, change), wider)
			require.Error(t, err)
			require.Empty(t, r.issues(t))

			issue, err := r.service.CreateIssue(r.confirmed(v1connect.IssueServiceCreateIssueProcedure, request, change), request)
			require.NoError(t, err)
			require.Equal(t, v1pb.IssueStatus_DONE, issue.Status)
			bindings := r.bindings(t)
			require.Len(t, bindings, 1)
			require.Equal(t, "roles/sqlEditorUser", bindings[0].Role)
			require.Equal(t, []string{"users/bob@example.com"}, bindings[0].Members)
		})
	}
}

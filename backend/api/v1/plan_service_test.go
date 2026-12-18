package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// TestValidateSpecsRejectsShapesBeforeAnyLookup pins the two plan shapes
// creation refuses on the request alone: a plan mixing create-database and
// change-database specs, and a spec with no config at all — which is what a
// legacy client sending the retired export_data_config decodes to. Neither
// reaches the store, so nil is one.
func TestValidateSpecsRejectsShapesBeforeAnyLookup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	_, err := validateSpecs(ctx, nil, "project-a", []*v1pb.Plan_Spec{
		{Id: "create", Config: &v1pb.Plan_Spec_CreateDatabaseConfig{CreateDatabaseConfig: &v1pb.Plan_CreateDatabaseConfig{}}},
		{Id: "change", Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{}}},
	})
	require.ErrorContains(t, err, "each plan must contain only one type")

	_, err = validateSpecs(ctx, nil, "project-a", []*v1pb.Plan_Spec{{Id: "spec-1"}})
	require.ErrorContains(t, err, "invalid spec type")
}

func TestValidateSpecsDatabaseTargets(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	for _, tc := range []struct {
		name     string
		project  string
		targets  []string
		wantCode connect.Code
		wantErr  string
	}{
		{name: "valid, with a duplicate", targets: []string{stagingApp, teamApp, prodApp, stagingApp}},
		{name: "missing", targets: []string{prodApp, prodMissing, prodHidden}, wantCode: connect.CodeNotFound, wantErr: `database "` + prodMissing + `" not found`},
		{name: "name exists on another instance only", targets: []string{prodOrders, stagingOrders}, wantCode: connect.CodeNotFound, wantErr: `database "` + stagingOrders + `" not found`},
		{name: "another project before missing", targets: []string{prodHidden, prodMissing}, wantCode: connect.CodeInvalidArgument, wantErr: `database "` + prodHidden + `" (project "project-b") does not belong to plan project "project-a"`},
		{name: "deleted database", targets: []string{prodDropped}, wantCode: connect.CodeNotFound, wantErr: `database "` + prodDropped + `" not found`},
		{name: "archived instance", targets: []string{archivedApp}, wantCode: connect.CodeNotFound, wantErr: `database "` + archivedApp + `" not found`},
		{name: "another workspace", targets: []string{foreignApp}, wantCode: connect.CodeNotFound, wantErr: `database "` + foreignApp + `" not found`},
		{name: "project instance without its project", targets: []string{teamAppBare}, wantCode: connect.CodeNotFound, wantErr: `instance "instances/team" not found`},
		{name: "project instance through another project", project: "project-b", targets: []string{teamAppWrong}, wantCode: connect.CodeNotFound, wantErr: `instance "projects/project-b/instances/team" not found`},
		{name: "project instance of an archived project", project: "project-archived", targets: []string{orphanApp}, wantCode: connect.CodeNotFound, wantErr: `project "project-archived" not found`},
	} {
		project := tc.project
		if project == "" {
			project = "project-a"
		}
		_, err := validateSpecs(ctx, stores, project, []*v1pb.Plan_Spec{{
			Id:     "spec",
			Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{Targets: tc.targets}},
		}})
		if tc.wantErr == "" {
			require.NoError(t, err, tc.name)
			continue
		}
		require.Equal(t, tc.wantCode, connect.CodeOf(err), tc.name)
		require.ErrorContains(t, err, tc.wantErr, tc.name)
	}
}

// TestBuildV1PlansScopesRelationsByProject pins the join the plan list depends
// on: issue status, approval status, plan check counts and rollout stage
// summaries are attached by (project, plan UID), never by UID alone — plan
// UIDs are allocated per project, so two projects' plans share every number.
func TestBuildV1PlansScopesRelationsByProject(t *testing.T) {
	t.Parallel()
	changeConfig := &storepb.PlanConfig{Specs: []*storepb.PlanConfig_Spec{{
		Id:     "change",
		Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{}},
	}}}
	plans := []*store.PlanMessage{
		{ProjectID: "project-a", UID: 101, Name: "canceled in a", Config: changeConfig},
		{ProjectID: "project-b", UID: 101, Name: "done in b", Config: changeConfig},
		{ProjectID: "project-a", UID: 102, Name: "draft", Config: changeConfig},
		{ProjectID: "project-a", UID: 103, Name: "open and skipped", Config: changeConfig},
		{ProjectID: "project-a", UID: 104, Name: "no issue", Config: changeConfig},
	}
	planUID := func(uid int64) *int64 { return &uid }
	issues := []*store.IssueMessage{
		{ProjectID: "project-a", UID: 1, PlanUID: planUID(101), Status: storepb.Issue_CANCELED, Payload: &storepb.Issue{}},
		{ProjectID: "project-b", UID: 1, PlanUID: planUID(101), Status: storepb.Issue_DONE, Payload: &storepb.Issue{}},
		{ProjectID: "project-a", UID: 2, PlanUID: planUID(102), Status: storepb.Issue_OPEN, Payload: &storepb.Issue{
			Draft:    true,
			Approval: &storepb.IssuePayloadApproval{ApprovalFindingDone: true},
		}},
		{ProjectID: "project-a", UID: 3, PlanUID: planUID(103), Status: storepb.Issue_OPEN, Payload: &storepb.Issue{
			Approval: &storepb.IssuePayloadApproval{ApprovalFindingDone: true},
		}},
	}

	planCheckRuns := []*store.PlanCheckRunMessage{
		{ProjectID: "project-a", PlanUID: 101, Status: store.PlanCheckRunStatusDone, Result: &storepb.PlanCheckRunResult{
			Results: []*storepb.PlanCheckRunResult_Result{{Status: storepb.Advice_WARNING}},
		}},
		{ProjectID: "project-b", PlanUID: 101, Status: store.PlanCheckRunStatusFailed, Result: &storepb.PlanCheckRunResult{}},
	}
	taskStatusCounts := []*store.TaskStatusCount{
		{ProjectID: "project-a", PlanID: 101, Environment: "prod", Status: storepb.TaskRun_DONE.String(), Count: 2},
		{ProjectID: "project-b", PlanID: 101, Environment: "prod", Status: storepb.TaskRun_FAILED.String(), Count: 1},
	}

	got := buildV1Plans(plans, issues, planCheckRuns, taskStatusCounts, map[string]int{"prod": 0})
	require.Len(t, got, len(plans))
	byTitle := map[string]*v1pb.Plan{}
	for _, plan := range got {
		byTitle[plan.Title] = plan
	}

	require.Equal(t, "projects/project-a/issues/1", byTitle["canceled in a"].Issue)
	require.Equal(t, v1pb.IssueStatus_CANCELED, byTitle["canceled in a"].IssueStatus)
	require.Equal(t, "projects/project-b/issues/1", byTitle["done in b"].Issue)
	require.Equal(t, v1pb.IssueStatus_DONE, byTitle["done in b"].IssueStatus)

	require.Equal(t, map[string]int32{"DONE": 1, "WARNING": 1}, byTitle["canceled in a"].PlanCheckRunStatusCount)
	require.Equal(t, map[string]int32{"FAILED": 1}, byTitle["done in b"].PlanCheckRunStatusCount)
	require.Empty(t, byTitle["draft"].PlanCheckRunStatusCount)
	stageCounts := func(plan *v1pb.Plan) []*v1pb.Plan_TaskStatusCount {
		require.Len(t, plan.RolloutStageSummaries, 1)
		return plan.RolloutStageSummaries[0].TaskStatusCounts
	}
	require.Len(t, stageCounts(byTitle["canceled in a"]), 1)
	require.Equal(t, v1pb.Task_DONE, stageCounts(byTitle["canceled in a"])[0].Status)
	require.EqualValues(t, 2, stageCounts(byTitle["canceled in a"])[0].Count)
	require.Equal(t, v1pb.Task_FAILED, stageCounts(byTitle["done in b"])[0].Status)
	require.Empty(t, byTitle["draft"].RolloutStageSummaries)

	require.Equal(t, v1pb.IssueStatus_OPEN, byTitle["draft"].IssueStatus)
	require.Equal(t, v1pb.ApprovalStatus_APPROVAL_STATUS_UNSPECIFIED, byTitle["draft"].ApprovalStatus,
		"a draft has no approval yet, whatever its payload says")
	require.Equal(t, v1pb.IssueStatus_OPEN, byTitle["open and skipped"].IssueStatus)
	require.Equal(t, v1pb.ApprovalStatus_SKIPPED, byTitle["open and skipped"].ApprovalStatus)

	require.Empty(t, byTitle["no issue"].Issue)
	require.Equal(t, v1pb.IssueStatus_ISSUE_STATUS_UNSPECIFIED, byTitle["no issue"].IssueStatus)
	require.Equal(t, v1pb.ApprovalStatus_APPROVAL_STATUS_UNSPECIFIED, byTitle["no issue"].ApprovalStatus)
}

func TestConvertToPlanCheckRunResultKeepsSheet(t *testing.T) {
	t.Parallel()
	result := convertToPlanCheckRunResult(&storepb.PlanCheckRunResult_Result{
		Status:      storepb.Advice_SUCCESS,
		Type:        storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_SUMMARY_REPORT,
		Target:      "instances/i/databases/db",
		SheetSha256: "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
	})

	require.Equal(t, "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae", result.SheetSha256)
}

func TestGetProjectIDsSearchFilter(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO user_group (id, workspace, email, name, payload) VALUES
			('team-id', 'default', 'team@example.com', 'Team', '{"members": [{"member": "users/dev@example.com"}]}'),
			('other-id', 'default', 'other@example.com', 'Other', '{"members": [{"member": "users/other@example.com"}]}');
	`)
	require.NoError(t, err)
	const developer = "roles/projectDeveloper"
	binding := func(role, member, condition string) *storepb.Binding {
		return &storepb.Binding{Role: role, Members: []string{member}, Condition: &expr.Expr{Expression: condition}}
	}
	setPolicy := func(resourceType storepb.Policy_Resource, resource string, bindings ...*storepb.Binding) {
		_, err := stores.PatchIamPolicy(ctx, "default", resourceType, resource, func(policy *storepb.IamPolicy) error {
			policy.Bindings = bindings
			return nil
		})
		require.NoError(t, err)
	}
	var allProjects []string
	for _, project := range []struct {
		id       string
		bindings []*storepb.Binding
	}{
		{"all-users", []*storepb.Binding{binding(developer, common.AllUsers, "")}},
		{"deleted-group", []*storepb.Binding{binding(developer, "groups/deleted@example.com", "")}},
		{"direct", []*storepb.Binding{binding(developer, "users/dev@example.com", "")}},
		{"expired", []*storepb.Binding{binding(developer, "users/dev@example.com", `request.time < timestamp("2000-01-01T00:00:00Z")`)}},
		{"group-by-email", []*storepb.Binding{binding(developer, "groups/team@example.com", "")}},
		{"group-by-id", []*storepb.Binding{binding(developer, "groups/team-id", "")}},
		{"no-policy", nil},
		{"other-group", []*storepb.Binding{binding(developer, "groups/other@example.com", "")}},
		{"other-user", []*storepb.Binding{binding(developer, "users/other@example.com", "")}},
		{"resource-scoped", []*storepb.Binding{binding(developer, "users/dev@example.com", `resource.database == "instances/i/databases/d"`)}},
		{"second-binding", []*storepb.Binding{binding(developer, "users/other@example.com", ""), binding(developer, "users/dev@example.com", "")}},
		{"unexpired", []*storepb.Binding{binding(developer, "users/dev@example.com", `request.time < timestamp("2099-01-01T00:00:00Z")`)}},
		{"unknown-role", []*storepb.Binding{binding("roles/unknown", "users/dev@example.com", "")}},
	} {
		allProjects = append(allProjects, project.id)
		_, err := db.ExecContext(ctx, `INSERT INTO project (resource_id, workspace, name) VALUES ($1, 'default', $1)`, project.id)
		require.NoError(t, err)
		if project.bindings != nil {
			setPolicy(storepb.Policy_PROJECT, common.FormatProject(project.id), project.bindings...)
		}
	}
	devProjects := []string{"all-users", "direct", "group-by-email", "group-by-id", "resource-scoped", "second-binding", "unexpired"}

	for _, tc := range []struct {
		name            string
		saas            bool
		email           string
		workspaceMember string
		want            []string
	}{
		{"project bindings", false, "dev@example.com", "users/admin@example.com", devProjects},
		{"no binding of their own", false, "nobody@example.com", "users/admin@example.com", []string{"all-users"}},
		{"workspace binding", false, "admin@example.com", "users/admin@example.com", allProjects},
		{"workspace allUsers", false, "dev@example.com", common.AllUsers, allProjects},
		{"workspace allUsers in SaaS", true, "dev@example.com", common.AllUsers, devProjects},
	} {
		setPolicy(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), binding("roles/workspaceAdmin", tc.workspaceMember, ""))
		iamManager, err := iam.NewManager(stores, nil, tc.saas)
		require.NoError(t, err)
		user := &store.UserMessage{Email: tc.email}

		got, err := getProjectIDsSearchFilter(ctx, user, permission.IssuesGet, iamManager, stores)
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, *got, tc.name)

		var checkedOneByOne []string
		for _, projectID := range allProjects {
			ok, err := iamManager.CheckPermission(ctx, permission.IssuesGet, user, "default", projectID)
			require.NoError(t, err, tc.name)
			if ok {
				checkedOneByOne = append(checkedOneByOne, projectID)
			}
		}
		require.Equal(t, checkedOneByOne, *got, tc.name)
	}
}

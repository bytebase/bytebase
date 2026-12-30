package v1

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	omnianalysis "github.com/bytebase/omni/analysis"
	omnimetadata "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

// newMCPProjectLimitFixture seeds two projects and three workspace instances:
// "solo" holds a database of the allowed project only, "shared" holds one of
// each, and "stale" holds a deleted database of the excluded project.
func newMCPProjectLimitFixture(ctx context.Context, t *testing.T) *mcpProjectLimitInterceptor {
	t.Helper()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
    INSERT INTO workspace (resource_id) VALUES ('default');
    INSERT INTO project (resource_id, workspace, name) VALUES
      ('default-default', 'default', 'Default'),
      ('allowed', 'default', 'Allowed'),
      ('excluded', 'default', 'Excluded');`)
	require.NoError(t, err)
	for _, instance := range []string{"solo", "shared", "stale"} {
		_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instance, Workspace: "default",
			Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
		})
		require.NoError(t, err)
	}
	_, err = stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "own", Workspace: "default", ProjectID: new("allowed"),
		Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
	})
	require.NoError(t, err)
	for _, d := range []struct{ instance, name, project string }{
		{"own", "books", "allowed"},
		{"solo", "ledger", "allowed"},
		{"solo", "orders", "allowed"},
		{"shared", "orders", "allowed"},
		{"shared", "payroll", "excluded"},
		{"shared", "msdb", "allowed"},
		{"stale", "orders", "allowed"},
		{"stale", "payroll", "excluded"},
	} {
		_, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
			InstanceID: d.instance, DatabaseName: d.name, ProjectID: d.project, Metadata: &storepb.DatabaseMetadata{},
		})
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `UPDATE db SET deleted = TRUE WHERE instance = 'stale' AND name = 'payroll';
    INSERT INTO principal (name, email, password_hash) VALUES ('agent', 'agent@example.com', 'unused');`)
	require.NoError(t, err)
	for id, name := range map[string]string{"orders": "orders", "ledger": "ledger"} {
		_, err := stores.CreateDatabaseGroup(ctx, &store.DatabaseGroupMessage{
			ProjectID: "allowed", ResourceID: id, Title: id,
			Expression: &expr.Expr{Expression: `resource.database_name == "` + name + `"`},
		})
		require.NoError(t, err)
	}
	for _, target := range []string{"instances/solo/databases/orders", "instances/shared/databases/orders"} {
		_, err := stores.CreatePlan(ctx, &store.PlanMessage{
			ProjectID: "allowed", Name: target,
			Config: &storepb.PlanConfig{Specs: []*storepb.PlanConfig_Spec{{Id: "1", Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
				ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{Targets: []string{target}},
			}}}},
		}, "agent@example.com")
		require.NoError(t, err)
	}
	// Each plan gets an issue with the plan's ID. The solo plan also holds a
	// task on the shared instance, as a group whose members changed since the
	// rollout leaves it.
	_, err = db.ExecContext(ctx, `
    INSERT INTO issue (id, creator, project, plan_id, name, status, type)
      SELECT id, 'agent@example.com', project, id, name, 'OPEN', 'DATABASE_CHANGE' FROM plan WHERE project = 'allowed';
    INSERT INTO task (id, project, plan_id, instance, environment, db_name, type)
      SELECT 1, project, id, 'shared', 'prod', 'orders', 'DATABASE_MIGRATE' FROM plan WHERE project = 'allowed' AND name = 'instances/solo/databases/orders';
    INSERT INTO task (id, project, plan_id, instance, environment, db_name, type)
      SELECT 2, project, id, 'solo', 'prod', 'orders', 'DATABASE_MIGRATE' FROM plan WHERE project = 'allowed' AND name = 'instances/solo/databases/orders';`)
	require.NoError(t, err)
	return &mcpProjectLimitInterceptor{store: stores}
}

func TestNewMCPProjectLimit(t *testing.T) {
	t.Parallel()
	const byWorkspace, byGrant = "this workspace keeps out of MCP", "this connection was not approved for"
	for _, tc := range []struct {
		name string
		// workspace is nil under all projects, grant when the person picked none.
		workspace, grant []string
		// want is nil where nothing is limited.
		want   []string
		reason string
	}{
		{name: "neither"},
		{name: "the workspace", workspace: []string{"a", "b"}, want: []string{"a", "b"}, reason: byWorkspace},
		{name: "the workspace, with no project left", workspace: []string{}, want: []string{}, reason: byWorkspace},
		{name: "the grant", grant: []string{"a"}, want: []string{"a"}, reason: byGrant},
		{name: "the grant, with none", grant: []string{}, want: []string{}, reason: byGrant},
		{name: "both", workspace: []string{"a", "b"}, grant: []string{"b", "c"}, want: []string{"b"}, reason: "this workspace or this connection leaves out"},
		{name: "both, with none in common", workspace: []string{"a"}, grant: []string{"b"}, want: []string{}, reason: "this workspace or this connection leaves out"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			limit := newMCPProjectLimit("default", store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, tc.workspace, tc.workspace != nil), tc.grant)
			if tc.want == nil {
				require.Nil(t, limit)
				return
			}
			require.NotNil(t, limit)
			require.Equal(t, tc.want, limit.projects)
			require.False(t, limit.allows("unknown"))
			err := limit.refusal("Method")
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.ErrorContains(t, err, "it reaches a project "+tc.reason)
			if tc.workspace != nil {
				require.ErrorContains(t, err, auth.MCPCeilingLocation)
			} else {
				require.NotContains(t, err.Error(), "admin", "an admin cannot widen a connection")
			}
			if tc.grant != nil {
				require.ErrorContains(t, err, "connect again")
			} else {
				require.NotContains(t, err.Error(), "connect again")
			}
		})
	}
}

// TestMCPGrantProjectsReachEveryCheck holds a connection approved for one
// project to it in a workspace that allows every project, at each place that
// applies the limit.
func TestMCPGrantProjectsReachEveryCheck(t *testing.T) {
	t.Parallel()
	in := newMCPProjectLimitFixture(context.Background(), t)
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	ctx = context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Projects: []string{"allowed"}}})
	everyProject := &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}
	ctx = withMCPSettings(ctx, everyProject)
	const reason = "this connection was not approved for"

	call := func(request *v1pb.GetDatabaseRequest) error {
		return callUnary(ctx, v1connect.DatabaseServiceGetDatabaseProcedure, request, func(context.Context) (proto.Message, error) {
			return &v1pb.Database{}, nil
		}, in.intercept)
	}
	require.NoError(t, call(&v1pb.GetDatabaseRequest{Name: "instances/shared/databases/orders"}))
	err := call(&v1pb.GetDatabaseRequest{Name: "instances/shared/databases/payroll"})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.ErrorContains(t, err, reason)

	statement := (&SQLService{store: in.store}).refuseStatementOutsideMCPProjects(ctx,
		&store.InstanceMessage{ResourceID: "shared", Workspace: "default", Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL}}, nil,
		query.SpanAccesses([]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "payroll", Table: "t"}: true}}}))
	require.ErrorContains(t, statement, reason)

	instance, database := "shared", "payroll"
	require.ErrorContains(t, refuseRolloutTasksOutsideMCPProjects(ctx, in.store, []*store.TaskMessage{{InstanceID: instance, DatabaseName: &database}}), reason)

	check := NewMCPProjectLimitCheck(in.store)
	update := &v1pb.UpdateProjectRequest{Project: &v1pb.Project{Name: "projects/excluded"}}
	require.NoError(t, check(context.Background(), "default", everyProject, nil, v1connect.ProjectServiceUpdateProjectProcedure, update))
	require.ErrorContains(t, check(context.Background(), "default", everyProject, []string{"allowed"}, v1connect.ProjectServiceUpdateProjectProcedure, update), reason)

	told := actuatorMCPSetting(ctx, nil, "default")
	require.Equal(t, v1pb.MCPSetting_SELECTED_PROJECTS, told.GetProjectScope())
	require.Empty(t, told.GetAllowedProjects())
	stamped, ok := mcpSettingsFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, storepb.MCPSetting_READ_WRITE, stamped.GetCapability(), "the workspace's setting is left as stored")
}

// TestMCPGrantProjectsMeetTheWorkspaceList sends a request for a project of
// each kind when both the workspace and the grant hold a list.
func TestMCPGrantProjectsMeetTheWorkspaceList(t *testing.T) {
	t.Parallel()
	in := newMCPProjectLimitFixture(context.Background(), t)
	call := func(workspace, grant []string, project string) error {
		ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
		ctx = context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Projects: grant}})
		ctx = withMCPSettings(ctx, store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, workspace, true))
		return callUnary(ctx, v1connect.ProjectServiceGetProjectProcedure, &v1pb.GetProjectRequest{Name: "projects/" + project}, func(context.Context) (proto.Message, error) {
			return &v1pb.Project{}, nil
		}, in.intercept)
	}
	for _, tc := range []struct {
		name             string
		workspace, grant []string
		reached          bool
	}{
		{"on both lists", []string{"allowed", "default-default"}, []string{"allowed"}, true},
		{"on the workspace's only", []string{"allowed", "default-default"}, []string{"default-default"}, false},
		{"on the grant's only", []string{"default-default"}, []string{"allowed", "default-default"}, false},
		{"on neither", []string{"default-default"}, []string{"default-default"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := call(tc.workspace, tc.grant, "allowed")
			if tc.reached {
				require.NoError(t, err)
				return
			}
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.ErrorContains(t, err, "this workspace or this connection leaves out")
		})
	}
}

type twoProjectService struct {
	v1connect.UnimplementedProjectServiceHandler
}

func (twoProjectService) SearchProjects(context.Context, *v1pb.SearchProjectsRequest) (*v1pb.SearchProjectsResponse, error) {
	return &v1pb.SearchProjectsResponse{Projects: []*v1pb.Project{{Name: "projects/allowed"}, {Name: "projects/excluded"}}}, nil
}

// searchProjectsHeader returns the response header of a project search served
// behind in to a caller with the values of ctx.
func searchProjectsHeader(ctx context.Context, t *testing.T, in *mcpProjectLimitInterceptor) *connect.Header {
	t.Helper()
	withCaller := func(next connect.ServerFunc) connect.ServerFunc {
		return func(serverCtx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			for _, key := range []any{common.WorkspaceIDContextKey, common.AuthContextKey, mcpSettingsContextKey{}} {
				serverCtx = context.WithValue(serverCtx, key, ctx.Value(key))
			}
			return next(serverCtx, spec, stream)
		}
	}
	connectServer := connect.NewServer(withCaller, in.intercept)
	v1connect.RegisterProjectServiceHandler(connectServer, twoProjectService{})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, connectServer)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := v1connect.NewProjectServiceClient(connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL)))
	clientCtx, info := connect.NewClientContext(t.Context())
	_, err := client.SearchProjects(clientCtx, &v1pb.SearchProjectsRequest{})
	require.NoError(t, err)
	return info.ResponseHeader()
}

// TestMCPProjectLimitNamesItsCause checks what an agent is told by each cause
// when a list leaves a project out, and when no choice of projects would help.
func TestMCPProjectLimitNamesItsCause(t *testing.T) {
	t.Parallel()
	in := newMCPProjectLimitFixture(context.Background(), t)
	const pickProjects, leaveAllOn = "choose them on the consent page", "leave all available projects on"
	for _, tc := range []struct {
		name             string
		workspace, grant []string
		cause            auth.MCPProjectLimitCause
	}{
		{"the workspace", []string{"allowed"}, nil, auth.MCPProjectsLimitedByWorkspace},
		{"the grant", nil, []string{"allowed"}, auth.MCPProjectsLimitedByGrant},
		{"both", []string{"allowed"}, []string{"allowed"}, auth.MCPProjectsLimitedByEither},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
			ctx = context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Projects: tc.grant}})
			ctx = withMCPSettings(ctx, store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, tc.workspace, tc.workspace != nil))
			header := searchProjectsHeader(ctx, t, in)
			require.Equal(t, []string{"projects%2Fexcluded"}, header.Values(auth.MCPHiddenNameHeader))
			require.Equal(t, strconv.Itoa(int(tc.cause)), header.Get(auth.MCPHiddenCauseHeader))
			note := header.Get(auth.MCPProjectLimitNoteHeader)
			require.Equal(t, tc.grant != nil, strings.Contains(note, pickProjects), note)

			limit, err := mcpProjectLimitFromContext(ctx)
			require.NoError(t, err)
			_, err = in.check(ctx, limit, v1connect.InstanceServiceCreateInstanceProcedure, &v1pb.CreateInstanceRequest{InstanceId: "new"})
			require.Error(t, err)
			require.Equal(t, tc.grant != nil, strings.Contains(err.Error(), leaveAllOn), err.Error())
			require.NotContains(t, err.Error(), pickProjects)
			require.Equal(t, tc.workspace != nil, strings.Contains(err.Error(), auth.MCPCeilingLocation), err.Error())
			// Under both limits, lifting only one leaves it refused.
			require.Equal(t, tc.cause == auth.MCPProjectsLimitedByEither,
				strings.Contains(err.Error(), "let MCP reach all projects under "+auth.MCPCeilingLocation+", and then connect again"), err.Error())
		})
	}
}

func TestMCPProjectLimitCheck(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	in := newMCPProjectLimitFixture(ctx, t)
	allowed := &mcpProjectLimit{workspace: "default", projects: []string{"allowed"}}
	withDefault := &mcpProjectLimit{workspace: "default", projects: []string{"allowed", "default-default"}}
	soloStage := storedPlan(t, in, "instances/solo/databases/orders") + "/rollout/stages/prod"
	soloIssue := strings.Replace(storedPlan(t, in, "instances/solo/databases/orders"), "/plans/", "/issues/", 1)
	sharedIssue := strings.Replace(storedPlan(t, in, "instances/shared/databases/orders"), "/plans/", "/issues/", 1)

	cases := []struct {
		name      string
		limit     *mcpProjectLimit
		procedure string
		request   proto.Message
		want      connect.Code // 0 lets the request through
	}{
		{"database in an allowed project", allowed, v1connect.DatabaseServiceGetDatabaseProcedure,
			&v1pb.GetDatabaseRequest{Name: "instances/shared/databases/orders"}, 0},
		{"database in an excluded project", allowed, v1connect.DatabaseServiceGetDatabaseProcedure,
			&v1pb.GetDatabaseRequest{Name: "instances/shared/databases/payroll"}, connect.CodePermissionDenied},
		{"a missing database gets the resolver's answer", allowed, v1connect.DatabaseServiceGetDatabaseProcedure,
			&v1pb.GetDatabaseRequest{Name: "instances/shared/databases/missing"}, connect.CodeNotFound},
		{"an excluded project", allowed, v1connect.ProjectServiceGetProjectProcedure,
			&v1pb.GetProjectRequest{Name: "projects/excluded"}, connect.CodePermissionDenied},
		{"a project-scoped method never resolves to the workspace", allowed, v1connect.SavedQueryServiceSearchSavedQueriesProcedure,
			&v1pb.SearchSavedQueriesRequest{Parent: "projects/-"}, connect.CodePermissionDenied},
		{"listing a shared instance's databases is filtered, not refused", allowed, v1connect.DatabaseServiceListDatabasesProcedure,
			&v1pb.ListDatabasesRequest{Parent: "instances/shared"}, 0},
		{"a batch names an excluded database under an instance", allowed, v1connect.DatabaseServiceBatchGetDatabasesProcedure,
			&v1pb.BatchGetDatabasesRequest{Parent: "instances/shared", Names: []string{"instances/shared/databases/orders", "instances/shared/databases/payroll"}}, connect.CodePermissionDenied},
		{"a batch of allowed databases under an instance", allowed, v1connect.DatabaseServiceBatchGetDatabasesProcedure,
			&v1pb.BatchGetDatabasesRequest{Parent: "instances/shared", Names: []string{"instances/shared/databases/orders"}}, 0},
		{"workspace configuration", allowed, v1connect.ActuatorServiceGetActuatorInfoProcedure,
			&v1pb.GetActuatorInfoRequest{}, 0},
		{"a filter names an excluded project", allowed, v1connect.InstanceServiceListInstancesProcedure,
			&v1pb.ListInstancesRequest{Filter: `engine == "MYSQL" && project == "projects/excluded"`}, connect.CodePermissionDenied},
		{"a group search filters by an excluded project", allowed, v1connect.GroupServiceSearchGroupsProcedure,
			&v1pb.SearchGroupsRequest{Filter: `project == "projects/excluded"`}, connect.CodePermissionDenied},
		{"a group search", allowed, v1connect.GroupServiceSearchGroupsProcedure, &v1pb.SearchGroupsRequest{}, 0},
		{"a filter lists an excluded project", allowed, v1connect.DatabaseServiceSearchDatabasesProcedure,
			&v1pb.SearchDatabasesRequest{Filter: `project in ["projects/allowed", "projects/excluded"]`}, connect.CodePermissionDenied},
		{"a filter names an allowed project", allowed, v1connect.InstanceServiceListInstancesProcedure,
			&v1pb.ListInstancesRequest{Filter: `project == "projects/allowed"`}, 0},
		{"issues searched in an excluded project", allowed, v1connect.IssueServiceSearchIssuesProcedure,
			&v1pb.SearchIssuesRequest{Parent: "projects/excluded"}, connect.CodePermissionDenied},
		{"issues searched across projects are filtered", allowed, v1connect.IssueServiceSearchIssuesProcedure,
			&v1pb.SearchIssuesRequest{Parent: "projects/-"}, 0},
		{"query history of an excluded project", allowed, v1connect.SQLServiceGetQueryHistoryProcedure,
			&v1pb.GetQueryHistoryRequest{Name: "projects/excluded/queryHistories/1"}, connect.CodePermissionDenied},
		{"query history of an allowed project", allowed, v1connect.QueryHistoryServiceGetQueryHistoryProcedure,
			&v1pb.GetQueryHistoryRequest{Name: "projects/allowed/queryHistories/1"}, 0},
		{"query histories searched in an excluded project", allowed, v1connect.QueryHistoryServiceSearchQueryHistoriesProcedure,
			&v1pb.SearchQueryHistoriesRequest{Parent: "projects/excluded"}, connect.CodePermissionDenied},
		{"a workload identity of an excluded project", allowed, v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure,
			&v1pb.GetWorkloadIdentityRequest{Name: "workloadIdentities/ci@excluded.workload.bytebase.com"}, connect.CodePermissionDenied},
		{"a workspace workload identity", allowed, v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure,
			&v1pb.GetWorkloadIdentityRequest{Name: "workloadIdentities/ci@workload.bytebase.com"}, 0},
		{"a batch names a task of an excluded project", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: "projects/allowed/plans/101/rollout/stages/prod", Tasks: []string{"projects/excluded/plans/101/rollout/stages/prod/tasks/1"}}, connect.CodePermissionDenied},
		{"a batch names tasks of the parent's project", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/2"}}, 0},
		{"syncing a shared instance", withDefault, v1connect.InstanceServiceSyncInstanceProcedure,
			&v1pb.SyncInstanceRequest{Name: "instances/shared"}, connect.CodePermissionDenied},
		{"syncing an instance that holds a deleted excluded database", withDefault, v1connect.InstanceServiceSyncInstanceProcedure,
			&v1pb.SyncInstanceRequest{Name: "instances/stale"}, connect.CodePermissionDenied},
		{"syncing an instance that is not shared", withDefault, v1connect.InstanceServiceSyncInstanceProcedure,
			&v1pb.SyncInstanceRequest{Name: "instances/solo"}, 0},
		{"syncing a workspace instance when the default project is excluded", allowed, v1connect.InstanceServiceSyncInstanceProcedure,
			&v1pb.SyncInstanceRequest{Name: "instances/solo"}, connect.CodePermissionDenied},
		{"a batch sync with one shared instance", withDefault, v1connect.InstanceServiceBatchSyncInstancesProcedure,
			&v1pb.BatchSyncInstancesRequest{Requests: []*v1pb.SyncInstanceRequest{{Name: "instances/solo"}, {Name: "instances/shared"}}}, connect.CodePermissionDenied},
		{"creating an instance", withDefault, v1connect.InstanceServiceCreateInstanceProcedure,
			&v1pb.CreateInstanceRequest{InstanceId: "new"}, connect.CodePermissionDenied},
		{"a comment whose text starts like a project name", allowed, v1connect.IssueServiceCreateIssueCommentProcedure,
			&v1pb.CreateIssueCommentRequest{Parent: "projects/allowed/issues/1", IssueComment: &v1pb.IssueComment{Comment: "projects/excluded is ready for review"}}, 0},
		{"a plan whose sheet names an excluded project", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{Id: "1", Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
				ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{Targets: []string{"instances/solo/databases/orders"}, Sheet: "projects/excluded/sheets/abc"},
			}}}}}, connect.CodePermissionDenied},
		{"a plan whose sheet is in its own project", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{Id: "1", Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
				ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{Targets: []string{"instances/solo/databases/orders"}, Sheet: "projects/allowed/sheets/abc"},
			}}}}}, 0},
		{"a release whose file sheet names an excluded project", allowed, v1connect.ReleaseServiceCreateReleaseProcedure,
			&v1pb.CreateReleaseRequest{Parent: "projects/allowed", Release: &v1pb.Release{Files: []*v1pb.Release_File{{Sheet: "projects/excluded/sheets/abc"}}}}, connect.CodePermissionDenied},
		{"a revision whose sheet names an excluded project", allowed, v1connect.RevisionServiceBatchCreateRevisionsProcedure,
			&v1pb.BatchCreateRevisionsRequest{Parent: "instances/solo/databases/orders", Requests: []*v1pb.CreateRevisionRequest{{Parent: "instances/solo/databases/orders", Revision: &v1pb.Revision{Sheet: "projects/excluded/sheets/abc"}}}}, connect.CodePermissionDenied},
		{"a revision whose sheet is in its database's project", allowed, v1connect.RevisionServiceBatchCreateRevisionsProcedure,
			&v1pb.BatchCreateRevisionsRequest{Parent: "instances/solo/databases/orders", Requests: []*v1pb.CreateRevisionRequest{{Parent: "instances/solo/databases/orders", Revision: &v1pb.Revision{Sheet: "projects/allowed/sheets/abc"}}}}, 0},
		{"a plan on an instance that is not shared", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("instances/solo/databases/orders")}, 0},
		{"a plan for an allowed database on a shared instance", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("instances/shared/databases/orders")}, connect.CodePermissionDenied},
		{"a plan for an excluded database", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("instances/solo/databases/orders", "instances/shared/databases/payroll")}, connect.CodePermissionDenied},
		{"a plan for a group that reaches a shared instance", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("projects/allowed/databaseGroups/orders")}, connect.CodePermissionDenied},
		{"a plan for a group on an instance that is not shared", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("projects/allowed/databaseGroups/ledger")}, 0},
		{"a database to create on a shared instance", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{Config: &v1pb.Plan_Spec_CreateDatabaseConfig{
				CreateDatabaseConfig: &v1pb.Plan_CreateDatabaseConfig{Target: "instances/shared", Database: "new"},
			}}}}}, connect.CodePermissionDenied},
		{"new specs of an updated plan", allowed, v1connect.PlanServiceUpdatePlanProcedure,
			&v1pb.UpdatePlanRequest{Plan: withName(changePlan("instances/shared/databases/orders"), storedPlan(t, in, "instances/solo/databases/orders")), UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}}}, connect.CodePermissionDenied},
		{"stored specs of an updated plan", allowed, v1connect.PlanServiceUpdatePlanProcedure,
			&v1pb.UpdatePlanRequest{Plan: &v1pb.Plan{Name: storedPlan(t, in, "instances/shared/databases/orders"), Title: "t"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"checks of a stored plan on a shared instance", allowed, v1connect.PlanServiceRunPlanChecksProcedure,
			&v1pb.RunPlanChecksRequest{Name: storedPlan(t, in, "instances/shared/databases/orders")}, connect.CodePermissionDenied},
		{"a rollout of a stored plan on an instance that is not shared", allowed, v1connect.RolloutServiceCreateRolloutProcedure,
			&v1pb.CreateRolloutRequest{Parent: storedPlan(t, in, "instances/solo/databases/orders")}, 0},
		{"a rollout of a stored plan on a shared instance", allowed, v1connect.RolloutServiceCreateRolloutProcedure,
			&v1pb.CreateRolloutRequest{Parent: storedPlan(t, in, "instances/shared/databases/orders")}, connect.CodePermissionDenied},
		{"a task that holds a shared instance under a plan that does not", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/1"}}, connect.CodePermissionDenied},
		{"a task named under another plan runs from the parent's plan", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{strings.Replace(soloStage, "/plans/", "/plans/9", 1) + "/tasks/1"}}, connect.CodePermissionDenied},
		{"a task the parent's plan does not hold", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/77"}}, connect.CodePermissionDenied},
		{"a batch repeating a task", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/2", soloStage + "/tasks/2"}}, 0},
		{"a batch with one task the plan does not hold", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/2", soloStage + "/tasks/77"}}, connect.CodePermissionDenied},
		{"a task on an instance that is not shared", allowed, v1connect.RolloutServiceBatchRunTasksProcedure,
			&v1pb.BatchRunTasksRequest{Parent: soloStage, Tasks: []string{soloStage + "/tasks/2"}}, 0},
		{"a database on a project's own instance", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("projects/allowed/instances/own/databases/books")}, 0},
		{"a release checked against a project's own instance", allowed, v1connect.ReleaseServiceCheckReleaseProcedure,
			&v1pb.CheckReleaseRequest{Parent: "projects/allowed", Targets: []string{"projects/allowed/instances/own/databases/books"}}, 0},
		{"a database group that is gone", allowed, v1connect.PlanServiceCreatePlanProcedure,
			&v1pb.CreatePlanRequest{Parent: "projects/allowed", Plan: changePlan("projects/allowed/databaseGroups/gone")}, connect.CodePermissionDenied},
		{"a plan an update creates", allowed, v1connect.PlanServiceUpdatePlanProcedure,
			&v1pb.UpdatePlanRequest{AllowMissing: true, Plan: withName(changePlan("instances/shared/databases/orders"), "projects/allowed/plans/999"), UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"an issue for a plan on a shared instance", allowed, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/allowed", Issue: &v1pb.Issue{Plan: storedPlan(t, in, "instances/shared/databases/orders")}}, connect.CodePermissionDenied},
		{"an issue whose plan name carries another allowed project", withDefault, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/allowed", Issue: &v1pb.Issue{Plan: strings.Replace(storedPlan(t, in, "instances/shared/databases/orders"), "projects/allowed", "projects/default-default", 1)}}, connect.CodePermissionDenied},
		{"an update that creates an issue whose plan name carries another allowed project", withDefault, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{AllowMissing: true, Issue: &v1pb.Issue{Name: "projects/allowed/issues/999", Plan: strings.Replace(storedPlan(t, in, "instances/shared/databases/orders"), "projects/allowed", "projects/default-default", 1)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"an update that creates an issue for a plan on a shared instance", allowed, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{AllowMissing: true, Issue: &v1pb.Issue{Name: "projects/allowed/issues/999", Plan: storedPlan(t, in, "instances/shared/databases/orders")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"a role request in an excluded project", allowed, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/excluded", Issue: &v1pb.Issue{Type: v1pb.Issue_ROLE_GRANT}}, connect.CodePermissionDenied},
		{"an issue naming a plan of an excluded project", allowed, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/allowed", Issue: &v1pb.Issue{Plan: strings.Replace(storedPlan(t, in, "instances/solo/databases/orders"), "projects/allowed", "projects/excluded", 1)}}, connect.CodePermissionDenied},
		{"an update that creates an issue naming a plan of an excluded project", allowed, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{AllowMissing: true, Issue: &v1pb.Issue{Name: "projects/allowed/issues/999", Plan: strings.Replace(storedPlan(t, in, "instances/solo/databases/orders"), "projects/allowed", "projects/excluded", 1)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"an update to a missing issue without allow_missing judges no plan", allowed, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{Issue: &v1pb.Issue{Name: "projects/allowed/issues/999", Plan: storedPlan(t, in, "instances/shared/databases/orders")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, 0},
		{"an update to an existing issue judges its stored plan, not a sent one", allowed, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{Issue: &v1pb.Issue{Name: soloIssue, Plan: storedPlan(t, in, "instances/shared/databases/orders"), Title: "t"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, 0},
		{"an issue for a plan on an instance that is not shared", allowed, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/allowed", Issue: &v1pb.Issue{Plan: storedPlan(t, in, "instances/solo/databases/orders")}}, 0},
		{"an update to an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceUpdateIssueProcedure,
			&v1pb.UpdateIssueRequest{Issue: &v1pb.Issue{Name: sharedIssue, Title: "t"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, connect.CodePermissionDenied},
		{"reopening an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceBatchUpdateIssuesStatusProcedure,
			&v1pb.BatchUpdateIssuesStatusRequest{Parent: "projects/allowed", Issues: []string{soloIssue, sharedIssue}, Status: v1pb.IssueStatus_OPEN}, connect.CodePermissionDenied},
		{"reopening an issue whose plan is on an instance that is not shared", allowed, v1connect.IssueServiceBatchUpdateIssuesStatusProcedure,
			&v1pb.BatchUpdateIssuesStatusRequest{Parent: "projects/allowed", Issues: []string{soloIssue}, Status: v1pb.IssueStatus_OPEN}, 0},
		{"canceling an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceBatchUpdateIssuesStatusProcedure,
			&v1pb.BatchUpdateIssuesStatusRequest{Parent: "projects/allowed", Issues: []string{sharedIssue}, Status: v1pb.IssueStatus_CANCELED}, 0},
		{"approving an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceApproveIssueProcedure,
			&v1pb.ApproveIssueRequest{Name: sharedIssue}, connect.CodePermissionDenied},
		{"approving an issue whose plan is on an instance that is not shared", allowed, v1connect.IssueServiceApproveIssueProcedure,
			&v1pb.ApproveIssueRequest{Name: soloIssue}, 0},
		{"running the review of an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceRunReviewProcedure,
			&v1pb.RunReviewRequest{Name: sharedIssue + common.ReviewRunSuffix}, connect.CodePermissionDenied},
		{"resolving a review thread of an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceUpdateIssueCommentProcedure,
			&v1pb.UpdateIssueCommentRequest{Parent: sharedIssue, IssueComment: &v1pb.IssueComment{Name: sharedIssue + "/issueComments/1", ThreadState: v1pb.IssueComment_RESOLVED.Enum()}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"thread_state"}}}, connect.CodePermissionDenied},
		{"reopening a review thread of an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceUpdateIssueCommentProcedure,
			&v1pb.UpdateIssueCommentRequest{Parent: sharedIssue, IssueComment: &v1pb.IssueComment{Name: sharedIssue + "/issueComments/1", ThreadState: v1pb.IssueComment_OPEN.Enum()}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"thread_state"}}}, 0},
		{"editing a comment of an issue whose plan is on a shared instance", allowed, v1connect.IssueServiceUpdateIssueCommentProcedure,
			&v1pb.UpdateIssueCommentRequest{Parent: sharedIssue, IssueComment: &v1pb.IssueComment{Name: sharedIssue + "/issueComments/1"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"comment"}}}, 0},
		{"a release checked against a shared instance", allowed, v1connect.ReleaseServiceCheckReleaseProcedure,
			&v1pb.CheckReleaseRequest{Parent: "projects/allowed", Targets: []string{"instances/shared/databases/orders"}}, connect.CodePermissionDenied},
		{"a method with no entry", withDefault, "/bytebase.v1.InstanceService/NotServed",
			&v1pb.GetInstanceRequest{Name: "instances/solo"}, connect.CodePermissionDenied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := in.check(ctx, tc.limit, tc.procedure, tc.request)
			if tc.want == 0 {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Equal(t, tc.want, connect.CodeOf(err), err.Error())
			if tc.want == connect.CodePermissionDenied {
				require.ErrorContains(t, err, "keeps out of MCP")
				require.NotContains(t, err.Error(), "excluded", "a refusal does not name the project")
			}
		})
	}
}

// TestMCPProjectLimitCheckOfAdministration covers what reads stored data to
// find the projects a request reaches: instances, purges, restores and
// removed environments.
func TestMCPProjectLimitCheckOfAdministration(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	in := newMCPProjectLimitFixture(ctx, t)
	// "traced" holds a database of the allowed project only, and a purge of it
	// would delete another project's query history. Of the archived projects,
	// "waits-shared" and "waits-solo" have a task run that waits, "gives" owns
	// what a purge moves to the default project, and "bots" has an account that
	// made a saved query in the excluded project.
	for _, instance := range []string{"traced", "staging"} {
		_, err := in.store.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instance, Workspace: "default",
			Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
		})
		require.NoError(t, err)
	}
	_, err := in.store.GetDB().ExecContext(ctx, `
    INSERT INTO project (resource_id, workspace, name, deleted) VALUES
      ('waits-shared', 'default', 'waits-shared', TRUE),
      ('waits-solo', 'default', 'waits-solo', TRUE),
      ('gives', 'default', 'gives', TRUE),
      ('bots', 'default', 'bots', TRUE),
      ('empty', 'default', 'empty', TRUE);
    INSERT INTO plan (id, project, creator, name, description) VALUES
      (1, 'waits-shared', 'agent@example.com', 'p', ''), (1, 'waits-solo', 'agent@example.com', 'p', '');
    INSERT INTO task (id, project, plan_id, instance, environment, db_name, type) VALUES
      (1, 'waits-shared', 1, 'shared', 'prod', 'orders', 'DATABASE_MIGRATE'),
      (1, 'waits-solo', 1, 'solo', 'prod', 'orders', 'DATABASE_MIGRATE'),
      (2, 'waits-solo', 1, 'shared', 'prod', 'orders', 'DATABASE_MIGRATE');
    INSERT INTO task_run (id, project, task_id, attempt, status) VALUES
      (1, 'waits-shared', 1, 0, 'PENDING'),
      (1, 'waits-solo', 1, 0, 'AVAILABLE'),
      (2, 'waits-solo', 2, 0, 'DONE');
    INSERT INTO query_history (creator, project, database, statement, type) VALUES
      ('agent@example.com', 'excluded', 'instances/traced/databases/moved', 'SELECT 1', 'QUERY');
    INSERT INTO saved_query (creator, project, name, statement) VALUES
      ('agent@example.com', 'gives', 'q', 'SELECT 1'),
      ('bot@bots.service.bytebase.com', 'excluded', 'q', 'SELECT 1');
    INSERT INTO service_account (name, email, workspace, service_key_hash, project) VALUES
      ('bot', 'bot@bots.service.bytebase.com', 'default', 'unused', 'bots');
    INSERT INTO setting (workspace, name, value) VALUES
      ('default', 'ENVIRONMENT', '{"environments":[{"id":"prod","title":"Prod"},{"id":"qa","title":"QA"},{"id":"dev","title":"Dev"}]}')
      ON CONFLICT (workspace, name) DO UPDATE SET value = EXCLUDED.value;
    UPDATE db SET environment = 'prod' WHERE instance = 'shared' AND name = 'payroll';
    UPDATE db SET environment = 'qa' WHERE instance = 'solo';
    UPDATE instance SET environment = 'dev' WHERE resource_id = 'staging';`)
	require.NoError(t, err)

	allowed := &mcpProjectLimit{workspace: "default", projects: []string{"allowed", "waits-shared", "waits-solo", "gives", "bots", "empty"}}
	withDefault := &mcpProjectLimit{workspace: "default", projects: append([]string{"default-default"}, allowed.projects...)}
	const refused = connect.CodePermissionDenied
	environments := func(ids ...string) *v1pb.UpdateSettingRequest {
		var list []*v1pb.EnvironmentSetting_Environment
		for _, id := range ids {
			list = append(list, &v1pb.EnvironmentSetting_Environment{Id: id, Title: id})
		}
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/ENVIRONMENT", Value: &v1pb.SettingValue{
			Value: &v1pb.SettingValue_Environment{Environment: &v1pb.EnvironmentSetting{Environments: list}},
		}}}
	}
	updateInstance := func(name string, allowMissing bool) *v1pb.UpdateInstanceRequest {
		return &v1pb.UpdateInstanceRequest{Instance: &v1pb.Instance{Name: name, Title: "t"}, AllowMissing: allowMissing, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}
	}
	moveDatabase := func(name, project string) *v1pb.UpdateDatabaseRequest {
		return &v1pb.UpdateDatabaseRequest{Database: &v1pb.Database{Name: name, Project: project}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"project"}}}
	}
	soloPlan := storedPlan(t, in, "instances/solo/databases/orders")
	issueOf := func(target string) string {
		return strings.Replace(storedPlan(t, in, target), "/plans/", "/issues/", 1)
	}

	cases := []struct {
		name      string
		limit     *mcpProjectLimit
		procedure string
		request   proto.Message
		want      connect.Code
	}{
		{"updating a shared instance", withDefault, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("instances/shared", false), refused},
		{"updating an instance that is not shared", withDefault, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("instances/solo", false), 0},
		{"updating a workspace instance with the default project left out", allowed, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("instances/solo", false), refused},
		{"updating a project's own instance", allowed, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("projects/allowed/instances/own", false), 0},
		{"an update that creates an instance", withDefault, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("instances/new", true), refused},
		{"an update that creates a project's instance", withDefault, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("projects/allowed/instances/new", true), refused},
		{"allow_missing on an instance that exists", withDefault, v1connect.InstanceServiceUpdateInstanceProcedure, updateInstance("instances/solo", true), 0},
		{"a batch update with one shared instance", withDefault, v1connect.InstanceServiceBatchUpdateInstancesProcedure,
			&v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{updateInstance("instances/solo", false), updateInstance("instances/shared", false)}}, refused},
		{"a batch update of an instance that is not shared", withDefault, v1connect.InstanceServiceBatchUpdateInstancesProcedure,
			&v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{updateInstance("instances/solo", false)}}, 0},
		{"archiving a shared instance", withDefault, v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/shared"}, refused},
		{"archiving an instance that is not shared", withDefault, v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/solo"}, 0},
		{"archiving an instance another project queried", withDefault, v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/traced"}, 0},
		{"purging an instance another project queried", withDefault, v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/traced", Purge: true}, refused},
		{"purging an instance with no other project's history", withDefault, v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/solo", Purge: true}, 0},
		{"restoring a shared instance", withDefault, v1connect.InstanceServiceUndeleteInstanceProcedure, &v1pb.UndeleteInstanceRequest{Name: "instances/shared"}, refused},
		{"restoring an instance that is not shared", withDefault, v1connect.InstanceServiceUndeleteInstanceProcedure, &v1pb.UndeleteInstanceRequest{Name: "instances/solo"}, 0},
		{"removing a shared instance's data source", withDefault, v1connect.InstanceServiceRemoveDataSourceProcedure, &v1pb.RemoveDataSourceRequest{Name: "instances/shared"}, refused},
		{"removing a data source of an instance that is not shared", withDefault, v1connect.InstanceServiceRemoveDataSourceProcedure, &v1pb.RemoveDataSourceRequest{Name: "instances/solo"}, 0},
		{"adding a data source", withDefault, v1connect.InstanceServiceAddDataSourceProcedure, &v1pb.AddDataSourceRequest{Name: "instances/solo"}, refused},
		{"changing a data source", withDefault, v1connect.InstanceServiceUpdateDataSourceProcedure, &v1pb.UpdateDataSourceRequest{Name: "instances/solo"}, refused},
		{"listing the databases on a shared server", withDefault, v1connect.InstanceServiceListInstanceDatabaseProcedure, &v1pb.ListInstanceDatabaseRequest{Name: "instances/shared"}, refused},
		{"listing the databases on a server that is not shared", withDefault, v1connect.InstanceServiceListInstanceDatabaseProcedure, &v1pb.ListInstanceDatabaseRequest{Name: "instances/solo"}, 0},
		{"listing the databases of a connection in the request", withDefault, v1connect.InstanceServiceListInstanceDatabaseProcedure,
			&v1pb.ListInstanceDatabaseRequest{Name: "instances/solo", Instance: &v1pb.Instance{}}, refused},
		{"listing Neon branches", withDefault, v1connect.InstanceServiceDiscoverNeonBranchesProcedure, &v1pb.DiscoverNeonBranchesRequest{}, refused},
		{"importing instances", withDefault, v1connect.InstanceServiceImportInstancesProcedure, &v1pb.ImportInstancesRequest{}, refused},
		{"preparing the sample instance", withDefault, v1connect.InstanceServicePrepareSampleProjectInstanceProcedure, &v1pb.PrepareSampleProjectInstanceRequest{Parent: "projects/allowed"}, refused},

		{"moving a database to an allowed project", withDefault, v1connect.DatabaseServiceUpdateDatabaseProcedure, moveDatabase("instances/solo/databases/orders", "projects/default-default"), 0},
		{"moving a database to a project left out", withDefault, v1connect.DatabaseServiceUpdateDatabaseProcedure, moveDatabase("instances/solo/databases/orders", "projects/excluded"), refused},
		{"moving a database to a default project left out", allowed, v1connect.DatabaseServiceUpdateDatabaseProcedure, moveDatabase("instances/solo/databases/orders", "projects/default-default"), refused},
		{"taking a database from a project left out", withDefault, v1connect.DatabaseServiceUpdateDatabaseProcedure, moveDatabase("instances/shared/databases/payroll", "projects/allowed"), refused},
		{"a batch that takes one database from a project left out", withDefault, v1connect.DatabaseServiceBatchUpdateDatabasesProcedure,
			&v1pb.BatchUpdateDatabasesRequest{Parent: "-", Requests: []*v1pb.UpdateDatabaseRequest{
				moveDatabase("instances/solo/databases/orders", "projects/allowed"), moveDatabase("instances/shared/databases/payroll", "projects/allowed"),
			}}, refused},
		{"a batch within allowed projects", withDefault, v1connect.DatabaseServiceBatchUpdateDatabasesProcedure,
			&v1pb.BatchUpdateDatabasesRequest{Parent: "-", Requests: []*v1pb.UpdateDatabaseRequest{moveDatabase("instances/solo/databases/orders", "projects/allowed")}}, 0},

		{"archiving a project left out", withDefault, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/excluded"}, refused},
		{"archiving a project moves nothing", allowed, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/gives"}, 0},
		{"a purge that moves saved queries to a default project left out", allowed, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/gives", Purge: true}, refused},
		{"a purge that moves saved queries to an allowed default project", withDefault, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/gives", Purge: true}, 0},
		{"a purge that moves databases to a default project left out", allowed, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/allowed", Purge: true}, refused},
		{"a purge that deletes saved queries of a project left out", withDefault, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/bots", Purge: true}, refused},
		{"a purge of an empty project", allowed, v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/empty", Purge: true}, 0},
		{"a batch purge that moves saved queries to a default project left out", allowed, v1connect.ProjectServiceBatchDeleteProjectsProcedure,
			&v1pb.BatchDeleteProjectsRequest{Names: []string{"projects/empty", "projects/gives"}, Purge: true}, refused},
		{"a batch purge of an empty project", allowed, v1connect.ProjectServiceBatchDeleteProjectsProcedure, &v1pb.BatchDeleteProjectsRequest{Names: []string{"projects/empty"}, Purge: true}, 0},
		{"restoring a project whose waiting task run is on a shared instance", withDefault, v1connect.ProjectServiceUndeleteProjectProcedure, &v1pb.UndeleteProjectRequest{Name: "projects/waits-shared"}, refused},
		{"restoring a project whose waiting task run is on an instance that is not shared", withDefault, v1connect.ProjectServiceUndeleteProjectProcedure, &v1pb.UndeleteProjectRequest{Name: "projects/waits-solo"}, 0},

		{"creating a project", allowed, v1connect.ProjectServiceCreateProjectProcedure, &v1pb.CreateProjectRequest{ProjectId: "new", Project: &v1pb.Project{Title: "New"}}, 0},
		{"a webhook of a project left out", withDefault, v1connect.ProjectServiceAddWebhookProcedure, &v1pb.AddWebhookRequest{Project: "projects/excluded"}, refused},
		{"a webhook of an allowed project", allowed, v1connect.ProjectServiceAddWebhookProcedure, &v1pb.AddWebhookRequest{Project: "projects/allowed"}, 0},
		{"changing a webhook of a project left out", withDefault, v1connect.ProjectServiceUpdateWebhookProcedure, &v1pb.UpdateWebhookRequest{Webhook: &v1pb.Webhook{Name: "projects/excluded/webhooks/1"}}, refused},
		{"removing a webhook of a project left out", withDefault, v1connect.ProjectServiceRemoveWebhookProcedure, &v1pb.RemoveWebhookRequest{Webhook: &v1pb.Webhook{Name: "projects/excluded/webhooks/1"}}, refused},
		{"testing a webhook of a project left out", withDefault, v1connect.ProjectServiceTestWebhookProcedure, &v1pb.TestWebhookRequest{Project: "projects/excluded", Webhook: &v1pb.Webhook{}}, refused},

		{"the audit log of an allowed project", allowed, v1connect.AuditLogServiceSearchAuditLogsProcedure, &v1pb.SearchAuditLogsRequest{Parent: "projects/allowed"}, 0},
		{"the audit log of a project left out", withDefault, v1connect.AuditLogServiceSearchAuditLogsProcedure, &v1pb.SearchAuditLogsRequest{Parent: "projects/excluded"}, refused},
		{"the workspace's audit log", withDefault, v1connect.AuditLogServiceSearchAuditLogsProcedure, &v1pb.SearchAuditLogsRequest{Parent: "workspaces/default"}, refused},
		{"everyone's queries in an allowed project", allowed, v1connect.QueryHistoryServiceListQueryHistoriesProcedure, &v1pb.ListQueryHistoriesRequest{Parent: "projects/allowed"}, 0},
		{"everyone's queries in a project left out", withDefault, v1connect.QueryHistoryServiceListQueryHistoriesProcedure, &v1pb.ListQueryHistoriesRequest{Parent: "projects/excluded"}, refused},
		{"everyone's queries in every project", withDefault, v1connect.QueryHistoryServiceListQueryHistoriesProcedure, &v1pb.ListQueryHistoriesRequest{Parent: "projects/-"}, refused},
		{"everyone's queries in every project by the old method", withDefault, v1connect.SQLServiceListQueryHistoriesProcedure, &v1pb.ListQueryHistoriesRequest{Parent: "projects/-"}, refused},
		{"exporting the workspace's audit log", withDefault, v1connect.AuditLogServiceExportAuditLogsProcedure, &v1pb.ExportAuditLogsRequest{Parent: "workspaces/default"}, refused},

		{"a service account of a project left out", withDefault, v1connect.ServiceAccountServiceGetServiceAccountProcedure, &v1pb.GetServiceAccountRequest{Name: "serviceAccounts/ci@excluded.service.bytebase.com"}, refused},
		{"a workspace service account", allowed, v1connect.ServiceAccountServiceDeleteServiceAccountProcedure, &v1pb.DeleteServiceAccountRequest{Name: "serviceAccounts/ci@service.bytebase.com"}, 0},
		{"deleting a service account of a project left out", withDefault, v1connect.ServiceAccountServiceDeleteServiceAccountProcedure, &v1pb.DeleteServiceAccountRequest{Name: "serviceAccounts/ci@excluded.service.bytebase.com"}, refused},
		{"restoring a service account of a project left out", withDefault, v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure, &v1pb.UndeleteServiceAccountRequest{Name: "serviceAccounts/ci@excluded.service.bytebase.com"}, refused},
		{"changing a service account of a project left out", withDefault, v1connect.ServiceAccountServiceUpdateServiceAccountProcedure,
			&v1pb.UpdateServiceAccountRequest{ServiceAccount: &v1pb.ServiceAccount{Name: "serviceAccounts/ci@excluded.service.bytebase.com"}}, refused},
		{"creating a service account in a project left out", withDefault, v1connect.ServiceAccountServiceCreateServiceAccountProcedure, &v1pb.CreateServiceAccountRequest{Parent: "projects/excluded"}, refused},
		{"changing a workload identity of a project left out", withDefault, v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure,
			&v1pb.UpdateWorkloadIdentityRequest{WorkloadIdentity: &v1pb.WorkloadIdentity{Name: "workloadIdentities/ci@excluded.workload.bytebase.com"}}, refused},
		{"deleting a workload identity of a project left out", withDefault, v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure, &v1pb.DeleteWorkloadIdentityRequest{Name: "workloadIdentities/ci@excluded.workload.bytebase.com"}, refused},
		{"restoring a workspace workload identity", allowed, v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure, &v1pb.UndeleteWorkloadIdentityRequest{Name: "workloadIdentities/ci@workload.bytebase.com"}, 0},

		{"a policy of a project left out", withDefault, v1connect.OrgPolicyServiceDeletePolicyProcedure, &v1pb.DeletePolicyRequest{Name: "projects/excluded/policies/data_query"}, refused},
		{"a workspace policy", allowed, v1connect.OrgPolicyServiceDeletePolicyProcedure, &v1pb.DeletePolicyRequest{Name: "policies/data_query"}, 0},
		{"a new policy of a project left out", withDefault, v1connect.OrgPolicyServiceCreatePolicyProcedure, &v1pb.CreatePolicyRequest{Parent: "projects/excluded"}, refused},

		{"removing an environment that holds a database of a project left out", withDefault, v1connect.SettingServiceUpdateSettingProcedure, environments("qa", "dev"), refused},
		{"removing an environment that holds allowed databases only", withDefault, v1connect.SettingServiceUpdateSettingProcedure, environments("prod", "dev"), 0},
		{"removing an environment of an instance with the default project left out", allowed, v1connect.SettingServiceUpdateSettingProcedure, environments("prod", "qa"), refused},
		{"removing an environment of an instance with the default project allowed", withDefault, v1connect.SettingServiceUpdateSettingProcedure, environments("prod", "qa"), 0},
		{"adding an environment", allowed, v1connect.SettingServiceUpdateSettingProcedure, environments("prod", "qa", "dev", "new"), 0},

		{"activity on a shared server", withDefault, v1connect.RolloutServiceGetTaskRunSessionProcedure, &v1pb.GetTaskRunSessionRequest{Parent: soloPlan + "/rollout/stages/prod/tasks/1/taskRuns/1"}, refused},
		{"activity on a server that is not shared", withDefault, v1connect.RolloutServiceGetTaskRunSessionProcedure, &v1pb.GetTaskRunSessionRequest{Parent: soloPlan + "/rollout/stages/prod/tasks/2/taskRuns/1"}, 0},
		{"activity of a task the plan does not hold", withDefault, v1connect.RolloutServiceGetTaskRunSessionProcedure, &v1pb.GetTaskRunSessionRequest{Parent: soloPlan + "/rollout/stages/prod/tasks/77/taskRuns/1"}, connect.CodeNotFound},
		{"retrying the approval of a change on a shared instance", allowed, v1connect.IssueServiceRetryIssueApprovalProcedure, &v1pb.RetryIssueApprovalRequest{Name: issueOf("instances/shared/databases/orders")}, refused},
		{"retrying the approval of a change on an instance that is not shared", allowed, v1connect.IssueServiceRetryIssueApprovalProcedure, &v1pb.RetryIssueApprovalRequest{Name: issueOf("instances/solo/databases/orders")}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := in.check(ctx, tc.limit, tc.procedure, tc.request)
			if tc.want == 0 {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Equal(t, tc.want, connect.CodeOf(err), err.Error())
			if tc.want == refused {
				require.ErrorContains(t, err, "keeps out of MCP")
			}
			require.NotContains(t, err.Error(), "projects/excluded", "a refusal does not name the project")
		})
	}
}

func TestMCPProjectLimitCheckForTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newMCPProjectLimitFixture(ctx, t)
	check := NewMCPProjectLimitCheck(in.store)
	limited := store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"allowed"}, true)
	issue := func(target string) *v1pb.ApproveIssueRequest {
		return &v1pb.ApproveIssueRequest{Name: strings.Replace(storedPlan(t, in, target), "/plans/", "/issues/", 1)}
	}
	const sharedReason = "because it acts on an instance that also holds databases of a project this workspace keeps out of MCP"
	for _, tc := range []struct {
		name, procedure string
		request         proto.Message
		// want is the refusal's reason, or empty for a request let through.
		want string
	}{
		{"an issue on an unshared instance", v1connect.IssueServiceApproveIssueProcedure, issue("instances/solo/databases/orders"), ""},
		{"an issue on a shared instance", v1connect.IssueServiceApproveIssueProcedure, issue("instances/shared/databases/orders"), sharedReason},
		{"a setting of an allowed project", v1connect.ProjectServiceUpdateProjectProcedure,
			&v1pb.UpdateProjectRequest{Project: &v1pb.Project{Name: "projects/allowed"}}, ""},
		{"exemptions of an allowed project", v1connect.OrgPolicyServiceUpdatePolicyProcedure,
			&v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "projects/allowed/policies/masking_exemption"}}, ""},
		{"exemptions of an excluded project", v1connect.OrgPolicyServiceUpdatePolicyProcedure,
			&v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "projects/excluded/policies/masking_exemption"}}, "because it reaches a project this workspace keeps out of MCP"},
		{"an identity in an excluded project", v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure,
			&v1pb.CreateWorkloadIdentityRequest{Parent: "projects/excluded"}, "because it reaches a project this workspace keeps out of MCP"},
		{"a new instance in an allowed project", v1connect.InstanceServiceCreateInstanceProcedure,
			&v1pb.CreateInstanceRequest{Parent: new("projects/allowed")}, "because a new instance can hold databases of a project this workspace keeps out of MCP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, check(ctx, "default", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, nil, tc.procedure, tc.request), "all projects")
			err := check(ctx, "default", limited, nil, tc.procedure, tc.request)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestMCPProjectLimitUnderAllProjectsReadsNothing(t *testing.T) {
	t.Parallel()
	// A nil store panics on any read.
	in := NewMCPProjectLimitInterceptor(nil)
	reached := false
	next := func(context.Context) (proto.Message, error) {
		reached = true
		return &v1pb.Database{}, nil
	}
	ctx := withMCPSettings(context.Background(), &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE})
	err := callUnary(ctx, v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{Name: "instances/shared/databases/payroll"}, next, in)
	require.NoError(t, err)
	require.True(t, reached)

	reached = false
	err = callUnary(context.Background(), v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{}, next, in)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err), "no stamped setting fails closed")
	require.False(t, reached)
}

func TestMCPProjectLimitFiltersLists(t *testing.T) {
	t.Parallel()
	allowed := func(project string) bool { return project == "allowed" }

	databases := &v1pb.ListDatabasesResponse{Databases: []*v1pb.Database{
		{Name: "instances/shared/databases/orders", Project: "projects/allowed"},
		{Name: "instances/shared/databases/payroll", Project: "projects/excluded"},
	}}
	filterDatabases(databases, allowed)
	require.Len(t, databases.Databases, 1)
	require.Equal(t, "projects/allowed", databases.Databases[0].Project)

	projects := &v1pb.SearchProjectsResponse{Projects: []*v1pb.Project{{Name: "projects/allowed"}, {Name: "projects/excluded"}}}
	filterProjects(projects, allowed)
	require.Len(t, projects.Projects, 1)

	issues := &v1pb.SearchIssuesResponse{Issues: []*v1pb.Issue{{Name: "projects/excluded/issues/1"}, {Name: "projects/allowed/issues/1"}}}
	filterIssues(issues, allowed)
	require.Equal(t, "projects/allowed/issues/1", issues.Issues[0].Name)
	require.Len(t, issues.Issues, 1)

	policies := &v1pb.ListPoliciesResponse{Policies: []*v1pb.Policy{
		{Name: "workspaces/default/policies/masking_rule"},
		{Name: "environments/prod/policies/tag"},
		{Name: "projects/allowed/policies/masking_exemption"},
		{Name: "projects/excluded/policies/masking_exemption"},
	}}
	filterPolicies(policies, allowed)
	require.Len(t, policies.Policies, 3)

	plans := &v1pb.ListPlansResponse{Plans: []*v1pb.Plan{{Name: "projects/excluded/plans/1"}}}
	filterPlans(plans, allowed)
	require.Empty(t, plans.Plans)

	grants := &v1pb.SearchMyAccessGrantsResponse{AccessGrants: []*v1pb.AccessGrant{{Name: "projects/excluded/accessGrants/1"}}}
	filterAccessGrants(grants, allowed)
	require.Empty(t, grants.AccessGrants)
}

func TestMCPProjectLimitListNote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, procedure string
		msg             any
		noted           bool
	}{
		{"projects", v1connect.ProjectServiceSearchProjectsProcedure, &v1pb.SearchProjectsRequest{}, true},
		{"all projects of a workspace", v1connect.ProjectServiceListProjectsProcedure, &v1pb.ListProjectsRequest{}, true},
		{"databases the user can view", v1connect.DatabaseServiceSearchDatabasesProcedure, &v1pb.SearchDatabasesRequest{}, true},
		{"databases of an instance", v1connect.DatabaseServiceListDatabasesProcedure, &v1pb.ListDatabasesRequest{Parent: "instances/shared"}, true},
		{"databases of one project", v1connect.DatabaseServiceListDatabasesProcedure, &v1pb.ListDatabasesRequest{Parent: "projects/allowed"}, false},
		{"issues of every project", v1connect.IssueServiceSearchIssuesProcedure, &v1pb.SearchIssuesRequest{Parent: "projects/-"}, true},
		{"issues of one project", v1connect.IssueServiceSearchIssuesProcedure, &v1pb.SearchIssuesRequest{Parent: "projects/allowed"}, false},
		{"not a list", v1connect.ProjectServiceGetProjectProcedure, &v1pb.GetProjectRequest{Name: "projects/allowed"}, false},
		{"workspace configuration", v1connect.InstanceServiceListInstancesProcedure, &v1pb.ListInstancesRequest{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, by := range []struct {
				cause           auth.MCPProjectLimitCause
				admin, connects bool
			}{
				{auth.MCPProjectsLimitedByWorkspace, true, false},
				{auth.MCPProjectsLimitedByGrant, false, true},
				{auth.MCPProjectsLimitedByEither, true, true},
			} {
				note := (&mcpProjectLimit{cause: by.cause}).listNote(mcpProjectLimitTable[tc.procedure], tc.msg)
				if !tc.noted {
					require.Empty(t, note)
					continue
				}
				require.Contains(t, note, "may be incomplete")
				require.Equal(t, by.admin, strings.Contains(note, auth.MCPCeilingLocation), note)
				require.Equal(t, by.connects, strings.Contains(note, "connect again"), note)
			}
		})
	}
}

// TestMCPProjectLimitTableCoversServedMethods holds the table to the proto
// annotations: every method MCP serves has an entry, and no entry names a
// method MCP does not serve.
func TestMCPProjectLimitTableCoversServedMethods(t *testing.T) {
	t.Parallel()
	served := map[string]bool{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.class == v1pb.MCPMethodClass_READ || row.class == v1pb.MCPMethodClass_WRITE {
			served[row.procedure] = true
		}
	}
	for procedure := range served {
		_, ok := mcpProjectLimitTable[procedure]
		require.True(t, ok, "%s is served to MCP and has no project limit entry", procedure)
	}
	for procedure := range mcpProjectLimitTable {
		require.True(t, served[procedure], "%s has a project limit entry but MCP does not serve it", procedure)
	}
}

// TestMCPProjectLimitFiltersMatchTheirResponses pins each filter to the
// response its method returns: given one item of an excluded project, the
// filter removes it and reports its name. A renamed response type would leave a filter matching
// nothing.
func TestMCPProjectLimitFiltersMatchTheirResponses(t *testing.T) {
	t.Parallel()
	checked := 0
	for procedure, entry := range mcpProjectLimitTable {
		if entry.filter == nil {
			continue
		}
		checked++
		fullName := protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(procedure, "/"), "/", "."))
		desc, err := protoregistry.GlobalFiles.FindDescriptorByName(fullName)
		require.NoError(t, err, procedure)
		method, ok := desc.(protoreflect.MethodDescriptor)
		require.True(t, ok, procedure)
		msg, err := protoregistry.GlobalTypes.FindMessageByName(method.Output().FullName())
		require.NoError(t, err)
		response := msg.New()
		items := excludedItemList(t, response)
		hidden := entry.filter(response.Interface(), func(string) bool { return false })
		require.Len(t, hidden, 1, "%s: the filter does not report what it removed", procedure)
		require.Zero(t, response.Get(items).List().Len(), "%s: the filter does not handle %s", procedure, method.Output().FullName())
	}
	require.NotZero(t, checked)
}

// excludedItemList appends to the response's item list one item that names an
// excluded project, and returns the list's field.
func excludedItemList(t *testing.T, response protoreflect.Message) protoreflect.FieldDescriptor {
	t.Helper()
	fields := response.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if !field.IsList() || field.Kind() != protoreflect.MessageKind {
			continue
		}
		list := response.Mutable(field).List()
		item := list.NewElement().Message()
		itemFields := item.Descriptor().Fields()
		if name := itemFields.ByName("name"); name != nil {
			item.Set(name, protoreflect.ValueOfString("projects/excluded/items/1"))
		}
		if project := itemFields.ByName("project"); project != nil {
			item.Set(project, protoreflect.ValueOfString("projects/excluded"))
		}
		list.Append(protoreflect.ValueOfMessage(item))
		return field
	}
	t.Fatalf("%s has no item list", response.Descriptor().FullName())
	return nil
}

func TestMCPProjectLimitRolloutTasks(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	in := newMCPProjectLimitFixture(ctx, t)
	limited := withMCPSettings(context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}}),
		store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"allowed"}, true))
	console := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{})
	task := func(instance, database string) *store.TaskMessage {
		return &store.TaskMessage{InstanceID: instance, DatabaseName: &database}
	}
	cases := []struct {
		name  string
		ctx   context.Context
		tasks []*store.TaskMessage
		want  connect.Code
	}{
		{"tasks on an instance that is not shared", limited, []*store.TaskMessage{task("solo", "orders"), task("solo", "ledger")}, 0},
		{"a task a group gained on a shared instance", limited, []*store.TaskMessage{task("solo", "orders"), task("shared", "orders")}, connect.CodePermissionDenied},
		{"an instance task on a shared instance", limited, []*store.TaskMessage{{InstanceID: "shared"}}, connect.CodePermissionDenied},
		{"the console", console, []*store.TaskMessage{task("shared", "orders")}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			marked := false
			err := refuseRolloutTasksOutsideMCPProjects(common.WithSetPermissionDenied(tc.ctx, func() { marked = true }), in.store, tc.tasks)
			require.Equal(t, tc.want == connect.CodePermissionDenied, marked, "a refusal is marked for the audit log")
			if tc.want == 0 {
				require.NoError(t, err)
				return
			}
			require.Equal(t, tc.want, connect.CodeOf(err), err)
			require.ErrorContains(t, err, "keeps out of MCP")
		})
	}
}

func TestMCPProjectLimitStatementCheck(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	in := newMCPProjectLimitFixture(ctx, t)
	service := &SQLService{store: in.store}
	mcpCtx := func(setting *storepb.MCPSetting) context.Context {
		ctx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
		return withMCPSettings(ctx, setting)
	}
	limited := mcpCtx(store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"allowed"}, true))
	// msdb on "shared" is left unsynced.
	_, err := in.store.UpsertDBSchema(ctx, "shared", "orders", &omnimetadata.DatabaseSchemaMetadata{Name: "orders", Schemas: []*omnimetadata.SchemaMetadata{
		{
			Name:              "public",
			Tables:            []*omnimetadata.TableMetadata{{Name: "t"}, {Name: "applicable_roles"}, {Name: "pg_toast_1262"}},
			Views:             []*omnimetadata.ViewMetadata{{Name: "active_queries"}},
			MaterializedViews: []*omnimetadata.MaterializedViewMetadata{{Name: "mv"}},
		},
		{
			Name:   "",
			Tables: []*omnimetadata.TableMetadata{{Name: "t", Columns: []*omnimetadata.ColumnMetadata{{Name: "id", Type: "int"}}}},
			Views: []*omnimetadata.ViewMetadata{
				{Name: "v"},
				{Name: "unreadable_view", Definition: "not a query"},
				{Name: "view_over_an_excluded_database", Definition: "SELECT id FROM payroll.t"},
			},
		},
	}}, nil, time.Now())
	require.NoError(t, err)
	allProjects := mcpCtx(&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE})
	console := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{})

	reads := func(database string) omnianalysis.ColumnSet {
		return omnianalysis.ColumnSet{{Database: database, Table: "t"}: true}
	}
	instance := func(id string) *store.InstanceMessage {
		return &store.InstanceMessage{ResourceID: id, Workspace: "default", Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL, MysqlLowerCaseTableNames: 1}}
	}
	const (
		ok          = ""
		excluded    = "reads a database in a project"
		link        = "linked server"
		cannotPlace = "cannot tell which databases"
	)
	cases := []struct {
		name     string
		ctx      context.Context
		instance string
		spans    []*omnianalysis.ResolvedSpan
		want     string
	}{
		{"a read of an allowed database", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("orders")}}, ok},
		{"a read of a table with no database on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("")}}, cannotPlace},
		{"a read of a table with no database on an instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("")}}, ok},
		{"a read of a table with no database behind a view on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("orders"), TablesBehindViews: reads("")}}, cannotPlace},
		{"a read of an excluded database", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("payroll")}}, excluded},
		{"a database name typed in another case", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("PAYROLL")}}, excluded},
		{"an allowed database name typed in another case", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("ORDERS")}}, ok},
		{"a read that reports no table on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select}}, cannotPlace},
		{"a read that reports no table on an instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select}}, ok},
		{"an explain that reports no table on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain}}, cannotPlace},
		{"a plain explain on a shared MySQL instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: reads("orders")}}, cannotPlace},
		{"a plain explain on a MySQL instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: reads("orders")}}, ok},
		{"a view over an excluded database", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("orders"), TablesBehindViews: reads("payroll")}}, excluded},
		{"a statement after USE of an excluded database", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, Database: "payroll"}}, excluded},
		{"an excluded database on an explain", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: reads("payroll")}}, excluded},
		{"a database link", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Instance: "remote", Database: "orders", Table: "t"}: true}}}, link},
		{"a linked server", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Server: "remote", Database: "orders", Table: "t"}: true}}}, link},
		{"a catalog read on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.SelectInfoSchema}}, cannotPlace},
		{"a catalog read on an instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.SelectInfoSchema}}, ok},
		{"a write on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.DML, SourceColumns: reads("orders")}}, cannotPlace},
		{"a write on an instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.DDL}}, ok},
		{"an untracked database on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("ghost")}}, cannotPlace},
		{"an untracked database on an instance that is not shared", limited, "solo",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("ghost")}}, ok},
		{"a deleted excluded database counts", limited, "stale",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("payroll")}}, cannotPlace},
		{"no span analysis on a shared instance", limited, "shared", nil, cannotPlace},
		{"no span analysis on an instance that is not shared", limited, "solo", nil, ok},
		{"a document span on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, Document: struct{}{}}}, cannotPlace},
		{"a span error on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, NotFoundError: &omnianalysis.ResourceNotFoundError{}}}, cannotPlace},
		{"a lookup error on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, LookupError: errors.New("lookup failed")}}, cannotPlace},
		{"unresolved columns on a shared instance", limited, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, UnresolvedColumnsError: &omnianalysis.UnresolvedColumnsError{}}}, cannotPlace},
		{"all projects checks nothing", allProjects, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("payroll")}}, ok},
		{"a console request checks nothing", console, "shared",
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("payroll")}}, ok},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := service.refuseStatementOutsideMCPProjects(tc.ctx, instance(tc.instance), nil, query.SpanAccesses(tc.spans))
			if tc.want == ok {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		})
	}

	t.Run("the way out names get_schema only where the policy allows it", func(t *testing.T) {
		t.Parallel()
		without := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, []string{"allowed"}, true)
		without.Customized = &storepb.MCPSetting_Customized{AllowedRows: mcpRowsWithout(mcpRowReadSchemas)}
		for setting, named := range map[*storepb.MCPSetting]bool{
			store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"allowed"}, true): true,
			without: false,
		} {
			err := service.refuseStatementOutsideMCPProjects(mcpCtx(setting), instance("shared"), nil, query.SpanAccesses([]*omnianalysis.ResolvedSpan{{Type: omnianalysis.SelectInfoSchema}}))
			require.ErrorContains(t, err, "Read a table with a plain SELECT")
			require.Equal(t, named, strings.Contains(err.Error(), "get_schema"), err)
		}
	})

	t.Run("a linked server for a connection held to some projects", func(t *testing.T) {
		t.Parallel()
		held := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Projects: []string{"allowed"}}})
		held = withMCPSettings(held, store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, nil, false))
		err := service.refuseStatementOutsideMCPProjects(held, instance("solo"), nil,
			query.SpanAccesses([]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Server: "remote", Database: "orders", Table: "t"}: true}}}))
		require.ErrorContains(t, err, "this connection is limited to selected projects. To allow it, connect again and leave all available projects on")
	})

	t.Run("a missing or outdated synced schema on a shared instance", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, NotFoundError: &omnianalysis.ResourceNotFoundError{}}}
		unsynced := &store.DatabaseMessage{InstanceID: "shared", DatabaseName: "msdb", ProjectID: "allowed", Metadata: &storepb.DatabaseMetadata{}}
		err := service.refuseStatementOutsideMCPProjects(limited, instance("shared"), unsynced, query.SpanAccesses(spans))
		require.ErrorContains(t, err, `has not finished the first sync of database "msdb"`)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		synced := &store.DatabaseMessage{InstanceID: "shared", DatabaseName: "orders", ProjectID: "allowed", Metadata: &storepb.DatabaseMetadata{}}
		require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(limited, instance("shared"), synced, query.SpanAccesses(spans)),
			`not in Bytebase's synced schema of database "orders"`)
		otherDatabase := []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, NotFoundError: &omnianalysis.ResourceNotFoundError{Database: new("ghost")}}}
		require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(limited, instance("shared"), synced, query.SpanAccesses(otherDatabase)), cannotPlace)
		// PostgreSQL reports a table it did not find as no table at all.
		noTable := []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select}}
		err = service.refuseStatementOutsideMCPProjects(limited, instance("shared"), synced, query.SpanAccesses(noTable))
		require.ErrorContains(t, err, cannotPlace)
		require.ErrorContains(t, err, `If it reads a new table, sync database "orders" and try again.`)
		// A session that may not sync is sent to the console.
		without := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, []string{"allowed"}, true)
		without.Customized = &storepb.MCPSetting_Customized{AllowedRows: mcpRowsWithout(mcpRowDatabases)}
		for _, missing := range [][]*omnianalysis.ResolvedSpan{noTable, spans} {
			require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(mcpCtx(without), instance("shared"), synced, query.SpanAccesses(missing)),
				`in the Bytebase console and try again`)
		}
		for status, want := range map[storepb.SyncStatus]string{
			storepb.SyncStatus_SYNC_STATUS_UNSPECIFIED: "If it still fails, sync the database in the Bytebase console and try again.",
			storepb.SyncStatus_SYNC_STATUS_FAILED:      "Fix it, sync the database in the Bytebase console, and try again.",
		} {
			never := &store.DatabaseMessage{InstanceID: "shared", DatabaseName: "msdb", ProjectID: "allowed", Metadata: &storepb.DatabaseMetadata{SyncStatus: status}}
			require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(mcpCtx(without), instance("shared"), never, query.SpanAccesses(spans)), want)
			require.NotContains(t, service.refuseStatementOutsideMCPProjects(limited, instance("shared"), never, query.SpanAccesses(spans)).Error(), "console")

			// Without a project limit, resolving the statement reports it.
			unsyncedIn := func(ctx context.Context) error {
				none := func(context.Context, *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) { return nil, nil }
				_, err := query.BuildSpans(ctx, in.store, none, &store.InstanceMessage{ResourceID: "shared", Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES}}, never, []omnianalysis.QuerySpanStatement{{Text: "SELECT * FROM t"}}, "")
				return err
			}
			require.ErrorContains(t, unsyncedIn(mcpCtx(without)), want)
			require.ErrorContains(t, unsyncedIn(mcpCtx(&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY})), want)
			for _, may := range []context.Context{allProjects, console} {
				require.ErrorContains(t, unsyncedIn(may), "sync the database")
				require.NotContains(t, unsyncedIn(may).Error(), "console")
			}
		}
		// A sync would not let these through.
		write := []*omnianalysis.ResolvedSpan{{Type: omnianalysis.DML, SourceColumns: reads("msdb")}}
		require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(limited, instance("shared"), unsynced, query.SpanAccesses(write)), cannotPlace)
		require.ErrorContains(t, service.refuseStatementOutsideMCPProjects(limited, instance("shared"), unsynced, nil), cannotPlace)
	})

	t.Run("a read the analysis cannot follow on a shared instance", func(t *testing.T) {
		t.Parallel()
		orders, err := in.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: "default", InstanceID: new("shared"), DatabaseName: new("orders")})
		require.NoError(t, err)
		for _, tc := range []struct{ statement, want string }{
			{"SELECT * FROM t", ok},
			{"SELECT * FROM t WHERE no_such_column = 1", ok},
			{"SELECT * FROM created_after_the_sync", `not in Bytebase's synced schema of database "orders"`},
			{"SELECT * FROM unreadable_view", cannotPlace},
			{"SELECT * FROM view_over_an_excluded_database", excluded},
			{"SELECT * FROM ghost.t", cannotPlace},
			{"SELECT * FROM t; SELECT * FROM unreadable_view", cannotPlace},
		} {
			accesses, err := service.queryEnv().ScriptAccesses(limited, instance("shared"), orders, tc.statement, "")
			require.NoError(t, err, tc.statement)
			err = service.refuseStatementOutsideMCPProjects(limited, instance("shared"), orders, accesses)
			if tc.want == ok {
				require.NoError(t, err, tc.statement)
				continue
			}
			require.ErrorContains(t, err, tc.want, tc.statement)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), tc.statement)
		}
	})

	catalog := func(objects ...omnianalysis.ColumnResource) []*omnianalysis.ResolvedSpan {
		set := omnianalysis.ColumnSet{}
		for _, object := range objects {
			set[object] = true
		}
		return []*omnianalysis.ResolvedSpan{{Type: omnianalysis.SelectInfoSchema, SourceColumns: set}}
	}
	catalogCases := []struct {
		name   string
		engine storepb.Engine
		spans  []*omnianalysis.ResolvedSpan
		want   string
	}{
		{"PostgreSQL information_schema", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "information_schema", Table: "tables"}), ok},
		{"PostgreSQL per-database catalog", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_class"}), ok},
		{"PostgreSQL per-table statistics", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_stat_user_tables"}), ok},
		{"PostgreSQL shared catalog named without a schema", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Table: "pg_database"}), cannotPlace},
		{"PostgreSQL view over a shared catalog", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_roles"}), cannotPlace},
		{"PostgreSQL server activity", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_stat_activity"}), cannotPlace},
		{"PostgreSQL locks", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Table: "pg_locks"}), cannotPlace},
		{"PostgreSQL one server-wide object among per-database ones", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_class"}, omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_stat_database"}), cannotPlace},
		{"PostgreSQL SHOW reads no object", storepb.Engine_POSTGRES, catalog(), cannotPlace},
		{"SQL Server catalog view", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "sys", Table: "tables"}), ok},
		{"SQL Server INFORMATION_SCHEMA", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "INFORMATION_SCHEMA", Table: "TABLES"}), ok},
		{"SQL Server list of databases", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "sys", Table: "databases"}), cannotPlace},
		{"SQL Server dynamic management view", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "sys", Table: "dm_exec_sessions"}), cannotPlace},
		{"SQL Server server catalog", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "sys", Table: "server_principals"}), cannotPlace},
		{"SQL Server compatibility view", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "SYS", Table: "SYSPROCESSES"}), cannotPlace},
		{"SQL Server system database, though tracked in an allowed project", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "msdb", Schema: "dbo", Table: "backupset"}), cannotPlace},
		{"SQL Server catalog of an excluded database", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "payroll", Schema: "sys", Table: "tables"}), excluded},
		{"SQL Server catalog of an untracked database", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "ghost", Schema: "sys", Table: "tables"}), cannotPlace},
		{"SQL Server DBCC report reads no object", storepb.Engine_MSSQL, catalog(), cannotPlace},
		{"MySQL information_schema", storepb.Engine_MYSQL,
			catalog(omnianalysis.ColumnResource{Database: "information_schema", Table: "tables"}), cannotPlace},
		{"PostgreSQL replication slots", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_replication_slots"}), cannotPlace},
		{"PostgreSQL statement statistics in an extension's schema", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "pg_stat_statements"}: true}}}, cannotPlace},
		{"PostgreSQL buffer cache in an extension's schema", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "pg_buffercache"}: true}}}, cannotPlace},
		{"PostgreSQL plain explain", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "t"}: true}}}, ok},
		{"SQL Server plain explain", storepb.Engine_MSSQL,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "dbo", Table: "t"}: true}}}, ok},
		{"MariaDB plain explain", storepb.Engine_MARIADB,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "t"}: true}}}, cannotPlace},
		{"OceanBase plain explain", storepb.Engine_OCEANBASE,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "t"}: true}}}, cannotPlace},
		{"PostgreSQL view", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "active_queries"}: true}}}, cannotPlace},
		{"PostgreSQL materialized view", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "mv"}: true}}}, cannotPlace},
		{"PostgreSQL view named without its schema", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "active_queries"}: true}}}, cannotPlace},
		{"PostgreSQL plain explain of a view", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "active_queries"}: true}}}, cannotPlace},
		{"PostgreSQL read of a database never synced", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "msdb", Schema: "public", Table: "t"}: true}}}, cannotPlace},
		{"SQL Server view, whose system tables the analysis drops", storepb.Engine_MSSQL,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "active_queries"}: true}}}, cannotPlace},
		{"SQL Server read of a user table", storepb.Engine_MSSQL,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "t"}: true}}}, ok},
		{"Oracle view, whose system schemas the analysis drops", storepb.Engine_ORACLE,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "v"}: true}}}, cannotPlace},
		{"Oracle materialized view", storepb.Engine_ORACLE,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "mv"}: true}}}, cannotPlace},
		{"Oracle read of a user table", storepb.Engine_ORACLE,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "t"}: true}}}, ok},
		{"BigQuery catalog behind a view", storepb.Engine_BIGQUERY,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "v"}: true},
				TablesBehindViews: omnianalysis.ColumnSet{{Database: "orders", Schema: "INFORMATION_SCHEMA", Table: "SCHEMATA"}: true}}}, cannotPlace},
		{"BigQuery view over a user table", storepb.Engine_BIGQUERY,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "v"}: true},
				TablesBehindViews: omnianalysis.ColumnSet{{Database: "orders", Table: "t"}: true}}}, ok},
		{"Spanner system tables behind a view", storepb.Engine_SPANNER,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "v"}: true},
				TablesBehindViews: omnianalysis.ColumnSet{{Database: "orders", Schema: "spanner_sys", Table: "query_stats_top_hour"}: true}}}, cannotPlace},
		{"TiDB plain explain, whose system tables the analysis drops", storepb.Engine_TIDB,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "t"}: true}}}, cannotPlace},
		{"MySQL view, whose tables the analysis reports", storepb.Engine_MYSQL,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Table: "v"}: true}}}, ok},
		{"PostgreSQL role views", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "information_schema", Table: "enabled_roles"}), cannotPlace},
		{"PostgreSQL applicable roles", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "information_schema", Table: "applicable_roles"}), cannotPlace},
		{"PostgreSQL administrable role authorizations", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "information_schema", Table: "administrable_role_authorizations"}), cannotPlace},
		{"PostgreSQL user table named like a role view", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "applicable_roles"}: true}}}, ok},
		{"PostgreSQL TOAST table", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_toast", Table: "pg_toast_1262"}), cannotPlace},
		{"Oracle plain explain", storepb.Engine_ORACLE,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "orders", Table: "t"}: true}}}, cannotPlace},
		{"PostgreSQL user table named like a shared catalog", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "reporting", Table: "pg_roles"}: true}}}, ok},
		{"PostgreSQL user table named like the lock view", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "pg_locks"}: true}}}, ok},
		{"Redshift plain explain the analysis reports no table for", storepb.Engine_REDSHIFT,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Explain}}, cannotPlace},
		{"PostgreSQL statement statistics the analysis drops", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, Results: []omnianalysis.QuerySpanResult{{Name: "query"}}}}, cannotPlace},
		{"PostgreSQL extension schema", storepb.Engine_POSTGRES,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "cron", Table: "job_run_details"}), cannotPlace},
		{"SQL Server database files", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "sys", Table: "master_files"}), cannotPlace},
		{"SQL Server role schema", storepb.Engine_MSSQL,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "db_owner", Table: "v"}), cannotPlace},
		{"PostgreSQL EXPLAIN ANALYZE of server activity", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, ExplainAnalyze: true, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "pg_catalog", Table: "pg_stat_activity"}: true}}}, cannotPlace},
		{"PostgreSQL EXPLAIN ANALYZE of an extension schema", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, ExplainAnalyze: true, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "cron", Table: "job"}: true}}}, cannotPlace},
		{"PostgreSQL EXPLAIN ANALYZE of a per-database catalog", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, ExplainAnalyze: true, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "pg_catalog", Table: "pg_class"}: true}}}, ok},
		{"PostgreSQL read of a user table", storepb.Engine_POSTGRES,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "public", Table: "t"}: true}}}, ok},
		{"SQL Server read of a table in a role schema", storepb.Engine_MSSQL,
			[]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{{Database: "orders", Schema: "db_owner", Table: "v"}: true}}}, cannotPlace},
		{"Redshift catalog", storepb.Engine_REDSHIFT,
			catalog(omnianalysis.ColumnResource{Database: "orders", Schema: "pg_catalog", Table: "pg_class"}), cannotPlace},
	}
	for _, tc := range catalogCases {
		t.Run("catalog read: "+tc.name, func(t *testing.T) {
			t.Parallel()
			shared := &store.InstanceMessage{ResourceID: "shared", Workspace: "default", Metadata: &storepb.Instance{Engine: tc.engine}}
			err := service.refuseStatementOutsideMCPProjects(limited, shared, nil, query.SpanAccesses(tc.spans))
			if tc.want == ok {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		})
	}

	// On an engine whose analysis reports what a view reads, a read of an
	// allowed table reads no metadata: the request database comes from the
	// handler, so a canceled context, which fails any query, does not refuse it.
	t.Run("MySQL read of an allowed table reads no metadata", func(t *testing.T) {
		t.Parallel()
		orders, err := in.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: "default", InstanceID: new("shared"), DatabaseName: new("orders")})
		require.NoError(t, err)
		canceled, cancel := context.WithCancel(limited)
		cancel()
		err = service.refuseStatementOutsideMCPProjects(canceled, instance("shared"), orders,
			query.SpanAccesses([]*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, SourceColumns: reads("orders")}}))
		require.NoError(t, err)
	})
}

// A script-scoped engine and a statement that does not split answer a refusal
// with no result, so Query returns the refusal as its RPC error.
func TestMCPProjectLimitRefusalWithoutAResult(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	in := newMCPProjectLimitFixture(ctx, t)
	service := &SQLService{store: in.store}
	limited := withMCPSettings(context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}}),
		store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, []string{"allowed"}, true))
	orders, err := in.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: "default", InstanceID: new("shared"), DatabaseName: new("orders")})
	require.NoError(t, err)
	for _, name := range []string{"orders", "payroll"} {
		_, err := in.store.UpsertDBSchema(ctx, "shared", name, &omnimetadata.DatabaseSchemaMetadata{Name: name, Schemas: []*omnimetadata.SchemaMetadata{{
			Name: "dbo", Tables: []*omnimetadata.TableMetadata{{Name: "t", Columns: []*omnimetadata.ColumnMetadata{{Name: "id", Type: "int"}}}},
		}}}, nil, time.Now())
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
	}{
		{storepb.Engine_MSSQL, "SELECT * FROM payroll.dbo.t"},
		{storepb.Engine_REDIS, "GET key"},
	} {
		t.Run(tc.engine.String(), func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{ResourceID: "shared", Workspace: "default", Metadata: &storepb.Instance{Engine: tc.engine}}
			results, _, err := service.queryEnv().Run(limited, &store.UserMessage{}, instance, orders, nil, tc.statement, db.QueryContext{},
				service.accessCheckWithGrant(&store.UserMessage{}, instance, orders, db.QueryContext{}, nil, false))
			require.Empty(t, results)
			err = queryConnectError(err)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), err)
			require.ErrorContains(t, err, "MCP may reach")
		})
	}
	require.Equal(t, connect.CodeInternal, connect.CodeOf(queryConnectError(errors.New("driver failed"))))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(queryConnectError(connect.NewError(connect.CodeNotFound, "missing"))))
}

func changePlan(targets ...string) *v1pb.Plan {
	return &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{Id: "1", Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
		ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{Targets: targets},
	}}}}
}

func withName(plan *v1pb.Plan, name string) *v1pb.Plan {
	plan.Name = name
	return plan
}

// storedPlan returns the name of the fixture's plan for target.
func storedPlan(t *testing.T, in *mcpProjectLimitInterceptor, target string) string {
	t.Helper()
	plans, err := in.store.ListPlans(context.Background(), &store.FindPlanMessage{Workspace: "default", ProjectID: "allowed"})
	require.NoError(t, err)
	for _, plan := range plans {
		if plan.Name == target {
			return common.FormatPlan(plan.ProjectID, plan.UID)
		}
	}
	t.Fatalf("no plan for %s", target)
	return ""
}

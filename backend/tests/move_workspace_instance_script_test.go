package tests

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/server"
	"github.com/bytebase/bytebase/scripts/move-workspace-instances-to-project/instancemove"
)

// TestMoveWorkspaceInstanceScriptEndToEnd runs the offline instance move
// across a server stop/restart cycle and verifies the migrated project
// instance, history records, authorization rules, and post-move rollouts/lifecycle.
func TestMoveWorkspaceInstanceScriptEndToEnd(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	pgURL := ctl.profile.PgURL
	projectName := ctl.project.Name
	projectID, err := common.GetProjectID(projectName)
	a.NoError(err)
	_, err = ctl.projectServiceClient.UpdateProject(ctx, connect.NewRequest(&v1pb.UpdateProjectRequest{
		Project: &v1pb.Project{
			Name:                        projectName,
			AllowSelfApproval:           true,
			AllowLastPlanEditorApproval: true,
			AllowJustInTimeAccess:       true,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{
			"allow_self_approval",
			"allow_last_plan_editor_approval",
			"allow_just_in_time_access",
		}},
	}))
	a.NoError(err)

	pg := sharedPgTarget(t)
	appDB := uniqueDB("move_script_app")
	unassignedDB := uniqueDB("move_script_unassigned")
	postMoveDB := uniqueDB("move_script_discovered")
	createPgDatabase(t, pg, appDB)
	createPgDatabase(t, pg, unassignedDB)

	const instanceID = "move-script-pg"
	oldInstanceName := common.FormatInstance(instanceID)
	newInstanceName := common.FormatProjectInstance(projectID, instanceID)
	oldAppDBName := common.FormatDatabase(instanceID, appDB)
	newAppDBName := common.FormatProjectDatabase(projectID, instanceID, appDB)
	newUnassignedDBName := common.FormatProjectDatabase(projectID, instanceID, unassignedDB)
	newPostMoveDBName := common.FormatProjectDatabase(projectID, instanceID, postMoveDB)

	// Leave unassignedDB in the default project so the script exercises default-project reassignment.
	instance := createProjectInstanceTestInstance(ctx, t, ctl, nil, instanceID, "Move Script PG", pg, appDB, unassignedDB)
	a.Equal(oldInstanceName, instance.Name)

	_, err = ctl.instanceServiceClient.SyncInstance(ctx, connect.NewRequest(&v1pb.SyncInstanceRequest{Name: oldInstanceName}))
	a.NoError(err)

	_, err = ctl.databaseServiceClient.UpdateDatabase(ctx, connect.NewRequest(&v1pb.UpdateDatabaseRequest{
		Database: &v1pb.Database{
			Name:    oldAppDBName,
			Project: projectName,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"project"}},
	}))
	a.NoError(err)
	_, err = ctl.databaseServiceClient.SyncDatabase(ctx, connect.NewRequest(&v1pb.SyncDatabaseRequest{Name: oldAppDBName}))
	a.NoError(err)

	// bbdataarchive is required by PostgreSQL DML prior backup; secrets is excluded from
	// the IAM table condition so only the active AccessGrant can authorize reads on it.
	ddlSheet, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: projectName,
		Sheet: &v1pb.Sheet{Content: []byte(
			"CREATE SCHEMA bbdataarchive;\n" +
				"CREATE TABLE items (id INT PRIMARY KEY, val TEXT);\n" +
				"INSERT INTO items VALUES (1, 'before');\n" +
				"CREATE TABLE secrets (id INT PRIMARY KEY, code TEXT);\n" +
				"INSERT INTO secrets VALUES (1, 's1');",
		)},
	}))
	a.NoError(err)
	appDatabase, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: oldAppDBName}))
	a.NoError(err)
	_, err = ctl.changeDatabaseAndReturnRollout(ctx, ctl.project, appDatabase.Msg, ddlSheet.Msg)
	a.NoError(err)
	_, err = ctl.databaseServiceClient.SyncDatabase(ctx, connect.NewRequest(&v1pb.SyncDatabaseRequest{Name: oldAppDBName}))
	a.NoError(err)

	dmlSheet, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: projectName,
		Sheet:  &v1pb.Sheet{Content: []byte("UPDATE items SET val = 'after' WHERE id = 1;")},
	}))
	a.NoError(err)
	specID := uuid.NewString()
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: projectName,
		Plan: &v1pb.Plan{
			Title: "Prior backup update",
			Specs: []*v1pb.Plan_Spec{{
				Id: specID,
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
						Targets:           []string{oldAppDBName},
						Sheet:             dmlSheet.Msg.Name,
						EnablePriorBackup: false,
					},
				},
			}},
		},
	}))
	a.NoError(err)
	dmlPlanName := planResp.Msg.Name

	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: projectName,
		Issue: &v1pb.Issue{
			Type:  v1pb.Issue_DATABASE_CHANGE,
			Title: "Update items with backup",
			Plan:  dmlPlanName,
		},
	}))
	a.NoError(err)
	dmlIssueName := issueResp.Msg.Name

	// A spec update on a plan that has an issue records a PlanUpdate comment.
	_, err = ctl.planServiceClient.UpdatePlan(ctx, connect.NewRequest(&v1pb.UpdatePlanRequest{
		Plan: &v1pb.Plan{
			Name: dmlPlanName,
			Specs: []*v1pb.Plan_Spec{{
				Id: specID,
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
						Targets:           []string{oldAppDBName},
						Sheet:             dmlSheet.Msg.Name,
						EnablePriorBackup: true,
					},
				},
			}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}},
	}))
	a.NoError(err)

	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{Parent: dmlPlanName}))
	a.NoError(err)
	dmlRolloutName := rolloutResp.Msg.Name
	a.NoError(ctl.waitRollout(ctx, dmlIssueName, dmlRolloutName))

	revSheet, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: projectName,
		Sheet:  &v1pb.Sheet{Content: []byte("SELECT 1;")},
	}))
	a.NoError(err)
	_, err = ctl.revisionServiceClient.BatchCreateRevisions(ctx, connect.NewRequest(&v1pb.BatchCreateRevisionsRequest{
		Parent: oldAppDBName,
		Requests: []*v1pb.CreateRevisionRequest{{
			Parent: oldAppDBName,
			Revision: &v1pb.Revision{
				Version: "20260501",
				Sheet:   revSheet.Msg.Name,
				Type:    v1pb.Revision_VERSIONED,
			},
		}},
	}))
	a.NoError(err)

	savedQueryResp, err := ctl.savedQueryServiceClient.CreateSavedQuery(ctx, connect.NewRequest(&v1pb.CreateSavedQueryRequest{
		Parent: projectName,
		SavedQuery: &v1pb.SavedQuery{
			Title:    "Items lookup",
			Database: oldAppDBName,
			Content:  []byte("SELECT id, val FROM items;"),
		},
	}))
	a.NoError(err)
	savedQueryName := savedQueryResp.Msg.Name

	_, err = ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{
		Name:      oldAppDBName,
		Statement: "SELECT id, val FROM items;",
		Limit:     10,
	}))
	a.NoError(err)

	const readerEmail = "reader@example.com"
	_, err = ctl.userServiceClient.CreateUser(ctx, connect.NewRequest(&v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    readerEmail,
			Password: "Password123!",
			Title:    "Reader",
		},
	}))
	a.NoError(err)
	wsResp, err := ctl.workspaceServiceClient.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: "workspaces/-"}))
	a.NoError(err)
	_, err = ctl.addMemberToWorkspaceIAM(ctx, wsResp.Msg.Name, "user:"+readerEmail, "roles/workspaceMember")
	a.NoError(err)

	projIAM, err := ctl.projectServiceClient.GetIamPolicy(ctx, connect.NewRequest(&v1pb.GetIamPolicyRequest{Resource: projectName}))
	a.NoError(err)
	projIAM.Msg.Bindings = append(projIAM.Msg.Bindings, &v1pb.Binding{
		Role:    "roles/sqlEditorReadUser",
		Members: []string{"user:" + readerEmail},
		Condition: &expr.Expr{
			Expression: fmt.Sprintf(`resource.database == %q && resource.table_name in ["items"]`, oldAppDBName),
		},
	})
	_, err = ctl.projectServiceClient.SetIamPolicy(ctx, connect.NewRequest(&v1pb.SetIamPolicyRequest{
		Resource: projectName,
		Etag:     projIAM.Msg.Etag,
		Policy:   projIAM.Msg,
	}))
	a.NoError(err)

	readerClient := func(ctx context.Context, c *controller) *controller {
		readerCtl := &controller{
			server:   c.server,
			profile:  c.profile,
			client:   c.client,
			rootURL:  c.rootURL,
			apiURL:   c.apiURL,
			v1APIURL: c.v1APIURL,
		}
		readerCtl.newClients()
		login, err := readerCtl.authServiceClient.Login(ctx, connect.NewRequest(&v1pb.LoginRequest{
			Email:    readerEmail,
			Password: "Password123!",
		}))
		a.NoError(err)
		readerCtl.authInterceptor.token = login.Msg.Token
		return readerCtl
	}

	// A grant belongs to the caller that requested it, so the reader requests it.
	grantResp, err := readerClient(ctx, ctl).accessGrantServiceClient.CreateAccessGrant(ctx, connect.NewRequest(&v1pb.CreateAccessGrantRequest{
		Parent: projectName,
		AccessGrant: &v1pb.AccessGrant{
			Targets: []string{oldAppDBName},
			Query:   "SELECT count(*) FROM secrets",
			Reason:  "verify count across scope migration",
			// ActivateAccessGrant leaves a TTL grant without an expire_time, and so inactive.
			Expiration: &v1pb.AccessGrant_ExpireTime{ExpireTime: timestamppb.New(time.Now().Add(2 * time.Hour))},
		},
	}))
	a.NoError(err)
	_, err = ctl.accessGrantServiceClient.ActivateAccessGrant(ctx, connect.NewRequest(&v1pb.ActivateAccessGrantRequest{
		Name: grantResp.Msg.Name,
	}))
	a.NoError(err)

	// The reader's only paths to the database are the conditional IAM binding
	// (items) and the access grant (one statement on secrets), so the same
	// checks after the move pass only if the script rewrote both.
	assertReaderAccess := func(ctx context.Context, c *controller, databaseName string) {
		readerCtl := readerClient(ctx, c)

		// Query reports an IAM refusal inside the result, not as an RPC error.
		query := func(statement string) *v1pb.QueryResponse {
			resp, err := readerCtl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{
				Name:      databaseName,
				Statement: statement,
				Limit:     10,
			}))
			a.NoError(err, databaseName)
			a.Len(resp.Msg.Results, 1, databaseName)
			return resp.Msg
		}

		viaIAM := query("SELECT id, val FROM items;")
		a.Empty(viaIAM.Results[0].Error, databaseName)
		a.Empty(viaIAM.AppliedAccessGrant, databaseName)

		denied := query("SELECT id FROM secrets;")
		a.NotNil(denied.Results[0].GetPermissionDenied(), databaseName)

		viaGrant := query("SELECT count(*) FROM secrets")
		a.Empty(viaGrant.Results[0].Error, databaseName)
		a.Equal(grantResp.Msg.Name, viaGrant.AppliedAccessGrant, databaseName)
	}
	assertReaderAccess(ctx, ctl, oldAppDBName)

	a.NoError(ctl.Close(ctx))
	ctl.server = nil

	runMove := func(apply bool) {
		db, openErr := sql.Open("pgx", pgURL)
		a.NoError(openErr)
		defer db.Close()
		_, runErr := instancemove.Run(ctx, db, instancemove.Options{
			Moves: []instancemove.Move{{InstanceID: instanceID, ProjectID: projectID}},
			Apply: apply,
		})
		a.NoError(runErr)
	}

	// The move refuses the unreleased schema this server runs on, so it runs
	// against a version label it admits; the server restarts on its own label.
	withPinnedSchemaVersion := func(fn func()) {
		conn, connErr := pgx.Connect(ctx, pgURL)
		a.NoError(connErr)
		defer func() { _ = conn.Close(ctx) }()

		var originalVersion string
		a.NoError(conn.QueryRow(ctx, `SELECT version FROM instance_change_history ORDER BY id DESC LIMIT 1`).Scan(&originalVersion))
		_, execErr := conn.Exec(ctx, `UPDATE instance_change_history SET version = '3.24.2' WHERE id = (SELECT id FROM instance_change_history ORDER BY id DESC LIMIT 1)`)
		a.NoError(execErr)
		defer func() {
			_, restoreErr := conn.Exec(ctx, `UPDATE instance_change_history SET version = $1 WHERE id = (SELECT id FROM instance_change_history ORDER BY id DESC LIMIT 1)`, originalVersion)
			a.NoError(restoreErr)
		}()
		fn()
	}

	withPinnedSchemaVersion(func() {
		runMove(false)
		runMove(true)
	})

	restartedPort := getTestPort()
	restartedProfile := getTestProfileWithExternalPg(restartedPort, pgURL)
	restartedSrv, err := server.NewServer(ctx, restartedProfile)
	a.NoError(err)
	ctl2 := &controller{
		server:  restartedSrv,
		profile: restartedProfile,
	}
	t.Cleanup(func() { _ = ctl2.Close(ctx) })
	ctx2, err := ctl2.start(ctx, restartedPort)
	a.NoError(err)

	_, err = ctl2.instanceServiceClient.GetInstance(ctx2, connect.NewRequest(&v1pb.GetInstanceRequest{Name: oldInstanceName}))
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))

	movedInstance, err := ctl2.instanceServiceClient.GetInstance(ctx2, connect.NewRequest(&v1pb.GetInstanceRequest{Name: newInstanceName}))
	a.NoError(err)
	a.Equal(newInstanceName, movedInstance.Msg.Name)

	wsInstances, err := ctl2.instanceServiceClient.ListInstances(ctx2, connect.NewRequest(&v1pb.ListInstancesRequest{PageSize: 100}))
	a.NoError(err)
	a.NotContains(projectInstanceTestInstanceNames(wsInstances.Msg.Instances), oldInstanceName)
	a.NotContains(projectInstanceTestInstanceNames(wsInstances.Msg.Instances), newInstanceName)

	projInstances, err := ctl2.instanceServiceClient.ListInstances(ctx2, connect.NewRequest(&v1pb.ListInstancesRequest{
		Parent:   &projectName,
		PageSize: 100,
	}))
	a.NoError(err)
	a.Contains(projectInstanceTestInstanceNames(projInstances.Msg.Instances), newInstanceName)

	for _, dbName := range []string{newAppDBName, newUnassignedDBName} {
		gotDB, dbErr := ctl2.databaseServiceClient.GetDatabase(ctx2, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: dbName}))
		a.NoError(dbErr, dbName)
		a.Equal(projectName, gotDB.Msg.Project)
	}

	createPgDatabase(t, pg, postMoveDB)
	_, err = ctl2.instanceServiceClient.UpdateInstance(ctx2, connect.NewRequest(&v1pb.UpdateInstanceRequest{
		Instance: &v1pb.Instance{
			Name:          newInstanceName,
			SyncDatabases: &v1pb.SyncDatabases{Databases: []string{appDB, unassignedDB, postMoveDB}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"sync_databases"}},
	}))
	a.NoError(err)
	_, err = ctl2.instanceServiceClient.SyncInstance(ctx2, connect.NewRequest(&v1pb.SyncInstanceRequest{Name: newInstanceName}))
	a.NoError(err)
	discovered, err := ctl2.databaseServiceClient.GetDatabase(ctx2, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: newPostMoveDBName}))
	a.NoError(err)
	a.Equal(projectName, discovered.Msg.Project, "newly synced database on moved project instance must land in the owning project")

	gotPlan, err := ctl2.planServiceClient.GetPlan(ctx2, connect.NewRequest(&v1pb.GetPlanRequest{Name: dmlPlanName}))
	a.NoError(err)
	a.Equal([]string{newAppDBName}, gotPlan.Msg.Specs[0].GetChangeDatabaseConfig().GetTargets())

	commentsResp, err := ctl2.issueServiceClient.ListIssueComments(ctx2, connect.NewRequest(&v1pb.ListIssueCommentsRequest{Parent: dmlIssueName}))
	a.NoError(err)
	var sawPlanUpdate bool
	for _, c := range commentsResp.Msg.IssueComments {
		if pu := c.GetPlanUpdate(); pu != nil {
			sawPlanUpdate = true
			a.Equal([]string{newAppDBName}, pu.GetFromSpecs()[0].GetChangeDatabaseConfig().GetTargets())
			a.Equal([]string{newAppDBName}, pu.GetToSpecs()[0].GetChangeDatabaseConfig().GetTargets())
		}
	}
	a.True(sawPlanUpdate)

	gotRollout, err := ctl2.rolloutServiceClient.GetRollout(ctx2, connect.NewRequest(&v1pb.GetRolloutRequest{Name: dmlRolloutName}))
	a.NoError(err)
	task := gotRollout.Msg.Stages[0].Tasks[0]
	a.Equal(newAppDBName, task.Target)

	taskRunsResp, err := ctl2.rolloutServiceClient.ListTaskRuns(ctx2, connect.NewRequest(&v1pb.ListTaskRunsRequest{Parent: task.Name}))
	a.NoError(err)
	a.NotEmpty(taskRunsResp.Msg.TaskRuns)
	taskRunName := taskRunsResp.Msg.TaskRuns[0].Name

	rollbackPreview, err := ctl2.rolloutServiceClient.PreviewTaskRunRollback(ctx2, connect.NewRequest(&v1pb.PreviewTaskRunRollbackRequest{
		Name: taskRunName,
	}))
	a.NoError(err)
	a.NotEmpty(rollbackPreview.Msg.Statement)

	changelogs, err := ctl2.changelogServiceClient.ListChangelogs(ctx2, connect.NewRequest(&v1pb.ListChangelogsRequest{Parent: newAppDBName}))
	a.NoError(err)
	a.NotEmpty(changelogs.Msg.Changelogs)
	a.True(strings.HasPrefix(changelogs.Msg.Changelogs[0].Name, newAppDBName+"/changelogs/"))

	revisions, err := ctl2.revisionServiceClient.ListRevisions(ctx2, connect.NewRequest(&v1pb.ListRevisionsRequest{Parent: newAppDBName}))
	a.NoError(err)
	a.NotEmpty(revisions.Msg.Revisions)
	a.True(strings.HasPrefix(revisions.Msg.Revisions[0].Name, newAppDBName+"/revisions/"))

	gotSQ, err := ctl2.savedQueryServiceClient.GetSavedQuery(ctx2, connect.NewRequest(&v1pb.GetSavedQueryRequest{Name: savedQueryName}))
	a.NoError(err)
	a.Equal(newAppDBName, gotSQ.Msg.Database)

	histories, err := ctl2.queryHistoryServiceClient.SearchQueryHistories(ctx2, connect.NewRequest(&v1pb.SearchQueryHistoriesRequest{
		Parent: projectName,
		Filter: fmt.Sprintf(`instance == %q`, newInstanceName),
	}))
	a.NoError(err)
	a.NotEmpty(histories.Msg.QueryHistories)
	a.Equal(newAppDBName, histories.Msg.QueryHistories[0].Database)

	assertReaderAccess(ctx2, ctl2, newAppDBName)

	ctl2.project = ctl.project
	postMoveSheet, err := ctl2.sheetServiceClient.CreateSheet(ctx2, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: projectName,
		Sheet:  &v1pb.Sheet{Content: []byte("INSERT INTO items VALUES (2, 'post-move');")},
	}))
	a.NoError(err)
	movedAppDB, err := ctl2.databaseServiceClient.GetDatabase(ctx2, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: newAppDBName}))
	a.NoError(err)
	_, err = ctl2.changeDatabaseAndReturnRollout(ctx2, ctl2.project, movedAppDB.Msg, postMoveSheet.Msg)
	a.NoError(err)

	_, err = ctl2.instanceServiceClient.DeleteInstance(ctx2, connect.NewRequest(&v1pb.DeleteInstanceRequest{Name: newInstanceName}))
	a.NoError(err)
	_, err = ctl2.instanceServiceClient.UndeleteInstance(ctx2, connect.NewRequest(&v1pb.UndeleteInstanceRequest{Name: newInstanceName}))
	a.NoError(err)

	combinedAudit, err := ctl2.auditLogServiceClient.SearchAuditLogs(ctx2, connect.NewRequest(&v1pb.SearchAuditLogsRequest{
		Filter: fmt.Sprintf(`resource == %q || resource == %q`, oldAppDBName, newAppDBName),
	}))
	a.NoError(err)
	var sawOldAudit, sawNewAudit bool
	for _, entry := range combinedAudit.Msg.AuditLogs {
		if entry.Resource == oldAppDBName {
			sawOldAudit = true
		}
		if entry.Resource == newAppDBName {
			sawNewAudit = true
		}
	}
	a.True(sawOldAudit, "pre-move audit log entry must preserve old workspace-scoped resource name")
	a.True(sawNewAudit, "post-move audit log entry must record new project-scoped resource name")
}

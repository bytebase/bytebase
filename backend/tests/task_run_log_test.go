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
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// separateStatements is how many statements of a file are logged one by one.
const separateStatements = 200

func insertStatements(table string, from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "INSERT INTO %s VALUES (%d);\n", table, i)
	}
	return b.String()
}

// startRollout creates a rollout of config on the database, without an issue.
func startRollout(ctx context.Context, t *testing.T, ctl *controller, config *v1pb.Plan_ChangeDatabaseConfig) *v1pb.Rollout {
	t.Helper()
	plan, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan: &v1pb.Plan{
			Title: "task run log",
			Specs: []*v1pb.Plan_Spec{{
				Id:     uuid.NewString(),
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: config},
			}},
		},
	}))
	require.NoError(t, err)
	rollout, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{Parent: plan.Msg.Name}))
	require.NoError(t, err)
	return rollout.Msg
}

func startSheetRollout(ctx context.Context, t *testing.T, ctl *controller, database *v1pb.Database, statement string, priorBackup bool) *v1pb.Rollout {
	t.Helper()
	sheet, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: ctl.project.Name,
		Sheet:  &v1pb.Sheet{Content: []byte(statement)},
	}))
	require.NoError(t, err)
	return startRollout(ctx, t, ctl, &v1pb.Plan_ChangeDatabaseConfig{
		Targets:           []string{database.Name},
		Sheet:             sheet.Msg.Name,
		EnablePriorBackup: priorBackup,
	})
}

// onlyTaskRun returns the rollout's one task run, or nil before it exists.
func onlyTaskRun(ctx context.Context, t *testing.T, ctl *controller, rollout *v1pb.Rollout) *v1pb.TaskRun {
	t.Helper()
	resp, err := ctl.rolloutServiceClient.ListTaskRuns(ctx, connect.NewRequest(&v1pb.ListTaskRunsRequest{
		Parent: rollout.Name + "/stages/-/tasks/-",
	}))
	require.NoError(t, err)
	if len(resp.Msg.TaskRuns) == 0 {
		return nil
	}
	require.Len(t, resp.Msg.TaskRuns, 1)
	return resp.Msg.TaskRuns[0]
}

func taskRunLog(ctx context.Context, t *testing.T, ctl *controller, taskRun *v1pb.TaskRun) *v1pb.TaskRunLog {
	t.Helper()
	resp, err := ctl.rolloutServiceClient.GetTaskRunLog(ctx, connect.NewRequest(&v1pb.GetTaskRunLogRequest{Parent: taskRun.Name}))
	require.NoError(t, err)
	return resp.Msg
}

func loggedCommands(entries []*v1pb.TaskRunLogEntry) []*v1pb.TaskRunLogEntry_CommandExecute {
	var commands []*v1pb.TaskRunLogEntry_CommandExecute
	for _, entry := range entries {
		if entry.Type == v1pb.TaskRunLogEntry_COMMAND_EXECUTE {
			commands = append(commands, entry.CommandExecute)
		}
	}
	return commands
}

// requireGrouped checks that the commands cover all of the statement, one row
// each, with the first ones logged one by one and the others in groups.
func requireGrouped(t *testing.T, commands []*v1pb.TaskRunLogEntry_CommandExecute, statement string, rows int) {
	t.Helper()
	require.Greater(t, len(commands), separateStatements)
	require.Less(t, len(commands), rows, "later statements are grouped")
	var affectedRows, end int32
	for i, command := range commands {
		require.NotNil(t, command.Response, "command %d", i)
		require.Empty(t, command.Response.Error, "command %d", i)
		text := statement[command.Range.Start:command.Range.End]
		require.Empty(t, strings.TrimSpace(statement[end:command.Range.Start]), "command %d leaves no gap", i)
		if i < separateStatements {
			require.Equal(t, 1, strings.Count(text, "INSERT"), "command %d", i)
		}
		end = command.Range.End
		affectedRows += int32(command.Response.AffectedRows)
	}
	require.Empty(t, strings.TrimSpace(statement[end:]))
	require.Equal(t, int32(rows), affectedRows)
}

func TestTaskRunLogGroupsStatements(t *testing.T) {
	t.Parallel()
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	target := openTarget(t, database)
	_, err := target.ExecContext(ctx, `
		CREATE TABLE in_transaction (id INT PRIMARY KEY);
		CREATE TABLE auto_commit (id INT PRIMARY KEY);
		CREATE TABLE release_file (id INT PRIMARY KEY);
	`)
	require.NoError(t, err)

	t.Run("transaction mode", func(t *testing.T) {
		t.Parallel()
		statement := insertStatements("in_transaction", 0, 1000)
		rollout := startSheetRollout(ctx, t, ctl, database, statement, false)
		require.NoError(t, ctl.waitRolloutWithoutApproval(ctx, rollout.Name))
		requireGrouped(t, loggedCommands(taskRunLog(ctx, t, ctl, onlyTaskRun(ctx, t, ctl, rollout)).Entries), statement, 1000)
	})

	t.Run("a failure in auto-commit mode", func(t *testing.T) {
		t.Parallel()
		statement := "-- txn-mode = off\n" + insertStatements("auto_commit", 0, 500) +
			"INSERT INTO auto_commit VALUES (7);\n" + insertStatements("auto_commit", 500, 600)
		rollout := startSheetRollout(ctx, t, ctl, database, statement, false)
		require.ErrorContains(t, ctl.waitRolloutWithoutApproval(ctx, rollout.Name), "duplicate key")

		commands := loggedCommands(taskRunLog(ctx, t, ctl, onlyTaskRun(ctx, t, ctl, rollout)).Entries)
		require.Less(t, len(commands), 500)
		failed := commands[len(commands)-1]
		require.Equal(t, "INSERT INTO auto_commit VALUES (7);", strings.TrimSpace(statement[failed.Range.Start:failed.Range.End]))
		require.Contains(t, failed.Response.Error, "duplicate key")
		var affectedRows int64
		for _, command := range commands[:len(commands)-1] {
			require.Empty(t, command.Response.Error)
			affectedRows += command.Response.AffectedRows
		}
		require.Equal(t, int64(500), affectedRows)
	})

	t.Run("each release file starts again", func(t *testing.T) {
		t.Parallel()
		files := []string{insertStatements("release_file", 0, 500), insertStatements("release_file", 500, 1000)}
		release, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
			Parent: ctl.project.Name,
			Release: &v1pb.Release{
				Type: v1pb.Release_VERSIONED,
				Files: []*v1pb.Release_File{
					{Path: "1.sql", Version: "1", Statement: []byte(files[0])},
					{Path: "2.sql", Version: "2", Statement: []byte(files[1])},
				},
			},
		}))
		require.NoError(t, err)
		rollout := startRollout(ctx, t, ctl, &v1pb.Plan_ChangeDatabaseConfig{
			Targets: []string{database.Name},
			Release: release.Msg.Name,
		})
		require.NoError(t, ctl.waitRolloutWithoutApproval(ctx, rollout.Name))

		var logged [][]*v1pb.TaskRunLogEntry
		for _, entry := range taskRunLog(ctx, t, ctl, onlyTaskRun(ctx, t, ctl, rollout)).Entries {
			if entry.Type == v1pb.TaskRunLogEntry_RELEASE_FILE_EXECUTE {
				logged = append(logged, nil)
			} else if len(logged) > 0 {
				logged[len(logged)-1] = append(logged[len(logged)-1], entry)
			}
		}
		require.Len(t, logged, len(files))
		for i, entries := range logged {
			requireGrouped(t, loggedCommands(entries), files[i], 500)
		}
	})
}

func TestTaskRunLogGroupsStatementsAcrossRetries(t *testing.T) {
	t.Parallel()
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	target := openTarget(t, database)
	// The database's first rollout syncs its schema before it runs, which the
	// table lock below would block. A rollout to create the tables gets it done.
	setup := startSheetRollout(ctx, t, ctl, database, "CREATE TABLE retried (id INT PRIMARY KEY);\nCREATE TABLE locked (id INT PRIMARY KEY);", false)
	require.NoError(t, ctl.waitRolloutWithoutApproval(ctx, setup.Name))

	_, err := ctl.projectServiceClient.UpdateProject(ctx, connect.NewRequest(&v1pb.UpdateProjectRequest{
		Project: &v1pb.Project{
			Name:                 ctl.project.Name,
			ExecutionRetryPolicy: &v1pb.Project_ExecutionRetryPolicy{MaximumRetries: 100},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"execution_retry_policy"}},
	}))
	require.NoError(t, err)
	lock, err := target.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer lock.Rollback()
	_, err = lock.ExecContext(ctx, "LOCK TABLE locked")
	require.NoError(t, err)

	statement := "SET LOCAL lock_timeout = '200ms';\n" + insertStatements("retried", 0, 500) + "INSERT INTO locked VALUES (1);\n"
	rollout := startSheetRollout(ctx, t, ctl, database, statement, false)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return ctl.waitRolloutWithoutApproval(gctx, rollout.Name) })

	lastRetry := func(entries []*v1pb.TaskRunLogEntry) int {
		last := -1
		for i, entry := range entries {
			if entry.Type == v1pb.TaskRunLogEntry_RETRY_INFO {
				last = i
			}
		}
		return last
	}
	require.Eventually(t, func() bool {
		taskRun := onlyTaskRun(ctx, t, ctl, rollout)
		return taskRun != nil && lastRetry(taskRunLog(ctx, t, ctl, taskRun).Entries) >= 0
	}, time.Minute, pollInterval)
	require.NoError(t, lock.Rollback())
	require.NoError(t, g.Wait())

	entries := taskRunLog(ctx, t, ctl, onlyTaskRun(ctx, t, ctl, rollout)).Entries
	first := loggedCommands(entries)[separateStatements:]
	require.Empty(t, first[0].Response.Error)
	// The count of the first attempt continues, so the last one is all groups.
	commands := loggedCommands(entries[lastRetry(entries):])
	require.Less(t, len(commands), separateStatements)
	require.Zero(t, commands[0].Range.Start)
	var affectedRows int64
	for _, command := range commands {
		require.Empty(t, command.Response.Error)
		affectedRows += command.Response.AffectedRows
	}
	require.Equal(t, int64(501), affectedRows)
}

func TestTaskRunLogRetentionKeepsRollback(t *testing.T) {
	t.Parallel()
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	_, err := openTarget(t, database).ExecContext(ctx, `
		CREATE SCHEMA bbdataarchive;
		CREATE TABLE account (id INT PRIMARY KEY, tier TEXT);
		INSERT INTO account VALUES (1, 'free'), (2, 'free');
	`)
	require.NoError(t, err)
	_, err = ctl.databaseServiceClient.SyncDatabase(ctx, connect.NewRequest(&v1pb.SyncDatabaseRequest{Name: database.Name}))
	require.NoError(t, err)

	rollout := startSheetRollout(ctx, t, ctl, database, "UPDATE account SET tier = 'pro' WHERE id = 1;", true)
	require.NoError(t, ctl.waitRolloutWithoutApproval(ctx, rollout.Name))
	taskRun := onlyTaskRun(ctx, t, ctl, rollout)
	preview := func() string {
		resp, err := ctl.rolloutServiceClient.PreviewTaskRunRollback(ctx, connect.NewRequest(&v1pb.PreviewTaskRunRollbackRequest{Name: taskRun.Name}))
		require.NoError(t, err)
		return resp.Msg.Statement
	}
	rollback := preview()
	require.NotEmpty(t, rollback)
	before := taskRunLog(ctx, t, ctl, taskRun)
	require.Len(t, loggedCommands(before.Entries), 1)
	require.False(t, before.CommandsPurged)

	projectID, _, _, _, taskRunUID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(taskRun.Name)
	require.NoError(t, err)
	metadata, err := store.New(ctx, ctl.profile.PgURL)
	require.NoError(t, err)
	defer metadata.Close()
	_, err = metadata.GetDB().ExecContext(ctx, `
		UPDATE setting SET value = value || '{"taskRunLogRetentionDays": 30}'
		WHERE name = 'WORKSPACE_PROFILE' AND workspace = (SELECT workspace FROM project WHERE resource_id = $1)
	`, projectID)
	require.NoError(t, err)
	_, err = metadata.GetDB().ExecContext(ctx, `
		UPDATE task_run SET updated_at = now() - INTERVAL '31 days' WHERE project = $1 AND id = $2
	`, projectID, taskRunUID)
	require.NoError(t, err)
	updateTime := onlyTaskRun(ctx, t, ctl, rollout).UpdateTime.AsTime()
	_, err = metadata.PurgeExpiredCommandLogs(ctx)
	require.NoError(t, err)

	after := taskRunLog(ctx, t, ctl, taskRun)
	require.True(t, after.CommandsPurged)
	require.Empty(t, loggedCommands(after.Entries))
	require.Len(t, after.Entries, len(before.Entries)-3, "only the command, BEGIN and COMMIT are gone")
	require.Equal(t, rollback, preview())
	require.Equal(t, updateTime, onlyTaskRun(ctx, t, ctl, rollout).UpdateTime.AsTime())
}

// openTarget connects to a database on the shared Postgres.
func openTarget(t *testing.T, database *v1pb.Database) *sql.DB {
	t.Helper()
	container := sharedPgTarget(t)
	_, databaseName, err := common.GetInstanceDatabaseID(database.Name)
	require.NoError(t, err)
	db, err := sql.Open("pgx", fmt.Sprintf("postgres://postgres:root-password@%s:%s/%s?sslmode=disable",
		container.GetHost(), container.GetPort(), databaseName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

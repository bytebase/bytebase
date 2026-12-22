package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/store"
)

// newTaskRunLogFixture seeds projects a and b in a workspace that keeps logs for
// 30 days, and c in one that keeps them forever. Each has a 60-day-old DONE task
// run 101 with two statement entries and two others.
func newTaskRunLogFixture(t *testing.T) *storePostgresFixture {
	t.Helper()
	return newStorePostgresFixture(t, `
		INSERT INTO workspace (resource_id) VALUES ('forever');
		INSERT INTO setting (workspace, name, value) VALUES
			('default', 'WORKSPACE_PROFILE', '{"taskRunLogRetentionDays": 30}'),
			('forever', 'WORKSPACE_PROFILE', '{}');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('a', 'default', 'A'), ('b', 'default', 'B'), ('c', 'forever', 'C');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			SELECT 101, 'creator@example.com', p, p, '' FROM unnest(ARRAY['a', 'b', 'c']) p;
		INSERT INTO task (id, project, plan_id, instance, environment, type)
			SELECT 101, p, 101, 'instance-a', 'prod', 'DATABASE_MIGRATE' FROM unnest(ARRAY['a', 'b', 'c']) p;
		INSERT INTO task_run (id, project, task_id, attempt, status, updated_at, payload)
			SELECT 101, p, 101, 0, 'DONE', now() - INTERVAL '60 days', '{"skipPriorBackup": true}'
			FROM unnest(ARRAY['a', 'b', 'c']) p;
		INSERT INTO task_run_log (project, task_run_id, payload)
			SELECT p, 101, jsonb_build_object('type', type)
			FROM unnest(ARRAY['a', 'b', 'c']) p,
				unnest(ARRAY['PRIOR_BACKUP_END', 'COMMAND_EXECUTE', 'COMMAND_RESPONSE', 'DATABASE_SYNC_START']) type;
	`)
}

func (f *storePostgresFixture) logTypes(t *testing.T, projectID string) []string {
	t.Helper()
	logs, err := f.store.ListTaskRunLogs(f.ctx, projectID, 101)
	require.NoError(t, err)
	types := []string{}
	for _, log := range logs {
		types = append(types, log.Payload.Type.String())
	}
	return types
}

func (f *storePostgresFixture) taskRun(t *testing.T, projectID string) *store.TaskRunMessage {
	t.Helper()
	uid := int64(101)
	taskRuns, err := f.store.ListTaskRuns(f.ctx, &store.FindTaskRunMessage{ProjectID: projectID, UID: &uid})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	return taskRuns[0]
}

func TestListTaskRunsWithExpiredCommandLog(t *testing.T) {
	t.Parallel()
	f := newTaskRunLogFixture(t)

	expired := func() []string {
		keys, err := f.store.ListTaskRunsWithExpiredCommandLog(f.ctx)
		require.NoError(t, err)
		projects := []string{}
		for _, key := range keys {
			require.Equal(t, int64(101), key.UID)
			projects = append(projects, key.ProjectID)
		}
		return projects
	}
	exec := func(query string) {
		_, err := f.db.ExecContext(f.ctx, query)
		require.NoError(t, err)
	}

	require.Equal(t, []string{"a", "b"}, expired(), "c is in a workspace without a period")

	_, err := f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
	require.NoError(t, err)
	require.Equal(t, []string{"b"}, expired(), "a is checked")

	for _, status := range []string{"FAILED", "CANCELED", "RUNNING"} {
		exec("UPDATE task_run SET status = '" + status + "' WHERE project = 'b' AND id = 101")
		require.Empty(t, expired(), status)
	}
	exec("UPDATE task_run SET status = 'DONE', updated_at = now() - INTERVAL '29 days' WHERE project = 'b' AND id = 101")
	require.Empty(t, expired(), "younger than the period")

	exec("UPDATE setting SET value = '{\"taskRunLogRetentionDays\": 28}' WHERE workspace = 'default'")
	require.Equal(t, []string{"b"}, expired())

	exec("UPDATE setting SET value = '{\"taskRunLogRetentionDays\": 2147483647}' WHERE workspace = 'default'")
	require.Empty(t, expired(), "the longest period is not an error")
}

func TestPurgeTaskRunCommandLog(t *testing.T) {
	t.Parallel()
	all := []string{"PRIOR_BACKUP_END", "COMMAND_EXECUTE", "COMMAND_RESPONSE", "DATABASE_SYNC_START"}
	kept := []string{"PRIOR_BACKUP_END", "DATABASE_SYNC_START"}

	t.Run("deletes only the statements of the given task run", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		before := f.taskRun(t, "a")

		acquired, err := f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.True(t, acquired)

		require.Equal(t, kept, f.logTypes(t, "a"))
		after := f.taskRun(t, "a")
		require.True(t, after.PayloadProto.CommandLogChecked)
		require.True(t, after.PayloadProto.CommandLogPurged)
		require.True(t, after.PayloadProto.SkipPriorBackup)
		require.Equal(t, before.UpdatedAt, after.UpdatedAt)

		// Project b has a task run with the same ID.
		require.Equal(t, all, f.logTypes(t, "b"))
		require.False(t, f.taskRun(t, "b").PayloadProto.CommandLogChecked)
	})

	t.Run("deletes more than one batch", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		_, err := f.db.ExecContext(f.ctx, `
			INSERT INTO task_run_log (project, task_run_id, payload)
			SELECT 'a', 101, '{"type": "COMMAND_EXECUTE"}' FROM generate_series(1, 19998)
		`)
		require.NoError(t, err)

		_, err = f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.Equal(t, kept, f.logTypes(t, "a"))
		// The last of the three batches found nothing to delete.
		require.True(t, f.taskRun(t, "a").PayloadProto.CommandLogChecked)
		require.True(t, f.taskRun(t, "a").PayloadProto.CommandLogPurged)
	})

	t.Run("a log without statements is checked but not purged", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		_, err := f.db.ExecContext(f.ctx, "DELETE FROM task_run_log WHERE project = 'a' AND task_run_id = 101 AND payload->>'type' LIKE 'COMMAND%'")
		require.NoError(t, err)

		_, err = f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.True(t, f.taskRun(t, "a").PayloadProto.CommandLogChecked)
		require.False(t, f.taskRun(t, "a").PayloadProto.CommandLogPurged)
	})

	t.Run("deletes nothing once the log is not expired", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		_, err := f.db.ExecContext(f.ctx, `UPDATE setting SET value = '{}' WHERE workspace = 'default' AND name = 'WORKSPACE_PROFILE'`)
		require.NoError(t, err)

		acquired, err := f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.True(t, acquired)
		require.Equal(t, all, f.logTypes(t, "a"))
		require.False(t, f.taskRun(t, "a").PayloadProto.CommandLogChecked)
	})

	t.Run("does nothing while another replica purges", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		tx, err := f.db.BeginTx(f.ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		locked, err := store.TryAdvisoryXactLock(f.ctx, tx, store.AdvisoryLockKeyTaskRunLogRetention)
		require.NoError(t, err)
		require.True(t, locked)

		acquired, err := f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.False(t, acquired)
		require.Equal(t, all, f.logTypes(t, "a"))
		require.False(t, f.taskRun(t, "a").PayloadProto.CommandLogChecked)

		require.NoError(t, tx.Rollback())
		acquired, err = f.store.PurgeTaskRunCommandLog(f.ctx, "a", 101)
		require.NoError(t, err)
		require.True(t, acquired)
		require.Equal(t, kept, f.logTypes(t, "a"))
	})
}

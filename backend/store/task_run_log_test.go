package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/store"
)

// newTaskRunLogFixture seeds projects a and b in a workspace that keeps logs for
// 30 days, and c in one that keeps them forever. Each has a 60-day-old DONE task
// run 101 with a statement in a transaction and two other entries.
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
				unnest(ARRAY['PRIOR_BACKUP_END', 'TRANSACTION_CONTROL', 'COMMAND_EXECUTE', 'COMMAND_RESPONSE', 'TRANSACTION_CONTROL', 'DATABASE_SYNC_START']) type;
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

func (f *storePostgresFixture) purge(t *testing.T) int64 {
	t.Helper()
	count, err := f.store.PurgeExpiredCommandLogs(f.ctx, 0)
	require.NoError(t, err)
	return count
}

func (f *storePostgresFixture) exec(t *testing.T, query string) {
	t.Helper()
	_, err := f.db.ExecContext(f.ctx, query)
	require.NoError(t, err)
}

func TestPurgeExpiredCommandLogs(t *testing.T) {
	t.Parallel()
	all := []string{"PRIOR_BACKUP_END", "TRANSACTION_CONTROL", "COMMAND_EXECUTE", "COMMAND_RESPONSE", "TRANSACTION_CONTROL", "DATABASE_SYNC_START"}
	kept := []string{"PRIOR_BACKUP_END", "DATABASE_SYNC_START"}

	t.Run("deletes only the statements and transactions of expired logs", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		// Project b has a task run with the same ID, inside the period.
		f.exec(t, "UPDATE task_run SET updated_at = now() - INTERVAL '29 days' WHERE project = 'b' AND id = 101")
		before := f.taskRun(t, "a")

		require.Equal(t, int64(1), f.purge(t))
		require.Equal(t, kept, f.logTypes(t, "a"))
		after := f.taskRun(t, "a")
		require.True(t, after.PayloadProto.GetCommandLogPurged())
		require.True(t, after.PayloadProto.SkipPriorBackup)
		require.Equal(t, before.UpdatedAt, after.UpdatedAt)
		for _, project := range []string{"b", "c"} {
			require.Equal(t, all, f.logTypes(t, project))
			require.Nil(t, f.taskRun(t, project).PayloadProto.CommandLogPurged)
		}

		require.Zero(t, f.purge(t), "a is not processed again")

		f.exec(t, `UPDATE setting SET value = '{"taskRunLogRetentionDays": 28}' WHERE workspace = 'default'`)
		require.Equal(t, int64(1), f.purge(t))
		require.Equal(t, kept, f.logTypes(t, "b"))
	})

	t.Run("a system period replaces the setting of every workspace", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		// Workspace of a and b: 30 days. Workspace of c: forever.
		f.exec(t, "UPDATE task_run SET updated_at = now() - INTERVAL '89 days' WHERE project = 'b' AND id = 101")
		f.exec(t, "UPDATE task_run SET updated_at = now() - INTERVAL '91 days' WHERE project = 'c' AND id = 101")

		count, err := f.store.PurgeExpiredCommandLogs(f.ctx, 90)
		require.NoError(t, err)
		require.Equal(t, int64(1), count)
		require.Equal(t, kept, f.logTypes(t, "c"))
		require.True(t, f.taskRun(t, "c").PayloadProto.GetCommandLogPurged())
		for _, project := range []string{"a", "b"} {
			require.Equal(t, all, f.logTypes(t, project))
			require.Nil(t, f.taskRun(t, project).PayloadProto.CommandLogPurged)
		}
	})

	t.Run("a log without statements is marked as not purged", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		f.exec(t, "DELETE FROM task_run_log WHERE project = 'a' AND task_run_id = 101 AND payload->>'type' IN ('TRANSACTION_CONTROL', 'COMMAND_EXECUTE', 'COMMAND_RESPONSE')")

		require.Equal(t, int64(2), f.purge(t))
		purged := f.taskRun(t, "a").PayloadProto.CommandLogPurged
		require.NotNil(t, purged)
		require.False(t, *purged)
		require.True(t, f.taskRun(t, "b").PayloadProto.GetCommandLogPurged())
		require.Zero(t, f.purge(t))
	})

	t.Run("cleans the logs of failed and canceled runs", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		f.exec(t, "UPDATE task_run SET status = CASE project WHEN 'a' THEN 'FAILED' ELSE 'CANCELED' END")

		require.Equal(t, int64(2), f.purge(t))
		for _, project := range []string{"a", "b"} {
			require.Equal(t, kept, f.logTypes(t, project))
			require.True(t, f.taskRun(t, project).PayloadProto.GetCommandLogPurged())
		}
	})

	t.Run("keeps the logs of runs that have not finished", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		for _, status := range []string{"PENDING", "AVAILABLE", "RUNNING"} {
			f.exec(t, "UPDATE task_run SET status = '"+status+"'")
			require.Zero(t, f.purge(t), status)
		}
		require.Equal(t, all, f.logTypes(t, "a"))
	})

	t.Run("cleans more runs than one batch holds", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		f.exec(t, `
			INSERT INTO task_run (id, project, task_id, attempt, status, updated_at)
				SELECT id, 'a', 101, id, 'DONE', now() - INTERVAL '60 days' FROM generate_series(201, 245) id
		`)
		f.exec(t, `
			INSERT INTO task_run_log (project, task_run_id, payload)
				SELECT 'a', id, '{"type": "COMMAND_EXECUTE"}' FROM generate_series(201, 245) id
		`)

		require.Equal(t, int64(47), f.purge(t))
		var left int
		require.NoError(t, f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM task_run_log WHERE project = 'a' AND task_run_id > 200").Scan(&left))
		require.Zero(t, left)
	})

	t.Run("the longest period is not an error", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		f.exec(t, `UPDATE setting SET value = '{"taskRunLogRetentionDays": 2147483647}' WHERE workspace = 'default'`)
		require.Zero(t, f.purge(t))
	})

	t.Run("skips a task run that another replica is cleaning", func(t *testing.T) {
		t.Parallel()
		f := newTaskRunLogFixture(t)
		tx, err := f.db.BeginTx(f.ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(f.ctx, "SELECT 1 FROM task_run WHERE project = 'a' AND id = 101 FOR UPDATE")
		require.NoError(t, err)

		require.Equal(t, int64(1), f.purge(t))
		require.Equal(t, all, f.logTypes(t, "a"))
		require.Equal(t, kept, f.logTypes(t, "b"))

		require.NoError(t, tx.Rollback())
		require.Equal(t, int64(1), f.purge(t))
		require.Equal(t, kept, f.logTypes(t, "a"))
	})
}

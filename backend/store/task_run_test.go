package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

const collidingTaskRunsSQL = `
	INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
	INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
	INSERT INTO plan (id, creator, project, name, description)
		SELECT 101, 'creator@example.com', project, 'Plan', ''
		FROM unnest(ARRAY['project-a', 'project-b']) AS project;
	INSERT INTO task (id, project, plan_id, instance, environment, type)
		SELECT id, project, 101, 'instance-a', 'prod', 'DATABASE_MIGRATE'
		FROM unnest(ARRAY['project-a', 'project-b']) AS project, generate_series(101, 105) AS id;
	INSERT INTO task_run (id, project, task_id, attempt, status, started_at)
		SELECT run.id, project, run.id, 0, run.status, run.started_at
		FROM unnest(ARRAY['project-a', 'project-b']) AS project, (VALUES
			(101, 'PENDING', NULL),
			(102, 'AVAILABLE', NULL),
			(103, 'RUNNING', NULL),
			(104, 'RUNNING', TIMESTAMPTZ '2026-01-01 00:00:00Z'),
			(105, 'DONE', TIMESTAMPTZ '2026-01-01 00:00:00Z')
		) AS run(id, status, started_at);
`

func listTaskRunsByID(t *testing.T, fixture *storePostgresFixture, projectID string) map[int64]*store.TaskRunMessage {
	t.Helper()
	taskRuns, err := fixture.store.ListTaskRuns(fixture.ctx, &store.FindTaskRunMessage{ProjectID: projectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 5)
	byID := map[int64]*store.TaskRunMessage{}
	for _, taskRun := range taskRuns {
		byID[taskRun.ID] = taskRun
	}
	return byID
}

func TestBatchCancelTaskRunsCancelsOnlyUnstarted(t *testing.T) {
	t.Parallel()
	fixture := newTaskRunClaimFixture(t, collidingTaskRunsSQL)
	otherProject := listTaskRunsByID(t, fixture, "project-b")

	require.NoError(t, fixture.store.BatchCancelTaskRuns(fixture.ctx, "project-a", []int64{101, 102, 103, 104, 105}))

	got := map[int64]storepb.TaskRun_Status{}
	for id, taskRun := range listTaskRunsByID(t, fixture, "project-a") {
		got[id] = taskRun.Status
	}
	require.Equal(t, map[int64]storepb.TaskRun_Status{
		101: storepb.TaskRun_CANCELED,
		102: storepb.TaskRun_CANCELED,
		103: storepb.TaskRun_CANCELED,
		104: storepb.TaskRun_RUNNING,
		105: storepb.TaskRun_DONE,
	}, got)
	require.Equal(t, otherProject, listTaskRunsByID(t, fixture, "project-b"))
}

func TestUpdateTaskRunStartAtRequiresRunning(t *testing.T) {
	t.Parallel()
	fixture := newTaskRunClaimFixture(t, collidingTaskRunsSQL)
	otherProject := listTaskRunsByID(t, fixture, "project-b")

	require.NoError(t, fixture.store.UpdateTaskRunStartAt(fixture.ctx, "project-a", 103))
	require.NotNil(t, listTaskRunsByID(t, fixture, "project-a")[103].StartedAt)

	require.NoError(t, fixture.store.BatchCancelTaskRuns(fixture.ctx, "project-a", []int64{102}))
	err := fixture.store.UpdateTaskRunStartAt(fixture.ctx, "project-a", 102)
	require.Equal(t, common.Conflict, common.ErrorCode(err))
	canceled := listTaskRunsByID(t, fixture, "project-a")[102]
	require.Equal(t, storepb.TaskRun_CANCELED, canceled.Status)
	require.Nil(t, canceled.StartedAt)

	require.Equal(t, otherProject, listTaskRunsByID(t, fixture, "project-b"))
}

func TestUpdatePendingTaskRuns(t *testing.T) {
	t.Parallel()
	fixture := newTaskRunClaimFixture(t, collidingTaskRunsSQL+`
		UPDATE task_run SET payload = '{"skipPriorBackup": true}';
	`)
	before, otherProject := listTaskRunsByID(t, fixture, "project-a"), listTaskRunsByID(t, fixture, "project-b")
	var all []*store.TaskRunMessage
	for _, taskRun := range before {
		all = append(all, taskRun)
	}
	// requireOnlyPendingChanged returns 101, the one task run that was pending.
	requireOnlyPendingChanged := func() *store.TaskRunMessage {
		t.Helper()
		after := listTaskRunsByID(t, fixture, "project-a")
		for id := int64(102); id <= 105; id++ {
			require.Equal(t, before[id], after[id])
		}
		require.Equal(t, otherProject, listTaskRunsByID(t, fixture, "project-b"))
		require.True(t, after[101].PayloadProto.GetSkipPriorBackup())
		return after[101]
	}

	info := &storepb.SchedulerInfo{WaitingCause: &storepb.SchedulerInfo_WaitingCause{
		Cause: &storepb.SchedulerInfo_WaitingCause_ParallelTasksLimit{ParallelTasksLimit: true},
	}}
	require.NoError(t, fixture.store.SetTaskRunsSchedulerInfo(fixture.ctx, all, info))
	waiting := requireOnlyPendingChanged()
	require.Equal(t, storepb.TaskRun_PENDING, waiting.Status)
	require.True(t, waiting.PayloadProto.GetSchedulerInfo().GetWaitingCause().GetParallelTasksLimit())

	// A task run that a cancel holds is left for the next cycle, without waiting.
	tx, err := fixture.store.GetDB().BeginTx(fixture.ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(fixture.ctx, `SELECT 1 FROM task_run WHERE project = 'project-a' AND id = 101 FOR UPDATE`)
	require.NoError(t, err)
	require.NoError(t, fixture.store.PromoteTaskRuns(fixture.ctx, all))
	require.Equal(t, storepb.TaskRun_PENDING, requireOnlyPendingChanged().Status)
	require.NoError(t, tx.Rollback())

	require.NoError(t, fixture.store.PromoteTaskRuns(fixture.ctx, all))
	promoted := requireOnlyPendingChanged()
	require.Equal(t, storepb.TaskRun_AVAILABLE, promoted.Status)
	require.Nil(t, promoted.PayloadProto.GetSchedulerInfo())
}

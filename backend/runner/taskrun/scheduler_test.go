package taskrun

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestReplicaLimitGracePeriod(t *testing.T) {
	start := time.Now()
	limit := &enterprise.ReplicaLimitError{Count: 2}
	unavailable := enterprise.ErrPolicyUnavailable
	t.Run("continuous outage", func(t *testing.T) {
		var s Scheduler
		require.False(t, s.shouldFailTaskRunsForHA(unavailable, true, start))
		require.False(t, s.shouldFailTaskRunsForHA(unavailable, true, start.Add(haFailGracePeriod)))
	})

	for _, tc := range []struct {
		name string
		err  error
		tick bool
	}{
		{"policy unavailable", unavailable, true},
		{"workspace lookup failed on tickle", context.DeadlineExceeded, false},
		{"license recovered", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s Scheduler
			require.False(t, s.shouldFailTaskRunsForHA(limit, true, start))
			reset := start.Add(haFailGracePeriod)
			require.False(t, s.shouldFailTaskRunsForHA(tc.err, tc.tick, reset))
			require.False(t, s.shouldFailTaskRunsForHA(limit, true, reset))
			deadline := reset.Add(haFailGracePeriod)
			require.False(t, s.shouldFailTaskRunsForHA(limit, true, deadline.Add(-time.Second)))
			require.False(t, s.shouldFailTaskRunsForHA(limit, false, deadline))
			require.True(t, s.shouldFailTaskRunsForHA(limit, true, deadline))
		})
	}
}

func TestTaskCyclesRecordEmptySuccess(t *testing.T) {
	ctx := context.Background()
	stores := setupRolloutCreatorStore(ctx, t)
	b, err := bus.New()
	require.NoError(t, err)
	metrics := productmetrics.New(nil, nil)
	scheduler := &Scheduler{
		store:          stores,
		bus:            b,
		profile:        &config.Profile{ReplicaID: "replica-a"},
		productMetrics: metrics,
	}

	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	tx, err := stores.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	// The explicit Rollback below is what releases the advisory lock. This guards the
	// path where a require between here and there calls t.FailNow: that skips the
	// explicit Rollback and would strand the lock for the rest of the package.
	defer tx.Rollback()
	acquired, err := store.TryAdvisoryXactLock(ctx, tx, store.AdvisoryLockKeyPendingScheduler)
	require.NoError(t, err)
	require.True(t, acquired)
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	require.NoError(t, tx.Rollback())
	panicScheduler := &Scheduler{productMetrics: metrics}
	require.Error(t, panicScheduler.schedulePendingTaskRuns(ctx))
	require.Error(t, panicScheduler.scheduleRunningTaskRuns(ctx))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerTaskPending, productmetrics.ResultSuccess))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerTaskDispatch, productmetrics.ResultSuccess))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerTaskPending, productmetrics.ResultFailure))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerTaskDispatch, productmetrics.ResultFailure))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerTaskPending, productmetrics.ResultSkipped))

	canceledMetrics := productmetrics.New(nil, nil)
	scheduler.productMetrics = canceledMetrics
	canceledContext, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, scheduler.schedulePendingTaskRuns(canceledContext))
	require.Error(t, scheduler.scheduleRunningTaskRuns(canceledContext))
	require.Zero(t, runnerRunCount(t, canceledMetrics, productmetrics.RunnerTaskPending, productmetrics.ResultFailure))
	require.Zero(t, runnerRunCount(t, canceledMetrics, productmetrics.RunnerTaskDispatch, productmetrics.ResultFailure))
}

func runnerRunCount(t *testing.T, metrics *productmetrics.ProductMetrics, runner productmetrics.Runner, result productmetrics.RunnerResult) uint64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 16)
	go func() {
		metrics.Collect(ch)
		close(ch)
	}()

	var count uint64
	for metric := range ch {
		var dtoMetric dto.Metric
		if metric.Write(&dtoMetric) != nil {
			continue
		}
		labels := map[string]string{}
		for _, label := range dtoMetric.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		if labels["runner"] == string(runner) && labels["result"] == string(result) {
			count += dtoMetric.GetHistogram().GetSampleCount()
		}
	}
	return count
}

func TestCompletionWebhookEnvironmentUsesLastEnvironmentOrder(t *testing.T) {
	tasks := []*store.TaskMessage{
		{ID: 1, Environment: "dev"},
		{ID: 2, Environment: "prod"},
		{ID: 3, Environment: "test"},
	}
	environmentOrderMap := common.EnvironmentOrderMap([]*storepb.EnvironmentSetting_Environment{
		{Id: "dev"},
		{Id: "test"},
		{Id: "prod"},
	})

	require.Equal(t, "prod", completionWebhookEnvironment(tasks, environmentOrderMap))
}

// A retried task reaches DONE, so "all done" is the retry case too.
func TestPlanTasksComplete(t *testing.T) {
	done := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_DONE}
	skipped := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_SKIPPED}
	userSkipped := &store.TaskMessage{Payload: &storepb.Task{Skipped: true}}
	failed := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_FAILED}
	canceled := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_CANCELED}
	running := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_RUNNING}
	pending := &store.TaskMessage{LatestTaskRunStatus: storepb.TaskRun_PENDING}

	testCases := []struct {
		name  string
		tasks []*store.TaskMessage
		want  bool
	}{
		{"all done", []*store.TaskMessage{done, done}, true},
		{"done and skipped", []*store.TaskMessage{done, skipped}, true},
		{"all skipped", []*store.TaskMessage{skipped, skipped}, true},
		{"a failed task the user skipped", []*store.TaskMessage{done, userSkipped}, true},
		{"every failed task skipped", []*store.TaskMessage{userSkipped, userSkipped}, true},
		{"mixed recovery", []*store.TaskMessage{done, skipped, done, userSkipped}, true},
		{"no tasks", nil, true},
		{"one still failed", []*store.TaskMessage{done, failed}, false},
		{"one canceled", []*store.TaskMessage{done, canceled}, false},
		{"one still running", []*store.TaskMessage{done, running}, false},
		{"one still pending", []*store.TaskMessage{done, pending}, false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, planTasksComplete(tc.tasks))
		})
	}
}

func TestSchedulePendingTaskRunsSkipsArchivedProject(t *testing.T) {
	ctx := context.Background()
	s := setupRolloutCreatorStore(ctx, t)
	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "archived project plan",
		Config:    &storepb.PlanConfig{},
	}, "creator@example.com")
	require.NoError(t, err)
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "unused",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)

	tx, err := s.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	tasks, err := s.CreateMissingTasksTx(ctx, tx, plan.ProjectID, plan.UID, []*store.TaskMessage{{
		InstanceID: "unused",
		Type:       storepb.Task_TASK_TYPE_UNSPECIFIED,
		Payload:    &storepb.Task{},
	}})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NoError(t, tx.Commit())
	require.NoError(t, s.CreatePendingTaskRuns(ctx, "", &store.TaskRunMessage{
		ProjectID: plan.ProjectID,
		TaskUID:   tasks[0].ID,
	}))

	archived := true
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: plan.ProjectID,
		Workspace:  "default",
		Delete:     &archived,
	}))

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := &Scheduler{store: s, bus: b}
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))

	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: plan.ProjectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	require.Equal(t, storepb.TaskRun_PENDING, taskRuns[0].Status)

	archived = false
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: plan.ProjectID,
		Workspace:  "default",
		Delete:     &archived,
	}))
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))

	taskRuns, err = s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: plan.ProjectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	require.Equal(t, storepb.TaskRun_AVAILABLE, taskRuns[0].Status)
}

func TestSchedulePendingTaskRunsSkipsArchivedInstance(t *testing.T) {
	ctx := context.Background()
	s := setupRolloutCreatorStore(ctx, t)
	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "archived instance plan",
		Config:    &storepb.PlanConfig{},
	}, "creator@example.com")
	require.NoError(t, err)
	instanceID := "instance-a"
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: instanceID,
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)

	tx, err := s.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	tasks, err := s.CreateMissingTasksTx(ctx, tx, plan.ProjectID, plan.UID, []*store.TaskMessage{{
		InstanceID: instanceID,
		Type:       storepb.Task_TASK_TYPE_UNSPECIFIED,
		Payload:    &storepb.Task{},
	}})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NoError(t, tx.Commit())
	require.NoError(t, s.CreatePendingTaskRuns(ctx, "", &store.TaskRunMessage{
		ProjectID: plan.ProjectID,
		TaskUID:   tasks[0].ID,
	}))

	// Seed a legacy state that predates the archive precondition. New archive
	// requests reject PENDING task runs, but the scheduler must still avoid
	// promoting existing inconsistent rows.
	_, err = s.GetDB().ExecContext(ctx, `
		UPDATE instance SET deleted = TRUE WHERE resource_id = $1
	`, instanceID)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := &Scheduler{store: s, bus: b}
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))

	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: plan.ProjectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	require.Equal(t, storepb.TaskRun_PENDING, taskRuns[0].Status, "an archived instance's pending task run must not be promoted")
}

func TestSchedulePendingTaskRunsParallelLimit(t *testing.T) {
	ctx := context.Background()
	s := setupRolloutCreatorStore(ctx, t)
	// Each project allocates its own IDs, so both own task runs 101 and 102.
	_, err := s.GetDB().ExecContext(ctx, `
		UPDATE project SET setting = '{"parallelTasksPerRollout": 2}' WHERE resource_id = 'project-a';
		INSERT INTO project (resource_id, workspace, name, setting)
		VALUES ('project-b', 'default', 'Project B', '{"parallelTasksPerRollout": 1}');
	`)
	require.NoError(t, err)
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-a",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)

	createTaskRuns := func(projectID string, runAts []*time.Time, tasks []*store.TaskMessage) {
		plan, err := s.CreatePlan(ctx, &store.PlanMessage{ProjectID: projectID, Config: &storepb.PlanConfig{}}, "creator@example.com")
		require.NoError(t, err)
		for _, task := range tasks {
			task.InstanceID = "instance-a"
			task.Type = storepb.Task_DATABASE_MIGRATE
		}
		tx, err := s.GetDB().BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		created, err := s.CreateMissingTasksTx(ctx, tx, projectID, plan.UID, tasks)
		require.NoError(t, err)
		require.Len(t, created, len(tasks))
		require.NoError(t, tx.Commit())
		for i, task := range created {
			require.NoError(t, s.CreatePendingTaskRuns(ctx, "", &store.TaskRunMessage{ProjectID: projectID, TaskUID: task.ID, RunAt: runAts[i], PayloadProto: &storepb.TaskRunPayload{SkipPriorBackup: true}}))
		}
	}
	listTaskRuns := func(projectID string) []*store.TaskRunMessage {
		taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: projectID})
		require.NoError(t, err)
		return taskRuns
	}
	requireTaskRuns := func(projectID string, statuses []storepb.TaskRun_Status, waiting []bool) {
		t.Helper()
		var gotStatuses []storepb.TaskRun_Status
		var gotWaiting []bool
		for _, taskRun := range listTaskRuns(projectID) {
			gotStatuses = append(gotStatuses, taskRun.Status)
			require.True(t, taskRun.PayloadProto.GetSkipPriorBackup())
			gotWaiting = append(gotWaiting, taskRun.PayloadProto.GetSchedulerInfo().GetWaitingCause().GetParallelTasksLimit())
		}
		require.Equal(t, statuses, gotStatuses)
		require.Equal(t, waiting, gotWaiting)
	}

	const pending, available, done = storepb.TaskRun_PENDING, storepb.TaskRun_AVAILABLE, storepb.TaskRun_DONE
	future := time.Now().Add(time.Hour)
	release := &storepb.Task{Source: &storepb.Task_Release{Release: "projects/project-a/releases/r1"}}
	createTaskRuns("project-a", []*time.Time{&future, nil, nil, nil, nil}, []*store.TaskMessage{
		{DatabaseName: new("scheduled"), Payload: &storepb.Task{}},
		{DatabaseName: new("sequential"), Payload: release},
		{DatabaseName: new("sequential"), Payload: release},
		{DatabaseName: new("db3"), Payload: &storepb.Task{}},
		{DatabaseName: new("db4"), Payload: &storepb.Task{}},
	})
	createTaskRuns("project-b", []*time.Time{nil, nil}, []*store.TaskMessage{
		{DatabaseName: new("db0"), Payload: &storepb.Task{}},
		{DatabaseName: new("db1"), Payload: &storepb.Task{}},
	})
	require.Equal(t, listTaskRuns("project-a")[0].ID, listTaskRuns("project-b")[0].ID)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := &Scheduler{store: s, bus: b}
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	requireTaskRuns("project-a",
		[]storepb.TaskRun_Status{pending, available, pending, available, pending},
		[]bool{false, false, false, false, true})
	requireTaskRuns("project-b", []storepb.TaskRun_Status{available, pending}, []bool{false, true})

	// Both slots are taken now, so the task run on the busy database waits on the limit too.
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	requireTaskRuns("project-a",
		[]storepb.TaskRun_Status{pending, available, pending, available, pending},
		[]bool{false, false, true, false, true})

	// Another cycle leaves the waiting task runs untouched.
	beforeA, beforeB := listTaskRuns("project-a"), listTaskRuns("project-b")
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	for i, taskRun := range listTaskRuns("project-a") {
		require.Equal(t, beforeA[i].UpdatedAt, taskRun.UpdatedAt)
	}
	for i, taskRun := range listTaskRuns("project-b") {
		require.Equal(t, beforeB[i].UpdatedAt, taskRun.UpdatedAt)
	}

	// A free slot promotes the waiting task run and clears its cause.
	_, err = s.UpdateTaskRunStatus(ctx, &store.TaskRunStatusPatch{
		ID:              beforeA[3].ID,
		ProjectID:       "project-a",
		Status:          done,
		AllowedStatuses: []storepb.TaskRun_Status{available},
	})
	require.NoError(t, err)
	require.NoError(t, scheduler.schedulePendingTaskRuns(ctx))
	requireTaskRuns("project-a",
		[]storepb.TaskRun_Status{pending, available, pending, done, available},
		[]bool{false, false, true, false, false})
	requireTaskRuns("project-b", []storepb.TaskRun_Status{available, pending}, []bool{false, true})
}

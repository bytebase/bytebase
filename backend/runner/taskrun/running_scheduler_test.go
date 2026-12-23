package taskrun

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCheckTaskDrift(t *testing.T) {
	prodEnv := "prod"
	stagingEnv := "staging"
	dbName := "mydb"

	tests := []struct {
		name        string
		task        *store.TaskMessage
		database    *store.DatabaseMessage
		wantErr     bool
		errContains string
	}{
		{
			name: "no drift",
			task: &store.TaskMessage{
				ProjectID:    "proj-1",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "prod",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-1",
				EffectiveEnvironmentID: &prodEnv,
			},
			wantErr: false,
		},
		{
			name: "project drift",
			task: &store.TaskMessage{
				ProjectID:    "proj-original",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "prod",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-other",
				EffectiveEnvironmentID: &prodEnv,
			},
			wantErr:     true,
			errContains: "project",
		},
		{
			name: "environment drift",
			task: &store.TaskMessage{
				ProjectID:    "proj-1",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "prod",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-1",
				EffectiveEnvironmentID: &stagingEnv,
			},
			wantErr:     true,
			errContains: "environment",
		},
		{
			name: "project and environment drift returns project error first",
			task: &store.TaskMessage{
				ProjectID:    "proj-original",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "prod",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-other",
				EffectiveEnvironmentID: &stagingEnv,
			},
			wantErr:     true,
			errContains: "project",
		},
		{
			name: "empty task environment skips env check",
			task: &store.TaskMessage{
				ProjectID:    "proj-1",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-1",
				EffectiveEnvironmentID: &stagingEnv,
			},
			wantErr: false,
		},
		{
			name: "nil effective environment skips env check",
			task: &store.TaskMessage{
				ProjectID:    "proj-1",
				InstanceID:   "inst-1",
				DatabaseName: &dbName,
				Environment:  "prod",
				Type:         storepb.Task_DATABASE_MIGRATE,
			},
			database: &store.DatabaseMessage{
				ProjectID:              "proj-1",
				EffectiveEnvironmentID: nil,
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkTaskDrift(tt.task, tt.database)
			if tt.wantErr {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.errContains)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateTaskFreshnessChecksInstanceArchival(t *testing.T) {
	ctx := context.Background()
	s := setupRolloutCreatorStore(ctx, t)
	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "freshness validation plan",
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
		Type:       storepb.Task_DATABASE_CREATE,
		Payload:    &storepb.Task{},
	}})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NoError(t, tx.Commit())

	scheduler := &Scheduler{store: s}
	// DATABASE_CREATE has no database target yet, but its target instance must
	// still be live for the task run to be allowed to start.
	require.NoError(t, scheduler.validateTaskFreshness(ctx, tasks[0]), "a live instance should pass freshness validation")

	// Seed a legacy state to keep freshness validation defensive for archived
	// DATABASE_CREATE tasks that have no database target yet.
	_, err = s.GetDB().ExecContext(ctx, `
		UPDATE instance SET deleted = TRUE WHERE resource_id = $1
	`, instanceID)
	require.NoError(t, err)
	err = scheduler.validateTaskFreshness(ctx, tasks[0])
	require.Error(t, err)
	require.Contains(t, err.Error(), "archived", "an archived instance must block a DATABASE_CREATE task from starting")
}

func TestScheduleRunningTaskRunsSkipsArchivedInstance(t *testing.T) {
	ctx := context.Background()
	s := setupRolloutCreatorStore(ctx, t)
	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "archived instance claim plan",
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
		Type:       storepb.Task_DATABASE_CREATE,
		Payload:    &storepb.Task{},
	}})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NoError(t, tx.Commit())
	require.NoError(t, s.CreatePendingTaskRuns(ctx, "", &store.TaskRunMessage{
		ProjectID: plan.ProjectID,
		TaskUID:   tasks[0].ID,
	}))
	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: plan.ProjectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	_, err = s.UpdateTaskRunStatus(ctx, &store.TaskRunStatusPatch{
		ID:              taskRuns[0].ID,
		ProjectID:       plan.ProjectID,
		Status:          storepb.TaskRun_AVAILABLE,
		AllowedStatuses: []storepb.TaskRun_Status{storepb.TaskRun_PENDING},
	})
	require.NoError(t, err)

	// Seed a legacy state that predates the archive precondition. New archive
	// requests reject AVAILABLE task runs, but claiming must remain defensive
	// for existing inconsistent rows.
	_, err = s.GetDB().ExecContext(ctx, `
		UPDATE instance SET deleted = TRUE WHERE resource_id = $1
	`, instanceID)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := &Scheduler{store: s, bus: b, profile: &config.Profile{ReplicaID: "replica-a"}}
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))

	taskRuns, err = s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: plan.ProjectID})
	require.NoError(t, err)
	require.Len(t, taskRuns, 1)
	require.Equal(t, storepb.TaskRun_AVAILABLE, taskRuns[0].Status, "an archived instance's available task run must not be claimed")
}

type executorFunc func(ctx, driverCtx context.Context, task *store.TaskMessage, taskRunUID int64) (*storepb.TaskRunResult, error)

func (f executorFunc) RunOnce(ctx, driverCtx context.Context, task *store.TaskMessage, taskRunUID int64) (*storepb.TaskRunResult, error) {
	return f(ctx, driverCtx, task, taskRunUID)
}

func TestCancelClaimedTaskRuns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := setupRolloutCreatorStore(ctx, t)
	db := s.GetDB()
	_, err := db.ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO task (id, project, plan_id, instance, environment, type) VALUES
			(101, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE'),
			(102, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE'),
			(103, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE');
		INSERT INTO task_run (id, project, task_id, attempt, status) VALUES
			(101, 'project-a', 101, 0, 'AVAILABLE'),
			(102, 'project-a', 102, 0, 'AVAILABLE'),
			(103, 'project-a', 103, 0, 'AVAILABLE');
	`)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := NewScheduler(s, b, nil, nil, &config.Profile{ReplicaID: "replica-a"}, nil)
	executed := make(chan int64, 3)
	scheduler.Register(storepb.Task_DATABASE_CREATE, executorFunc(func(_, driverCtx context.Context, _ *store.TaskMessage, taskRunUID int64) (*storepb.TaskRunResult, error) {
		executed <- taskRunUID
		<-driverCtx.Done()
		return nil, driverCtx.Err()
	}))

	claimed, err := s.ClaimAvailableTaskRuns(ctx, "replica-a", 100)
	require.NoError(t, err)
	require.Len(t, claimed, 3)

	// Claimed but not started: the cancel settles it, and the runner must skip it.
	require.NoError(t, s.BatchCancelTaskRuns(ctx, "project-a", []int64{101}))
	scheduler.executeTaskRun(ctx, "project-a", 101, 101)

	// Holding the rows keeps started_at unset, so a registered cancel function here
	// proves that it is registered first.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `SELECT 1 FROM task_run WHERE project = 'project-a' AND id IN (102, 103) FOR UPDATE`)
	require.NoError(t, err)
	startTaskRun := func(id int64) context.CancelFunc {
		scheduler.runs.Go(func() { scheduler.executeTaskRun(ctx, "project-a", id, id) })
		var cancelTaskRun context.CancelFunc
		require.Eventually(t, func() bool {
			v, _ := b.RunningTaskRunsCancelFunc.Load(bus.TaskRunRef{ProjectID: "project-a", ID: id})
			var ok bool
			cancelTaskRun, ok = v.(context.CancelFunc)
			return ok
		}, 10*time.Second, 10*time.Millisecond)
		return cancelTaskRun
	}
	cancelTaskRun := startTaskRun(102)
	// Canceled while started_at is being set: the executor must not run.
	startTaskRun(103)()
	require.NoError(t, tx.Commit())

	// Started: the store leaves it alone and the cancel function stops it.
	require.Equal(t, int64(102), <-executed)
	require.NoError(t, s.BatchCancelTaskRuns(ctx, "project-a", []int64{102}))
	started, err := s.GetTaskRunV1(ctx, &store.FindTaskRunMessage{ProjectID: "project-a", UIDs: &[]int64{102}})
	require.NoError(t, err)
	require.Equal(t, storepb.TaskRun_RUNNING, started.Status)
	require.NotNil(t, started.StartedAt)
	cancelTaskRun()
	scheduler.runs.Wait()

	require.Empty(t, executed, "a task run canceled before it started must not execute")
	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: "project-a"})
	require.NoError(t, err)
	require.Len(t, taskRuns, 3)
	for _, taskRun := range taskRuns {
		require.Equal(t, storepb.TaskRun_CANCELED, taskRun.Status)
	}
	require.Empty(t, b.PlanCompletionCheckChan)
	var deliveries int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM plan_webhook_delivery WHERE project = 'project-a'`).Scan(&deliveries))
	require.Zero(t, deliveries, "a canceled task run must not be reported as a pipeline failure")
}

func TestTaskRunsBeyondCapWaitForRoom(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := setupRolloutCreatorStore(ctx, t)
	const total = maxInFlightTaskRuns + 2
	_, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
	`)
	require.NoError(t, err)
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO task (id, project, plan_id, instance, environment, type)
			SELECT id, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE' FROM generate_series(1, $1::INT) id
	`, total)
	require.NoError(t, err)
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO task_run (id, project, task_id, attempt, status)
			SELECT id, 'project-a', id, 0, 'AVAILABLE' FROM task WHERE project = 'project-a'
	`)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := NewScheduler(s, b, nil, nil, &config.Profile{ReplicaID: "replica-a"}, nil)
	finish := make(chan struct{})
	scheduler.Register(storepb.Task_DATABASE_CREATE, executorFunc(func(ctx, _ context.Context, _ *store.TaskMessage, _ int64) (*storepb.TaskRunResult, error) {
		select {
		case <-finish:
			return &storepb.TaskRunResult{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))
	requireCounts := func(available, running, done int) {
		t.Helper()
		counts := map[storepb.TaskRun_Status]int{}
		taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: "project-a"})
		require.NoError(t, err)
		for _, taskRun := range taskRuns {
			counts[taskRun.Status]++
		}
		require.Equal(t, []int{available, running, done}, []int{
			counts[storepb.TaskRun_AVAILABLE], counts[storepb.TaskRun_RUNNING], counts[storepb.TaskRun_DONE],
		})
	}
	waitTickle := func() {
		t.Helper()
		select {
		case <-b.TaskRunRunningTickleChan:
		case <-ctx.Done():
			require.Fail(t, "a finished task run must wake the scheduler")
		}
	}

	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	requireCounts(2, maxInFlightTaskRuns, 0)
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	requireCounts(2, maxInFlightTaskRuns, 0)

	finish <- struct{}{}
	waitTickle()
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	requireCounts(1, maxInFlightTaskRuns, 1)

	close(finish)
	waitTickle()
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	scheduler.runs.Wait()
	requireCounts(0, 0, total)
	require.Zero(t, scheduler.inFlight.Load())
}

func TestTaskRunsFinishDespiteFailedWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := setupRolloutCreatorStore(ctx, t)
	// 101 and 102 execute; 103 fails before that because its task is unreadable.
	// The trigger rejects the first three final statuses; a rollback keeps nextval.
	_, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO plan_webhook_delivery (project, plan_id, event_type) VALUES ('project-a', 101, 'PIPELINE_FAILED');
		INSERT INTO task (id, project, plan_id, instance, environment, type, payload) VALUES
			(101, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE', '{}'),
			(102, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE', '{}'),
			(103, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_CREATE', '{"skipped": "invalid"}');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			SELECT id, project, id, 0, 'AVAILABLE' FROM task;
		CREATE SEQUENCE writes;
		CREATE FUNCTION reject_write() RETURNS trigger AS $$
		BEGIN
			IF nextval('writes') <= 3 THEN RAISE EXCEPTION 'unavailable'; END IF;
			RETURN NEW;
		END $$ LANGUAGE plpgsql;
		CREATE TRIGGER reject_write BEFORE UPDATE ON task_run
			FOR EACH ROW WHEN (NEW.status IN ('DONE', 'FAILED')) EXECUTE FUNCTION reject_write();
	`)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	scheduler := NewScheduler(s, b, nil, nil, &config.Profile{ReplicaID: "replica-a"}, nil)
	executed := make(chan int64, 10)
	scheduler.Register(storepb.Task_DATABASE_CREATE, executorFunc(func(_, _ context.Context, _ *store.TaskMessage, taskRunUID int64) (*storepb.TaskRunResult, error) {
		executed <- taskRunUID
		if taskRunUID == 102 {
			return nil, errors.New("syntax error near \xff\x00")
		}
		return &storepb.TaskRunResult{}, nil
	}))
	require.NoError(t, scheduler.scheduleRunningTaskRuns(ctx))
	scheduler.runs.Wait()

	require.Len(t, executed, 2, "saving again must not execute again")
	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: "project-a"})
	require.NoError(t, err)
	got := map[int64]string{}
	for _, taskRun := range taskRuns {
		detail, _, _ := strings.Cut(taskRun.ResultProto.Detail, ":")
		got[taskRun.ID] = taskRun.Status.String() + " " + detail
	}
	require.Equal(t, map[int64]string{
		101: "DONE ",
		102: `FAILED syntax error near \xff\x00`,
		103: "FAILED failed to get task",
	}, got)
}

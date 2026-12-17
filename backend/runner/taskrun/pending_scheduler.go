package taskrun

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// runPendingTaskRunsScheduler runs in a separate goroutine to schedule pending task runs.
func (s *Scheduler) runPendingTaskRunsScheduler(ctx context.Context, wg *sync.WaitGroup) {
	ticker := time.NewTicker(taskSchedulerInterval)
	defer ticker.Stop()
	defer wg.Done()
	slog.Debug(fmt.Sprintf("Pending task runs scheduler started and will run every %v", taskSchedulerInterval))
	for {
		tick := false
		select {
		case <-ticker.C:
			tick = true
		case <-s.bus.TaskRunPendingTickleChan:
		case <-ctx.Done():
			return
		}
		err := s.licenseService.CheckReplicaLimit(ctx)
		if s.shouldFailTaskRunsForHA(err, tick, time.Now()) {
			s.failTaskRunsForHA(ctx, err)
		}
		if err != nil {
			continue
		}
		if err := s.schedulePendingTaskRuns(ctx); err != nil {
			slog.Error("failed to schedule pending task runs", log.BBError(err))
		}
	}
}

// Only consecutive confirmed violations count toward the grace period.
// An unreadable policy pauses scheduling but must not fail queued work.
func (s *Scheduler) shouldFailTaskRunsForHA(err error, tick bool, now time.Time) bool {
	var limit *enterprise.ReplicaLimitError
	if !errors.As(err, &limit) {
		s.haFailSince = time.Time{}
		return false
	}
	if !tick {
		return false
	}
	if s.haFailSince.IsZero() {
		s.haFailSince = now
	}
	return now.Sub(s.haFailSince) >= haFailGracePeriod
}

func (s *Scheduler) schedulePendingTaskRuns(ctx context.Context) (err error) {
	startedAt := time.Now()
	result := productmetrics.ResultFailure
	defer func() {
		if r := recover(); r != nil {
			panicErr, ok := r.(error)
			if !ok {
				panicErr = errors.Errorf("%v", r)
			}
			err = errors.Wrap(panicErr, "pending task runs scheduler panic")
			slog.Error("Pending task runs scheduler PANIC RECOVER", log.BBError(err), log.BBStack("panic-stack"))
		}
		if !errors.Is(ctx.Err(), context.Canceled) && s.productMetrics != nil {
			s.productMetrics.RecordRunnerRun(productmetrics.RunnerTaskPending, result, time.Since(startedAt))
		}
	}()
	tx, err := s.store.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "failed to begin pending scheduler transaction")
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			slog.Error("Failed to rollback pending scheduler transaction", log.BBError(rollbackErr))
		}
	}()

	// Acquire cluster-wide mutex - only one replica runs at a time.
	acquired, err := store.TryAdvisoryXactLock(ctx, tx, store.AdvisoryLockKeyPendingScheduler)
	if err != nil {
		return errors.Wrapf(err, "failed to acquire pending scheduler advisory lock")
	}
	if !acquired {
		slog.Debug("Pending scheduler advisory lock held by another replica, skipping",
			slog.Duration("duration", time.Since(startedAt)),
		)
		result = productmetrics.ResultSkipped
		return nil
	}

	taskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Status: new([]storepb.TaskRun_Status{storepb.TaskRun_PENDING}),
	})
	if err != nil {
		return errors.Wrapf(err, "failed to list pending task runs")
	}

	// Build context once per cycle.
	sc, err := newSchedulingContext(ctx, s.store)
	if err != nil {
		return errors.Wrapf(err, "failed to create scheduling context")
	}

	var processingErr error
	for _, taskRun := range taskRuns {
		if err := s.schedulePendingTaskRun(ctx, taskRun, sc); err != nil {
			if processingErr == nil {
				processingErr = err
			}
			slog.Error("failed to schedule pending task run",
				slog.Int64("taskRunID", taskRun.ID),
				log.BBError(err),
			)
		}
	}

	if err := tx.Commit(); err != nil {
		return errors.Wrapf(err, "failed to commit pending scheduler transaction")
	}
	if processingErr != nil {
		return errors.Wrap(processingErr, "failed to process one or more pending task runs")
	}

	result = productmetrics.ResultSuccess
	return nil
}

func (s *Scheduler) schedulePendingTaskRun(ctx context.Context, taskRun *store.TaskRunMessage, sc *schedulingContext) error {
	// Check 1: RunAt time
	if taskRun.RunAt != nil && time.Now().Before(*taskRun.RunAt) {
		return nil
	}

	// Check 2: Project archival
	project, err := sc.getProject(ctx, s.store, taskRun.ProjectID)
	if err != nil {
		return err
	}
	if project.Deleted {
		return nil
	}

	// Check 3: Parallel task limit per rollout. It comes before the checks that read
	// the task and its instance, because it can hold back thousands of task runs.
	pk := planKey{projectID: taskRun.ProjectID, planID: taskRun.PlanUID}
	if !sc.checkParallelLimit(pk, int(project.Setting.GetParallelTasksPerRollout())) {
		s.storeParallelLimitCause(ctx, taskRun)
		return nil
	}

	task, err := s.store.GetTaskByID(ctx, taskRun.ProjectID, taskRun.TaskUID)
	if err != nil {
		return errors.Wrapf(err, "failed to get task")
	}
	if task == nil {
		return errors.Errorf("task %v not found", taskRun.TaskUID)
	}

	// Check 4: Instance archival. A pending task run must not be promoted to
	// AVAILABLE while its target instance is archived.
	instance, err := s.store.GetInstanceByResourceID(ctx, task.InstanceID)
	if err != nil {
		return errors.Wrapf(err, "failed to get instance")
	}
	if instance == nil {
		return errors.Errorf("instance %v not found", task.InstanceID)
	}
	if instance.Deleted {
		return nil
	}

	// Check 5: Database mutual exclusion (for sequential tasks)
	canProceed, _ := sc.checkDatabaseMutualExclusion(task)
	if !canProceed {
		return nil
	}

	// All checks passed - promote to AVAILABLE
	if err := s.promoteTaskRun(ctx, taskRun); err != nil {
		return err
	}
	sc.markPromoted(task)

	return nil
}

// storeParallelLimitCause records the cause once, when the task run starts to wait on
// the limit. ReportTime therefore stays at that first report.
func (s *Scheduler) storeParallelLimitCause(ctx context.Context, taskRun *store.TaskRunMessage) {
	if taskRun.PayloadProto.GetSchedulerInfo().GetWaitingCause().GetParallelTasksLimit() {
		return
	}
	if taskRun.PayloadProto == nil {
		taskRun.PayloadProto = &storepb.TaskRunPayload{}
	}
	taskRun.PayloadProto.SchedulerInfo = &storepb.SchedulerInfo{
		ReportTime: timestamppb.Now(),
		WaitingCause: &storepb.SchedulerInfo_WaitingCause{
			Cause: &storepb.SchedulerInfo_WaitingCause_ParallelTasksLimit{
				ParallelTasksLimit: true,
			},
		},
	}
	if err := s.store.UpdateTaskRunPayload(ctx, taskRun.ProjectID, taskRun.ID, taskRun.PayloadProto); err != nil {
		slog.Error("failed to store parallel limit cause", log.BBError(err))
	}
}

func (s *Scheduler) promoteTaskRun(ctx context.Context, taskRun *store.TaskRunMessage) error {
	if taskRun.PayloadProto.GetSchedulerInfo() != nil {
		taskRun.PayloadProto.SchedulerInfo = nil
		if err := s.store.UpdateTaskRunPayload(ctx, taskRun.ProjectID, taskRun.ID, taskRun.PayloadProto); err != nil {
			slog.Error("failed to clear scheduler info", log.BBError(err))
		}
	}

	if _, err := s.store.UpdateTaskRunStatus(ctx, &store.TaskRunStatusPatch{
		ID:        taskRun.ID,
		ProjectID: taskRun.ProjectID,
		Status:    storepb.TaskRun_AVAILABLE,
		AllowedStatuses: []storepb.TaskRun_Status{
			storepb.TaskRun_PENDING,
		},
	}); err != nil {
		if common.ErrorCode(err) == common.Conflict {
			return nil
		}
		return errors.Wrapf(err, "failed to update task run status to available")
	}

	// The task run is available now, which is the running scheduler's business,
	// not this one's.
	bus.Tickle(s.bus.TaskRunRunningTickleChan)

	return nil
}

// planKey identifies a plan by project and ID.
type planKey struct {
	projectID string
	planID    int64
}

// schedulingContext holds pre-fetched and indexed active task run data for a scheduling cycle.
type schedulingContext struct {
	// Pre-indexed active task runs (AVAILABLE + RUNNING)
	activeByDatabase  map[string]int64 // dbKey -> blocking taskID (first found)
	activeCountByPlan map[planKey]int  // (project, planID) -> active count

	projects map[string]*store.ProjectMessage

	// Tracks promotions this round
	promotedDBs    map[string]bool
	promotedCounts map[planKey]int
}

func newSchedulingContext(ctx context.Context, s *store.Store) (*schedulingContext, error) {
	activeTaskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Status: new([]storepb.TaskRun_Status{storepb.TaskRun_AVAILABLE, storepb.TaskRun_RUNNING}),
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list active task runs")
	}

	sc := &schedulingContext{
		activeByDatabase:  make(map[string]int64),
		activeCountByPlan: make(map[planKey]int),
		projects:          make(map[string]*store.ProjectMessage),
		promotedDBs:       make(map[string]bool),
		promotedCounts:    make(map[planKey]int),
	}

	if len(activeTaskRuns) == 0 {
		return sc, nil
	}

	// Group task run task UIDs by project for correct project-scoped lookups.
	taskIDsByProject := make(map[string][]int64)
	for _, tr := range activeTaskRuns {
		taskIDsByProject[tr.ProjectID] = append(taskIDsByProject[tr.ProjectID], tr.TaskUID)
	}

	// Batch fetch tasks per project.
	type taskKey struct {
		projectID string
		id        int64
	}
	taskByKey := make(map[taskKey]*store.TaskMessage)
	for projectID, ids := range taskIDsByProject {
		tasks, err := s.ListTasks(ctx, &store.TaskFind{ProjectID: projectID, IDs: &ids})
		if err != nil {
			return nil, errors.Wrapf(err, "failed to list tasks for project %s", projectID)
		}
		for _, t := range tasks {
			taskByKey[taskKey{projectID: t.ProjectID, id: t.ID}] = t
		}
	}

	// Build indexes
	for _, tr := range activeTaskRuns {
		task := taskByKey[taskKey{projectID: tr.ProjectID, id: tr.TaskUID}]
		if task == nil {
			continue
		}
		sc.activeCountByPlan[planKey{projectID: task.ProjectID, planID: task.PlanID}]++

		if task.DatabaseName != nil && isSequentialTask(task) {
			dbKey := getDatabaseKey(task.InstanceID, *task.DatabaseName)
			if _, exists := sc.activeByDatabase[dbKey]; !exists {
				sc.activeByDatabase[dbKey] = task.ID
			}
		}
	}

	return sc, nil
}

// getProject reads each project once per cycle.
func (sc *schedulingContext) getProject(ctx context.Context, s *store.Store, projectID string) (*store.ProjectMessage, error) {
	if project, ok := sc.projects[projectID]; ok {
		return project, nil
	}
	project, err := s.GetProjectByResourceID(ctx, projectID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get project")
	}
	if project == nil {
		return nil, errors.Errorf("project %v not found", projectID)
	}
	sc.projects[projectID] = project
	return project, nil
}

func (sc *schedulingContext) checkDatabaseMutualExclusion(task *store.TaskMessage) (canProceed bool, blockingTaskID *int64) {
	if task.DatabaseName == nil || !isSequentialTask(task) {
		return true, nil
	}

	dbKey := getDatabaseKey(task.InstanceID, *task.DatabaseName)

	// Check in-memory tracking (promoted this round)
	if sc.promotedDBs[dbKey] {
		return false, nil
	}

	// Check pre-fetched active tasks
	if blockingID, exists := sc.activeByDatabase[dbKey]; exists {
		return false, &blockingID
	}

	return true, nil
}

func (sc *schedulingContext) checkParallelLimit(pk planKey, maxParallel int) bool {
	if maxParallel <= 0 {
		return true // no limit
	}
	currentCount := sc.activeCountByPlan[pk] + sc.promotedCounts[pk]
	return currentCount < maxParallel
}

func (sc *schedulingContext) markPromoted(task *store.TaskMessage) {
	if task.DatabaseName != nil && isSequentialTask(task) {
		sc.promotedDBs[getDatabaseKey(task.InstanceID, *task.DatabaseName)] = true
	}
	sc.promotedCounts[planKey{projectID: task.ProjectID, planID: task.PlanID}]++
}

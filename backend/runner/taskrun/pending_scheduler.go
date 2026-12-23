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

	if err := s.store.SetTaskRunsSchedulerInfo(ctx, sc.waiting, &storepb.SchedulerInfo{
		ReportTime: timestamppb.Now(),
		WaitingCause: &storepb.SchedulerInfo_WaitingCause{
			Cause: &storepb.SchedulerInfo_WaitingCause_ParallelTasksLimit{
				ParallelTasksLimit: true,
			},
		},
	}); err != nil {
		slog.Error("failed to store parallel limit cause", log.BBError(err))
	}
	if err := s.store.PromoteTaskRuns(ctx, sc.promoted); err != nil {
		return err
	}
	if len(sc.promoted) > 0 {
		bus.Tickle(s.bus.TaskRunRunningTickleChan)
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

// schedulePendingTaskRun decides whether the task run is promoted this cycle.
func (s *Scheduler) schedulePendingTaskRun(ctx context.Context, taskRun *store.TaskRunMessage, sc *schedulingContext) error {
	if taskRun.RunAt != nil && time.Now().Before(*taskRun.RunAt) {
		return nil
	}

	// A pending task run must not be promoted while its project or target
	// instance is archived.
	project, err := sc.getProject(ctx, s.store, taskRun.ProjectID)
	if err != nil {
		return err
	}
	if project.Deleted || taskRun.InstanceDeleted {
		return nil
	}

	limit := int(project.Setting.GetParallelTasksPerRollout())
	if limit > 0 && sc.activeCounts[getPlanKey(taskRun)] >= limit {
		// Record the cause once, so ReportTime stays at when the wait started.
		if !taskRun.PayloadProto.GetSchedulerInfo().GetWaitingCause().GetParallelTasksLimit() {
			sc.waiting = append(sc.waiting, taskRun)
		}
		return nil
	}

	if isSequentialTaskRun(taskRun) && sc.busyDatabases[getDatabaseKey(taskRun.InstanceID, *taskRun.DatabaseName)] {
		return nil
	}

	sc.promoted = append(sc.promoted, taskRun)
	sc.addActive(taskRun)
	return nil
}

// planKey identifies a plan by project and ID.
type planKey struct {
	projectID string
	planID    int64
}

func getPlanKey(taskRun *store.TaskRunMessage) planKey {
	return planKey{projectID: taskRun.ProjectID, planID: taskRun.PlanUID}
}

// isSequentialTaskRun reports whether the task run must not share its database
// with another sequential one. Only releases are, to keep schema changes ordered.
func isSequentialTaskRun(taskRun *store.TaskRunMessage) bool {
	return taskRun.Release != "" && taskRun.DatabaseName != nil
}

// schedulingContext holds the state of one scheduling cycle.
type schedulingContext struct {
	projects map[string]*store.ProjectMessage

	// Active task runs: AVAILABLE, RUNNING, or promoted this cycle.
	busyDatabases map[string]bool
	activeCounts  map[planKey]int

	promoted []*store.TaskRunMessage
	waiting  []*store.TaskRunMessage
}

func newSchedulingContext(ctx context.Context, s *store.Store) (*schedulingContext, error) {
	activeTaskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Status: new([]storepb.TaskRun_Status{storepb.TaskRun_AVAILABLE, storepb.TaskRun_RUNNING}),
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list active task runs")
	}

	sc := &schedulingContext{
		projects:      make(map[string]*store.ProjectMessage),
		busyDatabases: make(map[string]bool),
		activeCounts:  make(map[planKey]int),
	}
	for _, taskRun := range activeTaskRuns {
		sc.addActive(taskRun)
	}
	return sc, nil
}

func (sc *schedulingContext) addActive(taskRun *store.TaskRunMessage) {
	sc.activeCounts[getPlanKey(taskRun)]++
	if isSequentialTaskRun(taskRun) {
		sc.busyDatabases[getDatabaseKey(taskRun.InstanceID, *taskRun.DatabaseName)] = true
	}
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

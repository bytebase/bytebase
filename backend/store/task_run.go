package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// TaskRunMessage is message for task run.
type TaskRunMessage struct {
	TaskUID      int64
	Environment  string // Refer to the task's environment.
	PlanUID      int64
	Status       storepb.TaskRun_Status
	ResultProto  *storepb.TaskRunResult
	PayloadProto *storepb.TaskRunPayload

	// Output only.
	ID           int64
	CreatorEmail string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ProjectID    string
	StartedAt    *time.Time
	RunAt        *time.Time
	// The task's target, and its release when it runs one.
	InstanceID      string
	InstanceDeleted bool
	DatabaseName    *string
	Release         string
}

// FindTaskRunMessage is the message for finding task runs.
type FindTaskRunMessage struct {
	// Workspace filters task runs by the parent project's workspace.
	// Empty string skips filtering (for cross-workspace queries like runners).
	Workspace   string
	UID         *int64
	UIDs        *[]int64
	ProjectID   string // Empty string skips filtering for cross-project queries like runners.
	TaskUID     *int64
	Environment *string
	PlanUID     *int64
	Status      *[]storepb.TaskRun_Status

	Limit  *int
	Offset *int
}

// TaskRunStatusPatch is the API message for patching a task run.
type TaskRunStatusPatch struct {
	ID        int64
	ProjectID string

	Status          storepb.TaskRun_Status
	AllowedStatuses []storepb.TaskRun_Status
	ResultProto     *storepb.TaskRunResult
}

// ListTaskRuns lists task runs.
func (s *Store) ListTaskRuns(ctx context.Context, find *FindTaskRunMessage) ([]*TaskRunMessage, error) {
	if find.ProjectID == "" && (find.UID != nil || find.UIDs != nil || find.TaskUID != nil || find.Environment != nil || find.PlanUID != nil) {
		return nil, errors.Errorf("project ID is required for scoped task run filters")
	}

	where := qb.Q()
	if find.ProjectID != "" {
		where.And("task_run.project = ?", find.ProjectID)
	}
	if find.Workspace != "" {
		where.And("task_run.project IN (SELECT resource_id FROM project WHERE workspace = ?)", find.Workspace)
	}
	if v := find.UID; v != nil {
		where.And("task_run.id = ?", *v)
	}
	if v := find.UIDs; v != nil {
		where.And("task_run.id = ANY(?)", *v)
	}
	if v := find.TaskUID; v != nil {
		where.And("task_run.task_id = ?", *v)
	}
	if v := find.Environment; v != nil {
		where.And("task.environment = ?", *v)
	}
	if v := find.PlanUID; v != nil {
		where.And("task.plan_id = ?", *v)
	}
	if v := find.Status; v != nil {
		var statusStrings []string
		for _, status := range *v {
			statusStrings = append(statusStrings, status.String())
		}
		where.And("task_run.status = ANY(?)", statusStrings)
	}

	q := qb.Q().Space(`
		SELECT
			task_run.id,
			task_run.creator,
			task_run.created_at,
			task_run.updated_at,
			task_run.task_id,
			task_run.status,
			task_run.started_at,
			task_run.run_at,
			task_run.result,
			task_run.payload,
			task.plan_id,
			task.environment,
			task_run.project,
			task.instance,
			instance.deleted,
			task.db_name,
			COALESCE(task.payload->>'release', '')
		FROM task_run
		JOIN task ON task.project = task_run.project AND task.id = task_run.task_id
		JOIN instance ON instance.resource_id = task.instance
	`)
	if where.Len() > 0 {
		q.Space("WHERE ?", where)
	}

	// (project, id) is the primary key, so the order is total for the
	// cross-project runner lists as well as the offset-paginated API list.
	q.Space("ORDER BY task_run.project ASC, task_run.id ASC")
	if v := find.Limit; v != nil {
		q.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		q.Space("OFFSET ?", *v)
	}

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var taskRuns []*TaskRunMessage
	for rows.Next() {
		var taskRun TaskRunMessage
		var startedAt, runAt sql.NullTime
		var creatorEmail sql.NullString
		var statusString string
		var resultJSON, payloadJSON string
		if err := rows.Scan(
			&taskRun.ID,
			&creatorEmail,
			&taskRun.CreatedAt,
			&taskRun.UpdatedAt,
			&taskRun.TaskUID,
			&statusString,
			&startedAt,
			&runAt,
			&resultJSON,
			&payloadJSON,
			&taskRun.PlanUID,
			&taskRun.Environment,
			&taskRun.ProjectID,
			&taskRun.InstanceID,
			&taskRun.InstanceDeleted,
			&taskRun.DatabaseName,
			&taskRun.Release,
		); err != nil {
			return nil, err
		}
		if creatorEmail.Valid {
			taskRun.CreatorEmail = creatorEmail.String
		}
		if statusValue, ok := storepb.TaskRun_Status_value[statusString]; ok {
			taskRun.Status = storepb.TaskRun_Status(statusValue)
		} else {
			return nil, errors.Errorf("invalid task run status string: %s", statusString)
		}

		if startedAt.Valid {
			taskRun.StartedAt = &startedAt.Time
		}
		if runAt.Valid {
			taskRun.RunAt = &runAt.Time
		}
		var resultProto storepb.TaskRunResult
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(resultJSON), &resultProto); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal task run result: %s", resultJSON)
		}
		taskRun.ResultProto = &resultProto
		var payloadProto storepb.TaskRunPayload
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payloadJSON), &payloadProto); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal task run payload: %s", payloadJSON)
		}
		taskRun.PayloadProto = &payloadProto

		taskRuns = append(taskRuns, &taskRun)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return taskRuns, nil
}

// GetTaskRunV1 gets a task run.
func (s *Store) GetTaskRunV1(ctx context.Context, find *FindTaskRunMessage) (*TaskRunMessage, error) {
	taskRuns, err := s.ListTaskRuns(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(taskRuns) == 0 {
		return nil, nil
	}
	if len(taskRuns) > 1 {
		return nil, errors.Errorf("expected to get one task run, but got %d", len(taskRuns))
	}
	return taskRuns[0], nil
}

// UpdateTaskRunStatus updates task run status.
func (s *Store) UpdateTaskRunStatus(ctx context.Context, patch *TaskRunStatusPatch) (*TaskRunMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to begin tx")
	}
	defer tx.Rollback()

	taskRun, err := s.patchTaskRunStatusImpl(ctx, tx, patch)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to update task run")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrapf(err, "failed to commit tx")
	}
	return taskRun, nil
}

// ClaimedTaskRun represents a claimed task run with its task UID.
type ClaimedTaskRun struct {
	TaskRunUID int64
	TaskUID    int64
	ProjectID  string
}

// ClaimAvailableTaskRuns atomically claims up to limit AVAILABLE task runs, oldest first, by updating
// them to RUNNING and returns the claimed task run and task UIDs.
// Uses FOR UPDATE SKIP LOCKED to allow concurrent schedulers to claim different tasks.
func (s *Store) ClaimAvailableTaskRuns(ctx context.Context, replicaID string, limit int) ([]*ClaimedTaskRun, error) {
	// The CTE is evaluated once. A nested loop can rescan an IN subquery for every
	// row, and each scan skips the rows already updated, so it claims past the limit.
	q := qb.Q().Space(`
		WITH claimable AS MATERIALIZED (
			SELECT task_run.project, task_run.id
			FROM task_run
			JOIN project ON project.resource_id = task_run.project
			JOIN task ON task.project = task_run.project AND task.id = task_run.task_id
			JOIN instance ON instance.resource_id = task.instance
			WHERE task_run.status = ? AND project.deleted = FALSE AND instance.deleted = FALSE
			ORDER BY task_run.created_at, task_run.project, task_run.id
			LIMIT ?
			FOR UPDATE OF task_run SKIP LOCKED
		)
		UPDATE task_run
		SET status = ?, updated_at = now(), replica_id = ?
		FROM claimable
		WHERE task_run.project = claimable.project AND task_run.id = claimable.id
		RETURNING task_run.id, task_run.task_id, task_run.project
	`, storepb.TaskRun_AVAILABLE.String(), limit, storepb.TaskRun_RUNNING.String(), replicaID)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to claim task runs")
	}
	defer rows.Close()

	var claimed []*ClaimedTaskRun
	for rows.Next() {
		var c ClaimedTaskRun
		if err := rows.Scan(&c.TaskRunUID, &c.TaskUID, &c.ProjectID); err != nil {
			return nil, err
		}
		claimed = append(claimed, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return claimed, nil
}

// UpdateTaskRunStartAt marks a claimed task run as started. It returns a Conflict
// error if the task run is no longer RUNNING, in which case it must not execute.
func (s *Store) UpdateTaskRunStartAt(ctx context.Context, projectID string, taskRunID int64) error {
	q := qb.Q().Space(`
		UPDATE task_run
		SET started_at = now(), updated_at = now()
		WHERE id = ? AND project = ? AND status = ?
	`, taskRunID, projectID, storepb.TaskRun_RUNNING.String())

	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return errors.Wrapf(err, "failed to update task run start at")
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrapf(err, "failed to get affected task run count")
	}
	if rowsAffected == 0 {
		return common.Errorf(common.Conflict, "task run %d in project %s is not running", taskRunID, projectID)
	}
	return nil
}

// CreatePendingTaskRuns creates pending task runs.
// This operation is idempotent and safe for concurrent calls:
// - Excludes skipped tasks and tasks that already have active (PENDING/RUNNING/DONE) task runs
// - Uses ON CONFLICT DO NOTHING to handle race conditions where two requests try to create the same task run
// - The unique constraint on (task_id, attempt) ensures no duplicates
func (s *Store) CreatePendingTaskRuns(ctx context.Context, creator string, creates ...*TaskRunMessage) error {
	if len(creates) == 0 {
		return nil
	}
	projectID := creates[0].ProjectID
	for _, create := range creates[1:] {
		if create.ProjectID != projectID {
			return common.Errorf(common.Invalid, "all task runs in a batch must belong to the same project")
		}
	}

	var taskUIDs []int64
	var runAts []*time.Time
	var projects []string
	for _, create := range creates {
		taskUIDs = append(taskUIDs, create.TaskUID)
		runAts = append(runAts, create.RunAt)
		projects = append(projects, create.ProjectID)
	}

	// Convert empty string to NULL for system-created task runs
	var creatorPtr any
	if creator == "" {
		creatorPtr = nil
	} else {
		creatorPtr = creator
	}

	// Serialize payload from the first create (all creates in a batch share the same payload).
	payloadStr := "{}"
	if len(creates) > 0 && creates[0].PayloadProto != nil {
		payloadBytes, err := protojson.Marshal(creates[0].PayloadProto)
		if err != nil {
			return errors.Wrapf(err, "failed to marshal task run payload")
		}
		if s := string(payloadBytes); s != "" {
			payloadStr = s
		}
	}
	instanceIDs, err := s.listTaskRunCreationInstances(ctx, projects, taskUIDs)
	if err != nil {
		return err
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "failed to begin tx")
	}
	defer tx.Rollback()
	lockQ := qb.Q().Space(`
		SELECT task.project, task.id, task.instance
		FROM (
			SELECT
				unnest(CAST(? AS TEXT[])) AS project,
				unnest(CAST(? AS BIGINT[])) AS task_id
		) requested_tasks
		JOIN task ON task.project = requested_tasks.project AND task.id = requested_tasks.task_id
		ORDER BY task.project, task.id
		FOR UPDATE OF task`, projects, taskUIDs)
	lockQuery, lockArgs, err := lockQ.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build task lock sql")
	}
	lockedTaskCount := 0
	lockedInstanceIDs := make([]string, 0, len(instanceIDs))
	if err := func() error {
		rows, err := tx.QueryContext(ctx, lockQuery, lockArgs...)
		if err != nil {
			return errors.Wrapf(err, "failed to lock tasks")
		}
		defer rows.Close()
		for rows.Next() {
			var lockedProjectID string
			var lockedTaskUID int64
			var lockedInstanceID string
			if err := rows.Scan(&lockedProjectID, &lockedTaskUID, &lockedInstanceID); err != nil {
				return errors.Wrapf(err, "failed to scan locked task")
			}
			if !slices.Contains(instanceIDs, lockedInstanceID) {
				return common.Errorf(common.Conflict, "task %s/%d changed to instance %s; retry", lockedProjectID, lockedTaskUID, lockedInstanceID)
			}
			lockedInstanceIDs = append(lockedInstanceIDs, lockedInstanceID)
			lockedTaskCount++
		}
		if err := rows.Err(); err != nil {
			return errors.Wrapf(err, "failed to read locked tasks")
		}
		return nil
	}(); err != nil {
		return err
	}
	if lockedTaskCount == 0 {
		return nil
	}
	// task.instance references instance, so every locked instance exists.
	var archivedInstanceID string
	switch err := tx.QueryRowContext(ctx, `
		SELECT resource_id FROM instance
		WHERE resource_id = ANY($1) AND deleted
		ORDER BY resource_id
		LIMIT 1
	`, lockedInstanceIDs).Scan(&archivedInstanceID); {
	case err == nil:
		return common.Errorf(common.Conflict, "instance %s is archived", archivedInstanceID)
	case !errors.Is(err, sql.ErrNoRows):
		return errors.Wrap(err, "failed to check the instances of the tasks")
	}

	// nextProjectID locks the project row to serialize ID allocation.
	baseID, err := nextProjectID(ctx, tx, "task_run", projectID)
	if err != nil {
		return err
	}

	// Assign per-project IDs, filter existing task runs, and insert new pending runs.
	q := qb.Q().Space(`
		WITH requested_tasks AS (
			SELECT
				tasks.project,
				tasks.task_id,
				tasks.run_at
			FROM (
				SELECT
					unnest(CAST(? AS TEXT[])) AS project,
					unnest(CAST(? AS BIGINT[])) AS task_id,
					unnest(CAST(? AS TIMESTAMPTZ[])) AS run_at
			) tasks
			JOIN task ON task.project = tasks.project AND task.id = tasks.task_id
			WHERE (task.payload->>'skipped')::BOOLEAN IS NOT TRUE
		), candidates AS (
			SELECT
				(ROW_NUMBER() OVER ()) + ? - 1 AS new_id,
				tasks.project,
				tasks.task_id,
				tasks.run_at
			FROM requested_tasks tasks
			WHERE NOT EXISTS (
				SELECT 1 FROM task_run
				WHERE task_run.task_id = tasks.task_id
				AND task_run.project = tasks.project
				AND task_run.status IN (?, ?, ?, ?)
			)
		)
		INSERT INTO task_run (
			id,
			creator,
			project,
			task_id,
			run_at,
			attempt,
			status,
			payload
		)
		SELECT
			candidates.new_id,
			?,
			candidates.project,
			candidates.task_id,
			candidates.run_at,
			COALESCE((SELECT MAX(attempt) + 1 FROM task_run WHERE task_run.task_id = candidates.task_id AND task_run.project = candidates.project), 0),
			?,
			?
		FROM candidates
		ON CONFLICT (project, task_id, attempt) DO NOTHING
	`, projects, taskUIDs, runAts, baseID,
		storepb.TaskRun_PENDING.String(), storepb.TaskRun_AVAILABLE.String(), storepb.TaskRun_RUNNING.String(), storepb.TaskRun_DONE.String(),
		creatorPtr, storepb.TaskRun_PENDING.String(), payloadStr)

	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to create pending task runs")
	}

	if err := tx.Commit(); err != nil {
		return errors.Wrapf(err, "failed to commit tx")
	}

	return nil
}

func (s *Store) listTaskRunCreationInstances(ctx context.Context, projects []string, taskUIDs []int64) ([]string, error) {
	q := qb.Q().Space(`
		SELECT DISTINCT task.instance
		FROM (
			SELECT
				unnest(CAST(? AS TEXT[])) AS project,
				unnest(CAST(? AS BIGINT[])) AS task_id
		) requested_tasks
		JOIN task ON task.project = requested_tasks.project AND task.id = requested_tasks.task_id
		ORDER BY task.instance
	`, projects, taskUIDs)
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build task run instance query")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list task run instances")
	}
	defer rows.Close()
	var instanceIDs []string
	for rows.Next() {
		var instanceID string
		if err := rows.Scan(&instanceID); err != nil {
			return nil, errors.Wrap(err, "failed to scan task run instance")
		}
		instanceIDs = append(instanceIDs, instanceID)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read task run instances")
	}
	return instanceIDs, nil
}

// patchTaskRunStatusImpl updates a taskRun status. Returns the new state of the taskRun after update.
func (*Store) patchTaskRunStatusImpl(ctx context.Context, txn *sql.Tx, patch *TaskRunStatusPatch) (*TaskRunMessage, error) {
	set := qb.Q()

	set.Comma("updated_at = ?, status = ?", time.Now(), patch.Status.String())

	if v := patch.ResultProto; v != nil {
		resultBytes, err := protojson.Marshal(v)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to marshal task run result")
		}
		result := string(resultBytes)
		if result == "" {
			result = "{}"
		}
		set.Comma("result = ?", result)
	}

	q := qb.Q().Space("UPDATE task_run SET ?", set).
		Space("WHERE id = ? AND project = ?", patch.ID, patch.ProjectID)

	if len(patch.AllowedStatuses) > 0 {
		var statusStrings []string
		for _, status := range patch.AllowedStatuses {
			statusStrings = append(statusStrings, status.String())
		}
		q.Space("AND status = ANY(?)", statusStrings)
	}

	q.Space("RETURNING id, creator, created_at, updated_at, task_id, status, result")

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var taskRun TaskRunMessage
	var creatorEmail sql.NullString
	var statusString string
	var resultJSON string
	if err := txn.QueryRowContext(ctx, query, args...).Scan(
		&taskRun.ID,
		&creatorEmail,
		&taskRun.CreatedAt,
		&taskRun.UpdatedAt,
		&taskRun.TaskUID,
		&statusString,
		&resultJSON,
	); err != nil {
		if err == sql.ErrNoRows {
			if len(patch.AllowedStatuses) > 0 {
				return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("task run %d status changed", patch.ID)}
			}
			return nil, &common.Error{Code: common.NotFound, Err: errors.Errorf("project ID not found: %d", patch.ID)}
		}
		return nil, err
	}
	if creatorEmail.Valid {
		taskRun.CreatorEmail = creatorEmail.String
	}
	if statusValue, ok := storepb.TaskRun_Status_value[statusString]; ok {
		taskRun.Status = storepb.TaskRun_Status(statusValue)
	} else {
		return nil, errors.Errorf("invalid task run status string: %s", statusString)
	}
	var resultProto storepb.TaskRunResult
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(resultJSON), &resultProto); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal task run result: %s", resultJSON)
	}
	taskRun.ResultProto = &resultProto
	return &taskRun, nil
}

// BatchCancelTaskRuns updates task runs that have not started to CANCELED. That
// includes RUNNING ones without started_at: a replica claimed them but has not
// begun executing. Started ones are left for their replica to cancel.
func (s *Store) BatchCancelTaskRuns(ctx context.Context, projectID string, taskRunIDs []int64) error {
	if len(taskRunIDs) == 0 {
		return nil
	}
	q := qb.Q().Space(`
		UPDATE task_run
		SET status = ?, updated_at = now()
		WHERE id = ANY(?) AND project = ?
		AND (status IN (?, ?) OR (status = ? AND started_at IS NULL))
	`, storepb.TaskRun_CANCELED.String(), taskRunIDs, projectID,
		storepb.TaskRun_PENDING.String(), storepb.TaskRun_AVAILABLE.String(), storepb.TaskRun_RUNNING.String())

	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return nil
}

// FailStaleTaskRuns marks RUNNING task runs as FAILED if their replica is dead.
// A replica is considered dead if:
// 1. Its replica_id is not in the replica_heartbeat table, OR
// 2. Its last_heartbeat is older than the staleness threshold
// Returns the number of task runs marked as failed.
func (s *Store) FailStaleTaskRuns(ctx context.Context, stalenessThreshold time.Duration) (int64, error) {
	q := qb.Q().Space(`
		UPDATE task_run
		SET status = ?,
		    result = '{"detail": "Task run abandoned: owning replica stopped responding"}',
		    updated_at = now()
		WHERE status = ?
		  AND replica_id IS NOT NULL
		  AND NOT EXISTS (
		    SELECT 1 FROM replica_heartbeat rh
		    WHERE rh.replica_id = task_run.replica_id
		      AND rh.last_heartbeat >= now() - ?::INTERVAL
		  )
	`, storepb.TaskRun_FAILED.String(), storepb.TaskRun_RUNNING.String(), stalenessThreshold.String())

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, errors.Wrapf(err, "failed to build sql")
	}

	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrapf(err, "failed to fail stale task runs")
	}
	return result.RowsAffected()
}

// PromoteTaskRuns makes pending task runs available and clears why they waited.
func (s *Store) PromoteTaskRuns(ctx context.Context, taskRuns []*TaskRunMessage) error {
	_, err := s.updateTaskRunsInStatus(ctx, taskRuns, []storepb.TaskRun_Status{storepb.TaskRun_PENDING},
		qb.Q().Space("status = ?, payload = payload - 'schedulerInfo'", storepb.TaskRun_AVAILABLE.String()))
	return err
}

// SetTaskRunsSchedulerInfo records why pending task runs are waiting.
func (s *Store) SetTaskRunsSchedulerInfo(ctx context.Context, taskRuns []*TaskRunMessage, info *storepb.SchedulerInfo) error {
	payload, err := protojson.Marshal(&storepb.TaskRunPayload{SchedulerInfo: info})
	if err != nil {
		return errors.Wrapf(err, "failed to marshal task run payload")
	}
	_, err = s.updateTaskRunsInStatus(ctx, taskRuns, []storepb.TaskRun_Status{storepb.TaskRun_PENDING},
		qb.Q().Space("payload = payload || ?::JSONB", string(payload)))
	return err
}

// FailWaitingTaskRuns fails the task runs that no replica has claimed yet, and
// returns those it failed.
func (s *Store) FailWaitingTaskRuns(ctx context.Context, taskRuns []*TaskRunMessage, result *storepb.TaskRunResult) ([]*TaskRunMessage, error) {
	resultBytes, err := protojson.Marshal(result)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal task run result")
	}
	return s.updateTaskRunsInStatus(ctx, taskRuns, []storepb.TaskRun_Status{storepb.TaskRun_PENDING, storepb.TaskRun_AVAILABLE},
		qb.Q().Space("status = ?, result = ?", storepb.TaskRun_FAILED.String(), string(resultBytes)))
}

// updateTaskRunsInStatus skips task runs that have left the statuses, and returns
// those it updated. SKIP LOCKED also leaves out those being canceled, so a batch
// never waits on, or deadlocks with, a batch cancel.
func (s *Store) updateTaskRunsInStatus(ctx context.Context, taskRuns []*TaskRunMessage, statuses []storepb.TaskRun_Status, set *qb.Query) ([]*TaskRunMessage, error) {
	if len(taskRuns) == 0 {
		return nil, nil
	}
	type taskRunKey struct {
		projectID string
		id        int64
	}
	var projects, statusStrings []string
	var ids []int64
	for _, taskRun := range taskRuns {
		projects = append(projects, taskRun.ProjectID)
		ids = append(ids, taskRun.ID)
	}
	for _, status := range statuses {
		statusStrings = append(statusStrings, status.String())
	}
	query, args, err := qb.Q().Space(`
		UPDATE task_run
		SET updated_at = now(), ?
		WHERE (project, id) IN (
			SELECT project, id FROM task_run
			WHERE (project, id) IN (SELECT * FROM unnest(?::TEXT[], ?::BIGINT[])) AND status = ANY(?)
			ORDER BY project, id
			FOR UPDATE SKIP LOCKED
		)
		RETURNING project, id
	`, set, projects, ids, statusStrings).ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to update task runs")
	}
	defer rows.Close()
	updatedKeys := map[taskRunKey]bool{}
	for rows.Next() {
		var key taskRunKey
		if err := rows.Scan(&key.projectID, &key.id); err != nil {
			return nil, errors.Wrapf(err, "failed to scan updated task run")
		}
		updatedKeys[key] = true
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to update task runs")
	}
	var updated []*TaskRunMessage
	for _, taskRun := range taskRuns {
		if updatedKeys[taskRunKey{taskRun.ProjectID, taskRun.ID}] {
			updated = append(updated, taskRun)
		}
	}
	return updated, nil
}

package store

import (
	"context"
	"log/slog"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// commandLogPurgeBatchSize is how many entries one transaction deletes.
const commandLogPurgeBatchSize = 10000

type TaskRunLog struct {
	T       time.Time
	Payload *storepb.TaskRunLog
}

// TaskRunKey identifies a task run.
type TaskRunKey struct {
	ProjectID string
	UID       int64
}

func (s *Store) CreateTaskRunLogS(ctx context.Context, projectID string, taskRunUID int64, t time.Time, replicaID string, e *storepb.TaskRunLog) {
	if err := s.CreateTaskRunLog(ctx, projectID, taskRunUID, t, replicaID, e); err != nil {
		slog.Error("failed to create task run log", log.BBError(err))
	}
}

func (s *Store) CreateTaskRunLog(ctx context.Context, projectID string, taskRunUID int64, t time.Time, replicaID string, e *storepb.TaskRunLog) error {
	e.ReplicaId = replicaID
	p, err := protojson.Marshal(e)
	if err != nil {
		return errors.Wrapf(err, "failed to marshal task run log")
	}

	q := qb.Q().Space(`
		INSERT INTO task_run_log (
			project,
			task_run_id,
			created_at,
			payload
		) VALUES (
			?,
			?,
			?,
			?
		)
	`, projectID, taskRunUID, t, p)

	sql, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	if _, err := s.GetDB().ExecContext(ctx, sql, args...); err != nil {
		return errors.Wrapf(err, "failed to create task run log")
	}
	return nil
}

func (s *Store) ListTaskRunLogs(ctx context.Context, projectID string, taskRunUID int64) ([]*TaskRunLog, error) {
	// created_at can tie across entries (no per-row sequence exists); ctid
	// breaks ties. It is stable because rows are never updated, and follows
	// insertion order except where a row reuses space that log retention freed.
	q := qb.Q().Space(`
		SELECT
			created_at,
			payload
		FROM task_run_log
		WHERE task_run_log.project = ? AND task_run_log.task_run_id = ?
		ORDER BY created_at, ctid
	`, projectID, taskRunUID)

	sql, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to query task run log")
	}
	defer rows.Close()

	var logs []*TaskRunLog
	for rows.Next() {
		l := TaskRunLog{
			Payload: &storepb.TaskRunLog{},
		}
		var p []byte

		if err := rows.Scan(
			&l.T,
			&p,
		); err != nil {
			return nil, errors.Wrapf(err, "failed to scan")
		}

		if err := common.ProtojsonUnmarshaler.Unmarshal(p, l.Payload); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal")
		}

		logs = append(logs, &l)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to query")
	}

	return logs, nil
}

// expiredCommandLogTaskRuns is the FROM and WHERE clauses that select the DONE
// task runs that are older than their workspace's log retention period and not
// checked yet. A workspace that has no period set has none.
func expiredCommandLogTaskRuns() *qb.Query {
	// The age is compared as an interval, because subtracting a very long period
	// from now() is out of range and would fail the query for every workspace.
	return qb.Q().Space(`
		FROM task_run
		JOIN project ON project.resource_id = task_run.project
		JOIN setting ON setting.workspace = project.workspace AND setting.name = ?
		WHERE task_run.status = ?
			AND NOT COALESCE((task_run.payload->>'commandLogChecked')::BOOLEAN, FALSE)
			AND (setting.value->>'taskRunLogRetentionDays')::INTEGER > 0
			AND now() - task_run.updated_at > make_interval(days => (setting.value->>'taskRunLogRetentionDays')::INTEGER)
	`, storepb.SettingName_WORKSPACE_PROFILE.String(), storepb.TaskRun_DONE.String())
}

// ListTaskRunsWithExpiredCommandLog lists the task runs for PurgeTaskRunCommandLog.
func (s *Store) ListTaskRunsWithExpiredCommandLog(ctx context.Context) ([]*TaskRunKey, error) {
	q := qb.Q().Space("SELECT task_run.project, task_run.id ?", expiredCommandLogTaskRuns()).
		Space("ORDER BY task_run.updated_at, task_run.project, task_run.id")

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to query task runs")
	}
	defer rows.Close()

	var keys []*TaskRunKey
	for rows.Next() {
		var key TaskRunKey
		if err := rows.Scan(&key.ProjectID, &key.UID); err != nil {
			return nil, errors.Wrapf(err, "failed to scan")
		}
		keys = append(keys, &key)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to query task runs")
	}
	return keys, nil
}

// PurgeTaskRunCommandLog permanently deletes the statement entries of a task
// run's log, in batches, and marks the task run as checked. It stops when the
// log is no longer expired, such as after the period was extended. It returns
// false when another replica is purging, which leaves the rest for a later call.
func (s *Store) PurgeTaskRunCommandLog(ctx context.Context, projectID string, taskRunUID int64) (bool, error) {
	for {
		acquired, finished, err := s.purgeTaskRunCommandLogBatch(ctx, projectID, taskRunUID)
		if err != nil || !acquired || finished {
			return acquired, err
		}
	}
}

func (s *Store) purgeTaskRunCommandLogBatch(ctx context.Context, projectID string, taskRunUID int64) (acquired, finished bool, err error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	// Without the lock, a second replica's delete skips the rows the first is
	// still deleting and marks the task run as checked. Those rows would then
	// stay forever if the first replica stopped.
	acquired, err = TryAdvisoryXactLock(ctx, tx, AdvisoryLockKeyTaskRunLogRetention)
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to acquire advisory lock")
	}
	if !acquired {
		return false, false, nil
	}

	query, args, err := qb.Q().Space("SELECT EXISTS (SELECT 1 ? AND task_run.project = ? AND task_run.id = ?)",
		expiredCommandLogTaskRuns(), projectID, taskRunUID).ToSQL()
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to build sql")
	}
	var expired bool
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&expired); err != nil {
		return false, false, errors.Wrapf(err, "failed to check task run")
	}
	if !expired {
		return true, true, nil
	}

	query, args, err = qb.Q().Space(`
		DELETE FROM task_run_log
		WHERE project = ? AND task_run_id = ? AND ctid = ANY (ARRAY(
			SELECT ctid FROM task_run_log
			WHERE project = ? AND task_run_id = ? AND payload->>'type' IN (?, ?)
			LIMIT ?
		))
	`, projectID, taskRunUID, projectID, taskRunUID,
		storepb.TaskRunLog_COMMAND_EXECUTE.String(), storepb.TaskRunLog_COMMAND_RESPONSE.String(),
		commandLogPurgeBatchSize).ToSQL()
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to build sql")
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to delete task run log")
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to get rows affected")
	}

	finished = deleted < commandLogPurgeBatchSize
	marks, err := protojson.Marshal(&storepb.TaskRunPayload{
		CommandLogChecked: finished,
		CommandLogPurged:  deleted > 0,
	})
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to marshal task run payload")
	}
	// updated_at stays, because the API returns it as the task run's update time.
	query, args, err = qb.Q().Space(`
		UPDATE task_run SET payload = payload || ?::JSONB WHERE project = ? AND id = ?
	`, string(marks), projectID, taskRunUID).ToSQL()
	if err != nil {
		return false, false, errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return false, false, errors.Wrapf(err, "failed to mark task run")
	}
	if err := tx.Commit(); err != nil {
		return false, false, errors.Wrapf(err, "failed to commit transaction")
	}
	return true, finished, nil
}

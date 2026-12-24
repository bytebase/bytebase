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

const (
	// commandLogPurgeListSize is how many expired task runs one scan of task_run
	// lists. Finding them for each batch instead would read the ones already
	// marked every time.
	commandLogPurgeListSize = 10000
	// commandLogPurgeBatchSize is how many task runs one transaction cleans. It is
	// small because each can have millions of entries.
	commandLogPurgeBatchSize = 20
)

type TaskRunLog struct {
	T       time.Time
	Payload *storepb.TaskRunLog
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

// PurgeExpiredCommandLogs permanently deletes the statement and transaction
// entries in the logs of some finished task runs that are older than the log
// retention period, and marks those task runs. The period is systemRetentionDays
// for every workspace, or each workspace's own setting when that is 0. It
// returns how many it marked, which is 0 once none are left. Concurrent calls
// skip each other's task runs.
func (s *Store) PurgeExpiredCommandLogs(ctx context.Context, systemRetentionDays int32) (int64, error) {
	expired := qb.Q().Space("SELECT task_run.project, task_run.id FROM task_run")
	if systemRetentionDays > 0 {
		expired.Space("WHERE now() - task_run.updated_at > make_interval(days => ?)", systemRetentionDays)
	} else {
		// The age is compared as an interval, because subtracting a very long period
		// from now() is out of range and would fail the query for every workspace.
		expired.Space(`
			JOIN project ON project.resource_id = task_run.project
			JOIN setting ON setting.workspace = project.workspace AND setting.name = ?
			WHERE (setting.value->>'taskRunLogRetentionDays')::INTEGER > 0
				AND now() - task_run.updated_at > make_interval(days => (setting.value->>'taskRunLogRetentionDays')::INTEGER)
		`, storepb.SettingName_WORKSPACE_PROFILE.String())
	}
	expired.Space("AND task_run.status IN (?, ?, ?) AND task_run.payload->'commandLogPurged' IS NULL",
		storepb.TaskRun_DONE.String(), storepb.TaskRun_FAILED.String(), storepb.TaskRun_CANCELED.String())

	projectIDs, taskRunUIDs, err := s.listTaskRunKeys(ctx, qb.Q().Space("? LIMIT ?", expired, commandLogPurgeListSize))
	if err != nil {
		return 0, errors.Wrapf(err, "failed to list expired task run logs")
	}
	var total int64
	for start := 0; start < len(taskRunUIDs); start += commandLogPurgeBatchSize {
		end := min(start+commandLogPurgeBatchSize, len(taskRunUIDs))
		// The conditions are checked again, because the setting can change and another
		// replica can clean the same task runs in the meantime. updated_at stays,
		// because the API returns it as the task run's update time.
		q := qb.Q().Space(`
			WITH expired AS (
				?
				AND (task_run.project, task_run.id) IN (SELECT * FROM unnest(?::TEXT[], ?::BIGINT[]))
				FOR UPDATE OF task_run SKIP LOCKED
			), deleted AS (
				DELETE FROM task_run_log USING expired
				WHERE task_run_log.project = expired.project
					AND task_run_log.task_run_id = expired.id
					AND task_run_log.payload->>'type' IN (?, ?, ?)
				RETURNING task_run_log.project, task_run_log.task_run_id
			), purged AS (
				SELECT DISTINCT project, task_run_id FROM deleted
			)
			UPDATE task_run
			SET payload = task_run.payload || jsonb_build_object('commandLogPurged', EXISTS (
				SELECT 1 FROM purged WHERE purged.project = task_run.project AND purged.task_run_id = task_run.id
			))
			FROM expired
			WHERE task_run.project = expired.project AND task_run.id = expired.id
		`, expired, projectIDs[start:end], taskRunUIDs[start:end],
			storepb.TaskRunLog_COMMAND_EXECUTE.String(), storepb.TaskRunLog_COMMAND_RESPONSE.String(),
			// Without the statements, BEGIN and COMMIT would read as an empty transaction.
			storepb.TaskRunLog_TRANSACTION_CONTROL.String())

		query, args, err := q.ToSQL()
		if err != nil {
			return total, errors.Wrapf(err, "failed to build sql")
		}
		result, err := s.GetDB().ExecContext(ctx, query, args...)
		if err != nil {
			return total, errors.Wrapf(err, "failed to purge task run logs")
		}
		count, err := result.RowsAffected()
		if err != nil {
			return total, errors.Wrapf(err, "failed to count purged task run logs")
		}
		total += count
	}
	return total, nil
}

// listTaskRunKeys returns the project and ID of each task run q selects.
func (s *Store) listTaskRunKeys(ctx context.Context, q *qb.Query) ([]string, []int64, error) {
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to query")
	}
	defer rows.Close()

	var projectIDs []string
	var taskRunUIDs []int64
	for rows.Next() {
		var projectID string
		var taskRunUID int64
		if err := rows.Scan(&projectID, &taskRunUID); err != nil {
			return nil, nil, errors.Wrapf(err, "failed to scan")
		}
		projectIDs = append(projectIDs, projectID)
		taskRunUIDs = append(taskRunUIDs, taskRunUID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, errors.Wrapf(err, "failed to query")
	}
	return projectIDs, taskRunUIDs, nil
}

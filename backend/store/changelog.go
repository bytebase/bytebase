package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

type ChangelogStatus string

const (
	ChangelogStatusPending ChangelogStatus = "PENDING"
	ChangelogStatusDone    ChangelogStatus = "DONE"
	ChangelogStatusFailed  ChangelogStatus = "FAILED"
)

type ChangelogMessage struct {
	InstanceID   string
	DatabaseName string
	Payload      *storepb.ChangelogPayload

	SyncHistory *string
	Status      ChangelogStatus

	// output only
	ResourceID string
	CreatedAt  time.Time

	Schema    string
	PlanTitle string
}

type FindChangelogMessage struct {
	InstanceID   string
	ResourceID   *string
	DatabaseName *string

	Status                  *ChangelogStatus
	CreatedAtBefore         *time.Time
	CreatedAtAfter          *time.Time
	CreatedAtStrictlyBefore *time.Time

	Limit  *int
	Offset *int

	// If false, Schema is omitted (empty string).
	ShowFull       bool
	HasSyncHistory bool
}

type UpdateChangelogMessage struct {
	ResourceID string

	SyncHistory *string
	Status      *ChangelogStatus
	DumpVersion *int32
}

func (s *Store) CreateChangelog(ctx context.Context, create *ChangelogMessage) (string, error) {
	p, err := protojson.Marshal(create.Payload)
	if err != nil {
		return "", errors.Wrapf(err, "failed to marshal")
	}

	q := qb.Q().Space(`
		INSERT INTO changelog (
			instance,
			db_name,
			status,
			sync_history,
			payload
		) VALUES (
		 	?,
			?,
			?,
			?,
			?
		)
		RETURNING resource_id
	`, create.InstanceID, create.DatabaseName, create.Status, create.SyncHistory, p)

	query, args, err := q.ToSQL()
	if err != nil {
		return "", errors.Wrapf(err, "failed to build sql")
	}

	var resourceID string
	err = s.withDatabaseWrite(ctx, create.InstanceID, create.DatabaseName, func(tx *sql.Tx) error {
		if create.SyncHistory == nil {
			return nil
		}
		_, err := tx.ExecContext(ctx, "SELECT 1 FROM sync_history WHERE resource_id = $1 FOR UPDATE", *create.SyncHistory)
		return err
	}, func(tx *sql.Tx, _ *databaseOwnership) error {
		return tx.QueryRowContext(ctx, query, args...).Scan(&resourceID)
	})
	if err != nil {
		return "", errors.Wrapf(err, "failed to insert")
	}

	return resourceID, nil
}

func (s *Store) UpdateChangelog(ctx context.Context, update *UpdateChangelogMessage) error {
	set := qb.Q()
	if v := update.SyncHistory; v != nil {
		set.Comma("sync_history = ?", *v)
	}
	if v := update.Status; v != nil {
		set.Comma("status = ?", *v)
	}
	if v := update.DumpVersion; v != nil {
		set.Comma("payload = payload || jsonb_build_object('dumpVersion', ?::INT)", *v)
	}

	if set.Len() == 0 {
		return errors.Errorf("update nothing")
	}

	query, args, err := qb.Q().Space("UPDATE changelog SET ? WHERE resource_id = ?", set, update.ResourceID).ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to update")
	}

	return nil
}

func buildListChangelogsQuery(find *FindChangelogMessage) (string, []any, error) {
	// Avoid SQL-level string functions (e.g. LEFT()) on raw_dump — the column may
	// contain invalid UTF-8 from TiDB/OceanBase schema syncs (SQLSTATE 22021).
	// BASIC view skips the column entirely; FULL view fetches it and sanitizes in Go.
	schemaExpr := "''"
	if find.ShowFull {
		schemaExpr = "COALESCE(sh_cur.raw_dump, '')"
	}

	// Every filter is on changelog and each join matches at most one row, so the
	// page is complete before the joins and they run only for its rows.
	page := qb.Q().Space("SELECT * FROM changelog WHERE changelog.instance = ?", find.InstanceID)

	if v := find.ResourceID; v != nil {
		page.And("changelog.resource_id = ?", *v)
	}
	if v := find.DatabaseName; v != nil {
		page.And("changelog.db_name = ?", *v)
	}
	if v := find.Status; v != nil {
		page.And("changelog.status = ?", string(*v))
	}
	if find.HasSyncHistory {
		page.And("changelog.sync_history IS NOT NULL")
	}
	if v := find.CreatedAtBefore; v != nil {
		page.And("changelog.created_at <= ?", *v)
	}
	if v := find.CreatedAtAfter; v != nil {
		page.And("changelog.created_at >= ?", *v)
	}
	if v := find.CreatedAtStrictlyBefore; v != nil {
		page.And("changelog.created_at < ?", *v)
	}

	// created_at defaults to now() and is not unique; resource_id is the
	// primary key, and completes the ordering so offset pages stay stable.
	page.Space("ORDER BY changelog.created_at DESC, changelog.resource_id DESC")
	if v := find.Limit; v != nil {
		page.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		page.Space("OFFSET ?", *v)
	}

	// A join may reorder the page, so the outer query sorts it again.
	return qb.Q().Space(`
		SELECT
			changelog.resource_id,
			changelog.created_at,
			changelog.instance,
			changelog.db_name,
			changelog.status,
			changelog.sync_history,
			`+schemaExpr+`,
			changelog.payload,
			COALESCE(plan.name, '')
		FROM (?) changelog
		LEFT JOIN sync_history sh_cur ON sh_cur.resource_id = changelog.sync_history
		LEFT JOIN LATERAL (
			SELECT task.project, task.plan_id
			FROM task
			WHERE task.project = (regexp_match(changelog.payload->>'taskRun', 'projects/([^/]+)/'))[1]
			  AND task.id = (regexp_match(changelog.payload->>'taskRun', 'tasks/(\d+)/'))[1]::int
		) task_info ON TRUE
		LEFT JOIN plan ON plan.project = task_info.project AND plan.id = task_info.plan_id
		ORDER BY changelog.created_at DESC, changelog.resource_id DESC
	`, page).ToSQL()
}

// HasChangelog reports whether the database has any changelog.
func (s *Store) HasChangelog(ctx context.Context, instanceID, databaseName string) (bool, error) {
	query, args, err := qb.Q().Space("SELECT EXISTS (SELECT 1 FROM changelog WHERE instance = ? AND db_name = ?)", instanceID, databaseName).ToSQL()
	if err != nil {
		return false, errors.Wrapf(err, "failed to build sql")
	}
	var exists bool
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&exists); err != nil {
		return false, errors.Wrapf(err, "failed to query")
	}
	return exists, nil
}

func (s *Store) ListChangelogs(ctx context.Context, find *FindChangelogMessage) ([]*ChangelogMessage, error) {
	query, args, err := buildListChangelogsQuery(find)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to query")
	}
	defer rows.Close()

	var changelogs []*ChangelogMessage
	for rows.Next() {
		c := ChangelogMessage{
			Payload: &storepb.ChangelogPayload{},
		}
		var payload []byte

		if err := rows.Scan(
			&c.ResourceID,
			&c.CreatedAt,
			&c.InstanceID,
			&c.DatabaseName,
			&c.Status,
			&c.SyncHistory,
			&c.Schema,
			&payload,
			&c.PlanTitle,
		); err != nil {
			return nil, errors.Wrapf(err, "failed to scan")
		}

		if err := common.ProtojsonUnmarshaler.Unmarshal(payload, c.Payload); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal")
		}

		// Sanitize invalid UTF-8 from external database schema dumps (e.g. TiDB/OceanBase with non-UTF-8 Chinese text).
		c.Schema = strings.ToValidUTF8(c.Schema, "")

		changelogs = append(changelogs, &c)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "rows err")
	}

	return changelogs, nil
}

func (s *Store) GetChangelog(ctx context.Context, find *FindChangelogMessage) (*ChangelogMessage, error) {
	changelogs, err := s.ListChangelogs(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(changelogs) == 0 {
		return nil, nil
	}
	if len(changelogs) > 1 {
		return nil, errors.Errorf("found %d changelogs with find %v, expect 1", len(changelogs), *find)
	}
	return changelogs[0], nil
}

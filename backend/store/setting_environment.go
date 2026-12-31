package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// UpsertEnvironmentSetting is UpsertSettingAtomic for the environments. The same
// transaction clears each removed environment from the databases and instances
// in it, so neither is saved without the other.
func (s *Store) UpsertEnvironmentSetting(ctx context.Context, workspace string, apply func(current proto.Message, existed bool) (proto.Message, error)) (*SettingMessage, error) {
	return s.writeSettingAtomic(ctx, workspace, storepb.SettingName_ENVIRONMENT, true, func(tx *sql.Tx, current proto.Message, existed bool) (proto.Message, error) {
		next, err := apply(current, existed)
		if err != nil {
			return nil, err
		}
		stored, hasStored := current.(*storepb.EnvironmentSetting)
		saved, hasSaved := next.(*storepb.EnvironmentSetting)
		if !hasStored || !hasSaved {
			return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_ENVIRONMENT)
		}
		kept := map[string]bool{}
		for _, environment := range saved.GetEnvironments() {
			kept[environment.GetId()] = true
		}
		var removed []string
		for _, environment := range stored.GetEnvironments() {
			if !kept[environment.GetId()] {
				removed = append(removed, environment.GetId())
			}
		}
		if len(removed) == 0 {
			return next, nil
		}
		return next, clearEnvironments(ctx, tx, workspace, removed)
	}, nil)
}

// clearEnvironments locks the databases, then their instances, each in
// primary-key order.
func clearEnvironments(ctx context.Context, tx *sql.Tx, workspace string, environments []string) error {
	for _, q := range []*qb.Query{
		qb.Q().Space(`
			WITH locked AS (
				SELECT db.instance, db.name FROM db
				JOIN instance ON instance.resource_id = db.instance
				WHERE instance.workspace = ? AND db.environment = ANY(?)
				ORDER BY db.instance, db.name FOR UPDATE OF db
			)
			UPDATE db SET environment = NULL FROM locked
			WHERE db.instance = locked.instance AND db.name = locked.name
		`, workspace, environments),
		qb.Q().Space(`
			WITH locked AS (
				SELECT resource_id FROM instance
				WHERE workspace = ? AND environment = ANY(?)
				ORDER BY resource_id FOR UPDATE
			)
			UPDATE instance SET environment = NULL FROM locked
			WHERE instance.resource_id = locked.resource_id
		`, workspace, environments),
	} {
		query, args, err := q.ToSQL()
		if err != nil {
			return errors.Wrap(err, "failed to build sql")
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return errors.Wrap(err, "failed to clear removed environments")
		}
	}
	return nil
}

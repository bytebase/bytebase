package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/store/qb"
)

// replaceRow runs update, whose RETURNING list scan reads. When validate is set,
// it sees the row current selects, with the same columns, locked until the
// update commits. Its error aborts the write and reaches the caller unwrapped.
func replaceRow[T any](ctx context.Context, s *Store, current, update *qb.Query, scan func(row *sql.Row) (T, error), validate func(previous T) error) (T, error) {
	return replaceRowThen(ctx, s, current, update, scan, validate, nil)
}

// replaceRowThen is replaceRow that also runs then, when set, on the updated row
// in the same transaction. Its error undoes the update.
func replaceRowThen[T any](ctx context.Context, s *Store, current, update *qb.Query, scan func(row *sql.Row) (T, error), validate func(previous T) error, then func(tx *sql.Tx, updated T) error) (T, error) {
	var none T
	updateSQL, updateArgs, err := update.ToSQL()
	if err != nil {
		return none, errors.Wrap(err, "failed to build sql")
	}
	if validate == nil && then == nil {
		return scan(s.GetDB().QueryRowContext(ctx, updateSQL, updateArgs...)) // NOSONAR: query is parameterized via qb.Query
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return none, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()
	if validate != nil {
		currentSQL, currentArgs, err := qb.Q().Space("? FOR NO KEY UPDATE", current).ToSQL()
		if err != nil {
			return none, errors.Wrap(err, "failed to build sql")
		}
		previous, err := scan(tx.QueryRowContext(ctx, currentSQL, currentArgs...)) // NOSONAR: query is parameterized via qb.Query
		if err != nil {
			return none, err
		}
		if err := validate(previous); err != nil {
			return none, err
		}
	}
	updated, err := scan(tx.QueryRowContext(ctx, updateSQL, updateArgs...)) // NOSONAR: query is parameterized via qb.Query
	if err != nil {
		return none, err
	}
	if then != nil {
		if err := then(tx, updated); err != nil {
			return none, err
		}
	}
	return updated, errors.Wrap(tx.Commit(), "failed to commit transaction")
}

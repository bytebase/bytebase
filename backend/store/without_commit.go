package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
)

type withoutCommitKey struct{}

// ErrNotCommitted reports a write that passed its checks and was rolled back.
var ErrNotCommitted = errors.New("the checks passed, and nothing was saved")

// WithoutCommit returns a context under which a write that ends in
// [commitUnlessChecking] runs its checks and returns [ErrNotCommitted]. Any
// other write still commits.
func WithoutCommit(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutCommitKey{}, true)
}

// IsWithoutCommit reports whether ctx carries WithoutCommit's mark.
func IsWithoutCommit(ctx context.Context) bool {
	return ctx.Value(withoutCommitKey{}) != nil
}

func commitUnlessChecking(ctx context.Context, tx *sql.Tx) error {
	if IsWithoutCommit(ctx) {
		return ErrNotCommitted
	}
	return tx.Commit()
}

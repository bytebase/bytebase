package store_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

func TestAcquireAdvisoryXactLockWithStringKeyScopesByKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _, _ := testcontainer.NewMetadataDB(t)
	tx1, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx1.Rollback()
	tx2, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx2.Rollback()
	tx3, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx3.Rollback()
	_, err = tx2.ExecContext(ctx, "SET LOCAL lock_timeout = '200ms'")
	require.NoError(t, err)
	_, err = tx3.ExecContext(ctx, "SET LOCAL lock_timeout = '200ms'")
	require.NoError(t, err)

	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, tx1, store.AdvisoryLockKeyVCSProviderUser, "workspace-a"))

	err = store.AcquireAdvisoryXactLockWithStringKey(ctx, tx2, store.AdvisoryLockKeyVCSProviderUser, "workspace-a")
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "55P03", pgErr.Code)

	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, tx3, store.AdvisoryLockKeyVCSProviderUser, "workspace-b"))
}

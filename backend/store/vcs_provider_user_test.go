package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/store"
)

func TestVCSProviderUserTouchAndCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	user := &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "1001",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "alice",
			DisplayName: "Alice",
		},
	}

	ok, err := s.TouchVCSProviderUser(ctx, workspace, user, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.True(t, ok)

	count, err := s.CountActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	var agedLastSeenAt time.Time
	require.NoError(t, db.QueryRowContext(ctx, `
		UPDATE vcs_provider_user
		SET last_seen_at = now() - interval '1 hour'
		WHERE workspace = $1 AND vcs_type = $2 AND user_id = $3
		RETURNING last_seen_at
	`, workspace, v1pb.VCSType_GITHUB.String(), "1001").Scan(&agedLastSeenAt))

	ok, err = s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "1001",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "alice2",
			DisplayName: "Alice Cooper",
		},
	}, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.True(t, ok)

	users, err := s.ListActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.Equal(t, workspace, users[0].Workspace)
	require.Equal(t, v1pb.VCSType_GITHUB, users[0].VCSType)
	require.Equal(t, "1001", users[0].UserID)
	require.Equal(t, "alice2", users[0].Payload.GetUserName())
	require.Equal(t, "Alice Cooper", users[0].Payload.GetDisplayName())
	require.Greater(t, users[0].LastSeenAt, agedLastSeenAt)
}

func TestVCSProviderUserWithoutResolverOnlyRefreshesActiveAuthors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, db := setupVCSProviderUserStore(ctx, t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('other')`)
	require.NoError(t, err)
	touch := func(workspace, id, name string) (bool, error) {
		return s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
			VCSType: v1pb.VCSType_GITHUB, UserID: id, Payload: &storepb.VCSProviderUserPayload{UserName: name},
		}, store.VCSProviderUserActiveWindow)
	}
	for _, workspace := range []string{"default", "other"} {
		ok, err := touch(workspace, "shared", "original")
		require.NoError(t, err)
		require.True(t, ok)
	}

	s.SetCapacityResolver(true, nil)
	ok, err := touch("default", "shared", "updated")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = touch("default", "new", "new")
	require.ErrorContains(t, err, "capacity resolver is not configured")
	require.False(t, ok)
	for workspace, want := range map[string]string{"default": "updated", "other": "original"} {
		users, err := s.ListActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
		require.NoError(t, err)
		require.Len(t, users, 1)
		require.Equal(t, "shared", users[0].UserID)
		require.Equal(t, want, users[0].Payload.UserName)
	}
}

func TestVCSProviderUserResolvesCapacityAfterSeatLock(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	s.SetCapacityResolver(true, func(ctx context.Context, tx *sql.Tx, workspace string, _ store.CapacityResource) (store.CapacityLimits, error) {
		var limit int
		err := tx.QueryRowContext(ctx, `SELECT (payload->>'seat')::int FROM subscription WHERE workspace = $1`, workspace).Scan(&limit)
		return store.CapacityLimits{Seats: limit}, err
	})
	billing, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer billing.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, billing, store.AdvisoryLockKeySeatQuota, "ws"))
	_, err = billing.ExecContext(ctx, `INSERT INTO subscription (workspace, payload) VALUES ('ws', '{"seat":1}')`)
	require.NoError(t, err)

	result := make(chan error, 1)
	go func() {
		_, err := s.TouchVCSProviderUser(ctx, "ws", &store.VCSProviderUserMessage{
			VCSType: v1pb.VCSType_GITHUB, UserID: "new",
		}, store.VCSProviderUserActiveWindow)
		result <- err
	}()
	waitForSeatWriters(t, db, 1, 0)
	require.NoError(t, billing.Commit())
	require.NoError(t, <-result)
	count, err := s.CountActiveVCSProviderUsers(ctx, "ws", store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestVCSProviderUserInactiveUsersDoNotCountAndLimitRejectionKeepsRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	_, err := db.ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES
			($1, $2, 'active-1', now() - interval '1 day', '{"userName":"active"}'::jsonb),
			($1, $2, 'inactive-1', now() - interval '91 days', '{"userName":"inactive"}'::jsonb)
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)

	count, err := s.CountActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	var inactiveLastSeenAt time.Time
	var inactivePayload string
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT last_seen_at, payload::text
		FROM vcs_provider_user
		WHERE workspace = $1 AND vcs_type = $2 AND user_id = 'inactive-1'
	`, workspace, v1pb.VCSType_GITHUB.String()).Scan(&inactiveLastSeenAt, &inactivePayload))

	ok, err := s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "inactive-1",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "inactive-updated",
			DisplayName: "Inactive Updated",
		},
	}, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.False(t, ok)

	var gotInactiveLastSeenAt time.Time
	var gotInactivePayload string
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT last_seen_at, payload::text
		FROM vcs_provider_user
		WHERE workspace = $1 AND vcs_type = $2 AND user_id = 'inactive-1'
	`, workspace, v1pb.VCSType_GITHUB.String()).Scan(&gotInactiveLastSeenAt, &gotInactivePayload))
	require.Equal(t, inactiveLastSeenAt, gotInactiveLastSeenAt)
	require.JSONEq(t, inactivePayload, gotInactivePayload)

	ok, err = s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITLAB,
		UserID:  "new-1",
		Payload: &storepb.VCSProviderUserPayload{
			UserName: "new",
		},
	}, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.False(t, ok)

	var exists bool
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM vcs_provider_user
			WHERE workspace = $1 AND vcs_type = $2 AND user_id = 'new-1'
		)
	`, workspace, v1pb.VCSType_GITLAB.String()).Scan(&exists))
	require.False(t, exists)
}

func TestVCSProviderUserTouchInactiveUserWhenUnderLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	_, err := db.ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES ($1, $2, 'inactive-1', now() - interval '91 days', '{"userName":"inactive"}'::jsonb)
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)

	ok, err := s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "inactive-1",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "active-again",
			DisplayName: "Active Again",
		},
	}, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.True(t, ok)

	users, err := s.ListActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.Equal(t, "inactive-1", users[0].UserID)
	require.Equal(t, "active-again", users[0].Payload.GetUserName())
}

func TestVCSProviderUserListActiveUsersSortedDesc(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	_, err := db.ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES
			($1, $2, 'old-active', now() - interval '2 days', '{"userName":"old"}'::jsonb),
			($1, $2, 'new-active', now() - interval '1 hour', '{"userName":"new"}'::jsonb),
			($1, $2, 'inactive', now() - interval '91 days', '{"userName":"inactive"}'::jsonb)
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)

	users, err := s.ListActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Len(t, users, 2)
	require.Equal(t, "new-active", users[0].UserID)
	require.Equal(t, "old-active", users[1].UserID)
	require.Greater(t, users[0].LastSeenAt, users[1].LastSeenAt)
}

func TestVCSProviderUserTouchStoresEmptyPayloadWhenNil(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	ok, err := s.TouchVCSProviderUser(ctx, workspace, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "1001",
	}, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.True(t, ok)

	users, err := s.ListActiveVCSProviderUsers(ctx, workspace, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.NotNil(t, users[0].Payload)
	require.Empty(t, users[0].Payload.GetUserName())
	require.Empty(t, users[0].Payload.GetDisplayName())
}

func TestDeleteExpiredVCSProviderUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := setupVCSProviderUserStore(ctx, t)

	const workspace = "default"
	_, err := db.ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES
			($1, $2, 'active', now() - interval '89 days', '{"userName":"active"}'::jsonb),
			($1, $2, 'expired', now() - interval '91 days', '{"userName":"expired"}'::jsonb)
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)

	rowsAffected, err := s.DeleteExpiredVCSProviderUsers(ctx, store.VCSProviderUserActiveWindow)
	require.NoError(t, err)
	require.EqualValues(t, 1, rowsAffected)

	var userIDs []string
	rows, err := db.QueryContext(ctx, `
		SELECT user_id
		FROM vcs_provider_user
		WHERE workspace = $1
		ORDER BY user_id
	`, workspace)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var userID string
		require.NoError(t, rows.Scan(&userID))
		userIDs = append(userIDs, userID)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []string{"active"}, userIDs)
}

func setupVCSProviderUserStore(ctx context.Context, t *testing.T) (*store.Store, *sql.DB) {
	t.Helper()

	db, s, _ := testcontainer.NewMetadataDB(t)

	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default')`)
	require.NoError(t, err)

	s.SetCapacityResolver(true, func(_ context.Context, _ *sql.Tx, _ string, resource store.CapacityResource) (store.CapacityLimits, error) {
		require.Equal(t, store.CapacitySeats, resource)
		return store.CapacityLimits{Seats: 1}, nil
	})
	return s, db
}

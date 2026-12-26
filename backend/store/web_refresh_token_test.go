package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestWebSession(t *testing.T) {
	ctx := t.Context()
	db, stores, dsn := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	create := func(t *testing.T, id string, lifetime time.Duration) {
		require.NoError(t, stores.CreateWebRefreshToken(ctx, &store.WebRefreshTokenMessage{
			SessionID: id, TokenHash: id + "-1", UserEmail: user.Email, ExpiresAt: time.Now().Add(lifetime),
		}))
	}
	renew := func(t *testing.T, id, from, to string) bool {
		renewed, err := stores.RenewWebSession(ctx, id, from, to)
		require.NoError(t, err)
		return renewed
	}
	superseded := func(t *testing.T, id, hash string) bool {
		session, err := stores.GetWebRefreshToken(ctx, id, hash)
		require.NoError(t, err)
		require.NotNil(t, session)
		require.Equal(t, id, session.SessionID)
		return session.Superseded
	}
	age := func(t *testing.T, id string) {
		_, err := db.ExecContext(ctx, `UPDATE web_refresh_token SET renewed_at = renewed_at - INTERVAL '61 seconds' WHERE session_id = $1`, id)
		require.NoError(t, err)
	}

	t.Run("a replaced token works for a minute", func(t *testing.T) {
		create(t, "grace", time.Hour)
		create(t, "bystander", time.Hour)
		require.False(t, superseded(t, "grace", "grace-1"))
		require.True(t, renew(t, "grace", "grace-1", "grace-2"))
		require.False(t, superseded(t, "grace", "grace-1"))
		require.True(t, renew(t, "grace", "grace-1", "grace-3"), "the response carrying grace-2 was lost")
		require.False(t, superseded(t, "grace", "grace-3"))
		require.True(t, superseded(t, "grace", "grace-1"), "two renewals ago")

		age(t, "grace")
		require.True(t, superseded(t, "grace", "grace-2"))
		require.False(t, renew(t, "grace", "grace-2", "grace-4"))
		require.False(t, superseded(t, "grace", "grace-3"), "the current token does not age")
		require.False(t, superseded(t, "bystander", "bystander-1"))
	})

	t.Run("a session ends", func(t *testing.T) {
		create(t, "expired", -time.Second)
		require.False(t, renew(t, "expired", "expired-1", "expired-2"))
		create(t, "deleted", time.Hour)
		require.NoError(t, stores.DeleteWebSession(ctx, "deleted"))
		require.False(t, renew(t, "deleted", "deleted-1", "deleted-2"))
		for _, id := range []string{"expired", "deleted", ""} {
			active, err := stores.WebSessionActive(ctx, id)
			require.NoError(t, err)
			require.False(t, active, id)
		}
	})

	// A replica on the previous release inserts rows without the new columns, and its
	// refresh tokens carry no session ID.
	t.Run("a session from the previous release", func(t *testing.T) {
		_, err := db.ExecContext(ctx, `INSERT INTO web_refresh_token (token_hash, user_email, expires_at) VALUES ('old-1', $1, now() + INTERVAL '1 hour')`, user.Email)
		require.NoError(t, err)
		session, err := stores.GetWebRefreshToken(ctx, "", "old-1")
		require.NoError(t, err)
		require.False(t, session.Superseded)
		require.NotEmpty(t, session.SessionID)
		require.True(t, renew(t, session.SessionID, "old-1", "old-2"))
		active, err := stores.WebSessionActive(ctx, session.SessionID)
		require.NoError(t, err)
		require.True(t, active)
	})

	// Rotation used to delete the row and insert another, so a password change on one
	// replica could miss a session that another replica was renewing.
	t.Run("a password change ends a session being renewed on another replica", func(t *testing.T) {
		create(t, "racing", time.Hour)
		otherReplica, err := store.New(ctx, dsn)
		require.NoError(t, err)
		defer otherReplica.Close()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		var pid int
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
		_, err = tx.ExecContext(ctx, `UPDATE web_refresh_token SET token_hash = 'racing-2', previous_token_hash = token_hash, renewed_at = now() WHERE session_id = 'racing'`)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() {
			_, err := otherReplica.UpdateUser(ctx, user, &store.UpdateUserMessage{PasswordHash: new("changed")})
			done <- err
		}()
		waitForBackendBlockedByPID(ctx, t, db, pid)
		require.NoError(t, tx.Commit())
		requireMaintenanceResult(t, done)
		active, err := stores.WebSessionActive(ctx, "racing")
		require.NoError(t, err)
		require.False(t, active)
	})
}

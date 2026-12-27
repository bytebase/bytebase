package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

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
	renew := func(t *testing.T, from, to string) bool {
		renewed, err := stores.ReplaceWebRefreshToken(ctx, from, to)
		require.NoError(t, err)
		return renewed
	}

	t.Run("a refresh token works once", func(t *testing.T) {
		create(t, "renewed", time.Hour)
		create(t, "bystander", time.Hour)
		require.True(t, renew(t, "renewed-1", "renewed-2"))
		require.False(t, renew(t, "renewed-1", "renewed-3"))
		replaced, err := stores.GetWebRefreshToken(ctx, "renewed-1")
		require.NoError(t, err)
		require.Nil(t, replaced)
		for id, hash := range map[string]string{"renewed": "renewed-2", "bystander": "bystander-1"} {
			session, err := stores.GetWebRefreshToken(ctx, hash)
			require.NoError(t, err)
			require.NotNil(t, session, hash)
			require.Equal(t, id, session.SessionID)
		}
	})

	t.Run("a session ends", func(t *testing.T) {
		create(t, "expired", -time.Second)
		require.False(t, renew(t, "expired-1", "expired-2"))
		create(t, "deleted", time.Hour)
		require.NoError(t, stores.DeleteWebSession(ctx, "deleted", ""))
		require.False(t, renew(t, "deleted-1", "deleted-2"))
		create(t, "logged-out", time.Hour)
		require.NoError(t, stores.DeleteWebSession(ctx, "", "logged-out-1"))
		session, err := stores.GetWebRefreshToken(ctx, "expired-1")
		require.NoError(t, err)
		require.Nil(t, session)
		for _, id := range []string{"expired", "deleted", "logged-out", ""} {
			active, err := stores.WebSessionActive(ctx, id, "")
			require.NoError(t, err)
			require.False(t, active, id)
		}
	})

	// A replica on the previous release inserts rows without a session ID.
	t.Run("a session from the previous release", func(t *testing.T) {
		_, err := db.ExecContext(ctx, `INSERT INTO web_refresh_token (token_hash, user_email, expires_at) VALUES ('old-1', $1, now() + INTERVAL '1 hour')`, user.Email)
		require.NoError(t, err)
		session, err := stores.GetWebRefreshToken(ctx, "old-1")
		require.NoError(t, err)
		require.NotEmpty(t, session.SessionID)
		require.True(t, renew(t, "old-1", "old-2"))
		active, err := stores.WebSessionActive(ctx, session.SessionID, "")
		require.NoError(t, err)
		require.True(t, active)
	})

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
		_, err = tx.ExecContext(ctx, `UPDATE web_refresh_token SET token_hash = 'racing-2' WHERE session_id = 'racing'`)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() {
			_, err := otherReplica.UpdateUser(ctx, user, &store.UpdateUserMessage{PasswordHash: new("changed")})
			done <- err
		}()
		waitForBackendBlockedByPID(ctx, t, db, pid)
		require.NoError(t, tx.Commit())
		requireMaintenanceResult(t, done)
		active, err := stores.WebSessionActive(ctx, "racing", "")
		require.NoError(t, err)
		require.False(t, active)
	})

	t.Run("a password change starts the new session in one step", func(t *testing.T) {
		create(t, "before", time.Hour)
		change := func(id string) {
			_, err := stores.UpdateUser(ctx, user, &store.UpdateUserMessage{PasswordHash: new(id), NewSession: &store.WebRefreshTokenMessage{
				SessionID: id, TokenHash: id, UserEmail: user.Email, ExpiresAt: time.Now().Add(time.Hour),
			}})
			require.NoError(t, err)
		}
		active := func(id string) bool {
			active, err := stores.WebSessionActive(ctx, id, "")
			require.NoError(t, err)
			return active
		}
		change("after")
		require.False(t, active("before"))
		require.True(t, active("after"))

		_, err := stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false /* saas */)
		require.NoError(t, err)
		change("deactivated")
		require.False(t, active("deactivated"), "a deactivated user gets no session")
	})

	t.Run("an idle session", func(t *testing.T) {
		create(t, "idle", time.Hour)
		idleFor := func(d time.Duration) {
			_, err := db.ExecContext(ctx, `UPDATE web_refresh_token SET last_active_at = now() - make_interval(secs => $1) WHERE session_id = 'idle'`, d.Seconds())
			require.NoError(t, err)
		}
		active := func(workspace string) bool {
			active, err := stores.WebSessionActive(ctx, "idle", workspace)
			require.NoError(t, err)
			return active
		}
		for _, workspace := range []string{"strict", "other"} {
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace, Payload: &storepb.WorkspacePayload{}}, user.Email)
			require.NoError(t, err)
		}
		for _, tc := range []struct {
			timeout *durationpb.Duration
			idle    time.Duration
			want    bool
		}{
			{timeout: nil, idle: 100 * time.Hour, want: true},
			{timeout: durationpb.New(0), idle: 100 * time.Hour, want: true},
			{timeout: durationpb.New(-time.Second), idle: 100 * time.Hour, want: true},
			{timeout: durationpb.New(30 * time.Minute), idle: 29 * time.Minute, want: true},
			{timeout: durationpb.New(30 * time.Minute), idle: 31 * time.Minute, want: false},
			{timeout: durationpb.New(90 * time.Minute), idle: 89 * time.Minute, want: true},
			{timeout: durationpb.New(90 * time.Minute), idle: 91 * time.Minute, want: false},
			{timeout: durationpb.New(1500 * time.Millisecond), idle: 2 * time.Second, want: false},
		} {
			_, err := stores.UpsertSetting(ctx, &store.SettingMessage{
				Workspace: "strict", Name: storepb.SettingName_WORKSPACE_PROFILE, Value: &storepb.WorkspaceProfileSetting{InactiveSessionTimeout: tc.timeout},
			})
			require.NoError(t, err)
			idleFor(tc.idle)
			require.Equal(t, tc.want, active("strict"), "%v idle for %v", tc.timeout, tc.idle)
			require.True(t, active("other"), "another workspace keeps its own timeout")

			require.NoError(t, stores.RecordWebSessionActivity(ctx, "idle", "strict"))
			require.Equal(t, tc.want, active("strict"), "a report cannot revive an idle session")
			var fresh bool
			require.NoError(t, db.QueryRowContext(ctx, `SELECT last_active_at > now() - INTERVAL '1 second' FROM web_refresh_token WHERE session_id = 'idle'`).Scan(&fresh))
			require.Equal(t, tc.want, fresh)
		}
	})
}

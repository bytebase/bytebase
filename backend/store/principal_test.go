package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// The second user's email contains the first's, so a substring rewrite would
// wrongly touch it.
func TestUpdateUserEmailRewritesTaskSkipperAndRevisionDeleters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO principal (name, email, password_hash) VALUES
			('alex', 'alex@example.com', 'x'),
			('xalex', 'xalex@example.com', 'x');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description, config) VALUES
			(101, 'alex@example.com', 'project-a', 'p', '', '{}');
		INSERT INTO task (id, project, plan_id, instance, type, payload) VALUES
			(201, 'project-a', 101, 'instance-a', 'DATABASE_MIGRATE',
			 '{"skipped": true, "skipper": "alex@example.com", "releaseState": {"deletedRevisions": [{"version": "003", "deleter": "alex@example.com"}, {"version": "004", "deleter": "xalex@example.com"}]}}'),
			(202, 'project-a', 101, 'instance-a', 'DATABASE_MIGRATE',
			 '{"skipped": true, "skipper": "xalex@example.com", "releaseState": {"deletedRevisions": [{"version": "003", "deleter": "xalex@example.com"}]}}'),
			(203, 'project-a', 101, 'instance-a', 'DATABASE_MIGRATE', '{"releaseState": {"appliedCount": 2}}');
	`)
	require.NoError(t, err)

	user, err := s.GetUserByEmail(ctx, "alex@example.com")
	require.NoError(t, err)
	_, err = s.UpdateUserEmail(ctx, user, "alex2@example.com")
	require.NoError(t, err)

	read := func(id int, path string) string {
		t.Helper()
		var value string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT COALESCE(payload #>> $1::TEXT[], '') FROM task WHERE project = 'project-a' AND id = $2`,
			path, id).Scan(&value))
		return value
	}
	require.Equal(t, "alex2@example.com", read(201, "{skipper}"))
	require.Equal(t, "alex2@example.com", read(201, "{releaseState,deletedRevisions,0,deleter}"))
	require.Equal(t, "003", read(201, "{releaseState,deletedRevisions,0,version}"))
	require.Equal(t, "xalex@example.com", read(201, "{releaseState,deletedRevisions,1,deleter}"))
	require.Equal(t, "xalex@example.com", read(202, "{skipper}"))
	require.Equal(t, "xalex@example.com", read(202, "{releaseState,deletedRevisions,0,deleter}"))
	require.Equal(t, "2", read(203, "{releaseState,appliedCount}"))
}

// Task 101 holds alex's email only as a revision deleter and task 102 only as
// the skipper, so a rename that rewrote one field per statement would lock 102
// before 101, against a skip that locks them in id order.
const renameSkipContentionSeed = `
	INSERT INTO principal (name, email, password_hash) VALUES ('alex', 'alex@example.com', 'x');
	INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
	INSERT INTO plan (id, creator, project, name, description, config) VALUES
		(101, 'alex@example.com', 'default', 'p', '', '{}');
	INSERT INTO task (id, project, plan_id, instance, type, payload) VALUES
		(101, 'default', 101, 'instance-a', 'DATABASE_MIGRATE',
		 '{"releaseState": {"deletedRevisions": [{"version": "003", "deleter": "alex@example.com"}]}}'),
		(102, 'default', 101, 'instance-a', 'DATABASE_MIGRATE',
		 '{"skipped": true, "skipper": "alex@example.com"}');
`

func TestUpdateUserEmailAndBatchSkipTasksBothCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		barrierID int
		// The writer parked mid-transaction, holding its task locks.
		parkRename bool
	}{
		{name: "skip lands while the rename holds task locks", barrierID: 9981, parkRename: true},
		{name: "rename lands while the skip holds task locks", barrierID: 9982},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newStorePostgresFixture(t, renameSkipContentionSeed)
			barrier := newMaintenanceLockBarrier(fixture.ctx, t, fixture.db, tc.barrierID)
			installMaintenanceLockBarrier(t, fixture.db, tc.barrierID, "AFTER UPDATE ON task FOR EACH STATEMENT")

			rename := func() error {
				user, err := fixture.store.GetUserByEmail(fixture.ctx, "alex@example.com")
				if err != nil {
					return err
				}
				_, err = fixture.store.UpdateUserEmail(fixture.ctx, user, "alex2@example.com")
				return err
			}
			skip := func() error {
				return fixture.store.BatchSkipTasks(fixture.ctx, "default", []int64{101, 102}, "fixed in git", "sam@example.com")
			}
			first, second := skip, rename
			if tc.parkRename {
				first, second = rename, skip
			}

			firstDone := make(chan error, 1)
			go func() { firstDone <- first() }()
			waitForMaintenanceBarrier(fixture.ctx, t, fixture.db, tc.barrierID)
			parkedPID := maintenanceBarrierWaitingPID(fixture.ctx, t, fixture.db, tc.barrierID)

			secondDone := make(chan error, 1)
			go func() { secondDone <- second() }()
			waitForBackendBlockedByPID(fixture.ctx, t, fixture.db, parkedPID)
			barrier.release(t)

			requireMaintenanceResult(t, firstDone)
			requireMaintenanceResult(t, secondDone)
			var deleter string
			require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
				`SELECT payload #>> '{releaseState,deletedRevisions,0,deleter}' FROM task WHERE project = 'default' AND id = 101`).Scan(&deleter))
			require.Equal(t, "alex2@example.com", deleter)
		})
	}
}

func TestDeactivateUser(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	requireUser := func(name string, deleted bool) {
		t.Helper()
		got, err := stores.GetUserByEmail(ctx, user.Email)
		require.NoError(t, err)
		require.Equal(t, name, got.Name)
		require.Equal(t, deleted, got.MemberDeleted)
	}

	_, err = stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{Name: new("Refused")}, true /* saas */)
	require.Error(t, err)
	requireUser("Member", false)

	user, err = stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{Name: new("Left")}, false /* saas */)
	require.NoError(t, err)
	requireUser("Left", true)

	_, err = stores.ReactivateUser(ctx, user, &store.UpdateUserMessage{Name: new("Returned")})
	require.NoError(t, err)
	requireUser("Returned", false)
}

func TestDeactivateUserDeletesSessions(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateOAuth2Client(ctx, &store.OAuth2ClientMessage{ClientID: "client", Config: &storepb.OAuth2ClientConfig{}})
	require.NoError(t, err)
	createUser := func(name string) *store.UserMessage {
		user, err := stores.CreateUser(ctx, &store.UserMessage{
			Name: name, Email: name + "@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
		})
		require.NoError(t, err)
		expiresAt := time.Now().Add(time.Hour)
		require.NoError(t, stores.CreateWebRefreshToken(ctx, &store.WebRefreshTokenMessage{
			TokenHash: "web-" + name, UserEmail: user.Email, ExpiresAt: expiresAt,
		}))
		_, err = stores.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: "mcp-" + name, ClientID: "client", UserEmail: user.Email, ExpiresAt: expiresAt, Config: &storepb.OAuth2RefreshTokenConfig{},
		})
		require.NoError(t, err)
		_, err = stores.CreateOAuth2AuthorizationCode(ctx, &store.OAuth2AuthorizationCodeMessage{
			Code: "code-" + name, ClientID: "client", UserEmail: user.Email, ExpiresAt: expiresAt, Config: &storepb.OAuth2AuthorizationCodeConfig{},
		})
		require.NoError(t, err)
		return user
	}
	countSessions := func(user *store.UserMessage) int {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT (SELECT COUNT(*) FROM web_refresh_token WHERE user_email = $1)
				+ (SELECT COUNT(*) FROM oauth2_refresh_token WHERE user_email = $1)
				+ (SELECT COUNT(*) FROM oauth2_authorization_code WHERE user_email = $1)
		`, user.Email).Scan(&count))
		return count
	}
	leaver, other := createUser("leaver"), createUser("other")

	_, err = stores.UpdateUser(ctx, leaver, &store.UpdateUserMessage{Name: new("Renamed")})
	require.NoError(t, err)
	require.Equal(t, 3, countSessions(leaver))

	leaver, err = stores.DeactivateUser(ctx, leaver, &store.UpdateUserMessage{}, false /* saas */)
	require.NoError(t, err)
	_, err = stores.ReactivateUser(ctx, leaver, &store.UpdateUserMessage{})
	require.NoError(t, err)
	require.Zero(t, countSessions(leaver))
	require.Equal(t, 3, countSessions(other))
}

func TestDeactivateUserDuringEmailChange(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "old@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	require.NoError(t, stores.CreateWebRefreshToken(ctx, &store.WebRefreshTokenMessage{
		TokenHash: "web", UserEmail: user.Email, ExpiresAt: time.Now().Add(time.Hour),
	}))

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	var pid int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	_, err = tx.ExecContext(ctx, `UPDATE principal SET email = 'new@example.com' WHERE id = $1`, user.ID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false /* saas */)
		done <- err
	}()
	waitForBackendBlockedByPID(ctx, t, db, pid)
	require.NoError(t, tx.Commit())
	requireMaintenanceResult(t, done)

	var sessions int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM web_refresh_token`).Scan(&sessions))
	require.Zero(t, sessions)
}

func TestGetUserByEmail(t *testing.T) {
	t.Parallel()
	for _, enableCache := range []bool{true, false} {
		t.Run(fmt.Sprintf("cache=%t", enableCache), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, stores, _ := testcontainer.NewMetadataDBWithCache(t, enableCache)
			// Reading the broken user's row fails, so every lookup below also
			// proves that it does not load other users.
			_, err := db.ExecContext(ctx, `
				INSERT INTO principal (name, email, password_hash, deleted, profile) VALUES
					('Active', 'active@example.com', 'x', FALSE, '{}'),
					('Deactivated', 'deactivated@example.com', 'x', TRUE, '{}'),
					('Broken', 'broken@example.com', 'x', FALSE, '{"lastLoginTime": "invalid"}')
			`)
			require.NoError(t, err)

			_, err = stores.GetUserByEmail(ctx, "broken@example.com")
			require.Error(t, err)

			for _, tc := range []struct {
				email, name string
				deleted     bool
			}{
				{email: "active@example.com", name: "Active"},
				{email: "Active@Example.com", name: "Active"},
				{email: "deactivated@example.com", name: "Deactivated", deleted: true},
			} {
				user, err := stores.GetUserByEmail(ctx, tc.email)
				require.NoError(t, err, tc.email)
				require.NotNil(t, user, tc.email)
				require.Equal(t, tc.name, user.Name, tc.email)
				require.Equal(t, tc.deleted, user.MemberDeleted, tc.email)
			}

			user, err := stores.GetUserByEmail(ctx, "unknown@example.com")
			require.NoError(t, err)
			require.Nil(t, user)

			_, err = db.ExecContext(ctx, `UPDATE principal SET name = 'Renamed' WHERE email = 'active@example.com'`)
			require.NoError(t, err)
			user, err = stores.GetUserByEmail(ctx, "active@example.com")
			require.NoError(t, err)
			want := "Renamed"
			if enableCache {
				want = "Active"
			}
			require.Equal(t, want, user.Name)
		})
	}
}

package store_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	lockedUserEmail    = "locked@example.com"
	lockedServiceEmail = "locked@service.bytebase.com"
)

var credentialKinds = []storepb.LoginAttemptKind{
	storepb.LoginAttemptKind_PASSWORD,
	storepb.LoginAttemptKind_EMAIL_CODE,
	storepb.LoginAttemptKind_MFA,
}

type credentialWriteFixture struct {
	db      *sql.DB
	stores  *store.Store
	user    *store.UserMessage
	service *store.ServiceAccountMessage
	pending time.Time
}

// newCredentialWriteFixture has a user with a live factor and a pending
// enrollment, and a service account. Every credential kind is locked for both,
// and for a neighbor of each.
func newCredentialWriteFixture(t *testing.T) (context.Context, *credentialWriteFixture) {
	t.Helper()
	ctx, db, s := newSettingAtomicFixture(t)
	f := &credentialWriteFixture{db: db, stores: s, pending: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	user, err := s.CreateUser(ctx, &store.UserMessage{
		Email: lockedUserEmail, Name: "locked", Type: storepb.PrincipalType_END_USER, PasswordHash: "old-hash",
	})
	require.NoError(t, err)
	_, err = s.UpdateUser(ctx, user, &store.UpdateUserMessage{MFAConfig: &storepb.MFAConfig{OtpSecret: "OLD", RecoveryCodes: []string{"code-1"}}})
	require.NoError(t, err)
	require.NoError(t, s.SetPendingMFAState(ctx, user.ID, "NEW", []string{"code-2"}, f.pending))
	f.user, err = s.GetUserByEmail(ctx, lockedUserEmail)
	require.NoError(t, err)
	f.service, err = s.CreateServiceAccount(ctx, &store.CreateServiceAccountMessage{
		Email: lockedServiceEmail, Name: "locked", Workspace: "default", ServiceKeyHash: "old-hash",
	})
	require.NoError(t, err)
	for _, identity := range []string{lockedUserEmail, lockedServiceEmail, "neighbor@example.com", "neighbor@service.bytebase.com"} {
		f.lock(ctx, t, identity)
	}
	return ctx, f
}

func (f *credentialWriteFixture) lock(ctx context.Context, t *testing.T, identity string) {
	t.Helper()
	for _, kind := range credentialKinds {
		granted, err := f.stores.ClaimAttempt(ctx, identity, kind, 1, time.Hour)
		require.NoError(t, err)
		require.True(t, granted)
	}
}

func (f *credentialWriteFixture) lockedKinds(ctx context.Context, t *testing.T, identity string) []storepb.LoginAttemptKind {
	t.Helper()
	var locked []storepb.LoginAttemptKind
	for _, kind := range credentialKinds {
		var exists bool
		require.NoError(t, f.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM login_attempt WHERE identity = $1 AND kind = $2)", identity, kind.String()).Scan(&exists))
		if exists {
			locked = append(locked, kind)
		}
	}
	return locked
}

type credentialWrite struct {
	name     string
	identity string
	write    func(ctx context.Context, f *credentialWriteFixture) error
	cleared  storepb.LoginAttemptKind
	saved    func(ctx context.Context, t *testing.T, f *credentialWriteFixture) bool
}

func passwordSaved(ctx context.Context, t *testing.T, f *credentialWriteFixture) bool {
	t.Helper()
	user, err := f.stores.GetUserByID(ctx, f.user.ID)
	require.NoError(t, err)
	return user.PasswordHash == "new-hash"
}

func mfaSaved(ctx context.Context, t *testing.T, f *credentialWriteFixture) bool {
	t.Helper()
	user, err := f.stores.GetUserByID(ctx, f.user.ID)
	require.NoError(t, err)
	return user.MFAConfig.GetOtpSecret() != "OLD"
}

func serviceKeySaved(ctx context.Context, t *testing.T, f *credentialWriteFixture) bool {
	t.Helper()
	service, err := f.stores.GetServiceAccountByEmail(ctx, lockedServiceEmail)
	require.NoError(t, err)
	return service.ServiceKeyHash == "new-hash"
}

var credentialWrites = []credentialWrite{
	{
		name:     "password",
		identity: lockedUserEmail,
		write: func(ctx context.Context, f *credentialWriteFixture) error {
			_, err := f.stores.UpdateUser(ctx, f.user, &store.UpdateUserMessage{PasswordHash: new("new-hash")})
			return err
		},
		cleared: storepb.LoginAttemptKind_PASSWORD,
		saved:   passwordSaved,
	},
	{
		name:     "MFA config",
		identity: lockedUserEmail,
		write: func(ctx context.Context, f *credentialWriteFixture) error {
			_, err := f.stores.UpdateUser(ctx, f.user, &store.UpdateUserMessage{MFAConfig: &storepb.MFAConfig{}})
			return err
		},
		cleared: storepb.LoginAttemptKind_MFA,
		saved:   mfaSaved,
	},
	{
		name:     "confirmed MFA enrollment",
		identity: lockedUserEmail,
		write: func(ctx context.Context, f *credentialWriteFixture) error {
			_, err := f.stores.UpdateUserMFAConfigIfPending(ctx, f.user.ID, f.pending, &storepb.MFAConfig{OtpSecret: "NEW"})
			return err
		},
		cleared: storepb.LoginAttemptKind_MFA,
		saved:   mfaSaved,
	},
	{
		name:     "service key",
		identity: lockedServiceEmail,
		write: func(ctx context.Context, f *credentialWriteFixture) error {
			_, err := f.stores.UpdateServiceAccount(ctx, f.service, &store.UpdateServiceAccountMessage{ServiceKeyHash: new("new-hash")})
			return err
		},
		cleared: storepb.LoginAttemptKind_PASSWORD,
		saved:   serviceKeySaved,
	},
	{
		name:     "service key with a check on the replaced account",
		identity: lockedServiceEmail,
		write: func(ctx context.Context, f *credentialWriteFixture) error {
			_, err := f.stores.UpdateServiceAccount(ctx, f.service, &store.UpdateServiceAccountMessage{
				ServiceKeyHash:   new("new-hash"),
				ValidateReplaced: func(*store.ServiceAccountMessage) error { return nil },
			})
			return err
		},
		cleared: storepb.LoginAttemptKind_PASSWORD,
		saved:   serviceKeySaved,
	},
}

func TestCredentialWriteClearsItsLockout(t *testing.T) {
	t.Parallel()
	keepsEveryLock := []credentialWrite{
		{
			name:     "user name",
			identity: lockedUserEmail,
			write: func(ctx context.Context, f *credentialWriteFixture) error {
				_, err := f.stores.UpdateUser(ctx, f.user, &store.UpdateUserMessage{Name: new("renamed")})
				return err
			},
		},
		{
			name:     "started MFA enrollment",
			identity: lockedUserEmail,
			write: func(ctx context.Context, f *credentialWriteFixture) error {
				return f.stores.SetPendingMFAState(ctx, f.user.ID, "NEWER", []string{"code-3"}, f.pending.Add(time.Minute))
			},
		},
		{
			name:     "superseded MFA enrollment",
			identity: lockedUserEmail,
			write: func(ctx context.Context, f *credentialWriteFixture) error {
				_, err := f.stores.UpdateUserMFAConfigIfPending(ctx, f.user.ID, f.pending.Add(-time.Minute), &storepb.MFAConfig{OtpSecret: "NEW"})
				return err
			},
		},
		{
			name:     "service account name",
			identity: lockedServiceEmail,
			write: func(ctx context.Context, f *credentialWriteFixture) error {
				_, err := f.stores.UpdateServiceAccount(ctx, f.service, &store.UpdateServiceAccountMessage{Name: new("renamed")})
				return err
			},
		},
	}
	for _, tc := range slices.Concat(credentialWrites, keepsEveryLock) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, f := newCredentialWriteFixture(t)
			require.NoError(t, tc.write(ctx, f))
			for _, identity := range []string{lockedUserEmail, lockedServiceEmail, "neighbor@example.com", "neighbor@service.bytebase.com"} {
				want := slices.Clone(credentialKinds)
				if identity == tc.identity {
					want = slices.DeleteFunc(want, func(kind storepb.LoginAttemptKind) bool { return kind == tc.cleared })
				}
				require.Equal(t, want, f.lockedKinds(ctx, t, identity), identity)
			}
		})
	}
}

func TestCredentialWriteClearsTheLockoutOfTheCurrentEmail(t *testing.T) {
	t.Parallel()
	const renamed = "renamed@example.com"
	ctx, f := newCredentialWriteFixture(t)
	f.lock(ctx, t, renamed)
	_, err := f.stores.UpdateUserEmail(ctx, f.user, renamed)
	require.NoError(t, err)

	// f.user was read before the email changed.
	require.Equal(t, lockedUserEmail, f.user.Email)
	_, err = f.stores.UpdateUser(ctx, f.user, &store.UpdateUserMessage{PasswordHash: new("new-hash")})
	require.NoError(t, err)

	require.NotContains(t, f.lockedKinds(ctx, t, renamed), storepb.LoginAttemptKind_PASSWORD)
	require.Equal(t, credentialKinds, f.lockedKinds(ctx, t, lockedUserEmail))
}

func TestCredentialWriteSurvivesAFailureToClearItsLockout(t *testing.T) {
	t.Parallel()
	for _, tc := range credentialWrites {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, f := newCredentialWriteFixture(t)
			_, err := f.db.ExecContext(ctx, "ALTER TABLE login_attempt RENAME TO login_attempt_unavailable")
			require.NoError(t, err)

			require.NoError(t, tc.write(ctx, f))
			require.True(t, tc.saved(ctx, t, f))
		})
	}
}

func TestCredentialWriteIsSavedBeforeItsLockoutIsCleared(t *testing.T) {
	t.Parallel()
	for _, tc := range credentialWrites {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, f := newCredentialWriteFixture(t)
			attempt, err := f.db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer attempt.Rollback()
			_, err = attempt.ExecContext(ctx, "UPDATE login_attempt SET attempts = attempts + 1 WHERE identity = $1 AND kind = $2", tc.identity, tc.cleared.String())
			require.NoError(t, err)

			callerCtx, hangUp := context.WithCancel(ctx)
			defer hangUp()
			written := make(chan error, 1)
			go func() { written <- tc.write(callerCtx, f) }()
			waitForTransactionBlock(ctx, t, f.db, attempt)
			require.True(t, tc.saved(ctx, t, f))
			hangUp()
			// Give a clear that follows the caller's cancel time to give up.
			select {
			case err := <-written:
				t.Fatalf("the clear stopped when the caller hung up, write error: %v", err)
			case <-time.After(200 * time.Millisecond):
			}
			require.NoError(t, attempt.Commit())
			require.NoError(t, <-written)

			require.NotContains(t, f.lockedKinds(ctx, t, tc.identity), tc.cleared)
		})
	}
}

func TestCredentialWriteClearsAttemptsMadeWhileItWaited(t *testing.T) {
	t.Parallel()
	for _, tc := range credentialWrites {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, f := newCredentialWriteFixture(t)
			// Without a row at the start, the write's first snapshot holds nothing to delete.
			require.NoError(t, f.stores.ClearLoginAttempt(ctx, tc.identity, tc.cleared))
			other, err := f.db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer other.Rollback()
			for _, table := range []string{"principal", "service_account"} {
				_, err = other.ExecContext(ctx, "UPDATE "+table+" SET name = 'renamed' WHERE email = $1", tc.identity)
				require.NoError(t, err)
			}

			written := make(chan error, 1)
			go func() { written <- tc.write(ctx, f) }()
			waitForTransactionBlock(ctx, t, f.db, other)
			granted, err := f.stores.ClaimAttempt(ctx, tc.identity, tc.cleared, 1, time.Hour)
			require.NoError(t, err)
			require.True(t, granted)
			require.NoError(t, other.Commit())
			require.NoError(t, <-written)

			require.NotContains(t, f.lockedKinds(ctx, t, tc.identity), tc.cleared)
		})
	}
}

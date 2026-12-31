package store

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// maxIdentityBytes caps the identity column. The longest legal identity today
// is an LDAP key: a 63-byte provider ID, ":", and a 254-character
// proto-bounded username, which is up to 254*4 = 1016 bytes of UTF-8 —
// comfortably under this structural bound.
const maxIdentityBytes = 2048

// ClaimAttempt records one attempt for (identity, kind) and reports whether it
// is within maxAttempts for the window. Call it before the thing being limited
// happens. Returns (false, nil) once the window is full, leaving the row
// untouched. The row lock serializes concurrent claims and now() is database
// time, so replicas cannot disagree.
//
// The kind decides what an attempt does to the window, as
// proto/store/store/auth.proto records. A credential kind is a lockout: every
// failure restarts the window, so a lock outlives the last attempt.
// EMAIL_CODE_SEND counts outbound mail, so its window is anchored to the first
// attempt — restarting it would mean a steady stream never resets and "N per
// window" would become "N ever".
func (s *Store) ClaimAttempt(ctx context.Context, identity string, kind storepb.LoginAttemptKind, maxAttempts int, window time.Duration) (bool, error) {
	// Backstop against programmer error — request fields that become identities
	// are bounded at the proto edge, so an unkeyed or structurally oversized row
	// here means a caller composed an identity from an unbounded source.
	if identity == "" || len(identity) > maxIdentityBytes || kind == storepb.LoginAttemptKind_LOGIN_ATTEMPT_KIND_UNSPECIFIED {
		return false, errors.Errorf("an attempt requires a kind and an identity of at most %d bytes", maxIdentityBytes)
	}
	restartWindowOnAttempt := kind != storepb.LoginAttemptKind_EMAIL_CODE_SEND
	q := qb.Q().Space(`
		INSERT INTO login_attempt (identity, kind, attempts, last_attempt_at)
		VALUES (?, ?, 1, now())
		ON CONFLICT (identity, kind) DO UPDATE SET
			attempts = CASE
				WHEN login_attempt.last_attempt_at < now() - make_interval(secs => ?) THEN 1
				ELSE login_attempt.attempts + 1
			END,
			last_attempt_at = CASE
				WHEN ? OR login_attempt.last_attempt_at < now() - make_interval(secs => ?) THEN now()
				ELSE login_attempt.last_attempt_at
			END
		WHERE login_attempt.attempts < ?
			OR login_attempt.last_attempt_at < now() - make_interval(secs => ?)
		RETURNING 1
	`, identity, kind.String(), window.Seconds(), restartWindowOnAttempt, window.Seconds(), maxAttempts, window.Seconds())

	query, args, err := q.ToSQL()
	if err != nil {
		return false, err
	}
	var dummy int
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&dummy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil // window full
		}
		return false, errors.Wrap(err, "failed to claim attempt")
	}
	return true, nil
}

// ClearLoginAttempt forgets the identity's failed attempts after a successful
// verification by deleting the row. Clearing an unknown identity is a no-op.
func (s *Store) ClearLoginAttempt(ctx context.Context, identity string, kind storepb.LoginAttemptKind) error {
	q := qb.Q().Space(`
		DELETE FROM login_attempt WHERE identity = ? AND kind = ?
	`, identity, kind.String())

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}
	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to clear login attempts")
	}
	return nil
}

// clearReplacedCredentialAttempts forgets the attempts made on a credential that
// was just replaced. Call it after the new one is committed: it returns no error
// because a saved credential stands even when its lockout cannot be cleared, and
// it outlives the caller's request for the same reason.
func (s *Store) clearReplacedCredentialAttempts(ctx context.Context, email string, kind storepb.LoginAttemptKind) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := s.ClearLoginAttempt(ctx, email, kind)
	if err != nil {
		err = s.ClearLoginAttempt(ctx, email, kind)
	}
	if err != nil {
		slog.Error("failed to clear the login attempts of a replaced credential", slog.String("kind", kind.String()), log.BBError(err))
	}
}

// DeleteStaleLoginAttempts deletes rows whose latest attempt is older than
// retention. Returns the number of deleted rows.
func (s *Store) DeleteStaleLoginAttempts(ctx context.Context, retention time.Duration) (int64, error) {
	q := qb.Q().Space(`
		DELETE FROM login_attempt WHERE last_attempt_at < now() - make_interval(secs => ?)
	`, retention.Seconds())

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, err
	}
	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete stale login attempts")
	}
	return result.RowsAffected()
}

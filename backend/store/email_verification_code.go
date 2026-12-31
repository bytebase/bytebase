package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// EmailVerificationCodeMessage represents a row in the email_verification_code table:
// a code, its expiry, and the resend cooldown. The row lives until it expires or is
// consumed — wrong guesses are bounded by the per-identity EMAIL_CODE login_attempt
// lockout, not by per-code state (docs/design/login-attempt-lockout.md).
type EmailVerificationCodeMessage struct {
	Email      string
	Purpose    storepb.EmailVerificationCodePurpose
	CodeHash   string
	ExpiresAt  time.Time
	LastSentAt time.Time
}

// UpsertEmailVerificationCodeIfCooldownExpired inserts or updates the row for (email, purpose),
// but ONLY if no row exists OR the existing row's last_sent_at is older than the cooldown.
// Returns (true, nil) if the upsert happened (caller may proceed to send), or
// (false, nil) if the cooldown is still active (caller must skip the send).
//
// Atomic check-and-set: uses INSERT ... ON CONFLICT DO UPDATE ... WHERE ... RETURNING 1
// to ensure only one concurrent request proceeds when both see an expired cooldown.
// RETURNING is used (not RowsAffected) because Postgres returns unreliable counts
// when the DO UPDATE's WHERE filters out the update.
func (s *Store) UpsertEmailVerificationCodeIfCooldownExpired(ctx context.Context, msg *EmailVerificationCodeMessage, cooldown time.Duration) (bool, error) {
	q := qb.Q().Space(`
		INSERT INTO email_verification_code (email, purpose, code_hash, expires_at, last_sent_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (email, purpose) DO UPDATE SET
			code_hash = EXCLUDED.code_hash,
			expires_at = EXCLUDED.expires_at,
			last_sent_at = EXCLUDED.last_sent_at
		WHERE email_verification_code.last_sent_at < EXCLUDED.last_sent_at - make_interval(secs => ?)
		RETURNING 1
	`, msg.Email, msg.Purpose.String(), msg.CodeHash, msg.ExpiresAt, msg.LastSentAt, cooldown.Seconds())

	query, args, err := q.ToSQL()
	if err != nil {
		return false, err
	}
	var dummy int
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&dummy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil // cooldown blocked the upsert
		}
		return false, errors.Wrap(err, "failed to upsert email verification code")
	}
	return true, nil
}

// GetEmailVerificationCode returns the verification code record for the given email and purpose,
// or (nil, nil) if no row exists.
func (s *Store) GetEmailVerificationCode(ctx context.Context, email string, purpose storepb.EmailVerificationCodePurpose) (*EmailVerificationCodeMessage, error) {
	q := qb.Q().Space(`
		SELECT email, purpose, code_hash, expires_at, last_sent_at
		FROM email_verification_code
		WHERE email = ? AND purpose = ?
	`, email, purpose.String())

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	msg := &EmailVerificationCodeMessage{}
	var purposeStr string
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&msg.Email, &purposeStr, &msg.CodeHash, &msg.ExpiresAt, &msg.LastSentAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get email verification code")
	}
	msg.Purpose = storepb.EmailVerificationCodePurpose(storepb.EmailVerificationCodePurpose_value[purposeStr])
	return msg, nil
}

// ConsumeEmailVerificationCode deletes the account's unexpired code for a
// purpose, but only if it is the one whose hash was submitted, and reports
// whether this call is the one that claimed it. Every condition rides on the
// DELETE rather than on a preceding read: two requests submitting the same
// valid code race here and exactly one observes consumed=true, so a code that
// authorizes a credential change really is spendable once.
//
// RETURNING (not RowsAffected) for the same reason ConsumeOAuth2AuthorizationCode
// gives. A false return means the code was wrong, already spent, or expired —
// callers must not distinguish those to the caller.
func (s *Store) ConsumeEmailVerificationCode(ctx context.Context, email string, purpose storepb.EmailVerificationCodePurpose, codeHash string) (bool, error) {
	q := qb.Q().Space(`
		DELETE FROM email_verification_code
		WHERE email = ? AND purpose = ? AND code_hash = ? AND expires_at > NOW()
		RETURNING email
	`, email, purpose.String(), codeHash)

	query, args, err := q.ToSQL()
	if err != nil {
		return false, err
	}

	var consumedEmail string
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&consumedEmail); err != nil { // NOSONAR: query is parameterized via qb.Query
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to consume email verification code")
	}
	return true, nil
}

// DeleteEmailVerificationCodeIfMatch deletes the row only if it still has the given code hash.
// Used to roll back on SMTP failure without wiping a newer code from a concurrent request.
func (s *Store) DeleteEmailVerificationCodeIfMatch(ctx context.Context, email string, purpose storepb.EmailVerificationCodePurpose, codeHash string) error {
	q := qb.Q().Space(`
		DELETE FROM email_verification_code
		WHERE email = ? AND purpose = ? AND code_hash = ?
	`, email, purpose.String(), codeHash)

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}
	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to delete email verification code")
	}
	return nil
}

// DeleteExpiredEmailVerificationCodes deletes all verification code records that have expired.
// Returns the number of deleted rows.
func (s *Store) DeleteExpiredEmailVerificationCodes(ctx context.Context) (int64, error) {
	q := qb.Q().Space(`
		DELETE FROM email_verification_code
		WHERE expires_at < NOW()
	`)

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, err
	}
	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete expired email verification codes")
	}
	return result.RowsAffected()
}

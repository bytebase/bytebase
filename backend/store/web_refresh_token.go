package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/store/qb"
)

// WebRefreshTokenMessage is one browser session.
type WebRefreshTokenMessage struct {
	// SessionID stays the same when the refresh token is replaced.
	SessionID string
	TokenHash string
	UserEmail string
	ExpiresAt time.Time
	// Superseded is whether the refresh token looked up names this session but is no
	// longer accepted, so it may be a stolen copy. Filled in by GetWebRefreshToken.
	Superseded bool
}

func (s *Store) CreateWebRefreshToken(ctx context.Context, create *WebRefreshTokenMessage) error {
	q := qb.Q().Space(`
		INSERT INTO web_refresh_token (session_id, token_hash, user_email, expires_at)
		VALUES (?, ?, ?, ?)
	`, create.SessionID, create.TokenHash, create.UserEmail, create.ExpiresAt)

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to create web refresh token")
	}
	return nil
}

// acceptsRefreshToken matches a session whose refresh token is tokenHash. The one it
// replaced also counts for a minute, because the browser may never have received the
// new one. The database clock decides, so every replica agrees.
func acceptsRefreshToken(tokenHash string) *qb.Query {
	return qb.Q().Space(`(token_hash = ? OR COALESCE(previous_token_hash = ? AND renewed_at > now() - INTERVAL '1 minute', FALSE))`, tokenHash, tokenHash)
}

// GetWebRefreshToken returns the session a refresh token belongs to, or nil if there is
// none. sessionID is the one inside the token, empty for tokens that carry none.
func (s *Store) GetWebRefreshToken(ctx context.Context, sessionID, tokenHash string) (*WebRefreshTokenMessage, error) {
	q := qb.Q().Space(`
		SELECT session_id, token_hash, user_email, expires_at, NOT ?
		FROM web_refresh_token
		WHERE session_id = ? OR token_hash = ?
	`, acceptsRefreshToken(tokenHash), sessionID, tokenHash)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	msg := &WebRefreshTokenMessage{}
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&msg.SessionID, &msg.TokenHash, &msg.UserEmail, &msg.ExpiresAt, &msg.Superseded,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get web refresh token")
	}
	return msg, nil
}

// RenewWebSession replaces a session's refresh token in place and keeps when the session
// ends. It reports false if the session ended or tokenHash was superseded meanwhile.
func (s *Store) RenewWebSession(ctx context.Context, sessionID, tokenHash, newTokenHash string) (bool, error) {
	q := qb.Q().Space(`
		UPDATE web_refresh_token
		SET token_hash = ?, previous_token_hash = token_hash, renewed_at = now()
		WHERE session_id = ? AND expires_at > now() AND ?
	`, newTokenHash, sessionID, acceptsRefreshToken(tokenHash))

	query, args, err := q.ToSQL()
	if err != nil {
		return false, err
	}

	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return false, errors.Wrap(err, "failed to renew web session")
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// WebSessionActive reports whether the session exists and has not reached its end.
func (s *Store) WebSessionActive(ctx context.Context, sessionID string) (bool, error) {
	var active bool
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM web_refresh_token WHERE session_id = $1 AND expires_at > now())
	`, sessionID).Scan(&active); err != nil {
		return false, errors.Wrap(err, "failed to check web session")
	}
	return active, nil
}

// DeleteWebSession ends a session.
func (s *Store) DeleteWebSession(ctx context.Context, sessionID string) error {
	if _, err := s.GetDB().ExecContext(ctx, `DELETE FROM web_refresh_token WHERE session_id = $1`, sessionID); err != nil {
		return errors.Wrap(err, "failed to delete web session")
	}
	return nil
}

func (s *Store) DeleteExpiredWebRefreshTokens(ctx context.Context) (int64, error) {
	q := qb.Q().Space(`
		DELETE FROM web_refresh_token
		WHERE expires_at < NOW()
	`)

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, err
	}

	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete expired web refresh tokens")
	}
	return result.RowsAffected()
}

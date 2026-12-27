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
}

func (s *Store) CreateWebRefreshToken(ctx context.Context, create *WebRefreshTokenMessage) error {
	return createWebRefreshToken(ctx, s.GetDB(), create)
}

func createWebRefreshToken(ctx context.Context, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, create *WebRefreshTokenMessage) error {
	q := qb.Q().Space(`
		INSERT INTO web_refresh_token (session_id, token_hash, user_email, expires_at)
		VALUES (?, ?, ?, ?)
	`, create.SessionID, create.TokenHash, create.UserEmail, create.ExpiresAt)

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}

	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to create web refresh token")
	}
	return nil
}

// GetWebRefreshToken returns the session a refresh token belongs to, or nil if there is
// none or it has ended. The database clock decides, as for every check of a session.
func (s *Store) GetWebRefreshToken(ctx context.Context, tokenHash string) (*WebRefreshTokenMessage, error) {
	q := qb.Q().Space(`
		SELECT session_id, token_hash, user_email, expires_at
		FROM web_refresh_token
		WHERE token_hash = ? AND expires_at > now()
	`, tokenHash)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	msg := &WebRefreshTokenMessage{}
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&msg.SessionID, &msg.TokenHash, &msg.UserEmail, &msg.ExpiresAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get web refresh token")
	}
	return msg, nil
}

// ReplaceWebRefreshToken renews a session: it replaces the refresh token in place and
// keeps when the session ends. It reports false if the session ended or its token was
// replaced meanwhile.
func (s *Store) ReplaceWebRefreshToken(ctx context.Context, tokenHash, newTokenHash string) (bool, error) {
	q := qb.Q().Space(`
		UPDATE web_refresh_token
		SET token_hash = ?
		WHERE token_hash = ? AND expires_at > now()
	`, newTokenHash, tokenHash)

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

// webSessionActiveCondition matches session $1 unless it has reached its end or has been
// idle for longer than workspace $2 allows. A timeout of zero or less is off.
const webSessionActiveCondition = `
	session_id = $1 AND expires_at > now() AND NOT EXISTS (
		SELECT 1 FROM setting
		WHERE setting.workspace = $2 AND setting.name = 'WORKSPACE_PROFILE'
		AND (setting.value->>'inactiveSessionTimeout')::interval > '0'
		AND last_active_at + (setting.value->>'inactiveSessionTimeout')::interval < now()
	)`

// WebSessionActive reports whether the session exists and has neither ended nor been idle
// for too long in the workspace.
func (s *Store) WebSessionActive(ctx context.Context, sessionID, workspaceID string) (bool, error) {
	var active bool
	if err := s.GetDB().QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM web_refresh_token WHERE `+webSessionActiveCondition+`)`,
		sessionID, workspaceID).Scan(&active); err != nil {
		return false, errors.Wrap(err, "failed to check web session")
	}
	return active, nil
}

// RecordWebSessionActivity restarts the idle time of a session that is still active.
func (s *Store) RecordWebSessionActivity(ctx context.Context, sessionID, workspaceID string) error {
	if _, err := s.GetDB().ExecContext(ctx,
		`UPDATE web_refresh_token SET last_active_at = now() WHERE `+webSessionActiveCondition,
		sessionID, workspaceID); err != nil {
		return errors.Wrap(err, "failed to record web session activity")
	}
	return nil
}

// DeleteWebSession ends the session with this ID or refresh token. Either may match none.
func (s *Store) DeleteWebSession(ctx context.Context, sessionID, tokenHash string) error {
	if _, err := s.GetDB().ExecContext(ctx, `DELETE FROM web_refresh_token WHERE session_id = $1 OR token_hash = $2`, sessionID, tokenHash); err != nil {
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

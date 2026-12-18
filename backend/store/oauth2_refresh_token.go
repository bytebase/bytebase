package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

type OAuth2RefreshTokenMessage struct {
	TokenHash string
	ClientID  string
	UserEmail string
	// Workspace is the workspace the original consent was granted for.
	// Preserved across refresh so re-issued access tokens carry the same
	// workspace_id claim. Empty only for refresh tokens created before the
	// 3.18.2 migration.
	Workspace string
	// Config is the consented grant state (resource, scope) inherited from the
	// authorization code. Carried forward unchanged by every refresh — a refresh
	// never widens a grant. Empty for tokens created before the 3.22.1 migration.
	Config    *storepb.OAuth2RefreshTokenConfig
	ExpiresAt time.Time
	// CreatedAt is when the grant was issued, filled in by the database.
	// Ignored on create.
	CreatedAt      time.Time
	FamilyID       string
	ParentHash     string
	RotatedAt      *time.Time
	TokenEncrypted string
}

// RotateOAuth2RefreshTokenOutcome describes the terminal result of
// RotateOAuth2RefreshToken.
type RotateOAuth2RefreshTokenOutcome int

const (
	// RotateOAuth2RefreshTokenRotated marks a normal forward rotation from an
	// active token to NewTokenHash.
	RotateOAuth2RefreshTokenRotated RotateOAuth2RefreshTokenOutcome = iota + 1
	// RotateOAuth2RefreshTokenReplayed marks an idempotent replay of an
	// already-rotated token permitted by the direct-parent or reuse-window rule.
	RotateOAuth2RefreshTokenReplayed
	// RotateOAuth2RefreshTokenReuseDetected marks an out-of-window reuse of a
	// non-parent rotated token (RFC 9700 §4.14.2); the entire family was deleted.
	RotateOAuth2RefreshTokenReuseDetected
	// RotateOAuth2RefreshTokenNotFound marks that no row matched (client_id, token_hash).
	RotateOAuth2RefreshTokenNotFound
	// RotateOAuth2RefreshTokenExpired marks that the presented token or its
	// active successor has expired.
	RotateOAuth2RefreshTokenExpired
	// RotateOAuth2RefreshTokenReplayUnavailable marks an allowed replay whose
	// active successor has no encrypted ciphertext (e.g., rolling-deploy legacy row).
	RotateOAuth2RefreshTokenReplayUnavailable
)

type RotateOAuth2RefreshTokenParams struct {
	ClientID           string
	PresentedTokenHash string
	NewTokenHash       string
	// EncryptSuccessor encrypts the candidate successor token bound to familyID.
	// Invoked only when rotating an active token forward.
	EncryptSuccessor func(familyID string) (string, error)
	NewExpiresAt     time.Time
	ReuseInterval    time.Duration
	Now              time.Time
}

type RotateOAuth2RefreshTokenResult struct {
	Outcome              RotateOAuth2RefreshTokenOutcome
	FamilyID             string
	ActiveTokenHash      string
	ActiveTokenEncrypted string
	IsDirectParent       bool
	WithinReuseWindow    bool
	RotatedAt            time.Time
	ExpiredAt            time.Time
}

func oauth2RefreshFamilyLockKey(clientID, familyID string) string {
	// PostgreSQL text rejects NUL bytes; length-prefixing keeps the composite key unambiguous.
	return strconv.Itoa(len(clientID)) + ":" + clientID + ":" + familyID
}

func (s *Store) CreateOAuth2RefreshToken(ctx context.Context, create *OAuth2RefreshTokenMessage) (*OAuth2RefreshTokenMessage, error) {
	configBytes, err := protojson.Marshal(create.Config)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal config")
	}

	if create.FamilyID == "" {
		create.FamilyID = uuid.NewString()
	}

	var workspaceArg, parentHashArg, rotatedAtArg, tokenEncryptedArg any
	if create.Workspace != "" {
		workspaceArg = create.Workspace
	}
	if create.ParentHash != "" {
		parentHashArg = create.ParentHash
	}
	if create.RotatedAt != nil {
		rotatedAtArg = *create.RotatedAt
	}
	if create.TokenEncrypted != "" {
		tokenEncryptedArg = create.TokenEncrypted
	}

	q := qb.Q().Space(`
		INSERT INTO oauth2_refresh_token (token_hash, client_id, user_email, workspace, config, expires_at, family_id, parent_hash, rotated_at, token_encrypted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, create.TokenHash, create.ClientID, create.UserEmail, workspaceArg, configBytes, create.ExpiresAt, create.FamilyID, parentHashArg, rotatedAtArg, tokenEncryptedArg)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return nil, errors.Wrap(err, "failed to create OAuth2 refresh token")
	}
	return create, nil
}

func (s *Store) GetOAuth2RefreshToken(ctx context.Context, clientID, tokenHash string) (*OAuth2RefreshTokenMessage, error) {
	q := qb.Q().Space(`
		SELECT token_hash, client_id, user_email, workspace, config, expires_at, created_at, family_id, parent_hash, rotated_at, token_encrypted
		FROM oauth2_refresh_token
		WHERE token_hash = ? AND client_id = ?
	`, tokenHash, clientID)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	msg := &OAuth2RefreshTokenMessage{}
	var workspace, parentHash, tokenEncrypted sql.NullString
	var rotatedAt sql.NullTime
	var configBytes []byte
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&msg.TokenHash, &msg.ClientID, &msg.UserEmail, &workspace, &configBytes, &msg.ExpiresAt, &msg.CreatedAt,
		&msg.FamilyID, &parentHash, &rotatedAt, &tokenEncrypted,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get OAuth2 refresh token")
	}
	msg.Workspace = workspace.String
	msg.ParentHash = parentHash.String
	if rotatedAt.Valid {
		t := rotatedAt.Time
		msg.RotatedAt = &t
	}
	msg.TokenEncrypted = tokenEncrypted.String

	msg.Config = &storepb.OAuth2RefreshTokenConfig{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(configBytes, msg.Config); err != nil {
		return nil, errors.Wrap(err, "failed to unmarshal config")
	}
	return msg, nil
}

// RotateOAuth2RefreshToken atomically rotates an active refresh token forward
// within its family, replays the current active successor when an already-rotated
// token satisfies the direct-parent or reuse-window rule, or revokes the entire
// family on RFC 9700 §4.14.2 reuse detection.
//
// The transaction acquires AdvisoryLockKeyOAuth2RefreshFamily before any row
// lock so concurrent rotations and revocations on one family serialize without
// deadlocks.
func (s *Store) RotateOAuth2RefreshToken(ctx context.Context, params RotateOAuth2RefreshTokenParams) (*RotateOAuth2RefreshTokenResult, error) {
	now := params.Now
	if now.IsZero() {
		now = time.Now()
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin refresh token rotation transaction")
	}
	defer tx.Rollback()

	// Unlocked lookup resolves the family before taking the advisory lock.
	lookupQuery, lookupArgs, err := qb.Q().Space(`
		SELECT family_id
		FROM oauth2_refresh_token
		WHERE token_hash = ? AND client_id = ?
	`, params.PresentedTokenHash, params.ClientID).ToSQL()
	if err != nil {
		return nil, err
	}
	var familyID string
	if err := tx.QueryRowContext(ctx, lookupQuery, lookupArgs...).Scan(&familyID); err != nil { // NOSONAR: query is parameterized via qb.Query
		if errors.Is(err, sql.ErrNoRows) {
			return &RotateOAuth2RefreshTokenResult{Outcome: RotateOAuth2RefreshTokenNotFound}, nil
		}
		return nil, errors.Wrap(err, "failed to look up refresh token family")
	}

	if err := AcquireAdvisoryXactLockWithStringKey(ctx, tx, AdvisoryLockKeyOAuth2RefreshFamily, oauth2RefreshFamilyLockKey(params.ClientID, familyID)); err != nil {
		return nil, errors.Wrap(err, "failed to acquire refresh token family lock")
	}

	// Re-read the presented row under the family lock.
	readQuery, readArgs, err := qb.Q().Space(`
		SELECT token_hash, client_id, user_email, workspace, config, expires_at, created_at, family_id, parent_hash, rotated_at, token_encrypted
		FROM oauth2_refresh_token
		WHERE token_hash = ? AND client_id = ?
	`, params.PresentedTokenHash, params.ClientID).ToSQL()
	if err != nil {
		return nil, err
	}
	var (
		presentedHash      string
		presentedClientID  string
		presentedUserEmail string
		presentedWorkspace sql.NullString
		presentedConfig    []byte
		presentedExpiresAt time.Time
		presentedCreatedAt time.Time
		presentedFamilyID  string
		presentedParent    sql.NullString
		presentedRotatedAt sql.NullTime
		presentedEncrypted sql.NullString
	)
	if err := tx.QueryRowContext(ctx, readQuery, readArgs...).Scan( // NOSONAR: query is parameterized via qb.Query
		&presentedHash, &presentedClientID, &presentedUserEmail, &presentedWorkspace, &presentedConfig,
		&presentedExpiresAt, &presentedCreatedAt, &presentedFamilyID, &presentedParent, &presentedRotatedAt, &presentedEncrypted,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &RotateOAuth2RefreshTokenResult{Outcome: RotateOAuth2RefreshTokenNotFound}, nil
		}
		return nil, errors.Wrap(err, "failed to reload refresh token under lock")
	}

	if now.After(presentedExpiresAt) {
		return &RotateOAuth2RefreshTokenResult{
			Outcome:   RotateOAuth2RefreshTokenExpired,
			FamilyID:  presentedFamilyID,
			ExpiredAt: presentedExpiresAt,
		}, nil
	}

	// Case A: active token — rotate forward to NewTokenHash.
	if !presentedRotatedAt.Valid {
		var encryptedNew string
		if params.EncryptSuccessor != nil {
			encryptedNew, err = params.EncryptSuccessor(presentedFamilyID)
			if err != nil {
				return nil, errors.Wrap(err, "failed to encrypt successor refresh token")
			}
		}

		updateQuery, updateArgs, err := qb.Q().Space(`
			UPDATE oauth2_refresh_token
			SET rotated_at = ?, token_encrypted = NULL
			WHERE token_hash = ? AND client_id = ? AND rotated_at IS NULL
		`, now, presentedHash, presentedClientID).ToSQL()
		if err != nil {
			return nil, err
		}
		updateRes, err := tx.ExecContext(ctx, updateQuery, updateArgs...) // NOSONAR: query is parameterized via qb.Query
		if err != nil {
			return nil, errors.Wrap(err, "failed to mark refresh token rotated")
		}
		rowsAffected, err := updateRes.RowsAffected()
		if err != nil {
			return nil, errors.Wrap(err, "failed to inspect rotated refresh token row count")
		}
		if rowsAffected != 1 {
			return nil, errors.Errorf("expected 1 active refresh token row to rotate, got %d", rowsAffected)
		}

		var workspaceArg, encryptedArg any
		if presentedWorkspace.Valid && presentedWorkspace.String != "" {
			workspaceArg = presentedWorkspace.String
		}
		if encryptedNew != "" {
			encryptedArg = encryptedNew
		}

		insertQuery, insertArgs, err := qb.Q().Space(`
			INSERT INTO oauth2_refresh_token (token_hash, client_id, user_email, workspace, config, expires_at, family_id, parent_hash, token_encrypted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, params.NewTokenHash, presentedClientID, presentedUserEmail, workspaceArg, presentedConfig, params.NewExpiresAt, presentedFamilyID, presentedHash, encryptedArg).ToSQL()
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, insertQuery, insertArgs...); err != nil { // NOSONAR: query is parameterized via qb.Query
			return nil, errors.Wrap(err, "failed to insert rotated refresh token successor")
		}

		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit refresh token rotation")
		}
		return &RotateOAuth2RefreshTokenResult{
			Outcome:              RotateOAuth2RefreshTokenRotated,
			FamilyID:             presentedFamilyID,
			ActiveTokenHash:      params.NewTokenHash,
			ActiveTokenEncrypted: encryptedNew,
		}, nil
	}

	// Case B: already rotated — check whether the active successor can be replayed.
	activeQuery, activeArgs, err := qb.Q().Space(`
		SELECT token_hash, expires_at, parent_hash, token_encrypted
		FROM oauth2_refresh_token
		WHERE family_id = ? AND client_id = ? AND rotated_at IS NULL
		ORDER BY created_at DESC, token_hash DESC
		LIMIT 1
	`, presentedFamilyID, presentedClientID).ToSQL()
	if err != nil {
		return nil, err
	}
	var (
		activeTokenHash      string
		activeExpiresAt      time.Time
		activeParentHash     sql.NullString
		activeTokenEncrypted sql.NullString
	)
	if err := tx.QueryRowContext(ctx, activeQuery, activeArgs...).Scan( // NOSONAR: query is parameterized via qb.Query
		&activeTokenHash, &activeExpiresAt, &activeParentHash, &activeTokenEncrypted,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if err := deleteOAuth2RefreshTokenFamilyTx(ctx, tx, presentedClientID, presentedFamilyID); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, errors.Wrap(err, "failed to commit refresh token family revocation")
			}
			return &RotateOAuth2RefreshTokenResult{
				Outcome:   RotateOAuth2RefreshTokenReuseDetected,
				FamilyID:  presentedFamilyID,
				RotatedAt: presentedRotatedAt.Time,
			}, nil
		}
		return nil, errors.Wrap(err, "failed to look up active refresh token successor")
	}

	if now.After(activeExpiresAt) {
		return &RotateOAuth2RefreshTokenResult{
			Outcome:   RotateOAuth2RefreshTokenExpired,
			FamilyID:  presentedFamilyID,
			ExpiredAt: activeExpiresAt,
		}, nil
	}

	isDirectParent := activeParentHash.Valid && activeParentHash.String == presentedHash
	withinReuseWindow := params.ReuseInterval > 0 && !now.After(presentedRotatedAt.Time.Add(params.ReuseInterval))

	if isDirectParent || withinReuseWindow {
		if !activeTokenEncrypted.Valid || activeTokenEncrypted.String == "" {
			return &RotateOAuth2RefreshTokenResult{
				Outcome:           RotateOAuth2RefreshTokenReplayUnavailable,
				FamilyID:          presentedFamilyID,
				ActiveTokenHash:   activeTokenHash,
				IsDirectParent:    isDirectParent,
				WithinReuseWindow: withinReuseWindow,
				RotatedAt:         presentedRotatedAt.Time,
			}, nil
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit refresh token replay transaction")
		}
		return &RotateOAuth2RefreshTokenResult{
			Outcome:              RotateOAuth2RefreshTokenReplayed,
			FamilyID:             presentedFamilyID,
			ActiveTokenHash:      activeTokenHash,
			ActiveTokenEncrypted: activeTokenEncrypted.String,
			IsDirectParent:       isDirectParent,
			WithinReuseWindow:    withinReuseWindow,
			RotatedAt:            presentedRotatedAt.Time,
		}, nil
	}

	// Out-of-window reuse of a non-parent rotated token: revoke the entire family.
	if err := deleteOAuth2RefreshTokenFamilyTx(ctx, tx, presentedClientID, presentedFamilyID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit refresh token reuse revocation")
	}
	return &RotateOAuth2RefreshTokenResult{
		Outcome:   RotateOAuth2RefreshTokenReuseDetected,
		FamilyID:  presentedFamilyID,
		RotatedAt: presentedRotatedAt.Time,
	}, nil
}

func deleteOAuth2RefreshTokenFamilyTx(ctx context.Context, tx *sql.Tx, clientID, familyID string) error {
	q := qb.Q().Space(`
		DELETE FROM oauth2_refresh_token
		WHERE family_id = ? AND client_id = ?
	`, familyID, clientID)
	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil { // NOSONAR: query is parameterized via qb.Query
		return errors.Wrap(err, "failed to delete OAuth2 refresh token family")
	}
	return nil
}

// DeleteOAuth2RefreshTokenFamily revokes every refresh token row belonging to
// (clientID, familyID) under the family advisory lock.
func (s *Store) DeleteOAuth2RefreshTokenFamily(ctx context.Context, clientID, familyID string) error {
	if familyID == "" {
		return nil
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin refresh token family delete transaction")
	}
	defer tx.Rollback()

	if err := AcquireAdvisoryXactLockWithStringKey(ctx, tx, AdvisoryLockKeyOAuth2RefreshFamily, oauth2RefreshFamilyLockKey(clientID, familyID)); err != nil {
		return errors.Wrap(err, "failed to acquire refresh token family lock")
	}
	if err := deleteOAuth2RefreshTokenFamilyTx(ctx, tx, clientID, familyID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit refresh token family deletion")
	}
	return nil
}

// RevokeOAuth2RefreshTokenByHash resolves the family for (clientID, tokenHash)
// and deletes every row in that family under the family advisory lock. It
// returns the revoked family ID, or "" when no row matched.
func (s *Store) RevokeOAuth2RefreshTokenByHash(ctx context.Context, clientID, tokenHash string) (string, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return "", errors.Wrap(err, "failed to begin refresh token revocation transaction")
	}
	defer tx.Rollback()

	lookupQuery, lookupArgs, err := qb.Q().Space(`
		SELECT family_id
		FROM oauth2_refresh_token
		WHERE token_hash = ? AND client_id = ?
	`, tokenHash, clientID).ToSQL()
	if err != nil {
		return "", err
	}
	var familyID string
	if err := tx.QueryRowContext(ctx, lookupQuery, lookupArgs...).Scan(&familyID); err != nil { // NOSONAR: query is parameterized via qb.Query
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", errors.Wrap(err, "failed to look up refresh token family for revocation")
	}

	if err := AcquireAdvisoryXactLockWithStringKey(ctx, tx, AdvisoryLockKeyOAuth2RefreshFamily, oauth2RefreshFamilyLockKey(clientID, familyID)); err != nil {
		return "", errors.Wrap(err, "failed to acquire refresh token family lock")
	}
	if err := deleteOAuth2RefreshTokenFamilyTx(ctx, tx, clientID, familyID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", errors.Wrap(err, "failed to commit refresh token family revocation")
	}
	return familyID, nil
}

func (s *Store) DeleteOAuth2RefreshToken(ctx context.Context, clientID, tokenHash string) error {
	q := qb.Q().Space(`
		DELETE FROM oauth2_refresh_token
		WHERE token_hash = ? AND client_id = ?
	`, tokenHash, clientID)

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to delete OAuth2 refresh token")
	}
	return nil
}

func (s *Store) DeleteOAuth2RefreshTokensByUserAndClient(ctx context.Context, userEmail, clientID string) error {
	q := qb.Q().Space(`
		DELETE FROM oauth2_refresh_token
		WHERE user_email = ? AND client_id = ?
	`, userEmail, clientID)

	query, args, err := q.ToSQL()
	if err != nil {
		return err
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to delete OAuth2 refresh tokens")
	}
	return nil
}

func (s *Store) DeleteExpiredOAuth2RefreshTokens(ctx context.Context) (int64, error) {
	q := qb.Q().Space(`
		DELETE FROM oauth2_refresh_token
		WHERE expires_at < NOW()
	`)

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, err
	}

	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete expired OAuth2 refresh tokens")
	}
	return result.RowsAffected()
}

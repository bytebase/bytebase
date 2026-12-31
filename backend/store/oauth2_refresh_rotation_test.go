package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"

	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
)

func TestOAuth2RefreshTokenRotation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, s, _ := testcontainer.NewMetadataDB(t)

	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-rot');
		INSERT INTO principal (name, email, password_hash) VALUES ('member', 'member@example.com', 'unused');
		INSERT INTO oauth2_client (client_id, workspace, client_secret_hash, config) VALUES
			('client-A', NULL, 'unused-hash', '{}'::jsonb),
			('client-B', NULL, 'unused-hash', '{}'::jsonb);
	`)
	require.NoError(t, err)

	seedRT := func(t *testing.T, clientID, tokenHash string, expiresAt time.Time) *store.OAuth2RefreshTokenMessage {
		t.Helper()
		created, err := s.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: tokenHash,
			ClientID:  clientID,
			UserEmail: "member@example.com",
			Workspace: "ws-rot",
			Config: &storepb.OAuth2RefreshTokenConfig{
				Resource: "https://bb.example.com/mcp",
				Scope:    "mcp:read-only",
			},
			ExpiresAt: expiresAt,
		})
		require.NoError(t, err)
		require.NotEmpty(t, created.FamilyID)
		return created
	}

	const reuseInterval = 30 * time.Second
	baseNow := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	t.Run("sequential chain rotation clears ciphertext on rotated rows", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "seq-rt1", baseNow.Add(30*24*time.Hour))

		res1, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "seq-rt1",
			NewTokenHash:       "seq-rt2",
			EncryptSuccessor:   func(familyID string) (string, error) { return "enc-rt2-" + familyID, nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, res1.Outcome)
		require.Equal(t, rt1.FamilyID, res1.FamilyID)
		require.Equal(t, "seq-rt2", res1.ActiveTokenHash)
		require.Equal(t, "enc-rt2-"+rt1.FamilyID, res1.ActiveTokenEncrypted)

		gotRT1, err := s.GetOAuth2RefreshToken(ctx, "client-A", "seq-rt1")
		require.NoError(t, err)
		require.NotNil(t, gotRT1)
		require.NotNil(t, gotRT1.RotatedAt)
		require.Empty(t, gotRT1.TokenEncrypted)

		gotRT2, err := s.GetOAuth2RefreshToken(ctx, "client-A", "seq-rt2")
		require.NoError(t, err)
		require.NotNil(t, gotRT2)
		require.Equal(t, rt1.FamilyID, gotRT2.FamilyID)
		require.Equal(t, "seq-rt1", gotRT2.ParentHash)
		require.Nil(t, gotRT2.RotatedAt)
		require.Equal(t, "enc-rt2-"+rt1.FamilyID, gotRT2.TokenEncrypted)
		require.Equal(t, "https://bb.example.com/mcp", gotRT2.Config.GetResource())
		require.Equal(t, "mcp:read-only", gotRT2.Config.GetScope())

		res2, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "seq-rt2",
			NewTokenHash:       "seq-rt3",
			EncryptSuccessor:   func(familyID string) (string, error) { return "enc-rt3-" + familyID, nil },
			NewExpiresAt:       baseNow.Add(30*24*time.Hour + time.Minute),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(time.Minute),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, res2.Outcome)
		require.Equal(t, rt1.FamilyID, res2.FamilyID)
		require.Equal(t, "seq-rt3", res2.ActiveTokenHash)

		gotRT2After, err := s.GetOAuth2RefreshToken(ctx, "client-A", "seq-rt2")
		require.NoError(t, err)
		require.NotNil(t, gotRT2After)
		require.NotNil(t, gotRT2After.RotatedAt)
		require.Empty(t, gotRT2After.TokenEncrypted, "ciphertext must be cleared when a row rotates forward")

		gotRT3, err := s.GetOAuth2RefreshToken(ctx, "client-A", "seq-rt3")
		require.NoError(t, err)
		require.NotNil(t, gotRT3)
		require.Equal(t, rt1.FamilyID, gotRT3.FamilyID)
		require.Equal(t, "seq-rt2", gotRT3.ParentHash)
		require.Nil(t, gotRT3.RotatedAt)
		require.Equal(t, "enc-rt3-"+rt1.FamilyID, gotRT3.TokenEncrypted)
	})

	t.Run("direct-parent replay after reuse interval succeeds while successor is active", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "dp-rt1", baseNow.Add(30*24*time.Hour))

		res1, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "dp-rt1",
			NewTokenHash:       "dp-rt2",
			EncryptSuccessor:   func(string) (string, error) { return "enc-dp-rt2", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, res1.Outcome)

		replayRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "dp-rt1",
			NewTokenHash:       "dp-unused",
			EncryptSuccessor:   func(string) (string, error) { return "enc-unused", nil },
			NewExpiresAt:       baseNow.Add(30*24*time.Hour + 2*time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(2 * time.Hour),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenReplayed, replayRes.Outcome)
		require.Equal(t, rt1.FamilyID, replayRes.FamilyID)
		require.Equal(t, "dp-rt2", replayRes.ActiveTokenHash)
		require.Equal(t, "enc-dp-rt2", replayRes.ActiveTokenEncrypted)
		require.True(t, replayRes.IsDirectParent)
		require.False(t, replayRes.WithinReuseWindow)
		require.True(t, replayRes.RotatedAt.Equal(baseNow))
	})

	t.Run("reuse-window replay across generations returns latest active successor", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "rw-rt1", baseNow.Add(30*24*time.Hour))

		_, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "rw-rt1",
			NewTokenHash:       "rw-rt2",
			EncryptSuccessor:   func(string) (string, error) { return "enc-rw-rt2", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)

		_, err = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "rw-rt2",
			NewTokenHash:       "rw-rt3",
			EncryptSuccessor:   func(string) (string, error) { return "enc-rw-rt3", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(5 * time.Second),
		})
		require.NoError(t, err)

		replayRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "rw-rt1",
			NewTokenHash:       "rw-unused",
			EncryptSuccessor:   func(string) (string, error) { return "enc-unused", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(10 * time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenReplayed, replayRes.Outcome)
		require.Equal(t, rt1.FamilyID, replayRes.FamilyID)
		require.Equal(t, "rw-rt3", replayRes.ActiveTokenHash)
		require.Equal(t, "enc-rw-rt3", replayRes.ActiveTokenEncrypted)
		require.False(t, replayRes.IsDirectParent)
		require.True(t, replayRes.WithinReuseWindow)
	})

	t.Run("out-of-window reuse of non-parent revokes entire family", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "reuse-rt1", baseNow.Add(30*24*time.Hour))

		_, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "reuse-rt1",
			NewTokenHash:       "reuse-rt2",
			EncryptSuccessor:   func(string) (string, error) { return "enc-reuse-rt2", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)

		_, err = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "reuse-rt2",
			NewTokenHash:       "reuse-rt3",
			EncryptSuccessor:   func(string) (string, error) { return "enc-reuse-rt3", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(5 * time.Second),
		})
		require.NoError(t, err)

		reuseRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "reuse-rt1",
			NewTokenHash:       "reuse-unused",
			EncryptSuccessor:   func(string) (string, error) { return "enc-unused", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(reuseInterval + time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenReuseDetected, reuseRes.Outcome)
		require.Equal(t, rt1.FamilyID, reuseRes.FamilyID)
		require.True(t, reuseRes.RotatedAt.Equal(baseNow))

		for _, hash := range []string{"reuse-rt1", "reuse-rt2", "reuse-rt3"} {
			got, err := s.GetOAuth2RefreshToken(ctx, "client-A", hash)
			require.NoError(t, err)
			require.Nil(t, got, "entire family must be deleted on reuse detection (%s)", hash)
		}

		afterRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "reuse-rt3",
			NewTokenHash:       "reuse-rt4",
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(reuseInterval + 2*time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenNotFound, afterRes.Outcome)
	})

	t.Run("replay unavailable when successor lacks ciphertext leaves family intact", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "unavail-rt1", baseNow.Add(30*24*time.Hour))

		res1, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "unavail-rt1",
			NewTokenHash:       "unavail-rt2",
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, res1.Outcome)

		replayRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "unavail-rt1",
			NewTokenHash:       "unavail-unused",
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(5 * time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenReplayUnavailable, replayRes.Outcome)
		require.Equal(t, rt1.FamilyID, replayRes.FamilyID)
		require.Equal(t, "unavail-rt2", replayRes.ActiveTokenHash)
		require.True(t, replayRes.IsDirectParent)
		require.True(t, replayRes.WithinReuseWindow)

		// Active successor RT2 must remain valid and rotatable.
		res2, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "unavail-rt2",
			NewTokenHash:       "unavail-rt3",
			EncryptSuccessor:   func(string) (string, error) { return "enc-unavail-rt3", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(10 * time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, res2.Outcome)
	})

	t.Run("expired presented token and expired active successor return Expired", func(t *testing.T) {
		t.Parallel()
		expiredAt := baseNow.Add(-time.Minute)
		rtExp := seedRT(t, "client-A", "exp-rt1", expiredAt)

		res, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "exp-rt1",
			NewTokenHash:       "exp-rt2",
			NewExpiresAt:       baseNow.Add(time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenExpired, res.Outcome)
		require.Equal(t, rtExp.FamilyID, res.FamilyID)
		require.True(t, res.ExpiredAt.Equal(expiredAt))

		// Unexpired rotated parent whose active successor has expired.
		rtParent := seedRT(t, "client-A", "exp-parent", baseNow.Add(2*time.Hour))
		activeExpiry := baseNow.Add(10 * time.Minute)
		_, err = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "exp-parent",
			NewTokenHash:       "exp-child",
			EncryptSuccessor:   func(string) (string, error) { return "enc-exp-child", nil },
			NewExpiresAt:       activeExpiry,
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)

		res, err = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "exp-parent",
			NewTokenHash:       "exp-unused",
			NewExpiresAt:       baseNow.Add(3 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(20 * time.Minute),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenExpired, res.Outcome)
		require.Equal(t, rtParent.FamilyID, res.FamilyID)
		require.True(t, res.ExpiredAt.Equal(activeExpiry))
	})

	t.Run("16 concurrent rotations on RT1 yield 1 Rotated and 15 Replayed with identical successor", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "race-rt1", baseNow.Add(30*24*time.Hour))

		const racers = 16
		var wg sync.WaitGroup
		results := make([]*store.RotateOAuth2RefreshTokenResult, racers)
		errs := make([]error, racers)
		start := make(chan struct{})

		for i := range racers {
			wg.Go(func() {
				newHash := fmt.Sprintf("race-rt2-%d", i)
				<-start
				results[i], errs[i] = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
					ClientID:           "client-A",
					PresentedTokenHash: "race-rt1",
					NewTokenHash:       newHash,
					EncryptSuccessor:   func(string) (string, error) { return "enc-" + newHash, nil },
					NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
					ReuseInterval:      reuseInterval,
					Now:                baseNow,
				})
			})
		}
		close(start)
		wg.Wait()

		var rotatedCount, replayedCount int
		var winningHash, winningCipher string
		for i := range racers {
			require.NoErrorf(t, errs[i], "racer %d must not error", i)
			require.NotNil(t, results[i])
			require.Equal(t, rt1.FamilyID, results[i].FamilyID)
			switch results[i].Outcome {
			case store.RotateOAuth2RefreshTokenRotated:
				rotatedCount++
			case store.RotateOAuth2RefreshTokenReplayed:
				replayedCount++
				require.True(t, results[i].IsDirectParent)
				require.True(t, results[i].WithinReuseWindow)
			default:
				require.Failf(t, "unexpected outcome", "racer %d got outcome %d", i, results[i].Outcome)
			}
			if winningHash == "" {
				winningHash = results[i].ActiveTokenHash
				winningCipher = results[i].ActiveTokenEncrypted
			} else {
				require.Equal(t, winningHash, results[i].ActiveTokenHash)
				require.Equal(t, winningCipher, results[i].ActiveTokenEncrypted)
			}
		}
		require.Equal(t, 1, rotatedCount)
		require.Equal(t, racers-1, replayedCount)
		require.NotEmpty(t, winningHash)
		require.Equal(t, "enc-"+winningHash, winningCipher)

		var activeCount, totalCount int
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT COUNT(*) FILTER (WHERE rotated_at IS NULL), COUNT(*)
			FROM oauth2_refresh_token
			WHERE family_id = $1 AND client_id = 'client-A'
		`, rt1.FamilyID).Scan(&activeCount, &totalCount))
		require.Equal(t, 1, activeCount)
		require.Equal(t, 2, totalCount)
	})

	t.Run("concurrent refresh and revoke contention has zero deadlocks and clean terminal state", func(t *testing.T) {
		t.Parallel()
		for round := range 5 {
			tokenHash := fmt.Sprintf("rev-race-rt1-%d", round)
			rt1 := seedRT(t, "client-A", tokenHash, baseNow.Add(30*24*time.Hour))

			const rotators = 8
			var wg sync.WaitGroup
			rotResults := make([]*store.RotateOAuth2RefreshTokenResult, rotators)
			rotErrs := make([]error, rotators)
			var revFamily string
			var revErr error
			start := make(chan struct{})

			for i := range rotators {
				wg.Go(func() {
					newHash := fmt.Sprintf("rev-race-rt2-%d-%d", round, i)
					<-start
					rotResults[i], rotErrs[i] = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
						ClientID:           "client-A",
						PresentedTokenHash: tokenHash,
						NewTokenHash:       newHash,
						EncryptSuccessor:   func(string) (string, error) { return "enc-" + newHash, nil },
						NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
						ReuseInterval:      reuseInterval,
						Now:                baseNow,
					})
				})
			}
			wg.Go(func() {
				<-start
				revFamily, revErr = s.RevokeOAuth2RefreshTokenByHash(ctx, "client-A", tokenHash)
			})
			close(start)
			wg.Wait()

			require.NoError(t, revErr)
			require.Equal(t, rt1.FamilyID, revFamily)
			for i := range rotators {
				require.NoError(t, rotErrs[i])
				require.Contains(t, []store.RotateOAuth2RefreshTokenOutcome{
					store.RotateOAuth2RefreshTokenRotated,
					store.RotateOAuth2RefreshTokenReplayed,
					store.RotateOAuth2RefreshTokenNotFound,
				}, rotResults[i].Outcome)
			}

			var remaining int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM oauth2_refresh_token WHERE family_id = $1 AND client_id = 'client-A'
			`, rt1.FamilyID).Scan(&remaining))
			require.Zero(t, remaining, "revoked family must have zero rows remaining")
		}
	})

	t.Run("concurrent RT1 and RT2 overlapping refresh contention has zero deadlocks", func(t *testing.T) {
		t.Parallel()
		for round := range 5 {
			rt1Hash := fmt.Sprintf("ov-rt1-%d", round)
			rt2Hash := fmt.Sprintf("ov-rt2-%d", round)
			rt1 := seedRT(t, "client-A", rt1Hash, baseNow.Add(30*24*time.Hour))

			_, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
				ClientID:           "client-A",
				PresentedTokenHash: rt1Hash,
				NewTokenHash:       rt2Hash,
				EncryptSuccessor:   func(string) (string, error) { return "enc-" + rt2Hash, nil },
				NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
				ReuseInterval:      reuseInterval,
				Now:                baseNow,
			})
			require.NoError(t, err)

			const perToken = 6
			var wg sync.WaitGroup
			rt1Res := make([]*store.RotateOAuth2RefreshTokenResult, perToken)
			rt1Err := make([]error, perToken)
			rt2Res := make([]*store.RotateOAuth2RefreshTokenResult, perToken)
			rt2Err := make([]error, perToken)
			start := make(chan struct{})

			for i := range perToken {
				wg.Go(func() {
					<-start
					rt1Res[i], rt1Err[i] = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
						ClientID:           "client-A",
						PresentedTokenHash: rt1Hash,
						NewTokenHash:       fmt.Sprintf("ov-unused-%d-%d", round, i),
						EncryptSuccessor:   func(string) (string, error) { return "enc-unused", nil },
						NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
						ReuseInterval:      reuseInterval,
						Now:                baseNow.Add(5 * time.Second),
					})
				})
				wg.Go(func() {
					newHash := fmt.Sprintf("ov-rt3-%d-%d", round, i)
					<-start
					rt2Res[i], rt2Err[i] = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
						ClientID:           "client-A",
						PresentedTokenHash: rt2Hash,
						NewTokenHash:       newHash,
						EncryptSuccessor:   func(string) (string, error) { return "enc-" + newHash, nil },
						NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
						ReuseInterval:      reuseInterval,
						Now:                baseNow.Add(5 * time.Second),
					})
				})
			}
			close(start)
			wg.Wait()

			var rt2Rotated int
			var rt3Hash string
			for i := range perToken {
				require.NoError(t, rt2Err[i])
				switch rt2Res[i].Outcome {
				case store.RotateOAuth2RefreshTokenRotated:
					rt2Rotated++
					rt3Hash = rt2Res[i].ActiveTokenHash
				case store.RotateOAuth2RefreshTokenReplayed:
					if rt3Hash != "" {
						require.Equal(t, rt3Hash, rt2Res[i].ActiveTokenHash)
					}
				default:
					require.Failf(t, "unexpected RT2 outcome", "%d", rt2Res[i].Outcome)
				}
			}
			require.Equal(t, 1, rt2Rotated)
			require.NotEmpty(t, rt3Hash)

			for i := range perToken {
				require.NoError(t, rt1Err[i])
				require.Equal(t, store.RotateOAuth2RefreshTokenReplayed, rt1Res[i].Outcome)
				require.Contains(t, []string{rt2Hash, rt3Hash}, rt1Res[i].ActiveTokenHash)
			}

			var activeCount, totalCount int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT COUNT(*) FILTER (WHERE rotated_at IS NULL), COUNT(*)
				FROM oauth2_refresh_token
				WHERE family_id = $1 AND client_id = 'client-A'
			`, rt1.FamilyID).Scan(&activeCount, &totalCount))
			require.Equal(t, 1, activeCount)
			require.Equal(t, 3, totalCount)

			gotRT2, err := s.GetOAuth2RefreshToken(ctx, "client-A", rt2Hash)
			require.NoError(t, err)
			require.NotNil(t, gotRT2)
			require.Empty(t, gotRT2.TokenEncrypted)

			gotRT3, err := s.GetOAuth2RefreshToken(ctx, "client-A", rt3Hash)
			require.NoError(t, err)
			require.NotNil(t, gotRT3)
			require.Nil(t, gotRT3.RotatedAt)
			require.Equal(t, "enc-"+rt3Hash, gotRT3.TokenEncrypted)
		}
	})

	t.Run("cross-client isolation blocks rotate, replay, and revoke", func(t *testing.T) {
		t.Parallel()
		rt1 := seedRT(t, "client-A", "iso-rt1", baseNow.Add(30*24*time.Hour))

		res, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-B",
			PresentedTokenHash: "iso-rt1",
			NewTokenHash:       "iso-hijack",
			EncryptSuccessor:   func(string) (string, error) { return "enc-hijack", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenNotFound, res.Outcome)

		revokedFamily, err := s.RevokeOAuth2RefreshTokenByHash(ctx, "client-B", "iso-rt1")
		require.NoError(t, err)
		require.Empty(t, revokedFamily)

		require.NoError(t, s.DeleteOAuth2RefreshTokenFamily(ctx, "client-B", rt1.FamilyID))

		// Client A rotates RT1 -> RT2; Client B still cannot replay or revoke either row.
		rotRes, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "iso-rt1",
			NewTokenHash:       "iso-rt2",
			EncryptSuccessor:   func(string) (string, error) { return "enc-iso-rt2", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, rotRes.Outcome)

		replayB, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-B",
			PresentedTokenHash: "iso-rt1",
			NewTokenHash:       "iso-hijack-2",
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow.Add(5 * time.Second),
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenNotFound, replayB.Outcome)

		gotA, err := s.GetOAuth2RefreshToken(ctx, "client-A", "iso-rt2")
		require.NoError(t, err)
		require.NotNil(t, gotA)
		require.Nil(t, gotA.RotatedAt)
	})

	t.Run("revoke by hash deletes entire family whether given rotated or active token", func(t *testing.T) {
		t.Parallel()
		// Case 1: revoke using rotated RT1 deletes active RT2 as well.
		rt1 := seedRT(t, "client-A", "rev-old-rt1", baseNow.Add(30*24*time.Hour))
		_, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "rev-old-rt1",
			NewTokenHash:       "rev-old-rt2",
			EncryptSuccessor:   func(string) (string, error) { return "enc-rev-old-rt2", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)

		familyID, err := s.RevokeOAuth2RefreshTokenByHash(ctx, "client-A", "rev-old-rt1")
		require.NoError(t, err)
		require.Equal(t, rt1.FamilyID, familyID)

		got1, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rev-old-rt1")
		require.NoError(t, err)
		require.Nil(t, got1)
		got2, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rev-old-rt2")
		require.NoError(t, err)
		require.Nil(t, got2)

		// Case 2: revoke using active RT4 deletes rotated RT3 as well.
		rt3 := seedRT(t, "client-A", "rev-act-rt3", baseNow.Add(30*24*time.Hour))
		_, err = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "rev-act-rt3",
			NewTokenHash:       "rev-act-rt4",
			EncryptSuccessor:   func(string) (string, error) { return "enc-rev-act-rt4", nil },
			NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)

		familyID, err = s.RevokeOAuth2RefreshTokenByHash(ctx, "client-A", "rev-act-rt4")
		require.NoError(t, err)
		require.Equal(t, rt3.FamilyID, familyID)

		got3, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rev-act-rt3")
		require.NoError(t, err)
		require.Nil(t, got3)
		got4, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rev-act-rt4")
		require.NoError(t, err)
		require.Nil(t, got4)

		// Case 3: unknown hash returns empty family ID without error.
		unknownFamily, err := s.RevokeOAuth2RefreshTokenByHash(ctx, "client-A", "never-existed")
		require.NoError(t, err)
		require.Empty(t, unknownFamily)
	})

	t.Run("orphan rotated row without active successor triggers reuse detection and cleans family", func(t *testing.T) {
		t.Parallel()
		rotatedAt := baseNow.Add(-time.Minute)
		orphan, err := s.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: "orphan-rot-1",
			ClientID:  "client-A",
			UserEmail: "member@example.com",
			Workspace: "ws-rot",
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: "https://bb.example.com/mcp"},
			ExpiresAt: baseNow.Add(time.Hour),
			RotatedAt: &rotatedAt,
		})
		require.NoError(t, err)

		res, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
			ClientID:           "client-A",
			PresentedTokenHash: "orphan-rot-1",
			NewTokenHash:       "orphan-unused",
			NewExpiresAt:       baseNow.Add(2 * time.Hour),
			ReuseInterval:      reuseInterval,
			Now:                baseNow,
		})
		require.NoError(t, err)
		require.Equal(t, store.RotateOAuth2RefreshTokenReuseDetected, res.Outcome)
		require.Equal(t, orphan.FamilyID, res.FamilyID)
		require.True(t, res.RotatedAt.Equal(rotatedAt))

		got, err := s.GetOAuth2RefreshToken(ctx, "client-A", "orphan-rot-1")
		require.NoError(t, err)
		require.Nil(t, got)
	})

	t.Run("deterministic lock interleaving with principal email update avoids deadlock and follows cascade", func(t *testing.T) {
		t.Parallel()
		const (
			oldEmail = "rename-interleave-old@example.com"
			newEmail = "rename-interleave-new@example.com"
		)
		user, err := s.CreateUser(ctx, &store.UserMessage{
			Name:         "Rename Interleave",
			Email:        oldEmail,
			PasswordHash: "unused",
			Profile:      &storepb.UserProfile{},
		})
		require.NoError(t, err)

		rt1, err := s.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: "rename-interleave-rt1",
			ClientID:  "client-A",
			UserEmail: oldEmail,
			Workspace: "ws-rot",
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: "https://bb.example.com/mcp", Scope: "mcp:read-only"},
			ExpiresAt: baseNow.Add(30 * 24 * time.Hour),
		})
		require.NoError(t, err)

		// Hold FOR UPDATE on principal before cascading, reproducing the exact
		// window in Store.UpdateUserEmail where locking oauth2_refresh_token
		// before principal would deadlock on ON UPDATE CASCADE.
		emailTx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer emailTx.Rollback()

		var holderPID int
		require.NoError(t, emailTx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID))
		var lockedID int
		require.NoError(t, emailTx.QueryRowContext(ctx, `
			SELECT id FROM principal WHERE id = $1 FOR UPDATE
		`, user.ID).Scan(&lockedID))
		require.Equal(t, user.ID, lockedID)

		var (
			rotRes *store.RotateOAuth2RefreshTokenResult
			rotErr error
			done   = make(chan struct{})
		)
		go func() {
			defer close(done)
			rotRes, rotErr = s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
				ClientID:           "client-A",
				PresentedTokenHash: "rename-interleave-rt1",
				NewTokenHash:       "rename-interleave-rt2",
				EncryptSuccessor:   func(string) (string, error) { return "enc-rename-rt2", nil },
				NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
				ReuseInterval:      reuseInterval,
				Now:                baseNow,
			})
		}()

		// Wait until RotateOAuth2RefreshToken is deterministically blocked on emailTx.
		require.Eventually(t, func() bool {
			var waiting bool
			err := db.QueryRowContext(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM pg_locks waiter
					JOIN pg_locks holder
					  ON waiter.locktype = 'transactionid'
					 AND holder.locktype = 'transactionid'
					 AND waiter.transactionid = holder.transactionid
					WHERE holder.pid = $1
					  AND holder.granted
					  AND NOT waiter.granted
				)
			`, holderPID).Scan(&waiting)
			return err == nil && waiting
		}, 5*time.Second, 10*time.Millisecond, "rotation must block on principal before touching oauth2_refresh_token")

		// Now cascade the email rename onto oauth2_refresh_token and commit.
		// Pre-fix code deadlocked here because rotation already locked RT1.
		_, err = emailTx.ExecContext(ctx, `UPDATE principal SET email = $1 WHERE id = $2`, newEmail, user.ID)
		require.NoError(t, err)
		require.NoError(t, emailTx.Commit())

		<-done
		require.NoError(t, rotErr)
		require.NotNil(t, rotRes)
		require.Equal(t, store.RotateOAuth2RefreshTokenRotated, rotRes.Outcome)
		require.Equal(t, rt1.FamilyID, rotRes.FamilyID)
		require.Equal(t, newEmail, rotRes.UserEmail)
		require.Equal(t, "rename-interleave-rt2", rotRes.ActiveTokenHash)

		gotRT1, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rename-interleave-rt1")
		require.NoError(t, err)
		require.NotNil(t, gotRT1)
		require.Equal(t, newEmail, gotRT1.UserEmail)
		require.NotNil(t, gotRT1.RotatedAt)

		gotRT2, err := s.GetOAuth2RefreshToken(ctx, "client-A", "rename-interleave-rt2")
		require.NoError(t, err)
		require.NotNil(t, gotRT2)
		require.Equal(t, newEmail, gotRT2.UserEmail)
		require.Nil(t, gotRT2.RotatedAt)
	})

	t.Run("concurrent UpdateUserEmail and refresh token rotation contention has zero deadlocks", func(t *testing.T) {
		t.Parallel()
		user, err := s.CreateUser(ctx, &store.UserMessage{
			Name:         "Email Stress",
			Email:        "email-stress-0@example.com",
			PasswordHash: "unused",
			Profile:      &storepb.UserProfile{},
		})
		require.NoError(t, err)

		rt0, err := s.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: "email-stress-rt-0",
			ClientID:  "client-A",
			UserEmail: user.Email,
			Workspace: "ws-rot",
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: "https://bb.example.com/mcp", Scope: "mcp:read-only"},
			ExpiresAt: baseNow.Add(30 * 24 * time.Hour),
		})
		require.NoError(t, err)

		const steps = 15
		var (
			wg        sync.WaitGroup
			emailErr  error
			rotErr    error
			finalUser = user
			start     = make(chan struct{})
		)

		wg.Go(func() {
			<-start
			cur := user
			for i := 1; i <= steps; i++ {
				nextEmail := fmt.Sprintf("email-stress-%d@example.com", i)
				updated, err := s.UpdateUserEmail(ctx, cur, nextEmail)
				if err != nil {
					emailErr = err
					return
				}
				cur = updated
			}
			finalUser = cur
		})

		wg.Go(func() {
			<-start
			activeHash := "email-stress-rt-0"
			for i := 1; i <= steps; i++ {
				nextHash := fmt.Sprintf("email-stress-rt-%d", i)
				res, err := s.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
					ClientID:           "client-A",
					PresentedTokenHash: activeHash,
					NewTokenHash:       nextHash,
					EncryptSuccessor:   func(string) (string, error) { return "enc-" + nextHash, nil },
					NewExpiresAt:       baseNow.Add(30 * 24 * time.Hour),
					ReuseInterval:      reuseInterval,
					Now:                baseNow.Add(time.Duration(i) * time.Second),
				})
				if err != nil {
					rotErr = err
					return
				}
				if res.Outcome != store.RotateOAuth2RefreshTokenRotated {
					rotErr = errors.Errorf("step %d: expected Rotated, got outcome %d", i, res.Outcome)
					return
				}
				activeHash = nextHash
			}
		})

		close(start)
		wg.Wait()

		require.NoError(t, emailErr)
		require.NoError(t, rotErr)
		require.Equal(t, fmt.Sprintf("email-stress-%d@example.com", steps), finalUser.Email)

		var activeCount, totalCount, mismatchedEmailCount int
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT
				COUNT(*) FILTER (WHERE rotated_at IS NULL),
				COUNT(*),
				COUNT(*) FILTER (WHERE user_email <> $2)
			FROM oauth2_refresh_token
			WHERE family_id = $1 AND client_id = 'client-A'
		`, rt0.FamilyID, finalUser.Email).Scan(&activeCount, &totalCount, &mismatchedEmailCount))
		require.Equal(t, 1, activeCount)
		require.Equal(t, steps+1, totalCount)
		require.Zero(t, mismatchedEmailCount, "all rows in the family must carry the final cascaded email")
	})
}

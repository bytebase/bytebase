package oauth2

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestRefreshTokenIdempotentRotationAndReuseDetection(t *testing.T) {
	const testUA = "mcp-client/rotation-test"
	baseNow := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)

	t.Run("16 concurrent refresh requests all receive 200 with identical RT2", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		rt1 := "bb_refresh_concurrent_http_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		const racers = 16
		var wg sync.WaitGroup
		statuses := make([]int, racers)
		bodies := make([][]byte, racers)
		start := make(chan struct{})

		for i := range racers {
			wg.Go(func() {
				<-start
				statuses[i], bodies[i] = f.postForm("/api/oauth2/token", url.Values{
					"grant_type":    {"refresh_token"},
					"client_id":     {f.clientID},
					"refresh_token": {rt1},
				}, testUA)
			})
		}
		close(start)
		wg.Wait()

		var rt2 string
		secrets := []string{rt1}
		for i := range racers {
			require.Equal(t, http.StatusOK, statuses[i], "racer %d failed: %s", i, string(bodies[i]))
			var resp tokenResponse
			require.NoError(t, json.Unmarshal(bodies[i], &resp))
			require.NotEmpty(t, resp.AccessToken)
			require.NotEmpty(t, resp.RefreshToken)
			secrets = append(secrets, resp.AccessToken)
			if rt2 == "" {
				rt2 = resp.RefreshToken
				secrets = append(secrets, rt2)
			} else {
				require.Equal(t, rt2, resp.RefreshToken, "all concurrent callers must receive the exact same successor refresh token")
			}
		}
		require.NotEqual(t, rt1, rt2)

		rt2Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.NotNil(t, rt2Row)
		require.NotEmpty(t, rt2Row.TokenEncrypted)
		secrets = append(secrets, rt2Row.TokenEncrypted)

		issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issued, racers)
		var freshCount, replayCount int
		for _, entry := range issued {
			require.Equal(t, seeded.FamilyID, entry["family_id"])
			require.Equal(t, tokenHashPrefix(auth.HashToken(rt1)), entry["old_token_hash"])
			require.Equal(t, tokenHashPrefix(auth.HashToken(rt2)), entry["new_token_hash"])
			if replayed, ok := entry["replayed"].(bool); ok && replayed {
				replayCount++
				require.Equal(t, "direct_parent,reuse_window", entry["reuse_cause"])
			} else {
				freshCount++
				require.Nil(t, entry["reuse_cause"])
			}
		}
		require.Equal(t, 1, freshCount)
		require.Equal(t, racers-1, replayCount)

		// RT2 subsequently rotates forward to RT3.
		logs.reset()
		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp3 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp3))
		require.NotEmpty(t, resp3.RefreshToken)
		require.NotEqual(t, rt2, resp3.RefreshToken)
		secrets = append(secrets, resp3.RefreshToken, resp3.AccessToken)

		rt3Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(resp3.RefreshToken))
		require.NoError(t, err)
		require.NotNil(t, rt3Row)
		require.NotEmpty(t, rt3Row.TokenEncrypted)
		secrets = append(secrets, rt3Row.TokenEncrypted)

		issuedAfter := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issuedAfter, 1)
		require.Nil(t, issuedAfter[0]["replayed"])
		require.Equal(t, seeded.FamilyID, issuedAfter[0]["family_id"])

		allLogs := logs.allRaw()
		for _, secret := range secrets {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("direct-parent replay after reuse interval succeeds while RT2 is unused", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		now := baseNow
		f.svc.now = func() time.Time { return now }

		rt1 := "bb_refresh_direct_parent_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp1 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp1))
		rt2 := resp1.RefreshToken

		rt2Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.NotNil(t, rt2Row)
		require.NotEmpty(t, rt2Row.TokenEncrypted)

		// Advance clock 2 hours past the 30s reuse interval while RT2 stays unused.
		logs.reset()
		now = baseNow.Add(2 * time.Hour)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp2 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp2))
		require.Equal(t, rt2, resp2.RefreshToken)

		issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issued, 1)
		require.Equal(t, seeded.FamilyID, issued[0]["family_id"])
		require.Equal(t, true, issued[0]["replayed"])
		require.Equal(t, "direct_parent", issued[0]["reuse_cause"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rt1)), issued[0]["old_token_hash"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rt2)), issued[0]["new_token_hash"])

		allLogs := logs.allRaw()
		for _, secret := range []string{rt1, rt2, resp1.AccessToken, resp2.AccessToken, rt2Row.TokenEncrypted} {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("reuse-window replay across generations returns RT3", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		now := baseNow
		f.svc.now = func() time.Time { return now }

		rt1 := "bb_refresh_reuse_window_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp1 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp1))
		rt2 := resp1.RefreshToken

		now = baseNow.Add(5 * time.Second)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp2 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp2))
		rt3 := resp2.RefreshToken

		rt3Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt3))
		require.NoError(t, err)
		require.NotNil(t, rt3Row)
		require.NotEmpty(t, rt3Row.TokenEncrypted)

		// Replay RT1 within the 30s reuse interval: must return RT3.
		logs.reset()
		now = baseNow.Add(10 * time.Second)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp3 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp3))
		require.Equal(t, rt3, resp3.RefreshToken)

		issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issued, 1)
		require.Equal(t, seeded.FamilyID, issued[0]["family_id"])
		require.Equal(t, true, issued[0]["replayed"])
		require.Equal(t, "reuse_window", issued[0]["reuse_cause"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rt1)), issued[0]["old_token_hash"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rt3)), issued[0]["new_token_hash"])

		allLogs := logs.allRaw()
		for _, secret := range []string{rt1, rt2, rt3, resp1.AccessToken, resp2.AccessToken, resp3.AccessToken, rt3Row.TokenEncrypted} {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("out-of-window reuse detects theft and revokes entire family", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		now := baseNow
		f.svc.now = func() time.Time { return now }

		rt1 := "bb_refresh_reuse_detect_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp1 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp1))
		rt2 := resp1.RefreshToken

		now = baseNow.Add(5 * time.Second)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp2 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp2))
		rt3 := resp2.RefreshToken

		rt3Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt3))
		require.NoError(t, err)
		require.NotNil(t, rt3Row)
		rt3Cipher := rt3Row.TokenEncrypted

		// Advance past 30s reuse interval and replay RT1 -> reuse_detected.
		logs.reset()
		now = baseNow.Add(31 * time.Second)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		require.Contains(t, string(body), `"invalid_grant"`)

		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "reuse_detected", rejected[0]["reason"])
		require.Equal(t, seeded.FamilyID, rejected[0]["family_id"])
		require.NotEmpty(t, rejected[0]["rotated_at"])

		// Active RT3 was revoked as part of family revocation.
		logs.reset()
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt3},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "not_found", rejected[0]["reason"])

		allLogs := logs.allRaw()
		for _, secret := range []string{rt1, rt2, rt3, resp1.AccessToken, resp2.AccessToken, rt3Cipher} {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("pre-mutation rejections do not rotate or revoke family", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		rt1 := "bb_refresh_premutation_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-write", baseNow.Add(30*24*time.Hour))

		// 1. resource_mismatch
		status, _ := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
			"resource":      {"https://evil.example.com/mcp"},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status)

		// 2. scope_mismatch (narrower scope than consented is refused)
		status, _ = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
			"scope":         {"mcp:read-only"},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status)

		// 3. mcp_ceiling_refused (503)
		origCeiling := f.svc.mcpCeiling
		f.svc.mcpCeiling = fakeMCPCeilingReader{fn: func(context.Context, string) (*storepb.MCPSetting, error) {
			return &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED}, nil
		}}
		status, _ = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		f.svc.mcpCeiling = origCeiling
		require.Equal(t, http.StatusServiceUnavailable, status)

		// RT1 is still unrotated and active.
		row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt1))
		require.NoError(t, err)
		require.NotNil(t, row)
		require.Nil(t, row.RotatedAt)

		// Valid refresh now rotates RT1 -> RT2 cleanly without replay.
		logs.reset()
		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issued, 1)
		require.Equal(t, seeded.FamilyID, issued[0]["family_id"])
		require.Nil(t, issued[0]["replayed"])
	})

	t.Run("deactivated user revokes entire token family", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		_, err := f.stores.DeactivateUser(t.Context(), f.user, &store.UpdateUserMessage{}, false)
		require.NoError(t, err)

		// Seed a rotated RT1 and active RT2 in the same family to simulate a grant
		// racing with deactivation.
		rt1 := "bb_refresh_deact_family_rt1_0123456789"
		rt2 := "bb_refresh_deact_family_rt2_0123456789"
		rotatedAt := baseNow.Add(-time.Minute)
		seededRT1, err := f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash: auth.HashToken(rt1),
			ClientID:  f.clientID,
			UserEmail: f.user.Email,
			Workspace: f.workspaceID,
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt: baseNow.Add(30 * 24 * time.Hour),
			RotatedAt: &rotatedAt,
		})
		require.NoError(t, err)
		_, err = f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash:  auth.HashToken(rt2),
			ClientID:   f.clientID,
			UserEmail:  f.user.Email,
			Workspace:  f.workspaceID,
			Config:     &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt:  baseNow.Add(30 * 24 * time.Hour),
			FamilyID:   seededRT1.FamilyID,
			ParentHash: auth.HashToken(rt1),
		})
		require.NoError(t, err)

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "user_deactivated", rejected[0]["reason"])
		require.Equal(t, seededRT1.FamilyID, rejected[0]["family_id"])

		gotRT1, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt1))
		require.NoError(t, err)
		require.Nil(t, gotRT1)
		gotRT2, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.Nil(t, gotRT2)
	})

	t.Run("SaaS non-member revokes entire token family", func(t *testing.T) {
		f := newTokenLoggingFixture(t, true)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		otherUser, err := f.stores.CreateUser(t.Context(), &store.UserMessage{
			Name:         "Other Owner",
			Email:        "owner@example.com",
			PasswordHash: "unused",
			Profile:      &storepb.UserProfile{},
		})
		require.NoError(t, err)
		const otherWS = "ws-nonmember-family"
		_, err = f.stores.CreateWorkspace(t.Context(), &store.WorkspaceMessage{
			ResourceID: otherWS,
			Payload:    &storepb.WorkspacePayload{},
		}, otherUser.Email)
		require.NoError(t, err)

		rt1 := "bb_refresh_nonmember_family_rt1_0123456789"
		rt2 := "bb_refresh_nonmember_family_rt2_0123456789"
		rotatedAt := baseNow.Add(-time.Minute)
		seededRT1, err := f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash: auth.HashToken(rt1),
			ClientID:  f.clientID,
			UserEmail: f.user.Email,
			Workspace: otherWS,
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt: baseNow.Add(30 * 24 * time.Hour),
			RotatedAt: &rotatedAt,
		})
		require.NoError(t, err)
		_, err = f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash:  auth.HashToken(rt2),
			ClientID:   f.clientID,
			UserEmail:  f.user.Email,
			Workspace:  otherWS,
			Config:     &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt:  baseNow.Add(30 * 24 * time.Hour),
			FamilyID:   seededRT1.FamilyID,
			ParentHash: auth.HashToken(rt1),
		})
		require.NoError(t, err)

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "workspace_not_member", rejected[0]["reason"])
		require.Equal(t, seededRT1.FamilyID, rejected[0]["family_id"])

		gotRT1, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt1))
		require.NoError(t, err)
		require.Nil(t, gotRT1)
		gotRT2, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.Nil(t, gotRT2)
	})

	t.Run("revoking rotated RT1 revokes active RT2 as well", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		rt1 := "bb_refresh_revoke_family_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp))
		rt2 := resp.RefreshToken

		rt2Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.NotNil(t, rt2Row)
		rt2Cipher := rt2Row.TokenEncrypted

		logs.reset()
		status, body = f.postForm("/api/oauth2/revoke", url.Values{
			"client_id": {f.clientID},
			"token":     {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))

		revoked := findLogByMsg(logs.entries(t), "OAuth2 refresh token revoked")
		require.Len(t, revoked, 1)
		require.Equal(t, seeded.FamilyID, revoked[0]["family_id"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rt1)), revoked[0]["token_hash"])

		// Active RT2 is revoked too.
		logs.reset()
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "not_found", rejected[0]["reason"])

		allLogs := logs.allRaw()
		for _, secret := range []string{rt1, rt2, resp.AccessToken, rt2Cipher} {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("undecryptable successor ciphertext rejects replay without revoking active RT2", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		now := baseNow
		f.svc.now = func() time.Time { return now }

		rt1 := "bb_refresh_secret_rotate_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(30*24*time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp1 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp1))
		rt2 := resp1.RefreshToken

		rt2Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt2))
		require.NoError(t, err)
		require.NotNil(t, rt2Row)
		rt2Cipher := rt2Row.TokenEncrypted

		// Simulate secret rotation: RT2's ciphertext was encrypted under the old secret.
		f.svc.secret = "rotated-deployment-signing-secret"
		logs.reset()
		now = baseNow.Add(5 * time.Second)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		require.Contains(t, string(body), `"invalid_grant"`)

		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "successor_decrypt_failed", rejected[0]["reason"])
		require.Equal(t, seeded.FamilyID, rejected[0]["family_id"])
		require.NotEmpty(t, rejected[0]["rotated_at"])

		// Active RT2 must remain valid and rotate cleanly to RT3 under the new secret.
		logs.reset()
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp2 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp2))
		require.NotEmpty(t, resp2.RefreshToken)
		require.NotEqual(t, rt2, resp2.RefreshToken)

		rt3Row, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(resp2.RefreshToken))
		require.NoError(t, err)
		require.NotNil(t, rt3Row)

		allLogs := logs.allRaw()
		for _, secret := range []string{rt1, rt2, resp2.RefreshToken, resp1.AccessToken, resp2.AccessToken, rt2Cipher, rt3Row.TokenEncrypted} {
			require.NotContains(t, allLogs, secret)
		}
	})

	t.Run("expired rotated grandparent deletes only itself and leaves active successor usable", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		now := baseNow
		f.svc.now = func() time.Time { return now }

		rt1 := "bb_refresh_exp_grandparent_rt1_0123456789abcdef"
		seeded := f.seedRefreshToken(t, rt1, f.clientID, f.workspaceID, testResource, "mcp:read-only", baseNow.Add(time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
		var resp1 tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp1))
		rt2 := resp1.RefreshToken

		// Advance past RT1's 1h expiry while RT2 (30-day expiry) is still valid.
		logs.reset()
		now = baseNow.Add(2 * time.Hour)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "expired", rejected[0]["reason"])
		require.Equal(t, seeded.FamilyID, rejected[0]["family_id"])

		// RT1 was cleaned up, while active RT2 remains intact and rotates cleanly.
		gotRT1, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(rt1))
		require.NoError(t, err)
		require.Nil(t, gotRT1)

		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
	})

	t.Run("missing successor ciphertext rejects replay as successor_unavailable without revoking active RT2", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		f.svc.now = func() time.Time { return baseNow }

		rt1 := "bb_refresh_legacy_successor_rt1_0123456789"
		rt2 := "bb_refresh_legacy_successor_rt2_0123456789"
		rotatedAt := baseNow.Add(-5 * time.Second)
		seededRT1, err := f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash: auth.HashToken(rt1),
			ClientID:  f.clientID,
			UserEmail: f.user.Email,
			Workspace: f.workspaceID,
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt: baseNow.Add(30 * 24 * time.Hour),
			RotatedAt: &rotatedAt,
		})
		require.NoError(t, err)
		_, err = f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
			TokenHash:  auth.HashToken(rt2),
			ClientID:   f.clientID,
			UserEmail:  f.user.Email,
			Workspace:  f.workspaceID,
			Config:     &storepb.OAuth2RefreshTokenConfig{Resource: testResource, Scope: "mcp:read-only"},
			ExpiresAt:  baseNow.Add(30 * 24 * time.Hour),
			FamilyID:   seededRT1.FamilyID,
			ParentHash: auth.HashToken(rt1),
		})
		require.NoError(t, err)

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt1},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "successor_unavailable", rejected[0]["reason"])
		require.Equal(t, seededRT1.FamilyID, rejected[0]["family_id"])
		require.NotEmpty(t, rejected[0]["rotated_at"])

		// Active RT2 remains usable.
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rt2},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))
	})
}

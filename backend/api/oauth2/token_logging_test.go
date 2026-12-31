package oauth2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	stdlog "log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

type lockedLogWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedLogWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

type logCapture struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	offset int
}

// captureOAuth2Logs redirects slog.Default to a JSON buffer until the test
// ends. Tests calling this must not call t.Parallel().
func captureOAuth2Logs(t *testing.T) *logCapture {
	t.Helper()
	capture := &logCapture{}
	prev, prevWriter, prevFlags := slog.Default(), stdlog.Writer(), stdlog.Flags()
	// slog.SetDefault redirects the standard log package; restore both on cleanup.
	t.Cleanup(func() {
		slog.SetDefault(prev)
		stdlog.SetOutput(prevWriter)
		stdlog.SetFlags(prevFlags)
	})
	slog.SetDefault(slog.New(slog.NewJSONHandler(
		lockedLogWriter{mu: &capture.mu, w: &capture.buf},
		&slog.HandlerOptions{Level: slog.LevelDebug},
	)))
	return capture
}

func (c *logCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset = c.buf.Len()
}

func (c *logCapture) raw() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.buf.Bytes()[c.offset:])
}

func (c *logCapture) allRaw() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func (c *logCapture) entries(t *testing.T) []map[string]any {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []map[string]any
	for _, raw := range bytes.Split(c.buf.Bytes()[c.offset:], []byte("\n")) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var entry map[string]any
		require.NoError(t, json.Unmarshal(trimmed, &entry), "expected valid JSON log line: %q", string(trimmed))
		out = append(out, entry)
	}
	return out
}

func findLogByMsg(entries []map[string]any, msg string) []map[string]any {
	var matched []map[string]any
	for _, entry := range entries {
		if entry["msg"] == msg {
			matched = append(matched, entry)
		}
	}
	return matched
}

type fakeMCPCeilingReader struct {
	fn func(ctx context.Context, workspace string) (*storepb.MCPSetting, error)
}

func (f fakeMCPCeilingReader) GetMCPSettings(ctx context.Context, workspace string) (*storepb.MCPSetting, error) {
	return f.fn(ctx, workspace)
}

type tokenLoggingFixture struct {
	stores      *store.Store
	svc         *Service
	echo        *echo.Echo
	user        *store.UserMessage
	workspaceID string
	clientID    string
	redirectURI string
}

func newTokenLoggingFixture(t *testing.T, saas bool) *tokenLoggingFixture {
	t.Helper()
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)

	const (
		workspaceID = "ws-logging"
		clientID    = "bb_oauth_client_logging"
		redirectURI = "http://localhost/callback"
		secret      = "test-signing-secret"
	)

	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name:         "Logging User",
		Email:        "member@example.com",
		PasswordHash: "unused",
		Profile:      &storepb.UserProfile{},
	})
	require.NoError(t, err)

	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID,
		Payload:    &storepb.WorkspacePayload{},
	}, user.Email)
	require.NoError(t, err)

	_, err = stores.CreateOAuth2Client(ctx, &store.OAuth2ClientMessage{
		ClientID: clientID,
		Config: &storepb.OAuth2ClientConfig{
			RedirectUris:            []string{redirectURI},
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			TokenEndpointAuthMethod: "none",
		},
	})
	require.NoError(t, err)

	svc := NewService(stores, &config.Profile{
		ExternalURL: "https://bb.example.com",
		SaaS:        saas,
	}, secret)
	e := echo.New()
	svc.RegisterRoutes(e)

	return &tokenLoggingFixture{
		stores:      stores,
		svc:         svc,
		echo:        e,
		user:        user,
		workspaceID: workspaceID,
		clientID:    clientID,
		redirectURI: redirectURI,
	}
}

func (f *tokenLoggingFixture) postForm(path string, form url.Values, userAgent string) (int, []byte) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	rec := httptest.NewRecorder()
	f.echo.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (f *tokenLoggingFixture) seedRefreshToken(t *testing.T, rawToken, clientID, workspaceID, resource, scope string, expiresAt time.Time) *store.OAuth2RefreshTokenMessage {
	t.Helper()
	created, err := f.stores.CreateOAuth2RefreshToken(t.Context(), &store.OAuth2RefreshTokenMessage{
		TokenHash: auth.HashToken(rawToken),
		ClientID:  clientID,
		UserEmail: f.user.Email,
		Workspace: workspaceID,
		Config: &storepb.OAuth2RefreshTokenConfig{
			Resource: resource,
			Scope:    scope,
		},
		ExpiresAt: expiresAt,
	})
	require.NoError(t, err)
	return created
}

func (f *tokenLoggingFixture) seedAuthCode(t *testing.T, rawCode, clientID, workspaceID, redirectURI, verifier, resource, scope string, expiresAt time.Time) {
	t.Helper()
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	_, err := f.stores.CreateOAuth2AuthorizationCode(t.Context(), &store.OAuth2AuthorizationCodeMessage{
		Code:      rawCode,
		ClientID:  clientID,
		UserEmail: f.user.Email,
		Workspace: workspaceID,
		Config: &storepb.OAuth2AuthorizationCodeConfig{
			RedirectUri:         redirectURI,
			CodeChallenge:       challenge,
			CodeChallengeMethod: "S256",
			Resource:            resource,
			Scope:               scope,
		},
		ExpiresAt: expiresAt,
	})
	require.NoError(t, err)
}

func TestRefreshTokenLoggingSuccessAndFailures(t *testing.T) {
	const testUA = "mcp-client/1.2.3"

	t.Run("success logs issued event with old and new hash prefixes and zero credential leakage", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)

		rawRefresh := "bb_refresh_secret_value_for_success_rotation_1234567890"
		seeded := f.seedRefreshToken(t, rawRefresh, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))

		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawRefresh},
		}, testUA)
		require.Equal(t, http.StatusOK, status, string(body))

		var resp tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp))
		require.NotEmpty(t, resp.AccessToken)
		require.NotEmpty(t, resp.RefreshToken)

		successorRow, err := f.stores.GetOAuth2RefreshToken(t.Context(), f.clientID, auth.HashToken(resp.RefreshToken))
		require.NoError(t, err)
		require.NotNil(t, successorRow)
		require.NotEmpty(t, successorRow.TokenEncrypted)

		issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
		require.Len(t, issued, 1)
		entry := issued[0]
		require.Equal(t, "INFO", entry["level"])
		require.Equal(t, "/api/oauth2/token", entry["path"])
		require.Equal(t, "refresh_token", entry["grant_type"])
		require.Equal(t, f.clientID, entry["client_id"])
		require.Equal(t, f.workspaceID, entry["workspace"])
		require.Equal(t, f.user.Email, entry["principal"])
		require.Equal(t, seeded.FamilyID, entry["family_id"])
		require.Nil(t, entry["replayed"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rawRefresh)), entry["old_token_hash"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(resp.RefreshToken)), entry["new_token_hash"])
		require.NotEqual(t, entry["old_token_hash"], entry["new_token_hash"])
		require.Equal(t, testUA, entry["user_agent"])

		rawLogs := logs.raw()
		require.NotContains(t, rawLogs, rawRefresh)
		require.NotContains(t, rawLogs, resp.RefreshToken)
		require.NotContains(t, rawLogs, resp.AccessToken)
		require.NotContains(t, rawLogs, successorRow.TokenEncrypted)
	})

	t.Run("refresh failure reasons", func(t *testing.T) {
		f := newTokenLoggingFixture(t, false)
		logs := captureOAuth2Logs(t)
		var secrets []string

		// 1. not_found
		rawMissing := "bb_refresh_missing_secret_token_aaaaaaaa"
		secrets = append(secrets, rawMissing)
		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawMissing},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, float64(http.StatusBadRequest), rejected[0]["status"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "not_found", rejected[0]["reason"])
		require.Equal(t, "refresh_token", rejected[0]["grant_type"])
		require.Equal(t, f.clientID, rejected[0]["client_id"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rawMissing)), rejected[0]["token_hash"])
		require.Equal(t, testUA, rejected[0]["user_agent"])

		// 2. expired (includes expired_at)
		logs.reset()
		rawExpired := "bb_refresh_expired_secret_token_bbbbbbbb"
		secrets = append(secrets, rawExpired)
		expiredAt := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
		f.seedRefreshToken(t, rawExpired, f.clientID, f.workspaceID, testResource, "mcp:read-only", expiredAt)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawExpired},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "expired", rejected[0]["reason"])
		require.Equal(t, f.workspaceID, rejected[0]["workspace"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])
		require.NotEmpty(t, rejected[0]["expired_at"])

		// 3. resource_mismatch
		logs.reset()
		rawResMismatch := "bb_refresh_res_mismatch_token_cccccccc"
		secrets = append(secrets, rawResMismatch)
		f.seedRefreshToken(t, rawResMismatch, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawResMismatch},
			"resource":      {"https://other.example.com/mcp"},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_target", rejected[0]["oauth_error"])
		require.Equal(t, "resource_mismatch", rejected[0]["reason"])
		require.Equal(t, f.workspaceID, rejected[0]["workspace"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])

		// 4. scope_mismatch: only a narrower scope is refused.
		logs.reset()
		rawScopeMismatch := "bb_refresh_scope_mismatch_token_cccccccc"
		secrets = append(secrets, rawScopeMismatch)
		f.seedRefreshToken(t, rawScopeMismatch, f.clientID, f.workspaceID, testResource, "mcp:read-write", time.Now().Add(time.Hour))
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawScopeMismatch},
			"scope":         {"mcp:read-only"},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_scope", rejected[0]["oauth_error"])
		require.Equal(t, "scope_mismatch", rejected[0]["reason"])

		// 5. legacy_unbound_grant
		logs.reset()
		rawLegacy := "bb_refresh_legacy_unbound_token_dddddddd"
		secrets = append(secrets, rawLegacy)
		f.seedRefreshToken(t, rawLegacy, f.clientID, f.workspaceID, "", "", time.Now().Add(time.Hour))
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawLegacy},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "legacy_unbound_grant", rejected[0]["reason"])

		// 6. concurrent revocation race (revoke family during ceiling check, between lookup and rotation)
		logs.reset()
		rawRace := "bb_refresh_revoke_race_token_eeeeeeee"
		secrets = append(secrets, rawRace)
		seededRace := f.seedRefreshToken(t, rawRace, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))
		origCeiling := f.svc.mcpCeiling
		f.svc.mcpCeiling = fakeMCPCeilingReader{fn: func(ctx context.Context, ws string) (*storepb.MCPSetting, error) {
			revokedFamily, err := f.stores.RevokeOAuth2RefreshTokenByHash(ctx, f.clientID, auth.HashToken(rawRace))
			require.NoError(t, err)
			require.Equal(t, seededRace.FamilyID, revokedFamily)
			return origCeiling.GetMCPSettings(ctx, ws)
		}}
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawRace},
		}, testUA)
		f.svc.mcpCeiling = origCeiling
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "not_found", rejected[0]["reason"])
		require.Equal(t, seededRace.FamilyID, rejected[0]["family_id"])
		require.Equal(t, f.workspaceID, rejected[0]["workspace"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rawRace)), rejected[0]["token_hash"])

		// 7. mcp_ceiling_refused (503 must log at WARN, NOT ERROR, and emit a single line;
		// persisted directly in Postgres so the real store path is exercised end to end)
		logs.reset()
		rawCeiling := "bb_refresh_ceiling_refused_token_ffffffff"
		secrets = append(secrets, rawCeiling)
		f.seedRefreshToken(t, rawCeiling, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))
		_, err := f.stores.UpsertSetting(t.Context(), &store.SettingMessage{
			Name:      storepb.SettingName_MCP,
			Workspace: f.workspaceID,
			Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED},
		})
		require.NoError(t, err)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawCeiling},
		}, testUA)
		_, err = f.stores.UpsertSetting(t.Context(), &store.SettingMessage{
			Name:      storepb.SettingName_MCP,
			Workspace: f.workspaceID,
			Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE},
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusServiceUnavailable, status, string(body))
		entries := logs.entries(t)
		require.Len(t, entries, 1, "policy ceiling refusal must emit exactly one structured log line")
		require.Equal(t, "WARN", entries[0]["level"])
		require.Equal(t, float64(http.StatusServiceUnavailable), entries[0]["status"])
		require.Equal(t, "temporarily_unavailable", entries[0]["oauth_error"])
		require.Equal(t, "mcp_ceiling_refused", entries[0]["reason"])
		require.Equal(t, f.workspaceID, entries[0]["workspace"])
		require.Equal(t, f.user.Email, entries[0]["principal"])

		// 8. mcp_ceiling_lookup_failed (500 must log at ERROR with a single line — no duplicate)
		logs.reset()
		f.svc.mcpCeiling = fakeMCPCeilingReader{fn: func(context.Context, string) (*storepb.MCPSetting, error) {
			return nil, errors.New("settings store unreachable")
		}}
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawCeiling},
		}, testUA)
		f.svc.mcpCeiling = origCeiling
		require.Equal(t, http.StatusInternalServerError, status, string(body))
		entries = logs.entries(t)
		require.Len(t, entries, 1, "ceiling lookup error must emit one structured error log, not duplicates")
		require.Equal(t, "ERROR", entries[0]["level"])
		require.Equal(t, float64(http.StatusInternalServerError), entries[0]["status"])
		require.Equal(t, "server_error", entries[0]["oauth_error"])
		require.Equal(t, "mcp_ceiling_lookup_failed", entries[0]["reason"])
		require.NotEmpty(t, entries[0]["error"])

		// 9. workspace_not_bound
		logs.reset()
		rawUnboundWS := "bb_refresh_unbound_ws_token_gggggggg"
		secrets = append(secrets, rawUnboundWS)
		f.seedRefreshToken(t, rawUnboundWS, f.clientID, "", testResource, "mcp:read-only", time.Now().Add(time.Hour))
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawUnboundWS},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "workspace_not_bound", rejected[0]["reason"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])

		// 10. client_not_found
		logs.reset()
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {"bb_oauth_nonexistent"},
			"refresh_token": {rawMissing},
		}, testUA)
		require.Equal(t, http.StatusUnauthorized, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, float64(http.StatusUnauthorized), rejected[0]["status"])
		require.Equal(t, "invalid_client", rejected[0]["oauth_error"])
		require.Equal(t, "client_not_found", rejected[0]["reason"])
		require.Equal(t, "bb_oauth_nonexistent", rejected[0]["client_id"])

		// 11. invalid_client_secret
		logs.reset()
		const (
			confidentialClientID = "bb_oauth_confidential_logging"
			realClientSecret     = "super-secret-client-credential-99999"
			wrongClientSecret    = "wrong-secret-client-credential-88888"
		)
		secrets = append(secrets, realClientSecret, wrongClientSecret)
		secretHash, err := bcrypt.GenerateFromPassword([]byte(realClientSecret), bcrypt.MinCost)
		require.NoError(t, err)
		_, err = f.stores.CreateOAuth2Client(t.Context(), &store.OAuth2ClientMessage{
			ClientID:         confidentialClientID,
			ClientSecretHash: string(secretHash),
			Config: &storepb.OAuth2ClientConfig{
				RedirectUris:            []string{f.redirectURI},
				GrantTypes:              []string{"authorization_code", "refresh_token"},
				TokenEndpointAuthMethod: "client_secret_post",
			},
		})
		require.NoError(t, err)
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {confidentialClientID},
			"client_secret": {wrongClientSecret},
			"refresh_token": {rawMissing},
		}, testUA)
		require.Equal(t, http.StatusUnauthorized, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, float64(http.StatusUnauthorized), rejected[0]["status"])
		require.Equal(t, "invalid_client", rejected[0]["oauth_error"])
		require.Equal(t, "invalid_client_secret", rejected[0]["reason"])
		require.Equal(t, confidentialClientID, rejected[0]["client_id"])
		require.NotContains(t, logs.raw(), realClientSecret)
		require.NotContains(t, logs.raw(), wrongClientSecret)

		// 12. user_deactivated (seed after DeactivateUser because DeactivateUser deletes
		// existing refresh tokens; this simulates a token minted concurrently with deactivation).
		logs.reset()
		rawDeactivated := "bb_refresh_deactivated_user_token_hhhhhhhh"
		secrets = append(secrets, rawDeactivated)
		_, err = f.stores.DeactivateUser(t.Context(), f.user, &store.UpdateUserMessage{}, false)
		require.NoError(t, err)
		f.seedRefreshToken(t, rawDeactivated, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))
		status, body = f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawDeactivated},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "user_deactivated", rejected[0]["reason"])
		require.Equal(t, f.workspaceID, rejected[0]["workspace"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])

		rawLogs := logs.allRaw()
		for _, s := range secrets {
			require.NotContains(t, rawLogs, s)
		}
	})

	t.Run("workspace_not_member on SaaS", func(t *testing.T) {
		f := newTokenLoggingFixture(t, true)
		logs := captureOAuth2Logs(t)

		// Create a second workspace that f.user is NOT a member of.
		otherUser, err := f.stores.CreateUser(t.Context(), &store.UserMessage{
			Name:         "Other Owner",
			Email:        "other@example.com",
			PasswordHash: "unused",
			Profile:      &storepb.UserProfile{},
		})
		require.NoError(t, err)
		const otherWS = "ws-other-member"
		_, err = f.stores.CreateWorkspace(t.Context(), &store.WorkspaceMessage{
			ResourceID: otherWS,
			Payload:    &storepb.WorkspacePayload{},
		}, otherUser.Email)
		require.NoError(t, err)

		rawToken := "bb_refresh_non_member_token_iiiiiiii"
		f.seedRefreshToken(t, rawToken, f.clientID, otherWS, testResource, "mcp:read-only", time.Now().Add(time.Hour))
		status, body := f.postForm("/api/oauth2/token", url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {f.clientID},
			"refresh_token": {rawToken},
		}, testUA)
		require.Equal(t, http.StatusBadRequest, status, string(body))
		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "workspace_not_member", rejected[0]["reason"])
		require.Equal(t, otherWS, rejected[0]["workspace"])
		require.Equal(t, f.user.Email, rejected[0]["principal"])
		require.NotContains(t, logs.raw(), rawToken)
	})

	t.Run("client_mismatch reason is logged via tokenFailure", func(t *testing.T) {
		logs := captureOAuth2Logs(t)
		rawToken := "bb_refresh_client_mismatch_token_jjjjjjjj"
		failure := checkRefreshToken(&store.OAuth2RefreshTokenMessage{
			ClientID:  "bb_oauth_owner_client",
			UserEmail: "member@example.com",
			Workspace: "ws-logging",
			ExpiresAt: time.Now().Add(time.Hour),
			Config:    &storepb.OAuth2RefreshTokenConfig{Resource: testResource},
		}, "bb_oauth_other_client", url.Values{}, time.Now())
		require.NotNil(t, failure)
		require.Equal(t, "client_mismatch", failure.reason)

		e := echo.New()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/oauth2/token", nil)
		req.Header.Set("User-Agent", testUA)
		c := e.NewContext(req, rec)
		require.NoError(t, tokenFailure(c, failure, tokenLogContext{
			grantType: "refresh_token",
			clientID:  "bb_oauth_other_client",
			workspace: "ws-logging",
			principal: "member@example.com",
			tokenHash: hashPrefix(rawToken),
		}))
		require.Equal(t, http.StatusBadRequest, rec.Code)

		rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
		require.Equal(t, "client_mismatch", rejected[0]["reason"])
		require.Equal(t, "bb_oauth_other_client", rejected[0]["client_id"])
		require.Equal(t, tokenHashPrefix(auth.HashToken(rawToken)), rejected[0]["token_hash"])
		require.NotContains(t, logs.raw(), rawToken)
	})
}

func TestAuthorizationCodeLoggingSuccessAndFailures(t *testing.T) {
	const (
		testUA   = "mcp-client/2.0.0"
		verifier = "test_pkce_verifier_secret_value_0123456789abcdef"
	)

	f := newTokenLoggingFixture(t, false)
	logs := captureOAuth2Logs(t)

	// 1. Success
	rawSuccessCode := "bb_code_secret_success_1111111111"
	f.seedAuthCode(t, rawSuccessCode, f.clientID, f.workspaceID, f.redirectURI, verifier, testResource, "mcp:read-only", time.Now().Add(time.Hour))
	status, body := f.postForm("/api/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.clientID},
		"code":          {rawSuccessCode},
		"redirect_uri":  {f.redirectURI},
		"code_verifier": {verifier},
	}, testUA)
	require.Equal(t, http.StatusOK, status, string(body))

	var resp tokenResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	issued := findLogByMsg(logs.entries(t), "OAuth2 token issued")
	require.Len(t, issued, 1)
	require.Equal(t, "INFO", issued[0]["level"])
	require.Equal(t, "authorization_code", issued[0]["grant_type"])
	require.Equal(t, f.clientID, issued[0]["client_id"])
	require.Equal(t, f.workspaceID, issued[0]["workspace"])
	require.Equal(t, f.user.Email, issued[0]["principal"])
	require.NotEmpty(t, issued[0]["family_id"])
	require.Nil(t, issued[0]["old_token_hash"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(resp.RefreshToken)), issued[0]["new_token_hash"])
	require.Equal(t, testUA, issued[0]["user_agent"])
	rawLogs := logs.raw()
	require.NotContains(t, rawLogs, rawSuccessCode)
	require.NotContains(t, rawLogs, verifier)
	require.NotContains(t, rawLogs, resp.AccessToken)
	require.NotContains(t, rawLogs, resp.RefreshToken)

	// 2. code_not_found
	logs.reset()
	rawUnknownCode := "bb_code_secret_unknown_2222222222"
	status, body = f.postForm("/api/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.clientID},
		"code":          {rawUnknownCode},
		"redirect_uri":  {f.redirectURI},
		"code_verifier": {verifier},
	}, testUA)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	rejected := findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
	require.Equal(t, "code_not_found", rejected[0]["reason"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(rawUnknownCode)), rejected[0]["code_hash"])
	require.NotContains(t, logs.raw(), rawUnknownCode)

	// 3. code_expired (with expired_at, no plaintext code)
	logs.reset()
	rawExpiredCode := "bb_code_secret_expired_3333333333"
	f.seedAuthCode(t, rawExpiredCode, f.clientID, f.workspaceID, f.redirectURI, verifier, testResource, "mcp:read-only", time.Now().Add(-time.Hour))
	status, body = f.postForm("/api/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.clientID},
		"code":          {rawExpiredCode},
		"redirect_uri":  {f.redirectURI},
		"code_verifier": {verifier},
	}, testUA)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
	require.Equal(t, "code_expired", rejected[0]["reason"])
	require.NotEmpty(t, rejected[0]["expired_at"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(rawExpiredCode)), rejected[0]["code_hash"])
	require.NotContains(t, logs.raw(), rawExpiredCode)

	// 4. redirect_uri_mismatch
	logs.reset()
	rawRedirectCode := "bb_code_secret_redirect_4444444444"
	f.seedAuthCode(t, rawRedirectCode, f.clientID, f.workspaceID, f.redirectURI, verifier, testResource, "mcp:read-only", time.Now().Add(time.Hour))
	status, body = f.postForm("/api/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.clientID},
		"code":          {rawRedirectCode},
		"redirect_uri":  {"http://localhost/wrong-callback"},
		"code_verifier": {verifier},
	}, testUA)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
	require.Equal(t, "redirect_uri_mismatch", rejected[0]["reason"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(rawRedirectCode)), rejected[0]["code_hash"])
	require.NotContains(t, logs.raw(), rawRedirectCode)

	// 5. pkce_mismatch
	logs.reset()
	wrongVerifier := "wrong_pkce_verifier_secret_value_0123456789abcdef"
	status, body = f.postForm("/api/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.clientID},
		"code":          {rawRedirectCode},
		"redirect_uri":  {f.redirectURI},
		"code_verifier": {wrongVerifier},
	}, testUA)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	rejected = findLogByMsg(logs.entries(t), "OAuth2 token request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, "invalid_grant", rejected[0]["oauth_error"])
	require.Equal(t, "pkce_mismatch", rejected[0]["reason"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(rawRedirectCode)), rejected[0]["code_hash"])

	allLogs := logs.allRaw()
	for _, secret := range []string{
		rawSuccessCode, rawUnknownCode, rawExpiredCode, rawRedirectCode,
		verifier, wrongVerifier, resp.AccessToken, resp.RefreshToken,
	} {
		require.NotContains(t, allLogs, secret)
	}
}

func TestRevokeLoggingSuccessAndFailures(t *testing.T) {
	const testUA = "mcp-client/3.0.0"

	f := newTokenLoggingFixture(t, false)
	logs := captureOAuth2Logs(t)

	// 1. Success
	rawToken := "bb_refresh_revoke_target_secret_99999999"
	seededRevoke := f.seedRefreshToken(t, rawToken, f.clientID, f.workspaceID, testResource, "mcp:read-only", time.Now().Add(time.Hour))
	status, body := f.postForm("/api/oauth2/revoke", url.Values{
		"client_id": {f.clientID},
		"token":     {rawToken},
	}, testUA)
	require.Equal(t, http.StatusOK, status, string(body))

	revoked := findLogByMsg(logs.entries(t), "OAuth2 refresh token revoked")
	require.Len(t, revoked, 1)
	require.Equal(t, "INFO", revoked[0]["level"])
	require.Equal(t, "/api/oauth2/revoke", revoked[0]["path"])
	require.Equal(t, f.clientID, revoked[0]["client_id"])
	require.Equal(t, seededRevoke.FamilyID, revoked[0]["family_id"])
	require.Equal(t, tokenHashPrefix(auth.HashToken(rawToken)), revoked[0]["token_hash"])
	require.Equal(t, testUA, revoked[0]["user_agent"])
	require.NotContains(t, logs.raw(), rawToken)

	// 2. Failure: missing_token
	logs.reset()
	status, body = f.postForm("/api/oauth2/revoke", url.Values{
		"client_id": {f.clientID},
	}, testUA)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	rejected := findLogByMsg(logs.entries(t), "OAuth2 revoke request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, "/api/oauth2/revoke", rejected[0]["path"])
	require.Equal(t, float64(http.StatusBadRequest), rejected[0]["status"])
	require.Equal(t, "invalid_request", rejected[0]["oauth_error"])
	require.Equal(t, "missing_token", rejected[0]["reason"])
	require.Equal(t, f.clientID, rejected[0]["client_id"])
	require.Equal(t, testUA, rejected[0]["user_agent"])

	// 3. Failure: client_not_found
	logs.reset()
	status, body = f.postForm("/api/oauth2/revoke", url.Values{
		"client_id": {"bb_oauth_unknown_revoke"},
		"token":     {rawToken},
	}, testUA)
	require.Equal(t, http.StatusUnauthorized, status, string(body))
	rejected = findLogByMsg(logs.entries(t), "OAuth2 revoke request rejected")
	require.Len(t, rejected, 1)
	require.Equal(t, "WARN", rejected[0]["level"])
	require.Equal(t, float64(http.StatusUnauthorized), rejected[0]["status"])
	require.Equal(t, "invalid_client", rejected[0]["oauth_error"])
	require.Equal(t, "client_not_found", rejected[0]["reason"])
	require.Equal(t, "bb_oauth_unknown_revoke", rejected[0]["client_id"])
	require.NotContains(t, logs.raw(), rawToken)
}

// TestMCPCeilingReaderContract verifies that *store.Store satisfies the
// mcpCeilingReader outcomes modeled by fakeMCPCeilingReader: missing-row
// default, persisted DISABLED/READ_ONLY settings, and returning (nil, err) on
// lookup failure.
func TestMCPCeilingReaderContract(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	var reader mcpCeilingReader = stores

	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name:         "Contract User",
		Email:        "contract@example.com",
		PasswordHash: "unused",
		Profile:      &storepb.UserProfile{},
	})
	require.NoError(t, err)
	const workspaceID = "ws-ceiling-contract"
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID,
		Payload:    &storepb.WorkspacePayload{},
	}, user.Email)
	require.NoError(t, err)

	// Missing row defaults to READ_WRITE (matches CreateWorkspace without an MCP setting row).
	settings, err := reader.GetMCPSettings(ctx, "ws-without-row")
	require.NoError(t, err)
	require.NotNil(t, settings)
	require.Equal(t, storepb.MCPSetting_READ_WRITE, settings.Capability)

	// Persisted DISABLED is returned verbatim.
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_MCP,
		Workspace: workspaceID,
		Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED},
	})
	require.NoError(t, err)
	settings, err = reader.GetMCPSettings(ctx, workspaceID)
	require.NoError(t, err)
	require.NotNil(t, settings)
	require.Equal(t, storepb.MCPSetting_DISABLED, settings.Capability)

	// Persisted READ_ONLY is returned verbatim.
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_MCP,
		Workspace: workspaceID,
		Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY},
	})
	require.NoError(t, err)
	settings, err = reader.GetMCPSettings(ctx, workspaceID)
	require.NoError(t, err)
	require.NotNil(t, settings)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, settings.Capability)

	// Store lookup failure returns (nil, err).
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	settings, err = reader.GetMCPSettings(canceledCtx, workspaceID)
	require.Error(t, err)
	require.Nil(t, settings)
}

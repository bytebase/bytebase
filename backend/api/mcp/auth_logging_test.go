package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	stdlog "log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
)

type mcpLogCapture struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	offset int
}

// captureMCPLogs redirects slog.Default to a JSON buffer until the test ends.
// Tests calling this must not call t.Parallel().
func captureMCPLogs(t *testing.T, level slog.Level) *mcpLogCapture {
	t.Helper()
	capture := &mcpLogCapture{}
	prev, prevWriter, prevFlags := slog.Default(), stdlog.Writer(), stdlog.Flags()
	// slog.SetDefault redirects the standard log package; restore both on cleanup.
	t.Cleanup(func() {
		slog.SetDefault(prev)
		stdlog.SetOutput(prevWriter)
		stdlog.SetFlags(prevFlags)
	})
	slog.SetDefault(slog.New(slog.NewJSONHandler(
		lockedWriter{mu: &capture.mu, w: &capture.buf},
		&slog.HandlerOptions{Level: level},
	)))
	return capture
}

func (c *mcpLogCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset = c.buf.Len()
}

func (c *mcpLogCapture) raw() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.buf.Bytes()[c.offset:])
}

func (c *mcpLogCapture) allRaw() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func (c *mcpLogCapture) entries(t *testing.T) []map[string]any {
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

func filterLogMsg(entries []map[string]any, msg string) []map[string]any {
	var matched []map[string]any
	for _, entry := range entries {
		if entry["msg"] == msg {
			matched = append(matched, entry)
		}
	}
	return matched
}

func signTestJWT(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = "v1"
	signed, err := tok.SignedString([]byte(secret))
	require.NoError(t, err)
	return signed
}

func TestMCPAuthMiddlewareLogging(t *testing.T) {
	const (
		secret    = "test-mcp-logging-secret"
		sessionID = "raw-mcp-session-id-must-never-leak-123456"
		userAgent = "mcp-test-client/1.0"
	)
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}

	runAuthReq := func(t *testing.T, s *Server, authHeader, sessID string) *httptest.ResponseRecorder {
		t.Helper()
		e := echo.New()
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		if sessID != "" {
			req.Header.Set("Mcp-Session-Id", sessID)
		}
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		handler := s.authMiddleware(func(c *echo.Context) error {
			return c.String(http.StatusOK, "ok")
		})
		if err := handler(c); err != nil {
			echo.DefaultHTTPErrorHandler(true)(c, err)
		}
		return rec
	}

	t.Run("missing_authorization logs at Debug only", func(t *testing.T) {
		s, err := newServerWithStore(newTestServerStore(), profile, secret, nil)
		require.NoError(t, err)

		infoLogs := captureMCPLogs(t, slog.LevelInfo)
		rec := runAuthReq(t, s, "", "")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.NotEmpty(t, rec.Header().Get("WWW-Authenticate"))
		require.Empty(t, infoLogs.entries(t), "unauthenticated bootstrap probes must not emit Info/Warn logs")

		debugLogs := captureMCPLogs(t, slog.LevelDebug)
		rec = runAuthReq(t, s, "", "")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		rejected := filterLogMsg(debugLogs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "DEBUG", rejected[0]["level"])
		require.Equal(t, "POST", rejected[0]["method"])
		require.Equal(t, float64(http.StatusUnauthorized), rejected[0]["status"])
		require.Equal(t, "missing_authorization", rejected[0]["reason"])
		require.Equal(t, false, rejected[0]["has_session_id"])
		require.Nil(t, rejected[0]["session_hash"])
		require.Equal(t, userAgent, rejected[0]["user_agent"])
	})

	t.Run("token_expired logs at Info with verified claims and hashed session ID", func(t *testing.T) {
		s, err := newServerWithStore(newTestServerStore(), profile, secret, nil)
		require.NoError(t, err)
		logs := captureMCPLogs(t, slog.LevelInfo)

		expiredToken := signTestJWT(t, secret, jwt.MapClaims{
			"sub":          "member@example.com",
			"client_id":    "bb_oauth_client_exp",
			"workspace_id": "ws-test",
			"aud":          []string{"https://bb.example.com/mcp"},
			"exp":          time.Now().Add(-time.Minute).Unix(),
			"iat":          time.Now().Add(-2 * time.Hour).Unix(),
		})

		rec := runAuthReq(t, s, "Bearer "+expiredToken, sessionID)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Contains(t, rec.Header().Get("WWW-Authenticate"), `error_description="token expired"`)

		rejected := filterLogMsg(logs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "INFO", rejected[0]["level"])
		require.Equal(t, "token_expired", rejected[0]["reason"])
		require.Equal(t, "bb_oauth_client_exp", rejected[0]["client_id"])
		require.Equal(t, "ws-test", rejected[0]["workspace"])
		require.Equal(t, "member@example.com", rejected[0]["principal"])
		require.Equal(t, true, rejected[0]["has_session_id"])
		require.Equal(t, hashPrefix(sessionID), rejected[0]["session_hash"])
		require.Equal(t, userAgent, rejected[0]["user_agent"])

		raw := logs.raw()
		require.NotContains(t, raw, expiredToken)
		require.NotContains(t, raw, sessionID)
	})

	t.Run("a browser token stops working with its session", func(t *testing.T) {
		st := newTestServerStore()
		st.activeSessions = []string{"browser"}
		s, err := newServerWithStore(st, profile, secret, nil)
		require.NoError(t, err)
		token, err := auth.GenerateAccessToken("member@example.com", "ws-test", "browser", secret, time.Hour)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, runAuthReq(t, s, "Bearer "+token, "").Code)

		st.activeSessions = nil
		rec := runAuthReq(t, s, "Bearer "+token, "")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Contains(t, rec.Header().Get("WWW-Authenticate"), "session has ended")

		st.sessionErr = errors.New("database unavailable")
		require.Equal(t, http.StatusServiceUnavailable, runAuthReq(t, s, "Bearer "+token, "").Code)
	})

	t.Run("forged expired token with wrong signing secret logs invalid_token without spoofed claims", func(t *testing.T) {
		s, err := newServerWithStore(newTestServerStore(), profile, secret, nil)
		require.NoError(t, err)
		logs := captureMCPLogs(t, slog.LevelDebug)

		forgedToken := signTestJWT(t, "wrong-signing-secret", jwt.MapClaims{
			"sub":          "spoofed@example.com",
			"client_id":    "spoofed-client",
			"workspace_id": "spoofed-ws",
			"aud":          []string{"https://bb.example.com/mcp"},
			"exp":          time.Now().Add(-time.Minute).Unix(),
			"iat":          time.Now().Add(-2 * time.Hour).Unix(),
		})

		rec := runAuthReq(t, s, "Bearer "+forgedToken, sessionID)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Contains(t, rec.Header().Get("WWW-Authenticate"), `error_description="invalid token"`)

		rejected := filterLogMsg(logs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_token", rejected[0]["reason"])
		require.Nil(t, rejected[0]["client_id"])
		require.Nil(t, rejected[0]["workspace"])
		require.Nil(t, rejected[0]["principal"])

		raw := logs.raw()
		require.NotContains(t, raw, "spoofed")
		require.NotContains(t, raw, forgedToken)
		require.NotContains(t, raw, sessionID)
	})

	t.Run("token_revoked, audience_mismatch, and invalid_authorization_format log at Warn", func(t *testing.T) {
		s, err := newServerWithStore(newTestServerStore(), profile, secret, nil)
		require.NoError(t, err)
		logs := captureMCPLogs(t, slog.LevelInfo)

		// 1. invalid_authorization_format
		badBearer := "raw-basic-secret-never-log"
		rec := runAuthReq(t, s, "Basic "+badBearer, sessionID)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		rejected := filterLogMsg(logs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "invalid_authorization_format", rejected[0]["reason"])
		require.NotContains(t, logs.raw(), badBearer)
		require.NotContains(t, logs.raw(), sessionID)

		// 2. token_revoked
		logs.reset()
		revokedToken, err := auth.GenerateOAuth2AccessToken("member@example.com", "bb_oauth_client_rev", "ws-test", "https://bb.example.com/mcp", "mcp:read-only", nil, secret, time.Hour)
		require.NoError(t, err)
		s.revokedAccessTokens.Store(revokedToken, struct{}{})
		rec = runAuthReq(t, s, "Bearer "+revokedToken, sessionID)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		rejected = filterLogMsg(logs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "token_revoked", rejected[0]["reason"])
		require.NotContains(t, logs.raw(), revokedToken)
		require.NotContains(t, logs.raw(), sessionID)

		// 3. audience_mismatch
		logs.reset()
		wrongAudToken, err := auth.GenerateOAuth2AccessToken("member@example.com", "bb_oauth_client_aud", "ws-test", "https://other.example.com/mcp", "mcp:read-only", nil, secret, time.Hour)
		require.NoError(t, err)
		rec = runAuthReq(t, s, "Bearer "+wrongAudToken, sessionID)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		rejected = filterLogMsg(logs.entries(t), "MCP auth rejected")
		require.Len(t, rejected, 1)
		require.Equal(t, "WARN", rejected[0]["level"])
		require.Equal(t, "audience_mismatch", rejected[0]["reason"])
		require.Equal(t, "bb_oauth_client_aud", rejected[0]["client_id"])
		require.Equal(t, "ws-test", rejected[0]["workspace"])
		require.Equal(t, "member@example.com", rejected[0]["principal"])
		require.Equal(t, hashPrefix(sessionID), rejected[0]["session_hash"])

		// 4. missing_subject, missing_audience, missing_workspace
		missingSubToken := signTestJWT(t, secret, jwt.MapClaims{
			"client_id":    "bb_oauth_client_nosub",
			"workspace_id": "ws-test",
			"aud":          []string{"https://bb.example.com/mcp"},
			"exp":          time.Now().Add(time.Hour).Unix(),
		})
		missingAudToken := signTestJWT(t, secret, jwt.MapClaims{
			"sub":          "member@example.com",
			"client_id":    "bb_oauth_client_noaud",
			"workspace_id": "ws-test",
			"exp":          time.Now().Add(time.Hour).Unix(),
		})
		missingWSToken := signTestJWT(t, secret, jwt.MapClaims{
			"sub":       "member@example.com",
			"client_id": "bb_oauth_client_nows",
			"aud":       []string{"https://bb.example.com/mcp"},
			"exp":       time.Now().Add(time.Hour).Unix(),
		})
		for _, tc := range []struct {
			token  string
			reason string
		}{
			{missingSubToken, "missing_subject"},
			{missingAudToken, "missing_audience"},
			{missingWSToken, "missing_workspace"},
		} {
			logs.reset()
			rec = runAuthReq(t, s, "Bearer "+tc.token, sessionID)
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			rejected = filterLogMsg(logs.entries(t), "MCP auth rejected")
			require.Len(t, rejected, 1)
			require.Equal(t, "WARN", rejected[0]["level"])
			require.Equal(t, tc.reason, rejected[0]["reason"])
		}

		allRaw := logs.allRaw()
		for _, rawSecret := range []string{badBearer, revokedToken, wrongAudToken, missingSubToken, missingAudToken, missingWSToken, sessionID} {
			require.NotContains(t, allRaw, rawSecret)
		}
	})
}

func TestMCPTransportErrorLogging(t *testing.T) {
	const (
		secret    = "test-mcp-transport-secret"
		sessionID = "unknown-session-id-secret-value-abcdef"
		userAgent = "mcp-transport-probe/2.0"
	)
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}

	s, err := newServerWithStore(newTestServerStore(), profile, secret, nil)
	require.NoError(t, err)

	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	defer ts.Close()

	bearer, err := auth.GenerateOAuth2AccessToken("member@example.com", "bb_oauth_client_tr", "ws-test", "https://bb.example.com/mcp", "mcp:read-only", nil, secret, time.Hour)
	require.NoError(t, err)

	t.Run("404 on unknown session logs Warn with hashed session ID and zero credential leakage", func(t *testing.T) {
		logs := captureMCPLogs(t, slog.LevelInfo)

		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Session-Id", sessionID)
		req.Header.Set("MCP-Protocol-Version", legacyProtocolCeiling)
		req.Header.Set("User-Agent", userAgent)

		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusNotFound, resp.StatusCode)

		failed := filterLogMsg(logs.entries(t), "MCP transport request failed")
		require.Len(t, failed, 1)
		entry := failed[0]
		require.Equal(t, "WARN", entry["level"])
		require.Equal(t, "POST", entry["method"])
		require.Equal(t, float64(http.StatusNotFound), entry["status"])
		require.Equal(t, "bb_oauth_client_tr", entry["client_id"])
		require.Equal(t, "ws-test", entry["workspace"])
		require.Equal(t, "member@example.com", entry["principal"])
		require.Equal(t, true, entry["has_session_id"])
		require.Equal(t, hashPrefix(sessionID), entry["session_hash"])
		require.Equal(t, legacyProtocolCeiling, entry["protocol_version"])
		require.Equal(t, userAgent, entry["user_agent"])

		raw := logs.raw()
		require.NotContains(t, raw, bearer)
		require.NotContains(t, raw, sessionID)
	})

	t.Run("2026-07-28 protocol downgrade 400 stays Debug-only without transport Warn", func(t *testing.T) {
		infoLogs := captureMCPLogs(t, slog.LevelInfo)

		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", sessionlessProtocolVersion)

		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusBadRequest, resp.StatusCode)
		require.Empty(t, infoLogs.entries(t), "2026-07-28 downgrade probe must not emit Info/Warn logs")

		debugLogs := captureMCPLogs(t, slog.LevelDebug)
		req2, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`))
		require.NoError(t, err)
		req2.Header.Set("Authorization", "Bearer "+bearer)
		req2.Header.Set("Content-Type", "application/json")
		req2.Header.Set("Accept", "application/json, text/event-stream")
		req2.Header.Set("MCP-Protocol-Version", sessionlessProtocolVersion)
		resp2, err := ts.Client().Do(req2)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp2.Body)
		require.NoError(t, resp2.Body.Close())
		require.Equal(t, http.StatusBadRequest, resp2.StatusCode)

		require.Empty(t, filterLogMsg(debugLogs.entries(t), "MCP transport request failed"))
		require.Len(t, filterLogMsg(debugLogs.entries(t), "refused an MCP protocol revision this transport cannot serve"), 1)
	})

	t.Run("5xx transport response logs at Error", func(t *testing.T) {
		logs := captureMCPLogs(t, slog.LevelInfo)

		h := observeTransportErrors(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		ctx := withOAuth2ClientID(req.Context(), "bb_oauth_client_500")
		ctx = withWorkspaceID(ctx, "ws-test")
		ctx = withUserEmail(ctx, "member@example.com")
		req = req.WithContext(ctx)
		req.Header.Set("Mcp-Session-Id", sessionID)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusInternalServerError, rec.Code)

		failed := filterLogMsg(logs.entries(t), "MCP transport request failed")
		require.Len(t, failed, 1)
		require.Equal(t, "ERROR", failed[0]["level"])
		require.Equal(t, float64(http.StatusInternalServerError), failed[0]["status"])
		require.Equal(t, hashPrefix(sessionID), failed[0]["session_hash"])
		require.NotContains(t, logs.raw(), sessionID)
	})

	t.Run("statusRecorder preserves Flush and Unwrap for ResponseController", func(t *testing.T) {
		underlying := httptest.NewRecorder()
		rec := &statusRecorder{ResponseWriter: underlying, status: http.StatusOK}
		require.Equal(t, underlying, rec.Unwrap())
		require.NoError(t, http.NewResponseController(rec).Flush())
		require.True(t, underlying.Flushed)
		require.Equal(t, http.StatusOK, rec.status)
	})
}

func TestReauthorizeToolLogging(t *testing.T) {
	t.Run("success logs Info with client_id, workspace, principal and no token leakage", func(t *testing.T) {
		logs := captureMCPLogs(t, slog.LevelInfo)
		s, _ := newReauthorizeTestServer(t)

		accessToken := generateOAuth2MCPToken(t, revalidationSecret, "bb_oauth_reauth", "ws-reauth")
		ctx := context.Background()
		ctx = withAccessToken(ctx, accessToken)
		ctx = withUserEmail(ctx, "member@example.com")
		ctx = withOAuth2ClientID(ctx, "bb_oauth_reauth")
		ctx = withWorkspaceID(ctx, "ws-reauth")

		res, _, err := s.handleReauthorize(ctx, nil, ReauthorizeInput{})
		require.NoError(t, err)
		require.False(t, res.IsError)

		revoked := filterLogMsg(logs.entries(t), "MCP OAuth refresh grants revoked via reauthorize tool")
		require.Len(t, revoked, 1)
		require.Equal(t, "INFO", revoked[0]["level"])
		require.Equal(t, "bb_oauth_reauth", revoked[0]["client_id"])
		require.Equal(t, "ws-reauth", revoked[0]["workspace"])
		require.Equal(t, "member@example.com", revoked[0]["principal"])
		require.NotContains(t, logs.raw(), accessToken)
	})

	t.Run("store error logs Error with client_id, workspace, principal and error", func(t *testing.T) {
		logs := captureMCPLogs(t, slog.LevelInfo)
		s, st := newReauthorizeTestServer(t)
		st.deleteRefreshErr = errors.New("db write failed")

		accessToken := generateOAuth2MCPToken(t, revalidationSecret, "bb_oauth_reauth_err", "ws-test")
		ctx := context.Background()
		ctx = withAccessToken(ctx, accessToken)
		ctx = withUserEmail(ctx, "member@example.com")
		ctx = withOAuth2ClientID(ctx, "bb_oauth_reauth_err")
		ctx = withWorkspaceID(ctx, "ws-test")

		res, _, err := s.handleReauthorize(ctx, nil, ReauthorizeInput{})
		require.NoError(t, err)
		require.True(t, res.IsError)

		entries := logs.entries(t)
		require.Len(t, entries, 1)
		require.Equal(t, "ERROR", entries[0]["level"])
		require.Equal(t, "bb_oauth_reauth_err", entries[0]["client_id"])
		require.Equal(t, "ws-test", entries[0]["workspace"])
		require.Equal(t, "member@example.com", entries[0]["principal"])
		require.NotEmpty(t, entries[0]["error"])
		require.NotContains(t, logs.raw(), accessToken)
	})
}

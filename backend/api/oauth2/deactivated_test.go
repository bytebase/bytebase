package oauth2

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestDeactivatedUserGetsNoGrant(t *testing.T) {
	const (
		secret      = "test-secret"
		workspaceID = "default"
		clientID    = "client"
		redirectURI = "http://localhost/cb"
		verifier    = "testVerifier_testVerifier_testVerifier_test"
	)
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID, Payload: &storepb.WorkspacePayload{},
	}, user.Email)
	require.NoError(t, err)
	_, err = stores.CreateOAuth2Client(ctx, &store.OAuth2ClientMessage{ClientID: clientID, Config: &storepb.OAuth2ClientConfig{
		RedirectUris: []string{redirectURI}, GrantTypes: []string{"authorization_code", "refresh_token"}, TokenEndpointAuthMethod: "none",
	}})
	require.NoError(t, err)
	session := newBrowserToken(t, stores, user.Email, workspaceID, secret)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	e := echo.New()
	NewService(stores, &config.Profile{ExternalURL: "https://bb.example.com"}, secret).RegisterRoutes(e)
	post := func(path string, form url.Values) (int, string) {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+session)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	consent := func() string {
		_, body := post("/api/oauth2/authorize", url.Values{
			"client_id": {clientID}, "redirect_uri": {redirectURI}, "state": {"s"}, "action": {"allow"},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		})
		return body
	}
	// The grants are stored directly, so they stand for ones issued while the user
	// was being deactivated.
	exchange := func(code string) (int, string) {
		_, err := stores.CreateOAuth2AuthorizationCode(ctx, &store.OAuth2AuthorizationCodeMessage{
			Code: code, ClientID: clientID, UserEmail: user.Email, Workspace: workspaceID, ExpiresAt: time.Now().Add(time.Hour),
			Config: &storepb.OAuth2AuthorizationCodeConfig{
				RedirectUri: redirectURI, CodeChallenge: challenge, CodeChallengeMethod: "S256", Resource: testResource,
			},
		})
		require.NoError(t, err)
		return post("/api/oauth2/token", url.Values{
			"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code},
			"redirect_uri": {redirectURI}, "code_verifier": {verifier},
		})
	}
	refresh := func(token string) (int, string) {
		_, err := stores.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: auth.HashToken(token), ClientID: clientID, UserEmail: user.Email, Workspace: workspaceID,
			ExpiresAt: time.Now().Add(time.Hour), Config: &storepb.OAuth2RefreshTokenConfig{Resource: testResource},
		})
		require.NoError(t, err)
		return post("/api/oauth2/token", url.Values{
			"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {token},
		})
	}

	require.Contains(t, consent(), "code=")
	status, body := exchange("code-active")
	require.Equal(t, http.StatusOK, status, body)
	status, body = refresh("refresh-active")
	require.Equal(t, http.StatusOK, status, body)

	_, err = stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
	require.NoError(t, err)

	require.Contains(t, consent(), "error=access_denied")
	status, body = exchange("code-deactivated")
	require.Equal(t, http.StatusBadRequest, status, body)
	require.Contains(t, body, "invalid_grant")
	status, body = refresh("refresh-deactivated")
	require.Equal(t, http.StatusBadRequest, status, body)
	require.Contains(t, body, "invalid_grant")
}

// newBrowserToken returns the access token of a new browser session.
func newBrowserToken(t *testing.T, stores *store.Store, email, workspaceID, secret string) string {
	t.Helper()
	sessionID := uuid.NewString()
	require.NoError(t, stores.CreateWebRefreshToken(t.Context(), &store.WebRefreshTokenMessage{
		SessionID: sessionID, TokenHash: sessionID, UserEmail: email, ExpiresAt: time.Now().Add(time.Hour),
	}))
	token, err := auth.GenerateAccessToken(email, workspaceID, sessionID, secret, time.Hour)
	require.NoError(t, err)
	return token
}

func TestConsentNeedsActiveSession(t *testing.T) {
	f := newTokenLoggingFixture(t, false)
	const secret = "test-signing-secret"
	browser := newBrowserToken(t, f.stores, f.user.Email, f.workspaceID, secret)
	script, err := auth.GenerateAccessToken(f.user.Email, f.workspaceID, "", secret, time.Hour)
	require.NoError(t, err)
	consent := func(token string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/oauth2/authorize", strings.NewReader(url.Values{
			"client_id": {f.clientID}, "redirect_uri": {f.redirectURI}, "state": {"s"}, "action": {"allow"},
			"code_challenge": {"challenge"}, "code_challenge_method": {"S256"},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		f.echo.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	require.Contains(t, consent(browser), "code=")
	require.Contains(t, consent(script), "access_denied")

	_, err = f.stores.UpdateUser(t.Context(), f.user, &store.UpdateUserMessage{PasswordHash: new("changed")})
	require.NoError(t, err)
	require.Contains(t, consent(browser), "access_denied")
}

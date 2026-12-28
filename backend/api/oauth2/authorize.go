package oauth2

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// sessionClaims is the subset of session JWT claims we need at the OAuth2
// authorize step. workspace_id carries the workspace the user is currently
// acting in; that workspace becomes the one bound to the issued authorization
// code (and ultimately the OAuth2 access token).
type sessionClaims struct {
	jwt.RegisteredClaims
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"sid,omitempty"`
}

func (s *Service) handleAuthorizeGet(c *echo.Context) error {
	ctx := c.Request().Context()

	// Parse query parameters
	responseType := c.QueryParam("response_type")
	clientID := c.QueryParam("client_id")
	redirectURI := c.QueryParam("redirect_uri")
	state := c.QueryParam("state")
	codeChallenge := c.QueryParam("code_challenge")
	codeChallengeMethod := c.QueryParam("code_challenge_method")

	if responseType != "code" {
		return oauth2Error(c, http.StatusBadRequest, "unsupported_response_type", "only 'code' response type is supported")
	}

	if clientID == "" {
		return oauth2Error(c, http.StatusBadRequest, "invalid_request", "client_id is required")
	}

	client, err := s.store.GetOAuth2Client(ctx, clientID)
	if err != nil {
		return oauth2Error(c, http.StatusInternalServerError, "server_error", "failed to lookup client")
	}
	if client == nil {
		return oauth2Error(c, http.StatusBadRequest, "invalid_client", "client not found")
	}

	if redirectURI == "" {
		return oauth2Error(c, http.StatusBadRequest, "invalid_request", "redirect_uri is required")
	}
	if !validateRedirectURI(redirectURI, client.Config.RedirectUris) {
		return oauth2Error(c, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri not registered")
	}

	// PKCE is required
	if codeChallenge == "" {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_request", "code_challenge is required")
	}
	if codeChallengeMethod != "S256" {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_request", "code_challenge_method must be S256")
	}

	values := c.QueryParams()
	resource, err := singleValue(values, "resource")
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_target", err.Error())
	}
	requestedScope, err := singleValue(values, "scope")
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_scope", err.Error())
	}
	scope, err := canonicalizeScope(requestedScope)
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_scope", err.Error())
	}

	// Redirect to frontend consent page.
	// The frontend handles login if needed and binds consent to the user's
	// currently active workspace (see handleAuthorizePost). The canonical
	// resource is forwarded (not the raw value) so the consent POST persists
	// exactly what was validated here.
	consentURL := fmt.Sprintf("/oauth2/consent?client_id=%s&redirect_uri=%s&state=%s&code_challenge=%s&code_challenge_method=%s&resource=%s&scope=%s",
		url.QueryEscape(clientID),
		url.QueryEscape(redirectURI),
		url.QueryEscape(state),
		url.QueryEscape(codeChallenge),
		url.QueryEscape(codeChallengeMethod),
		url.QueryEscape(resource),
		url.QueryEscape(scope),
	)
	return c.Redirect(http.StatusFound, consentURL)
}

func (s *Service) handleAuthorizePost(c *echo.Context) error {
	ctx := c.Request().Context()

	clientID := c.FormValue("client_id")
	redirectURI := c.FormValue("redirect_uri")
	state := c.FormValue("state")
	codeChallenge := c.FormValue("code_challenge")
	codeChallengeMethod := c.FormValue("code_challenge_method")
	action := c.FormValue("action")

	client, err := s.store.GetOAuth2Client(ctx, clientID)
	if err != nil || client == nil {
		return oauth2Error(c, http.StatusBadRequest, "invalid_client", "client not found")
	}

	if !validateRedirectURI(redirectURI, client.Config.RedirectUris) {
		return oauth2Error(c, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri not registered")
	}

	if action == "deny" {
		return oauth2ErrorRedirect(c, redirectURI, state, "access_denied", "user denied the request")
	}

	consenting, failure := s.resolveConsentingUser(c, client)
	if failure != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, failure.code, failure.description)
	}

	// Re-validate resource/scope here rather than trusting what the consent page
	// posted back: this endpoint is reachable directly, so the GET's validation
	// is not a guarantee about the POST.
	formValues, err := c.FormValues()
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "invalid_request", "failed to parse request")
	}
	params, failure := s.parseGrantParams(ctx, formValues, consenting.workspaceID)
	if failure != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, failure.code, failure.description)
	}

	// Every grant this server issues is an MCP grant, so a workspace whose MCP
	// ceiling serves nothing must not be handed one.
	refused, err := s.refuseConsentByCeiling(c, consentAttempt{
		user:        consenting,
		clientID:    clientID,
		params:      params,
		redirectURI: redirectURI,
		state:       state,
	})
	if refused {
		return err
	}

	code, err := generateAuthCode()
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "server_error", "failed to generate code")
	}

	storedResource, projectLimit := params.stored()
	codeConfig := &storepb.OAuth2AuthorizationCodeConfig{
		RedirectUri:         redirectURI,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeChallengeMethod,
		Resource:            storedResource,
		Scope:               params.scope,
		ProjectLimit:        projectLimit,
	}
	if _, err := s.store.CreateOAuth2AuthorizationCode(ctx, &store.OAuth2AuthorizationCodeMessage{
		Code:      code,
		ClientID:  clientID,
		UserEmail: consenting.email,
		Workspace: consenting.workspaceID,
		Config:    codeConfig,
		ExpiresAt: time.Now().Add(authCodeExpiry),
	}); err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "server_error", "failed to store code")
	}

	if err := s.store.UpdateOAuth2ClientLastActiveAt(ctx, clientID); err != nil {
		slog.Warn("failed to update OAuth2 client last active", slog.String("clientID", clientID), log.BBError(err))
	}

	redirectURL, err := buildCodeRedirectURL(redirectURI, code, state)
	if err != nil {
		return oauth2ErrorRedirect(c, redirectURI, state, "server_error", "failed to parse redirect URI")
	}

	// Return HTML page that redirects to callback URL.
	// This avoids CSP form-action restrictions.
	return c.HTML(http.StatusOK, buildRedirectHTML(redirectURL))
}

// consentingUser is the authenticated user behind a consent POST and the
// workspace their grant binds to.
type consentingUser struct {
	email       string
	workspaceID string
}

// resolveConsentingUser authenticates the browser session that submitted the
// consent form and resolves which workspace the grant is for.
func (s *Service) resolveConsentingUser(c *echo.Context, client *store.OAuth2ClientMessage) (consentingUser, *oauth2Failure) {
	ctx := c.Request().Context()

	accessToken, err := auth.GetTokenFromHeaders(c.Request().Header)
	if err != nil {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: err.Error()}
	}
	if accessToken == "" {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "user not authenticated"}
	}
	claims, failure := s.parseSessionClaims(accessToken)
	if failure != nil {
		return consentingUser{}, failure
	}
	workspaceID, failure := s.consentWorkspace(claims, client)
	if failure != nil {
		return consentingUser{}, failure
	}

	user, err := s.store.GetUserByEmail(ctx, claims.Subject)
	if err != nil {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "failed to find user"}
	}
	if user == nil {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "user not found"}
	}
	if user.MemberDeleted {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "user has been deactivated"}
	}
	// A grant renews itself, so approving one takes an active browser session. An access
	// token on its own lasts an hour at most and must not turn into a grant.
	if claims.SessionID == "" {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "sign out of Bytebase and sign in again to approve this connection"}
	}
	active, err := s.store.WebSessionActive(ctx, claims.SessionID, workspaceID)
	if err != nil {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "failed to check session"}
	}
	if !active {
		return consentingUser{}, &oauth2Failure{code: "access_denied", description: "session has ended"}
	}
	return consentingUser{email: user.Email, workspaceID: workspaceID}, nil
}

// parseSessionClaims verifies the session JWT behind a consent POST and returns
// its claims. The workspace_id claim is the workspace the user is currently in;
// that's the workspace OAuth consent is granted for.
func (s *Service) parseSessionClaims(accessToken string) (*sessionClaims, *oauth2Failure) {
	claims := &sessionClaims{}
	if _, err := jwt.ParseWithClaims(accessToken, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Name {
			return nil, errors.Errorf("unexpected access token signing method=%v, expect %v", t.Header["alg"], jwt.SigningMethodHS256)
		}
		if kid, ok := t.Header["kid"].(string); ok {
			if kid == "v1" {
				return []byte(s.secret), nil
			}
		}
		return nil, errors.Errorf("unexpected access token kid=%v", t.Header["kid"])
	}); err != nil {
		return nil, &oauth2Failure{code: "access_denied", description: "invalid session"}
	}
	if !audienceContains(claims.Audience, auth.AccessTokenAudience) {
		return nil, &oauth2Failure{code: "access_denied", description: "invalid token audience"}
	}
	if _, err := auth.AccessTokenExpiry(claims); err != nil {
		return nil, &oauth2Failure{code: "access_denied", description: "invalid session"}
	}
	return claims, nil
}

// consentWorkspace resolves the workspace to bind a consent to.
func (*Service) consentWorkspace(claims *sessionClaims, client *store.OAuth2ClientMessage) (string, *oauth2Failure) {
	workspaceID := claims.WorkspaceID
	if workspaceID == "" {
		return "", &oauth2Failure{code: "access_denied", description: "session is missing workspace claim"}
	}

	// Legacy clients registered before the 3.18.2 migration are pinned to a
	// workspace via oauth2_client.workspace. Refuse to mint a token for a
	// different workspace via that client — the user is in a workspace it
	// wasn't authorized for. Post-migration clients have client.Workspace
	// empty (workspace-agnostic) and bind freely.
	if client.Workspace != "" && client.Workspace != workspaceID {
		return "", &oauth2Failure{code: "access_denied", description: "client is registered to a different workspace; switch workspaces and try again"}
	}
	return workspaceID, nil
}

// buildCodeRedirectURL appends the issued code (and state, when present) to the
// client's registered redirect URI.
func buildCodeRedirectURL(redirectURI, code, state string) (string, error) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// audienceContains checks if the audience claim contains the given token.
func audienceContains(audience jwt.ClaimStrings, token string) bool {
	return slices.Contains(audience, token)
}

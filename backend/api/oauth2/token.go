package oauth2

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

type tokenRequest struct {
	GrantType    string `form:"grant_type"`
	Code         string `form:"code"`
	RedirectURI  string `form:"redirect_uri"`
	CodeVerifier string `form:"code_verifier"`
	RefreshToken string `form:"refresh_token"`
	ClientID     string `form:"client_id"`
	ClientSecret string `form:"client_secret"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	// Scope echoes the scope the grant was consented for (RFC 6749 §5.1), so a
	// client can see what it actually holds rather than what it asked for.
	Scope string `json:"scope,omitempty"`
}

// issuedGrant is the consented state one access/refresh token pair is minted
// from. The resource and scope travel unchanged from the authorization code
// through every refresh — a refresh re-issues a grant, it never widens one.
type issuedGrant struct {
	userEmail   string
	workspaceID string
	grantParams
}

// tokenLogContext carries non-secret correlation fields for structured token
// endpoint logs. Credential fields always hold 8-character SHA-256 prefixes,
// never raw tokens or codes.
type tokenLogContext struct {
	grantType string
	clientID  string
	workspace string
	principal string
	tokenHash string
	codeHash  string
	familyID  string
	rotatedAt time.Time
	expiredAt time.Time
}

func (s *Service) handleToken(c *echo.Context) error {
	ctx := c.Request().Context()

	var req tokenRequest
	if err := c.Bind(&req); err != nil {
		return logTokenReject(c, http.StatusBadRequest, "invalid_request", "failed to parse request", "bind_failed", tokenLogContext{}, err)
	}
	logCtx := tokenLogContext{
		grantType: req.GrantType,
		tokenHash: hashPrefix(req.RefreshToken),
		codeHash:  hashPrefix(req.Code),
	}
	// Bind keeps only the first value of a repeated parameter; the raw values are
	// what the resource/scope checks need in order to reject repeats outright.
	formValues, err := c.FormValues()
	if err != nil {
		logCtx.clientID, _ = s.extractClientCredentials(c, &req)
		return logTokenReject(c, http.StatusBadRequest, "invalid_request", "failed to parse request", "form_parse_failed", logCtx, err)
	}

	// Authenticate client
	clientID, clientSecret := s.extractClientCredentials(c, &req)
	logCtx.clientID = clientID
	if clientID == "" {
		return logTokenReject(c, http.StatusUnauthorized, "invalid_client", "client authentication required", "missing_client_id", logCtx, nil)
	}

	client, err := s.store.GetOAuth2Client(ctx, clientID)
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to lookup client", "client_lookup_failed", logCtx, err)
	}
	if client == nil {
		return logTokenReject(c, http.StatusUnauthorized, "invalid_client", "client not found", "client_not_found", logCtx, nil)
	}
	logCtx.workspace = client.Workspace

	// Dynamic registration creates only public clients. Keep secret verification
	// for confidential clients registered before that restriction.
	if client.Config.TokenEndpointAuthMethod != "none" {
		if !verifySecret(client.ClientSecretHash, clientSecret) {
			return logTokenReject(c, http.StatusUnauthorized, "invalid_client", "invalid client credentials", "invalid_client_secret", logCtx, nil)
		}
	}

	// Handle grant types
	switch req.GrantType {
	case "authorization_code":
		return s.handleAuthorizationCodeGrant(c, client, &req, formValues, logCtx)
	case "refresh_token":
		return s.handleRefreshTokenGrant(c, client, &req, formValues, logCtx)
	default:
		return logTokenReject(c, http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token", "unsupported_grant_type", logCtx, nil)
	}
}

func (*Service) extractClientCredentials(c *echo.Context, req *tokenRequest) (clientID, clientSecret string) {
	// Try Basic auth first
	authHeader := c.Request().Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Basic ") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(authHeader, "Basic "))
		if err == nil {
			parts := strings.SplitN(string(decoded), ":", 2)
			if len(parts) == 2 {
				return parts[0], parts[1]
			}
		}
	}
	// Fall back to form params
	return req.ClientID, req.ClientSecret
}

func (s *Service) handleAuthorizationCodeGrant(c *echo.Context, client *store.OAuth2ClientMessage, req *tokenRequest, formValues url.Values, logCtx tokenLogContext) error {
	ctx := c.Request().Context()

	// Validate grant type is allowed
	if !slices.Contains(client.Config.GrantTypes, "authorization_code") {
		return logTokenReject(c, http.StatusBadRequest, "unauthorized_client", "client not authorized for authorization_code grant", "grant_type_not_allowed", logCtx, nil)
	}

	authCode, failure := s.validateAuthorizationCode(ctx, client, req, formValues, &logCtx)
	if failure != nil {
		return tokenFailure(c, failure, logCtx)
	}

	if failure := s.refuseIssuanceByCeiling(ctx, grantWorkspace(authCode.Workspace, client.Workspace)); failure != nil {
		return tokenFailure(c, failure, logCtx)
	}

	// Consume the code after all validations pass. This atomic delete is the
	// single-use gate: PKCE is verified above so a failed verifier never burns
	// the code, and concurrent redemptions race here so only the caller that
	// actually claims the row proceeds to issue tokens. A consume failure aborts
	// issuance rather than warning and continuing (the prior behavior left the
	// code replayable on a transient error).
	consumed, err := s.store.ConsumeOAuth2AuthorizationCode(ctx, client.ClientID, req.Code)
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to consume authorization code", "code_consume_failed", logCtx, err)
	}
	if !consumed {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "invalid or expired code", "code_consume_race", logCtx, nil)
	}

	// Get user
	user, err := s.store.GetUserByEmail(ctx, authCode.UserEmail)
	if err != nil {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_lookup_failed", logCtx, err)
	}
	if user == nil {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_not_found", logCtx, nil)
	}
	if user.MemberDeleted {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_deactivated", logCtx, nil)
	}

	// Auth codes created before migration 3.18/0002 have no issued workspace,
	// but their legacy OAuth client workspace was backfilled by 3.17/0009.
	workspaceID, err := s.resolveBoundWorkspace(ctx, authCode.Workspace, client.Workspace, user.Email)
	if err != nil {
		return workspaceResolutionError(c, logCtx, err)
	}

	return s.issueTokens(c, client, issuedGrant{
		userEmail:   user.Email,
		workspaceID: workspaceID,
		grantParams: grantFromStore(authCode.Config),
	}, logCtx)
}

// validateAuthorizationCode looks up the code and runs every check that must
// pass before it may be consumed: client binding, expiry, redirect_uri, PKCE,
// and the consented resource/scope. Returning a failure leaves the code intact
// so the client can correct its request and retry.
func (s *Service) validateAuthorizationCode(ctx context.Context, client *store.OAuth2ClientMessage, req *tokenRequest, formValues url.Values, logCtx *tokenLogContext) (*store.OAuth2AuthorizationCodeMessage, *oauth2Failure) {
	if req.Code == "" {
		return nil, &oauth2Failure{code: "invalid_request", description: "code is required", reason: "missing_code"}
	}

	authCode, err := s.store.GetOAuth2AuthorizationCode(ctx, client.ClientID, req.Code)
	if err != nil {
		return nil, &oauth2Failure{code: "server_error", description: "failed to lookup code", reason: "code_lookup_failed", err: err}
	}
	if authCode == nil {
		return nil, &oauth2Failure{code: "invalid_grant", description: "invalid or expired code", reason: "code_not_found"}
	}
	logCtx.workspace = grantWorkspace(authCode.Workspace, client.Workspace)
	logCtx.principal = authCode.UserEmail

	if failure := checkAuthorizationCode(authCode, client.ClientID, req, formValues, s.currentTime()); failure != nil {
		if failure.reason == "code_expired" {
			if err := s.store.DeleteOAuth2AuthorizationCode(ctx, client.ClientID, req.Code); err != nil {
				slog.Warn("failed to delete expired OAuth2 authorization code",
					slog.String("client_id", client.ClientID),
					slog.String("code_hash", tokenHashPrefix(auth.HashToken(req.Code))),
					log.BBError(err))
			}
		}
		return nil, failure
	}
	return authCode, nil
}

func checkAuthorizationCode(authCode *store.OAuth2AuthorizationCodeMessage, clientID string, req *tokenRequest, formValues url.Values, now time.Time) *oauth2Failure {
	// Validate code belongs to this client BEFORE deleting
	// This prevents DoS where attacker with stolen code invalidates it for legitimate client
	if authCode.ClientID != clientID {
		return &oauth2Failure{code: "invalid_grant", description: "code was not issued to this client", reason: "client_mismatch"}
	}

	if now.After(authCode.ExpiresAt) {
		return &oauth2Failure{code: "invalid_grant", description: "code has expired", reason: "code_expired", expiredAt: authCode.ExpiresAt}
	}

	if req.RedirectURI != authCode.Config.RedirectUri {
		return &oauth2Failure{code: "invalid_grant", description: "redirect_uri mismatch", reason: "redirect_uri_mismatch"}
	}

	if req.CodeVerifier == "" {
		return &oauth2Failure{code: "invalid_request", description: "code_verifier is required", reason: "missing_code_verifier"}
	}
	if !verifyPKCE(req.CodeVerifier, authCode.Config.CodeChallenge, authCode.Config.CodeChallengeMethod) {
		return &oauth2Failure{code: "invalid_grant", description: "invalid code_verifier", reason: "pkce_mismatch"}
	}

	grant := grantFromStore(authCode.Config)
	if failure := checkConsentedResource(formValues, grant.resource); failure != nil {
		return failure
	}
	if failure := checkConsentedScope(formValues, grant.scope); failure != nil {
		return failure
	}
	if grant.resource == "" {
		return legacyGrantFailure()
	}
	return nil
}

// legacyGrantFailure refuses a grant stored without a resource binding — a row
// created before resource persistence (3.22.1), since consent now binds every
// grant. Access tokens carry the grant's resource as their audience, so an
// unbound grant has nothing valid to mint. invalid_grant makes an RFC-compliant
// client discard the grant and rerun the OAuth flow; the description adds the
// in-band recovery for MCP clients (the reauthorize tool exists for exactly
// this). Callers run it before consuming the grant, so the row is left to the
// expiry sweep instead of being burned by a refusal that issued nothing.
func legacyGrantFailure() *oauth2Failure {
	return &oauth2Failure{
		code:        "invalid_grant",
		description: "this grant predates MCP resource binding and can no longer be used; re-authorize to get a new grant (run the reauthorize tool in an MCP session, or remove and reconnect this MCP server)",
		reason:      "legacy_unbound_grant",
	}
}

// tokenFailure renders a helper's refusal as an RFC 6749 token-endpoint error.
// Two codes are not client errors and must not answer 4xx, which is what tells
// a client to stop and re-authorize: server_error is a fault, and
// temporarily_unavailable is a policy state an admin reverses.
func tokenFailure(c *echo.Context, failure *oauth2Failure, logCtx tokenLogContext) error {
	status := http.StatusBadRequest
	switch failure.code {
	case "server_error":
		status = http.StatusInternalServerError
	case "temporarily_unavailable":
		status = http.StatusServiceUnavailable
	default:
	}
	if !failure.expiredAt.IsZero() {
		logCtx.expiredAt = failure.expiredAt
	}
	return logTokenReject(c, status, failure.code, failure.description, failure.reason, logCtx, failure.err)
}

func logTokenReject(c *echo.Context, status int, oauthError, description, reason string, logCtx tokenLogContext, err error) error {
	attrs := []slog.Attr{
		slog.String("path", c.Request().URL.Path),
		slog.Int("status", status),
		slog.String("oauth_error", oauthError),
		slog.String("reason", reason),
	}
	if logCtx.grantType != "" {
		attrs = append(attrs, slog.String("grant_type", logCtx.grantType))
	}
	if logCtx.clientID != "" {
		attrs = append(attrs, slog.String("client_id", logCtx.clientID))
	}
	if logCtx.workspace != "" {
		attrs = append(attrs, slog.String("workspace", logCtx.workspace))
	}
	if logCtx.principal != "" {
		attrs = append(attrs, slog.String("principal", logCtx.principal))
	}
	if logCtx.tokenHash != "" {
		attrs = append(attrs, slog.String("token_hash", logCtx.tokenHash))
	}
	if logCtx.codeHash != "" {
		attrs = append(attrs, slog.String("code_hash", logCtx.codeHash))
	}
	if logCtx.familyID != "" {
		attrs = append(attrs, slog.String("family_id", logCtx.familyID))
	}
	if !logCtx.rotatedAt.IsZero() {
		attrs = append(attrs, slog.Time("rotated_at", logCtx.rotatedAt))
	}
	if !logCtx.expiredAt.IsZero() {
		attrs = append(attrs, slog.Time("expired_at", logCtx.expiredAt))
	}
	if ua := c.Request().UserAgent(); ua != "" {
		attrs = append(attrs, slog.String("user_agent", ua))
	}
	if err != nil {
		attrs = append(attrs, log.BBError(err))
	}
	// Policy ceiling refusals return 503 temporarily_unavailable so clients keep
	// their grant; log them at Warn rather than Error to separate policy from faults.
	level := slog.LevelWarn
	if status >= http.StatusInternalServerError && oauthError != "temporarily_unavailable" {
		level = slog.LevelError
	}
	slog.LogAttrs(c.Request().Context(), level, "OAuth2 token request rejected", attrs...)
	return oauth2Error(c, status, oauthError, description)
}

func (s *Service) handleRefreshTokenGrant(c *echo.Context, client *store.OAuth2ClientMessage, req *tokenRequest, formValues url.Values, logCtx tokenLogContext) error {
	ctx := c.Request().Context()

	// Validate grant type is allowed
	if !slices.Contains(client.Config.GrantTypes, "refresh_token") {
		return logTokenReject(c, http.StatusBadRequest, "unauthorized_client", "client not authorized for refresh_token grant", "grant_type_not_allowed", logCtx, nil)
	}

	refreshToken, failure := s.validateRefreshTokenGrant(ctx, client, req, formValues, &logCtx)
	if failure != nil {
		return tokenFailure(c, failure, logCtx)
	}
	tokenHash := auth.HashToken(req.RefreshToken)

	if failure := s.refuseIssuanceByCeiling(ctx, grantWorkspace(refreshToken.Workspace, client.Workspace)); failure != nil {
		return tokenFailure(c, failure, logCtx)
	}

	// Verify user and workspace membership before rotating so transient lookup
	// failures leave the family intact while permanent revocations delete the
	// entire family.
	user, err := s.store.GetUserByEmail(ctx, refreshToken.UserEmail)
	if err != nil {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_lookup_failed", logCtx, err)
	}
	if user == nil {
		s.revokeRefreshTokenFamily(ctx, client.ClientID, refreshToken.FamilyID)
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_not_found", logCtx, nil)
	}
	if user.MemberDeleted {
		s.revokeRefreshTokenFamily(ctx, client.ClientID, refreshToken.FamilyID)
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user not found", "user_deactivated", logCtx, nil)
	}

	// Preserve the workspace binding from the refresh token. Legacy tokens fall
	// back to their client's backfilled workspace. Membership is
	// re-checked on every refresh so a user removed from the workspace
	// after consent loses access at most one access-token lifetime later
	// rather than waiting out the refresh token's 30-day expiry.
	workspaceID, err := s.resolveBoundWorkspace(ctx, refreshToken.Workspace, client.Workspace, user.Email)
	if err != nil {
		if errors.Is(err, errWorkspaceNotBound) || errors.Is(err, errWorkspaceNotMember) {
			s.revokeRefreshTokenFamily(ctx, client.ClientID, refreshToken.FamilyID)
		}
		return workspaceResolutionError(c, logCtx, err)
	}

	grant := issuedGrant{
		userEmail:   user.Email,
		workspaceID: workspaceID,
		grantParams: grantFromStore(refreshToken.Config),
	}
	logCtx.workspace = grant.workspaceID
	logCtx.principal = grant.userEmail

	// Pre-generate candidate tokens before opening the DB rotation transaction
	// so a generation failure never mutates stored state.
	accessToken, err := auth.GenerateOAuth2AccessToken(grant.userEmail, client.ClientID, grant.workspaceID, grant.resource, grant.scope, grant.projects, s.secret, accessTokenExpiry)
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", fmt.Sprintf("failed to generate access token with error: %v", err), "access_token_generate_failed", logCtx, err)
	}
	candidateRefreshToken, err := generateRefreshToken()
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to generate refresh token", "refresh_token_generate_failed", logCtx, err)
	}
	candidateRefreshHash := auth.HashToken(candidateRefreshToken)

	now := s.currentTime()
	rotateRes, err := s.store.RotateOAuth2RefreshToken(ctx, store.RotateOAuth2RefreshTokenParams{
		ClientID:           client.ClientID,
		PresentedTokenHash: tokenHash,
		NewTokenHash:       candidateRefreshHash,
		EncryptSuccessor: func(familyID string) (string, error) {
			return encryptRefreshToken(s.secret, client.ClientID, familyID, candidateRefreshHash, candidateRefreshToken)
		},
		NewExpiresAt:  now.Add(refreshTokenExpiry),
		ReuseInterval: s.getReuseInterval(),
		Now:           now,
	})
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to rotate refresh token", "rotate_failed", logCtx, err)
	}
	if rotateRes.FamilyID != "" {
		logCtx.familyID = rotateRes.FamilyID
	}

	// If UpdateUserEmail cascaded user_email while rotation waited on principal,
	// re-mint the access token so its sub claim matches the current email.
	if rotateRes.UserEmail != "" && rotateRes.UserEmail != grant.userEmail {
		grant.userEmail = rotateRes.UserEmail
		logCtx.principal = grant.userEmail
		accessToken, err = auth.GenerateOAuth2AccessToken(grant.userEmail, client.ClientID, grant.workspaceID, grant.resource, grant.scope, grant.projects, s.secret, accessTokenExpiry)
		if err != nil {
			return logTokenReject(c, http.StatusInternalServerError, "server_error", fmt.Sprintf("failed to generate access token with error: %v", err), "access_token_generate_failed", logCtx, err)
		}
	}

	var (
		outRefreshToken string
		outRefreshHash  string
		replayed        bool
		reuseCause      string
	)
	switch rotateRes.Outcome {
	case store.RotateOAuth2RefreshTokenRotated:
		outRefreshToken = candidateRefreshToken
		outRefreshHash = candidateRefreshHash
	case store.RotateOAuth2RefreshTokenReplayed:
		decrypted, decryptErr := decryptRefreshToken(s.secret, client.ClientID, rotateRes.FamilyID, rotateRes.ActiveTokenHash, rotateRes.ActiveTokenEncrypted)
		if decryptErr != nil || auth.HashToken(decrypted) != rotateRes.ActiveTokenHash {
			if decryptErr == nil {
				decryptErr = errors.New("decrypted successor token hash mismatch")
			}
			logCtx.rotatedAt = rotateRes.RotatedAt
			return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "invalid refresh token", "successor_decrypt_failed", logCtx, decryptErr)
		}
		outRefreshToken = decrypted
		outRefreshHash = rotateRes.ActiveTokenHash
		replayed = true
		reuseCause = formatReuseCause(rotateRes.IsDirectParent, rotateRes.WithinReuseWindow)
	case store.RotateOAuth2RefreshTokenReuseDetected:
		logCtx.rotatedAt = rotateRes.RotatedAt
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "invalid refresh token", "reuse_detected", logCtx, nil)
	case store.RotateOAuth2RefreshTokenExpired:
		logCtx.expiredAt = rotateRes.ExpiredAt
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "refresh token has expired", "expired", logCtx, nil)
	case store.RotateOAuth2RefreshTokenNotFound:
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "invalid refresh token", "not_found", logCtx, nil)
	case store.RotateOAuth2RefreshTokenReplayUnavailable:
		logCtx.rotatedAt = rotateRes.RotatedAt
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "invalid refresh token", "successor_unavailable", logCtx, nil)
	default:
		return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to rotate refresh token", "rotate_failed", logCtx, errors.Errorf("unexpected rotation outcome %d", rotateRes.Outcome))
	}

	if err := s.store.UpdateOAuth2ClientLastActiveAt(ctx, client.ClientID); err != nil {
		slog.Warn("failed to update OAuth2 client last active", slog.String("clientID", client.ClientID), log.BBError(err))
	}

	attrs := []slog.Attr{
		slog.String("path", c.Request().URL.Path),
		slog.String("grant_type", logCtx.grantType),
		slog.String("client_id", client.ClientID),
		slog.String("workspace", grant.workspaceID),
		slog.String("principal", grant.userEmail),
		slog.String("family_id", logCtx.familyID),
		slog.String("old_token_hash", logCtx.tokenHash),
		slog.String("new_token_hash", tokenHashPrefix(outRefreshHash)),
	}
	if replayed {
		attrs = append(attrs, slog.Bool("replayed", true), slog.String("reuse_cause", reuseCause))
	}
	if ua := c.Request().UserAgent(); ua != "" {
		attrs = append(attrs, slog.String("user_agent", ua))
	}
	slog.LogAttrs(ctx, slog.LevelInfo, "OAuth2 token issued", attrs...)

	return c.JSON(http.StatusOK, &tokenResponse{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenExpiry.Seconds()),
		RefreshToken: outRefreshToken,
		Scope:        grant.scope,
	})
}

func (s *Service) revokeRefreshTokenFamily(ctx context.Context, clientID, familyID string) {
	if err := s.store.DeleteOAuth2RefreshTokenFamily(ctx, clientID, familyID); err != nil {
		slog.Warn("failed to revoke OAuth2 refresh token family",
			slog.String("client_id", clientID),
			slog.String("family_id", familyID),
			log.BBError(err))
	}
}

func formatReuseCause(isDirectParent, withinReuseWindow bool) string {
	switch {
	case isDirectParent && withinReuseWindow:
		return "direct_parent,reuse_window"
	case isDirectParent:
		return "direct_parent"
	case withinReuseWindow:
		return "reuse_window"
	default:
		return ""
	}
}

// validateRefreshTokenGrant looks up the refresh token and runs every check
// that must pass before it may be consumed: client binding, expiry, the
// consented resource/scope match, and the legacy resource-binding gate.
// Returning a failure leaves the token intact so the client can correct its
// request and retry — or, when the grant itself is retired, re-authorize.
func (s *Service) validateRefreshTokenGrant(ctx context.Context, client *store.OAuth2ClientMessage, req *tokenRequest, formValues url.Values, logCtx *tokenLogContext) (*store.OAuth2RefreshTokenMessage, *oauth2Failure) {
	if req.RefreshToken == "" {
		return nil, &oauth2Failure{code: "invalid_request", description: "refresh_token is required", reason: "missing_refresh_token"}
	}

	tokenHash := auth.HashToken(req.RefreshToken)
	refreshToken, err := s.store.GetOAuth2RefreshToken(ctx, client.ClientID, tokenHash)
	if err != nil {
		return nil, &oauth2Failure{code: "server_error", description: "failed to lookup refresh token", reason: "refresh_token_lookup_failed", err: err}
	}
	if refreshToken == nil {
		return nil, &oauth2Failure{code: "invalid_grant", description: "invalid refresh token", reason: "not_found"}
	}
	logCtx.workspace = grantWorkspace(refreshToken.Workspace, client.Workspace)
	logCtx.principal = refreshToken.UserEmail
	logCtx.familyID = refreshToken.FamilyID

	if failure := checkRefreshToken(refreshToken, client.ClientID, formValues, s.currentTime()); failure != nil {
		if failure.reason == "expired" {
			if err := s.store.DeleteOAuth2RefreshToken(ctx, client.ClientID, tokenHash); err != nil {
				slog.Warn("failed to delete expired OAuth2 refresh token",
					slog.String("client_id", client.ClientID),
					slog.String("token_hash", tokenHashPrefix(tokenHash)),
					log.BBError(err))
			}
		}
		return nil, failure
	}
	return refreshToken, nil
}

func checkRefreshToken(refreshToken *store.OAuth2RefreshTokenMessage, clientID string, formValues url.Values, now time.Time) *oauth2Failure {
	// Validate token belongs to this client BEFORE deleting
	// This prevents DoS where attacker with stolen token invalidates it for legitimate client
	if refreshToken.ClientID != clientID {
		return &oauth2Failure{code: "invalid_grant", description: "refresh token was not issued to this client", reason: "client_mismatch"}
	}

	if now.After(refreshToken.ExpiresAt) {
		return &oauth2Failure{code: "invalid_grant", description: "refresh token has expired", reason: "expired", expiredAt: refreshToken.ExpiresAt}
	}

	// A refresh re-issues the grant as consented: the stored resource and scope
	// are carried forward verbatim. A request naming another resource or a
	// narrower scope is rejected; a wider scope gets the stored one. Checked
	// before the token is consumed so a rejected refresh leaves the client able
	// to retry correctly.
	grant := grantFromStore(refreshToken.Config)
	if failure := checkConsentedResource(formValues, grant.resource); failure != nil {
		return failure
	}
	if failure := checkConsentedScope(formValues, grant.scope); failure != nil {
		return failure
	}
	if grant.resource == "" {
		return legacyGrantFailure()
	}
	return nil
}

// workspaceResolutionError maps the typed errors from resolveBoundWorkspace
// onto RFC 6749 OAuth2 error responses. Invalid grant state and membership
// failure are invalid_grant (400); infrastructure failures are server_error
// (500) with the wrapped detail logged server-side, not leaked to the client.
func workspaceResolutionError(c *echo.Context, logCtx tokenLogContext, err error) error {
	if errors.Is(err, errWorkspaceNotBound) {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "grant is not bound to a workspace; re-authorize", "workspace_not_bound", logCtx, nil)
	}
	if errors.Is(err, errWorkspaceNotMember) {
		return logTokenReject(c, http.StatusBadRequest, "invalid_grant", "user is no longer a member of the workspace", "workspace_not_member", logCtx, nil)
	}
	return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to resolve workspace", "workspace_lookup_failed", logCtx, err)
}

// errWorkspaceNotMember signals that the user has been removed from the
// workspace their OAuth grant was issued for. Mapped to RFC 6749 `invalid_grant`
// at the call site.
var errWorkspaceNotMember = errors.New("user is no longer a member of the consented workspace")

// errWorkspaceNotBound signals an invalid grant with neither a consent-time
// workspace nor the backfilled workspace on its legacy OAuth client.
var errWorkspaceNotBound = errors.New("no workspace bound to this grant")

// workspaceResolver is the slice of store methods resolveBoundWorkspace needs.
// Defining it as an interface keeps the helper independently unit-testable.
type workspaceResolver interface {
	FindWorkspace(ctx context.Context, find *store.FindWorkspaceMessage) (*store.WorkspaceMessage, error)
}

// resolveBoundWorkspace returns the workspace the issued token should bind to,
// falling back to the legacy OAuth client workspace when the grant predates
// migration 3.18/0002. Migration 3.17/0009 backfilled that client workspace and
// kept it non-null, so a grant with neither binding is invalid. The membership
// check is the defense-in-depth guard against issuing a usable token to a user
// who has been removed from the workspace since consent.
//
// On SaaS only, it returns errWorkspaceNotMember when the user is no longer a
// member of the resolved workspace; membership lookup failures remain internal.
func (s *Service) resolveBoundWorkspace(ctx context.Context, issuedWorkspace, clientWorkspace, userEmail string) (string, error) {
	return resolveBoundWorkspace(ctx, s.store, s.profile.SaaS, issuedWorkspace, clientWorkspace, userEmail)
}

func resolveBoundWorkspace(ctx context.Context, resolver workspaceResolver, saas bool, issuedWorkspace, clientWorkspace, userEmail string) (string, error) {
	workspaceID := issuedWorkspace
	if workspaceID == "" {
		workspaceID = clientWorkspace
	}
	if workspaceID == "" {
		return "", errWorkspaceNotBound
	}

	// Self-hosted: every user belongs to the singleton workspace implicitly,
	// skip the IAM round-trip. SaaS: verify the user is still a member.
	if !saas {
		return workspaceID, nil
	}
	ws, err := resolver.FindWorkspace(ctx, &store.FindWorkspaceMessage{
		WorkspaceID: &workspaceID,
		Email:       userEmail,
	})
	if err != nil {
		return "", errors.Wrap(err, "failed to verify workspace membership")
	}
	if ws == nil {
		return "", errWorkspaceNotMember
	}
	return workspaceID, nil
}

// grantWorkspace is the workspace a stored grant is bound to: the one recorded
// on it, or the legacy client's backfilled workspace. It is resolveBoundWorkspace's
// first two lines, without the membership check — the ceiling is a property of
// the workspace, and asking who the user is comes later.
func grantWorkspace(issuedWorkspace, clientWorkspace string) string {
	if issuedWorkspace != "" {
		return issuedWorkspace
	}
	return clientWorkspace
}

// refuseIssuanceByCeiling holds a grant about to be exchanged against the
// workspace's MCP capability ceiling, and reports why it refused, or nil to
// proceed. It returns an *oauth2Failure rather than rendering: a helper that
// renders returns whatever c.JSON returns, which is nil when it succeeds, so
// its caller cannot tell "refused" from "carry on" — and here carrying on
// issues the token underneath the refusal.
//
// It runs BEFORE consuming an authorization code or rotating a refresh token,
// for the reason PKCE does: a refusal must not burn the credential it refuses.
// The ceiling is a toggle an admin flips back, so mutating first would turn an
// hour of MCP being off into every client permanently losing its refresh token
// — and the message it returns says raising the ceiling restores service, which
// would then be false. Membership is different: losing it is a one-way
// revocation where deleting the grant or token family is the point.
//
// No audit row: this endpoint is machine-to-machine, and the two doors a person
// and a session meet carry the record.
func (s *Service) refuseIssuanceByCeiling(ctx context.Context, workspaceID string) *oauth2Failure {
	if workspaceID == "" {
		// An unbound legacy grant. resolveBoundWorkspace refuses it after the
		// consume with the error that names the real problem.
		return nil
	}
	settings, err := s.mcpCeiling.GetMCPSettings(ctx, workspaceID)
	switch verdict := auth.ClassifyMCPCeiling(settings, err); {
	case verdict == auth.MCPCeilingServes:
		return nil
	case verdict.IsPolicy():
		// NOT invalid_grant: a compliant client discards the grant on it (see
		// legacyGrantFailure, which uses it for that), and this credential is
		// deliberately kept so an admin can toggle the ceiling back.
		// temporarily_unavailable is outside RFC 6749 §5.2, which enumerates
		// ways the request or the grant is wrong; this is neither.
		return &oauth2Failure{
			code:        "temporarily_unavailable",
			description: verdict.Refusal(),
			reason:      "mcp_ceiling_refused",
		}
	default:
		return &oauth2Failure{
			code:        "server_error",
			description: verdict.Refusal(),
			reason:      "mcp_ceiling_lookup_failed",
			err:         err,
		}
	}
}

// issueTokens issues a new OAuth2 access token (and refresh token, when the
// grant supports it) for the given consented grant. Everything in the grant is
// sourced from the authorization code or refresh token being exchanged, not from
// the client — clients are workspace-agnostic and cannot pick their own
// resource or scope here.
func (s *Service) issueTokens(c *echo.Context, client *store.OAuth2ClientMessage, grant issuedGrant, logCtx tokenLogContext) error {
	ctx := c.Request().Context()
	logCtx.clientID = client.ClientID
	logCtx.workspace = grant.workspaceID
	logCtx.principal = grant.userEmail

	// Generate access token (JWT) with the workspace_id claim that
	// downstream APIs (gRPC services, MCP middleware) use to scope requests.
	// The audience is the grant's stored canonical resource, so the token is
	// only accepted at the /mcp endpoint the user consented to.
	accessToken, err := auth.GenerateOAuth2AccessToken(grant.userEmail, client.ClientID, grant.workspaceID, grant.resource, grant.scope, grant.projects, s.secret, accessTokenExpiry)
	if err != nil {
		return logTokenReject(c, http.StatusInternalServerError, "server_error", fmt.Sprintf("failed to generate access token with error: %v", err), "access_token_generate_failed", logCtx, err)
	}

	now := s.currentTime()

	// Generate refresh token if allowed
	var refreshTokenStr string
	var newRefreshTokenHash string
	var familyID string
	if slices.Contains(client.Config.GrantTypes, "refresh_token") {
		refreshTokenStr, err = generateRefreshToken()
		if err != nil {
			return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to generate refresh token", "refresh_token_generate_failed", logCtx, err)
		}
		newRefreshTokenHash = auth.HashToken(refreshTokenStr)

		storedResource, projectLimit := grant.stored()
		// Store the refresh token with the whole grant preserved so a subsequent
		// /token refresh re-issues for the same workspace, resource, scope, and projects.
		created, err := s.store.CreateOAuth2RefreshToken(ctx, &store.OAuth2RefreshTokenMessage{
			TokenHash: newRefreshTokenHash,
			ClientID:  client.ClientID,
			UserEmail: grant.userEmail,
			Workspace: grant.workspaceID,
			Config: &storepb.OAuth2RefreshTokenConfig{
				Resource:     storedResource,
				Scope:        grant.scope,
				ProjectLimit: projectLimit,
			},
			ExpiresAt: now.Add(refreshTokenExpiry),
		})
		if err != nil {
			return logTokenReject(c, http.StatusInternalServerError, "server_error", "failed to store refresh token", "refresh_token_store_failed", logCtx, err)
		}
		familyID = created.FamilyID
	}

	if err := s.store.UpdateOAuth2ClientLastActiveAt(ctx, client.ClientID); err != nil {
		slog.Warn("failed to update OAuth2 client last active", slog.String("clientID", client.ClientID), log.BBError(err))
	}

	attrs := []slog.Attr{
		slog.String("path", c.Request().URL.Path),
		slog.String("grant_type", logCtx.grantType),
		slog.String("client_id", client.ClientID),
		slog.String("workspace", grant.workspaceID),
		slog.String("principal", grant.userEmail),
	}
	if familyID != "" {
		attrs = append(attrs, slog.String("family_id", familyID))
	}
	if newRefreshTokenHash != "" {
		attrs = append(attrs, slog.String("new_token_hash", tokenHashPrefix(newRefreshTokenHash)))
	}
	if ua := c.Request().UserAgent(); ua != "" {
		attrs = append(attrs, slog.String("user_agent", ua))
	}
	slog.LogAttrs(ctx, slog.LevelInfo, "OAuth2 token issued", attrs...)

	return c.JSON(http.StatusOK, &tokenResponse{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenExpiry.Seconds()),
		RefreshToken: refreshTokenStr,
		Scope:        grant.scope,
	})
}

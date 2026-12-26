package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
)

// GenerateOpaqueToken creates a cryptographically random opaque token.
// Returns 32 bytes encoded as base64url (43 characters).
func GenerateOpaqueToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

// GenerateRefreshToken creates a refresh token for a browser session. It carries the
// session ID, so a copy that was replaced any number of renewals ago still names the
// session it came from.
func GenerateRefreshToken(sessionID string) (string, error) {
	secret, err := GenerateOpaqueToken()
	if err != nil {
		return "", err
	}
	return sessionID + "." + secret, nil
}

// RefreshTokenSessionID returns the session ID in a refresh token. It is empty for
// tokens issued before they carried one, and proves nothing on its own.
func RefreshTokenSessionID(token string) string {
	sessionID, _, ok := strings.Cut(token, ".")
	if !ok {
		return ""
	}
	return sessionID
}

// HashToken returns the SHA256 hash of a token, encoded as base64url.
// Used for secure storage of opaque tokens in the database.
func HashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// claimsMessage is the JWT claims structure for web authentication tokens.
type claimsMessage struct {
	jwt.RegisteredClaims
	WorkspaceID string `json:"workspace_id,omitempty"`
	LoginMethod string `json:"login_method,omitempty"`
	// SessionID is the browser session the token belongs to. The token stops working
	// when the session ends. Absent on tokens issued outside a browser login.
	SessionID string `json:"sid,omitempty"`
	// TokenUse is set to TokenUseMCP on OAuth2 MCP tokens and absent on web
	// session tokens. Declared here rather than on oauth2ClaimsMessage because
	// this is the type every verifier parses into.
	TokenUse string `json:"token_use,omitempty"`
	// Actor is set on a workload identity token: the external workload acting
	// as the identity. It is recorded on audit rows and never read for
	// authorization.
	Actor *actorClaim `json:"act,omitempty"`
}

// actorClaim is the RFC 8693 "act" claim, identifying the acting party by the
// issuer and subject of the OIDC token it presented.
type actorClaim struct {
	Issuer  string `json:"iss"`
	Subject string `json:"sub"`
}

// oauth2ClaimsMessage extends claimsMessage with OAuth2-specific fields.
type oauth2ClaimsMessage struct {
	claimsMessage
	ClientID string `json:"client_id,omitempty"`
	// Scope echoes the grant's stored scope verbatim (RFC 9068 shape) so the
	// /mcp boundary can copy the grant state onto the delegated credential
	// without a store lookup. Absent on legacy grants that stored no scope.
	Scope string `json:"scope,omitempty"`
	// Projects are the project IDs the grant is held to. Absent for a grant
	// held to none, which is not the same as an empty list.
	Projects []string `json:"projects,omitzero"`
}

func (c *claimsMessage) federatedIdentity() *common.FederatedIdentity {
	if c.Actor == nil {
		return nil
	}
	return &common.FederatedIdentity{Issuer: c.Actor.Issuer, Subject: c.Actor.Subject}
}

// GenerateWorkloadIdentityToken generates an API token for a workload identity
// that carries the external identity it was exchanged for.
func GenerateWorkloadIdentityToken(email, workspaceID string, federated common.FederatedIdentity, secret string) (string, error) {
	now := time.Now()
	claims := &claimsMessage{
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{AccessTokenAudience},
			ExpiresAt: jwt.NewNumericDate(now.Add(apiTokenDuration)),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    issuer,
			Subject:   email,
		},
		WorkspaceID: workspaceID,
		Actor:       &actorClaim{Issuer: federated.Issuer, Subject: federated.Subject},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = keyID

	return token.SignedString([]byte(secret))
}

// GenerateAccessToken generates an access token for a user or service account.
// sessionID is the browser session it belongs to, empty outside a browser login.
func GenerateAccessToken(userEmail, workspaceID, sessionID, secret string, tokenDuration time.Duration) (string, error) {
	return generateToken(userEmail, AccessTokenAudience, tokenDuration, secret, &claimsMessage{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
}

// AccessTokenExpiry returns when a parsed access token stops being accepted, or an
// error if it already has. That is never later than AccessTokenDuration after it
// was issued: tokens issued while the lifetime was configurable can carry an
// expiry days away.
func AccessTokenExpiry(claims jwt.Claims) (time.Time, error) {
	issuedAt, err := claims.GetIssuedAt()
	if err != nil || issuedAt == nil {
		return time.Time{}, errors.New("access token has no valid issue time")
	}
	expiry := issuedAt.Add(AccessTokenDuration)
	expiresAt, err := claims.GetExpirationTime()
	if err != nil {
		return time.Time{}, errors.New("access token has no valid expiry")
	}
	if expiresAt != nil && expiresAt.Before(expiry) {
		expiry = expiresAt.Time
	}
	if !time.Now().Before(expiry) {
		return time.Time{}, errors.New("access token expired")
	}
	return expiry, nil
}

// RequestSession returns when the access token authenticating a request stops being
// accepted and the browser session it belongs to, or an error if there is no valid
// token. It does not check that the session is active.
func RequestSession(header common.HeaderReader, secret string) (expiry time.Time, sessionID string, err error) {
	tokenString, err := GetTokenFromHeaders(header)
	if err != nil {
		return time.Time{}, "", err
	}
	claims := &claimsMessage{}
	if _, err := jwt.ParseWithClaims(tokenString, claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Name})); err != nil {
		return time.Time{}, "", errors.Wrap(err, "failed to parse access token")
	}
	expiry, err = AccessTokenExpiry(claims)
	return expiry, claims.SessionID, err
}

// SessionIDFromClaims returns the browser session a verified token belongs to, or empty
// if it belongs to none.
func SessionIDFromClaims(claims jwt.MapClaims) string {
	if sessionID, ok := claims["sid"].(string); ok {
		return sessionID
	}
	return ""
}

// GenerateMFATempTokenWithLoginMethod generates a temporary token for MFA with the original login method.
func GenerateMFATempTokenWithLoginMethod(userEmail string, loginMethod string, secret string, tokenDuration time.Duration) (string, error) {
	return generateToken(userEmail, MFATempTokenAudience, tokenDuration, secret, &claimsMessage{LoginMethod: loginMethod})
}

// generateToken signs claims after filling in the registered ones.
func generateToken(userEmail, aud string, duration time.Duration, secret string, claims *claimsMessage) (string, error) {
	now := time.Now()
	claims.RegisteredClaims = jwt.RegisteredClaims{
		Audience:  jwt.ClaimStrings{aud},
		ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
		IssuedAt:  jwt.NewNumericDate(now),
		Issuer:    issuer,
		Subject:   userEmail,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = keyID

	return token.SignedString([]byte(secret))
}

// GenerateOAuth2AccessToken generates an access token for OAuth2 clients.
// The clientID is included in the token claims for audit purposes.
//
// audience is the canonical MCP resource URI stored on the grant at consent
// time. It is the caller's value on purpose: minting from the stored grant
// rather than live config means rotating the external URL invalidates
// outstanding tokens at /mcp (audience mismatch, clean 401 driving a re-auth)
// instead of quietly rebinding them to a resource the user never approved.
//
// scope and projects are the grant's stored values, carried verbatim like the
// audience.
func GenerateOAuth2AccessToken(userEmail, clientID, workspaceID, audience, scope string, projects []string, secret string, duration time.Duration) (string, error) {
	expirationTime := time.Now().Add(duration)
	return generateOAuth2Token(userEmail, clientID, workspaceID, audience, scope, projects, expirationTime, []byte(secret))
}

// ExpiredTokenClaims holds the claims extracted from an expired JWT.
type ExpiredTokenClaims struct {
	Subject     string
	WorkspaceID string
	Audience    []string
	TokenUse    string
}

// ExtractClaimsFromExpiredToken parses a JWT (even if expired) and returns key claims.
// Signature is still verified. Used by the Refresh endpoint to bind workspace to the session.
func ExtractClaimsFromExpiredToken(tokenString, secret string) (*ExpiredTokenClaims, error) {
	claims := &claimsMessage{}
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	token, err := parser.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, jwt.ErrSignatureInvalid
	}
	return &ExpiredTokenClaims{
		Subject:     claims.Subject,
		WorkspaceID: claims.WorkspaceID,
		Audience:    claims.Audience,
		TokenUse:    claims.TokenUse,
	}, nil
}

// generateOAuth2Token creates a JWT token with OAuth2-specific claims including client_id.
func generateOAuth2Token(userEmail, clientID, workspaceID, aud, scope string, projects []string, expirationTime time.Time, secret []byte) (string, error) {
	claims := &oauth2ClaimsMessage{
		ClientID: clientID,
		Scope:    scope,
		Projects: projects,
		claimsMessage: claimsMessage{
			RegisteredClaims: jwt.RegisteredClaims{
				Audience:  jwt.ClaimStrings{aud},
				ExpiresAt: jwt.NewNumericDate(expirationTime),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
				Issuer:    issuer,
				Subject:   userEmail,
			},
			WorkspaceID: workspaceID,
			TokenUse:    TokenUseMCP,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = keyID

	return token.SignedString(secret)
}

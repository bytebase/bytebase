package oauth2

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/log"
)

type revokeRequest struct {
	Token         string `form:"token"`
	TokenTypeHint string `form:"token_type_hint"`
	ClientID      string `form:"client_id"`
	ClientSecret  string `form:"client_secret"`
}

func (s *Service) handleRevoke(c *echo.Context) error {
	ctx := c.Request().Context()

	var req revokeRequest
	if err := c.Bind(&req); err != nil {
		return logRevokeReject(c, http.StatusBadRequest, "invalid_request", "failed to parse request", "bind_failed", "", err)
	}

	// Authenticate client
	clientID, clientSecret := extractRevokeClientCredentials(c, &req)
	if clientID == "" {
		return logRevokeReject(c, http.StatusUnauthorized, "invalid_client", "client authentication required", "missing_client_id", "", nil)
	}

	client, err := s.store.GetOAuth2Client(ctx, clientID)
	if err != nil {
		return logRevokeReject(c, http.StatusInternalServerError, "server_error", "failed to lookup client", "client_lookup_failed", clientID, err)
	}
	if client == nil {
		return logRevokeReject(c, http.StatusUnauthorized, "invalid_client", "client not found", "client_not_found", clientID, nil)
	}

	// Dynamic registration creates only public clients. Keep secret verification
	// for confidential clients registered before that restriction.
	if client.Config.TokenEndpointAuthMethod != "none" {
		if !verifySecret(client.ClientSecretHash, clientSecret) {
			return logRevokeReject(c, http.StatusUnauthorized, "invalid_client", "invalid client credentials", "invalid_client_secret", clientID, nil)
		}
	}

	// Validate token
	if req.Token == "" {
		return logRevokeReject(c, http.StatusBadRequest, "invalid_request", "token is required", "missing_token", clientID, nil)
	}

	// Try to revoke as refresh token
	// RFC 7009 says to return 200 even if token is invalid, but we log errors for debugging
	tokenHash := auth.HashToken(req.Token)
	hashPfx := tokenHashPrefix(tokenHash)
	familyID, err := s.store.RevokeOAuth2RefreshTokenByHash(ctx, client.ClientID, tokenHash)
	if err != nil {
		slog.Warn("failed to delete OAuth2 refresh token during revocation",
			slog.String("client_id", client.ClientID),
			slog.String("token_hash", hashPfx),
			log.BBError(err))
	} else {
		attrs := []slog.Attr{
			slog.String("path", c.Request().URL.Path),
			slog.String("client_id", client.ClientID),
			slog.String("token_hash", hashPfx),
		}
		if familyID != "" {
			attrs = append(attrs, slog.String("family_id", familyID))
		}
		if ua := c.Request().UserAgent(); ua != "" {
			attrs = append(attrs, slog.String("user_agent", ua))
		}
		slog.LogAttrs(ctx, slog.LevelInfo, "OAuth2 refresh token revoked", attrs...)
	}

	// Return success (RFC 7009: always return 200)
	return c.NoContent(http.StatusOK)
}

func logRevokeReject(c *echo.Context, status int, oauthError, description, reason, clientID string, err error) error {
	attrs := []slog.Attr{
		slog.String("path", c.Request().URL.Path),
		slog.Int("status", status),
		slog.String("oauth_error", oauthError),
		slog.String("reason", reason),
	}
	if clientID != "" {
		attrs = append(attrs, slog.String("client_id", clientID))
	}
	if ua := c.Request().UserAgent(); ua != "" {
		attrs = append(attrs, slog.String("user_agent", ua))
	}
	if err != nil {
		attrs = append(attrs, log.BBError(err))
	}
	level := slog.LevelWarn
	if status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	slog.LogAttrs(c.Request().Context(), level, "OAuth2 revoke request rejected", attrs...)
	return oauth2Error(c, status, oauthError, description)
}

func extractRevokeClientCredentials(c *echo.Context, req *revokeRequest) (clientID, clientSecret string) {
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

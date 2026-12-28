package server

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// checkWebSocketOrigin refuses a WebSocket opened by a page of another origin. Browsers
// apply no same-origin rule to WebSockets, and SameSite cookies are still sent from
// other subdomains. A request without an Origin is not from a browser page.
func checkWebSocketOrigin(stores *store.Store, profile *config.Profile) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			origin := r.Header.Get("Origin")
			// The dev frontend is served from another port, as in the CORS setup.
			if origin == "" || profile.Mode == common.ReleaseModeDev || isOwnOrigin(r, origin, stores, profile) {
				return next(c)
			}
			slog.Warn("refused a WebSocket from another origin; if this is the address users open, set it as the external URL",
				slog.String("origin", origin), slog.String("host", r.Host))
			return echo.NewHTTPError(http.StatusForbidden, "origin not allowed")
		}
	}
}

// isOwnOrigin reports whether origin is the host the browser connected to or the
// external URL. A proxy may replace Host and keep the original in X-Forwarded-Host. A
// page cannot set either one on a WebSocket. Their scheme is unknown behind a proxy that
// handles TLS.
func isOwnOrigin(r *http.Request, origin string, stores *store.Store, profile *config.Profile) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ",")
	if strings.EqualFold(u.Host, r.Host) || strings.EqualFold(u.Host, strings.TrimSpace(forwarded)) {
		return true
	}
	externalURL, err := utils.GetDiscoveryExternalURL(r.Context(), stores, profile)
	if err != nil {
		return false
	}
	external, err := url.Parse(externalURL)
	return err == nil && u.Scheme == external.Scheme && strings.EqualFold(u.Host, external.Host)
}

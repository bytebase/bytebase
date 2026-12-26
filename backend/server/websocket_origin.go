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
			if origin == "" || profile.Mode == common.ReleaseModeDev || isRequestHost(r, origin) {
				return next(c)
			}
			externalURL, err := utils.GetDiscoveryExternalURL(r.Context(), stores, profile)
			if err == nil && sameHost(externalURL, origin) {
				return next(c)
			}
			slog.Warn("refused a WebSocket from another origin; if this is the address users open, set it as the external URL",
				slog.String("origin", origin), slog.String("host", r.Host))
			return echo.NewHTTPError(http.StatusForbidden, "origin not allowed")
		}
	}
}

// isRequestHost reports whether origin is the host the browser connected to. A proxy may
// replace Host and keep the original in X-Forwarded-Host. A page cannot set either one
// on a WebSocket.
func isRequestHost(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ",")
	return strings.EqualFold(u.Host, r.Host) || strings.EqualFold(u.Host, strings.TrimSpace(forwarded))
}

func sameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Hostname() != "" &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) && portOf(ua) == portOf(ub)
}

func portOf(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

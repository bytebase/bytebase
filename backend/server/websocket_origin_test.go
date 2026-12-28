package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
)

func TestCheckWebSocketOrigin(t *testing.T) {
	_, stores, _ := testcontainer.NewMetadataDB(t)
	for _, tt := range []struct {
		name        string
		origin      string
		forwarded   string
		externalURL string
		mode        common.ReleaseMode
		want        int
	}{
		{name: "same host", origin: "http://backend:8080", want: http.StatusOK},
		{name: "same host behind TLS", origin: "https://backend:8080", want: http.StatusOK},
		{name: "not a browser", want: http.StatusOK},
		{name: "host kept by the proxy", origin: "https://bb.example.com", forwarded: "bb.example.com, inner", want: http.StatusOK},
		{name: "external URL", origin: "https://bb.example.com", externalURL: "https://bb.example.com/", want: http.StatusOK},
		{name: "dev frontend", origin: "http://localhost:3000", mode: common.ReleaseModeDev, want: http.StatusOK},
		{name: "sibling subdomain", origin: "https://evil.example.com", externalURL: "https://bb.example.com", want: http.StatusForbidden},
		{name: "another port", origin: "https://bb.example.com:8443", externalURL: "https://bb.example.com", want: http.StatusForbidden},
		{name: "external URL over plain HTTP", origin: "http://bb.example.com", externalURL: "https://bb.example.com", want: http.StatusForbidden},
		{name: "same host, not a web page", origin: "ftp://backend:8080", want: http.StatusForbidden},
		{name: "no external URL", origin: "https://evil.example.com", want: http.StatusForbidden},
		{name: "opaque origin", origin: "null", externalURL: "https://bb.example.com", want: http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.mode == "" {
				tt.mode = common.ReleaseModeProd
			}
			e := echo.New()
			e.GET("/lsp", func(c *echo.Context) error { return c.NoContent(http.StatusOK) },
				checkWebSocketOrigin(stores, &config.Profile{Mode: tt.mode, ExternalURL: tt.externalURL}))
			req := httptest.NewRequest(http.MethodGet, "http://backend:8080/lsp", nil)
			for name, value := range map[string]string{"Origin": tt.origin, "X-Forwarded-Host": tt.forwarded} {
				if value != "" {
					req.Header.Set(name, value)
				}
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			require.Equal(t, tt.want, rec.Code)
		})
	}
}

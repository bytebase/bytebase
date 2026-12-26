package lsp

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"
	"github.com/sourcegraph/jsonrpc2"

	wsjsonrpc2 "github.com/sourcegraph/jsonrpc2/websocket"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/stacktrace"
)

// The route's middleware has already checked the origin.
var upgrader = websocket.Upgrader{CheckOrigin: func(_ *http.Request) bool { return true }}

func (s *Server) Router(c *echo.Context) error {
	// Authenticate user before upgrading WebSocket connection
	accessTokenStr, err := auth.GetTokenFromHeaders(c.Request().Header)
	if err != nil {
		return echo.NewHTTPError(http.StatusUnauthorized, "missing access token")
	}

	// Authenticate user using server's auth interceptor
	token, err := s.authInterceptor.AuthenticateToken(c.Request().Context(), accessTokenStr)
	if err != nil {
		return echo.NewHTTPError(http.StatusUnauthorized, err.Error())
	}

	connection, err := upgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		slog.Error("Failed to upgrade websocket connection", log.BBError(errors.Errorf("errors: %v\n%s", err, stacktrace.TakeStacktrace(20 /* n */, 5 /* skip */))))
		return errors.Wrap(err, "could not upgrade to WebSocket")
	}
	defer connection.Close()

	handler := newHandler(s.store, s.iamManager, token.Expiry, token.CheckUser)
	ctx := c.Request().Context()
	ctx = context.WithValue(ctx, common.UserContextKey, token.User)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, token.WorkspaceID)
	<-jsonrpc2.NewConn(ctx, wsjsonrpc2.NewObjectStream(connection), handler, nil /* connOpt */).DisconnectNotify()
	return nil
}

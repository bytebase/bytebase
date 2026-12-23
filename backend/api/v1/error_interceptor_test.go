package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

type loginFunc struct {
	v1connect.UnimplementedAuthServiceHandler
	login func() error
}

func (s loginFunc) Login(ctx context.Context, _ *v1pb.LoginRequest) (*v1pb.LoginResponse, error) {
	info, _ := connect.CallInfoForServerContext(ctx)
	info.ResponseHeader().Add("Set-Cookie", "session=secret")
	info.ResponseTrailer().Add("Trailing", "set")
	if err := s.login(); err != nil {
		return nil, err
	}
	return &v1pb.LoginResponse{}, nil
}

func TestErrorInterceptor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		login        func() error
		wantCode     connect.Code
		wantMessage  string
		wantCategory string
	}{
		{
			name:        "a Connect error keeps its code and message",
			login:       func() error { return connect.NewError(connect.CodeNotFound, "no such user") },
			wantCode:    connect.CodeNotFound,
			wantMessage: "no such user",
		},
		{
			name:        "an error with no code keeps its message",
			login:       func() error { return errors.New("disk is full") },
			wantCode:    connect.CodeUnknown,
			wantMessage: "disk is full",
		},
		{
			name:        "an expired deadline",
			login:       func() error { return errors.Wrap(context.DeadlineExceeded, "read user") },
			wantCode:    connect.CodeDeadlineExceeded,
			wantMessage: "read user: context deadline exceeded",
		},
		{
			name:        "an expired network deadline",
			login:       func() error { return errors.Wrap(os.ErrDeadlineExceeded, "dial") },
			wantCode:    connect.CodeDeadlineExceeded,
			wantMessage: "dial: i/o timeout",
		},
		{
			name:        "a nil Connect error",
			login:       func() error { return (*connect.Error)(nil) },
			wantCode:    connect.CodeUnknown,
			wantMessage: "unknown",
		},
		{
			name:        "a panic hides its value",
			login:       func() error { panic("internal detail") },
			wantCode:    connect.CodeInternal,
			wantMessage: "internal error",
		},
		{
			name: "a connection failure sends its category",
			login: func() error {
				return newConnectionTestError(connect.CodeInvalidArgument, errors.New("connection refused"), "failed to connect")
			},
			wantCode:     connect.CodeInvalidArgument,
			wantMessage:  "failed to connect: connection refused",
			wantCategory: connectionCategoryNetworkUnreachable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			info, err := callLogin(t, tc.login)
			var connectErr *connect.Error
			require.ErrorAs(t, err, &connectErr)
			require.Equal(t, tc.wantCode, connectErr.Code())
			require.Equal(t, tc.wantMessage, connectErr.Message())
			require.Equal(t, tc.wantCategory, info.ResponseHeader().Get(connectionCategoryHeader))
			require.Empty(t, info.ResponseHeader().Values("Set-Cookie"), "a failed sign-in must not deliver a session")
			require.Empty(t, info.ResponseTrailer().Values("Trailing"))
		})
	}

	t.Run("a successful call keeps its headers", func(t *testing.T) {
		t.Parallel()
		info, err := callLogin(t, func() error { return nil })
		require.NoError(t, err)
		require.Equal(t, []string{"session=secret"}, info.ResponseHeader().Values("Set-Cookie"))
		require.Equal(t, []string{"set"}, info.ResponseTrailer().Values("Trailing"))
	})
}

func callLogin(t *testing.T, login func() error) (*connect.CallInfo, error) {
	t.Helper()
	connectServer := connect.NewServer(ErrorInterceptor)
	v1connect.RegisterAuthServiceHandler(connectServer, loginFunc{login: login})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, connectServer)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := v1connect.NewAuthServiceClient(connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL)))
	ctx, info := connect.NewClientContext(t.Context())
	_, err := client.Login(ctx, &v1pb.LoginRequest{})
	return info, err
}

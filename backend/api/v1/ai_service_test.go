package v1

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

func TestChatAcceptsOnlyEndUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default')`)
	require.NoError(t, err)

	var providerRequests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerRequests.Add(1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello"},"finish_reason":"stop"}]}`))
	}))
	defer provider.Close()
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Workspace: "default",
		Name:      storepb.SettingName_AI,
		Value:     &storepb.AISetting{Enabled: true, Provider: storepb.AISetting_OPEN_AI, Endpoint: provider.URL, ApiKey: "key", Model: "model"},
	})
	require.NoError(t, err)
	service := NewAIService(stores)

	for _, test := range []struct {
		name    string
		caller  *store.UserMessage
		refusal connect.Code
	}{
		{name: "end user", caller: &store.UserMessage{Type: storepb.PrincipalType_END_USER}},
		{name: "service account", caller: &store.UserMessage{Type: storepb.PrincipalType_SERVICE_ACCOUNT}, refusal: connect.CodePermissionDenied},
		{name: "workload identity", caller: &store.UserMessage{Type: storepb.PrincipalType_WORKLOAD_IDENTITY}, refusal: connect.CodePermissionDenied},
		{name: "no caller", refusal: connect.CodeUnauthenticated},
	} {
		t.Run(test.name, func(t *testing.T) {
			providerRequests.Store(0)
			callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
			callerCtx = context.WithValue(callerCtx, common.UserContextKey, test.caller)
			response, err := service.Chat(callerCtx, &v1pb.AIChatRequest{})
			if test.refusal != 0 {
				require.Equal(t, test.refusal, connect.CodeOf(err))
				require.Zero(t, providerRequests.Load())
				return
			}
			require.NoError(t, err)
			require.Equal(t, "hello", response.GetContent())
			require.EqualValues(t, 1, providerRequests.Load())
		})
	}
}

func TestAIProviderError(t *testing.T) {
	for _, test := range []struct {
		name       string
		err        error
		retryable  bool
		httpStatus int
		retryAfter time.Duration
	}{
		{name: "invalid credentials", err: &ai.HTTPError{Provider: "OpenAI", StatusCode: 401}, httpStatus: 401},
		{name: "permission denied", err: &ai.HTTPError{Provider: "Claude", StatusCode: 403}, httpStatus: 403},
		{name: "invalid request", err: &ai.HTTPError{StatusCode: 400}, httpStatus: 400},
		{name: "not found", err: &ai.HTTPError{StatusCode: 404}, httpStatus: 404},
		{name: "request timeout", err: &ai.HTTPError{StatusCode: 408}, retryable: true, httpStatus: 408},
		{name: "conflict", err: &ai.HTTPError{StatusCode: 409}, retryable: true, httpStatus: 409},
		{name: "rate limited", err: &ai.HTTPError{StatusCode: 429, RetryAfter: 1500 * time.Millisecond}, retryable: true, httpStatus: 429, retryAfter: 1500 * time.Millisecond},
		{name: "server error", err: &ai.HTTPError{StatusCode: 500}, retryable: true, httpStatus: 500},
		{name: "unavailable", err: &ai.HTTPError{StatusCode: 503}, retryable: true, httpStatus: 503},
		{name: "last server status", err: &ai.HTTPError{StatusCode: 599}, retryable: true, httpStatus: 599},
		{name: "outside server statuses", err: &ai.HTTPError{StatusCode: 600}, httpStatus: 600},
		{name: "missing status", err: &ai.HTTPError{}},
		{name: "explicit retry", err: &ai.HTTPError{StatusCode: 400, ShouldRetry: new(true)}, retryable: true, httpStatus: 400},
		{name: "explicit stop", err: &ai.HTTPError{StatusCode: 503, ShouldRetry: new(false)}, httpStatus: 503},
		{name: "exhausted quota overrides retry", err: &ai.HTTPError{StatusCode: 429, QuotaExhausted: true, ShouldRetry: new(true)}, httpStatus: 429},
		{name: "rejected tools override retry", err: &ai.HTTPError{StatusCode: 400, RefusesTools: true, ShouldRetry: new(true)}, httpStatus: 400},
		{name: "zero wait omitted", err: &ai.HTTPError{StatusCode: 429}, retryable: true, httpStatus: 429},
		{name: "negative wait omitted", err: &ai.HTTPError{StatusCode: 429, RetryAfter: -time.Second}, retryable: true, httpStatus: 429},
		{name: "long wait preserved", err: &ai.HTTPError{StatusCode: 429, RetryAfter: math.MaxInt64}, retryable: true, httpStatus: 429, retryAfter: math.MaxInt64},
		{name: "message does not override status", err: &ai.HTTPError{StatusCode: 400, Message: "request contains 429 and 503"}, httpStatus: 400},
		{name: "wrapped HTTP error", err: errors.Wrap(&ai.HTTPError{StatusCode: 502}, "provider failed"), retryable: true, httpStatus: 502},
		{name: "transport error", err: &ai.TransportError{}, retryable: true},
		{name: "wrapped transport error", err: errors.Wrap(&ai.TransportError{}, "provider failed"), retryable: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := aiProviderError(test.err)
			var connectErr *connect.Error
			require.ErrorAs(t, err, &connectErr)
			require.Equal(t, connect.CodeUnknown, connectErr.Code())
			require.Equal(t, test.err.Error(), connectErr.Message())
			require.ErrorIs(t, connectErr, test.err)
			info, retry := aiProviderErrorDetails(t, connectErr)
			require.Equal(t, "bytebase.com", info.Domain)
			require.Equal(t, "AI_PROVIDER_ERROR", info.Reason)
			metadata := map[string]string{"retryable": strconv.FormatBool(test.retryable)}
			if test.httpStatus > 0 {
				metadata["httpStatus"] = strconv.Itoa(test.httpStatus)
			}
			require.Equal(t, metadata, info.Metadata)
			if test.retryAfter > 0 {
				require.NotNil(t, retry)
				require.NoError(t, retry.RetryDelay.CheckValid())
				require.Equal(t, test.retryAfter, retry.RetryDelay.AsDuration())
				require.Len(t, connectErr.Details(), 2)
			} else {
				require.Nil(t, retry)
				require.Len(t, connectErr.Details(), 1)
			}
		})
	}
}

func TestAIProviderErrorPreservesOtherErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "nil"},
		{name: "canceled", err: context.Canceled},
		{name: "deadline", err: context.DeadlineExceeded},
		{name: "wrapped cancellation", err: errors.Wrap(context.Canceled, "request stopped")},
		{name: "disabled AI", err: connect.NewError(connect.CodeFailedPrecondition, "AI is not enabled")},
		{name: "Bytebase authentication", err: connect.NewError(connect.CodeUnauthenticated, "session expired")},
		{name: "Bytebase permission", err: connect.NewError(connect.CodePermissionDenied, "access denied")},
		{name: "generic error with status text", err: errors.New("upstream 429 unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.True(t, test.err == aiProviderError(test.err))
		})
	}
}

func TestAIProviderErrorConnectRoundTrip(t *testing.T) {
	for _, status := range []int{401, 403, 429, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			providerErr := &ai.HTTPError{Provider: "OpenAI", StatusCode: status, RetryAfter: 2500 * time.Millisecond, Message: "provider failure"}
			connectServer := connect.NewServer()
			v1connect.RegisterAIServiceHandler(connectServer, failingAIService{err: aiProviderError(providerErr)})
			mux := http.NewServeMux()
			connecthttp.Mount(mux, connectServer)
			server := httptest.NewServer(mux)
			defer server.Close()
			client := v1connect.NewAIServiceClient(connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL, connecthttp.WithProtoJSON())))
			_, err := client.Chat(context.Background(), &v1pb.AIChatRequest{})
			var connectErr *connect.Error
			require.ErrorAs(t, err, &connectErr)
			require.Equal(t, connect.CodeUnknown, connectErr.Code())
			require.Equal(t, providerErr.Error(), connectErr.Message())
			info, retry := aiProviderErrorDetails(t, connectErr)
			require.Equal(t, "bytebase.com", info.Domain)
			require.Equal(t, "AI_PROVIDER_ERROR", info.Reason)
			require.Equal(t, map[string]string{"httpStatus": strconv.Itoa(status), "retryable": strconv.FormatBool(status == 429 || status == 503)}, info.Metadata)
			require.NotNil(t, retry)
			require.NoError(t, retry.RetryDelay.CheckValid())
			require.Equal(t, providerErr.RetryAfter, retry.RetryDelay.AsDuration())
		})
	}
}

type failingAIService struct {
	v1connect.UnimplementedAIServiceHandler
	err error
}

func (s failingAIService) Chat(context.Context, *v1pb.AIChatRequest) (*v1pb.AIChatResponse, error) {
	return nil, s.err
}

func aiProviderErrorDetails(t *testing.T, err *connect.Error) (*errdetails.ErrorInfo, *errdetails.RetryInfo) {
	t.Helper()
	var info *errdetails.ErrorInfo
	var retry *errdetails.RetryInfo
	for _, detail := range err.Details() {
		value, err := connectproto.UnmarshalErrorDetail(detail)
		require.NoError(t, err)
		switch value := value.(type) {
		case *errdetails.ErrorInfo:
			require.Nil(t, info)
			info = value
		case *errdetails.RetryInfo:
			require.Nil(t, retry)
			retry = value
		default:
			t.Fatalf("unexpected detail %T", value)
		}
	}
	require.NotNil(t, info)
	return info, retry
}

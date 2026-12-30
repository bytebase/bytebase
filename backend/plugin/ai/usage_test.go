package ai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// sentRequests keeps the requests that Chat records.
type sentRequests struct {
	requests []*SentRequest
}

func (r *sentRequests) Record(_ context.Context, request *SentRequest) {
	r.requests = append(r.requests, request)
}

func TestChatRecordsWhatWasSent(t *testing.T) {
	t.Parallel()

	var received time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received = time.Now()
		_, _ = w.Write([]byte(`{"usage":{"input_tokens":100,"output_tokens":25}}`))
	}))
	defer server.Close()

	recorder := &sentRequests{}
	usage := Usage{
		Recorder:  recorder,
		Workspace: "ws",
		Actor:     "users/ann@example.com",
		ProjectID: "project-a",
		Feature:   storepb.AIUsage_RELEASE_CHECK,
		Session:   "session-a",
	}
	setting := &storepb.AISetting{Provider: storepb.AISetting_CLAUDE, Endpoint: server.URL, Model: "test-model"}
	called := time.Now()
	_, err := Chat(t.Context(), setting, usage, &v1pb.AIChatRequest{})
	require.NoError(t, err)

	require.Len(t, recorder.requests, 1)
	sent := recorder.requests[0]
	require.WithinRange(t, sent.StartTime, called, received)
	require.Equal(t, &SentRequest{
		Usage:        usage,
		StartTime:    sent.StartTime,
		Provider:     storepb.AISetting_CLAUDE,
		Model:        "test-model",
		InputTokens:  new(int32(100)),
		OutputTokens: new(int32(25)),
	}, sent)
}

func TestChatRecordsTheOutcome(t *testing.T) {
	t.Parallel()

	reply := func(status int, body string) func(http.ResponseWriter, *http.Request, context.CancelFunc) {
		return func(w http.ResponseWriter, _ *http.Request, _ context.CancelFunc) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	// The server notices that the caller left only after it read the body.
	waitForCallerToLeave := func(r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}
	tests := []struct {
		name string
		// serve is nil for a provider that refuses the connection.
		serve      func(w http.ResponseWriter, r *http.Request, cancel context.CancelFunc)
		timeout    time.Duration
		wantErr    bool
		wantFailed bool
	}{
		{name: "a reply", serve: reply(http.StatusOK, `{"stop_reason":"end_turn"}`)},
		{name: "a truncated reply", serve: reply(http.StatusOK, `{"stop_reason":"max_tokens"}`)},
		{name: "an error status", serve: reply(http.StatusTooManyRequests, `{}`), wantErr: true, wantFailed: true},
		{name: "a reply that is not JSON", serve: reply(http.StatusOK, `upstream error`), wantErr: true, wantFailed: true},
		{name: "a refused connection", wantErr: true, wantFailed: true},
		{
			name:       "a passed deadline",
			serve:      func(_ http.ResponseWriter, r *http.Request, _ context.CancelFunc) { waitForCallerToLeave(r) },
			timeout:    50 * time.Millisecond,
			wantErr:    true,
			wantFailed: true,
		},
		{
			name: "a canceled call",
			serve: func(_ http.ResponseWriter, r *http.Request, cancel context.CancelFunc) {
				cancel()
				waitForCallerToLeave(r)
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.timeout > 0 {
				ctx, cancel = context.WithTimeout(ctx, tt.timeout)
				defer cancel()
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { tt.serve(w, r, cancel) }))
			defer server.Close()
			if tt.serve == nil {
				server.Close()
			}

			recorder := &sentRequests{}
			setting := &storepb.AISetting{Provider: storepb.AISetting_CLAUDE, Endpoint: server.URL}
			_, err := Chat(ctx, setting, Usage{Recorder: recorder}, &v1pb.AIChatRequest{})
			require.Equal(t, tt.wantErr, err != nil, "%v", err)
			require.Len(t, recorder.requests, 1)
			require.Equal(t, tt.wantFailed, recorder.requests[0].Failed)
		})
	}
}

func TestChatRecordsNothingForARequestItCannotBuild(t *testing.T) {
	t.Parallel()

	for _, setting := range []*storepb.AISetting{
		{Provider: storepb.AISetting_OPEN_AI, Endpoint: "http://localhost/chat/completions"},
		{Provider: storepb.AISetting_OPEN_AI, Endpoint: "http://localhost/responses"},
		{Provider: storepb.AISetting_CLAUDE, Endpoint: "http://localhost"},
		{Provider: storepb.AISetting_GEMINI, Endpoint: "http://localhost"},
	} {
		t.Run(setting.Provider.String()+" "+setting.Endpoint, func(t *testing.T) {
			t.Parallel()

			recorder := &sentRequests{}
			_, err := Chat(t.Context(), setting, Usage{Recorder: recorder}, &v1pb.AIChatRequest{
				ToolDefinitions: []*v1pb.AIChatToolDefinition{{Name: "search", ParametersSchema: "not JSON"}},
			})
			require.ErrorContains(t, err, "failed to parse parameters schema for tool search")
			require.Empty(t, recorder.requests)
		})
	}
}

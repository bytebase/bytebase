package v1

import (
	"context"
	"strconv"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

// AIService implements the AI chat service with tool-calling support.
type AIService struct {
	v1connect.UnimplementedAIServiceHandler
	store *store.Store
}

// NewAIService creates a new AIService.
func NewAIService(store *store.Store) *AIService {
	return &AIService{store: store}
}

// Chat sends a conversation with tool definitions to the configured AI provider and returns the response.
func (s *AIService) Chat(ctx context.Context, req *v1pb.AIChatRequest) (*v1pb.AIChatResponse, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user not found")
	}
	if user.Type != storepb.PrincipalType_END_USER {
		return nil, connect.NewError(connect.CodePermissionDenied, "only end users can use AI chat")
	}

	aiSetting, err := s.store.GetAISetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	if !aiSetting.Enabled {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "AI is not enabled")
	}

	resp, err := ai.Chat(ctx, aiSetting, req)
	if err != nil {
		return nil, aiProviderError(err)
	}
	return resp, nil
}

func aiProviderError(err error) error {
	metadata := map[string]string{"retryable": "true"}
	var httpErr *ai.HTTPError
	var transportErr *ai.TransportError
	if errors.As(err, &httpErr) {
		retryable := httpErr.StatusCode == 408 || httpErr.StatusCode == 409 || httpErr.StatusCode == 429 || (httpErr.StatusCode >= 500 && httpErr.StatusCode <= 599)
		if httpErr.QuotaExhausted || httpErr.RefusesTools {
			retryable = false
		} else if httpErr.ShouldRetry != nil {
			retryable = *httpErr.ShouldRetry
		}
		metadata["retryable"] = strconv.FormatBool(retryable)
		if httpErr.StatusCode > 0 {
			metadata["httpStatus"] = strconv.Itoa(httpErr.StatusCode)
		}
	} else if !errors.As(err, &transportErr) {
		return err
	}

	// Provider authentication errors must not trigger Bytebase session recovery.
	result := connect.NewError(connect.CodeUnknown, err.Error()).WithCause(err)
	if detail, e := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Domain: "bytebase.com", Reason: "AI_PROVIDER_ERROR", Metadata: metadata}); e == nil {
		result = result.WithDetail(detail)
	}
	if httpErr != nil && httpErr.RetryAfter > 0 {
		if detail, e := connectproto.NewErrorDetail(&errdetails.RetryInfo{RetryDelay: durationpb.New(httpErr.RetryAfter)}); e == nil {
			result = result.WithDetail(detail)
		}
	}
	return result
}

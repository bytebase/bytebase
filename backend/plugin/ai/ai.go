// Package ai provides adapters for configured AI providers.
package ai

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Chat sends a chat request to the configured AI provider. It records every
// request that enters the HTTP client, whatever becomes of it.
func Chat(ctx context.Context, aiSetting *storepb.AISetting, usage Usage, request *v1pb.AIChatRequest, options ...ChatOption) (*v1pb.AIChatResponse, error) {
	sent := &SentRequest{Usage: usage, Provider: aiSetting.Provider, Model: aiSetting.Model}
	response, err := chat(ctx, aiSetting, request, sent, options...)
	if !sent.StartTime.IsZero() {
		sent.Failed = err != nil && !errors.Is(ctx.Err(), context.Canceled)
		usage.Recorder.Record(ctx, sent)
	}
	return response, err
}

func chat(ctx context.Context, aiSetting *storepb.AISetting, request *v1pb.AIChatRequest, sent *SentRequest, options ...ChatOption) (*v1pb.AIChatResponse, error) {
	switch aiSetting.Provider {
	case storepb.AISetting_OPEN_AI, storepb.AISetting_AZURE_OPENAI:
		return chatOpenAI(ctx, aiSetting, request, sent)
	case storepb.AISetting_GEMINI:
		return chatGemini(ctx, aiSetting, request, sent)
	case storepb.AISetting_CLAUDE:
		return chatClaude(ctx, aiSetting, request, sent, options...)
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported AI provider %s", aiSetting.Provider)
	}
}

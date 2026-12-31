package ai

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// reportedTokens lists the counts of a recorded request, and leaves out the
// ones that the provider did not report.
func reportedTokens(request *SentRequest) string {
	var counts []string
	for _, count := range []struct {
		name  string
		value *int32
	}{
		{"input", request.InputTokens},
		{"cached", request.CachedInputTokens},
		{"write", request.CacheWriteTokens},
		{"output", request.OutputTokens},
	} {
		if count.value != nil {
			counts = append(counts, fmt.Sprintf("%s=%d", count.name, *count.value))
		}
	}
	return strings.Join(counts, " ")
}

func TestChatTokenUsage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider storepb.AISetting_Provider
		endpoint string
		reply    string
		// want is the usage in the reply, and recorded the counts in the record.
		want     string
		recorded string
	}{
		{
			name:     "OpenAI chat completions includes cached input and reasoning output",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":125,"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":70,"cache_write_tokens":20},"completion_tokens":25,"completion_tokens_details":{"reasoning_tokens":15}}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25,"cachedInputTokens":70}`,
			recorded: "input=100 cached=70 write=20 output=25",
		},
		{
			name:     "OpenAI responses includes cached input and reasoning output",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"usage":{"total_tokens":125,"input_tokens":100,"input_tokens_details":{"cached_tokens":70,"cache_write_tokens":20},"output_tokens":25,"output_tokens_details":{"reasoning_tokens":15}}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25,"cachedInputTokens":70}`,
			recorded: "input=100 cached=70 write=20 output=25",
		},
		{
			name:     "Azure uses the same usage contract",
			provider: storepb.AISetting_AZURE_OPENAI,
			endpoint: "/responses",
			reply:    `{"usage":{"total_tokens":125,"input_tokens":100,"input_tokens_details":{"cached_tokens":70},"output_tokens":25}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25,"cachedInputTokens":70}`,
			recorded: "input=100 cached=70 output=25",
		},
		{
			name:     "OpenAI preserves the provider total rather than recomputing",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":150,"prompt_tokens":100,"completion_tokens":25}}`,
			want:     `{"totalTokens":150,"inputTokens":100,"outputTokens":25}`,
			recorded: "input=100 output=25",
		},
		{
			name:     "OpenAI total only leaves details unknown",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":125}}`,
			want:     `{"totalTokens":125}`,
		},
		{
			name:     "OpenAI partial details remain partial",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":125,"completion_tokens":25,"prompt_tokens_details":{}}}`,
			want:     `{"totalTokens":125,"outputTokens":25}`,
			recorded: "output=25",
		},
		{
			name:     "OpenAI zero is reported rather than unknown",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":0,"prompt_tokens":0,"completion_tokens":0,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}`,
			want:     `{"inputTokens":0,"outputTokens":0,"cachedInputTokens":0}`,
			recorded: "input=0 cached=0 write=0 output=0",
		},
		{
			name:     "OpenAI responses zero is reported rather than unknown",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"usage":{"total_tokens":0,"input_tokens":0,"output_tokens":0,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}`,
			want:     `{"inputTokens":0,"outputTokens":0,"cachedInputTokens":0}`,
			recorded: "input=0 cached=0 write=0 output=0",
		},
		{
			name:     "OpenAI missing total does not report an invented zero",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"prompt_tokens":100}}`,
			recorded: "input=100",
		},
		{
			name:     "OpenAI responses missing total does not report an invented zero",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"usage":{"input_tokens":100,"output_tokens":25}}`,
			recorded: "input=100 output=25",
		},
		{
			name:     "OpenAI cache write count in another form does not fail the reply",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"usage":{"total_tokens":125,"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":70,"cache_write_tokens":20.0},"completion_tokens":25}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25,"cachedInputTokens":70}`,
			recorded: "input=100 cached=70 output=25",
		},
		{
			name:     "OpenAI absent usage stays unknown",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{}`,
		},
		{
			name:     "Claude input includes cache creation and cache reads",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"usage":{"input_tokens":20,"cache_creation_input_tokens":30,"cache_read_input_tokens":50,"output_tokens":25}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25,"cachedInputTokens":50}`,
			recorded: "input=100 cached=50 write=30 output=25",
		},
		{
			name:     "Claude without caching leaves cache count unknown",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"usage":{"input_tokens":100,"output_tokens":25}}`,
			want:     `{"totalTokens":125,"inputTokens":100,"outputTokens":25}`,
			recorded: "input=100 output=25",
		},
		{
			name:     "Claude zero is reported rather than unknown",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":0}}`,
			want:     `{"inputTokens":0,"outputTokens":0,"cachedInputTokens":0}`,
			recorded: "input=0 cached=0 write=0 output=0",
		},
		{
			name:     "Claude partial usage cannot establish total",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"usage":{"input_tokens":100}}`,
			recorded: "input=100",
		},
		{
			name:     "Claude cache counts do not stand in for the input",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"usage":{"cache_creation_input_tokens":30,"cache_read_input_tokens":50,"output_tokens":25}}`,
			recorded: "cached=50 write=30 output=25",
		},
		{
			name:     "Claude absent usage stays unknown",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{}`,
		},
		{
			name:     "Gemini includes tool use prompt and reasoning output",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"totalTokenCount":137,"promptTokenCount":100,"cachedContentTokenCount":70,"toolUsePromptTokenCount":12,"candidatesTokenCount":10,"thoughtsTokenCount":15}}`,
			want:     `{"totalTokens":137,"inputTokens":112,"outputTokens":25,"cachedInputTokens":70}`,
			recorded: "input=112 cached=70 output=25",
		},
		{
			name:     "Gemini preserves the provider total rather than recomputing",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"totalTokenCount":150,"promptTokenCount":100,"candidatesTokenCount":25}}`,
			want:     `{"totalTokens":150,"inputTokens":100,"outputTokens":25}`,
			recorded: "input=100 output=25",
		},
		{
			name:     "Gemini total only leaves details unknown",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"totalTokenCount":125}}`,
			want:     `{"totalTokens":125}`,
		},
		{
			name:     "Gemini partial details remain partial",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"totalTokenCount":125,"promptTokenCount":100}}`,
			want:     `{"totalTokens":125,"inputTokens":100}`,
			recorded: "input=100",
		},
		{
			name:     "Gemini reply that ran out of tokens while thinking",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"candidates":[{"content":{},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"totalTokenCount":109,"promptTokenCount":10,"thoughtsTokenCount":99}}`,
			want:     `{"totalTokens":109,"inputTokens":10}`,
			recorded: "input=10 output=99",
		},
		{
			name:     "Gemini zero is reported rather than unknown",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"totalTokenCount":0,"promptTokenCount":0,"cachedContentTokenCount":0,"candidatesTokenCount":0}}`,
			want:     `{"inputTokens":0,"outputTokens":0,"cachedInputTokens":0}`,
			recorded: "input=0 cached=0 output=0",
		},
		{
			name:     "Gemini missing total does not report an invented zero",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"usageMetadata":{"promptTokenCount":100}}`,
			recorded: "input=100",
		},
		{
			name:     "Gemini absent usage stays unknown",
			provider: storepb.AISetting_GEMINI,
			reply:    `{}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			response, sent, err := recordScriptedReply(t, tt.provider, tt.endpoint, tt.reply)
			require.NoError(t, err)
			require.Equal(t, tt.recorded, reportedTokens(sent))
			if tt.want == "" {
				require.Nil(t, response.Usage)
				return
			}
			require.NotNil(t, response.Usage)
			usage, err := protojson.Marshal(response.Usage)
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(usage))
		})
	}
}

func TestChatRecordsTheTokensOfARejectedReply(t *testing.T) {
	t.Parallel()

	const (
		chatCompletionsUsage = `"usage":{"total_tokens":125,"prompt_tokens":100,"completion_tokens":25}`
		responsesUsage       = `"usage":{"total_tokens":125,"input_tokens":100,"output_tokens":25}`
		claudeUsage          = `"usage":{"input_tokens":100,"output_tokens":25}`
		geminiUsage          = `"usageMetadata":{"totalTokenCount":125,"promptTokenCount":100,"candidatesTokenCount":25}`
	)
	tests := []struct {
		name     string
		provider storepb.AISetting_Provider
		endpoint string
		reply    string
		wantErr  string
	}{
		{
			name:     "OpenAI chat completions tool call",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"choices":[{"message":{"tool_calls":["search"]}}],` + chatCompletionsUsage + `}`,
			wantErr:  "failed to parse tool call",
		},
		{
			name:     "OpenAI chat completions field of the wrong type",
			provider: storepb.AISetting_OPEN_AI,
			reply:    `{"choices":"done",` + chatCompletionsUsage + `}`,
			wantErr:  "failed to unmarshal OpenAI response",
		},
		{
			name:     "OpenAI responses error",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"status":"failed","error":{"message":"The server had an error."},` + responsesUsage + `}`,
			wantErr:  "OpenAI Responses API returned error",
		},
		{
			name:     "OpenAI responses incomplete reply",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},` + responsesUsage + `}`,
			wantErr:  "OpenAI Responses API returned an incomplete response",
		},
		{
			name:     "OpenAI responses output item",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"output":["done"],` + responsesUsage + `}`,
			wantErr:  "failed to parse OpenAI Responses output item",
		},
		{
			name:     "OpenAI responses field of the wrong type",
			provider: storepb.AISetting_OPEN_AI,
			endpoint: "/responses",
			reply:    `{"output":"done",` + responsesUsage + `}`,
			wantErr:  "failed to unmarshal OpenAI Responses response",
		},
		{
			name:     "Claude content block",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"content":["done"],` + claudeUsage + `}`,
			wantErr:  "failed to parse Claude response content block",
		},
		{
			name:     "Claude field of the wrong type",
			provider: storepb.AISetting_CLAUDE,
			reply:    `{"content":"done",` + claudeUsage + `}`,
			wantErr:  "failed to unmarshal Claude response",
		},
		{
			name:     "Gemini part",
			provider: storepb.AISetting_GEMINI,
			reply:    `{"candidates":[{"content":{"parts":["done"]}}],` + geminiUsage + `}`,
			wantErr:  "failed to unmarshal Gemini response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, sent, err := recordScriptedReply(t, tt.provider, tt.endpoint, tt.reply)
			require.ErrorContains(t, err, tt.wantErr)
			require.True(t, sent.Failed)
			require.Equal(t, "input=100 output=25", reportedTokens(sent))
		})
	}
}

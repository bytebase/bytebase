package ai

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Gemini chat types with tool-calling support.

type chatGeminiRequest struct {
	SystemInstruction *chatGeminiSystemInstruction `json:"systemInstruction,omitempty"`
	Contents          []chatGeminiContent          `json:"contents"`
	Tools             []chatGeminiTool             `json:"tools,omitempty"`
}

type chatGeminiSystemInstruction struct {
	Parts []chatGeminiPart `json:"parts"`
}

type chatGeminiContent struct {
	Role  string           `json:"role"`
	Parts []chatGeminiPart `json:"parts"`
}

type chatGeminiPart struct {
	Text             string                    `json:"text,omitempty"`
	FunctionCall     *chatGeminiFunctionCall   `json:"functionCall,omitempty"`
	FunctionResponse *chatGeminiFunctionResult `json:"functionResponse,omitempty"`
	ThoughtSignature string                    `json:"thoughtSignature,omitempty"`
}

type chatGeminiFunctionCall struct {
	Name string `json:"name"`
	Args any    `json:"args"`
}

type chatGeminiFunctionResult struct {
	Name     string `json:"name"`
	Response any    `json:"response"`
}

type chatGeminiTool struct {
	FunctionDeclarations []chatGeminiFunctionDecl `json:"functionDeclarations"`
}

type chatGeminiFunctionDecl struct {
	Name                 string `json:"name"`
	Description          string `json:"description"`
	ParametersJSONSchema any    `json:"parametersJsonSchema"`
}

type chatGeminiUsage struct {
	TotalTokenCount         *int32 `json:"totalTokenCount"`
	PromptTokenCount        *int32 `json:"promptTokenCount"`
	CachedContentTokenCount *int32 `json:"cachedContentTokenCount"`
	CandidatesTokenCount    *int32 `json:"candidatesTokenCount"`
	ToolUsePromptTokenCount *int32 `json:"toolUsePromptTokenCount"`
	ThoughtsTokenCount      *int32 `json:"thoughtsTokenCount"`
}

type chatGeminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []chatGeminiResponsePart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *chatGeminiUsage `json:"usageMetadata,omitempty"`
}

type chatGeminiResponsePart struct {
	Text             string                  `json:"text,omitempty"`
	FunctionCall     *chatGeminiFunctionCall `json:"functionCall,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
}

func newGeminiToolCallID(name string) string {
	return fmt.Sprintf("call_%s_%s", name, uuid.NewString())
}

// geminiFunctionResponse shapes a tool result for Gemini, which accepts a JSON
// object only and rejects an array or a scalar with a 400.
func geminiFunctionResponse(content string) map[string]any {
	var parsed any
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return map[string]any{"result": content}
	}
	if object, ok := parsed.(map[string]any); ok {
		return object
	}
	return map[string]any{"result": parsed}
}

type geminiErrorReply struct {
	Error struct {
		Message json.RawMessage `json:"message"`
		Details []struct {
			Type       string `json:"@type"`
			RetryDelay string `json:"retryDelay"`
		} `json:"details"`
	} `json:"error"`
}

// readGeminiFailure reads the wait Gemini asks for, which it can put in a
// google.rpc.RetryInfo detail of the error body. The delay is a protobuf
// Duration in JSON: decimal seconds with an "s" suffix, such as "34.074824224s".
func readGeminiFailure(httpErr *HTTPError) {
	var reply geminiErrorReply
	if err := json.Unmarshal([]byte(httpErr.body), &reply); err != nil {
		return
	}
	httpErr.Message = readMessage(reply.Error.Message)
	for _, detail := range reply.Error.Details {
		if detail.Type != "type.googleapis.com/google.rpc.RetryInfo" {
			continue
		}
		seconds, ok := strings.CutSuffix(detail.RetryDelay, "s")
		if !ok {
			continue
		}
		if delay, ok := parseDecimal(seconds, time.Second); ok {
			httpErr.RetryAfter = max(httpErr.RetryAfter, delay)
		}
	}
}

// appendGeminiContent adds parts as a turn of role. Gemini expects the roles
// to alternate, so parts with the role of the last turn join that turn, as the
// results of parallel function calls do in Google's examples.
func appendGeminiContent(contents []chatGeminiContent, role string, parts ...chatGeminiPart) []chatGeminiContent {
	if last := len(contents) - 1; last >= 0 && contents[last].Role == role {
		contents[last].Parts = append(contents[last].Parts, parts...)
		return contents
	}
	return append(contents, chatGeminiContent{Role: role, Parts: parts})
}

func chatGemini(ctx context.Context, aiSetting *storepb.AISetting, request *v1pb.AIChatRequest, sent *SentRequest) (*v1pb.AIChatResponse, error) {
	payload := chatGeminiRequest{}

	var systemParts []chatGeminiPart
	for _, m := range request.Messages {
		switch m.Role {
		case v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_SYSTEM:
			if m.GetContent() != "" {
				systemParts = append(systemParts, chatGeminiPart{Text: m.GetContent()})
			}
		case v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER:
			payload.Contents = appendGeminiContent(payload.Contents, "user", chatGeminiPart{Text: m.GetContent()})
		case v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_ASSISTANT:
			var parts []chatGeminiPart
			if m.Content != nil && *m.Content != "" {
				parts = append(parts, chatGeminiPart{Text: *m.Content})
			}
			for _, tc := range m.ToolCalls {
				var args any
				if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
					args = tc.Arguments
				}
				part := chatGeminiPart{
					FunctionCall: &chatGeminiFunctionCall{
						Name: tc.Name,
						Args: args,
					},
				}
				if tc.Metadata != nil {
					part.ThoughtSignature = geminiThoughtSignatureFromMetadata(*tc.Metadata)
				}
				parts = append(parts, part)
			}
			payload.Contents = appendGeminiContent(payload.Contents, "model", parts...)
		case v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_TOOL:
			// Gemini uses functionResponse parts in a "user" role message.
			// We need the tool name; get it from the tool call ID by searching prior messages.
			toolName := getToolNameFromMessages(request.Messages, m.GetToolCallId())
			resultData := geminiFunctionResponse(m.GetContent())
			payload.Contents = appendGeminiContent(payload.Contents, "user", chatGeminiPart{
				FunctionResponse: &chatGeminiFunctionResult{
					Name:     toolName,
					Response: resultData,
				},
			})
		default:
		}
	}
	if len(systemParts) > 0 {
		if len(payload.Contents) == 0 {
			// Gemini rejects a request with empty contents.
			payload.Contents = []chatGeminiContent{{Role: "user", Parts: systemParts}}
		} else {
			payload.SystemInstruction = &chatGeminiSystemInstruction{Parts: systemParts}
		}
	}

	if len(request.ToolDefinitions) > 0 {
		var decls []chatGeminiFunctionDecl
		for _, td := range request.ToolDefinitions {
			var params any
			if err := json.Unmarshal([]byte(td.ParametersSchema), &params); err != nil {
				return nil, errors.Errorf("failed to parse parameters schema for tool %s: %s", td.Name, err)
			}
			decls = append(decls, chatGeminiFunctionDecl{
				Name:                 td.Name,
				Description:          td.Description,
				ParametersJSONSchema: params,
			})
		}
		payload.Tools = []chatGeminiTool{{FunctionDeclarations: decls}}
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.Errorf("failed to marshal Gemini request: %s", err)
	}

	requestURL, err := url.JoinPath(aiSetting.Endpoint, "models", aiSetting.Model+":generateContent")
	if err != nil {
		return nil, errors.Wrap(err, "failed to build Gemini request URL")
	}
	httpReq, err := http.NewRequestWithContext(ctx, "POST", requestURL, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return nil, errors.Errorf("failed to create HTTP request: %s", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", aiSetting.ApiKey)

	body, err := doHTTPRequest(ctx, httpReq, sent, "Gemini", readGeminiFailure)
	if err != nil {
		return nil, err
	}

	var resp chatGeminiResponse
	err = json.Unmarshal(body, &resp)
	if usage := resp.UsageMetadata; usage != nil {
		// Gemini's total includes tool-use prompts and thoughts separately from candidates.
		sent.InputTokens = addOptionalTokenCounts(usage.PromptTokenCount, usage.ToolUsePromptTokenCount)
		sent.CachedInputTokens = usage.CachedContentTokenCount
		// Gemini leaves out a count of zero, so a reply that ran out of tokens
		// while thinking reports its thoughts and no candidates.
		sent.OutputTokens = cmp.Or(addOptionalTokenCounts(usage.CandidatesTokenCount, usage.ThoughtsTokenCount), usage.ThoughtsTokenCount)
	}
	if err != nil {
		return nil, errors.Errorf("failed to unmarshal Gemini response: %s", err)
	}

	result := &v1pb.AIChatResponse{}
	if usage := resp.UsageMetadata; usage != nil {
		outputTokens := addOptionalTokenCounts(usage.CandidatesTokenCount, usage.ThoughtsTokenCount)
		result.Usage = newAIChatUsage(usage.TotalTokenCount, sent.InputTokens, outputTokens, sent.CachedInputTokens)
	}
	if len(resp.Candidates) > 0 {
		result.StopReason = geminiStopReason(resp.Candidates[0].FinishReason)
		var textContent string
		for _, part := range resp.Candidates[0].Content.Parts {
			if part.Text != "" {
				textContent += part.Text
			}
			if part.FunctionCall != nil {
				args, err := json.Marshal(part.FunctionCall.Args)
				if err != nil {
					return nil, errors.Errorf("failed to marshal function call args: %s", err)
				}
				tc := &v1pb.AIChatToolCall{
					Id:        newGeminiToolCallID(part.FunctionCall.Name),
					Name:      part.FunctionCall.Name,
					Arguments: string(args),
				}
				if part.ThoughtSignature != "" {
					metadata, err := buildChatToolCallMetadata(nil, part.ThoughtSignature)
					if err != nil {
						return nil, errors.Errorf("failed to encode Gemini tool metadata: %s", err)
					}
					tc.Metadata = metadata
				}
				result.ToolCalls = append(result.ToolCalls, tc)
			}
		}
		if textContent != "" {
			result.Content = &textContent
		}
	} else {
		result.StopReason = geminiPromptBlockStopReason(resp.PromptFeedback.BlockReason)
	}
	return result, nil
}

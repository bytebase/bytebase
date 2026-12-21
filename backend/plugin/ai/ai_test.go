package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestChatGeminiPartMarshalsThoughtSignatureOnPart(t *testing.T) {
	t.Parallel()

	payload := chatGeminiRequest{
		Contents: []chatGeminiContent{{
			Role: "model",
			Parts: []chatGeminiPart{{
				FunctionCall: &chatGeminiFunctionCall{
					Name: "list_tables",
					Args: map[string]any{"database": "db"},
				},
				ThoughtSignature: "sig-123",
			}},
		}},
	}

	payloadBytes, err := json.Marshal(payload)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(payloadBytes, &raw))

	contents, ok := raw["contents"].([]any)
	require.True(t, ok)
	require.Len(t, contents, 1)

	content, ok := contents[0].(map[string]any)
	require.True(t, ok)

	parts, ok := content["parts"].([]any)
	require.True(t, ok)
	require.Len(t, parts, 1)

	part, ok := parts[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "sig-123", part["thoughtSignature"])

	functionCall, ok := part["functionCall"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "list_tables", functionCall["name"])
	require.NotContains(t, functionCall, "thoughtSignature")
}

func TestChatGeminiResponsePartUnmarshalsThoughtSignatureFromPart(t *testing.T) {
	t.Parallel()

	var part chatGeminiResponsePart
	err := json.Unmarshal([]byte(`{
		"functionCall": {
			"name": "list_tables",
			"args": {"database": "db"}
		},
		"thoughtSignature": "sig-123"
	}`), &part)
	require.NoError(t, err)
	require.NotNil(t, part.FunctionCall)
	require.Equal(t, "list_tables", part.FunctionCall.Name)
	require.Equal(t, "sig-123", part.ThoughtSignature)
}

func TestBuildChatToolCallMetadataExtractsGeminiThoughtSignature(t *testing.T) {
	t.Parallel()

	rawToolCall := json.RawMessage(`{
		"id": "call-1",
		"type": "function",
		"function": {
			"name": "get_page_state",
			"arguments": "{}"
		},
		"extra_content": {
			"google": {
				"thought_signature": "sig-123"
			}
		}
	}`)

	metadata, err := buildChatToolCallMetadata(rawToolCall, "")
	require.NoError(t, err)
	require.NotNil(t, metadata)
	require.Equal(t, "sig-123", geminiThoughtSignatureFromMetadata(*metadata))
	require.JSONEq(t, string(rawToolCall), string(openAIToolCallFromMetadata(*metadata)))
}

func TestGeminiThoughtSignatureFromMetadataSupportsLegacyFormats(t *testing.T) {
	t.Parallel()

	t.Run("legacy raw tool call with thought signature", func(t *testing.T) {
		t.Parallel()

		metadata := `{
			"id": "call-1",
			"type": "function",
			"function": {
				"name": "get_page_state",
				"arguments": "{}"
			},
			"extra_content": {
				"google": {
					"thought_signature": "sig-legacy"
				}
			}
		}`
		require.Equal(t, "sig-legacy", geminiThoughtSignatureFromMetadata(metadata))
	})

	t.Run("legacy raw tool call without thought signature", func(t *testing.T) {
		t.Parallel()

		metadata := `{
			"id": "call-2",
			"type": "function",
			"function": {
				"name": "search_api",
				"arguments": "{}"
			}
		}`
		require.Empty(t, geminiThoughtSignatureFromMetadata(metadata))
	})

	t.Run("native Gemini thought signature string", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, "sig-native", geminiThoughtSignatureFromMetadata("sig-native"))
	})
}

func TestChatGeminiGeneratesUniqueToolCallIDs(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{
			"candidates": [{
				"content": {
					"parts": [
						{"functionCall": {"name": "search_api", "args": {"service": "SQLService"}}},
						{"functionCall": {"name": "search_api", "args": {"operationId": "SQLService/Query"}}}
					]
				}
			}]
		}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	resp, err := chatGemini(
		context.Background(),
		&storepb.AISetting{
			Endpoint: server.URL,
			Model:    "gemini-2.5-pro",
			ApiKey:   "test-key",
		},
		&v1pb.AIChatRequest{},
	)
	require.NoError(t, err)
	require.Len(t, resp.ToolCalls, 2)
	require.NotEqual(t, resp.ToolCalls[0].Id, resp.ToolCalls[1].Id)
}

func TestGeminiFunctionResponseIsAlwaysAnObject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    map[string]any
	}{
		{name: "object passes through", content: `{"rows": 7}`, want: map[string]any{"rows": float64(7)}},
		{name: "array is wrapped", content: `[{"name": "orders"}]`, want: map[string]any{"result": []any{map[string]any{"name": "orders"}}}},
		{name: "number is wrapped", content: `42`, want: map[string]any{"result": float64(42)}},
		{name: "plain text is wrapped", content: "CREATE TABLE orders (id bigint);", want: map[string]any{"result": "CREATE TABLE orders (id bigint);"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, geminiFunctionResponse(tc.content))
		})
	}
}

func TestChatGeminiSendsSystemMessagesAsSystemInstruction(t *testing.T) {
	t.Parallel()

	system := "You review SQL."
	user := "ALTER TABLE orders ADD COLUMN note text;"
	tests := []struct {
		name         string
		messages     []*v1pb.AIChatMessage
		wantSystem   []string
		wantContents []string
	}{
		{
			name: "system and user",
			messages: []*v1pb.AIChatMessage{
				{Role: v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_SYSTEM, Content: &system},
				{Role: v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER, Content: &user},
			},
			wantSystem:   []string{system},
			wantContents: []string{user},
		},
		{
			name: "system only falls back to a user turn",
			messages: []*v1pb.AIChatMessage{
				{Role: v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_SYSTEM, Content: &system},
			},
			wantContents: []string{system},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var payload chatGeminiRequest
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
				w.Header().Set("Content-Type", "application/json")
				_, err := w.Write([]byte(`{"candidates": [{"content": {"parts": [{"text": "ok"}]}}]}`))
				require.NoError(t, err)
			}))
			defer server.Close()

			_, err := chatGemini(
				context.Background(),
				&storepb.AISetting{Endpoint: server.URL, Model: "gemini-3.5-flash", ApiKey: "test-key"},
				&v1pb.AIChatRequest{Messages: tc.messages},
			)
			require.NoError(t, err)

			var gotSystem []string
			if payload.SystemInstruction != nil {
				for _, part := range payload.SystemInstruction.Parts {
					gotSystem = append(gotSystem, part.Text)
				}
			}
			require.Equal(t, tc.wantSystem, gotSystem)

			var gotContents []string
			for _, content := range payload.Contents {
				require.Equal(t, "user", content.Role)
				for _, part := range content.Parts {
					gotContents = append(gotContents, part.Text)
				}
			}
			require.Equal(t, tc.wantContents, gotContents)
		})
	}
}

func TestChatOpenAIResponsesEndpointUsesResponsesWireFormat(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "test-key", r.Header.Get("api-key"))
		require.Empty(t, r.Header.Get("Authorization"))

		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		require.Equal(t, "deployment", payload["model"])
		require.Equal(t, false, payload["store"])
		require.Equal(t, []any{"reasoning.encrypted_content"}, payload["include"])
		require.NotContains(t, payload, "messages")
		require.Contains(t, payload, "input")
		tools, ok := payload["tools"].([]any)
		require.True(t, ok)
		require.Equal(t, map[string]any{
			"type":        "function",
			"name":        "list_tables",
			"description": "Lists tables",
			"parameters":  map[string]any{"type": "object"},
			"strict":      false,
		}, tools[0])

		_, err := w.Write([]byte(`{
			"output": [{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "hello"}]}],
			"usage": {"total_tokens": 3}
		}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	content := "Find tables"
	resp, err := chatOpenAI(
		context.Background(),
		&storepb.AISetting{
			Provider: storepb.AISetting_AZURE_OPENAI,
			Endpoint: server.URL + "/openai/v1/responses",
			Model:    "deployment",
			ApiKey:   "test-key",
		},
		&v1pb.AIChatRequest{
			Messages: []*v1pb.AIChatMessage{{
				Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
				Content: &content,
			}},
			ToolDefinitions: []*v1pb.AIChatToolDefinition{{
				Name:             "list_tables",
				Description:      "Lists tables",
				ParametersSchema: `{"type":"object"}`,
			}},
		},
	)
	require.NoError(t, err)
	require.Equal(t, "hello", resp.GetContent())
	require.EqualValues(t, 3, resp.GetUsage().GetTotalTokens())
}

func TestChatOpenAIResponsesPreservesOptionalToolParameters(t *testing.T) {
	t.Parallel()

	for _, provider := range []storepb.AISetting_Provider{storepb.AISetting_OPEN_AI, storepb.AISetting_AZURE_OPENAI} {
		t.Run(provider.String(), func(t *testing.T) {
			t.Parallel()
			for _, requiredName := range []bool{false, true} {
				t.Run(map[bool]string{false: "all optional", true: "required name"}[requiredName], func(t *testing.T) {
					t.Parallel()
					parameters := map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name": map[string]any{"type": "string"},
							"section": map[string]any{
								"type": "string",
								"enum": []any{"overview", "rule", "exemption", "semantic-type"},
							},
						},
					}
					if requiredName {
						parameters["required"] = []any{"name"}
					}
					schema, err := json.Marshal(parameters)
					require.NoError(t, err)
					requests := make(chan map[string]any, 1)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var payload map[string]any
						if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
							t.Errorf("failed to decode request: %v", err)
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						requests <- payload
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"function_call","call_id":"call-1","name":"get_skill","arguments":"{\"name\":\"query\"}"}]}`))
					}))
					t.Cleanup(server.Close)
					response, err := Chat(context.Background(), &storepb.AISetting{
						Provider: provider,
						Endpoint: server.URL + "/v1/responses",
						Model:    "test-model",
						ApiKey:   "test-key",
					}, &v1pb.AIChatRequest{
						ToolDefinitions: []*v1pb.AIChatToolDefinition{{
							Name:             "get_skill",
							Description:      "Load a workflow; section is for data-masking only.",
							ParametersSchema: string(schema),
						}},
					})
					require.NoError(t, err)
					payload := <-requests
					require.Equal(t, []any{map[string]any{
						"type":        "function",
						"name":        "get_skill",
						"description": "Load a workflow; section is for data-masking only.",
						"parameters":  parameters,
						"strict":      false,
					}}, payload["tools"])
					require.Len(t, response.ToolCalls, 1)
					require.Equal(t, "get_skill", response.ToolCalls[0].Name)
					require.JSONEq(t, `{"name":"query"}`, response.ToolCalls[0].Arguments)
				})
			}
		})
	}
}

func TestChatOpenAIResponsesReplaysOutputForToolResult(t *testing.T) {
	t.Parallel()

	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		input, ok := payload["input"].([]any)
		require.True(t, ok)

		switch requestCount {
		case 1:
			_, err := w.Write([]byte(`{
				"output": [
					{"type": "reasoning", "id": "rs_1", "encrypted_content": "ciphertext"},
					{"type": "function_call", "call_id": "call_1", "name": "list_tables", "arguments": "{}"}
				]
			}`))
			require.NoError(t, err)
		case 2:
			require.Contains(t, input, map[string]any{
				"type":              "reasoning",
				"id":                "rs_1",
				"encrypted_content": "ciphertext",
			})
			require.Contains(t, input, map[string]any{
				"type":      "function_call",
				"call_id":   "call_1",
				"name":      "list_tables",
				"arguments": "{}",
			})
			require.Contains(t, input, map[string]any{
				"type":    "function_call_output",
				"call_id": "call_1",
				"output":  "users, projects",
			})
			_, err := w.Write([]byte(`{"output": []}`))
			require.NoError(t, err)
		default:
			t.Fatalf("unexpected request %d", requestCount)
		}
	}))
	defer server.Close()

	userContent := "Find tables"
	setting := &storepb.AISetting{
		Endpoint: server.URL + "/responses",
		Model:    "deployment",
		ApiKey:   "test-key",
	}
	first, err := chatOpenAI(context.Background(), setting, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{{
			Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
			Content: &userContent,
		}},
	})
	require.NoError(t, err)
	require.Len(t, first.ToolCalls, 1)

	toolResult := "users, projects"
	_, err = chatOpenAI(context.Background(), setting, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{
			{
				Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
				Content: &userContent,
			},
			{
				Role:      v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_ASSISTANT,
				ToolCalls: first.ToolCalls,
			},
			{
				Role:       v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_TOOL,
				Content:    &toolResult,
				ToolCallId: &first.ToolCalls[0].Id,
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 2, requestCount)
}

func TestChatClaudeReplaysThinkingBlocksForToolResult(t *testing.T) {
	t.Parallel()

	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))

		switch requestCount {
		case 1:
			_, err := w.Write([]byte(`{
				"content": [
					{"type": "thinking", "thinking": "", "signature": "sig_1"},
					{"type": "text", "text": "I will check the tables."},
					{"type": "tool_use", "id": "toolu_1", "name": "list_tables", "input": {}}
				]
			}`))
			require.NoError(t, err)
		case 2:
			messages, ok := payload["messages"].([]any)
			require.True(t, ok)
			require.Contains(t, messages, map[string]any{
				"role": "assistant",
				"content": []any{
					map[string]any{"type": "thinking", "thinking": "", "signature": "sig_1"},
					map[string]any{"type": "text", "text": "I will check the tables."},
					map[string]any{"type": "tool_use", "id": "toolu_1", "name": "list_tables", "input": map[string]any{}},
				},
			})
			_, err := w.Write([]byte(`{"content": []}`))
			require.NoError(t, err)
		default:
			t.Fatalf("unexpected request %d", requestCount)
		}
	}))
	defer server.Close()

	userContent := "Find tables"
	setting := &storepb.AISetting{
		Endpoint: server.URL,
		Model:    "claude-sonnet-5",
		ApiKey:   "test-key",
	}
	first, err := chatClaude(context.Background(), setting, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{{
			Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
			Content: &userContent,
		}},
	})
	require.NoError(t, err)
	require.Len(t, first.ToolCalls, 1)
	require.NotNil(t, first.ToolCalls[0].Metadata)
	require.Equal(t, "I will check the tables.", first.GetContent())

	toolResult := "users, projects"
	_, err = chatClaude(context.Background(), setting, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{
			{
				Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
				Content: &userContent,
			},
			{
				Role:      v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_ASSISTANT,
				ToolCalls: first.ToolCalls,
			},
			{
				Role:       v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_TOOL,
				Content:    &toolResult,
				ToolCallId: &first.ToolCalls[0].Id,
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 2, requestCount)
}

func TestChatOpenAIChatCompletionsEndpointUsesChatCompletions(t *testing.T) {
	t.Parallel()
	testChatCompletions(t, storepb.AISetting_OPEN_AI, "gpt-5.5")
}

func TestChatGroqUsesChatCompletions(t *testing.T) {
	t.Parallel()
	testChatCompletions(t, storepb.AISetting_GROQ, "openai/gpt-oss-120b")
}

func testChatCompletions(t *testing.T, provider storepb.AISetting_Provider, model string) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		require.Equal(t, model, payload["model"])
		require.Contains(t, payload, "messages")
		require.NotContains(t, payload, "input")
		_, err := w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "hello"}}]
		}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	content := "Hello"
	resp, err := Chat(context.Background(), &storepb.AISetting{
		Provider: provider,
		Endpoint: server.URL + "/chat/completions",
		Model:    model,
		ApiKey:   "test-key",
	}, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{{
			Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
			Content: &content,
		}},
	})
	require.NoError(t, err)
	require.Equal(t, "hello", resp.GetContent())
}

func TestChatOpenAIResponsesFormatsAssistantHistoryAsOutputMessage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		input, ok := payload["input"].([]any)
		require.True(t, ok)
		require.Contains(t, input, map[string]any{
			"type":   "message",
			"role":   "assistant",
			"status": "completed",
			"content": []any{map[string]any{
				"type": "output_text",
				"text": "Previous answer",
			}},
		})
		_, err := w.Write([]byte(`{"output": []}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	userContent := "Follow up"
	assistantContent := "Previous answer"
	_, err := chatOpenAI(context.Background(), &storepb.AISetting{
		Endpoint: server.URL + "/responses",
		Model:    "deployment",
	}, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{
			{
				Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
				Content: &userContent,
			},
			{
				Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_ASSISTANT,
				Content: &assistantContent,
			},
		},
	})
	require.NoError(t, err)
}

func TestChatOpenAIResponsesSurfacesRefusalContent(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte(`{
			"output": [{
				"type": "message",
				"role": "assistant",
				"content": [{
					"type": "refusal",
					"refusal": "I can't help with that request."
				}]
			}]
		}`))
		require.NoError(t, err)
	}))
	defer server.Close()

	content := "Unsafe request"
	resp, err := chatOpenAI(context.Background(), &storepb.AISetting{
		Endpoint: server.URL + "/responses",
		Model:    "gpt-5.6-terra",
	}, &v1pb.AIChatRequest{
		Messages: []*v1pb.AIChatMessage{{
			Role:    v1pb.AIChatMessageRole_AI_CHAT_MESSAGE_ROLE_USER,
			Content: &content,
		}},
	})
	require.NoError(t, err)
	require.Equal(t, "I can't help with that request.", resp.GetContent())
}

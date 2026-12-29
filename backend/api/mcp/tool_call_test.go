package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
)

func TestCallAPIPassesTheNoteOn(t *testing.T) {
	for _, note := range []string{"", "this list may be incomplete"} {
		s := newTestServerWithMock(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if note != "" {
				w.Header().Set(auth.MCPProjectLimitNoteHeader, note)
			}
			fmt.Fprint(w, `{"projects":[{"name":"projects/billing"}]}`)
		}))
		index, err := embeddedOpenAPIIndex()
		require.NoError(t, err)
		s.openAPIIndex = index

		result, structured, err := s.handleCallAPI(context.Background(), nil, CallInput{OperationID: "ProjectService/SearchProjects"})
		require.NoError(t, err)
		output, ok := structured.(CallOutput)
		require.True(t, ok)
		require.Equal(t, note, output.Note)
		content, ok := result.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		text := content.Text
		if note == "" {
			require.NotContains(t, text, "Note")
			continue
		}
		require.Less(t, strings.Index(text, note), strings.Index(text, "projects/billing"), "the note comes before the list")
	}
}

// search_api shows field names in snake case, which JSON masks do not take.
func TestCallAPISendsMasksInTheCaseJSONNeeds(t *testing.T) {
	var sent map[string]any
	s := newTestServerWithMock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
		fmt.Fprint(w, `{}`)
	}))
	index, err := embeddedOpenAPIIndex()
	require.NoError(t, err)
	s.openAPIIndex = index
	_, _, err = s.handleCallAPI(context.Background(), nil, CallInput{OperationID: "IssueService/UpdateIssue", Body: map[string]any{"updateMask": "title,risk_level"}})
	require.NoError(t, err)
	require.Equal(t, "title,riskLevel", sent["updateMask"])
}

func TestFormatCallOutput(t *testing.T) {
	endpoint := &EndpointInfo{
		OperationID: "test.Operation",
		Service:     "TestService",
		Method:      "Test",
	}

	output := CallOutput{
		Status:   200,
		Response: map[string]any{"data": "test"},
	}

	result := formatCallOutput(output, endpoint)
	require.Contains(t, result, "test.Operation")
	require.Contains(t, result, "200 OK")
	require.Contains(t, result, "\"data\"")
}

func TestFormatCallOutputError(t *testing.T) {
	endpoint := &EndpointInfo{
		OperationID: "test.Operation",
		Service:     "TestService",
		Method:      "Test",
	}

	output := CallOutput{
		Status: 404,
		Error:  "not found",
	}

	result := formatCallOutput(output, endpoint)
	require.Contains(t, result, "Error")
	require.Contains(t, result, "404")
	require.Contains(t, result, "not found")
}

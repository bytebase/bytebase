package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
)

// These tests cover the outcomes of the "which database?" form, as listed in
// docs/design/mcp-form-outcomes.md.

// lookupServer serves /mcp over an internal API whose nth database lookup is
// answered by the nth of lookups, and the last one after that. It counts the
// requests that are not lookups: what a tool did with a database.
func lookupServer(t *testing.T, lookups ...http.HandlerFunc) (endpoint, token string, acted *atomic.Int32) {
	t.Helper()
	var looked atomic.Int32
	acted = &atomic.Int32{}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "SearchDatabases") || strings.Contains(r.URL.Path, "ListDatabases") {
			lookups[min(int(looked.Add(1)), len(lookups))-1](w, r)
			return
		}
		acted.Add(1)
		_ = json.NewEncoder(w).Encode(makeQueryResponse([]string{"id"}, []string{"int4"}, [][]any{{"1"}}, "0.001s"))
	})
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(newTestServerStore(), profile, revalidationSecret, api)
	require.NoError(t, err)
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	return ts.URL + mcpResourcePath, mintMCPToken(t, "test@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour), acted
}

func lookupFinds(databases ...map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"databases": databases})
	}
}

func TestDatabaseQuestionWithoutAPick(t *testing.T) {
	const matches = "\nMatches:\n- database \"instances/prod-pg/databases/employee_db\"\n- database \"instances/staging-pg/databases/employee_db\""
	for name, tc := range map[string]struct {
		answer *mcp.ElicitResult
		want   string
	}{
		"cancelled": {
			&mcp.ElicitResult{Action: "cancel"},
			"Nothing was done: the user was asked which database \"employee_db\" means, and cancelled. Ask them which one they mean; do not choose for them." + matches,
		},
		"declined": {
			&mcp.ElicitResult{Action: "decline"},
			"Nothing was done: the user was asked which database \"employee_db\" means, and declined. Ask them which one they mean; do not choose for them." + matches,
		},
		"accepted, naming no database": {
			&mcp.ElicitResult{Action: "accept"},
			"Nothing was done: the user was asked which database \"employee_db\" means, and gave no usable answer. Ask them which one they mean; do not choose for them." + matches,
		},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...))
			user := &asker{answer: tc.answer}
			res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle}))
			require.NoError(t, err)
			require.Equal(t, tc.want, resultText(t, res))
			require.False(t, res.IsError)
			require.Zero(t, acted.Load())
		})
	}
}

// The tool looks the name up again once the user has answered. An answer without
// a pick stands whatever that finds.
func TestDatabaseQuestionWithoutAPickAfterTheMatchesChanged(t *testing.T) {
	const notChosen = "Nothing was done: the user was asked which database \"employee_db\" means, and cancelled. Ask them which one they mean; do not choose for them."
	for name, tc := range map[string]struct {
		second http.HandlerFunc
		want   string
	}{
		"one match is left": {
			lookupFinds(ambiguousDatabases()[1]),
			notChosen + "\nMatches:\n- database \"instances/staging-pg/databases/employee_db\"",
		},
		"none is left": {lookupFinds(), notChosen},
		"the one left is kept out of MCP": {
			lookupKeepsOut("instances/prod-pg/databases/employee_db", auth.MCPProjectsLimitedByWorkspace),
			notChosen + "\nMatches:\n- another one, not accessible: it is in a project this workspace keeps out of MCP",
		},
		"the lookup fails": {
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
			notChosen,
		},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...), tc.second)
			user := &asker{answer: &mcp.ElicitResult{Action: "cancel"}}
			res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle}))
			require.NoError(t, err)
			require.Equal(t, tc.want, resultText(t, res))
			require.Zero(t, acted.Load())
		})
	}
}

func TestDatabasePickNoLongerMatches(t *testing.T) {
	const (
		prod        = "instances/prod-pg/databases/employee_db"
		ask         = "Ask them which one they mean; do not choose for them."
		askWhatToDo = "No other database matches. Ask them what to do."
	)
	staging := Candidate{Database: "instances/staging-pg/databases/employee_db", Instance: "staging-pg", Project: "hr", Engine: "POSTGRES"}
	for name, tc := range map[string]struct {
		second     http.HandlerFunc
		reason     string
		next       string
		candidates []Candidate
	}{
		"another match is left": {lookupFinds(ambiguousDatabases()[1]), "no longer matches", ask, []Candidate{staging}},
		"none is left":          {lookupFinds(), "no longer matches", askWhatToDo, []Candidate{}},
		"kept out of MCP, another match is left": {
			lookupKeepsOut(prod, auth.MCPProjectsLimitedByWorkspace, ambiguousDatabases()[1]), "is in a project this workspace keeps out of MCP", ask, []Candidate{staging},
		},
		"kept out of the connection, none is left": {
			lookupKeepsOut(prod, auth.MCPProjectsLimitedByGrant), "is in a project this connection was not approved for", askWhatToDo, []Candidate{},
		},
		"gone, another match is kept out of MCP": {
			lookupKeepsOut("instances/dev-pg/databases/employee_db", auth.MCPProjectsLimitedByWorkspace, ambiguousDatabases()[1]), "no longer matches",
			ask + " Another match is not accessible: it is in a project this workspace keeps out of MCP.", []Candidate{staging},
		},
		"gone, the only match is kept out of MCP": {
			lookupKeepsOut("instances/dev-pg/databases/employee_db", auth.MCPProjectsLimitedByWorkspace), "no longer matches",
			ask + " Another match is not accessible: it is in a project this workspace keeps out of MCP.", []Candidate{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...), tc.second)
			user := &asker{answer: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"database": prodLabel}}}
			res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle}))
			require.NoError(t, err)
			require.True(t, res.IsError)
			result := listing(t, res)
			require.Equal(t, "STALE_TARGET", result.Code)
			require.Equal(t, "The database the user chose for \"employee_db\" ("+prodLabel+") "+tc.reason+", so nothing was done. "+tc.next, result.Message)
			require.Equal(t, tc.candidates, result.Candidates)
			require.Zero(t, acted.Load())
		})
	}
}

func TestDatabasePickIsNotTakenForAnExcludedOneWithASimilarName(t *testing.T) {
	const instance = "instances/prod-pg"
	archived := makeDatabase(instance+"/databases/employee_db (old)", instance, "projects/hr", "POSTGRES", "ds-1")
	endpoint, token, _ := lookupServer(t, lookupFinds(archived, ambiguousDatabases()[1]),
		lookupKeepsOut(instance+"/databases/employee_db", auth.MCPProjectsLimitedByWorkspace, ambiguousDatabases()[1]))
	user := &asker{answer: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"database": instance + "/databases/employee_db (old) (prod-pg, POSTGRES)"}}}
	session := connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "query_database", Arguments: map[string]any{"database": "employee", "statement": "SELECT 1"}})
	require.NoError(t, err)
	require.Contains(t, listing(t, res).Message, "no longer matches")
}

// A lookup that fails after a pick is not a pick that no longer matches.
func TestDatabasePickWhenTheLookupFails(t *testing.T) {
	endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...),
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	user := &asker{answer: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"database": prodLabel}}}
	res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "list databases failed: HTTP 500")
	require.Zero(t, acted.Load())
}

// The SDK ends the call on these, so the tool never sees an answer.
func TestDatabaseQuestionEndedByTheSDK(t *testing.T) {
	for name, answer := range map[string]func() (*mcp.ElicitResult, error){
		"the client fails": func() (*mcp.ElicitResult, error) { return nil, errors.New("the form was closed") },
		"the answer does not fit the form": func() (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"database": "instances/other/databases/employee_db"}}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...))
			_, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{
				ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) { return answer() },
			}))
			require.Error(t, err)
			require.Zero(t, acted.Load())
		})
	}
}

type databaseListing struct {
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	Candidates []Candidate `json:"candidates"`
}

func listing(t *testing.T, res *mcp.CallToolResult) databaseListing {
	t.Helper()
	var result databaseListing
	require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &result))
	return result
}

func TestDatabaseQuestionWithoutAForm(t *testing.T) {
	endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...))
	res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, nil))
	require.NoError(t, err)
	require.True(t, res.IsError)
	result := listing(t, res)
	require.Equal(t, "AMBIGUOUS_TARGET", result.Code)
	require.Equal(t, `Multiple databases match "employee_db". If the user has not said which one, ask them; do not choose one for them. Then call again with its database.`, result.Message)
	require.Len(t, result.Candidates, 2)
	require.Zero(t, acted.Load())
}

// A plain name would fall back to employee_db_archive.
func TestListedDatabaseIsMatchedExactly(t *testing.T) {
	for name, instance := range map[string]string{"a workspace instance": "instances/staging-pg", "a project instance": "projects/hr/instances/staging-pg"} {
		t.Run(name, func(t *testing.T) {
			chosen := makeDatabase(instance+"/databases/employee_db", instance, "projects/hr", "POSTGRES", "ds-1")
			archive := makeDatabase(instance+"/databases/employee_db_archive", instance, "projects/hr", "POSTGRES", "ds-1")
			prod := ambiguousDatabases()[0]
			before, after := mockListDatabases([]map[string]any{prod, chosen, archive}), mockListDatabases([]map[string]any{prod, archive})
			endpoint, token, acted := lookupServer(t, before.ServeHTTP, before.ServeHTTP, after.ServeHTTP)
			session := connectLegacy(t, endpoint, token, nil)

			res, err := queryAmbiguous(t, session)
			require.NoError(t, err)
			listed := listing(t, res).Candidates[1].Database
			require.Equal(t, instance+"/databases/employee_db", listed)
			call := func(tool string, arguments map[string]any) *mcp.CallToolResult {
				arguments["database"] = listed
				res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
				require.NoError(t, err)
				return res
			}
			res = call("query_database", map[string]any{"statement": "SELECT 1"})
			require.False(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), listed)
			ran := acted.Load()

			for tool, arguments := range map[string]map[string]any{
				"query_database":          {"statement": "SELECT 1"},
				"get_schema":              {},
				"propose_database_change": {"sql": "CREATE TABLE note (id INT)", "title": "Add a note table"},
			} {
				res := call(tool, arguments)
				require.True(t, res.IsError, tool)
				require.Contains(t, resultText(t, res), "DATABASE_NOT_FOUND", tool)
				require.Contains(t, resultText(t, res), "tell the user, and do not use another database in its place", tool)
				require.NotContains(t, resultText(t, res), "check the database name", tool)
			}
			require.Equal(t, ran, acted.Load(), "nothing ran in another database")
		})
	}
}

func TestFullNameWithAnInstance(t *testing.T) {
	const parent = "projects/hr/instances/prod-pg"
	databases := []databaseEntry{{Name: parent + "/databases/employee_db"}}
	for instance, found := range map[string]bool{"": true, "prod-pg": true, parent: true, "staging-pg": false, "instances/prod-pg": false} {
		_, err := matchDatabases(databases, databases[0].Name, instance, "")
		require.Equal(t, found, err == nil, "instance %q", instance)
	}
}

func TestFullNameOfADatabaseKeptOutOfMCPIsRefused(t *testing.T) {
	const prod = "instances/prod-pg/databases/employee_db"
	endpoint, token, acted := lookupServer(t, lookupKeepsOut(prod, auth.MCPProjectsLimitedByWorkspace, ambiguousDatabases()[1]))
	res, err := connectLegacy(t, endpoint, token, nil).CallTool(t.Context(), &mcp.CallToolParams{Name: "query_database", Arguments: map[string]any{
		"database": prod, "statement": "SELECT 1",
	}})
	require.NoError(t, err)
	require.Contains(t, resultText(t, res), "PERMISSION_DENIED")
	require.Contains(t, resultText(t, res), "A workspace admin chooses the projects MCP may reach")
	require.Zero(t, acted.Load())
}

// A client on the 2026-07-28 protocol answers without the SDK checking the
// answer against the form.
func TestDatabaseQuestionAnsweredWithAnEmptyName(t *testing.T) {
	s, _, token := newAmbiguousServer(t, ambiguousDatabases())
	session := connectMRTR(t, mrtrEndpoint(t, s), token)
	first := callMRTR(t, session, nil, "")
	require.True(t, first.NeedsInput())
	second := callMRTR(t, session, mcp.InputResponseMap{
		databaseChoiceRequestID: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"database": ""}},
	}, first.RequestState)
	require.Contains(t, resultText(t, second), "and gave no usable answer. Ask them which one they mean")
}

// lookupKeepsOut finds databases, and says that a database of a project MCP may
// not reach matched too.
func lookupKeepsOut(name string, cause auth.MCPProjectLimitCause, databases ...map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(auth.MCPHiddenNameHeader, url.PathEscape(name))
		w.Header().Set(auth.MCPHiddenCauseHeader, strconv.Itoa(int(cause)))
		lookupFinds(databases...)(w, r)
	}
}

func TestDatabaseQuestionWithoutAFormWhenAMatchIsKeptOut(t *testing.T) {
	endpoint, token, _ := lookupServer(t, lookupKeepsOut("instances/prod-pg/databases/employee_db", auth.MCPProjectsLimitedByWorkspace, ambiguousDatabases()[1]))
	res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, nil))
	require.NoError(t, err)
	require.Contains(t, listing(t, res).Message, "Ask the user which one they mean. For one listed here, call again with its database.")
}

// The form then asks whether to use a listed database instead of the one kept
// out, so an answer without a pick agrees to none of them.
func TestDatabaseQuestionWithoutAPickWhenAMatchIsKeptOut(t *testing.T) {
	const notChosen = "Nothing was done: the user was asked which database \"employee_db\" means, and declined. Ask them which one they mean; do not choose for them." +
		"\nMatches:\n- database \"instances/staging-pg/databases/employee_db\""
	for name, tc := range map[string]struct {
		cause auth.MCPProjectLimitCause
		want  string
	}{
		"by the workspace": {auth.MCPProjectsLimitedByWorkspace,
			notChosen + "\n- another one, not accessible: it is in a project this workspace keeps out of MCP"},
		"by the connection": {auth.MCPProjectsLimitedByGrant,
			notChosen + "\n- another one, not accessible: it is in a project this connection was not approved for"},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupKeepsOut("instances/prod-pg/databases/employee_db", tc.cause, ambiguousDatabases()[1]))
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			res, err := queryAmbiguous(t, connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle}))
			require.NoError(t, err)
			require.Contains(t, user.lastParams(t).Message, "Use one of these instead?")
			require.Equal(t, tc.want, resultText(t, res))
			require.Zero(t, acted.Load())
		})
	}
}

func TestDatabaseQuestionCancelledInEveryTool(t *testing.T) {
	for tool, arguments := range map[string]map[string]any{
		"query_database":          {"statement": "SELECT 1"},
		"get_schema":              {},
		"propose_database_change": {"sql": "CREATE TABLE note (id INT)", "title": "Add a note table"},
	} {
		t.Run(tool, func(t *testing.T) {
			endpoint, token, acted := lookupServer(t, lookupFinds(ambiguousDatabases()...))
			user := &asker{answer: &mcp.ElicitResult{Action: "cancel"}}
			session := connectLegacy(t, endpoint, token, &mcp.ClientOptions{ElicitationHandler: user.handle})
			arguments["database"] = ambiguousShortName
			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
			require.NoError(t, err)
			require.Equal(t, int32(1), user.asked.Load())
			require.Contains(t, resultText(t, res), "the user was asked which database \"employee_db\" means, and cancelled")
			require.Zero(t, acted.Load(), "nothing is read or filed")
		})
	}
}

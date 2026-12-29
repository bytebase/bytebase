package mcp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
)

func TestResolve_ProjectPopulated(t *testing.T) {
	databases := []databaseEntry{
		{
			Name:    "instances/prod-pg/databases/employee_db",
			Project: "projects/hr-system",
			InstanceResource: instanceResource{
				Name:        "instances/prod-pg",
				Engine:      "POSTGRES",
				DataSources: []dataSource{{ID: "ds-admin-1", Type: "ADMIN"}},
			},
		},
	}

	resolved, err := matchDatabases(databases, "employee_db", "", "")
	require.NoError(t, err)
	require.False(t, resolved.ambiguous)
	require.Equal(t, "projects/hr-system", resolved.project)
	require.Equal(t, "instances/prod-pg/databases/employee_db", resolved.resourceName)
	require.Equal(t, "POSTGRES", resolved.engine)
}

func TestResolve_ProjectInAmbiguous(t *testing.T) {
	databases := []databaseEntry{
		{
			Name:    "instances/prod-pg/databases/app",
			Project: "projects/payments",
			InstanceResource: instanceResource{
				Name:        "instances/prod-pg",
				Engine:      "POSTGRES",
				DataSources: []dataSource{{ID: "ds-1", Type: "ADMIN"}},
			},
		},
		{
			Name:    "instances/staging-pg/databases/app",
			Project: "projects/staging",
			InstanceResource: instanceResource{
				Name:        "instances/staging-pg",
				Engine:      "POSTGRES",
				DataSources: []dataSource{{ID: "ds-2", Type: "ADMIN"}},
			},
		},
	}

	resolved, err := matchDatabases(databases, "app", "", "")
	require.NoError(t, err)
	require.True(t, resolved.ambiguous)
	require.Len(t, resolved.candidates, 2)
	require.Equal(t, "projects/payments", resolved.projects["instances/prod-pg/databases/app"])
	require.Equal(t, "projects/staging", resolved.projects["instances/staging-pg/databases/app"])
}

func TestResolve_ProjectInstanceDatabaseAndFilter(t *testing.T) {
	const (
		projectInstance = "projects/project-a/instances/instance-a"
		databaseName    = "projects/project-a/instances/instance-a/databases/app"
	)

	databases := []databaseEntry{{
		Name:    databaseName,
		Project: "projects/project-a",
		InstanceResource: instanceResource{
			Name:        projectInstance,
			Engine:      "POSTGRES",
			DataSources: []dataSource{{ID: "ds-admin-1", Type: "ADMIN"}},
		},
	}}

	resolved, err := matchDatabases(databases, "app", "", "")
	require.NoError(t, err)
	require.Equal(t, databaseName, resolved.resourceName)

	require.Equal(t,
		`name.contains("app") && instance == "projects/project-a/instances/instance-a"`,
		buildDatabaseFilter("app", projectInstance),
	)
}

// TestResolve_PolicyDenialPassesThrough: an unserved ceiling refuses the lookup,
// and the refusal names its own way out.
func TestResolve_PolicyDenialPassesThrough(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "DatabaseService/SearchDatabases") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "/bytebase.v1.DatabaseService/SearchDatabases is refused: this workspace's " +
					"stored MCP capability ceiling is not one this build serves",
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s := newTestServerWithMock(t, handler)

	_, err := s.resolveDatabase(testContext(), "employee_db", "", "")
	require.Error(t, err)
	var te *toolError
	require.ErrorAs(t, err, &te)
	require.Contains(t, te.Message, "MCP capability ceiling")
	require.Empty(t, te.Suggestion, "no grant fixes a stored ceiling this build does not serve")
}

// listingAPI answers SearchDatabases and ListDatabases the way the server
// answers a caller who holds bb.databases.get and bb.databases.list in the
// readable projects, as every built-in project role does. It fails any
// workspace-parent listing, which project roles cannot make.
type listingAPI struct {
	databases []map[string]any
	readable  []string

	mu       sync.Mutex
	requests []string
}

func (a *listingAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Parent string `json:"parent"`
		Filter string `json:"filter"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	search := strings.HasSuffix(r.URL.Path, "DatabaseService/SearchDatabases")
	a.mu.Lock()
	if search {
		a.requests = append(a.requests, "SearchDatabases")
	} else {
		a.requests = append(a.requests, body.Parent)
	}
	a.mu.Unlock()

	reply := func(status int, payload map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(payload)
	}
	inProjects := func(projects ...string) []map[string]any {
		var scoped []map[string]any
		for _, db := range a.databases {
			if slices.Contains(projects, db["project"].(string)) {
				scoped = append(scoped, db)
			}
		}
		return scoped
	}
	switch {
	case search:
		reply(http.StatusOK, map[string]any{"databases": applyMockFilter(inProjects(a.readable...), body.Filter)})
	case slices.Contains(a.readable, body.Parent):
		reply(http.StatusOK, map[string]any{"databases": applyMockFilter(inProjects(body.Parent), body.Filter)})
	case len(inProjects(body.Parent)) > 0:
		reply(http.StatusForbidden, map[string]any{"message": `user does not have permission "bb.databases.list" in "` + body.Parent + `"`})
	case strings.HasPrefix(body.Parent, "projects/"):
		reply(http.StatusNotFound, map[string]any{"message": `project "` + strings.TrimPrefix(body.Parent, "projects/") + `" not found`})
	default:
		reply(http.StatusInternalServerError, map[string]any{"message": "unexpected parent " + body.Parent})
	}
}

func (a *listingAPI) requested() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.requests)
}

func hrAndFinanceDatabases() []map[string]any {
	return []map[string]any{
		makeDatabase("instances/prod-pg/databases/employee_db", "instances/prod-pg", "projects/hr", "POSTGRES", "ds-1"),
		makeDatabase("instances/prod-pg/databases/payroll_db", "instances/prod-pg", "projects/finance", "POSTGRES", "ds-2"),
	}
}

func TestResolve_SearchesWhenNoProjectIsNamed(t *testing.T) {
	api := &listingAPI{databases: hrAndFinanceDatabases(), readable: []string{"projects/hr"}}
	s := newTestServerWithMock(t, api)

	resolved, err := s.resolveDatabase(testContext(), "employee_db", "", "")
	require.NoError(t, err)
	require.Equal(t, "instances/prod-pg/databases/employee_db", resolved.resourceName)
	require.Equal(t, "projects/hr", resolved.project)
	require.Equal(t, []string{"SearchDatabases"}, api.requested())
}

func TestResolve_ReadsEveryPage(t *testing.T) {
	var (
		mu     sync.Mutex
		tokens []string
	)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PageToken string `json:"pageToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		tokens = append(tokens, body.PageToken)
		requests := len(tokens)
		mu.Unlock()
		// A loop that resends the first page fails here instead of hanging.
		if requests > 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		databases := hrAndFinanceDatabases()
		page := map[string]any{"databases": databases[:1]}
		if body.PageToken == "" {
			page = map[string]any{"databases": databases[1:], "nextPageToken": "page-2"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	})
	s := newTestServerWithMock(t, handler)

	resolved, err := s.resolveDatabase(testContext(), "employee_db", "", "")
	require.NoError(t, err)
	require.Equal(t, "instances/prod-pg/databases/employee_db", resolved.resourceName)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"", "page-2"}, tokens)
}

func TestResolve_UnreadableProjectIsNotFound(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readable []string
		instance string
	}{
		{name: "project role", readable: []string{"projects/hr"}},
		{name: "no project role"},
		{name: "instance filter", readable: []string{"projects/hr"}, instance: "prod-pg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServerWithMock(t, &listingAPI{databases: hrAndFinanceDatabases(), readable: tc.readable})

			_, err := s.resolveDatabase(testContext(), "payroll_db", tc.instance, "")
			var te *toolError
			require.ErrorAs(t, err, &te)
			require.Equal(t, "DATABASE_NOT_FOUND", te.Code)
			require.Contains(t, te.Suggestion, "projects where you lack bb.databases.get")
		})
	}
}

// The project limit leaves databases out of the list and names them in a
// header. A name is matched against those too, so an allowed database never
// answers for an excluded one.
func TestResolve_NameMatchesAnExcludedDatabase(t *testing.T) {
	const (
		prod    = "instances/prod/databases/customer_db"
		staging = "instances/staging/databases/customer_db"
		archive = "instances/prod/databases/customer_db_archive"
		chinese = "instances/prod/databases/客户 库"
	)
	for _, tc := range []struct {
		name, database  string
		allowed, hidden []string
		want            string
		candidates      []string
		refused         bool
	}{
		{name: "the exact name is excluded, a longer one is allowed", database: "customer_db", allowed: []string{archive}, hidden: []string{prod}, refused: true},
		{name: "only an excluded database matches", database: "customer_db", hidden: []string{prod}, refused: true},
		{name: "part of an excluded name", database: "customer", hidden: []string{prod}, refused: true},
		{name: "a name that is not ASCII", database: "客户 库", hidden: []string{chinese}, refused: true},
		{name: "the same name on two instances", database: "customer_db", allowed: []string{staging}, hidden: []string{prod}, candidates: []string{staging}},
		{name: "part of two names", database: "customer", allowed: []string{archive}, hidden: []string{prod}, candidates: []string{archive}},
		{name: "the exact name is allowed, a longer one is excluded", database: "customer_db", allowed: []string{prod}, hidden: []string{archive}, want: prod},
		{name: "part of a name and nothing excluded", database: "archive", allowed: []string{archive}, want: archive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServerWithMock(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				var databases []map[string]any
				for _, name := range tc.allowed {
					instance, _, _ := strings.Cut(name, "/databases/")
					databases = append(databases, makeDatabase(name, instance, "projects/billing", "POSTGRES", "ds-1"))
				}
				for _, name := range tc.hidden {
					w.Header().Add(auth.MCPHiddenNameHeader, url.PathEscape(name))
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"databases": databases})
			}))

			resolved, err := s.resolveDatabase(testContext(), tc.database, "", "")
			if tc.refused {
				var te *toolError
				require.ErrorAs(t, err, &te)
				require.Equal(t, "PERMISSION_DENIED", te.Code)
				require.Contains(t, te.Message, "keeps out of MCP")
				require.Contains(t, te.Suggestion, auth.MCPCeilingLocation)
				return
			}
			require.NoError(t, err)
			if tc.want != "" {
				require.False(t, resolved.ambiguous)
				require.Equal(t, tc.want, resolved.resourceName)
				return
			}
			require.True(t, resolved.ambiguous)
			require.True(t, resolved.excludedMatch)
			var got []string
			for _, candidate := range resolved.candidates {
				got = append(got, candidate.Database)
			}
			require.Equal(t, tc.candidates, got)
			listed := listing(t, formatAmbiguousResult(tc.database, resolved))
			require.Contains(t, listed.Message, "keeps out of MCP")
			require.Equal(t, resolved.candidates, listed.Candidates)
			// The message repeats the name the call gave, which may be the same one.
			rest := strings.TrimPrefix(listed.Message, strconv.Quote(tc.database))
			for _, name := range tc.hidden {
				require.NotContains(t, rest, extractDatabaseName(name))
			}
		})
	}
}

// The tool names what keeps a match out, and sends the user to who can change it.
func TestResolve_ExcludedMatchNamesItsCause(t *testing.T) {
	const prod, staging = "instances/prod/databases/customer_db", "instances/staging/databases/customer_db"
	resolve := func(cause auth.MCPProjectLimitCause, databases ...map[string]any) (*resolvedDatabase, error) {
		s := newTestServerWithMock(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Add(auth.MCPHiddenNameHeader, url.PathEscape(prod))
			w.Header().Set(auth.MCPHiddenCauseHeader, strconv.Itoa(int(cause)))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"databases": databases})
		}))
		return s.resolveDatabase(testContext(), "customer_db", "", "")
	}
	for _, tc := range []struct {
		cause           auth.MCPProjectLimitCause
		keptOut         string
		admin, connects bool
	}{
		{auth.MCPProjectsLimitedByWorkspace, "in a project this workspace keeps out of MCP", true, false},
		{auth.MCPProjectsLimitedByGrant, "in a project this connection was not approved for", false, true},
		{auth.MCPProjectsLimitedByEither, "in a project this workspace or this connection leaves out", true, true},
	} {
		t.Run(tc.keptOut, func(t *testing.T) {
			_, err := resolve(tc.cause)
			var te *toolError
			require.ErrorAs(t, err, &te)
			require.Contains(t, te.Message, tc.keptOut)
			require.Equal(t, tc.connects, strings.Contains(te.Suggestion, "connect again"), te.Suggestion)
			require.Equal(t, tc.admin, strings.Contains(te.Suggestion, auth.MCPCeilingLocation), te.Suggestion)

			resolved, err := resolve(tc.cause, makeDatabase(staging, "instances/staging", "projects/billing", "POSTGRES", "ds-1"))
			require.NoError(t, err)
			text := formatAmbiguousResult("customer_db", resolved).Content[0].(*mcp.TextContent).Text
			require.Contains(t, text, tc.keptOut)
			require.Equal(t, tc.connects, strings.Contains(text, "connect again"), text)
		})
	}
}

func TestResolve_NamedProjectIsListedDirectly(t *testing.T) {
	for _, tc := range []struct {
		name     string
		project  string
		database string
		// wantError is the whole tool error; wantText is the plain-text error
		// for any other failure.
		wantError *toolError
		wantText  string
	}{
		{name: "readable", project: "hr", database: "employee_db"},
		{name: "refused", project: "finance", database: "payroll_db", wantError: &toolError{
			Code:    "PERMISSION_DENIED",
			Message: `user does not have permission "bb.databases.list" in "projects/finance"`,
		}},
		{name: "no match", project: "hr", database: "payroll_db", wantError: &toolError{
			Code:       "DATABASE_NOT_FOUND",
			Message:    `no database matching "payroll_db"`,
			Suggestion: "try without instance/project filters, or use search_api to list available databases",
		}},
		{name: "missing", project: "gone", database: "employee_db", wantText: `list databases failed: HTTP 404: project "gone" not found`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &listingAPI{databases: hrAndFinanceDatabases(), readable: []string{"projects/hr"}}
			s := newTestServerWithMock(t, api)

			resolved, err := s.resolveDatabase(testContext(), tc.database, "", tc.project)
			require.Equal(t, []string{"projects/" + tc.project}, api.requested())
			var te *toolError
			switch {
			case tc.wantError != nil:
				require.ErrorAs(t, err, &te)
				require.Equal(t, *tc.wantError, *te)
			case tc.wantText != "":
				require.False(t, errors.As(err, &te), "a missing project is not reported as a tool error code")
				require.EqualError(t, err, tc.wantText)
			default:
				require.NoError(t, err)
				require.Equal(t, "projects/hr", resolved.project)
			}
		})
	}
}

// TestTranslateMetadataError_PassesTheRefusalThrough is the same contract on
// the get_schema door.
func TestTranslateMetadataError_PassesTheRefusalThrough(t *testing.T) {
	body, err := json.Marshal(map[string]any{
		"message": "/bytebase.v1.DatabaseService/GetDatabaseMetadata is not available to MCP sessions",
	})
	require.NoError(t, err)

	got := translateMetadataError(&apiResponse{Status: http.StatusForbidden, Body: body})
	var te *toolError
	require.ErrorAs(t, got, &te)
	require.Contains(t, te.Message, "MCP sessions")
	require.Empty(t, te.Suggestion)

	plain, err := json.Marshal(map[string]any{"message": `user does not have permission "bb.databases.getSchema"`})
	require.NoError(t, err)
	got = translateMetadataError(&apiResponse{Status: http.StatusForbidden, Body: plain})
	require.ErrorAs(t, got, &te)
	require.Equal(t, toolError{Code: "PERMISSION_DENIED", Message: `user does not have permission "bb.databases.getSchema"`}, *te,
		"an ACL denial names its permission, and nothing is added")
}

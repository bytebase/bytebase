package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// accessGrantMock is the internal API behind request_access_grant: the
// database read, and the request, recorded as sent.
type accessGrantMock struct {
	mu sync.Mutex
	// project is the project GetDatabase reports.
	project string
	// readStatus and readRefusal, when set, are how GetDatabase is refused.
	readStatus int
	// active reports the grant as in force, as when no one has to approve it.
	active      bool
	readRefusal map[string]any
	// refusalStatus and refusal, when set, are how the request is refused.
	refusalStatus int
	refusal       map[string]any
	// unapprovable and unapprovableErr are what the approval-flow check
	// reports for the filed request.
	unapprovable    *review.UnapprovableStep
	unapprovableErr error
	reads           []string
	requests        []map[string]any
	checks          []string
}

func (m *accessGrantMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	m.mu.Lock()
	defer m.mu.Unlock()
	switch r.URL.Path {
	case v1connect.DatabaseServiceGetDatabaseProcedure:
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.reads = append(m.reads, body.Name)
		if m.readRefusal != nil {
			w.WriteHeader(m.readStatus)
			reply(m.readRefusal)
			return
		}
		reply(map[string]any{"name": body.Name, "project": m.project})
	case v1connect.AccessGrantServiceCreateAccessGrantProcedure:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.requests = append(m.requests, body)
		if m.refusal != nil {
			w.WriteHeader(m.refusalStatus)
			reply(m.refusal)
			return
		}
		status := "PENDING"
		if m.active {
			status = "ACTIVE"
		}
		reply(map[string]any{"name": "projects/hr/accessGrants/g1", "status": status, "issue": "projects/hr/issues/7"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *accessGrantMock) findUnapprovableStep(_ context.Context, workspace, issue string) (*review.UnapprovableStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checks = append(m.checks, workspace+" "+issue)
	return m.unapprovable, m.unapprovableErr
}

func (m *accessGrantMock) checked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.checks...)
}

func (m *accessGrantMock) calls() (reads []string, requests []map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.reads...), append([]map[string]any(nil), m.requests...)
}

func connectToAccessGrantServer(t *testing.T, mock *accessGrantMock) *mcp.ClientSession {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(newTestServerStore(), profile, revalidationSecret, mock)
	require.NoError(t, err)
	s.findUnapprovableStep = mock.findUnapprovableStep
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	return connectLegacy(t, ts.URL+mcpResourcePath, token, nil)
}

func callRequestAccessGrant(t *testing.T, session *mcp.ClientSession, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "request_access_grant", Arguments: arguments})
	require.NoError(t, err)
	return res
}

func TestRequestAccessGrantFilesTheRequest(t *testing.T) {
	mock := &accessGrantMock{project: "projects/hr"}
	session := connectToAccessGrantServer(t, mock)

	res := callRequestAccessGrant(t, session, map[string]any{
		"database":      "projects/hr/instances/prod/databases/hr",
		"statement":     "SELECT first_name, last_name FROM employee",
		"schema":        "public",
		"container":     "employees",
		"unmask":        true,
		"export":        true,
		"reason":        "Compensation review",
		"durationHours": 4,
	})
	require.False(t, res.IsError, resultText(t, res))

	reads, requests := mock.calls()
	require.Equal(t, []string{"projects/hr/instances/prod/databases/hr"}, reads)
	require.Len(t, requests, 1)
	require.Equal(t, map[string]any{
		"parent": "projects/hr",
		"accessGrant": map[string]any{
			"targets":   []any{"projects/hr/instances/prod/databases/hr"},
			"query":     "SELECT first_name, last_name FROM employee",
			"schema":    "public",
			"container": "employees",
			"unmask":    true,
			"export":    true,
			"reason":    "Compensation review",
			"ttl":       "14400s",
		},
	}, requests[0], "the request names the database as given, sends no creator, and asks for a duration that starts at approval")

	require.Equal(t, "Requested projects/hr/accessGrants/g1: run the statement on projects/hr/instances/prod/databases/hr, unmasked, with export for 4 hours from approval. "+
		"A person approves it in Bytebase before it takes effect.\n"+
		"Issue: https://bb.example.com/projects/hr/issues/7\n"+
		`Once it is approved, pass the statement unchanged, with the same schema and container, to call_api(operationId="SQLService/Export") to export the results, or to query_database to read up to 1000 rows.`, resultText(t, res))
	require.Equal(t, map[string]any{
		"message": resultText(t, res), "accessGrant": "projects/hr/accessGrants/g1", "issue": "projects/hr/issues/7",
		"durationHours": json.Number("4"), "link": "https://bb.example.com/projects/hr/issues/7",
	}, res.StructuredContent)
	require.Equal(t, []string{"ws-test projects/hr/issues/7"}, mock.checked(), "the filed issue's approval flow is checked in the session's workspace")
}

func TestRequestAccessGrantNamesOnlyWhatThePolicyAllows(t *testing.T) {
	for name, tt := range map[string]struct {
		off          auth.MCPRow
		unapprovable *review.UnapprovableStep
		names        string
		instead      string
	}{
		"exporting": {
			off: storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS, names: "SQLService/Export", instead: "the user can export in the SQL Editor",
		},
		"masking exemptions": {
			off: storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, names: "grant_masking_exemption", instead: "a project owner can grant a masking exemption in the Bytebase console",
			unapprovable: &review.UnapprovableStep{Position: 1, Role: "roles/projectOwner"},
		},
		"reading masking exemptions": {
			off: storepb.MCPSetting_Customized_READ_POLICIES, names: "grant_masking_exemption", instead: "a project owner can grant a masking exemption in the Bytebase console",
			unapprovable: &review.UnapprovableStep{Position: 1, Role: "roles/projectOwner"},
		},
	} {
		for _, off := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/off %t", name, off), func(t *testing.T) {
				mock := &accessGrantMock{project: "projects/hr", unapprovable: tt.unapprovable}
				stores := newCustomizedStore()
				if off {
					stores = newCustomizedStore(tt.off)
				}
				s, _, session := connectToGatedServer(t, mock, stores, nil)
				s.findUnapprovableStep = mock.findUnapprovableStep

				res := callRequestAccessGrant(t, session, map[string]any{
					"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1",
					"unmask": true, "export": true, "reason": "Review", "durationHours": 4,
				})
				text := resultText(t, res)
				require.False(t, res.IsError, text)
				require.Equal(t, !off, strings.Contains(text, tt.names), text)
				require.Equal(t, off, strings.Contains(text, tt.instead), text)
			})
		}
	}
}

// TestRequestAccessGrantNamesNoCallThatRunsAQuery covers both kinds of grant,
// since SQLService/Export needs the row for running queries too.
func TestRequestAccessGrantNamesNoCallThatRunsAQuery(t *testing.T) {
	for _, export := range []bool{true, false} {
		for _, active := range []bool{true, false} {
			t.Run(fmt.Sprintf("export %t/active %t", export, active), func(t *testing.T) {
				mock := &accessGrantMock{project: "projects/hr", active: active}
				s, _, session := connectToGatedServer(t, mock, newCustomizedStore(storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES), nil)
				s.findUnapprovableStep = mock.findUnapprovableStep

				res := callRequestAccessGrant(t, session, map[string]any{
					"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1",
					"export": export, "reason": "Review", "durationHours": 4,
				})
				text := resultText(t, res)
				require.False(t, res.IsError, text)
				require.NotContains(t, text, "query_database")
				require.NotContains(t, text, "SQLService/Export")
				require.Contains(t, text, "the user runs the statement in the SQL Editor")
			})
		}
	}
}

func TestRequestAccessGrantSaysWhenNoOneCanApprove(t *testing.T) {
	for name, tt := range map[string]struct {
		step   *review.UnapprovableStep
		unmask bool
		want   string
	}{
		"only the requester holds the role": {
			step:   &review.UnapprovableStep{Position: 1, Role: "roles/projectOwner", CreatorHoldsRole: true},
			unmask: true,
			want: "Requested projects/hr/accessGrants/g1: run the statement on projects/hr/instances/prod/databases/hr, unmasked for 4 hours from approval. " +
				"No other person can approve it: step 1 of its approval flow needs roles/projectOwner, which no other active workspace member holds, and this project does not allow self-approval.\n" +
				"Issue: https://bb.example.com/projects/hr/issues/7\n" +
				"An approver can be added only in the Bytebase console, by granting someone the role it needs. " +
				"If the statement already runs for you with the values masked, a project owner can grant a masking exemption with grant_masking_exemption to read them without this request.",
		},
		"no person holds the role": {
			step: &review.UnapprovableStep{Position: 2, Role: "roles/workspaceDBA"},
			want: "Requested projects/hr/accessGrants/g1: run the statement on projects/hr/instances/prod/databases/hr for 4 hours from approval. " +
				"No person can approve it: step 2 of its approval flow needs roles/workspaceDBA, which no active workspace member holds.\n" +
				"Issue: https://bb.example.com/projects/hr/issues/7\n" +
				"An approver can be added only in the Bytebase console, by granting someone the role it needs.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &accessGrantMock{project: "projects/hr", unapprovable: tt.step}
			session := connectToAccessGrantServer(t, mock)

			res := callRequestAccessGrant(t, session, map[string]any{
				"database":      "projects/hr/instances/prod/databases/hr",
				"statement":     "SELECT 1",
				"unmask":        tt.unmask,
				"reason":        "a look",
				"durationHours": 4,
			})
			require.False(t, res.IsError, resultText(t, res))
			require.Equal(t, tt.want, resultText(t, res))
			output, ok := res.StructuredContent.(map[string]any)
			require.True(t, ok)
			require.Equal(t, tt.want, output["message"])
		})
	}
}

func TestRequestAccessGrantNamesNoApproverItMayNotRead(t *testing.T) {
	for _, creatorHoldsRole := range []bool{true, false} {
		mock := &accessGrantMock{project: "projects/hr"}
		s, _, session := connectToGatedServer(t, mock, newCustomizedStore(storepb.MCPSetting_Customized_READ_CHANGES), nil)
		s.findUnapprovableStep = func(context.Context, string, string) (*review.UnapprovableStep, error) {
			return &review.UnapprovableStep{Position: 2, Role: "roles/payrollOwner", CreatorHoldsRole: creatorHoldsRole}, nil
		}
		text := resultText(t, callRequestAccessGrant(t, session, map[string]any{
			"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1", "reason": "a look", "durationHours": 4,
		}))
		require.Contains(t, text, "person can approve it")
		require.NotContains(t, text, "payrollOwner")
		require.NotContains(t, text, "step 2")
	}
}

// TestToolsReadTheStoreOnlyForThese lists what the tools read past the server's
// gate, which holds no row there. A new one needs a reason, or a row of its own.
func TestToolsReadTheStoreOnlyForThese(t *testing.T) {
	want := []string{
		// The session, the policy and the audit log.
		"GetWorkspaceID", "GetMCPSettings", "DeleteOAuth2RefreshTokensByUserAndClient", "WebSessionActive", "CreateAuditLog",
		// The console's address.
		"GetWorkspaceProfileSetting",
		// Warnings: whether access is given at once, and what data a role changes.
		"GetWorkspaceApprovalSetting", "DataChangeWarning",
		// describeUnapprovableStep holds what it names to the row that reads issues.
		"FindUnapprovableStep",
	}
	// serverStore is all of the store that a tool sees, and NewServer the only
	// place that hands one more.
	got := map[string]bool{}
	seen := reflect.TypeFor[serverStore]()
	for i := range seen.NumMethod() {
		got[seen.Method(i).Name] = true
	}
	file, err := parser.ParseFile(token.NewFileSet(), "server.go", nil, 0)
	require.NoError(t, err)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "NewServer" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if called, ok := call.Fun.(*ast.SelectorExpr); ok {
				receiver := types.ExprString(called.X)
				passed := slices.ContainsFunc(call.Args, func(argument ast.Expr) bool { return types.ExprString(argument) == "stores" })
				if receiver == "stores" || receiver == "roles" || passed && receiver != "iam" {
					got[called.Sel.Name] = true
				}
			}
			return true
		})
	}
	require.ElementsMatch(t, want, slices.Collect(maps.Keys(got)))

	// No check stands between the store and what a tool says, so each function that
	// reads it is here with where its answer goes.
	readers := map[string]string{
		"refuseByCeiling":          "the policy, for a connection",
		"refuseConnection":         "the audit log",
		"recordRefusedDecision":    "the audit log",
		"authMiddleware":           "the session",
		"expectedMCPAudience":      "the server's address",
		"buildResourceMetadataURL": "the server's address",
		"changeResult":             "the console's address",
		"gitopsWorkflow":           "the server's address",
		"handleReauthorize":        "the user's own connection",
		"checkBeforeAsking":        "the license",
		"refuseWrite":              "the policy",
		"checkCall":                "the policy",
		"rowAllowed":               "the policy",
		"whyRowOff":                "the policy",
		"nextStep":                 "the policy",
		"checkWriteProjects":       "the policy",
		"consoleLink":              "the console's address",
		"unapprovableStep":         "the result of a request that is filed",
		"describeJustInTimeChange": "the form, after the policy admits the change",
		"readConfirmationView":     "the form, after the policy admits the decision",
	}
	direct := regexp.MustCompile(`^s\.(store|store\.\w+|findUnapprovableStep|accessGrantedAtOnce|roleDataChanges|checkFeature|checkProjectLimit)$`)
	found := map[string]bool{}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name == "NewServer" {
				continue
			}
			ast.Inspect(fn, func(node ast.Node) bool {
				if read, ok := node.(*ast.SelectorExpr); ok && direct.MatchString(types.ExprString(read)) {
					found[fn.Name.Name] = true
				}
				return true
			})
		}
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(readers)), slices.Collect(maps.Keys(found)))
}

func TestRequestAccessGrantSaysWhenItAppliesAtOnce(t *testing.T) {
	session := connectToAccessGrantServer(t, &accessGrantMock{project: "projects/hr", active: true})
	res := callRequestAccessGrant(t, session, map[string]any{
		"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1", "reason": "a look", "durationHours": 4,
	})
	require.False(t, res.IsError, resultText(t, res))
	output, ok := res.StructuredContent.(map[string]any)
	require.True(t, ok)
	require.Equal(t, resultText(t, res), output["message"])
	require.Contains(t, output["message"], "It applies now, since no approval rule sends it to a person.")
}

func TestRequestAccessGrantKeepsItsResultWhenTheApprovalCheckFails(t *testing.T) {
	mock := &accessGrantMock{project: "projects/hr", unapprovableErr: errors.New("connection refused")}
	session := connectToAccessGrantServer(t, mock)

	res := callRequestAccessGrant(t, session, map[string]any{
		"database":      "projects/hr/instances/prod/databases/hr",
		"statement":     "SELECT 1",
		"reason":        "a look",
		"durationHours": 4,
	})
	require.False(t, res.IsError, "the request is filed, so a failed check must not read as a failed request: %s", resultText(t, res))
	require.Contains(t, resultText(t, res), "A person approves it in Bytebase before it takes effect.")
	_, requests := mock.calls()
	require.Len(t, requests, 1)
}

func TestRequestAccessGrantFilesInTheDatabaseProject(t *testing.T) {
	mock := &accessGrantMock{project: "projects/finance"}
	session := connectToAccessGrantServer(t, mock)

	res := callRequestAccessGrant(t, session, map[string]any{
		"database":      "instances/prod/databases/ledger",
		"statement":     "SELECT 1",
		"unmask":        true,
		"reason":        "Quarter close",
		"durationHours": 1,
	})
	require.False(t, res.IsError, resultText(t, res))

	_, requests := mock.calls()
	require.Len(t, requests, 1)
	require.Equal(t, "projects/finance", requests[0]["parent"], "a workspace instance's database name carries no project")
	require.Equal(t, "3600s", requests[0]["accessGrant"].(map[string]any)["ttl"])
	require.Contains(t, resultText(t, res), "run the statement on instances/prod/databases/ledger, unmasked for 1 hour from approval")
	require.Contains(t, resultText(t, res), "Once it is approved, rerun the statement unchanged with query_database, with the same schema and container.")
}

func TestRequestAccessGrantRefusesADurationBeforeAnyCall(t *testing.T) {
	for name, tt := range map[string]struct {
		durationHours int64
		want          string
	}{
		"no duration":         {0, "invalid durationHours 0"},
		"a negative duration": {-2, "invalid durationHours -2"},
		"a duration past the input schema's maximum": {math.MaxInt32 + 1, "validating /properties/durationHours: maximum"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &accessGrantMock{project: "projects/hr"}
			session := connectToAccessGrantServer(t, mock)

			res := callRequestAccessGrant(t, session, map[string]any{
				"database":      "projects/hr/instances/prod/databases/hr",
				"statement":     "SELECT 1",
				"reason":        "a look",
				"durationHours": tt.durationHours,
			})
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), tt.want)
			reads, requests := mock.calls()
			require.Empty(t, reads)
			require.Empty(t, requests)
		})
	}
}

func TestRequestAccessGrantFilesNothingWhenTheDatabaseReadFails(t *testing.T) {
	// GetDatabase's own answer to a name that is not a full database name.
	malformed := `failed to parse "hr_test": invalid request "hr_test"`
	mock := &accessGrantMock{
		readStatus:  http.StatusBadRequest,
		readRefusal: map[string]any{"code": "invalid_argument", "message": malformed},
	}
	session := connectToAccessGrantServer(t, mock)

	res := callRequestAccessGrant(t, session, map[string]any{
		"database":      "hr_test",
		"statement":     "SELECT 1",
		"reason":        "a look",
		"durationHours": 4,
	})
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), malformed)
	reads, requests := mock.calls()
	require.Equal(t, []string{"hr_test"}, reads)
	require.Empty(t, requests)
}

func TestRequestAccessGrantPassesPermissionDenialsThrough(t *testing.T) {
	for name, message := range map[string]string{
		"a missing permission": `permission denied for method "/bytebase.v1.AccessGrantService/CreateAccessGrant", user does not have permission "bb.accessGrants.create", extra map[]`,
		"a plan feature":       "feature FEATURE_JIT is a ENTERPRISE feature, please upgrade to access it",
	} {
		t.Run(name, func(t *testing.T) {
			mock := &accessGrantMock{
				project:       "projects/hr",
				refusalStatus: http.StatusForbidden,
				refusal:       map[string]any{"code": "permission_denied", "message": message},
			}
			session := connectToAccessGrantServer(t, mock)

			res := callRequestAccessGrant(t, session, map[string]any{
				"database":      "projects/hr/instances/prod/databases/hr",
				"statement":     "SELECT 1",
				"reason":        "a look",
				"durationHours": 4,
			})
			require.True(t, res.IsError)
			var denial toolError
			require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &denial))
			require.Equal(t, toolError{Code: "PERMISSION_DENIED", Message: "no access was requested: HTTP 403: " + message}, denial, "it puts no cause of its own on the refusal")
		})
	}
}

func TestRequestAccessGrantReportsTheAPIRefusal(t *testing.T) {
	jitOff := `just-in-time access is off for project "hr", so an access grant there would not apply; ` +
		`a project owner can turn on "Allow access grants" in the project settings`
	mock := &accessGrantMock{
		project:       "projects/hr",
		refusalStatus: http.StatusBadRequest,
		refusal:       map[string]any{"code": "failed_precondition", "message": jitOff},
	}
	session := connectToAccessGrantServer(t, mock)

	res := callRequestAccessGrant(t, session, map[string]any{
		"database":      "projects/hr/instances/prod/databases/hr",
		"statement":     "SELECT 1",
		"reason":        "a look",
		"durationHours": 4,
	})
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), jitOff)
}

func TestOnlyTheGrantingToolsRequireUserInteraction(t *testing.T) {
	session := connectToAccessGrantServer(t, &accessGrantMock{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	listed, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	require.NoError(t, err)

	var names, flagged []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		if required, ok := tool.Meta["anthropic/requiresUserInteraction"].(bool); ok && required {
			flagged = append(flagged, tool.Name)
		}
	}
	slices.Sort(names)
	require.Equal(t, []string{
		"administer_workspace", "call_api", "decide_issue", "get_gitops_workflow", "get_schema", "grant_masking_exemption",
		"propose_database_change", "query_database", "reauthorize", "request_access_grant", "revoke_masking_exemption", "search_api",
		"set_just_in_time_access",
	}, names)
	require.ElementsMatch(t, []string{"request_access_grant", "grant_masking_exemption"}, flagged)
}

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

const exemptionPolicyName = "projects/hr/policies/masking_exemption"

type policyMock struct {
	mu               sync.Mutex
	exemptions       []map[string]any
	databaseProject  string
	policyReadStatus int
	refusal          string
	updates          []decisionCall
	serverCheck
}

func (m *policyMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	notFound := func() {
		w.WriteHeader(http.StatusNotFound)
		reply(map[string]any{"code": "not_found", "message": "not found"})
	}
	var request map[string]any
	_ = json.NewDecoder(r.Body).Decode(&request)
	m.mu.Lock()
	defer m.mu.Unlock()
	switch r.URL.Path {
	case v1connect.ProjectServiceGetProjectProcedure:
		if request["name"] != "projects/hr" {
			notFound()
			return
		}
		reply(map[string]any{"name": "projects/hr"})
	case v1connect.OrgPolicyServiceGetPolicyProcedure:
		if m.policyReadStatus != 0 {
			w.WriteHeader(m.policyReadStatus)
			reply(map[string]any{"code": "internal", "message": "the read failed"})
			return
		}
		if request["name"] != exemptionPolicyName || m.exemptions == nil {
			notFound()
			return
		}
		reply(map[string]any{"name": exemptionPolicyName, "type": "MASKING_EXEMPTION",
			"maskingExemptionPolicy": map[string]any{"exemptions": m.exemptions}})
	case v1connect.DatabaseServiceGetDatabaseProcedure:
		project := m.databaseProject
		if name, ok := request["name"].(string); ok {
			if owner, _, _, err := common.GetDatabaseResourceName(name); err == nil && owner != nil {
				project = common.FormatProject(*owner)
			}
		}
		reply(map[string]any{"name": request["name"], "project": project})
	case v1connect.OrgPolicyServiceUpdatePolicyProcedure:
		call := decisionCall{path: r.URL.Path, body: request}
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(r.Context()); ok {
			call.confirmed = &confirmed
		}
		if m.answer(w, r, request) {
			return
		}
		m.updates = append(m.updates, call)
		if m.refusal != "" {
			w.WriteHeader(http.StatusForbidden)
			reply(map[string]any{"code": "permission_denied", "message": m.refusal})
			return
		}
		reply(map[string]any{"name": exemptionPolicyName})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *policyMock) calls() []decisionCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.updates)
}

func (m *policyMock) reset(databaseProject string, exemptions []map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.databaseProject = databaseProject
	m.exemptions = exemptions
	m.policyReadStatus = 0
	m.refusal = ""
	m.updates = nil
}

func newPolicyServer(t *testing.T, mock *policyMock) *Server {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(newTestServerStore(), profile, revalidationSecret, mock)
	require.NoError(t, err)
	return s
}

func connectToPolicyServer(t *testing.T, mock *policyMock, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	e := echo.New()
	newPolicyServer(t, mock).RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	return connectLegacy(t, ts.URL+mcpResourcePath, token, opts)
}

func callExemptionTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	require.NoError(t, err)
	return res
}

func writtenExemptions(t *testing.T, call decisionCall) []any {
	t.Helper()
	policy, ok := call.body["policy"].(map[string]any)
	require.True(t, ok)
	payload, ok := policy["maskingExemptionPolicy"].(map[string]any)
	require.True(t, ok)
	exemptions, ok := payload["exemptions"].([]any)
	require.True(t, ok)
	return exemptions
}

func salaryGrant() map[string]any {
	return map[string]any{
		"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/prod/databases/hr",
		"schema": "public", "table": "employee", "columns": []string{"salary"},
		"expireTime": "2026-10-27T00:00:00Z", "reason": "payroll audit",
	}
}

// unwrapMessage joins each continued line back to the line it continues.
func unwrapMessage(message string) string {
	return strings.ReplaceAll(message, "\n"+continuedLine, "")
}

func TestGrantMaskingExemptionCoreFlows(t *testing.T) {
	mock := &policyMock{databaseProject: "projects/hr"}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	t.Run("creates first exemption with console condition format", func(t *testing.T) {
		mock.reset("projects/hr", nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res := callExemptionTool(t, session, "grant_masking_exemption", salaryGrant())
		require.False(t, res.IsError, resultText(t, res))
		require.Equal(t, int32(1), user.asked.Load())
		require.Equal(t, strings.Join([]string{
			`Exempt "user:bob@example.com" from masking, as alice@example.com?`,
			`Database "hr" on instance "prod", column "salary" in`,
			`> "public"."employee"`,
			`Bypasses masking until "2026-10-27T00:00:00.000Z"; adds no masking.`,
		}, "\n"), user.lastParams(t).Message)
		require.Equal(t, `Reason: "payroll audit"`, choiceDescription(t, user.lastParams(t)))

		calls := mock.calls()
		require.Len(t, calls, 1)
		require.Equal(t, map[string]any{
			"policy": map[string]any{
				"name": exemptionPolicyName, "type": "MASKING_EXEMPTION",
				"maskingExemptionPolicy": map[string]any{"exemptions": []any{map[string]any{
					"members": []any{"user:bob@example.com"},
					"condition": map[string]any{
						"expression":  `request.time < timestamp("2026-10-27T00:00:00.000Z") && (resource.instance_id == "prod" && resource.database_name == "hr" && resource.schema_name == "public" && resource.table_name == "employee" && resource.column_name == "salary")`,
						"description": "payroll audit",
					},
				}}},
			},
			"updateMask": "maskingExemptionPolicy", "allowMissing": true,
		}, calls[0].body)
		require.Equal(t, &auth.MCPConfirmedDecision{Procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, Resource: exemptionPolicyName, Actions: []auth.MCPAction{auth.MCPActionManageDataAccess}}, calls[0].confirmed)
		require.Contains(t, resultText(t, res), "Exempted user:bob@example.com from masking in projects/hr.\nMasking exemptions: https://bb.example.com/projects/hr/masking-exemption")
	})

	t.Run("preserves existing entries verbatim", func(t *testing.T) {
		existing := map[string]any{
			"members": []any{"group:auditors@example.com", "user:carol@example.com"},
			"condition": map[string]any{
				"title": "Q3", "description": "made in the console", "location": "console",
				"expression": `(resource.instance_id == "prod" && resource.database_name == "hr") || (resource.instance_id == "prod" && resource.database_name == "finance")`,
			},
		}
		mock.reset("projects/hr", []map[string]any{existing})
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res := callExemptionTool(t, session, "grant_masking_exemption", map[string]any{
			"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/prod/databases/hr",
		})
		require.False(t, res.IsError, resultText(t, res))
		written := writtenExemptions(t, mock.calls()[0])
		require.Len(t, written, 2)
		require.Equal(t, existing, written[0])
		require.Equal(t, map[string]any{"expression": `(resource.instance_id == "prod" && resource.database_name == "hr")`}, written[1].(map[string]any)["condition"])
	})

	t.Run("project-owned instance and cross-project refusal", func(t *testing.T) {
		mock.reset("projects/hr", nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res := callExemptionTool(t, session, "grant_masking_exemption", map[string]any{
			"project": "projects/hr", "member": "user:bob@example.com", "database": "projects/hr/instances/team/databases/payroll",
		})
		require.False(t, res.IsError, resultText(t, res))
		require.Contains(t, user.lastParams(t).Message, "\n"+`Database "payroll" on instance "team", all tables`+"\n")

		res = callExemptionTool(t, session, "grant_masking_exemption", map[string]any{
			"project": "projects/hr", "member": "user:bob@example.com", "database": "projects/finance/instances/team/databases/payroll",
		})
		require.True(t, res.IsError)
		require.Contains(t, resultText(t, res), "belongs to projects/finance, not projects/hr")
		require.Len(t, mock.calls(), 1)

		mock.reset("projects/finance", nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res = callExemptionTool(t, session, "grant_masking_exemption", salaryGrant())
		require.True(t, res.IsError)
		require.Contains(t, resultText(t, res), "instances/prod/databases/hr belongs to projects/finance, not projects/hr")
		require.Zero(t, user.asked.Load())
	})

	t.Run("narrowing scopes, multi-column list, and allDatabases", func(t *testing.T) {
		for name, tc := range map[string]struct {
			extra      map[string]any
			wantPhrase string
			wantExpr   string
		}{
			"table":        {map[string]any{"table": "employee"}, `Database "hr" on instance "prod", any schema, table "employee"`, `(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "employee")`},
			"one column":   {map[string]any{"table": "employee", "columns": []string{"salary"}}, `Database "hr" on instance "prod", any schema, column "salary" in "employee"`, `(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "employee" && resource.column_name == "salary")`},
			"two columns":  {map[string]any{"table": "employee", "columns": []string{"first_name", "last_name"}}, `Database "hr" on instance "prod", any schema, columns "first_name", "last_name" in "employee"`, `(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "employee" && resource.column_name in ["first_name", "last_name"])`},
			"schema":       {map[string]any{"schema": "public"}, `Database "hr" on instance "prod", schema "public"`, `(resource.instance_id == "prod" && resource.database_name == "hr" && resource.schema_name == "public")`},
			"allDatabases": {map[string]any{"database": "", "allDatabases": true}, `Project "hr": all databases, current and future`, ""},
		} {
			mock.reset("projects/hr", nil)
			resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
			args := map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/prod/databases/hr"}
			maps.Copy(args, tc.extra)
			if args["database"] == "" {
				delete(args, "database")
			}
			res := callExemptionTool(t, session, "grant_masking_exemption", args)
			require.False(t, res.IsError, "%s: %s", name, resultText(t, res))
			require.Contains(t, unwrapMessage(user.lastParams(t).Message), tc.wantPhrase, name)
			require.Equal(t, tc.wantExpr, writtenExemptions(t, mock.calls()[0])[0].(map[string]any)["condition"].(map[string]any)["expression"], name)
		}

		res := callExemptionTool(t, session, "grant_masking_exemption", map[string]any{"project": "projects/ghost", "member": "user:bob@example.com", "allDatabases": true})
		require.True(t, res.IsError)
	})
}

func TestGrantMaskingExemptionRefusesBadArguments(t *testing.T) {
	mock := &policyMock{databaseProject: "projects/hr"}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
	base := map[string]any{"project": "projects/hr", "member": "user:bob@example.com"}
	with := func(extra map[string]any) map[string]any {
		out := maps.Clone(base)
		maps.Copy(out, extra)
		return out
	}
	for name, tc := range map[string]struct {
		arguments map[string]any
		want      string
	}{
		"no scope":              {base, "needs a scope: database, or allDatabases set to true"},
		"both scopes":           {with(map[string]any{"database": "instances/prod/databases/hr", "allDatabases": true}), "not both"},
		"narrowing without one": {with(map[string]any{"allDatabases": true, "table": "employee"}), "they need database"},
		"columns without table": {with(map[string]any{"database": "instances/prod/databases/hr", "columns": []string{"salary"}}), "columns need table"},
		"malformed time":        {with(map[string]any{"allDatabases": true, "expireTime": "next week"}), "invalid expireTime"},
		"malformed database":    {with(map[string]any{"database": "hr"}), "invalid database"},
		"no member":             {map[string]any{"project": "projects/hr", "member": " ", "allDatabases": true}, "invalid member"},
		"allUsers":              {map[string]any{"project": "projects/hr", "member": "allUsers", "allDatabases": true}, "would unmask the scope for everyone"},
		"no prefix":             {map[string]any{"project": "projects/hr", "member": "bob@example.com", "allDatabases": true}, "invalid member"},
		"prefix alone":          {map[string]any{"project": "projects/hr", "member": "user:", "allDatabases": true}, "invalid member"},
		"invalid project":       {map[string]any{"project": "hr", "member": "user:bob@example.com", "allDatabases": true}, "invalid project"},
	} {
		t.Run(name, func(t *testing.T) {
			res := callExemptionTool(t, session, "grant_masking_exemption", tc.arguments)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), tc.want)
		})
	}
	require.Empty(t, mock.calls())
}

func TestMaskingExemptionStaleConfirmationAndArgumentBinding(t *testing.T) {
	mock := &policyMock{databaseProject: "projects/hr"}
	user := &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() {
		mock.mu.Lock()
		mock.exemptions = []map[string]any{{"members": []any{"user:carol@example.com"}, "condition": map[string]any{"expression": ""}}}
		mock.mu.Unlock()
	}}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callExemptionTool(t, session, "grant_masking_exemption", salaryGrant())
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Empty(t, mock.calls())

	mrtrMock := &policyMock{databaseProject: "projects/hr", exemptions: []map[string]any{
		{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}},
	}}
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	mrtr := connectMRTR(t, mrtrEndpoint(t, newPolicyServer(t, mrtrMock)), token)
	call := func(name string, args map[string]any, responses mcp.InputResponseMap, state string) *mcp.CallToolResult {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r, err := mrtr.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args, InputResponses: responses, RequestState: state})
		require.NoError(t, err)
		return r
	}
	accept := mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}

	first := call("grant_masking_exemption", salaryGrant(), nil, "")
	require.True(t, first.NeedsInput())
	wider := salaryGrant()
	delete(wider, "columns")
	stale := call("grant_masking_exemption", wider, accept, first.RequestState)
	require.True(t, stale.IsError)
	require.Contains(t, resultText(t, stale), "STALE_CONFIRMATION")

	revoke := map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": ""}
	first = call("revoke_masking_exemption", revoke, nil, "")
	require.True(t, first.NeedsInput())
	mrtrMock.mu.Lock()
	mrtrMock.exemptions = append(mrtrMock.exemptions, map[string]any{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}})
	mrtrMock.mu.Unlock()
	stale = call("revoke_masking_exemption", revoke, accept, first.RequestState)
	require.True(t, stale.IsError)
	require.Contains(t, resultText(t, stale), "STALE_CONFIRMATION")
	require.Empty(t, mrtrMock.calls())
}

func TestMaskingExemptionFormsAndConfirmationOutcomes(t *testing.T) {
	condition := `(resource.instance_id == "prod-pg" && resource.database_name == "hr_prod")`
	mock := &policyMock{databaseProject: "projects/hr", exemptions: []map[string]any{
		{"members": []any{"group:hr-team@example.com"}, "condition": map[string]any{"expression": condition}},
	}}
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	// Journey 3 grant and revoke schema verification.
	callExemptionTool(t, session, "grant_masking_exemption", map[string]any{
		"project": "projects/hr", "member": "group:hr-team@example.com", "database": "instances/prod-pg/databases/hr_prod",
		"reason": "HR team needs to see employee personal details (birth dates, salaries) in production",
	})
	asked := user.lastParams(t)
	require.Equal(t, "Exempt \"group:hr-team@example.com\" from masking, as alice@example.com?\nDatabase \"hr_prod\" on instance \"prod-pg\", all tables\nBypasses masking here, with no expiry; adds no masking.", asked.Message)
	schema, err := json.Marshal(asked.RequestedSchema)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"object","required":["choice"],"properties":{"choice":{"type":"string","title":"Action","description":"Reason: \"HR team needs to see employee personal details (birth dates, salaries) in production\"","oneOf":[{"const":"apply","title":"Exempt"},{"const":"change","title":"Change it in chat"}],"default":"apply"}}}`, string(schema))

	callExemptionTool(t, session, "revoke_masking_exemption", map[string]any{
		"project": "projects/hr", "member": "group:hr-team@example.com", "condition": condition,
	})
	asked = user.lastParams(t)
	require.Equal(t, "Revoke \"group:hr-team@example.com\"'s masking exemption, as alice@example.com?\nDatabase \"hr_prod\" on instance \"prod-pg\", all tables\nEnds their bypass of masking here, unless another exemption covers it.", asked.Message)
	schema, err = json.Marshal(asked.RequestedSchema)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"object","required":["choice"],"properties":{"choice":{"type":"string","title":"Action","oneOf":[{"const":"apply","title":"Revoke"},{"const":"change","title":"Change it in chat"}],"default":"apply"}}}`, string(schema))

	// Confirmation outcomes for both grant and revoke.
	revokeArgs := map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": ""}
	for name, tc := range map[string]struct {
		tool   string
		args   map[string]any
		answer *mcp.ElicitResult
		want   string
	}{
		"grant declined":  {"grant_masking_exemption", salaryGrant(), &mcp.ElicitResult{Action: "decline"}, "was not granted: the user declined, so nothing changed. Do not retry unless the user asks."},
		"grant cancelled": {"grant_masking_exemption", salaryGrant(), &mcp.ElicitResult{Action: "cancel"}, "was not granted: the user cancelled, so nothing changed"},
		"grant changed":   {"grant_masking_exemption", salaryGrant(), confirmAnswer(confirmChoiceChange), "was not granted: the user wants to change this request. Ask them what to change, such as the member, the scope, the expiry or the reason, then call grant_masking_exemption again."},
		"revoke declined": {"revoke_masking_exemption", revokeArgs, &mcp.ElicitResult{Action: "decline"}, "was not removed: the user declined, so nothing changed"},
		"revoke changed":  {"revoke_masking_exemption", revokeArgs, confirmAnswer(confirmChoiceChange), "was not removed: the user wants to change this request. Ask them what to change, such as the member or the exemption's condition, then call revoke_masking_exemption again."},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset("projects/hr", []map[string]any{{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}}})
			resetAsker(user, tc.answer, nil)
			res := callExemptionTool(t, session, tc.tool, tc.args)
			require.False(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), "The exemption for user:bob@example.com "+tc.want)
			require.Empty(t, mock.calls())
		})
	}

	// Policy read failures and write 403 refusals.
	t.Run("read failure and write 403", func(t *testing.T) {
		mock.reset("projects/hr", nil)
		mock.policyReadStatus = http.StatusInternalServerError
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		for _, c := range []struct {
			name string
			args map[string]any
		}{{"grant_masking_exemption", salaryGrant()}, {"revoke_masking_exemption", revokeArgs}} {
			res := callExemptionTool(t, session, c.name, c.args)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), "HTTP 500")
		}
		require.Zero(t, user.asked.Load())

		mock.reset("projects/hr", []map[string]any{{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}}})
		mock.refusal = "permission denied: bb.policies.updateMaskingExemptionPolicy"
		for _, c := range []struct {
			name string
			args map[string]any
			done string
		}{{"grant_masking_exemption", salaryGrant(), "Exempted"}, {"revoke_masking_exemption", revokeArgs, "Removed"}} {
			res := callExemptionTool(t, session, c.name, c.args)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), "HTTP 403: permission denied: bb.policies.updateMaskingExemptionPolicy")
			require.NotContains(t, resultText(t, res), c.done)
			require.Nil(t, res.StructuredContent)
		}
	})

	// Client without elicitation support.
	t.Run("client cannot confirm", func(t *testing.T) {
		noFormMock := &policyMock{databaseProject: "projects/hr", exemptions: []map[string]any{{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}}}}
		noForm := connectToPolicyServer(t, noFormMock, nil)
		res := callExemptionTool(t, noForm, "grant_masking_exemption", salaryGrant())
		require.True(t, res.IsError)
		require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE")
		require.Contains(t, resultText(t, res), "grant it signed in to the Bytebase console: https://bb.example.com/projects/hr/masking-exemption")
		res = callExemptionTool(t, noForm, "revoke_masking_exemption", revokeArgs)
		require.True(t, res.IsError)
		require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE")
		require.Empty(t, noFormMock.calls())
	})
}

func TestMaskingExemptionToolsRefuseAFormTooLongBeforeAsking(t *testing.T) {
	longest := strings.Repeat("x", 63)
	const tooManyLines = "more than the 4 one confirmation form shows, so nothing changed"
	manyColumns := make([]string, 60)
	for i := range manyColumns {
		manyColumns[i] = fmt.Sprintf("column_%02d", i)
	}
	longColumns := make([]string, 20)
	for i := range longColumns {
		longColumns[i] = fmt.Sprintf("base_salary_before_tax_local_%02d", i)
	}
	longColumnsGrant := func(reason string) map[string]any {
		return map[string]any{
			"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/inst-payments-eu-west/databases/" + strings.Repeat("d", 15),
			"schema": "public", "table": "employee_compensation_hist", "columns": longColumns, "reason": reason,
		}
	}
	const longColumnRows = "the names of this exemption's columns need 11 lines, more than the 8 one confirmation form has room for under its choice, so nothing changed"
	const grantConsole = "grant it signed in to the Bytebase console: https://bb.example.com/projects/hr/masking-exemption"

	mock := &policyMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	for name, tc := range map[string]struct {
		tool      string
		arguments map[string]any
		reason    string
		want      string
	}{
		"long columns with short reason":   {"grant_masking_exemption", longColumnsGrant("payroll audit"), longColumnRows, fewerColumns + ", or " + grantConsole},
		"long columns with huge reason":    {"grant_masking_exemption", longColumnsGrant(strings.Repeat("r", 650)), longColumnRows, grantConsole},
		"60 columns exceed description":    {"grant_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/prod-analytics-replica/databases/hr_reporting", "table": "employee_compensation", "columns": manyColumns}, "the names of this exemption's columns need 12 lines, more than the 8 one confirmation form has room for under its choice, so nothing changed", fewerColumns + ", or " + grantConsole},
		"reason overflows remaining rows":  {"grant_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/prod-analytics-replica/databases/hr_reporting", "table": "employee_compensation", "columns": manyColumns[:39], "reason": strings.Repeat("HR needs birth dates and salaries for the payroll audit. ", 3)[:126]}, "this exemption's reason needs 3 lines under the form's choice, and the names of its columns leave it 2, so nothing changed", shorterReason + ", or " + grantConsole},
		"columns too long even alone":      {"grant_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/" + longest + "/databases/" + longest, "table": "employee", "columns": []string{"birth_date", "gender"}}, tooManyLines, grantConsole},
		"each column fits but count fails": {"grant_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/inst-payments-eu-west/databases/payroll_archive_2026", "schema": "public", "table": "employee_compensation_hist", "columns": []string{"base_salary", "bonus", "ssn"}}, tooManyLines, fewerColumns + ", or " + grantConsole},
		"one long column":                  {"grant_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/" + longest + "/databases/" + longest, "table": "employee", "columns": []string{"birth_date"}}, tooManyLines, grantConsole},
		"revoke of long condition":         {"revoke_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": strings.Repeat("c", 200)}, tooManyLines, "remove it signed in to the Bytebase console: https://bb.example.com/projects/hr/masking-exemption"},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset("projects/hr", []map[string]any{
				{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": strings.Repeat("c", 200)}},
			})
			resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
			res := callExemptionTool(t, session, tc.tool, tc.arguments)
			require.True(t, res.IsError, resultText(t, res))
			var refusal toolError
			require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &refusal))
			require.Equal(t, "CHANGE_TOO_LONG", refusal.Code)
			require.Contains(t, refusal.Message, tc.reason)
			require.Equal(t, tc.want, refusal.Suggestion)
			require.Zero(t, user.asked.Load())
			require.Empty(t, mock.calls())
		})
	}
}

func TestRevokeMaskingExemptionBehavior(t *testing.T) {
	mock := &policyMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	session := connectToPolicyServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	t.Run("removes member from every exact match", func(t *testing.T) {
		condition := `(resource.instance_id == "prod" && resource.database_name == "hr")`
		untouched := map[string]any{"members": []any{"user:dave@example.com"}, "condition": map[string]any{"expression": condition, "title": "dave's"}}
		mock.reset("projects/hr", []map[string]any{
			{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": condition}},
			untouched,
			{"members": []any{"user:carol@example.com", "user:bob@example.com"}, "condition": map[string]any{"expression": condition, "description": "kept"}},
			{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}},
		})
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res := callExemptionTool(t, session, "revoke_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": condition})
		require.False(t, res.IsError, resultText(t, res))
		require.Equal(t, "Removes the member from all 2 exemptions with this condition.", choiceDescription(t, user.lastParams(t)))
		require.Equal(t, []any{
			untouched,
			map[string]any{"members": []any{"user:carol@example.com"}, "condition": map[string]any{"expression": condition, "description": "kept"}},
			map[string]any{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}},
		}, writtenExemptions(t, mock.calls()[0]))
		output, err := json.Marshal(res.StructuredContent)
		require.NoError(t, err)
		require.JSONEq(t, fmt.Sprintf(`{"project":"projects/hr","member":"user:bob@example.com","condition":%q,"link":"https://bb.example.com/projects/hr/masking-exemption"}`, condition), string(output))
	})

	t.Run("not found lists held conditions", func(t *testing.T) {
		for name, tc := range map[string]struct {
			exemptions []map[string]any
			want       string
		}{
			"no policy":         {nil, "user:bob@example.com holds no exemption in projects/hr"},
			"another condition": {[]map[string]any{{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": `resource.database_name == "finance"`}}}, `resource.database_name == \"finance\"`},
		} {
			mock.reset("projects/hr", tc.exemptions)
			resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
			res := callExemptionTool(t, session, "revoke_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": `resource.database_name == "hr"`})
			require.True(t, res.IsError, name)
			var refusal toolError
			require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &refusal))
			require.Equal(t, "NOT_FOUND", refusal.Code)
			require.Contains(t, refusal.Suggestion, tc.want)
			require.Zero(t, user.asked.Load())
		}
	})

	t.Run("expiry inline or under choice", func(t *testing.T) {
		for _, tc := range []struct{ condition, inMsg, desc string }{
			{`request.time < timestamp("2099-01-01T00:00:00.000Z") && (resource.instance_id == "prod-pg" && resource.database_name == "hr_prod")`, `until "2099-01-01T00:00:00.000Z"`, ""},
			{`request.time < timestamp("2099-01-01T00:00:00.000Z") && (resource.instance_id == "inst-0123456789" && resource.database_name == "db-0123456789" && resource.table_name == "employee" && resource.column_name in ["salary", "bonus"])`, `columns "salary", "bonus" in "employee"`, `It would expire "2099-01-01T00:00:00.000Z".`},
		} {
			mock.reset("projects/hr", []map[string]any{{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": tc.condition}}})
			resetAsker(user, &mcp.ElicitResult{Action: "decline"}, nil)
			res := callExemptionTool(t, session, "revoke_masking_exemption", map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "condition": tc.condition})
			require.False(t, res.IsError, resultText(t, res))
			asked := user.lastParams(t)
			require.Contains(t, unwrapMessage(asked.Message), tc.inMsg)
			require.Equal(t, tc.desc, choiceDescription(t, asked))
		}
	})
}

func TestRevokeMaskingExemptionNamesWhatItEnds(t *testing.T) {
	for name, tc := range map[string]struct{ condition, scope, expiry string }{
		"console form":            {`request.time < timestamp("2026-10-27T00:00:00.000Z") && (resource.instance_id == "prod" && resource.database_name == "hr")`, `Database "hr" on instance "prod", all tables`, "2026-10-27T00:00:00.000Z"},
		"expiry only":             {`request.time < timestamp("2026-10-27T00:00:00.000Z")`, `Project "hr": all databases, current and future`, "2026-10-27T00:00:00.000Z"},
		"no condition":            {"", `Project "hr": all databases, current and future`, ""},
		"grant columns":           {`request.time < timestamp("2099-01-01T00:00:00.000Z") && (resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "employee" && resource.column_name in ["salary", "bonus"])`, `Database "hr" on instance "prod", any schema, columns "salary", "bonus" in "employee"`, "2099-01-01T00:00:00.000Z"},
		"grant one column":        {`(resource.instance_id == "prod" && resource.database_name == "hr" && resource.schema_name == "public" && resource.table_name == "employee" && resource.column_name == "salary")`, `Database "hr" on instance "prod", column "salary" in "public"."employee"`, ""},
		"terms reordered":         {`(resource.database_name == "hr" && resource.instance_id == "prod")`, "Project \"hr\": `(resource.database_name == \"hr\" && resource.instance_id == \"prod\")`", ""},
		"semantic_type condition": {`request.time < timestamp("2026-10-27T00:00:00.000Z") && resource.semantic_type == "bb.email"`, "Project \"hr\": `resource.semantic_type == \"bb.email\"`", "2026-10-27T00:00:00.000Z"},
		"expiry last":             {`resource.database_name == "hr" && request.time < timestamp("2026-10-27T00:00:00.000Z")`, "Project \"hr\": `resource.database_name == \"hr\" && request.time < timestamp(\"2026-10-27T00:00:00.000Z\")`", ""},
		"top-level or":            {`request.time < timestamp("2026-10-27T00:00:00.000Z") && (resource.database_name == "hr") || (resource.database_name == "finance")`, "Project \"hr\": `request.time < timestamp(\"2026-10-27T00:00:00.000Z\") && (resource.database_name == \"hr\") || (resource.database_name == \"finance\")`", ""},
		"quoted parens around or": {`request.time < timestamp("2026-10-27T00:00:00.000Z") && (resource.table_name == '(') || (resource.database_name == ')')`, "Project \"hr\": `request.time < timestamp(\"2026-10-27T00:00:00.000Z\") && (resource.table_name == '(') || (resource.database_name == ')')`", ""},
		"paren in name":           {`request.time < timestamp("2026-10-27T00:00:00.000Z") && (resource.table_name == "a)b")`, "Project \"hr\": `resource.table_name == \"a)b\"`", "2026-10-27T00:00:00.000Z"},
		"not CEL":                 {`((`, "Project \"hr\": `((`", ""},
		"empty list of columns":   {`(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "t" && resource.column_name in [])`, "Project \"hr\": `(resource.instance_id == \"prod\" && resource.database_name == \"hr\" && resource.table_name == \"t\" && resource.column_name in [])`", ""},
		"one column in a list":    {`(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "t" && resource.column_name in ["salary"])`, "Project \"hr\": `(resource.instance_id == \"prod\" && resource.database_name == \"hr\" && resource.table_name == \"t\" && resource.column_name in [\"salary\"])`", ""},
		"list on single-val attr": {`(resource.instance_id in ["prod", "test"] && resource.database_name == "hr")`, "Project \"hr\": `(resource.instance_id in [\"prod\", \"test\"] && resource.database_name == \"hr\")`", ""},
		"column with no table":    {`(resource.instance_id == "prod" && resource.database_name == "hr" && resource.column_name == "salary")`, "Project \"hr\": `(resource.instance_id == \"prod\" && resource.database_name == \"hr\" && resource.column_name == \"salary\")`", ""},
	} {
		_, scope, expiry := parseRevokeTarget(RevokeMaskingExemptionInput{Project: "projects/hr", Member: "user:bob@example.com", Condition: tc.condition})
		require.Equal(t, tc.scope, scope, name)
		require.Equal(t, tc.expiry, expiry, name)
	}
	_, scope, _ := parseRevokeTarget(RevokeMaskingExemptionInput{Project: "projects/hr", Member: "allUsers",
		Condition: `(resource.instance_id == "prod" && resource.database_name == "hr" && resource.table_name == "employee" && resource.column_name in ["salary", "bonus"])`})
	require.Equal(t, `Database "hr" on instance "prod", any schema, columns "salary", "bonus" in "employee"`, scope)
}

func TestMaskingExemptionFormWrappingAndListedColumns(t *testing.T) {
	ctx := withUserEmail(context.Background(), "alice@example.com")

	// Newlines in member are escaped and continuation lines stay marked.
	forged := "user:bob@example.com\nInstance \"dev\"\nDatabase \"sandbox\", table \"t\""
	grantF, _, _ := describeExemptionGrant(ctx, &exemptionGrant{GrantMaskingExemptionInput: GrantMaskingExemptionInput{Project: "projects/hr", Member: forged}})
	revokeF, _ := describeExemptionRevoke(ctx, RevokeMaskingExemptionInput{Project: "projects/hr", Member: forged})
	for name, msg := range map[string]string{"grant": grantF.message, "revoke": revokeF.message} {
		lines := strings.Split(msg, "\n")
		require.Len(t, lines, messageLines, name)
		require.True(t, strings.HasPrefix(lines[1], continuedLine), name)
		require.True(t, strings.HasPrefix(lines[2], `Project "hr": all databases`), name)
	}

	// Columns overflow to description cleanly and revoke mirrors grant identically.
	grant, err := parseExemptionGrant(GrantMaskingExemptionInput{
		Project: "projects/hr", Member: "user:bob@example.com",
		Database: "instances/prod-payments-us-east-1/databases/payments_ledger_prod", Table: "salary",
		Columns: []string{"amount", "bonus", "base_pay", "equity", "ssn", "iban"}, ExpireTime: "2026-12-01T00:00:00Z", Reason: "Quarter-end audit",
	})
	require.NoError(t, err)
	const wantScope = "Database \"payments_ledger_prod\" on instance \"prod-payments-us-east-1\",\n> any schema, 6 columns in \"salary\", listed under Action"
	const wantCols = `Columns: "amount", "bonus", "base_pay", "equity", "ssn", "iban"`
	gf, tooLong, _ := describeExemptionGrant(ctx, grant)
	require.Empty(t, tooLong)
	require.Equal(t, "Exempt \"user:bob@example.com\" from masking, as alice@example.com?\n"+wantScope+"\nBypasses masking until \"2026-12-01T00:00:00.000Z\"; adds no masking.", gf.message)
	require.Equal(t, []string{wantCols}, gf.columns)
	require.Equal(t, []string{`Reason: "Quarter-end audit"`}, gf.reason)

	rf, tooLong := describeExemptionRevoke(ctx, RevokeMaskingExemptionInput{Project: grant.Project, Member: grant.Member, Condition: grant.condition()})
	require.Empty(t, tooLong)
	require.Equal(t, "Revoke \"user:bob@example.com\"'s masking exemption, as alice@example.com?\n"+wantScope+"\nEnds their bypass of masking here, unless another exemption covers it.", rf.message)
	require.Equal(t, []string{wantCols}, rf.columns)
	require.Equal(t, `It would expire "2026-12-01T00:00:00.000Z".`, rf.expiry)

	// Reason alone stays unbounded; reason beside listed columns counts display columns (NFC == NFD).
	composed := norm.NFC.String("Accès demandé par l'équipe financière pour vérifier les données de paie agrégées à la clôture du T4, validé côté conformité")
	cols39 := make([]string, 39)
	for i := range cols39 {
		cols39[i] = fmt.Sprintf("column_%02d", i)
	}
	for name, reason := range map[string]string{"precomposed": composed, "as marks": norm.NFD.String(composed)} {
		g, err := parseExemptionGrant(GrantMaskingExemptionInput{
			Project: "projects/hr", Member: "user:bob@example.com",
			Database: "instances/prod-payments-us-east-1/databases/payments_ledger_prod", Table: "salary", Columns: cols39, Reason: reason,
		})
		require.NoError(t, err)
		form, tooLong, _ := describeExemptionGrant(ctx, g)
		require.Empty(t, tooLong, name)
		require.Len(t, form.columns, exemptionColumnRows)
		require.Len(t, form.reason, descriptionLines-exemptionColumnRows)
	}
	longReason := strings.Repeat("HR needs birth dates and salaries for the payroll audit. ", 13)[:700]
	oneCol, err := parseExemptionGrant(GrantMaskingExemptionInput{
		Project: "projects/hr", Member: "user:bob@example.com",
		Database: "instances/prod-payments-us-east-1/databases/payments_ledger_prod", Table: "salary", Columns: []string{"amount"}, Reason: longReason,
	})
	require.NoError(t, err)
	form, tooLong, _ := describeExemptionGrant(ctx, oneCol)
	require.Empty(t, tooLong)
	require.Equal(t, []string{fmt.Sprintf("Reason: %q", longReason)}, form.reason)
}

func TestMaskingExemptionFormBoundsSymmetryAndAdvice(t *testing.T) {
	ctx := withUserEmail(context.Background(), "alice@example.com")

	// 1. Grant -> revoke symmetry, column row budget, and UTF-16 <= 2000 cut across randomized + combining-mark inputs.
	random := rand.New(rand.NewPCG(22234, 2000))
	granted, listed, refused, maxColRows := 0, 0, 0, 0
	for range 300 {
		input := GrantMaskingExemptionInput{
			Project:    "projects/hr",
			Member:     []string{"user:bob@example.com", "user:bob@example.com", "user:" + strings.Repeat("m", 50) + "@example.com"}[random.IntN(3)],
			Database:   "instances/" + []string{"prod", "prod", strings.Repeat("i", 20)}[random.IntN(3)] + "/databases/" + []string{"hr", "hr", strings.Repeat("d", 20)}[random.IntN(3)],
			Schema:     []string{"", "public"}[random.IntN(2)],
			Table:      "t" + markedText(random, []int{0, 20, 250}[random.IntN(3)]),
			Reason:     markedText(random, []int{0, 60, 400, 2500}[random.IntN(4)]),
			ExpireTime: []string{"", "2026-12-01T00:00:00Z"}[random.IntN(2)],
		}
		for i := range random.IntN(14) {
			input.Columns = append(input.Columns, fmt.Sprintf("c%d%s", i, markedText(random, []int{0, 0, 12, 150, 2200}[random.IntN(5)])))
		}
		g, err := parseExemptionGrant(input)
		require.NoError(t, err)
		gf, tooLong, _ := describeExemptionGrant(ctx, g)
		if tooLong != "" {
			refused++
			continue
		}
		granted++
		require.LessOrEqual(t, codeUnits(gf.message), clientCut)
		if len(gf.columns) > 0 {
			listed++
			maxColRows = max(maxColRows, len(gf.columns))
			desc := strings.Join(slices.Concat(gf.columns, gf.reason), "\n")
			require.LessOrEqual(t, codeUnits(desc), clientCut)
			require.LessOrEqual(t, len(gf.columns)+len(gf.reason), descriptionLines)
		}
		rf, rTooLong := describeExemptionRevoke(ctx, RevokeMaskingExemptionInput{Project: g.Project, Member: g.Member, Condition: g.condition()})
		require.Empty(t, rTooLong, "every granted form must revoke: %q", gf.message)
		require.Equal(t, gf.columns, rf.columns)
		require.LessOrEqual(t, len(strings.Split(rf.message, "\n")), messageLines)
		require.LessOrEqual(t, codeUnits(rf.message), clientCut)
		notes := strings.Join(slices.Concat(rf.columns, []string{"Removes the member from all 1000 exemptions with this condition.", rf.expiry}), "\n")
		require.LessOrEqual(t, codeUnits(notes), clientCut)
	}
	require.Greater(t, listed, 15, "must hit grants listing columns under choice")
	require.Greater(t, granted, listed)
	require.Greater(t, refused, 50)
	require.LessOrEqual(t, maxColRows, exemptionColumnRows)

	// 2. Boundary check for fewerColumns and shorterReason advice.
	advisedFewer, consoleOnly := 0, 0
	for _, reason := range []string{"", strings.Repeat("r", 650)} {
		for n := 1; n <= 63; n++ {
			input := GrantMaskingExemptionInput{
				Project: "projects/hr", Member: "user:bob@example.com",
				Database: "instances/inst-payments-eu-west/databases/" + strings.Repeat("d", n),
				Schema:   "public", Table: "employee_compensation_hist",
				Columns: []string{"base_salary_before_tax_local", "bonus_paid_in_local_currency"},
				Reason:  reason,
			}
			g, err := parseExemptionGrant(input)
			require.NoError(t, err)
			_, tooLong, instead := describeExemptionGrant(ctx, g)
			if tooLong == "" || instead == shorterReason {
				continue
			}
			eachFits := true
			for _, col := range input.Columns {
				one := input
				one.Columns = []string{col}
				og, _ := parseExemptionGrant(one)
				if _, tl, _ := describeExemptionGrant(ctx, og); tl != "" {
					eachFits = false
					break
				}
			}
			require.Equal(t, eachFits, instead == fewerColumns, "n=%d reason=%d", n, len(reason))
			if eachFits {
				advisedFewer++
			} else {
				consoleOnly++
			}
		}
	}
	require.Positive(t, advisedFewer)
	require.Positive(t, consoleOnly)
	cols := make([]string, 39)
	for i := range cols {
		cols[i] = fmt.Sprintf("column_%02d", i)
	}
	g, err := parseExemptionGrant(GrantMaskingExemptionInput{
		Project: "projects/hr", Member: "user:bob@example.com",
		Database: "instances/prod-payments-us-east-1/databases/payments_ledger_prod", Table: "salary",
		Columns: cols, Reason: strings.Repeat("r", 200),
	})
	require.NoError(t, err)
	_, tooLong, instead := describeExemptionGrant(ctx, g)
	require.NotEmpty(t, tooLong)
	require.Equal(t, shorterReason, instead)
}

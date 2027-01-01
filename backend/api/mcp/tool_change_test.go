package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// --- Change tool test infrastructure ---

// changeMock provides configurable mock handlers for all APIs used by propose_database_change.
type changeMock struct {
	databases []map[string]any

	// Per-step response configuration.
	sheetResponse        map[string]any
	sheetStatus          int
	planResponse         map[string]any
	planStatus           int
	runPlanChecksStatus  int
	planCheckRunResponse map[string]any
	planCheckRunStatus   int
	issueResponse        map[string]any
	issueStatus          int
	rolloutResponse      map[string]any
	rolloutStatus        int

	// Capture request bodies for assertions.
	mu              sync.Mutex
	capturedSheet   map[string]any
	capturedPlan    map[string]any
	capturedIssue   map[string]any
	capturedRollout map[string]any
}

func newChangeMock(databases []map[string]any) *changeMock {
	return &changeMock{
		databases:            databases,
		sheetResponse:        map[string]any{"name": "projects/hr-system/sheets/1001"},
		sheetStatus:          http.StatusOK,
		planResponse:         map[string]any{"name": "projects/hr-system/plans/2002"},
		planStatus:           http.StatusOK,
		runPlanChecksStatus:  http.StatusOK,
		planCheckRunResponse: defaultPlanCheckDone(),
		planCheckRunStatus:   http.StatusOK,
		issueResponse:        defaultIssueResponse("APPROVED"),
		issueStatus:          http.StatusOK,
		rolloutResponse:      map[string]any{"name": "projects/hr-system/rollouts/4004"},
		rolloutStatus:        http.StatusOK,
	}
}

func defaultPlanCheckDone() map[string]any {
	return map[string]any{
		"status":  "DONE",
		"results": []any{},
	}
}

func defaultIssueResponse(approvalStatus string) map[string]any {
	return map[string]any{
		"name":           "projects/hr-system/issues/3003",
		"approvalStatus": approvalStatus,
	}
}

func (m *changeMock) handler() http.Handler {
	listHandler := mockListDatabases(m.databases)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case strings.Contains(r.URL.Path, "SheetService/CreateSheet"):
			m.captureBody(r, &m.capturedSheet)
			w.WriteHeader(m.sheetStatus)
			_ = json.NewEncoder(w).Encode(m.sheetResponse)

		case strings.Contains(r.URL.Path, "PlanService/RunPlanChecks"):
			w.WriteHeader(m.runPlanChecksStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{})

		case strings.Contains(r.URL.Path, "PlanService/GetPlanCheckRun"):
			w.WriteHeader(m.planCheckRunStatus)
			_ = json.NewEncoder(w).Encode(m.planCheckRunResponse)

		case strings.Contains(r.URL.Path, "PlanService/CreatePlan"):
			m.captureBody(r, &m.capturedPlan)
			w.WriteHeader(m.planStatus)
			_ = json.NewEncoder(w).Encode(m.planResponse)

		case strings.Contains(r.URL.Path, "IssueService/CreateIssue"):
			m.captureBody(r, &m.capturedIssue)
			w.WriteHeader(m.issueStatus)
			_ = json.NewEncoder(w).Encode(m.issueResponse)

		case strings.Contains(r.URL.Path, "RolloutService/CreateRollout"):
			m.captureBody(r, &m.capturedRollout)
			w.WriteHeader(m.rolloutStatus)
			_ = json.NewEncoder(w).Encode(m.rolloutResponse)

		case strings.Contains(r.URL.Path, "DatabaseService/ListDatabases"),
			strings.Contains(r.URL.Path, "DatabaseService/SearchDatabases"):
			listHandler.ServeHTTP(w, r)

		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "unknown path"})
		}
	})
}

func (m *changeMock) captureBody(r *http.Request, target *map[string]any) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	m.mu.Lock()
	*target = body
	m.mu.Unlock()
}

func (m *changeMock) getCapturedSheet() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.capturedSheet
}

func (m *changeMock) getCapturedPlan() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.capturedPlan
}

func (m *changeMock) getCapturedIssue() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.capturedIssue
}

func (m *changeMock) getCapturedRollout() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.capturedRollout
}

func newChangeTestServer(t *testing.T, mock *changeMock) *Server {
	t.Helper()
	s := newTestServerWithMock(t, mock.handler())
	s.profile.ExternalURL = "https://bytebase.example.com"
	// Use a short poll budget to avoid 10s waits in tests.
	s.planCheckPollBudgetOverride = 100 * time.Millisecond
	return s
}

// --- Happy path tests ---

func TestChange_HappyPath_StopAtIssue(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("PENDING")
	s := newChangeTestServer(t, mock)

	result, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE users ADD COLUMN status VARCHAR(20)",
		Title:    "Add status column",
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "instances/prod-pg/databases/employee_db", output.Database)
	require.Equal(t, "projects/hr-system", output.Project)
	require.Equal(t, "MIGRATE", output.ResolvedChangeType)
	require.Equal(t, 1, output.TargetCount)
	require.Equal(t, "projects/hr-system/sheets/1001", output.Sheet)
	require.Equal(t, "projects/hr-system/plans/2002", output.Plan)
	require.Equal(t, "projects/hr-system/issues/3003", output.Issue)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "NOT_REQUESTED", output.RolloutDeferredReason)
	require.Equal(t, "AWAIT_HUMAN_APPROVAL", output.NextAction)
	require.Contains(t, output.Links.Issue, "projects/hr-system/issues/3003")
	require.Contains(t, output.Links.Plan, "projects/hr-system/plans/2002")
	require.Empty(t, output.Links.Rollout)
}

func TestChange_HappyPath_WithRollout(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	result, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE users ADD COLUMN status VARCHAR(20)",
		Title:         "Add status column",
		CreateRollout: true,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.True(t, output.RolloutCreated)
	require.Equal(t, "projects/hr-system/rollouts/4004", output.Rollout)
	require.Equal(t, "MONITOR_ROLLOUT", output.NextAction)
	require.Contains(t, output.Links.Rollout, "projects/hr-system/rollouts/4004")
}

func TestChange_SDL(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:   "employee_db",
		SQL:        "CREATE TABLE users (id INT PRIMARY KEY);",
		Title:      "SDL change",
		ChangeType: "SDL",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	// changeType is reflected in the response but not sent to the API
	// (the backend auto-detects MIGRATE vs SDL from sheet content).
	require.Equal(t, "SDL", output.ResolvedChangeType)

	// Verify plan spec does NOT include a type field (removed in migration 3.14).
	plan := mock.getCapturedPlan()
	planObj, ok := plan["plan"].(map[string]any)
	require.True(t, ok)
	specs, ok := planObj["specs"].([]any)
	require.True(t, ok)
	spec, ok := specs[0].(map[string]any)
	require.True(t, ok)
	cfg, ok := spec["changeDatabaseConfig"].(map[string]any)
	require.True(t, ok)
	_, hasType := cfg["type"]
	require.False(t, hasType, "type field should not be sent to the API")
}

func TestChange_ReasonIncluded(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE users ADD COLUMN x INT",
		Title:    "Test",
		Reason:   "INC-1234",
	})
	require.NoError(t, err)

	issue := mock.getCapturedIssue()
	issueObj, ok := issue["issue"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "INC-1234", issueObj["description"])
}

func TestChange_SQLBase64Encoded(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	sql := "ALTER TABLE users ADD COLUMN status VARCHAR(20)"
	_, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      sql,
		Title:    "Test",
	})
	require.NoError(t, err)

	sheet := mock.getCapturedSheet()
	sheetObj, ok := sheet["sheet"].(map[string]any)
	require.True(t, ok)
	encoded, ok := sheetObj["content"].(string)
	require.True(t, ok)
	decoded, decodeErr := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, decodeErr)
	require.Equal(t, sql, string(decoded))
	// Sheet should not contain dead fields (title, engine removed from proto).
	_, hasTitle := sheetObj["title"]
	require.False(t, hasTitle)
	_, hasEngine := sheetObj["engine"]
	require.False(t, hasEngine)
}

// --- Defaults tests ---

func TestChange_Defaults_ChangeType(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "MIGRATE", output.ResolvedChangeType)
}

func TestChange_Defaults_CreateRollout(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "NOT_REQUESTED", output.RolloutDeferredReason)
	// No rollout request should have been made.
	require.Nil(t, mock.getCapturedRollout())
}

func TestChange_Defaults_NextAction_NoApproval(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "CREATE_ROLLOUT", output.NextAction)
}

func TestChange_Defaults_NextAction_ApprovalNeeded(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("PENDING")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "AWAIT_HUMAN_APPROVAL", output.NextAction)
}

// --- Plan check variation tests ---

func TestChange_PlanChecks_DoneWithWarnings(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status": "DONE",
		"results": []any{
			map[string]any{"status": "WARNING", "title": "Column has no default", "content": "details"},
		},
	}
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	require.Equal(t, "DONE", output.PlanChecks.Status)
	require.Equal(t, 0, output.PlanChecks.Summary.Error)
	require.Equal(t, 1, output.PlanChecks.Summary.Warning)
	// Warnings don't block rollout.
	require.True(t, output.RolloutCreated)
}

func TestChange_PlanChecks_DoneWithErrors(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status": "DONE",
		"results": []any{
			map[string]any{"status": "ERROR", "title": "Syntax error near line 1"},
			map[string]any{"status": "ERROR", "title": "Invalid column type"},
		},
	}
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y BOGUS",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	require.Equal(t, "DONE", output.PlanChecks.Status)
	require.Equal(t, 2, output.PlanChecks.Summary.Error)
	// Errors block rollout.
	require.False(t, output.RolloutCreated)
	require.Equal(t, "PLAN_CHECK_ERROR", output.RolloutDeferredReason)
	require.Equal(t, "FIX_SQL_AND_RETRY", output.NextAction)
}

func TestChange_PlanChecks_StillRunning(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status":  "RUNNING",
		"results": []any{},
	}
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	require.Equal(t, "RUNNING", output.PlanChecks.Status)
	require.NotEmpty(t, output.PlanChecks.PlanCheckRun)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "PLAN_CHECK_PENDING", output.RolloutDeferredReason)
	require.Equal(t, "WAIT_PLAN_CHECK", output.NextAction)
	// Issue should still be created.
	require.NotEmpty(t, output.Issue)
}

func TestChange_PlanChecks_Failed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status":  "FAILED",
		"results": []any{},
	}
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	require.Equal(t, "FAILED", output.PlanChecks.Status)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "PLAN_CHECK_ERROR", output.RolloutDeferredReason)
	require.Equal(t, "FIX_SQL_AND_RETRY", output.NextAction)
}

func TestChange_PlanChecks_RunPlanChecksAPIFailure(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.runPlanChecksStatus = http.StatusInternalServerError
	// GetPlanCheckRun still works (CreatePlan auto-triggers checks).
	mock.planCheckRunResponse = defaultPlanCheckDone()
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	// RunPlanChecks failure is ignored; poll picks up results from CreatePlan-triggered checks.
	require.Equal(t, "DONE", output.PlanChecks.Status)
	// Issue still created.
	require.NotEmpty(t, output.Issue)
}

func TestChange_PlanChecks_PollFailure(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunStatus = http.StatusInternalServerError
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.NotNil(t, output.PlanChecks)
	require.Equal(t, "RUNNING", output.PlanChecks.Status)
	// Issue still created.
	require.NotEmpty(t, output.Issue)
}

// --- Rollout gating tests ---

func TestChange_Rollout_ApprovalPending(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("PENDING")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "APPROVAL_PENDING", output.RolloutDeferredReason)
	require.Equal(t, "AWAIT_HUMAN_APPROVAL", output.NextAction)
}

func TestChange_Rollout_ApprovalSkipped(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("SKIPPED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.True(t, output.RolloutCreated)
	require.Equal(t, "MONITOR_ROLLOUT", output.NextAction)
}

func TestChange_Rollout_CreateFailed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("APPROVED")
	mock.rolloutStatus = http.StatusInternalServerError
	mock.rolloutResponse = map[string]any{"message": "internal error"}
	s := newChangeTestServer(t, mock)

	result, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "ROLLOUT_CREATE_FAILED", output.RolloutDeferredReason)
	// Should NOT be AWAIT_HUMAN_APPROVAL — don't assume approval pending.
	require.NotEqual(t, "AWAIT_HUMAN_APPROVAL", output.NextAction)
	// Backend error should be forwarded in the text output.
	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "rollout creation failed")
}

func TestChange_Rollout_GateOrder(t *testing.T) {
	// Plan checks have errors AND approval is pending.
	// PLAN_CHECK_ERROR should win (checked first).
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status": "DONE",
		"results": []any{
			map[string]any{"status": "ERROR", "title": "Bad SQL"},
		},
	}
	mock.issueResponse = defaultIssueResponse("PENDING")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y BOGUS",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "PLAN_CHECK_ERROR", output.RolloutDeferredReason)
	require.Equal(t, "FIX_SQL_AND_RETRY", output.NextAction)
}

func TestChange_Rollout_ApprovalRejected(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("REJECTED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.False(t, output.RolloutCreated)
	require.Equal(t, "APPROVAL_REJECTED", output.RolloutDeferredReason)
	require.Equal(t, "FIX_SQL_AND_RETRY", output.NextAction)
	// Rollout should NOT have been attempted.
	require.Nil(t, mock.getCapturedRollout())
}

func TestChange_Rollout_RequestShape(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	rollout := mock.getCapturedRollout()
	require.NotNil(t, rollout)
	// CreateRollout uses parent=<plan> with no rollout body payload.
	require.Equal(t, "projects/hr-system/plans/2002", rollout["parent"])
	_, hasRollout := rollout["rollout"]
	require.False(t, hasRollout, "CreateRollout should not have a rollout body field")
}

// --- Resolution and validation tests ---

func TestChange_DatabaseNotFound(t *testing.T) {
	mock := newChangeMock(nil) // no databases
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "nonexistent",
		SQL:      "SELECT 1",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "DATABASE_NOT_FOUND")
}

func TestChange_AmbiguousDatabase_NoSession(t *testing.T) {
	// Two databases with the same short name on different instances.
	databases := []map[string]any{
		makeDatabase("instances/prod-pg/databases/app", "instances/prod-pg", "projects/payments", "POSTGRES", "ds-1"),
		makeDatabase("instances/staging-pg/databases/app", "instances/staging-pg", "projects/staging", "POSTGRES", "ds-2"),
	}
	mock := newChangeMock(databases)
	s := newChangeTestServer(t, mock)

	// nil request means no session -> elicitation unavailable -> fallback to AMBIGUOUS_TARGET.
	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "app",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "AMBIGUOUS_TARGET")
	require.Contains(t, text, "prod-pg")
	require.Contains(t, text, "staging-pg")
}

func TestChange_ProjectDerived(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "projects/hr-system", output.Project)

	// All API calls use the correct project parent.
	sheet := mock.getCapturedSheet()
	require.Equal(t, "projects/hr-system", sheet["parent"])
	plan := mock.getCapturedPlan()
	require.Equal(t, "projects/hr-system", plan["parent"])
	issue := mock.getCapturedIssue()
	require.Equal(t, "projects/hr-system", issue["parent"])
}

func TestChange_ProjectWrongFilter(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	// Wrong project filters out the database at the server level.
	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
		Project:  "wrong-project",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "DATABASE_NOT_FOUND")
}

func TestChange_ProjectDisambiguates(t *testing.T) {
	// Same database name in two projects.
	databases := []map[string]any{
		makeDatabase("instances/prod-pg/databases/app", "instances/prod-pg", "projects/payments", "POSTGRES", "ds-1"),
		makeDatabase("instances/staging-pg/databases/app", "instances/staging-pg", "projects/staging", "POSTGRES", "ds-2"),
	}
	mock := newChangeMock(databases)
	mock.sheetResponse = map[string]any{"name": "projects/payments/sheets/1001"}
	mock.planResponse = map[string]any{"name": "projects/payments/plans/2002"}
	mock.issueResponse = map[string]any{"name": "projects/payments/issues/3003", "approvalStatus": "APPROVED"}
	s := newChangeTestServer(t, mock)

	// Providing project disambiguates without elicitation.
	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "app",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
		Project:  "payments",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "projects/payments", output.Project)
	require.Equal(t, "instances/prod-pg/databases/app", output.Database)
}

func TestChange_InvalidChangeType(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:   "employee_db",
		SQL:        "ALTER TABLE x ADD COLUMN y INT",
		Title:      "Test",
		ChangeType: "DML_FIX",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "INVALID_ARGUMENT")
	require.Contains(t, text, "MIGRATE")
	require.Contains(t, text, "SDL")
}

func TestChange_MissingRequiredFields(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	tests := []struct {
		name  string
		input ChangeInput
		field string
	}{
		{
			name:  "missing sql",
			input: ChangeInput{Database: "employee_db", Title: "Test"},
			field: "sql",
		},
		{
			name:  "missing title",
			input: ChangeInput{Database: "employee_db", SQL: "SELECT 1"},
			field: "title",
		},
		{
			name:  "missing database",
			input: ChangeInput{SQL: "SELECT 1", Title: "Test"},
			field: "database",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := s.handleChange(testContext(), nil, tc.input)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.field)
		})
	}
}

func TestChange_ReasonTruncation(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	longReason := strings.Repeat("x", 2000)
	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
		Reason:   longReason,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "reason truncated to 1000 chars")

	// Issue description should be truncated.
	issue := mock.getCapturedIssue()
	issueObj, ok := issue["issue"].(map[string]any)
	require.True(t, ok)
	desc, ok := issueObj["description"].(string)
	require.True(t, ok)
	require.Len(t, desc, 1000) // 997 chars + "..."
}

// --- Partial failure tests ---

func TestChange_SheetCreateFailed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.sheetStatus = http.StatusInternalServerError
	mock.sheetResponse = map[string]any{"message": "internal error"}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "SHEET_CREATE_FAILED")
	// No partialRefs since nothing was created.
	require.NotContains(t, text, "partialRefs")
}

func TestChange_PlanCreateFailed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planStatus = http.StatusInternalServerError
	mock.planResponse = map[string]any{"message": "internal error"}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "PLAN_CREATE_FAILED")
	require.Contains(t, text, "sheets/1001") // partialRefs includes sheet
}

func TestChange_IssueCreateFailed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueStatus = http.StatusInternalServerError
	mock.issueResponse = map[string]any{"message": "internal error"}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "ISSUE_CREATE_FAILED")
	require.Contains(t, text, "sheets/1001") // partialRefs
	require.Contains(t, text, "plans/2002")  // partialRefs
}

func TestChange_IssueCreateFailed_LabelsRequired(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planCheckRunResponse = map[string]any{
		"status": "DONE",
		"results": []any{
			map[string]any{"status": "ERROR", "title": "SQL review failed"},
		},
	}
	mock.issueStatus = http.StatusBadRequest
	mock.issueResponse = map[string]any{"message": "require issue labels"}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y BOGUS",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	var parsed changeError
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].(*mcpsdk.TextContent).Text), &parsed))
	require.Equal(t, "ISSUE_CREATE_FAILED", parsed.Code)
	require.Contains(t, parsed.Message, "require issue labels")
	require.Equal(t, "check the error and retry", parsed.Suggestion, "CreateIssue refuses no issue for its plan checks")
}

// --- Permission tests ---

func TestChange_PermissionDenied_Sheet(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.sheetStatus = http.StatusForbidden
	mock.sheetResponse = map[string]any{"message": `user does not have permission "bb.sheets.create"`}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "PERMISSION_DENIED")
	require.Contains(t, text, "bb.sheets.create")
	require.NotContains(t, text, "suggestion", "the server's message is the whole answer")
}

// TestChange_PolicyDenialKeepsItsOwnRemedy: an MCP policy refusal already says
// what to do, so it reaches the agent unchanged.
func TestChange_PolicyDenialKeepsItsOwnRemedy(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.sheetStatus = http.StatusForbidden
	mock.sheetResponse = map[string]any{"message": "/bytebase.v1.SheetService/CreateSheet " +
		"is not available to MCP sessions for this request because its SQL contains \"******\". " +
		"Perform this action signed in to the Bytebase console instead"}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "UPDATE users SET name = '******'",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "******", "the refusal's own wording has to reach the agent")
	require.NotContains(t, text, "bb.sheets.create",
		"the agent already holds it; the refusal is not about a permission")
	require.NotContains(t, text, "suggestion", "no advice is better than advice at a dead end")
}

func TestChange_PermissionDenied_Plan(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.planStatus = http.StatusForbidden
	mock.planResponse = map[string]any{"message": `user does not have permission "bb.plans.create"`}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "PERMISSION_DENIED")
	require.Contains(t, text, "bb.plans.create")
	require.Contains(t, text, "sheets/1001") // partialRefs
	require.NotContains(t, text, "suggestion", "the server's message is the whole answer")
}

func TestChange_PermissionDenied_Issue(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueStatus = http.StatusForbidden
	mock.issueResponse = map[string]any{"message": `user does not have permission "bb.issues.create"`}
	s := newChangeTestServer(t, mock)

	result, _, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)
	require.True(t, result.IsError)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "PERMISSION_DENIED")
	require.Contains(t, text, "bb.issues.create")
	require.Contains(t, text, "sheets/1001") // partialRefs
	require.Contains(t, text, "plans/2002")  // partialRefs
	require.NotContains(t, text, "suggestion", "the server's message is the whole answer")
}

// --- Link construction tests ---

func TestChange_Links_Constructed(t *testing.T) {
	mock := newChangeMock(employeeDB())
	mock.issueResponse = defaultIssueResponse("APPROVED")
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database:      "employee_db",
		SQL:           "ALTER TABLE x ADD COLUMN y INT",
		Title:         "Test",
		CreateRollout: true,
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "https://bytebase.example.com/projects/hr-system/issues/3003", output.Links.Issue)
	require.Equal(t, "https://bytebase.example.com/projects/hr-system/plans/2002", output.Links.Plan)
	require.Equal(t, "https://bytebase.example.com/projects/hr-system/rollouts/4004", output.Links.Rollout)
}

func TestChange_Links_UseWorkspaceExternalURL(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)
	s.profile.ExternalURL = ""
	s.store = &testServerStore{
		workspaceID:      "wk-test",
		workspaceProfile: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://workspace.example.com"},
	}

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Equal(t, "https://workspace.example.com/projects/hr-system/issues/3003", output.Links.Issue)
}

func TestChange_Links_RolloutOmitted(t *testing.T) {
	mock := newChangeMock(employeeDB())
	s := newChangeTestServer(t, mock)

	_, structured, err := s.handleChange(testContext(), nil, ChangeInput{
		Database: "employee_db",
		SQL:      "ALTER TABLE x ADD COLUMN y INT",
		Title:    "Test",
	})
	require.NoError(t, err)

	output, ok := structured.(*ChangeOutput)
	require.True(t, ok)
	require.Empty(t, output.Links.Rollout)
}

// TestChangeDescriptionNamesTheMaskPlaceholder pins the one literal the tool
// description shares with the masker. The description teaches the agent which
// string is a placeholder rather than a value; if the masker's substitution
// ever moved, prose spelling the old one out would teach the wrong rule.
func TestChangeDescriptionNamesTheMaskPlaceholder(t *testing.T) {
	require.Contains(t, proposeChangeDescription, masker.DefaultFullMaskSubstitution)
	require.Contains(t, queryDatabaseDescription, masker.DefaultFullMaskSubstitution,
		"the read tool refuses the same literal, so it has to teach the same rule")
}

// --- Rollouts ask first ---

// rolloutAPI is the change API with a rollout service that refuses a request
// the user has not confirmed, as the handler does.
type rolloutAPI struct {
	*changeMock
	required auth.MCPRollout
	// fails is the error a confirmed request ends with, if any.
	fails *connect.Error
	// leftOut is the note on a reply that hides something, if any.
	leftOut string

	mu    sync.Mutex
	filed int
	ran   []auth.MCPConfirmedDecision
}

func (m *rolloutAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "IssueService/CreateIssue") {
		m.mu.Lock()
		m.filed++
		m.mu.Unlock()
	}
	if !strings.Contains(r.URL.Path, "RolloutService/") {
		m.handler().ServeHTTP(w, r)
		return
	}
	decision, ok := auth.MCPConfirmedDecisionFromContext(r.Context())
	if !ok {
		_ = connecthttp.NewErrorWriter().Write(w, r, auth.MCPRolloutConfirmationRequired(&m.required))
		return
	}
	m.mu.Lock()
	m.ran = append(m.ran, decision)
	m.mu.Unlock()
	if m.fails != nil {
		_ = connecthttp.NewErrorWriter().Write(w, r, m.fails)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if m.leftOut != "" {
		w.Header().Set(auth.MCPLeftOutNoteHeader, m.leftOut)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"name": "projects/hr-system/plans/2002/rollout"})
}

func (m *rolloutAPI) decisions() (int, []auth.MCPConfirmedDecision) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.filed, slices.Clone(m.ran)
}

func newRolloutAPI() *rolloutAPI {
	return &rolloutAPI{changeMock: newChangeMock(employeeDB()), required: auth.MCPRollout{
		Title: "Add status column", Environments: []string{"prod"}, DatabaseCount: 1,
		Databases: []string{"instances/prod-pg/databases/employee_db"}, WithoutBackup: 1, StartsNow: true, Digest: []byte("as shown"),
	}}
}

// connectToRolloutServer connects alice, whose client shows no form when user
// is nil.
func connectToRolloutServer(t *testing.T, api http.Handler, user *asker) *mcpsdk.ClientSession {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(newTestServerStore(), profile, revalidationSecret, api)
	require.NoError(t, err)
	s.planCheckPollBudgetOverride = 100 * time.Millisecond
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	var opts *mcpsdk.ClientOptions
	if user != nil {
		opts = &mcpsdk.ClientOptions{ElicitationHandler: user.handle}
	}
	return connectLegacy(t, ts.URL+mcpResourcePath, mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour), opts)
}

func callRolloutTool(t *testing.T, session *mcpsdk.ClientSession, name string, arguments map[string]any) (*mcpsdk.CallToolResult, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: arguments})
	require.NoError(t, err)
	require.NotEmpty(t, result.Content)
	text, ok := result.Content[0].(*mcpsdk.TextContent)
	require.True(t, ok)
	return result, text.Text
}

var proposeWithRollout = map[string]any{
	"database": "employee_db", "sql": "ALTER TABLE users ADD COLUMN status TEXT", "title": "Add status column", "createRollout": true,
}

func TestChange_AsksBeforeItsRolloutRuns(t *testing.T) {
	api := newRolloutAPI()
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	result, text := callRolloutTool(t, connectToRolloutServer(t, api, user), "propose_database_change", proposeWithRollout)
	require.False(t, result.IsError, text)

	asked := user.lastParams(t)
	require.Equal(t, `Roll out plan 2002 of project "hr-system", as alice@example.com?
Runs on 1 database in environment "prod" now.
Nobody approved it. This project does not require approval.
No prior backup on 1 of 1 database.`, asked.Message)
	require.Equal(t, "Plan: \"Add status column\"\ninstances/prod-pg/databases/employee_db", choiceDescription(t, asked))

	filed, ran := api.decisions()
	require.Equal(t, 1, filed, "the answer does not file the change again")
	require.Len(t, ran, 1)
	require.Equal(t, []byte("as shown"), ran[0].Digest)
	require.False(t, ran[0].Unasked)
	require.Contains(t, text, `"rolloutCreated":true`)
	require.Contains(t, text, "projects/hr-system/issues/3003")
}

func TestChange_KeepsTheFiledChangeWhenItsRolloutIsNotConfirmed(t *testing.T) {
	for name, answer := range map[string]*mcpsdk.ElicitResult{
		"declined":          {Action: "decline"},
		"cancelled":         {Action: "cancel"},
		"change it in chat": confirmAnswer(confirmChoiceChange),
	} {
		t.Run(name, func(t *testing.T) {
			api := newRolloutAPI()
			result, text := callRolloutTool(t, connectToRolloutServer(t, api, &asker{answer: answer}), "propose_database_change", proposeWithRollout)
			require.False(t, result.IsError, text)
			require.Equal(t, answer.Action == "accept", strings.Contains(text, "Ask them what to change"), text)
			require.Contains(t, text, `"rolloutCreated":false`)
			require.Contains(t, text, "NOT_CONFIRMED")
			require.Contains(t, text, `"nextAction":"AWAIT_USER_REQUEST"`, "nothing points the agent at another way to run it")
			require.Contains(t, text, "projects/hr-system/issues/3003")
			filed, ran := api.decisions()
			require.Equal(t, 1, filed)
			require.Empty(t, ran)
		})
	}
}

func TestChange_LeavesTheRolloutToAnotherCallAfterTheDatabaseChoice(t *testing.T) {
	api := newRolloutAPI()
	api.databases = append(api.databases, makeDatabase("instances/staging-pg/databases/employee_db", "instances/staging-pg", "projects/hr-system", "POSTGRES", "ds-admin-2"))
	user := &asker{answer: &mcpsdk.ElicitResult{Action: "accept", Content: map[string]any{
		databaseChoiceField: "instances/staging-pg/databases/employee_db (staging-pg, POSTGRES)",
	}}}
	result, text := callRolloutTool(t, connectToRolloutServer(t, api, user), "propose_database_change", proposeWithRollout)
	require.False(t, result.IsError, text)
	require.Equal(t, int32(1), user.asked.Load(), "an older client answers one form per call")
	require.Contains(t, text, "NOT_CONFIRMED")
	require.Contains(t, text, "administer_workspace")
	filed, ran := api.decisions()
	require.Equal(t, 1, filed)
	require.Empty(t, ran)
}

func TestRolloutsRunUnaskedInAClientWithoutForms(t *testing.T) {
	stage := map[string]any{"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []string{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"}}
	for name, call := range map[string]struct {
		tool      string
		arguments map[string]any
		procedure string
	}{
		"propose":    {tool: "propose_database_change", arguments: proposeWithRollout, procedure: v1connect.RolloutServiceCreateRolloutProcedure},
		"call_api":   {tool: "call_api", arguments: map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": stage}, procedure: v1connect.RolloutServiceBatchRunTasksProcedure},
		"administer": {tool: "administer_workspace", arguments: map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": stage}, procedure: v1connect.RolloutServiceBatchRunTasksProcedure},
	} {
		t.Run(name, func(t *testing.T) {
			api := newRolloutAPI()
			result, text := callRolloutTool(t, connectToRolloutServer(t, api, nil), call.tool, call.arguments)
			require.False(t, result.IsError, text)
			_, ran := api.decisions()
			require.Equal(t, []auth.MCPConfirmedDecision{{Procedure: call.procedure, Unasked: true}}, ran)
		})
	}
}

func TestAdministerWorkspaceRollsNothingOutWhereItMayNotShowIt(t *testing.T) {
	api, user := newRolloutAPI(), &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, _, session := connectToGatedServer(t, api, newCustomizedStore(storepb.MCPSetting_Customized_READ_CHANGES), user)
	result, text := callRolloutTool(t, session, "administer_workspace", map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": map[string]any{
		"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []string{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"},
	}})
	require.True(t, result.IsError, text)
	refused := resultToolError(t, result)
	require.Equal(t, "PERMISSION_DENIED", refused.Code)
	require.Contains(t, refused.Message, "nothing ran: ")
	require.Contains(t, refused.Message, "Read plans, rollouts, issues and access grants")
	require.NotContains(t, text, "ListTaskRuns")
	require.Zero(t, user.asked.Load())
	_, ran := api.decisions()
	require.Empty(t, ran)
}

// A rollout can fail before its handler, in it, or after it started something.
func TestARolloutReportsWhatItsFailureMeans(t *testing.T) {
	const link = "https://bb.example.com/projects/hr-system/plans/2002"
	for name, tc := range map[string]struct {
		status int
		header http.Header
		off    []auth.MCPRow
		want   toolError
	}{
		"the gate could not read the policy": {http.StatusServiceUnavailable, http.Header{auth.MCPNotRunHeader: {"true"}}, nil, toolError{Code: "CEILING_UNAVAILABLE", Message: "nothing ran: HTTP 503: broken"}},
		"the handler was unavailable":        {http.StatusServiceUnavailable, nil, nil, toolError{Code: "ROLLOUT_FAILED", Message: "the server failed and may have started some of this, so read the rollout and its task runs before you retry: broken", Suggestion: "see the plan: " + link}},
		"the session ended":                  {http.StatusUnauthorized, nil, nil, toolError{Code: "PERMISSION_DENIED", Message: "nothing ran: HTTP 401: broken"}},
		"the policy refused it":              {http.StatusForbidden, nil, nil, toolError{Code: "PERMISSION_DENIED", Message: "nothing ran: HTTP 403: broken"}},
		"the task runs may not be read":      {http.StatusInternalServerError, nil, []auth.MCPRow{storepb.MCPSetting_Customized_READ_CHANGES}, toolError{Code: "ROLLOUT_FAILED", Message: "the server failed and may have started some of this, so the user checks the plan in the Bytebase console before you retry: broken", Suggestion: "see the plan: " + link}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := connectToGatedServer(t, newRolloutAPI(), newCustomizedStore(tc.off...), nil)
			err := s.failedRollout(withWorkspaceID(context.Background(), "ws-test"), &apiResponse{Status: tc.status, Headers: tc.header, Body: json.RawMessage(`{"message":"broken"}`)}, link, false)
			require.Equal(t, &tc.want, err)
		})
	}
}

// A client that shows no forms is not asked, so its first request may run.
func TestARolloutWithoutAFormMayHaveStarted(t *testing.T) {
	for operation, body := range map[string]map[string]any{
		"RolloutService/CreateRollout": {"parent": "projects/hr-system/plans/2002"},
		"RolloutService/BatchRunTasks": {"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []any{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"}},
	} {
		for _, status := range []int{http.StatusInternalServerError, http.StatusGatewayTimeout} {
			api := newRolloutAPI()
			failing := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/bytebase.v1."+operation {
					api.ServeHTTP(w, r)
					return
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"it failed"}`))
			})
			_, _, session := connectToGatedServer(t, failing, newCustomizedStore(), nil)
			result, text := callRolloutTool(t, session, "administer_workspace", map[string]any{"operationId": operation, "body": body})
			require.True(t, result.IsError, operation)
			require.Contains(t, text, "may have started some of this", "%s: %d", operation, status)
		}
	}
}

// Each step of filing a change is a write of its own, so its failure says whether
// that step may have been saved.
func TestProposeDatabaseChangeSaysWhatAFailedStepLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		header http.Header
		code   string
		says   string
	}{
		"the gate could not read the policy": {http.StatusServiceUnavailable, http.Header{auth.MCPNotRunHeader: {"true"}}, "CEILING_UNAVAILABLE", "did not run"},
		"the handler was unavailable":        {http.StatusServiceUnavailable, nil, "STEP_FAILED", "may have saved this"},
		"the server failed":                  {http.StatusInternalServerError, nil, "STEP_FAILED", "may have saved this"},
		"the server did not answer":          {http.StatusGatewayTimeout, nil, "STEP_FAILED", "may have saved this"},
		"the request is wrong":               {http.StatusBadRequest, nil, "STEP_FAILED", "check the error and retry"},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkAPIResponse(&apiResponse{Status: tc.status, Headers: tc.header, Body: json.RawMessage(`{"message":"broken"}`)}, "create sheets", "bb.sheets.create")
			failed := &changeError{}
			require.NoError(t, json.Unmarshal([]byte(resultText(t, formatChangeStepError(errors.Wrap(err, "failed"), "STEP_FAILED", nil))), failed))
			require.Equal(t, tc.code, failed.Code)
			require.Contains(t, failed.Suggestion, tc.says)
		})
	}
}

func TestGetSchemaBlamesNoDatabaseNameForAServerFailure(t *testing.T) {
	for status, says := range map[int]string{http.StatusGatewayTimeout: "try again later", http.StatusBadRequest: "check the database name", http.StatusInternalServerError: "schema sync failed"} {
		require.Contains(t, resultText(t, formatToolError(translateMetadataError(&apiResponse{Status: status}))), says)
	}
	notRun := resultText(t, formatToolError(translateMetadataError(&apiResponse{Status: http.StatusInternalServerError, Headers: http.Header{auth.MCPNotRunHeader: {"true"}}})))
	require.Contains(t, notRun, "try again later")
	require.NotContains(t, notRun, "sync failed", "the database was not reached")
}

func TestARolloutPassesOnWhatItsReplyLeftOut(t *testing.T) {
	api := newRolloutAPI()
	api.leftOut = "This reply shows only the name of what the request changes."
	result, text := callRolloutTool(t, connectToRolloutServer(t, api, &asker{answer: confirmAnswer(confirmChoiceApply)}), "administer_workspace", map[string]any{
		"operationId": "RolloutService/CreateRollout", "body": map[string]any{"parent": "projects/hr-system/plans/2002"},
	})
	require.False(t, result.IsError, text)
	require.Contains(t, text, api.leftOut)
}

func TestAdministerWorkspaceRunsConfirmedTasks(t *testing.T) {
	arguments := map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": map[string]any{
		"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []string{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"},
	}}
	api := newRolloutAPI()
	session := connectToRolloutServer(t, api, &asker{answer: confirmAnswer(confirmChoiceApply)})
	_, text := callRolloutTool(t, session, "call_api", arguments)
	require.Contains(t, text, "administer_workspace", "call_api names the tool that can ask")
	_, ran := api.decisions()
	require.Empty(t, ran)

	result, text := callRolloutTool(t, session, "administer_workspace", arguments)
	require.False(t, result.IsError, text)
	require.Contains(t, text, "Read RolloutService/ListTaskRuns for what started")
	require.NotContains(t, text, "Started the tasks", "a finished task is skipped, and a scheduled one waits")
	_, ran = api.decisions()
	require.Equal(t, []auth.MCPConfirmedDecision{{
		Procedure: v1connect.RolloutServiceBatchRunTasksProcedure, Resource: "projects/hr-system/plans/2002", Digest: []byte("as shown"),
	}}, ran)

	declined := newRolloutAPI()
	_, text = callRolloutTool(t, connectToRolloutServer(t, declined, &asker{answer: &mcpsdk.ElicitResult{Action: "decline"}}), "administer_workspace", arguments)
	require.Contains(t, text, "nothing ran")
	_, ran = declined.decisions()
	require.Empty(t, ran)

	changed := newRolloutAPI()
	_, text = callRolloutTool(t, connectToRolloutServer(t, changed, &asker{answer: confirmAnswer(confirmChoiceChange)}), "administer_workspace", arguments)
	require.Contains(t, text, "nothing ran. Ask them what to change")
	require.NotContains(t, text, "Do not retry")
	_, ran = changed.decisions()
	require.Empty(t, ran)

	for code, want := range map[connect.Code]string{
		connect.CodeInternal:           "may have started some of this, so read the rollout and its task runs before you retry: broken",
		connect.CodeFailedPrecondition: "nothing ran: broken",
	} {
		failing := newRolloutAPI()
		failing.fails = connect.NewError(code, "broken")
		result, text = callRolloutTool(t, connectToRolloutServer(t, failing, &asker{answer: confirmAnswer(confirmChoiceApply)}), "administer_workspace", arguments)
		require.True(t, result.IsError, text)
		require.Contains(t, text, want)
	}

}

func TestRolloutFormStatesWhatRuns(t *testing.T) {
	alice := withUserEmail(context.Background(), "alice@example.com")
	at := time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC)
	long := strings.Repeat("e", 63)
	for _, tc := range []struct {
		name              string
		plan              string
		rollout           auth.MCPRollout
		message           string
		descriptionStarts string
	}{
		{
			name:    "approved by a person, with backups, scheduled, in two environments",
			rollout: auth.MCPRollout{Environments: []string{"test", "prod"}, DatabaseCount: 3, ApprovedByPerson: true, ApprovalRequired: true, StartsNow: true, RunTime: &at},
			message: "Roll out plan 7 of project \"hr\", as alice@example.com?\n" +
				"Runs on 3 databases in environments \"test\" and \"prod\" at 2026-12-24\n> 10:30 UTC.",
		},
		{
			name:    "a release with no issue where approval is required",
			rollout: auth.MCPRollout{Environments: []string{"prod"}, DatabaseCount: 2, ApprovalRequired: true, NoIssue: true, WithoutBackup: 2},
			message: "Create the rollout of plan 7 of project \"hr\", as alice@example.com?\n" +
				"Lists tasks for 2 databases in environment \"prod\". Nothing runs yet.\n" +
				"Nobody approved it. This project requires approval.\n" +
				"No prior backup on 2 of 2 databases.",
		},
		{
			name:    "an issue that no rule asks to approve",
			rollout: auth.MCPRollout{Environments: []string{"prod"}, DatabaseCount: 1, ApprovalRequired: true, StartsNow: true},
			message: "Roll out plan 7 of project \"hr\", as alice@example.com?\n" +
				"Runs on 1 database in environment \"prod\" now.\n" +
				"Nobody approved it. No approval rule asks for one.",
		},
		{
			name:    "the longest IDs",
			plan:    "projects/" + strings.Repeat("p", 63) + "/plans/1234567",
			rollout: auth.MCPRollout{Environments: []string{long}, DatabaseCount: 1000, ApprovalRequired: true, NoIssue: true, WithoutBackup: 1000, StartsNow: true, RunTime: &at},
			message: "Roll out plan 1234567 of project\n> \"" + strings.Repeat("p", 63) + "\", as alice@example.com?\n" +
				"1000 databases, 1 environment. Nobody approved it, though required.\n> No prior backup on 1000.",
			descriptionStarts: "Starts at 2026-12-24 10:30 UTC.\nEnvironment\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.plan == "" {
				tc.plan = "projects/hr/plans/7"
			}
			form, err := rolloutForm(alice, tc.plan, &tc.rollout)
			require.NoError(t, err)
			require.Equal(t, tc.message, form.message)
			require.True(t, strings.HasPrefix(form.description, tc.descriptionStarts), form.description)
			lines := strings.Split(form.message, "\n")
			require.LessOrEqual(t, len(lines), 4, form.message)
			for _, line := range lines {
				require.LessOrEqual(t, lineColumns(strings.TrimSuffix(line, ", as alice@example.com?")), 70, form.message)
			}
			require.LessOrEqual(t, len(strings.Split(form.description, "\n")), 10)
		})
	}
}

func TestRolloutFormSaysAReleaseCanNoLongerBeApproved(t *testing.T) {
	rollout := auth.MCPRollout{Title: "r1", Environments: []string{"prod"}, ApprovalRequired: true, NoIssue: true}
	rollout.AddDatabase("instances/prod/databases/hr")
	form, err := rolloutForm(context.Background(), "projects/hr/plans/7", &rollout)
	require.NoError(t, err)
	require.Equal(t, "Once created, no issue can approve this plan.\nPlan: \"r1\"\ninstances/prod/databases/hr", form.description)

	none := auth.MCPRollout{Title: "r1", ApprovalRequired: true, NoIssue: true}
	form, err = rolloutForm(context.Background(), "projects/hr/plans/7", &none)
	require.NoError(t, err)
	require.Contains(t, form.message, "It changes no database yet.")
}

func TestRolloutFormListsAsManyDatabasesAsFit(t *testing.T) {
	rollout := auth.MCPRollout{Title: "Add a column", Environments: []string{"prod"}, StartsNow: true, ApprovedByPerson: true}
	for i := range 40 {
		rollout.AddDatabase(fmt.Sprintf("instances/prod/databases/db%d", i))
	}
	form, err := rolloutForm(context.Background(), "projects/hr/plans/7", &rollout)
	require.NoError(t, err)
	rows := strings.Split(form.description, "\n")
	require.Len(t, rows, 10)
	require.Equal(t, `Plan: "Add a column"`, rows[0])
	require.Equal(t, "and 32 more databases", rows[9])
}

func TestRolloutFormRefusesEnvironmentsItHasNoRoomFor(t *testing.T) {
	rollout := auth.MCPRollout{Title: "r1", StartsNow: true, DatabaseCount: 40}
	for i := range 40 {
		rollout.Environments = append(rollout.Environments, fmt.Sprintf("environment-with-a-long-name-%d", i))
	}
	_, err := rolloutForm(context.Background(), "projects/hr/plans/7", &rollout)
	var refusal *toolError
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, "CHANGE_TOO_LONG", refusal.Code)
}

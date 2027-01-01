package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/utils"
)

const (
	reasonMaxLen          = 1000
	planCheckPollBudget   = 10 * time.Second
	planCheckPollInterval = 1 * time.Second
)

// Change types.
const (
	changeTypeMigrate = "MIGRATE"
	changeTypeSDL     = "SDL"
)

// nextAction enum constants.
const (
	nextActionAwaitApproval  = "AWAIT_HUMAN_APPROVAL"
	nextActionCreateRollout  = "CREATE_ROLLOUT"
	nextActionMonitorRollout = "MONITOR_ROLLOUT"
	nextActionWaitPlanCheck  = "WAIT_PLAN_CHECK"
	nextActionFixSQLRetry    = "FIX_SQL_AND_RETRY"
	nextActionAwaitUser      = "AWAIT_USER_REQUEST"
)

// rolloutDeferredReason enum constants.
const (
	rolloutNotRequested        = "NOT_REQUESTED"
	rolloutApprovalPending     = "APPROVAL_PENDING"
	rolloutApprovalRejected    = "APPROVAL_REJECTED"
	rolloutPlanCheckPending    = "PLAN_CHECK_PENDING"
	rolloutPlanCheckError      = "PLAN_CHECK_ERROR"
	rolloutPlanCheckUnreadable = "PLAN_CHECK_UNREADABLE"
	rolloutCreateFailed        = "ROLLOUT_CREATE_FAILED"
	rolloutNotConfirmed        = "NOT_CONFIRMED"
	rolloutNotAllowed          = "ROLLOUT_NOT_ALLOWED"
)

// planChecks.status enum constants.
const (
	planCheckDone    = "DONE"
	planCheckRunning = "RUNNING"
	planCheckFailed  = "FAILED"
	// planCheckUnreadable is for a caller who may not read the results.
	planCheckUnreadable = "UNREADABLE"
)

// ChangeInput is the input for the propose_database_change tool.
type ChangeInput struct {
	Database      string `json:"database"`
	SQL           string `json:"sql"`
	Title         string `json:"title"`
	Instance      string `json:"instance,omitempty"`
	Project       string `json:"project,omitempty"`
	ChangeType    string `json:"changeType,omitempty"`
	CreateRollout bool   `json:"createRollout,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// ChangeOutput is the output for the propose_database_change tool.
type ChangeOutput struct {
	Database              string         `json:"database"`
	Project               string         `json:"project"`
	ResolvedChangeType    string         `json:"resolvedChangeType"`
	TargetCount           int            `json:"targetCount"`
	Sheet                 string         `json:"sheet"`
	Plan                  string         `json:"plan"`
	PlanChecks            *PlanCheckInfo `json:"planChecks,omitempty"`
	Issue                 string         `json:"issue"`
	RolloutCreated        bool           `json:"rolloutCreated"`
	Rollout               string         `json:"rollout,omitempty"`
	RolloutDeferredReason string         `json:"rolloutDeferredReason,omitempty"`
	NextAction            string         `json:"nextAction"`
	Links                 ChangeLinks    `json:"links"`
}

// PlanCheckInfo holds plan check status and results.
type PlanCheckInfo struct {
	Status       string            `json:"status"`
	Summary      *PlanCheckSummary `json:"summary,omitempty"`
	Results      []PlanCheckResult `json:"results,omitempty"`
	PlanCheckRun string            `json:"planCheckRun,omitempty"`
	// Reason is why the results could not be read.
	Reason string `json:"reason,omitempty"`
}

// PlanCheckSummary holds error/warning counts.
type PlanCheckSummary struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
}

// PlanCheckResult holds a single plan check result.
type PlanCheckResult struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// ChangeLinks holds URLs for created resources.
type ChangeLinks struct {
	Issue   string `json:"issue"`
	Plan    string `json:"plan"`
	Rollout string `json:"rollout,omitempty"`
}

// changeError is a structured error with partial refs for the change tool.
type changeError struct {
	Code        string            `json:"code"`
	Message     string            `json:"message"`
	Suggestion  string            `json:"suggestion,omitempty"`
	PartialRefs map[string]string `json:"partialRefs,omitempty"`
}

func (e *changeError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// singleDatabaseLimit is shared with the server instructions, so the two
// cannot state different limits.
const singleDatabaseLimit = "It changes one database per call. For several databases in one plan, " +
	"ask the user to use the Bytebase console or GitOps."

// proposeChangeDescription is the description for the propose_database_change tool.
const proposeChangeDescription = `Run DDL/DML changes (ALTER TABLE, CREATE TABLE, INSERT, UPDATE, migrations) against a Bytebase database.

This is the primary tool for making database changes. Use this instead of manually calling CreateSheet/CreatePlan/CreateIssue via call_api.

Provide plain SQL — the tool handles database resolution, sheet creation, plan creation with automatic plan checks, and issue creation in one call. Optionally creates a rollout.

| Parameter     | Required | Description |
|---------------|----------|-------------|
| database      | Yes      | Database name or substring, or its full name (e.g., "instances/prod/databases/employee_db"), which matches only that database |
| sql           | Yes      | SQL statement(s) in plain text (NOT base64) |
| title         | Yes      | Title for the issue/plan |
| instance      | No       | Workspace instance ID/name, or the full canonical name for a project instance |
| project       | No       | Project name or ID to narrow resolution |
| changeType    | No       | "MIGRATE" (default) or "SDL" |
| createRollout | No       | If true, attempts rollout creation after issue |
| reason        | No       | Context or ticket reference (max 1000 chars) |

**Examples:**
propose_database_change(database="app", sql="ALTER TABLE users ADD COLUMN status VARCHAR(20)", title="Add status column")
propose_database_change(database="app", sql="UPDATE orders SET status='shipped' WHERE id=42", title="Ship order 42", createRollout=true)

**Notes:**
- ` + singleDatabaseLimit + `
- Plan checks run automatically; results included in response when available.
- Requires bb.sheets.create, bb.plans.create, bb.issues.create permissions.
- If createRollout=true but policy gates aren't satisfied, returns success with rolloutCreated=false and a reason.
- With createRollout=true, the user confirms the rollout in a form. If they decline, the change stays filed and is not rolled out.
- nextAction AWAIT_HUMAN_APPROVAL means the issue waits for its approvers. If the user is one of them and the MCP access policy allows approving issues, decide_issue asks them to confirm in this client and then approves; otherwise share links.issue with an approver.
- nextAction AWAIT_USER_REQUEST means the user did not confirm the rollout, or its plan check results could not be read. Share links.plan, and do not roll it out unless they ask.
- rolloutDeferredReason ROLLOUT_NOT_ALLOWED means the MCP access policy does not allow this session to roll out, even if the user asks. Share links.plan: the user can roll it out in the Bytebase console, or ask an admin to allow it under ` + auth.MCPCeilingLocation + `.
- Masked data: a masked column reads back as "******". That is a placeholder, not a value anything holds. Any change containing it is refused, because writing it back would overwrite the real value. Ask a human to make the change in the Bytebase console instead.
`

func (s *Server) registerChangeTool() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "propose_database_change",
		Description: proposeChangeDescription,
	}, s.handleChange)
}

func (s *Server) handleChange(ctx context.Context, req *mcp.CallToolRequest, input ChangeInput) (*mcp.CallToolResult, any, error) {
	if result, output := s.answeredProposal(ctx, req); result != nil {
		return result, output, nil
	}

	// Step 1: Validate input.
	if input.Database == "" {
		return nil, nil, errors.New("database is required")
	}
	if input.SQL == "" {
		return nil, nil, errors.New("sql is required")
	}
	if input.Title == "" {
		return nil, nil, errors.New("title is required")
	}

	changeType := input.ChangeType
	if changeType == "" {
		changeType = changeTypeMigrate
	}
	if changeType != changeTypeMigrate && changeType != changeTypeSDL {
		return formatToolError(&toolError{
			Code:       "INVALID_ARGUMENT",
			Message:    fmt.Sprintf("invalid changeType %q", changeType),
			Suggestion: "allowed values: MIGRATE, SDL",
		}), nil, nil
	}

	var warnings []string
	reason := input.Reason
	runes := []rune(reason)
	if len(runes) > reasonMaxLen {
		reason = string(runes[:reasonMaxLen-3]) + "..."
		warnings = append(warnings, "reason truncated to 1000 chars")
	}

	// Step 2: Resolve database.
	resolved, resolveResult := s.resolveTarget(ctx, req, input.Database, input.Instance, input.Project, v1connect.SheetServiceCreateSheetProcedure, storepb.MCPSetting_Customized_PROPOSE_CHANGES)
	if resolveResult != nil {
		return resolveResult, nil, nil
	}

	// Step 3: Use project from resolved database.
	// When input.Project is set, the resolver already filtered by it.
	project := resolved.project

	// Steps 4-7: Create the sheet, the plan and the issue.
	filed, failed := s.fileChange(ctx, project, resolved.resourceName, input.SQL, input.Title, reason)
	if failed != nil {
		return failed, nil, nil
	}
	sheetName, planName, planChecks, issueName, approvalStatus := filed.sheet, filed.plan, filed.planChecks, filed.issue, filed.approvalStatus

	// Step 8: Determine nextAction from approvalStatus.
	nextAction := deriveNextAction(approvalStatus)

	// Step 9: Conditionally create rollout.
	output := &ChangeOutput{
		Database:           resolved.resourceName,
		Project:            project,
		ResolvedChangeType: changeType,
		TargetCount:        1,
		Sheet:              sheetName,
		Plan:               planName,
		PlanChecks:         planChecks,
		Issue:              issueName,
		NextAction:         nextAction,
	}
	if planChecks != nil && planChecks.Status == planCheckUnreadable {
		warnings = append(warnings, "the plan check results could not be read: "+planChecks.Reason)
		if output.NextAction == nextActionCreateRollout {
			output.NextAction = nextActionAwaitUser
		}
	}
	switch {
	case !input.CreateRollout:
		output.RolloutDeferredReason = rolloutNotRequested
	case planChecks != nil && planChecks.Status == planCheckRunning:
		output.RolloutDeferredReason = rolloutPlanCheckPending
		output.NextAction = nextActionWaitPlanCheck
	case planChecks != nil && planChecks.Status == planCheckUnreadable:
		output.RolloutDeferredReason = rolloutPlanCheckUnreadable
	case planChecksHaveErrors(planChecks):
		output.RolloutDeferredReason = rolloutPlanCheckError
		output.NextAction = nextActionFixSQLRetry
	case approvalStatus == "PENDING" || approvalStatus == "CHECKING":
		output.RolloutDeferredReason = rolloutApprovalPending
		output.NextAction = nextActionAwaitApproval
	case approvalStatus == "REJECTED":
		output.RolloutDeferredReason = rolloutApprovalRejected
		output.NextAction = nextActionFixSQLRetry
	default:
		if result := s.rollOutProposal(ctx, req, output, &warnings); result != nil {
			return result, nil, nil
		}
	}

	result, structured := s.changeResult(ctx, output, warnings)
	return result, structured, nil
}

// rollOutProposal creates the rollout of the change just filed, and records in
// output how that went. It returns the form when the user confirms it first.
func (s *Server) rollOutProposal(ctx context.Context, req *mcp.CallToolRequest, output *ChangeOutput, warnings *[]string) *mcp.CallToolResult {
	failed := func(err error) {
		output.RolloutDeferredReason = rolloutCreateFailed
		*warnings = append(*warnings, fmt.Sprintf("rollout creation failed: %s", err.Error()))
	}
	resp, required, err := s.startRollout(ctx, req, proposedRollout(output.Plan, ""))
	if err != nil {
		failed(errors.Wrap(err, "create rollouts request failed"))
		return nil
	}
	if required == nil {
		rollout, err := s.createdRollout(ctx, resp, output.Plan)
		if err != nil {
			failed(err)
			return nil
		}
		output.RolloutCreated, output.Rollout = true, rollout
		output.NextAction = nextActionMonitorRollout
		return nil
	}
	// An older client answers one form per call.
	if _, answered := elicitedDatabaseChoice(req); answered {
		output.RolloutDeferredReason = rolloutNotConfirmed
		warning := "the rollout needs the user's confirmation, and this call already asked which database to use"
		if ask, ok := s.askAboutRolloutStep(ctx, output.Plan); ok {
			warning += ": " + ask + " to ask"
		}
		*warnings = append(*warnings, warning)
		return nil
	}
	result, err := s.askToRollOutProposal(ctx, &filedProposal{Output: output, Warnings: *warnings}, required)
	if err != nil {
		failed(err)
		return nil
	}
	return result
}

// changeResult reports output with its console links. A session that may not roll
// out hears it whatever the change waits for, so the agent promises no rollout.
func (s *Server) changeResult(ctx context.Context, output *ChangeOutput, warnings []string) (*mcp.CallToolResult, *ChangeOutput) {
	if !output.RolloutCreated && output.NextAction != nextActionFixSQLRetry {
		// A rollout that starts something also shows the change it runs.
		row, allowed := storepb.MCPSetting_Customized_ROLL_OUT_CHANGES, true
		var err error
		for _, needed := range auth.MCPStepCreateRollout.Rows() {
			if allowed, err = s.rowAllowed(ctx, needed); !allowed {
				row = needed
				break
			}
		}
		if !allowed && output.NextAction == nextActionCreateRollout {
			output.NextAction = nextActionAwaitUser
		}
		if err == nil && !allowed {
			// A failed attempt already left the refusal in warnings.
			if output.RolloutDeferredReason != rolloutCreateFailed {
				warnings = append(slices.Clone(warnings), fmt.Sprintf(
					"rolling the change out uses %q, which this workspace's MCP access policy does not allow: the user can roll it out in the Bytebase console", auth.MCPRowLabel(row)))
			}
			output.RolloutDeferredReason = rolloutNotAllowed
		}
	}
	externalURL, _ := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, getWorkspaceID(ctx))
	output.Links = ChangeLinks{
		Issue: buildResourceURL(externalURL, output.Issue),
		Plan:  buildResourceURL(externalURL, output.Plan),
	}
	if output.RolloutCreated {
		output.Links.Rollout = buildResourceURL(externalURL, output.Rollout)
	}
	return textResult(formatChangeOutput(output, warnings)), output
}

type filedChange struct {
	sheet          string
	plan           string
	planChecks     *PlanCheckInfo
	issue          string
	approvalStatus string
}

// fileChange files sql against database as a change issue: a sheet, a plan
// whose checks run within the poll budget, and the issue. A step that fails
// returns its error result, which names what the steps before it created.
func (s *Server) fileChange(ctx context.Context, project, database, sql, title, reason string) (*filedChange, *mcp.CallToolResult) {
	sheetName, err := s.createSheet(ctx, project, sql)
	if err != nil {
		return nil, formatChangeStepError(err, "SHEET_CREATE_FAILED", nil)
	}
	planName, err := s.createPlan(ctx, project, title, database, sheetName)
	if err != nil {
		return nil, formatChangeStepError(err, "PLAN_CREATE_FAILED", map[string]string{"sheet": sheetName})
	}
	planChecks := s.runPlanChecks(ctx, planName)
	issueName, approvalStatus, err := s.createIssue(ctx, project, title, planName, reason)
	if err != nil {
		return nil, formatChangeStepError(err, "ISSUE_CREATE_FAILED", map[string]string{"sheet": sheetName, "plan": planName})
	}
	return &filedChange{sheet: sheetName, plan: planName, planChecks: planChecks, issue: issueName, approvalStatus: approvalStatus}, nil
}

// createSheet creates a sheet with base64-encoded SQL content.
func (s *Server) createSheet(ctx context.Context, project, sql string) (string, error) {
	return s.callAPI(ctx, "/bytebase.v1.SheetService/CreateSheet", "create sheets", "bb.sheets.create", map[string]any{
		"parent": project,
		"sheet": map[string]any{
			"content": base64.StdEncoding.EncodeToString([]byte(sql)),
		},
	})
}

// createPlan creates a plan with a single changeDatabaseConfig spec.
func (s *Server) createPlan(ctx context.Context, project, title, target, sheet string) (string, error) {
	return s.callAPI(ctx, "/bytebase.v1.PlanService/CreatePlan", "create plans", "bb.plans.create", map[string]any{
		"parent": project,
		"plan": map[string]any{
			"title": title,
			"specs": []map[string]any{
				{
					"id": "spec-1",
					"changeDatabaseConfig": map[string]any{
						"targets": []string{target},
						"sheet":   sheet,
					},
				},
			},
		},
	})
}

// planCheckBudget returns the effective poll budget, allowing tests to override.
func (s *Server) planCheckBudget() time.Duration {
	if s.planCheckPollBudgetOverride > 0 {
		return s.planCheckPollBudgetOverride
	}
	return planCheckPollBudget
}

// runPlanChecks triggers plan checks and polls for results within the poll budget.
func (s *Server) runPlanChecks(ctx context.Context, planName string) *PlanCheckInfo {
	checkRunName := planName + "/planCheckRun"

	// Trigger plan checks. If this fails, still poll — CreatePlan already
	// initializes plan checks server-side, so they may be running regardless.
	_, _ = s.apiRequest(ctx, "/bytebase.v1.PlanService/RunPlanChecks", map[string]any{
		"name": planName,
	})

	unreadable, err := s.whyRowOff(ctx, v1connect.PlanServiceGetPlanCheckRunProcedure, storepb.MCPSetting_Customized_READ_CHANGES)
	if err != nil {
		unreadable = err.Error()
	}
	if unreadable != "" {
		return &PlanCheckInfo{Status: planCheckUnreadable, PlanCheckRun: checkRunName, Reason: unreadable}
	}

	pendingResult := &PlanCheckInfo{
		Status:       planCheckRunning,
		PlanCheckRun: checkRunName,
	}

	// Poll for results. Transient errors (404 before row visible, brief 500)
	// are retried within the budget rather than bailing immediately.
	deadline := time.Now().Add(s.planCheckBudget())
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return pendingResult
		}

		pollResp, err := s.apiRequest(ctx, "/bytebase.v1.PlanService/GetPlanCheckRun", map[string]any{
			"name": checkRunName,
		})
		if err == nil && pollResp.Status == http.StatusForbidden {
			return &PlanCheckInfo{Status: planCheckUnreadable, PlanCheckRun: checkRunName, Reason: parseError(pollResp.Body)}
		}
		if err != nil || pollResp.Status >= 400 {
			time.Sleep(planCheckPollInterval)
			continue
		}

		var checkRun planCheckRunResponse
		if err := json.Unmarshal(pollResp.Body, &checkRun); err != nil {
			time.Sleep(planCheckPollInterval)
			continue
		}

		switch checkRun.Status {
		case "DONE":
			return buildPlanCheckInfo(checkRun)
		case "FAILED", "CANCELED":
			return &PlanCheckInfo{Status: planCheckFailed}
		default:
			// RUNNING or unknown — keep polling.
		}

		time.Sleep(planCheckPollInterval)
	}

	// Budget exhausted.
	return pendingResult
}

// planCheckRunResponse mirrors the PlanCheckRun proto response.
type planCheckRunResponse struct {
	Status  string                   `json:"status"`
	Results []planCheckResultMessage `json:"results"`
}

// planCheckResultMessage mirrors a single result in PlanCheckRun.
type planCheckResultMessage struct {
	Status  string `json:"status"` // SUCCESS, WARNING, ERROR
	Title   string `json:"title"`
	Content string `json:"content"`
}

// buildPlanCheckInfo converts a completed plan check run into PlanCheckInfo.
func buildPlanCheckInfo(run planCheckRunResponse) *PlanCheckInfo {
	info := &PlanCheckInfo{
		Status:  planCheckDone,
		Summary: &PlanCheckSummary{},
	}
	for _, r := range run.Results {
		msg := r.Title
		if msg == "" {
			msg = r.Content
		}
		switch r.Status {
		case "ERROR":
			info.Summary.Error++
			info.Results = append(info.Results, PlanCheckResult{Type: "ERROR", Message: msg})
		case "WARNING":
			info.Summary.Warning++
			info.Results = append(info.Results, PlanCheckResult{Type: "WARNING", Message: msg})
		default:
			// SUCCESS and other statuses are not included in the output.
		}
	}
	return info
}

// createIssue creates an issue linked to a plan.
func (s *Server) createIssue(ctx context.Context, project, title, planName, description string) (string, string, error) {
	issue := map[string]any{
		"title": title,
		"type":  "DATABASE_CHANGE",
		"plan":  planName,
	}
	if description != "" {
		issue["description"] = description
	}
	body := map[string]any{
		"parent": project,
		"issue":  issue,
	}

	resp, err := s.apiRequest(ctx, "/bytebase.v1.IssueService/CreateIssue", body)
	if err != nil {
		return "", "", errors.Wrap(err, "issue creation request failed")
	}
	if err := checkAPIResponse(resp, "create issues", "bb.issues.create"); err != nil {
		return "", "", err
	}

	var result struct {
		Name           string `json:"name"`
		ApprovalStatus string `json:"approvalStatus"`
	}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return "", "", errors.Wrap(err, "failed to parse CreateIssue response")
	}
	return result.Name, result.ApprovalStatus, nil
}

// createRollout creates the rollout that the user confirmed.
func (s *Server) createRollout(ctx context.Context, run *rolloutRun) (string, error) {
	resp, err := s.apiRequest(ctx, run.procedure, run.body)
	if err != nil {
		return "", errors.Wrap(err, "create rollouts request failed")
	}
	return s.createdRollout(ctx, resp, run.plan)
}

func (s *Server) createdRollout(ctx context.Context, resp *apiResponse, plan string) (string, error) {
	if resp.Status >= http.StatusBadRequest {
		return "", s.failedRollout(ctx, resp, s.consoleLink(ctx, plan), false)
	}
	return resourceNameIn(resp, "create rollouts", "bb.rollouts.create")
}

// deriveNextAction maps approvalStatus to the next agent action.
func deriveNextAction(approvalStatus string) string {
	switch approvalStatus {
	case "APPROVED", "SKIPPED":
		return nextActionCreateRollout
	case "REJECTED":
		return nextActionFixSQLRetry
	default: // PENDING, CHECKING, or unknown
		return nextActionAwaitApproval
	}
}

// planChecksHaveErrors returns true if plan checks completed with errors or failed.
func planChecksHaveErrors(info *PlanCheckInfo) bool {
	if info == nil {
		return false
	}
	if info.Status == planCheckFailed {
		return true
	}
	if info.Status == planCheckDone && info.Summary != nil && info.Summary.Error > 0 {
		return true
	}
	return false
}

// consoleLink returns the console URL of a resource, under the workspace's
// external URL.
func (s *Server) consoleLink(ctx context.Context, resourceName string) string {
	externalURL, _ := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, getWorkspaceID(ctx))
	return buildResourceURL(externalURL, resourceName)
}

// buildResourceURL constructs a URL from externalURL and resource name.
func buildResourceURL(externalURL, resourceName string) string {
	if externalURL == "" {
		return resourceName
	}
	return strings.TrimSuffix(externalURL, "/") + "/" + resourceName
}

// formatChangeOutput produces a text header + JSON body.
func formatChangeOutput(output *ChangeOutput, warnings []string) string {
	var sb strings.Builder

	for _, w := range warnings {
		fmt.Fprintf(&sb, "Note: %s\n", w)
	}

	fmt.Fprintf(&sb, "Database: %s\n", output.Database)
	fmt.Fprintf(&sb, "Project: %s\n", output.Project)
	fmt.Fprintf(&sb, "Change: %s | Target count: %d\n", output.ResolvedChangeType, output.TargetCount)
	fmt.Fprintf(&sb, "Issue: %s | Next action: %s\n", output.Issue, output.NextAction)

	if output.RolloutCreated {
		fmt.Fprintf(&sb, "Rollout: %s (created)\n", output.Rollout)
	} else if output.RolloutDeferredReason != "" {
		fmt.Fprintf(&sb, "Rollout: deferred (%s)\n", output.RolloutDeferredReason)
	}

	sb.WriteString("\n")
	jsonBytes, _ := json.Marshal(output)
	sb.Write(jsonBytes)

	return sb.String()
}

// callAPI calls an API endpoint, checks the response, and extracts the resource name.
// Handles permission errors, HTTP errors, and JSON parsing in one place.
func (s *Server) callAPI(ctx context.Context, path, operation, permission string, body map[string]any) (string, error) {
	resp, err := s.apiRequest(ctx, path, body)
	if err != nil {
		return "", errors.Wrapf(err, "%s request failed", operation)
	}
	return resourceNameIn(resp, operation, permission)
}

func resourceNameIn(resp *apiResponse, operation, permission string) (string, error) {
	if err := checkAPIResponse(resp, operation, permission); err != nil {
		return "", err
	}
	var result struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return "", errors.Wrapf(err, "failed to parse %s response", operation)
	}
	return result.Name, nil
}

// checkAPIResponse checks an API response for permission or general errors.
// Returns nil if the response is OK, or a structured error otherwise.
func checkAPIResponse(resp *apiResponse, operation, permission string) error {
	if resp.Status == http.StatusForbidden || resp.Status == http.StatusUnauthorized {
		// The server's message goes alone. A 403 is not always a missing
		// permission (a plan feature, the MCP ceiling, the request's own shape),
		// and the ACL refusal names the permission itself.
		message := parseError(resp.Body)
		if message == "" {
			message = fmt.Sprintf("you don't have permission to %s, which requires %s", operation, permission)
		}
		return &toolError{Code: "PERMISSION_DENIED", Message: message}
	}
	if resp.Status >= 400 {
		refused := resp.refused()
		refused.reason = operation + " failed: " + refused.reason
		return refused
	}
	return nil
}

// formatChangeError formats a changeError into an MCP error result.
func formatChangeError(err *changeError) *mcp.CallToolResult {
	jsonBytes, _ := json.MarshalIndent(err, "", "  ")
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
		IsError: true,
	}
}

// formatChangeStepError formats a step failure into an MCP error result.
// It detects permission errors and wraps them appropriately.
func formatChangeStepError(err error, defaultCode string, partialRefs map[string]string) *mcp.CallToolResult {
	var te *toolError
	if errors.As(err, &te) && te.Code == "PERMISSION_DENIED" {
		return formatChangeError(&changeError{
			Code:        "PERMISSION_DENIED",
			Message:     te.Message,
			PartialRefs: partialRefs,
		})
	}
	suggestion := "check the error and retry"
	// A failure, unlike a refusal, can follow a write that was saved.
	if refused := (*apiRefusal)(nil); errors.As(err, &refused) && refused.notRun {
		defaultCode, suggestion = "CEILING_UNAVAILABLE", "this step did not run, so retry it later"
	} else if refused != nil && refused.status >= http.StatusInternalServerError {
		suggestion = "the server failed and may have saved this, " + checkSaved
	}
	return formatChangeError(&changeError{
		Code:        defaultCode,
		Message:     err.Error(),
		Suggestion:  suggestion,
		PartialRefs: partialRefs,
	})
}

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
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// rolloutRun is a request to create a rollout or run its tasks. The handler
// decides whether it asks, and says what the form shows.
type rolloutRun struct {
	procedure string
	plan      string
	body      any
	// request is body as the project check reads it, set before that check.
	request proto.Message
	// filed is, for propose_database_change, what it filed before it asked.
	filed string
}

func (r *rolloutRun) confirmedProcedure() string { return r.procedure }

// confirmedResource names the plan, and with it what was filed, so the request
// state signs both.
func (r *rolloutRun) confirmedResource() string {
	if r.filed == "" {
		return r.plan
	}
	return r.plan + "\x00" + r.filed
}

func (*rolloutRun) actions() []auth.MCPAction {
	return []auth.MCPAction{auth.MCPActionRollOutChanges}
}

func (r *rolloutRun) confirmedRequest() proto.Message { return r.request }

func isRolloutProcedure(procedure string) bool {
	return procedure == v1connect.RolloutServiceCreateRolloutProcedure || procedure == v1connect.RolloutServiceBatchRunTasksProcedure
}

// unaskedRolloutContext marks a rollout from a client that can show no form.
// It runs, since refusing it would push the agent to query_database, which runs
// the same SQL with no review.
func unaskedRolloutContext(ctx context.Context, procedure string) context.Context {
	return auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{Procedure: procedure, Unasked: true})
}

// startRollout sends run, and returns the form instead when the handler wants
// the user to confirm it first.
func (s *Server) startRollout(ctx context.Context, req *mcp.CallToolRequest, run *rolloutRun) (*apiResponse, *auth.MCPRollout, error) {
	if !canShowConfirmation(req) {
		ctx = unaskedRolloutContext(ctx, run.procedure)
	}
	resp, err := s.apiRequest(ctx, run.procedure, run.body)
	if err != nil {
		return nil, nil, err
	}
	if resp.Status >= http.StatusBadRequest {
		if info := confirmationInfoIn(resp.Body); info != nil {
			return resp, auth.MCPRolloutFromErrorInfo(info), nil
		}
	}
	return resp, nil, nil
}

// rolloutAnswer is what the user's answer to a rollout's form means: the context
// that carries their confirmation, or why nothing runs.
type rolloutAnswer struct {
	confirmed context.Context
	why       string
	// revise is set when the user wants something changed first, and expired when
	// they confirmed too late.
	revise, expired bool
}

// answeredRollout reads the answer to run's form. It returns nil when the call
// answers no form this server signed for run.
func (s *Server) answeredRollout(ctx context.Context, run *rolloutRun, response mcp.InputResponse, state string) *rolloutAnswer {
	digest, askedAt, signed := s.verifyConfirmationState(ctx, run, state)
	if !signed {
		return nil
	}
	if choice, why := confirmationOutcome(response); choice != confirmChoiceApply {
		return &rolloutAnswer{why: why, revise: choice == confirmChoiceChange}
	}
	if time.Since(askedAt) > confirmationLifetime {
		return &rolloutAnswer{why: fmt.Sprintf("the user was asked more than %d minutes ago", int(confirmationLifetime.Minutes())), expired: true}
	}
	return &rolloutAnswer{confirmed: auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{Procedure: run.procedure, Resource: run.plan, Digest: digest})}
}

func (s *Server) askToRollOut(ctx context.Context, run *rolloutRun, rollout *auth.MCPRollout) (*mcp.CallToolResult, error) {
	form, err := rolloutForm(ctx, run.plan, rollout)
	if err != nil {
		return nil, err
	}
	action := "Roll out"
	if !rollout.StartsNow {
		action = "Create rollout"
	}
	return s.askWithForm(ctx, run, rollout.Digest, form.message, confirmChoice{action: action, description: form.description}.schema()), nil
}

// rolloutForm states a rollout in the first layout that fits a message. The
// tighter ones move the start time, then the environments, under the choice.
func rolloutForm(ctx context.Context, plan string, r *auth.MCPRollout) (*adminForm, error) {
	projectID, planUID, err := common.GetProjectIDPlanID(plan)
	if err != nil {
		return nil, err
	}
	verb := "Roll out"
	if !r.StartsNow {
		verb = "Create the rollout of"
	}
	question := fmt.Sprintf("%s plan %d of project %q", verb, planUID, projectID)
	databases := countNoun(r.DatabaseCount, "database")

	when, start := "now", ""
	switch {
	case !r.StartsNow:
		start = "Nothing runs yet."
	case r.RunTime != nil:
		when = "at " + r.RunTime.UTC().Format("2006-01-02 15:04 MST")
		start = "Starts " + when + "."
	default:
	}
	var quoted []string
	for _, environment := range r.Environments {
		quoted = append(quoted, fmt.Sprintf("%q", environment))
	}
	noun := "environment "
	if len(quoted) > 1 {
		noun = "environments "
	}
	in := noun + andList(quoted)
	where := fmt.Sprintf("Runs on %s in %s %s.", databases, in, when)
	if !r.StartsNow {
		where = fmt.Sprintf("Lists tasks for %s in %s. Nothing runs yet.", databases, in)
	}
	if r.DatabaseCount == 0 {
		where = "It changes no database yet."
	}
	var final string
	if r.ApprovalRequired && r.NoIssue && !r.StartsNow {
		final = "Once created, no issue can approve this plan."
	}

	var facts, short []string
	if !r.ApprovedByPerson {
		facts = append(facts, "Nobody approved it. "+approvalRule(r))
		if r.ApprovalRequired && r.NoIssue {
			short = append(short, "Nobody approved it, though required.")
		} else {
			short = append(short, "Nobody approved it.")
		}
	}
	if r.WithoutBackup > 0 {
		facts = append(facts, fmt.Sprintf("No prior backup on %d of %s.", r.WithoutBackup, databases))
		short = append(short, fmt.Sprintf("No prior backup on %d.", r.WithoutBackup))
	}
	compact := func(count string) string { return strings.Join(append([]string{count + "."}, short...), " ") }

	for _, layout := range []struct{ lines, under []string }{
		{lines: append([]string{where}, facts...), under: []string{final}},
		{lines: []string{capitalize(in) + ":", compact(databases)}, under: []string{final, start}},
		{lines: []string{compact(databases + ", " + countNoun(len(quoted), "environment"))}, under: []string{final, start, capitalize(in)}},
	} {
		var changes []formChange
		for _, line := range layout.lines {
			changes = append(changes, formChange{text: line})
		}
		description, fits := rolloutDescription(r, layout.under)
		if !fits {
			continue
		}
		if form, _ := fitLayout(ctx, formLayout{question: question, changes: changes, description: description}); form != nil {
			return form, nil
		}
	}
	return nil, &toolError{
		Code:       "CHANGE_TOO_LONG",
		Message:    "the confirmation form has no room to name this rollout's environments, so nothing ran",
		Suggestion: "roll it out one environment at a time",
	}
}

// approvalRule says whether the project requires the approval nobody gave.
func approvalRule(r *auth.MCPRollout) string {
	switch {
	case !r.ApprovalRequired:
		return "This project does not require approval."
	case r.NoIssue:
		return "This project requires approval."
	default:
		return "No approval rule asks for one."
	}
}

// rolloutDescription lists under the choice what the message leaves out, the
// plan's title, and as many databases as the rows left hold. It reports whether
// the rest fits.
func rolloutDescription(r *auth.MCPRollout, under []string) (string, bool) {
	var rows []string
	for _, line := range under {
		if line != "" {
			rows = append(rows, wrapLine(line, descriptionLineWidth)...)
		}
	}
	title := wrapLine(fmt.Sprintf("Plan: %q", r.Title), descriptionLineWidth)
	rows = append(rows, title[:min(len(title), 2)]...)
	named := 0
	for _, database := range r.Databases {
		lines := wrapLine(database, descriptionLineWidth)
		left := descriptionLines - len(rows)
		if named+1 < r.DatabaseCount {
			left--
		}
		if len(lines) > left {
			break
		}
		rows = append(rows, lines...)
		named++
	}
	if more := r.DatabaseCount - named; more > 0 {
		rows = append(rows, fmt.Sprintf("and %s", countNoun(more, "more database")))
	}
	return strings.Join(rows, "\n"), len(rows) <= descriptionLines
}

func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// rolloutPlan names the plan a request rolls out.
func rolloutPlan(procedure string, body map[string]any) (string, error) {
	parent, ok := body["parent"].(string)
	projectID, planUID, _, err := common.GetProjectIDPlanIDMaybeStageID(parent)
	if procedure == v1connect.RolloutServiceCreateRolloutProcedure {
		projectID, planUID, err = common.GetProjectIDPlanID(parent)
	}
	if !ok || err != nil {
		return "", &toolError{Code: "INVALID_REQUEST", Message: "parent does not name a plan", Suggestion: "send the operation's body as search_api describes it"}
	}
	return common.FormatPlan(projectID, planUID), nil
}

func unaskedRollout(link string) unaskedWrite {
	return unaskedWrite{tool: "administer_workspace", notDone: "nothing ran", inConsole: "roll it out signed in to the Bytebase console: " + link}
}

// failedRollout reports a rollout that the server answered with an error. onlyAsked
// is set for a request that the server runs in no case before the user confirms.
func (s *Server) failedRollout(ctx context.Context, resp *apiResponse, link string, onlyAsked bool) error {
	unasked := unaskedRollout(link)
	stopped := stoppedWrite(resp, unasked)
	if onlyAsked {
		stopped = neverReached(resp.refused(), unasked.failed(resp), unasked)
	}
	if stopped != nil {
		return stopped
	}
	outcome := "nothing ran"
	if !onlyAsked && resp.Status >= http.StatusInternalServerError {
		outcome = "the server failed and may have started some of this, so the user checks the plan in the Bytebase console before you retry"
		if _, ok := s.nextStep(ctx, auth.MCPStepListTaskRuns); ok {
			outcome = "the server failed and may have started some of this, so read the rollout and its task runs before you retry"
		}
	}
	return &toolError{Code: "ROLLOUT_FAILED", Message: outcome + ": " + parseError(resp.Body), Suggestion: "see the plan: " + link}
}

// administerRollout creates a rollout or runs its tasks once the user confirms.
func (s *Server) administerRollout(ctx context.Context, req *mcp.CallToolRequest, procedure string, input AdministerWorkspaceInput) (*mcp.CallToolResult, any, error) {
	plan, err := rolloutPlan(procedure, input.Body)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	run := &rolloutRun{procedure: procedure, plan: plan, body: input.Body}
	link := s.consoleLink(ctx, run.plan)
	unasked, confirmed := unaskedRollout(link), false

	if canShowConfirmation(req) {
		if response, state, answered := confirmationAnswer(req); answered {
			answer := s.answeredRollout(ctx, run, response, state)
			if answer != nil && (answer.expired || answer.revise) {
				if run.request, err = decodeOperation(procedure, input.Body); err != nil {
					return formatToolError(err), nil, nil
				}
				err := s.checkBeforeAsking(ctx, run, unasked)
				if answer.revise {
					err = refusedRevision(err)
				}
				if err != nil {
					return formatToolError(err), nil, nil
				}
			}
			switch {
			case answer == nil:
			case answer.expired:
				return formatToolError(&toolError{Code: "STALE_CONFIRMATION", Message: answer.why + ", so nothing ran", Suggestion: "send the same request again to ask them"}), nil, nil
			case answer.revise:
				return textResult(fmt.Sprintf("Not rolled out: %s, so nothing ran. Ask them what to change, then call administer_workspace again.\nPlan: %s", answer.why, link)), nil, nil
			case answer.confirmed == nil:
				return textResult(fmt.Sprintf("Not rolled out: %s, so nothing ran. Do not retry unless the user asks.\nPlan: %s", answer.why, link)), nil, nil
			default:
				ctx, confirmed = answer.confirmed, true
			}
		}
	}
	// The server runs the tasks at once for a client that shows no forms.
	onlyAsked := canShowConfirmation(req) && !confirmed && procedure == v1connect.RolloutServiceBatchRunTasksProcedure
	resp, required, err := s.startRollout(ctx, req, run)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if required != nil {
		result, err := s.askToRollOut(ctx, run, required)
		if err != nil {
			return formatToolError(err), nil, nil
		}
		return result, nil, nil
	}
	if resp.Status >= http.StatusBadRequest {
		return formatToolError(s.failedRollout(ctx, resp, link, onlyAsked)), nil, nil
	}
	text := "Created the rollout."
	if procedure == v1connect.RolloutServiceBatchRunTasksProcedure {
		text = "Bytebase accepted the tasks to run now, or at the run time if one was set. A task that is done or already running does not run again. "
		if list, ok := s.nextStep(ctx, auth.MCPStepListTaskRuns); ok {
			text += "Read " + list + " for what started."
		} else {
			text += "The plan in the Bytebase console shows what started."
		}
	}
	if note := resp.Headers.Get(auth.MCPLeftOutNoteHeader); note != "" {
		text += "\n" + note
	}
	text += "\nPlan: " + link
	var response any
	if err := json.Unmarshal(resp.Body, &response); err != nil {
		response = string(resp.Body)
	}
	return textResult(text), &AdministerWorkspaceOutput{OperationID: input.OperationID, Changed: true, Message: text, Link: link, Response: response}, nil
}

// filedStateSeparator is in neither half: both are URL-safe base64 with dots.
const filedStateSeparator = "~"

// filedProposal is what propose_database_change keeps while it asks about the
// rollout, so the answer rolls out the change it filed and files no other.
type filedProposal struct {
	Output   *ChangeOutput `json:"output"`
	Warnings []string      `json:"warnings,omitempty"`
}

func proposedRollout(plan, filed string) *rolloutRun {
	return &rolloutRun{
		procedure: v1connect.RolloutServiceCreateRolloutProcedure,
		plan:      plan,
		body:      map[string]any{"parent": plan},
		filed:     filed,
	}
}

// askToRollOutProposal returns the form about the change just filed.
func (s *Server) askToRollOutProposal(ctx context.Context, proposal *filedProposal, required *auth.MCPRollout) (*mcp.CallToolResult, error) {
	encoded, err := json.Marshal(proposal)
	if err != nil {
		return nil, err
	}
	filed := base64.RawURLEncoding.EncodeToString(encoded)
	result, err := s.askToRollOut(ctx, proposedRollout(proposal.Output.Plan, filed), required)
	if err != nil {
		return nil, err
	}
	result.RequestState = filed + filedStateSeparator + result.RequestState
	return result, nil
}

// askAboutRolloutStep returns the call that asks the user to roll out plan, and
// whether the session may make it.
func (s *Server) askAboutRolloutStep(ctx context.Context, plan string) (string, bool) {
	step, ok := s.nextStep(ctx, auth.MCPStepCreateRollout)
	return fmt.Sprintf("call %s and the body {\"parent\": %q}", step, plan), ok
}

// answeredProposal acts on the answer to askToRollOutProposal's form. It
// returns nil when the call carries no such answer.
func (s *Server) answeredProposal(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, any) {
	if !canShowConfirmation(req) {
		return nil, nil
	}
	response, state, answered := confirmationAnswer(req)
	filed, signed, held := strings.Cut(state, filedStateSeparator)
	if !answered || !held {
		return nil, nil
	}
	encoded, err := base64.RawURLEncoding.DecodeString(filed)
	proposal := &filedProposal{}
	if err != nil || json.Unmarshal(encoded, proposal) != nil || proposal.Output == nil {
		return nil, nil
	}
	run := proposedRollout(proposal.Output.Plan, filed)
	answer := s.answeredRollout(ctx, run, response, signed)
	if answer == nil {
		return nil, nil
	}
	output := proposal.Output
	if answer.confirmed == nil {
		output.RolloutDeferredReason, output.NextAction = rolloutNotConfirmed, nextActionAwaitUser
		note := "the change is filed and was not rolled out: " + answer.why + "."
		// Where the session may not roll out, changeResult says where the user can.
		ask, ok := s.askAboutRolloutStep(ctx, output.Plan)
		switch {
		case answer.revise:
			note += " Ask them what to change."
		case answer.expired && ok:
			note += " To ask them again, " + ask + "."
		case ok:
			note += " Do not roll it out unless the user asks."
		default:
		}
		return s.changeResult(ctx, output, append(slices.Clone(proposal.Warnings), note))
	}
	rollout, err := s.createRollout(answer.confirmed, run)
	if err != nil {
		output.RolloutDeferredReason = rolloutCreateFailed
		return s.changeResult(ctx, output, append(proposal.Warnings, "rollout creation failed: "+err.Error()))
	}
	output.RolloutCreated, output.Rollout, output.RolloutDeferredReason = true, rollout, ""
	output.NextAction = nextActionMonitorRollout
	return s.changeResult(ctx, output, proposal.Warnings)
}

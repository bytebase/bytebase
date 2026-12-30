package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/parser"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// GrantMaskingExemptionInput is the input for the grant_masking_exemption tool.
type GrantMaskingExemptionInput struct {
	Project      string   `json:"project"`
	Member       string   `json:"member"`
	Database     string   `json:"database,omitempty"`
	AllDatabases bool     `json:"allDatabases,omitempty"`
	Schema       string   `json:"schema,omitempty"`
	Table        string   `json:"table,omitempty"`
	Columns      []string `json:"columns,omitempty"`
	ExpireTime   string   `json:"expireTime,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

// RevokeMaskingExemptionInput is the input for the revoke_masking_exemption tool.
type RevokeMaskingExemptionInput struct {
	Project   string `json:"project"`
	Member    string `json:"member"`
	Condition string `json:"condition"`
}

// MaskingExemptionOutput is the output for both masking exemption tools.
type MaskingExemptionOutput struct {
	Project   string `json:"project"`
	Member    string `json:"member"`
	Condition string `json:"condition"`
	Link      string `json:"link"`
}

const grantMaskingExemptionDescription = `Exempt one member from data masking in a Bytebase project, for one database (optionally one schema, table, or columns of one table) or every database in the project.

| Parameter    | Required | Description |
|--------------|----------|-------------|
| project      | Yes      | Project name, e.g. "projects/hr" |
| member       | Yes      | "user:{email}", "group:{email}", "serviceAccount:{email}" or "workloadIdentity:{email}" |
| database     | One of   | Database name, e.g. "instances/prod/databases/hr"; must belong to project |
| allDatabases | One of   | true for every database in the project, current and future |
| schema       | No       | Narrow to one schema (needs database) |
| table        | No       | Narrow to one table (needs database) |
| columns      | No       | Narrow to these columns of the table, e.g. ["first_name", "last_name"] (needs table) |
| expireTime   | No       | RFC 3339 time the exemption ends, e.g. "2026-10-27T00:00:00Z" |
| reason       | No       | Why, recorded with the exemption |

Where Bytebase cannot tell which columns a result comes from, as through an encrypted view, only an exemption without schema, table and columns applies, and every database the statement names needs one.

An exemption is a standing policy change bypassing query and export masking on covered data; where the MCP access policy allows it, administer_workspace changes masking rules, and request_access_grant requests one-off access. Pass several columns together in columns so the user confirms once. Do not ask in chat first: the confirmation form is the question, and call_api refuses OrgPolicyService/UpdatePolicy.`

const revokeMaskingExemptionDescription = `Remove one member's masking exemption in a Bytebase project after user confirmation.

| Parameter | Required | Description |
|-----------|----------|-------------|
| project   | Yes      | Project name, e.g. "projects/hr" |
| member    | Yes      | The member as the policy lists it, e.g. "user:bob@example.com" |
| condition | Yes      | Exact condition expression from OrgPolicyService/GetPolicy on "{project}/policies/masking_exemption", or "" |

Removes the member from every exemption matching condition exactly (dropping entries left empty) while leaving other members and exemptions intact.`

func (s *Server) registerMaskingExemptionTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name: "grant_masking_exemption", Description: grantMaskingExemptionDescription, Meta: requiresUserInteraction(),
	}, s.handleGrantMaskingExemption)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name: "revoke_masking_exemption", Description: revokeMaskingExemptionDescription,
	}, s.handleRevokeMaskingExemption)
}

type exemptionWrite struct {
	policy string
	// body is the whole update, once the tool has built it.
	body map[string]any
}

func (*exemptionWrite) confirmedProcedure() string {
	return v1connect.OrgPolicyServiceUpdatePolicyProcedure
}
func (w *exemptionWrite) confirmedResource() string { return w.policy }
func (*exemptionWrite) read() (string, auth.MCPRow) {
	return v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES
}

func (*exemptionWrite) actions() []auth.MCPAction {
	return []auth.MCPAction{auth.MCPActionManageDataAccess}
}
func (w *exemptionWrite) confirmedRequest() proto.Message {
	return &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: w.policy}}
}

func (w *exemptionWrite) requestToCheck() any { return w.body }

func (*exemptionWrite) requiredFeature() v1pb.PlanFeature {
	return v1pb.PlanFeature_FEATURE_DATA_MASKING
}

func invalidArgument(msg, hint string) error {
	return &toolError{Code: "INVALID_ARGUMENT", Message: msg, Suggestion: hint}
}

type rawExemption struct {
	Members   []string       `json:"members"`
	Condition map[string]any `json:"condition,omitempty"`
}

func (e rawExemption) expression() string {
	if s, ok := e.Condition["expression"].(string); ok {
		return s
	}
	return ""
}

type exemptionGrant struct {
	GrantMaskingExemptionInput
	instanceID, databaseName string
}

func parseExemptionGrant(input GrantMaskingExemptionInput) (*exemptionGrant, error) {
	if err := checkProjectName(input.Project); err != nil {
		return nil, err
	}
	if !isNamedMember(input.Member) {
		return nil, invalidArgument(
			fmt.Sprintf("invalid member %q: an exemption names one user, group, service account or workload identity", input.Member),
			`pass the member, e.g. "user:bob@example.com"; allUsers, which the policy API also accepts, would unmask the scope for everyone`,
		)
	}
	return parseExemptionScope(input)
}

// parseExemptionScope validates scope and expiry without checking member so
// revokes can decode stored conditions carrying principals grants refuse.
func parseExemptionScope(input GrantMaskingExemptionInput) (*exemptionGrant, error) {
	g := &exemptionGrant{GrantMaskingExemptionInput: input}
	switch {
	case input.Database != "" && input.AllDatabases:
		return nil, invalidArgument("pass database or allDatabases, not both", "")
	case input.Database == "" && !input.AllDatabases:
		return nil, invalidArgument("the exemption needs a scope: database, or allDatabases set to true", "pass the database, or allDatabases: true for every database in the project, current and future")
	case input.Database != "":
		_, instID, dbName, err := common.GetDatabaseResourceName(input.Database)
		if err != nil {
			return nil, invalidArgument(fmt.Sprintf("invalid database %q", input.Database), "pass the database name, e.g. instances/prod/databases/hr")
		}
		g.instanceID, g.databaseName = instID, dbName
	case input.Schema != "" || input.Table != "" || len(input.Columns) > 0:
		return nil, invalidArgument("schema, table and columns narrow one database, so they need database", "")
	default:
	}
	if len(input.Columns) > 0 && input.Table == "" {
		return nil, invalidArgument("columns need table", "pass the table the columns belong to")
	}
	if input.ExpireTime != "" {
		expireTime, err := time.Parse(time.RFC3339, input.ExpireTime)
		if err != nil {
			return nil, invalidArgument(fmt.Sprintf("invalid expireTime %q", input.ExpireTime), `pass an RFC 3339 time, e.g. "2026-10-27T00:00:00Z"`)
		}
		g.ExpireTime = expireTime.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return g, nil
}

func isNamedMember(member string) bool {
	return slices.ContainsFunc([]string{
		common.UserBindingPrefix, common.GroupBindingPrefix, common.ServiceAccountBindingPrefix, common.WorkloadIdentityBindingPrefix,
	}, func(prefix string) bool {
		name, ok := strings.CutPrefix(member, prefix)
		return ok && strings.TrimSpace(name) != ""
	})
}

func checkProjectName(project string) error {
	if _, err := common.GetProjectID(project); err != nil {
		return invalidArgument(fmt.Sprintf("invalid project %q", project), "pass the project name, e.g. projects/hr")
	}
	return nil
}

// condition builds the CEL expression in the exact format the console writes.
func (g *exemptionGrant) condition() string {
	var parts []string
	if g.ExpireTime != "" {
		parts = append(parts, fmt.Sprintf("request.time < timestamp(%s)", strconv.Quote(g.ExpireTime)))
	}
	if g.Database != "" {
		scope := []string{
			"resource.instance_id == " + strconv.Quote(g.instanceID),
			"resource.database_name == " + strconv.Quote(g.databaseName),
		}
		for _, pair := range [][2]string{{"resource.schema_name", g.Schema}, {"resource.table_name", g.Table}} {
			if pair[1] != "" {
				scope = append(scope, pair[0]+" == "+strconv.Quote(pair[1]))
			}
		}
		if len(g.Columns) == 1 {
			scope = append(scope, "resource.column_name == "+strconv.Quote(g.Columns[0]))
		} else if len(g.Columns) > 1 {
			scope = append(scope, "resource.column_name in ["+quoteAll(g.Columns)+"]")
		}
		parts = append(parts, "("+strings.Join(scope, " && ")+")")
	}
	return strings.Join(parts, " && ")
}

func (s *Server) readMaskingExemptions(ctx context.Context, policy string) ([]rawExemption, error) {
	resp, err := s.apiRequest(ctx, v1connect.OrgPolicyServiceGetPolicyProcedure, map[string]any{"name": policy})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read %s", policy)
	}
	if resp.Status == http.StatusNotFound {
		return nil, nil
	}
	if err := checkAPIResponse(resp, "get policies", "bb.policies.getMaskingExemptionPolicy"); err != nil {
		return nil, err
	}
	var view struct {
		MaskingExemptionPolicy struct {
			Exemptions []rawExemption `json:"exemptions"`
		} `json:"maskingExemptionPolicy"`
	}
	if err := json.Unmarshal(resp.Body, &view); err != nil {
		return nil, errors.Wrapf(err, "failed to parse %s", policy)
	}
	return view.MaskingExemptionPolicy.Exemptions, nil
}

func (s *Server) exemptionTarget(ctx context.Context, project, tool, notDone, consoleVerb string) (string, *exemptionWrite, unaskedWrite) {
	link := s.consoleLink(ctx, project) + "/masking-exemption"
	return link, &exemptionWrite{policy: project + "/policies/masking_exemption"}, unaskedWrite{
		tool: tool, notDone: notDone, inConsole: consoleVerb + " it signed in to the Bytebase console: " + link,
	}
}

func tooLongRefusal(tooLong, instead, inConsole string) *mcp.CallToolResult {
	if instead != "" {
		inConsole = instead + ", or " + inConsole
	}
	return formatToolError(&toolError{Code: "CHANGE_TOO_LONG", Message: tooLong, Suggestion: inConsole})
}

func (s *Server) handleGrantMaskingExemption(ctx context.Context, req *mcp.CallToolRequest, input GrantMaskingExemptionInput) (*mcp.CallToolResult, any, error) {
	grant, err := parseExemptionGrant(input)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	link, write, unasked := s.exemptionTarget(ctx, grant.Project, "grant_masking_exemption", fmt.Sprintf("%s was not exempted and nothing changed", grant.Member), "grant")
	var exemptions []rawExemption
	answer := s.exemptionAnswer(ctx, write, unasked, link,
		fmt.Sprintf("the exemption for %s was not granted", grant.Member),
		"such as the member, the scope, the expiry or the reason, then call grant_masking_exemption again")
	answer.load = func() error {
		if err := s.checkExemptedScope(ctx, grant); err != nil || !canShowConfirmation(req) {
			return err
		}
		var err error
		exemptions, err = s.readMaskingExemptions(ctx, write.policy)
		return err
	}
	reply, ended, err := s.readAnswer(ctx, req, write, answer)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if ended != nil {
		return ended, nil, nil
	}
	if refused := s.refuseWithoutForm(ctx, req, write, unasked); refused != nil {
		return refused, nil, nil
	}
	expr := grant.condition()
	cond := map[string]any{"expression": expr}
	if grant.Reason != "" {
		cond["description"] = grant.Reason
	}
	written := append(slices.Clone(exemptions), rawExemption{Members: []string{grant.Member}, Condition: cond})
	form, tooLong, instead := describeExemptionGrant(ctx, grant)
	if tooLong != "" {
		return tooLongRefusal(tooLong, instead, unasked.inConsole), nil, nil
	}
	return s.confirmExemptionWrite(ctx, reply, answer, write, exemptions, written, form.message,
		confirmChoice{action: "Exempt", description: strings.Join(slices.Concat(form.columns, form.reason), "\n")},
		&MaskingExemptionOutput{Project: grant.Project, Member: grant.Member, Condition: expr, Link: link},
		fmt.Sprintf("Exempted %s from masking in %s.", grant.Member, grant.Project),
	)
}

// checkExemptedScope refuses a grant whose project or database does not exist,
// or whose database is in another project.
func (s *Server) checkExemptedScope(ctx context.Context, grant *exemptionGrant) error {
	if grant.Database == "" {
		return s.readResource(ctx, v1connect.ProjectServiceGetProjectProcedure, grant.Project, "get projects", "bb.projects.get", &struct{}{})
	}
	var db struct {
		Project string `json:"project"`
	}
	if err := s.readResource(ctx, v1connect.DatabaseServiceGetDatabaseProcedure, grant.Database, "get databases", "bb.databases.get", &db); err != nil {
		return err
	}
	if db.Project != grant.Project {
		return invalidArgument(
			fmt.Sprintf("%s belongs to %s, not %s, so an exemption in %s would not cover it", grant.Database, db.Project, grant.Project, grant.Project),
			"grant it in the project the database belongs to",
		)
	}
	return nil
}

func (s *Server) handleRevokeMaskingExemption(ctx context.Context, req *mcp.CallToolRequest, input RevokeMaskingExemptionInput) (*mcp.CallToolResult, any, error) {
	if err := checkProjectName(input.Project); err != nil {
		return formatToolError(err), nil, nil
	}
	link, write, unasked := s.exemptionTarget(ctx, input.Project, "revoke_masking_exemption", fmt.Sprintf("%s's exemption was not removed and nothing changed", input.Member), "remove")
	var exemptions []rawExemption
	answer := s.exemptionAnswer(ctx, write, unasked, link,
		fmt.Sprintf("the exemption for %s was not removed", input.Member),
		"such as the member or the exemption's condition, then call revoke_masking_exemption again")
	answer.load = func() error {
		var err error
		exemptions, err = s.readMaskingExemptions(ctx, write.policy)
		return err
	}
	reply, ended, err := s.readAnswer(ctx, req, write, answer)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if ended != nil {
		return ended, nil, nil
	}
	remaining, matched, held := removeExemptionMember(exemptions, input.Member, input.Condition)
	if matched == 0 {
		suggestion := fmt.Sprintf("%s holds no exemption in %s", input.Member, input.Project)
		if len(held) > 0 {
			suggestion = fmt.Sprintf("%s holds exemptions with these conditions: %s", input.Member, quoteAll(held))
		}
		return formatToolError(&toolError{
			Code:       "NOT_FOUND",
			Message:    fmt.Sprintf("%s holds no exemption in %s with the condition %q, so nothing changed", input.Member, input.Project, input.Condition),
			Suggestion: suggestion,
		}), nil, nil
	}
	if refused := s.refuseWithoutForm(ctx, req, write, unasked); refused != nil {
		return refused, nil, nil
	}
	form, tooLong := describeExemptionRevoke(ctx, input)
	if tooLong != "" {
		return tooLongRefusal(tooLong, "", unasked.inConsole), nil, nil
	}
	notes := slices.Clone(form.columns)
	if matched > 1 {
		notes = append(notes, fmt.Sprintf("Removes the member from all %d exemptions with this condition.", matched))
	}
	if form.expiry != "" {
		notes = append(notes, form.expiry)
	}
	return s.confirmExemptionWrite(ctx, reply, answer, write, exemptions, remaining, form.message,
		confirmChoice{action: "Revoke", description: strings.Join(notes, "\n")},
		&MaskingExemptionOutput{Project: input.Project, Member: input.Member, Condition: input.Condition, Link: link},
		fmt.Sprintf("Removed %s's masking exemption in %s.", input.Member, input.Project),
	)
}

func removeExemptionMember(exemptions []rawExemption, member, condition string) ([]rawExemption, int, []string) {
	var remaining []rawExemption
	var held []string
	matched := 0
	for _, entry := range exemptions {
		if !slices.Contains(entry.Members, member) {
			remaining = append(remaining, entry)
			continue
		}
		expr := entry.expression()
		held = append(held, expr)
		if expr != condition {
			remaining = append(remaining, entry)
			continue
		}
		matched++
		if kept := slices.DeleteFunc(slices.Clone(entry.Members), func(m string) bool { return m == member }); len(kept) > 0 {
			remaining = append(remaining, rawExemption{Members: kept, Condition: entry.Condition})
		}
	}
	return remaining, matched, held
}

// exemptionAnswer reads the answer to a form this server sent, all but its load.
func (s *Server) exemptionAnswer(ctx context.Context, write *exemptionWrite, unasked unaskedWrite, link, notDone, toChange string) answerReader {
	return answerReader{
		unasked: unasked,
		check:   func() error { return s.checkBeforeAsking(ctx, write, unasked) },
		declined: func(why string) *mcp.CallToolResult {
			return textResult(fmt.Sprintf("%s: %s, so nothing changed. Do not retry unless the user asks.\nMasking exemptions: %s", capitalize(notDone), why, link))
		},
		revise: func(why string) *mcp.CallToolResult {
			return textResult(fmt.Sprintf("%s: %s. Ask them what to change, %s.\nMasking exemptions: %s", capitalize(notDone), why, toChange, link))
		},
		stale: func(why string) error {
			return &toolError{
				Code:       "STALE_CONFIRMATION",
				Message:    fmt.Sprintf("%s, so %s and nothing changed", why, notDone),
				Suggestion: "call the tool again to ask the user about the exemptions as they are now",
			}
		},
	}
}

// confirmExemptionWrite asks the user to confirm write, or makes it when reply
// confirms it.
func (s *Server) confirmExemptionWrite(ctx context.Context, reply *confirmationReply, answer answerReader, write *exemptionWrite, read, written []rawExemption, message string, choice confirmChoice, output *MaskingExemptionOutput, done string) (*mcp.CallToolResult, any, error) {
	write.body = map[string]any{
		"policy":       map[string]any{"name": write.policy, "type": "MASKING_EXEMPTION", "maskingExemptionPolicy": map[string]any{"exemptions": written}},
		"updateMask":   "maskingExemptionPolicy",
		"allowMissing": true,
	}
	encoded, err := json.Marshal(map[string]any{"read": read, "write": write.body})
	if err != nil {
		return formatToolError(errors.Wrap(err, "failed to build the update")), nil, nil
	}
	digest := sha256.Sum256(encoded)
	if reply == nil {
		return s.askToConfirm(ctx, write, digest[:], message, choice, answer.unasked), nil, nil
	}
	if err := answer.checkStillAsked(reply, digest[:], "what the user confirmed no longer matches this call and the project's exemptions as they are now"); err != nil {
		return formatToolError(err), nil, nil
	}
	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{Procedure: write.confirmedProcedure(), Resource: write.policy, Actions: write.actions()})
	resp, err := s.apiRequest(confirmedCtx, write.confirmedProcedure(), write.body)
	if err != nil {
		return formatToolError(errors.Wrapf(err, "failed to update %s", write.policy)), nil, nil
	}
	if resp.Status >= http.StatusBadRequest {
		return formatToolError(errors.Errorf("failed to update %s: HTTP %d: %s", write.policy, resp.Status, parseError(resp.Body))), nil, nil
	}
	return textResult(done + "\nMasking exemptions: " + output.Link), output, nil
}

type exemptionForm struct {
	message         string
	columns, reason []string
	expiry          string
}

const (
	fewerColumns  = "exempt fewer columns at a time"
	shorterReason = "give a shorter reason"
	// exemptionColumnRows reserves two description rows for revoke notes so
	// every grant that fits a form can also be revoked through a form.
	exemptionColumnRows = descriptionLines - 2
)

func describeExemptionGrant(ctx context.Context, g *exemptionGrant) (exemptionForm, string, string) {
	effect := "Bypasses masking here, with no expiry; adds no masking."
	if g.ExpireTime != "" {
		effect = fmt.Sprintf("Bypasses masking until %q; adds no masking.", g.ExpireTime)
	}
	return fitExemptionScope(ctx, fmt.Sprintf("Exempt %q", g.Member), " from masking", g, effect)
}

func fitExemptionScope(ctx context.Context, head, rest string, g *exemptionGrant, effect string) (exemptionForm, string, string) {
	var reason []string
	if g.Reason != "" {
		reason = []string{fmt.Sprintf("Reason: %q", g.Reason)}
	}
	if message, tooLong := fitExemption(ctx, head, rest, exemptionScope(g, false), effect); tooLong == "" || len(g.Columns) == 0 {
		return exemptionForm{message: message, reason: reason}, tooLong, ""
	}
	advice := func() string {
		if len(g.Columns) < 2 {
			return ""
		}
		for _, col := range g.Columns {
			one := *g
			one.Columns = []string{col}
			if _, tl, _ := fitExemptionScope(ctx, head, rest, &one, effect); tl != "" {
				return ""
			}
		}
		return fewerColumns
	}
	message, tooLong := fitExemption(ctx, head, rest, exemptionScope(g, true), effect)
	if tooLong != "" {
		return exemptionForm{message: message}, tooLong, advice()
	}
	label := "Columns: "
	if len(g.Columns) == 1 {
		label = "Column: "
	}
	columns := wrapLine(label+quoteAll(g.Columns), descriptionLineWidth)
	if len(columns) > exemptionColumnRows {
		return exemptionForm{message: message}, fmt.Sprintf("the names of this exemption's columns need %d lines, more than the %d one confirmation form has room for under its choice, so nothing changed", len(columns), exemptionColumnRows), advice()
	}
	if g.Reason != "" {
		reason = wrapLine(reason[0], descriptionLineWidth)
		if room := descriptionLines - len(columns); len(reason) > room {
			return exemptionForm{message: message}, fmt.Sprintf("this exemption's reason needs %d lines under the form's choice, and the names of its columns leave it %d, so nothing changed", len(reason), room), shorterReason
		}
	}
	return exemptionForm{message: message, columns: columns, reason: reason}, "", ""
}

func exemptionScope(g *exemptionGrant, counted bool) string {
	if g.Database == "" {
		projectID, _ := common.GetProjectID(g.Project)
		return fmt.Sprintf("Project %q: all databases, current and future", projectID)
	}
	return fmt.Sprintf("Database %q on instance %q, %s", g.databaseName, g.instanceID, describeNarrowing(g, counted))
}

func fitExemption(ctx context.Context, head, rest, change, effect string) (string, string) {
	lines := fitMessage(questionLines(ctx, head, rest), []formChange{{text: change, effect: true}}, effect)
	if len(lines) > messageLines {
		return strings.Join(lines, "\n"), fmt.Sprintf("this exemption needs %d lines, more than the %d one confirmation form shows, so nothing changed", len(lines), messageLines)
	}
	return strings.Join(lines, "\n"), ""
}

func describeNarrowing(g *exemptionGrant, counted bool) string {
	if g.Table == "" {
		if g.Schema != "" {
			return fmt.Sprintf("schema %q", g.Schema)
		}
		return "all tables"
	}
	prefix, table := "any schema, ", strconv.Quote(g.Table)
	if g.Schema != "" {
		prefix, table = "", fmt.Sprintf("%q.%q", g.Schema, g.Table)
	}
	switch {
	case len(g.Columns) == 0:
		return prefix + "table " + table
	case counted && len(g.Columns) == 1:
		return fmt.Sprintf("%s1 column in %s, listed under %s", prefix, table, confirmChoiceTitle)
	case counted:
		return fmt.Sprintf("%s%d columns in %s, listed under %s", prefix, len(g.Columns), table, confirmChoiceTitle)
	case len(g.Columns) == 1:
		return fmt.Sprintf("%scolumn %q in %s", prefix, g.Columns[0], table)
	default:
		return fmt.Sprintf("%scolumns %s in %s", prefix, quoteAll(g.Columns), table)
	}
}

func describeExemptionRevoke(ctx context.Context, input RevokeMaskingExemptionInput) (form exemptionForm, tooLong string) {
	const effect = "Ends their bypass of masking here, unless another exemption covers it."
	head, rest := fmt.Sprintf("Revoke %q", input.Member), "'s masking exemption"
	g, scope, until := parseRevokeTarget(input)
	if until != "" {
		if message, tl := fitExemption(ctx, head, rest, fmt.Sprintf("%s, until %q", scope, until), effect); tl == "" {
			return exemptionForm{message: message}, ""
		}
		form.expiry = fmt.Sprintf("It would expire %q.", until)
	}
	if g != nil {
		scoped, tl, _ := fitExemptionScope(ctx, head, rest, g, effect)
		scoped.expiry = form.expiry
		return scoped, tl
	}
	form.message, tooLong = fitExemption(ctx, head, rest, scope, effect)
	return form, tooLong
}

func parseRevokeTarget(input RevokeMaskingExemptionInput) (*exemptionGrant, string, string) {
	if input.Condition == "" {
		g := &exemptionGrant{GrantMaskingExemptionInput: GrantMaskingExemptionInput{Project: input.Project}}
		return g, exemptionScope(g, false), ""
	}
	parsed, ok := parseCEL(common.MaskingExemptionCELEnv, input.Condition)
	if ok {
		if g, isGrant := exemptionGrantOf(input, parsed); isGrant {
			return g, exemptionScope(g, false), g.ExpireTime
		}
	}
	projectID, _ := common.GetProjectID(input.Project)
	if !ok {
		return nil, fmt.Sprintf("Project %q: %s", projectID, conditionText(input.Condition)), ""
	}
	cond, expiry := splitExemptionExpiry(input.Condition, parsed)
	if cond == "" {
		return nil, fmt.Sprintf("Project %q: all databases", projectID), expiry
	}
	return nil, fmt.Sprintf("Project %q: %s", projectID, conditionText(cond)), expiry
}

func splitExemptionExpiry(condition string, native *celast.AST) (string, string) {
	root := native.Expr()
	if expiry, ok := exemptionExpiry(root); ok {
		return "", expiry
	}
	if root.Kind() == celast.CallKind && root.AsCall().FunctionName() == operators.LogicalAnd && len(root.AsCall().Args()) == 2 {
		if expiry, ok := exemptionExpiry(root.AsCall().Args()[0]); ok {
			if scope, err := parser.Unparse(root.AsCall().Args()[1], native.SourceInfo()); err == nil {
				return scope, expiry
			}
		}
	}
	return condition, ""
}

func exemptionExpiry(e celast.Expr) (string, bool) {
	if e.Kind() != celast.CallKind || e.AsCall().FunctionName() != operators.Less || len(e.AsCall().Args()) != 2 {
		return "", false
	}
	if field, ok := selectIdent(e.AsCall().Args()[0], "request"); !ok || field != "time" {
		return "", false
	}
	right := e.AsCall().Args()[1]
	if right.Kind() != celast.CallKind || right.AsCall().FunctionName() != "timestamp" || len(right.AsCall().Args()) != 1 {
		return "", false
	}
	return stringLiteral(right.AsCall().Args()[0])
}

func exemptionGrantOf(input RevokeMaskingExemptionInput, native *celast.AST) (*exemptionGrant, bool) {
	grant := GrantMaskingExemptionInput{Project: input.Project}
	var instanceID, databaseName string
	singles := map[string]*string{
		"instance_id": &instanceID, "database_name": &databaseName,
		"schema_name": &grant.Schema, "table_name": &grant.Table,
	}
	for _, term := range conjuncts(native.Expr()) {
		if expiry, ok := exemptionExpiry(term); ok {
			grant.ExpireTime = expiry
			continue
		}
		if term.Kind() != celast.CallKind || len(term.AsCall().Args()) != 2 {
			return nil, false
		}
		attr, ok := resourceAttribute(term.AsCall().Args()[0])
		fn := term.AsCall().FunctionName()
		if !ok || (fn == operators.In && attr != "column_name") {
			return nil, false
		}
		values, ok := stringMatchValues(fn, term.AsCall().Args()[1])
		if !ok {
			return nil, false
		}
		if dst := singles[attr]; dst != nil {
			*dst = values[0]
		} else if attr == "column_name" {
			grant.Columns = values
		} else {
			return nil, false
		}
	}
	if instanceID != "" || databaseName != "" {
		grant.Database = fmt.Sprintf("instances/%s/databases/%s", instanceID, databaseName)
	} else {
		grant.AllDatabases = true
	}
	g, err := parseExemptionScope(grant)
	return g, err == nil && g.condition() == input.Condition
}

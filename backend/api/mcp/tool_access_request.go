package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// RequestAccessGrantInput is the input for the request_access_grant tool.
type RequestAccessGrantInput struct {
	Database  string `json:"database"`
	Statement string `json:"statement"`
	Schema    string `json:"schema,omitempty"`
	Container string `json:"container,omitempty"`
	Unmask    bool   `json:"unmask,omitempty"`
	Export    bool   `json:"export,omitempty"`
	Reason    string `json:"reason"`
	// An int32 gives the input schema a maximum, so the seconds computed from
	// it fit in an int64.
	DurationHours int32 `json:"durationHours"`
}

// RequestAccessGrantOutput is the output for the request_access_grant tool.
type RequestAccessGrantOutput struct {
	// Message is the text result. Clients such as Claude Code show the agent only
	// this output, which would not say whether the access applies yet.
	Message       string `json:"message"`
	AccessGrant   string `json:"accessGrant"`
	Issue         string `json:"issue"`
	DurationHours int32  `json:"durationHours"`
	Link          string `json:"link"`
}

const requestAccessGrantDescription = `Request an access grant: time-boxed permission to run one read-only statement on one Bytebase database, optionally with results unmasked or exported. A person approves the request in Bytebase before it takes effect. Where no approval rule sends it to a person, the user confirms it in this client and it applies at once.

| Parameter     | Required | Description |
|---------------|----------|-------------|
| database      | Yes      | Full database name, as query_database prints it after "Database:", e.g. "projects/hr/instances/prod/databases/hr" |
| statement     | Yes      | One read-only statement; the grant applies to this exact statement |
| schema        | No       | Default schema for unqualified names; the rerun must pass the same one |
| container     | No       | CosmosDB container; the rerun must pass the same one |
| unmask        | No       | true to return masked columns unmasked |
| export        | No       | true to allow exporting the results |
| reason        | Yes      | Why the access is needed; the approver reads it |
| durationHours | Yes      | Hours of access, counted from approval. The SQL Editor offers 1, 4, 24 and 168; the workspace maximum applies |

The project must allow just-in-time access. Check allowJustInTimeAccess with call_api(operationId="ProjectService/GetProject") first; a missing field means off. set_just_in_time_access turns it on where the MCP access policy allows managing policies for data access.

Clients such as Claude Code ask the user to approve each call of this tool, so do not ask in chat first. Once the request is approved, rerun the statement unchanged with query_database, with the same schema and container; appliedAccessGrant in its result names the grant that applied. To use an export grant, pass the statement the same way to call_api(operationId="SQLService/Export"); query_database returns at most 1000 rows. Where the MCP access policy does not allow running read-only queries, or exporting their results, the user does that in the SQL Editor.`

func (s *Server) registerRequestAccessGrantTool() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "request_access_grant",
		Description: requestAccessGrantDescription,
		Meta:        requiresUserInteraction(),
	}, s.handleRequestAccessGrant)
}

func (s *Server) handleRequestAccessGrant(ctx context.Context, req *mcp.CallToolRequest, input RequestAccessGrantInput) (*mcp.CallToolResult, any, error) {
	if input.DurationHours < 1 {
		return formatToolError(&toolError{
			Code:       "INVALID_ARGUMENT",
			Message:    fmt.Sprintf("invalid durationHours %d: it must be at least 1", input.DurationHours),
			Suggestion: "pass the hours of access the user needs, counted from approval, e.g. 4",
		}), nil, nil
	}
	const procedure = v1connect.AccessGrantServiceCreateAccessGrantProcedure
	change := &administrationChange{procedure: procedure, step: auth.MCPStepRequestAccess}
	// The request's parent is the database's project, which the name of a
	// database on a workspace instance does not carry.
	load := func() error {
		var database struct {
			Project string `json:"project"`
		}
		err := s.readResource(ctx, v1connect.DatabaseServiceGetDatabaseProcedure, input.Database, "get databases", "bb.databases.get", &database)
		if err == nil {
			change.request, err = decodeOperation(procedure, accessGrantBody(database.Project, input))
		}
		return err
	}
	unasked := unaskedWrite{
		tool:      "request_access_grant",
		notDone:   "no access was requested",
		inConsole: "request the access signed in to the Bytebase console: " + s.consoleLink(ctx, ""),
	}
	resp, _, ended, err := s.sendAsking(ctx, req, change, load, creationSubject{tool: unasked.tool, nothing: unasked.notDone}, unasked)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if ended != nil {
		return ended, nil, nil
	}
	if resp.Status >= http.StatusBadRequest {
		return formatToolError(failedWrite(resp, "request access grants failed", unasked)), nil, nil
	}
	var grant struct {
		Name   string `json:"name"`
		Issue  string `json:"issue"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(resp.Body, &grant); err != nil {
		return formatToolError(errors.Wrapf(err, "requested access to %s, but the response could not be read", input.Database)), nil, nil
	}
	link := s.issueLink(ctx, grant.Issue)
	output := &RequestAccessGrantOutput{
		AccessGrant:   grant.Name,
		Issue:         grant.Issue,
		DurationHours: input.DurationHours,
		Link:          link,
	}
	query, _ := s.nextStep(ctx, auth.MCPStepQuery)
	export, _ := s.nextStep(ctx, auth.MCPStepExport)
	use := useGrant(input.Export, query, export)
	if grant.Status == v1pb.AccessGrant_ACTIVE.String() {
		output.Message = fmt.Sprintf(
			"Granted %s: %s for %s. It applies now, since no approval rule sends it to a person.\nIssue: %s\n%s",
			grant.Name, describeRequestedAccess(input), hours(input.DurationHours), link, "To use it, "+use)
		return textResult(output.Message), output, nil
	}
	approval, next := "A person approves it in Bytebase before it takes effect.", "Once it is approved, "+use
	if step := s.unapprovableStep(ctx, grant.Issue); step != nil {
		exempt, _ := s.nextStep(ctx, auth.MCPStepGrantExemption)
		approval, next = s.describeUnapprovableStep(ctx, step), wayAroundUnapprovableStep(input.Unmask, exempt)
	}
	output.Message = fmt.Sprintf(
		"Requested %s: %s for %s from approval. %s\nIssue: %s\n%s",
		grant.Name, describeRequestedAccess(input), hours(input.DurationHours), approval, link, next)
	return textResult(output.Message), output, nil
}

// unapprovableStep drops the note on a failed read, not the result: an agent
// shown an error could file the request again.
func (s *Server) unapprovableStep(ctx context.Context, issue string) *review.UnapprovableStep {
	step, err := s.findUnapprovableStep(ctx, getWorkspaceID(ctx), issue)
	if err != nil {
		slog.Warn("failed to check whether anyone can approve an access grant request", slog.String("issue", issue), log.BBError(err))
		return nil
	}
	return step
}

// describeUnapprovableStep names the step and its role only to a session that may
// read the issue they are on. That nobody can approve it is a warning for all.
func (s *Server) describeUnapprovableStep(ctx context.Context, step *review.UnapprovableStep) string {
	if named, err := s.rowAllowed(ctx, storepb.MCPSetting_Customized_READ_CHANGES); err != nil || !named {
		if step.CreatorHoldsRole {
			return "No other person can approve it, and this project does not allow self-approval."
		}
		return "No person can approve it: no active workspace member holds the role it needs."
	}
	if step.CreatorHoldsRole {
		return fmt.Sprintf("No other person can approve it: step %d of its approval flow needs %s, which no other active workspace member holds, and this project does not allow self-approval.", step.Position, step.Role)
	}
	return fmt.Sprintf("No person can approve it: step %d of its approval flow needs %s, which no active workspace member holds.", step.Position, step.Role)
}

// wayAroundUnapprovableStep never suggests allowing self-approval: the setting
// covers every issue type in the project, not only this request. exempt is the
// tool that grants an exemption, or "" when the session may not use it.
func wayAroundUnapprovableStep(unmask bool, exempt string) string {
	way := "An approver can be added only in the Bytebase console, by granting someone the role it needs."
	if unmask {
		with := "in the Bytebase console"
		if exempt != "" {
			with = "with " + exempt
		}
		way += " If the statement already runs for you with the values masked, a project owner can grant a masking exemption " + with + " to read them without this request."
	}
	return way
}

// useGrant says how to run the statement once the grant applies. Only
// SQLService/Export uses a grant's export, and query_database caps its rows.
// query and exporting are the calls that do so, or "" for one the session may
// not make.
func useGrant(export bool, query, exporting string) string {
	if query == "" {
		where := "the user runs the statement in the SQL Editor, unchanged and with the same schema and container"
		if export {
			where += ", and can export the results there"
		}
		return where + ". This session may not run queries over MCP."
	}
	if export && exporting == "" {
		return fmt.Sprintf("pass the statement unchanged, with the same schema and container, to %s to read up to %d rows. This session may not export over MCP: the user can export in the SQL Editor.", query, maxQueryLimit)
	}
	if export {
		return fmt.Sprintf("pass the statement unchanged, with the same schema and container, to %s to export the results, or to %s to read up to %d rows.", exporting, query, maxQueryLimit)
	}
	return "rerun the statement unchanged with " + query + ", with the same schema and container."
}

func hours(n int32) string {
	if n == 1 {
		return "1 hour"
	}
	return fmt.Sprintf("%d hours", n)
}

// accessGrantBody is the CreateAccessGrant request. A ttl, unlike an
// expire_time, starts when the request is approved.
func accessGrantBody(project string, input RequestAccessGrantInput) map[string]any {
	return map[string]any{
		"parent": project,
		"accessGrant": map[string]any{
			"targets":   []string{input.Database},
			"query":     input.Statement,
			"schema":    input.Schema,
			"container": input.Container,
			"unmask":    input.Unmask,
			"export":    input.Export,
			"reason":    input.Reason,
			"ttl":       fmt.Sprintf("%ds", int64(input.DurationHours)*3600),
		},
	}
}

func describeRequestedAccess(input RequestAccessGrantInput) string {
	access := "run the statement on " + input.Database
	if input.Unmask {
		access += ", unmasked"
	}
	if input.Export {
		access += ", with export"
	}
	return access
}

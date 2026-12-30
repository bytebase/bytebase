package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// SetJustInTimeAccessInput is the input for the set_just_in_time_access tool.
type SetJustInTimeAccessInput struct {
	Project string `json:"project"`
	Enabled bool   `json:"enabled"`
}

// SetJustInTimeAccessOutput is the output for the set_just_in_time_access tool.
type SetJustInTimeAccessOutput struct {
	Project string `json:"project"`
	Enabled bool   `json:"enabled"`
	Changed bool   `json:"changed"`
	Link    string `json:"link"`
}

const setJustInTimeAccessDescription = `Turn just-in-time access on or off for one Bytebase project. The user confirms the change in this client first.

| Parameter | Required | Description |
|-----------|----------|-------------|
| project   | Yes      | Project name, e.g. "projects/hr" |
| enabled   | Yes      | true to turn it on, false to turn it off |

Just-in-time access lets members request access grants in the project: time-boxed permission to run one statement, for a one-off query. With it off, new requests are refused, and active grants stop applying until it is turned on again; they are not revoked.

The tool shows the user the change and asks them to confirm in a form. It changes the setting only when they accept; declining or cancelling changes nothing. A client that cannot show the form gets the project's settings link, to change it in the Bytebase console instead. Do not ask in chat first: the form is the question.

Changing it needs bb.projects.update, as in the console.`

func (s *Server) registerSetJustInTimeAccessTool() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_just_in_time_access",
		Description: setJustInTimeAccessDescription,
	}, s.handleSetJustInTimeAccess)
}

// justInTimeChange is a validated set_just_in_time_access request.
type justInTimeChange struct {
	project string
	enabled bool
}

func (*justInTimeChange) confirmedProcedure() string {
	return v1connect.ProjectServiceUpdateProjectProcedure
}

func (c *justInTimeChange) confirmedResource() string { return c.project }

func (*justInTimeChange) actions() []auth.MCPAction {
	return []auth.MCPAction{auth.MCPActionManageDataPolicies}
}

func (c *justInTimeChange) confirmedRequest() proto.Message {
	return &v1pb.UpdateProjectRequest{
		Project:    &v1pb.Project{Name: c.project},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"allow_just_in_time_access"}},
	}
}

func (c *justInTimeChange) requestToCheck() any { return c.body() }

func (c *justInTimeChange) state() string {
	if c.enabled {
		return "on"
	}
	return "off"
}

// body is the UpdateProject request the user is asked to confirm. Its digest
// binds the answer to these arguments.
func (c *justInTimeChange) body() map[string]any {
	return map[string]any{
		"project":    map[string]any{"name": c.project, "allowJustInTimeAccess": c.enabled},
		"updateMask": "allowJustInTimeAccess",
	}
}

func parseJustInTimeChange(input SetJustInTimeAccessInput) (*justInTimeChange, error) {
	if err := checkProjectName(input.Project); err != nil {
		return nil, err
	}
	return &justInTimeChange{project: input.Project, enabled: input.Enabled}, nil
}

// projectView is the part of a Project the tool reads.
type projectView struct {
	AllowJustInTimeAccess bool `json:"allowJustInTimeAccess"`
}

func (s *Server) handleSetJustInTimeAccess(ctx context.Context, req *mcp.CallToolRequest, input SetJustInTimeAccessInput) (*mcp.CallToolResult, any, error) {
	change, err := parseJustInTimeChange(input)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	link := s.projectSettingsLink(ctx, change.project)

	unasked := unaskedWrite{
		tool:      "set_just_in_time_access",
		notDone:   fmt.Sprintf("just-in-time access in %s was not turned %s and nothing changed", change.project, change.state()),
		inConsole: "change it signed in to the Bytebase console: " + link,
	}
	var project projectView
	var message string
	answer := s.justInTimeAnswer(ctx, change, unasked, link)
	// Read on both rounds: a project already in the requested state, before
	// asking or by the time a confirmed answer comes back, needs no write.
	answer.load = func() error {
		if err := s.readResource(ctx, "/bytebase.v1.ProjectService/GetProject", change.project, "get projects", "bb.projects.get", &project); err != nil {
			return err
		}
		if project.AllowJustInTimeAccess == change.enabled || !canShowConfirmation(req) {
			return nil
		}
		var err error
		message, err = s.describeJustInTimeChange(ctx, change)
		return err
	}
	reply, ended, err := s.readAnswer(ctx, req, change, answer)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if ended != nil {
		return ended, nil, nil
	}
	if project.AllowJustInTimeAccess == change.enabled {
		unasked.notDone = "nothing changed"
		if err := s.checkWriteCeiling(ctx, change, getWorkspaceID(ctx), unasked); err != nil {
			return formatToolError(err), nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(
				"Just-in-time access is already %s in %s, so nothing changed.\nProject settings: %s", change.state(), change.project, link)}}},
			&SetJustInTimeAccessOutput{Project: change.project, Enabled: change.enabled, Link: link}, nil
	}
	if refused := s.refuseWithoutForm(ctx, req, change, unasked); refused != nil {
		return refused, nil, nil
	}
	body, err := json.Marshal(change.body())
	if err != nil {
		return formatToolError(errors.Wrap(err, "failed to build the update")), nil, nil
	}
	digest := sha256.Sum256(append(append(body, 0), message...))
	if reply != nil {
		if err := answer.checkStillAsked(reply, digest[:], "what the user confirmed does not match this call"); err != nil {
			return formatToolError(err), nil, nil
		}
		result, output := s.applyJustInTimeChange(ctx, change, unasked, link)
		return result, output, nil
	}

	action := "Turn " + change.state()
	return s.askToConfirm(ctx, change, digest[:], message,
		confirmChoice{action: action}, unasked), nil, nil
}

// describeJustInTimeChange builds the confirmation message, which says when
// turning it on lets requests through with no approver.
func (s *Server) describeJustInTimeChange(ctx context.Context, change *justInTimeChange) (string, error) {
	var warning string
	if change.enabled {
		var err error
		if warning, err = s.accessGrantedAtOnce(ctx, getWorkspaceID(ctx)); err != nil {
			return "", errors.Wrap(err, "failed to read the approval rules")
		}
	}
	return justInTimeMessage(ctx, change, warning), nil
}

// justInTimeMessage gives each part a row of the four a form shows. A project
// ID has at most 63 characters, so the longest fits its row without the noun.
// It enters through %q, so it cannot pose as a line of the message.
func justInTimeMessage(ctx context.Context, change *justInTimeChange, warning string) string {
	question := fmt.Sprintf("Turn %s just-in-time access", change.state())
	projectID, _ := common.GetProjectID(change.project)
	project := fmt.Sprintf("Project %q", projectID)
	if len(project) > messageLineWidth {
		project = fmt.Sprintf("In %q", projectID)
	}
	effect := "Active grants that have not expired apply again at once."
	if !change.enabled {
		effect = "Grants here stop applying (not revoked), and new requests are refused."
	}
	lines := append(questionLines(ctx, question, ""), project, effect)
	if warning != "" {
		lines = append(lines, warning)
	}
	return strings.Join(lines, "\n")
}

// justInTimeAnswer reads the answer to a form this server sent, all but its load.
func (s *Server) justInTimeAnswer(ctx context.Context, change *justInTimeChange, unasked unaskedWrite, link string) answerReader {
	notTurned := fmt.Sprintf("just-in-time access in %s was not turned %s", change.project, change.state())
	return answerReader{
		unasked: unasked,
		check:   func() error { return s.checkBeforeAsking(ctx, change, unasked) },
		declined: func(why string) *mcp.CallToolResult {
			return textResult(fmt.Sprintf("%s: %s, so nothing changed. Do not retry unless the user asks.\nProject settings: %s", capitalize(notTurned), why, link))
		},
		revise: func(why string) *mcp.CallToolResult {
			return textResult(fmt.Sprintf("%s: %s. Ask them what to change, such as the project, then call set_just_in_time_access again.\nProject settings: %s", capitalize(notTurned), why, link))
		},
		stale: func(why string) error {
			return &toolError{
				Code:       "STALE_CONFIRMATION",
				Message:    fmt.Sprintf("%s, so %s and nothing changed", why, notTurned),
				Suggestion: "call set_just_in_time_access again to ask the user about this change",
			}
		},
	}
}

// applyJustInTimeChange makes the confirmed change.
func (s *Server) applyJustInTimeChange(ctx context.Context, change *justInTimeChange, unasked unaskedWrite, link string) (*mcp.CallToolResult, any) {
	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: change.confirmedProcedure(),
		Resource:  change.project,
		Actions:   change.actions(),
	})
	resp, err := s.apiRequest(confirmedCtx, change.confirmedProcedure(), change.body())
	if err != nil {
		return formatToolError(errors.Wrapf(err, "failed to turn %s just-in-time access in %s", change.state(), change.project)), nil
	}
	if resp.Status >= 400 {
		return formatToolError(failedWrite(resp, fmt.Sprintf("failed to turn %s just-in-time access in %s", change.state(), change.project), unasked)), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(
			"Turned %s just-in-time access in %s.\nProject settings: %s", change.state(), change.project, link)}}},
		&SetJustInTimeAccessOutput{Project: change.project, Enabled: change.enabled, Changed: true, Link: link}
}

func (s *Server) projectSettingsLink(ctx context.Context, project string) string {
	return s.consoleLink(ctx, project) + "/settings"
}

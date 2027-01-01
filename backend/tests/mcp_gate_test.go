package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestMCPGateServesAndRefusesByClass is the ceiling gate as an agent meets it:
// one live MCP session under the default workspace ceiling, calling one method
// of each class through call_api.
//
// The session is a workspace admin, so RBAC permits everything here. What
// refuses the two denied calls is the ceiling alone, which is the claim —
// effective = ceiling ∩ RBAC, and this test holds the ceiling term with the
// RBAC term saturated.
func TestMCPGateServesAndRefusesByClass(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, &v1pb.GetWorkspaceRequest{
		Name: "workspaces/-",
	})
	a.NoError(err)
	workspaceName := workspace.Name

	project, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		ProjectId: "mcp-gate",
		Project:   &v1pb.Project{Title: "MCP gate"},
	})
	a.NoError(err)
	projectName := project.Name

	// Pinned so this test does not depend on the resolved default: the WRITE
	// arm below is about what the gate serves at READ_WRITE.
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	session := openMCPSession(ctx, t, ctl, ctl.authInterceptor.token)
	defer session.Close()

	// READ: served under every ceiling that admits a connection at all.
	a.Equal(http.StatusOK, callAPIStatus(ctx, t, session, "WorkspaceService/ListWorkspaces", nil))

	// WRITE: served because the ceiling above is READ_WRITE.
	sheet := callAPIOnSession(ctx, t, session, "SheetService/CreateSheet", map[string]any{
		"parent": projectName,
		"sheet":  map[string]any{"content": base64.StdEncoding.EncodeToString([]byte("SELECT 1;"))},
	})
	a.Equal(http.StatusOK, sheet.Status, "a read-write session must reach a WRITE method: %s", sheet.Error)

	// EXCLUDED: refused whatever the ceiling, with the reason the annotation
	// records.
	excluded := callAPIOnSession(ctx, t, session, "SubscriptionService/CancelPurchase", map[string]any{})
	a.Equal(http.StatusForbidden, excluded.Status)
	a.Contains(excluded.Error, "no MCP mode serves billing")
	a.Contains(excluded.Error, "Bytebase console", "the denial must name where the human can do it instead")

	// FORBIDDEN: refused with a different recorded reason, so the two classes
	// do not collapse into one sentence an operator cannot tell apart.
	forbidden := callAPIOnSession(ctx, t, session, "AuthService/Logout", map[string]any{})
	a.Equal(http.StatusForbidden, forbidden.Status)
	a.Contains(forbidden.Error, "ends or extends the human's own login session")

	// A gate refusal is streamed, never stored; the served CreateSheet is stored.
	a.Empty(mcpAuditRows(ctx, t, ctl, workspaceName, "/bytebase.v1.SubscriptionService/CancelPurchase"),
		"a gate refusal is never stored")
	a.Len(mcpAuditRows(ctx, t, ctl, projectName, "/bytebase.v1.SheetService/CreateSheet"), 1,
		"a served, audited MCP call is stored")
}

// TestMCPCustomizedModeFilesChangesAndRunsNone is Customized as an agent meets
// it: a workspace that has it propose changes and run none directly.
func TestMCPCustomizedModeFilesChangesAndRunsNone(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	resourceName := ctl.createTestDatabase(ctx, t).Name
	database := resourceName[strings.LastIndex(resourceName, "/")+1:]

	_, err := ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_MCP.String(),
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{
				Capability: v1pb.MCPSetting_CUSTOMIZED,
				Customized: &v1pb.MCPSetting_Customized{AllowedRows: []v1pb.MCPSetting_Customized_Row{
					v1pb.MCPSetting_Customized_READ_WORKSPACE,
					v1pb.MCPSetting_Customized_READ_CHANGES,
					v1pb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES,
					v1pb.MCPSetting_Customized_PROPOSE_CHANGES,
				}},
			}}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.mcp.capability", "value.mcp.customized"}},
	})
	a.NoError(err)

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "run"}}, nil
		},
	})
	defer session.Close()

	failed, text := callToolOnSession(ctx, t, session, "query_database", map[string]any{"database": database, "statement": "SELECT 1"})
	a.False(failed, text)

	const createTable = "CREATE TABLE direct (id INT)"
	failed, text = callToolOnSession(ctx, t, session, "query_database", map[string]any{"database": database, "statement": createTable})
	a.True(failed, text)
	a.Contains(text, "Run DML and DDL statements")

	off := `which this workspace's MCP access policy does not allow`
	schema := callAPIOnSession(ctx, t, session, "DatabaseService/GetDatabaseMetadata", map[string]any{"name": resourceName + "/metadata"})
	a.Equal(http.StatusForbidden, schema.Status)
	a.Contains(schema.Error, `"Read database schemas", `+off)
	created := callAPIOnSession(ctx, t, session, "ProjectService/CreateProject", map[string]any{"projectId": "mcp-off", "project": map[string]any{"title": "Off"}})
	a.Equal(http.StatusForbidden, created.Status)
	a.Contains(created.Error, `"Manage projects", `+off)

	failed, text = callToolOnSession(ctx, t, session, "propose_database_change", map[string]any{
		"database": database, "sql": "CREATE TABLE proposed (id INT)", "title": "Add a table",
	})
	a.False(failed, text)
	issues, err := ctl.issueServiceClient.ListIssues(ctx, &v1pb.ListIssuesRequest{Parent: ctl.project.Name, PageSize: 10})
	a.NoError(err)
	a.Len(issues.Issues, 1, "the change is filed")
	rollout := callAPIOnSession(ctx, t, session, "RolloutService/CreateRollout", map[string]any{"parent": issues.Issues[0].Plan})
	a.Equal(http.StatusForbidden, rollout.Status)
	a.Contains(rollout.Error, `"Roll out database changes", `+off)
	a.Zero(asked.Load(), "nothing that is off is asked about")

	info, err := ctl.actuatorServiceClient.GetActuatorInfo(ctx, &v1pb.GetActuatorInfoRequest{})
	a.NoError(err)
	a.Equal(v1pb.MCPSetting_CUSTOMIZED, info.GetMcpSetting().GetCapability())
	a.Len(info.GetMcpSetting().GetCustomized().GetAllowedRows(), 4)
}

// TestMCPGrantIssuesAndAccessRequests covers, over one live MCP session, the
// grant issues a session may not create, the access request it may file
// instead (in a project that allows just-in-time access), and deciding that
// request through decide_issue.
func TestMCPGrantIssuesAndAccessRequests(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		ProjectId: "mcp-grant-issue",
		Project:   &v1pb.Project{Title: "MCP grant issue"},
	})
	a.NoError(err)
	projectName := project.Name

	// CreateIssue and CreateAccessGrant are WRITE. Pinned so this test does not
	// depend on the resolved default.
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	// The client confirms every decision it is asked about.
	var asked atomic.Int32
	var shown atomic.Value
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			shown.Store(req.Params.Message)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	roleRequest := func(title string) map[string]any {
		return map[string]any{
			"type": "ROLE_GRANT", "title": title,
			"roleGrant": map[string]any{"role": "roles/sqlEditorUser", "user": "users/demo@example.com", "expiration": "86400s"},
		}
	}
	off := callAPIOnSession(ctx, t, session, "IssueService/CreateIssue", map[string]any{"parent": projectName, "issue": roleRequest("before the project allows it")})
	a.Contains(off.Error, "role requests are off")
	a.NoError(ctl.allowRequestRole(ctx, projectName))
	upsertIssue := roleRequest("grant me a role in an update")
	upsertIssue["name"] = projectName + "/issues/999999"
	roleRequests := func() []*v1pb.Issue {
		list, err := ctl.issueServiceClient.ListIssues(ctx, &v1pb.ListIssuesRequest{Parent: projectName, Filter: `type == "ROLE_GRANT"`})
		a.NoError(err)
		return list.Issues
	}
	defaultRules := snapshotWorkspaceApproval(ctx, t, ctl)
	writeWorkspaceApproval(ctx, t, ctl, &v1pb.WorkspaceApprovalSetting{})
	for i, tc := range []struct {
		operation string
		body      map[string]any
	}{
		{"IssueService/CreateIssue", map[string]any{"parent": projectName, "issue": roleRequest("grant me a role")}},
		{"IssueService/UpdateIssue", map[string]any{"issue": upsertIssue, "updateMask": "title", "allowMissing": true}},
	} {
		refused := callAPIOnSession(ctx, t, session, tc.operation, tc.body)
		a.Equal(http.StatusBadRequest, refused.Status, tc.operation)
		a.Contains(refused.Error, "administer_workspace", tc.operation)
		a.Len(roleRequests(), i, "%s: a refused request leaves no issue", tc.operation)

		failed, granted := callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{"operationId": tc.operation, "body": tc.body})
		a.False(failed, granted)
		a.Equal("Request role \"sqlEditorUser\" in project \"mcp-grant-issue\", as demo@example.com?\n"+
			"It will be granted without approval. It ends after 1 day.\n"+
			"SQL Editor lets them change data without approval in any environment.\n"+
			"2 more changes are listed under the choice.", shown.Load(), tc.operation)
		filed := roleRequests()
		a.Len(filed, i+1, tc.operation)
		a.Equal(v1pb.IssueStatus_DONE, filed[0].Status, tc.operation)
	}
	writeWorkspaceApproval(ctx, t, ctl, defaultRules)

	// The same upsert for the type an agent is allowed to create reaches the
	// handler, which then asks for the plan it has no way to do without. The
	// refusal is about the issue type, not about allow_missing.
	changeUpsert := callAPIOnSession(ctx, t, session, "IssueService/UpdateIssue", map[string]any{
		"issue": map[string]any{
			"name":  projectName + "/issues/999998",
			"title": "an ordinary change",
			"type":  "DATABASE_CHANGE",
		},
		"updateMask":   "title",
		"allowMissing": true,
	})
	a.NotEqual(http.StatusForbidden, changeUpsert.Status,
		"a database-change upsert must reach the handler: %s", changeUpsert.Error)

	// The same method with the type it is classified for reaches its handler.
	// A missing plan is the handler's own complaint, which is the point: the
	// gate did not answer this one.
	change := callAPIOnSession(ctx, t, session, "IssueService/CreateIssue", map[string]any{
		"parent": projectName,
		"issue":  map[string]any{"type": "DATABASE_CHANGE", "title": "an ordinary change"},
	})
	a.Equal(http.StatusBadRequest, change.Status,
		"a database-change issue must reach the handler, which then asks for its plan: %s", change.Error)
	a.NotContains(change.Error, "not available to MCP sessions")

	// An unset type reaches the handler too, and is the handler's own
	// complaint: an invalid argument, not a policy verdict, so its row stays
	// INFO.
	untyped := callAPIOnSession(ctx, t, session, "IssueService/CreateIssue", map[string]any{
		"parent": projectName,
		"issue":  map[string]any{"title": "no type at all"},
	})
	a.Equal(http.StatusBadRequest, untyped.Status,
		"an unset type is the handler's invalid argument: %s", untyped.Error)
	a.NotContains(untyped.Error, "MCP session")

	accessGrantIssue := callAPIOnSession(ctx, t, session, "IssueService/CreateIssue", map[string]any{
		"parent": projectName,
		"issue":  map[string]any{"type": "ACCESS_GRANT", "title": "let me read the table"},
	})
	a.Equal(http.StatusForbidden, accessGrantIssue.Status)
	a.Contains(accessGrantIssue.Error, "AccessGrantService/CreateAccessGrant",
		"the refusal must name the method that files the request")
	a.Contains(accessGrantIssue.Error, "request_access_grant", "and the tool an agent files it with")
	a.NotContains(accessGrantIssue.Error, "Bytebase console")

	target := createPgDatabaseOn(ctx, t, ctl, project, createPgInstance(ctx, t, ctl, "instance"), uniqueDB("db")).Name
	requestAccess := map[string]any{
		"parent": projectName,
		"accessGrant": map[string]any{
			"targets": []string{target},
			"query":   "SELECT 1",
			"reason":  "the agent needs one read",
			"ttl":     "3600s",
		},
	}
	consoleCreate := func() (*v1pb.AccessGrant, error) {
		return ctl.accessGrantServiceClient.CreateAccessGrant(ctx, &v1pb.CreateAccessGrantRequest{
			Parent: projectName,
			AccessGrant: &v1pb.AccessGrant{
				Targets:    []string{target},
				Query:      "SELECT 1",
				Reason:     "a person asks the same",
				Expiration: &v1pb.AccessGrant_Ttl{Ttl: durationpb.New(time.Hour)},
			},
		})
	}
	rowCounts := func() (int, int) {
		grants, err := ctl.accessGrantServiceClient.ListAccessGrants(ctx, &v1pb.ListAccessGrantsRequest{Parent: projectName})
		a.NoError(err)
		issues, err := ctl.issueServiceClient.ListIssues(ctx, &v1pb.ListIssuesRequest{Parent: projectName})
		a.NoError(err)
		return len(grants.AccessGrants), len(issues.Issues)
	}

	// The project does not allow just-in-time access yet.
	grantsAtStart, issuesAtStart := rowCounts()
	jitOff := callAPIOnSession(ctx, t, session, "AccessGrantService/CreateAccessGrant", requestAccess)
	a.Equal(http.StatusBadRequest, jitOff.Status, jitOff.Error)
	var jitOffBody struct {
		Code string `json:"code"`
	}
	a.NoError(json.Unmarshal([]byte(jitOff.RawResponse), &jitOffBody))
	a.Equal("failed_precondition", jitOffBody.Code)
	a.Contains(jitOff.Error, `just-in-time access is off for project "mcp-grant-issue"`)
	_, err = consoleCreate()
	a.Equal(connect.CodeFailedPrecondition, connect.CodeOf(err), "a console request is refused the same way: %v", err)
	grantsRefused, issuesRefused := rowCounts()
	a.Equal(grantsAtStart, grantsRefused, "a request refused for just-in-time access leaves no access grant")
	a.Equal(issuesAtStart, issuesRefused, "a request refused for just-in-time access leaves no issue")

	// The agent turns just-in-time access on through the tool that asks the
	// user first; call_api cannot change the project.
	direct := callAPIOnSession(ctx, t, session, "ProjectService/UpdateProject", map[string]any{
		"project":    map[string]any{"name": projectName, "allowJustInTimeAccess": true},
		"updateMask": "allowJustInTimeAccess",
	})
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "set_just_in_time_access")
	failedToTurnOn, turnedOn := callToolOnSession(ctx, t, session, "set_just_in_time_access", map[string]any{"project": projectName, "enabled": true})
	a.False(failedToTurnOn, turnedOn)
	a.Contains(turnedOn, "Turned on just-in-time access in "+projectName)

	// The seeded fallback rule sends the request to a project owner.
	filed := callAPIOnSession(ctx, t, session, "AccessGrantService/CreateAccessGrant", requestAccess)
	a.Equal(http.StatusOK, filed.Status, filed.Error)
	grantsFiled, issuesFiled := rowCounts()
	a.Equal(grantsAtStart+1, grantsFiled, "the row count sees a filed access grant")
	a.Equal(issuesAtStart+1, issuesFiled, "the row count sees a filed issue")
	var pending v1pb.AccessGrant
	a.NoError(common.ProtojsonUnmarshaler.Unmarshal([]byte(filed.RawResponse), &pending))
	a.Equal(v1pb.AccessGrant_PENDING, pending.Status)
	issue, err := ctl.issueServiceClient.GetIssue(ctx, &v1pb.GetIssueRequest{Name: pending.Issue})
	a.NoError(err)
	a.Equal([]string{"roles/projectOwner"}, issue.GetApprovalTemplate().GetFlow().GetRoles())
	a.Equal(v1pb.ApprovalStatus_PENDING, issue.ApprovalStatus)

	activate := callAPIOnSession(ctx, t, session, "AccessGrantService/ActivateAccessGrant", map[string]any{
		"name": pending.Name,
	})
	a.Equal(http.StatusForbidden, activate.Status)
	a.Contains(activate.Error, "carries no such confirmation")
	still, err := ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_PENDING, still.Status)

	// call_api cannot carry a confirmation, so the gate refuses its approval.
	unconfirmed := callAPIOnSession(ctx, t, session, "IssueService/ApproveIssue", map[string]any{"name": pending.Issue})
	a.Equal(http.StatusForbidden, unconfirmed.Status)
	a.Contains(unconfirmed.Error, "decide_issue", "the refusal must name the path that asks the user")

	// The requester approves its own request. The project leaves self-approval
	// off, so the workflow refuses it after the user confirms, as it would in
	// the console, and the tool reports why.
	refused, refusedText := decideIssueOnSession(ctx, t, session, pending.Issue, "approve")
	a.True(refused, refusedText)
	a.Contains(refusedText, "self-approval is not allowed")
	still, err = ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_PENDING, still.Status)

	// With self-approval on, the same confirmed approval goes through: the
	// requester holds the step's role as the project's creator, and the grant
	// starts.
	_, err = ctl.projectServiceClient.UpdateProject(ctx, &v1pb.UpdateProjectRequest{
		Project:    &v1pb.Project{Name: projectName, AllowSelfApproval: true},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"allow_self_approval"}},
	})
	a.NoError(err)
	failed, approvedText := decideIssueOnSession(ctx, t, session, pending.Issue, "approve")
	a.False(failed, approvedText)
	a.Contains(approvedText, "Approved "+pending.Issue)
	approved, err := ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_ACTIVE, approved.Status)
	a.Equal(int32(5), asked.Load(), "each role request, turning just-in-time access on and each decision ask the user once")

	// Once the work is done, the session revokes the grant it was given.
	revoked := callAPIOnSession(ctx, t, session, "AccessGrantService/RevokeAccessGrant", map[string]any{"name": pending.Name})
	a.Equal(http.StatusOK, revoked.Status, revoked.Error)
	after, err := ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_REVOKED, after.Status)

	// The request was approved, so the user can have the grant back.
	notReactivated, reactivated := callToolOnSession(ctx, t, session, "administer_workspace", map[string]any{
		"operationId": "AccessGrantService/ActivateAccessGrant", "body": map[string]any{"name": pending.Name},
	})
	a.False(notReactivated, reactivated)
	a.Contains(shown.Load(), "Reactivate an access grant")
	after, err = ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_ACTIVE, after.Status)

	consoleRequest := func() *v1pb.AccessGrant {
		granted, err := consoleCreate()
		a.NoError(err)
		return granted
	}
	consolePending := consoleRequest()
	a.Equal(v1pb.AccessGrant_PENDING, consolePending.Status, "under the seeded rule, a console request waits as before")
	consoleIssue, err := ctl.issueServiceClient.GetIssue(ctx, &v1pb.GetIssueRequest{Name: consolePending.Issue})
	a.NoError(err)
	a.Equal([]string{"roles/projectOwner"}, consoleIssue.GetApprovalTemplate().GetFlow().GetRoles())

	for _, tc := range []struct {
		name  string
		rules []*v1pb.WorkspaceApprovalSetting_Rule
	}{
		{"a rule that names no approver", []*v1pb.WorkspaceApprovalSetting_Rule{{
			Source:    v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
			Condition: &expr.Expr{Expression: "true"},
			Template:  &v1pb.ApprovalTemplate{Flow: &v1pb.ApprovalFlow{}},
		}}},
		{"no rule at all", nil},
	} {
		_, err := ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name: "settings/WORKSPACE_APPROVAL",
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_WorkspaceApproval{
					WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{Rules: tc.rules},
				}},
			},
		})
		a.NoError(err, tc.name)
		grantsBefore, issuesBefore := rowCounts()
		refused := callAPIOnSession(ctx, t, session, "AccessGrantService/CreateAccessGrant", requestAccess)
		a.Equal(http.StatusBadRequest, refused.Status, tc.name)
		a.Contains(refused.Error, "administer_workspace", tc.name)
		grantsAfter, issuesAfter := rowCounts()
		a.Equal(grantsBefore, grantsAfter, "%s: a refused request leaves no access grant", tc.name)
		a.Equal(issuesBefore, issuesAfter, "%s: a refused request leaves no issue", tc.name)
		a.Equal(v1pb.AccessGrant_ACTIVE, consoleRequest().Status, "%s: a console request is granted at once, as before", tc.name)

		failed, granted := callToolOnSession(ctx, t, session, "request_access_grant", map[string]any{
			"database": target, "statement": "SELECT 1", "reason": "the agent needs one read", "durationHours": 2,
		})
		a.False(failed, granted)
		a.Contains(shown.Load(), "Request access, as demo@example.com?\nIt will be granted without approval. It ends after 2 hours.", tc.name)
		a.Contains(shown.Load(), target, tc.name)
		a.Contains(shown.Load(), "SELECT 1", tc.name)
		a.Contains(granted, "It applies now", tc.name)
		grantsGranted, _ := rowCounts()
		a.Equal(grantsAfter+2, grantsGranted, "%s: the confirmed request is filed, beside the console's", tc.name)
	}
}

// A project developer cannot get access grants, but the approval rule may still
// name developers, and the console shows a requester their own grant.
func TestMCPDeveloperApprovesTheirOwnAccessRequest(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		ProjectId: "mcp-developer-grant",
		Project:   &v1pb.Project{Title: "MCP developer grant", AllowSelfApproval: true},
	})
	a.NoError(err)
	a.NoError(ctl.allowJustInTimeAccess(ctx, project))
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))
	_, err = ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: "settings/WORKSPACE_APPROVAL",
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_WorkspaceApproval{
				WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{Rules: []*v1pb.WorkspaceApprovalSetting_Rule{{
					Source:    v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
					Condition: &expr.Expr{Expression: "true"},
					Template:  &v1pb.ApprovalTemplate{Flow: &v1pb.ApprovalFlow{Roles: []string{"roles/projectDeveloper"}}},
				}}},
			}},
		},
	})
	a.NoError(err)

	instance := createPgInstance(ctx, t, ctl, "instance")
	dbName := generateRandomString("db")
	a.NoError(ctl.createDatabase(ctx, project, instance, nil, dbName, ""))

	email, password := "developer@example.com", "1024bytebase"
	developer, err := ctl.userServiceClient.CreateUser(ctx, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Password: password, Title: "Developer"},
	})
	a.NoError(err)
	_, err = ctl.addMemberToWorkspaceIAM(ctx, developer.Workspace, "user:"+email, "roles/workspaceMember")
	a.NoError(err)
	policy, err := ctl.projectServiceClient.GetIamPolicy(ctx, &v1pb.GetIamPolicyRequest{Resource: project.Name})
	a.NoError(err)
	policy.Bindings = append(policy.Bindings, &v1pb.Binding{Role: "roles/projectDeveloper", Members: []string{"user:" + email}})
	_, err = ctl.projectServiceClient.SetIamPolicy(ctx, &v1pb.SetIamPolicyRequest{Resource: project.Name, Policy: policy})
	a.NoError(err)
	login, err := ctl.authServiceClient.Login(ctx, &v1pb.LoginRequest{Email: email, Password: password})
	a.NoError(err)

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, login.Token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()
	filed := callAPIOnSession(ctx, t, session, "AccessGrantService/CreateAccessGrant", map[string]any{
		"parent": project.Name,
		"accessGrant": map[string]any{
			"targets": []string{fmt.Sprintf("%s/databases/%s", instance.Name, dbName)},
			"query":   "SELECT 1",
			"reason":  "the agent needs one read",
			"ttl":     "3600s",
		},
	})
	a.Equal(http.StatusOK, filed.Status, filed.Error)
	var pending v1pb.AccessGrant
	a.NoError(common.ProtojsonUnmarshaler.Unmarshal([]byte(filed.RawResponse), &pending))
	read := callAPIOnSession(ctx, t, session, "AccessGrantService/GetAccessGrant", map[string]any{"name": pending.Name})
	a.Equal(http.StatusForbidden, read.Status, "a project developer cannot get access grants: %s", read.Error)

	failed, text := decideIssueOnSession(ctx, t, session, pending.Issue, "approve")
	a.False(failed, text)
	a.Contains(text, "Approved "+pending.Issue)
	a.Equal(int32(1), asked.Load(), "the user is shown the request and asked once")
	approved, err := ctl.accessGrantServiceClient.GetAccessGrant(ctx, &v1pb.GetAccessGrantRequest{Name: pending.Name})
	a.NoError(err)
	a.Equal(v1pb.AccessGrant_ACTIVE, approved.Status)
}

func decideIssueOnSession(ctx context.Context, t *testing.T, session *mcp.ClientSession, issue, decision string) (bool, string) {
	t.Helper()
	return callToolOnSession(ctx, t, session, "decide_issue", map[string]any{"issue": issue, "decision": decision})
}

// callToolOnSession runs an MCP tool and returns whether it reported an error,
// with the text an agent would read.
func callToolOnSession(ctx context.Context, t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) (bool, string) {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	require.NoError(t, err)
	var texts []string
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
		}
	}
	return result.IsError, strings.Join(texts, "")
}

// TestMCPAsksBeforeAnIssuelessRollout covers a release-backed plan, the one
// issueless plan that still deploys when the project requires issue approval.
func TestMCPAsksBeforeAnIssuelessRollout(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	target := ctl.createTestDatabase(ctx, t).Name

	project := ctl.project
	project.RequireIssueApproval = true
	updated, err := ctl.projectServiceClient.UpdateProject(ctx, &v1pb.UpdateProjectRequest{
		Project:    project,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"require_issue_approval"}},
	})
	a.NoError(err)
	a.True(updated.RequireIssueApproval)

	releaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, &v1pb.CreateReleaseRequest{
		Parent: ctl.project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_VERSIONED,
			Files: []*v1pb.Release_File{{
				Path:      "migrations/001__mcp_rollout_guard.sql",
				Version:   "001",
				Statement: []byte("CREATE TABLE mcp_rollout_guard(id INT);"),
			}},
		},
	})
	a.NoError(err)
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan: &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{
			Id: uuid.NewString(),
			Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
				ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
					Targets: []string{target},
					Release: releaseResp.Name,
				},
			},
		}}},
	})
	a.NoError(err)

	session := openMCPSession(ctx, t, ctl, ctl.authInterceptor.token)
	defer session.Close()

	rollout := callAPIOnSession(ctx, t, session, "RolloutService/CreateRollout", map[string]any{
		"parent": planResp.Name,
	})
	a.Equal(http.StatusForbidden, rollout.Status,
		"a client that cannot ask must not deploy past the approval the project requires: %s", rollout.Error)
	a.Contains(rollout.Error, "plan with no issue")
	a.Contains(rollout.Error, "Bytebase console", "the denial must name where the human can do it instead")

	var asked []string
	answer := "decline"
	asking := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked = append(asked, req.Params.Message)
			return &mcp.ElicitResult{Action: answer, Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer asking.Close()
	create := map[string]any{"operationId": "RolloutService/CreateRollout", "body": map[string]any{"parent": planResp.Name}}
	isError, text := callToolOnSession(ctx, t, asking, "administer_workspace", create)
	a.False(isError, text)
	a.Contains(text, "Not rolled out")
	a.Len(asked, 1)
	a.Contains(asked[0], "Nobody approved it. This project requires approval.")
	plan, err := ctl.planServiceClient.GetPlan(ctx, &v1pb.GetPlanRequest{Name: planResp.Name})
	a.NoError(err)
	a.False(plan.HasRollout)

	answer = "accept"
	isError, text = callToolOnSession(ctx, t, asking, "administer_workspace", create)
	a.False(isError, text)
	a.Contains(text, "Created the rollout")
	plan, err = ctl.planServiceClient.GetPlan(ctx, &v1pb.GetPlanRequest{Name: planResp.Name})
	a.NoError(err)
	a.True(plan.HasRollout)

	// The console asks nothing.
	consoleRollout, err := ctl.rolloutServiceClient.CreateRollout(ctx, &v1pb.CreateRolloutRequest{
		Parent: planResp.Name,
	})
	a.NoError(err)
	a.NotEmpty(consoleRollout.Name)
}

// TestMCPDefaultRowIsReadOnly pins the safe default persisted by workspace
// creation: a workspace whose admin never changed MCP does not serve WRITE.
//
// Every other gate test now sets a ceiling explicitly, which is right — each is
// about what a NAMED ceiling serves, and depending on the default made them say
// less than their names claimed. This keeps the persisted default on the live
// path, so changing workspace creation would be caught.
func TestMCPDefaultRowIsReadOnly(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		ProjectId: "mcp-unset",
		Project:   &v1pb.Project{Title: "MCP default ceiling"},
	})
	a.NoError(err)

	// No setMCPCapability anywhere in this test: workspace creation owns the
	// explicit READ_ONLY fixture.
	setting, err := ctl.getMCPSetting(ctx)
	a.NoError(err)
	a.Equal(v1pb.MCPSetting_READ_ONLY, setting.GetCapability())

	session := openMCPSession(ctx, t, ctl, ctl.authInterceptor.token)
	defer session.Close()

	sheet := callAPIOnSession(ctx, t, session, "SheetService/CreateSheet", map[string]any{
		"parent": project.Name,
		"sheet":  map[string]any{"content": base64.StdEncoding.EncodeToString([]byte("SELECT 1;"))},
	})
	a.Equal(http.StatusForbidden, sheet.Status,
		"the default READ_ONLY policy must refuse a WRITE method: %s", sheet.Error)
}

// TestMCPGrantsAndRevokesAMaskingExemption drives both exemption tools over one
// live session, and pins that call_api cannot write the policy itself.
func TestMCPGrantsAndRevokesAMaskingExemption(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		ProjectId: "mcp-exemption",
		Project:   &v1pb.Project{Title: "MCP exemption"},
	})
	a.NoError(err)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))
	instance := createPgInstance(ctx, t, ctl, "instance")
	dbName := generateRandomString("db")
	a.NoError(ctl.createDatabase(ctx, project, instance, nil, dbName, ""))
	database := fmt.Sprintf("%s/databases/%s", instance.Name, dbName)
	policyName := project.Name + "/policies/masking_exemption"

	var asked atomic.Int32
	session := openMCPSessionWithOptions(ctx, t, ctl, ctl.authInterceptor.token, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "apply"}}, nil
		},
	})
	defer session.Close()

	direct := callAPIOnSession(ctx, t, session, "OrgPolicyService/UpdatePolicy", map[string]any{
		"policy":       map[string]any{"name": policyName, "type": "MASKING_EXEMPTION", "maskingExemptionPolicy": map[string]any{}},
		"updateMask":   "maskingExemptionPolicy",
		"allowMissing": true,
	})
	a.Equal(http.StatusForbidden, direct.Status, direct.Error)
	a.Contains(direct.Error, "grant_masking_exemption")

	failed, granted := callToolOnSession(ctx, t, session, "grant_masking_exemption", map[string]any{
		"project": project.Name, "member": "user:demo@example.com", "database": database,
		"table": "employee", "columns": []string{"salary", "bonus"}, "expireTime": "2099-01-01T00:00:00Z",
	})
	a.False(failed, granted)
	policy, err := ctl.orgPolicyServiceClient.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	exemptions := policy.GetMaskingExemptionPolicy().GetExemptions()
	a.Len(exemptions, 1)
	a.Equal([]string{"user:demo@example.com"}, exemptions[0].Members)
	condition := exemptions[0].GetCondition().GetExpression()
	a.Equal(fmt.Sprintf(`request.time < timestamp("2099-01-01T00:00:00.000Z") && (resource.instance_id == %q && resource.database_name == %q && resource.table_name == "employee" && resource.column_name in ["salary", "bonus"])`,
		strings.TrimPrefix(instance.Name, "instances/"), dbName), condition)

	failed, revoked := callToolOnSession(ctx, t, session, "revoke_masking_exemption", map[string]any{
		"project": project.Name, "member": "user:demo@example.com", "condition": condition,
	})
	a.False(failed, revoked)
	policy, err = ctl.orgPolicyServiceClient.GetPolicy(ctx, &v1pb.GetPolicyRequest{Name: policyName})
	a.NoError(err)
	a.Empty(policy.GetMaskingExemptionPolicy().GetExemptions())
	a.Equal(int32(2), asked.Load(), "the grant and the revoke each ask the user once")
}

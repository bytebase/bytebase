package v1

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSearchMyAccessGrantsQueryHash(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "caller@example.com"})
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default'), ('other');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('grant-project', 'default', 'Grant Project'),
			('other-project', 'default', 'Other Project'),
			('foreign-project', 'other', 'Foreign Project');
	`)
	require.NoError(t, err)
	statement := "SELECT '" + strings.Repeat("x", 110_000) + "' AS v"
	expire := time.Now().Add(time.Hour)
	create := func(project, creator, schema string, expiry time.Time) *store.AccessGrantMessage {
		t.Helper()
		grant, err := stores.CreateAccessGrant(ctx, &store.AccessGrantMessage{
			ProjectID: project, Creator: creator, Status: storepb.AccessGrant_ACTIVE, ExpireTime: &expiry,
			Payload: &storepb.AccessGrantPayload{
				Query: "\v\n" + statement + "\r\f", Targets: []string{"instances/test/databases/db"},
				Schema: schema, Export: true,
			},
		})
		require.NoError(t, err)
		return grant
	}
	matched := create("grant-project", "caller@example.com", "public", expire)
	create("grant-project", "other@example.com", "public", expire)
	create("other-project", "caller@example.com", "public", expire)
	create("foreign-project", "caller@example.com", "public", expire)
	create("grant-project", "caller@example.com", "", expire)
	create("grant-project", "caller@example.com", "public", time.Now().Add(-time.Hour))
	service := &AccessGrantService{store: stores}
	filter := fmt.Sprintf(`query_hash == "%x" && schema == "public" && container == "" && target == "instances/test/databases/db" && status == "ACTIVE" && export == true`, sha256.Sum256([]byte(statement)))
	response, err := service.SearchMyAccessGrants(ctx, &v1pb.SearchMyAccessGrantsRequest{
		Parent: "projects/grant-project", Filter: filter, PageSize: 1,
	})
	require.NoError(t, err)
	require.Len(t, response.AccessGrants, 1)
	require.Equal(t, "projects/grant-project/accessGrants/"+matched.ID, response.AccessGrants[0].Name)
	require.Empty(t, response.NextPageToken)
	response, err = service.SearchMyAccessGrants(ctx, &v1pb.SearchMyAccessGrantsRequest{
		Parent: "projects/foreign-project", Filter: filter,
	})
	require.NoError(t, err)
	require.Empty(t, response.AccessGrants)
}

func TestValidateAccessGrantTargets(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `
		UPDATE instance SET metadata = '{"engine": "POSTGRES"}' WHERE resource_id = 'prod';
		UPDATE instance SET metadata = '{"engine": "MONGODB"}' WHERE resource_id = 'staging';
	`)
	require.NoError(t, err)
	service := &AccessGrantService{store: stores}

	notFound := func(name, project string) string {
		return fmt.Sprintf("not_found: database %q not found in project %q", name, project)
	}
	notCanonical := func(name string) string {
		return fmt.Sprintf("invalid_argument: target %q is not canonical for its instance", name)
	}
	for _, tc := range []struct {
		name       string
		project    string
		targets    []string
		wantEngine storepb.Engine
		wantErr    string
	}{
		{name: "valid, with a duplicate", targets: []string{prodApp, teamApp, stagingApp, prodApp}, wantEngine: storepb.Engine_POSTGRES},
		{name: "engine of the first target", targets: []string{stagingApp, prodApp}, wantEngine: storepb.Engine_MONGODB},
		{name: "missing before malformed", targets: []string{prodApp, prodMissing, "malformed"}, wantErr: notFound(prodMissing, "project-a")},
		{name: "malformed before missing", targets: []string{prodApp, "malformed", prodMissing}, wantErr: `invalid_argument: invalid target "malformed": invalid request "malformed"`},
		{name: "name exists on another instance only", targets: []string{prodOrders, stagingOrders}, wantErr: notFound(stagingOrders, "project-a")},
		{name: "another project", targets: []string{prodHidden, prodMissing}, wantErr: notFound(prodHidden, "project-a")},
		{name: "another workspace", targets: []string{foreignApp}, wantErr: notFound(foreignApp, "project-a")},
		{name: "deleted database", targets: []string{prodDropped}, wantErr: notFound(prodDropped, "project-a")},
		{name: "archived instance", targets: []string{archivedApp}, wantErr: notFound(archivedApp, "project-a")},
		{name: "project instance without its project", targets: []string{teamAppBare, prodMissing}, wantErr: notCanonical(teamAppBare)},
		{name: "missing before not canonical", targets: []string{prodMissing, teamAppBare}, wantErr: notFound(prodMissing, "project-a")},
		{name: "workspace instance through a project", targets: []string{"projects/project-a/" + prodApp}, wantErr: notCanonical("projects/project-a/" + prodApp)},
		{name: "target naming another project", targets: []string{teamAppWrong}, wantErr: notFound(teamAppWrong, "project-a")},
		{name: "project instance through another project", project: "project-b", targets: []string{teamAppWrong}, wantErr: notFound(teamAppWrong, "project-b")},
	} {
		project := tc.project
		if project == "" {
			project = "project-a"
		}
		_, engine, err := service.validateAccessGrantTargets(ctx, project, tc.targets)
		if tc.wantErr != "" {
			require.EqualError(t, err, tc.wantErr, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.wantEngine, engine, tc.name)
	}
}

func TestIsReadOnlyStatementForAccessGrantRejectsDocumentEngineWriteStatements(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		engine    storepb.Engine
		statement string
	}{
		{
			name:      "MongoDB DML",
			engine:    storepb.Engine_MONGODB,
			statement: `db.users.insertOne({name: "Bytebase"})`,
		},
		{
			name:      "MongoDB DDL",
			engine:    storepb.Engine_MONGODB,
			statement: `db.createCollection("users")`,
		},
		{
			name:      "Elasticsearch DML",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "POST /users/_doc\n{\"name\":\"Bytebase\"}",
		},
		{
			name:      "Elasticsearch DDL",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "PUT /users",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			readOnly, err := isReadOnlyStatementForAccessGrant(context.Background(), tc.engine, tc.statement)
			require.NoError(t, err)
			require.False(t, readOnly)
		})
	}
}

func TestIsReadOnlyStatementForAccessGrantAllowsDocumentEngineReadStatements(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		engine    storepb.Engine
		statement string
	}{
		{
			name:      "MongoDB read",
			engine:    storepb.Engine_MONGODB,
			statement: `db.users.find({})`,
		},
		{
			name:      "Elasticsearch read",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "GET /users/_search",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			readOnly, err := isReadOnlyStatementForAccessGrant(context.Background(), tc.engine, tc.statement)
			require.NoError(t, err)
			require.True(t, readOnly)
		})
	}
}

func TestIsReadOnlyStatementForAccessGrantOnSQLServer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		statement string
		readOnly  bool
	}{
		{statement: "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED\nSELECT id FROM t", readOnly: true},
		{statement: "SET NOCOUNT ON; SELECT id FROM t", readOnly: true},
		{statement: "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED\nDELETE FROM t"},
		{statement: "DECLARE @n int = 1; SELECT @n"},
	}

	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			readOnly, err := isReadOnlyStatementForAccessGrant(context.Background(), storepb.Engine_MSSQL, tc.statement)
			require.NoError(t, err)
			require.Equal(t, tc.readOnly, readOnly)
		})
	}
}

func TestIsReadOnlyStatementForAccessGrantRejectsDocumentEngineInvalidStatements(t *testing.T) {
	t.Parallel()
	readOnly, err := isReadOnlyStatementForAccessGrant(context.Background(), storepb.Engine_ELASTICSEARCH, `db.users.find({})`)
	require.Error(t, err)
	require.False(t, readOnly)
}

// TestConvertToAccessGrantPropagatesPayloadFields pins the fix that
// `Reason` (alongside the existing Targets / Query / Unmask / Export)
// must be copied from the store payload onto the v1 message — otherwise
// frontend tooltips and audit displays that depend on the user-typed
// reason silently render empty.
func TestConvertToAccessGrantPropagatesPayloadFields(t *testing.T) {
	t.Parallel()
	expire := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	msg := &store.AccessGrantMessage{
		ProjectID:  "proj",
		ID:         "ag1",
		Creator:    "dev@example.com",
		Status:     storepb.AccessGrant_ACTIVE,
		ExpireTime: &expire,
		Payload: &storepb.AccessGrantPayload{
			Targets:   []string{"instances/inst/databases/db"},
			Query:     "SELECT * FROM t",
			Unmask:    true,
			Export:    true,
			Reason:    "investigating PR-1234",
			Schema:    "APP",
			Container: "orders",
		},
	}

	ag := convertToAccessGrant(msg)

	require.Equal(t, []string{"instances/inst/databases/db"}, ag.Targets)
	require.Equal(t, "SELECT * FROM t", ag.Query)
	require.True(t, ag.Unmask)
	require.True(t, ag.Export)
	require.Equal(t, "investigating PR-1234", ag.Reason)
	require.Equal(t, "APP", ag.Schema)
	require.Equal(t, "orders", ag.Container)
}

// TestConvertToAccessGrantNilPayloadIsSafe guards the `if p := msg.Payload; p != nil`
// branch — a nil payload must not panic and payload-sourced fields stay zero.
func TestConvertToAccessGrantNilPayloadIsSafe(t *testing.T) {
	t.Parallel()
	msg := &store.AccessGrantMessage{
		ProjectID: "proj",
		ID:        "ag1",
		Creator:   "dev@example.com",
		Status:    storepb.AccessGrant_ACTIVE,
		Payload:   nil,
	}

	ag := convertToAccessGrant(msg)

	require.Empty(t, ag.Targets)
	require.Empty(t, ag.Query)
	require.False(t, ag.Unmask)
	require.False(t, ag.Export)
	require.Empty(t, ag.Reason)
	require.Empty(t, ag.Schema)
	require.Empty(t, ag.Container)
}

func TestRefuseAccessGrantWithoutJIT(t *testing.T) {
	t.Parallel()
	project := &store.ProjectMessage{ResourceID: "grant-project", Setting: &storepb.Project{}}
	err := refuseAccessGrantWithoutJIT(project)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), `just-in-time access is off for project "grant-project"`)
	require.Contains(t, err.Error(), `turn on "Allow access grants" in the project settings`)

	project.Setting.AllowJustInTimeAccess = true
	require.NoError(t, refuseAccessGrantWithoutJIT(project))
}

// changeToConfirm returns the form err asks the user to confirm.
func changeToConfirm(t *testing.T, err error) *auth.MCPChange {
	t.Helper()
	var refusal *connect.Error
	require.ErrorAs(t, err, &refusal)
	for _, detail := range refusal.Details() {
		value, valueErr := connectproto.UnmarshalErrorDetail(detail)
		require.NoError(t, valueErr)
		if info, ok := value.(*errdetails.ErrorInfo); ok {
			if change := auth.MCPChangeFromErrorInfo(info); change != nil {
				return change
			}
		}
	}
	require.Fail(t, "the error asks for no confirmation", "%v", err)
	return nil
}

func TestMCPAsksBeforeUnattendedAccess(t *testing.T) {
	t.Parallel()
	noTemplate := &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
	noApprover := &storepb.IssuePayloadApproval{
		ApprovalFindingDone: true,
		ApprovalTemplate:    &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{}},
	}
	ownerApproves := &storepb.IssuePayloadApproval{
		ApprovalFindingDone: true,
		ApprovalTemplate:    &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
	}
	grant := &v1pb.AccessGrant{
		Targets: []string{prodApp, prodOrders}, Query: "SELECT 1", Schema: "public", Unmask: true,
		Expiration: &v1pb.AccessGrant_Ttl{Ttl: durationpb.New(4 * time.Hour)},
	}
	procedure := v1connect.AccessGrantServiceCreateAccessGrantProcedure
	request := &v1pb.CreateAccessGrantRequest{Parent: "projects/project-a", AccessGrant: grant}
	console := contextWithAuth(&common.AuthContext{})

	require.NoError(t, confirmUnattendedAccess(mcpSessionContext(), procedure, request, ownerApproves, grant), "a person approves it")
	require.NoError(t, confirmUnattendedAccess(console, procedure, request, noTemplate, grant), "the console does not ask")
	require.Empty(t, changeToConfirm(t, confirmUnattendedAccess(auth.WithMCPAnswered(mcpSessionContext()), procedure, request, ownerApproves, grant)).Digest, "the user answered about access with no approval, not a request for it")
	confirmed := auth.WithMCPConfirmedDecision(mcpSessionContext(), auth.MCPConfirmedDecision{Procedure: procedure, Request: auth.MCPRequestDigest(request)})
	require.Empty(t, changeToConfirm(t, confirmUnattendedAccess(confirmed, procedure, request, ownerApproves, grant)).Digest, "the rules changed before the write")
	withExport := proto.CloneOf(grant)
	withExport.Export = true
	require.Equal(t, "Request unmasked access with export", changeToConfirm(t, confirmUnattendedAccess(mcpSessionContext(), procedure, request, noTemplate, withExport)).Title)
	noFlow := &storepb.IssuePayloadApproval{ApprovalFindingDone: true, ApprovalTemplate: &storepb.ApprovalTemplate{}}
	require.Equal(t, connect.CodeInternal, connect.CodeOf(confirmUnattendedAccess(mcpSessionContext(), procedure, request, noFlow, grant)))

	for name, approval := range map[string]*storepb.IssuePayloadApproval{"no rule": noTemplate, "a rule that names no approver": noApprover} {
		err := confirmUnattendedAccess(mcpSessionContext(), procedure, request, approval, grant)
		change := changeToConfirm(t, err)
		require.Equal(t, "Request unmasked access", change.Title, name)
		require.Equal(t, []auth.MCPAction{auth.MCPActionRequestAccess}, change.Actions, name)
		require.Equal(t, []auth.MCPFact{
			{Text: "It will be granted without approval. It ends after 4 hours.", Leads: true},
			{Text: `On "instances/prod/databases/app", "instances/prod/databases/orders"`, Leads: true},
			{Text: `Schema: "public"`},
			{Text: `Query: "SELECT 1"`},
		}, change.Facts, name)

		confirm := func(sent *v1pb.CreateAccessGrantRequest) context.Context {
			return auth.WithMCPConfirmedDecision(mcpSessionContext(), auth.MCPConfirmedDecision{
				Procedure: procedure, Request: auth.MCPRequestDigest(sent), Actions: change.Actions, Digest: change.Digest,
			})
		}
		require.NoError(t, confirmUnattendedAccess(confirm(request), procedure, request, approval, grant), name)
		wider := proto.CloneOf(request)
		wider.AccessGrant.Query = "SELECT 2"
		require.Error(t, confirmUnattendedAccess(confirm(request), procedure, wider, approval, wider.AccessGrant), name)
	}
}

func TestActivateAccessGrant(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO principal (name, email, password_hash) VALUES ('Alice', 'alice@example.com', 'unused')`)
	require.NoError(t, err)
	licenses := newEnterpriseLicenseService(ctx, t, stores)
	service := NewAccessGrantService(stores, licenses, nil, nil)
	forms := newMCPForms(stores, licenses, iam.NewManager(stores, false), &config.Profile{}, nil)
	mcpCtx := overMCP(ctx)

	waiting := &storepb.IssuePayloadApproval{
		ApprovalFindingDone: true,
		ApprovalTemplate:    &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
	}
	approved := proto.CloneOf(waiting)
	approved.Approvers = []*storepb.IssuePayloadApproval_Approver{{Status: storepb.IssuePayloadApproval_Approver_APPROVED, Principal: "users/alice@example.com"}}
	rejected := proto.CloneOf(waiting)
	rejected.Approvers = []*storepb.IssuePayloadApproval_Approver{{Status: storepb.IssuePayloadApproval_Approver_REJECTED, Principal: "users/alice@example.com"}}
	noApprover := &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)

	const active, pending, revoked = storepb.AccessGrant_ACTIVE, storepb.AccessGrant_PENDING, storepb.AccessGrant_REVOKED
	for _, tc := range []struct {
		name     string
		status   storepb.AccessGrant_Status
		expires  *time.Time
		approval *storepb.IssuePayloadApproval
		noIssue  bool
		wantErr  string
	}{
		{name: "revoked, its request approved", status: revoked, expires: &future, approval: approved},
		{name: "revoked, its request needing no approval", status: revoked, expires: &future, approval: noApprover},
		{name: "revoked, its request waiting", status: revoked, expires: &future, approval: waiting, wantErr: "was not approved"},
		{name: "revoked, its request rejected", status: revoked, expires: &future, approval: rejected, wantErr: "was not approved"},
		{name: "revoked, with no request", status: revoked, expires: &future, noIssue: true, wantErr: "was not approved"},
		{name: "revoked, its request approved, expired", status: revoked, expires: &past, approval: approved, wantErr: "has expired"},
		{name: "pending", status: pending, expires: &future, approval: waiting, wantErr: "is waiting for approval"},
		{name: "active", status: active, expires: &future, approval: approved},
		{name: "active, expired", status: active, expires: &past, approval: approved, wantErr: "has expired"},
	} {
		grant, err := stores.CreateAccessGrant(ctx, &store.AccessGrantMessage{
			ProjectID: "project-a", Creator: "alice@example.com", Status: tc.status, ExpireTime: tc.expires, Payload: &storepb.AccessGrantPayload{},
		})
		require.NoError(t, err, tc.name)
		if !tc.noIssue {
			issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
				ProjectID: "project-a", CreatorEmail: "alice@example.com", Title: tc.name, Type: storepb.Issue_ACCESS_GRANT,
				Payload: &storepb.Issue{Approval: tc.approval, AccessGrantId: grant.ID},
			})
			require.NoError(t, err, tc.name)
			_, err = stores.UpdateAccessGrant(ctx, grant.ID, &store.UpdateAccessGrantMessage{Payload: &storepb.AccessGrantPayload{IssueId: int64(issue.UID)}})
			require.NoError(t, err, tc.name)
		}

		request := &v1pb.ActivateAccessGrantRequest{Name: "projects/project-a/accessGrants/" + grant.ID}
		refused := tc.wantErr
		if refused == "" && tc.status == active {
			refused = "already as the request asks"
		}
		change, _, err := forms.describe(mcpCtx, v1connect.AccessGrantServiceActivateAccessGrantProcedure, request)
		if refused == "" {
			require.NoError(t, err, tc.name)
			require.NotNil(t, change, tc.name)
		} else {
			require.ErrorContains(t, err, refused, "%s: refused before the user is asked", tc.name)
		}
		got, err := service.ActivateAccessGrant(ctx, request)
		stored, readErr := stores.GetAccessGrant(ctx, &store.FindAccessGrantMessage{ID: &grant.ID})
		require.NoError(t, readErr, tc.name)
		if tc.wantErr != "" {
			require.ErrorContains(t, err, tc.wantErr, tc.name)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), tc.name)
			require.Equal(t, tc.status, stored.Status, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		require.Equal(t, v1pb.AccessGrant_ACTIVE, got.Status, tc.name)
		require.Equal(t, active, stored.Status, tc.name)
		require.WithinDuration(t, future, *stored.ExpireTime, time.Millisecond, tc.name)
	}
}

func TestMCPRetryOfAnAccessOrRoleRequest(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO principal (name, email, password_hash) VALUES ('Alice', 'alice@example.com', 'unused')`)
	require.NoError(t, err)
	setRules := func(rules ...*storepb.WorkspaceApprovalSetting_Rule) {
		_, err := stores.UpsertSetting(ctx, &store.SettingMessage{
			Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: &storepb.WorkspaceApprovalSetting{Rules: rules},
		})
		require.NoError(t, err)
	}
	setRules()
	service := newIssueServiceForTest(t, stores)
	service.licenseService = newEnterpriseLicenseService(ctx, t, stores)

	grant, err := stores.CreateAccessGrant(ctx, &store.AccessGrantMessage{
		ProjectID: "project-a", Creator: "alice@example.com", Status: storepb.AccessGrant_PENDING,
		Payload: &storepb.AccessGrantPayload{Targets: []string{prodApp}, Query: "SELECT 1", RequestedDuration: durationpb.New(time.Hour)},
	})
	require.NoError(t, err)
	unfinished := func(issueType storepb.Issue_Type, payload *storepb.Issue) *v1pb.RetryIssueApprovalRequest {
		payload.Approval = &storepb.IssuePayloadApproval{}
		issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
			ProjectID: "project-a", CreatorEmail: "alice@example.com", Title: "a request", Type: issueType, Payload: payload,
		})
		require.NoError(t, err)
		return &v1pb.RetryIssueApprovalRequest{Name: common.FormatIssue("project-a", int64(issue.UID))}
	}
	mcpCtx := overMCP(ctx)
	mcpCtx = context.WithValue(mcpCtx, common.UserContextKey, &store.UserMessage{Email: "alice@example.com"})

	// The request is stored without the end its duration sets, as before the
	// server limited conditions.
	roleRequest := unfinished(storepb.Issue_ROLE_GRANT, &storepb.Issue{RoleGrant: &storepb.RoleGrant{
		Role: "roles/projectOwner", User: "users/alice@example.com", Expiration: durationpb.New(time.Hour),
	}})
	_, roleIssueUID, err := common.GetProjectIDIssueUID(roleRequest.Name)
	require.NoError(t, err)
	getRoleIssue := func() *store.IssueMessage {
		issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}, UID: &roleIssueUID})
		require.NoError(t, err)
		return issue
	}
	_, err = service.RetryIssueApproval(mcpCtx, roleRequest)
	roleChange := changeToConfirm(t, err)
	require.Equal(t, `Request role "projectOwner" in project "project-a"`, roleChange.Title)
	require.Equal(t, []auth.MCPAction{auth.MCPActionRequestAccess}, roleChange.Actions)
	ends := getRoleIssue().CreatedAt.Add(time.Hour).UTC().Format("2006-01-02 15:04 MST")
	require.Contains(t, roleChange.Facts, auth.MCPFact{Text: fmt.Sprintf("It will be granted without approval. It ends %s.", ends), Leads: true})
	require.False(t, getRoleIssue().Payload.GetApproval().GetApprovalFindingDone())
	confirmedRole := auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{
		Procedure: v1connect.IssueServiceRetryIssueApprovalProcedure, Request: auth.MCPRequestDigest(roleRequest), Actions: roleChange.Actions, Digest: roleChange.Digest,
	})
	for _, asked := range []context.Context{mcpCtx, confirmedRole} {
		_, err = service.RetryIssueApproval(withMCPSettings(asked, customizedCeiling(mcpRowsWithout(mcpRowReadChanges)...).setting), roleRequest)
		require.ErrorContains(t, err, `IssueService/GetIssue uses "`+auth.MCPRowLabel(mcpRowReadChanges))
		require.False(t, getRoleIssue().Payload.GetApproval().GetApprovalFindingDone())
	}
	_, err = service.RetryIssueApproval(confirmedRole, roleRequest)
	require.NoError(t, err)
	require.Equal(t, storepb.Issue_DONE, getRoleIssue().Status)
	policy, err := stores.GetProjectIamPolicy(ctx, "default", "project-a")
	require.NoError(t, err)
	require.Len(t, policy.Policy.GetBindings(), 1)
	require.Equal(t, []string{"users/alice@example.com"}, policy.Policy.GetBindings()[0].Members)

	request := unfinished(storepb.Issue_ACCESS_GRANT, &storepb.Issue{AccessGrantId: grant.ID})
	_, err = service.RetryIssueApproval(withMCPSettings(mcpCtx, customizedCeiling(mcpRowsWithout(mcpRowReadChanges)...).setting), request)
	require.ErrorContains(t, err, `IssueService/GetIssue uses "`+auth.MCPRowLabel(mcpRowReadChanges))
	_, err = service.RetryIssueApproval(mcpCtx, request)
	change := changeToConfirm(t, err)
	require.Equal(t, "Request access", change.Title)
	require.Contains(t, change.Facts, auth.MCPFact{Text: `On "instances/prod/databases/app"`, Leads: true})
	stored, err := stores.GetAccessGrant(ctx, &store.FindAccessGrantMessage{ID: &grant.ID})
	require.NoError(t, err)
	require.Equal(t, storepb.AccessGrant_PENDING, stored.Status)

	setRules(&storepb.WorkspaceApprovalSetting_Rule{
		Source: storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS, Condition: &expr.Expr{Expression: "true"},
		Template: &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
	})
	_, issueUID, err := common.GetProjectIDIssueUID(request.Name)
	require.NoError(t, err)
	issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}, UID: &issueUID})
	require.NoError(t, err)
	require.NoError(t, service.checkMCPApprovalRetry(mcpCtx, request, issue), "a rule that names an approver leaves the request waiting")

	answered := auth.WithMCPAnswered(mcpCtx)
	require.Empty(t, changeToConfirm(t, service.checkMCPApprovalRetry(answered, request, issue)).Digest, "the answer was to access given at once")
	// The first retry finished this one, and the other asks nobody.
	databaseChange := unfinished(storepb.Issue_DATABASE_CHANGE, &storepb.Issue{})
	for _, other := range []*v1pb.RetryIssueApprovalRequest{roleRequest, databaseChange} {
		_, err = service.RetryIssueApproval(answered, other)
		require.Empty(t, changeToConfirm(t, err).Digest, "the answer was to another request")
	}
	_, changeUID, err := common.GetProjectIDIssueUID(databaseChange.Name)
	require.NoError(t, err)
	untouched, err := stores.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}, UID: &changeUID})
	require.NoError(t, err)
	require.False(t, untouched.Payload.GetApproval().GetApprovalFindingDone())

	setRules(roleRule(`resource.secret_factor == "payroll-db"`, "roles/projectOwner"))
	broken := unfinished(storepb.Issue_ROLE_GRANT, &storepb.Issue{RoleGrant: &storepb.RoleGrant{Role: "roles/projectOwner", User: "users/alice@example.com"}})
	_, err = service.RetryIssueApproval(mcpCtx, broken)
	require.ErrorContains(t, err, "secret_factor")
	_, err = service.RetryIssueApproval(withMCPSettings(mcpCtx, customizedCeiling(mcpRowsWithout(mcpRowReadPolicies)...).setting), broken)
	require.ErrorContains(t, err, "the approval rules could not be evaluated")
	require.NotContains(t, err.Error(), "secret_factor")

	setRules(roleRule("true", "roles/projectOwner"))
	waiting := unfinished(storepb.Issue_ROLE_GRANT, &storepb.Issue{RoleGrant: &storepb.RoleGrant{Role: "roles/projectOwner", User: "users/alice@example.com"}})
	retried, err := service.RetryIssueApproval(mcpCtx, waiting)
	require.NoError(t, err)
	require.Equal(t, v1pb.IssueStatus_OPEN, retried.Status)
	require.Equal(t, []string{"roles/projectOwner"}, retried.GetApprovalTemplate().GetFlow().GetRoles())
	policy, err = stores.GetProjectIamPolicy(ctx, "default", "project-a")
	require.NoError(t, err)
	require.Len(t, policy.Policy.GetBindings(), 1)
}

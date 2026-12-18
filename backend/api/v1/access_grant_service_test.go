package v1

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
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
	response, err := service.SearchMyAccessGrants(ctx, connect.NewRequest(&v1pb.SearchMyAccessGrantsRequest{
		Parent: "projects/grant-project", Filter: filter, PageSize: 1,
	}))
	require.NoError(t, err)
	require.Len(t, response.Msg.AccessGrants, 1)
	require.Equal(t, "projects/grant-project/accessGrants/"+matched.ID, response.Msg.AccessGrants[0].Name)
	require.Empty(t, response.Msg.NextPageToken)
	response, err = service.SearchMyAccessGrants(ctx, connect.NewRequest(&v1pb.SearchMyAccessGrantsRequest{
		Parent: "projects/foreign-project", Filter: filter,
	}))
	require.NoError(t, err)
	require.Empty(t, response.Msg.AccessGrants)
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

func TestRefuseUnattendedMCPAccessGrant(t *testing.T) {
	t.Parallel()
	mcpCtx := context.WithValue(context.Background(), common.AuthContextKey,
		&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{CorrelationID: "corr-grant"}})
	console := context.WithValue(context.Background(), common.AuthContextKey, &common.AuthContext{})
	noTemplate := &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
	noApprover := &storepb.IssuePayloadApproval{
		ApprovalFindingDone: true,
		ApprovalTemplate:    &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{}},
	}
	ownerApproves := &storepb.IssuePayloadApproval{
		ApprovalFindingDone: true,
		ApprovalTemplate:    &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
	}

	for name, tt := range map[string]struct {
		ctx      context.Context
		approval *storepb.IssuePayloadApproval
		code     connect.Code
	}{
		"an MCP request no rule sends to a person":        {mcpCtx, noTemplate, connect.CodePermissionDenied},
		"an MCP request whose rule names no approver":     {mcpCtx, noApprover, connect.CodePermissionDenied},
		"an MCP request a project owner approves":         {mcpCtx, ownerApproves, 0},
		"a console request no rule sends to a person":     {console, noTemplate, 0},
		"a request with no auth context":                  {context.Background(), noTemplate, 0},
		"a template with no flow is an error, not a pass": {mcpCtx, &storepb.IssuePayloadApproval{ApprovalFindingDone: true, ApprovalTemplate: &storepb.ApprovalTemplate{}}, connect.CodeInternal},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			marked := false
			err := refuseUnattendedMCPAccessGrant(common.WithSetPermissionDenied(tt.ctx, func() { marked = true }), tt.approval)
			require.Equal(t, tt.code == connect.CodePermissionDenied, marked, "only a policy refusal marks the request")
			if tt.code == 0 {
				require.NoError(t, err)
				return
			}
			require.Equal(t, tt.code, connect.CodeOf(err))
			if tt.code == connect.CodePermissionDenied {
				require.Contains(t, err.Error(), "no approval rule requires a person")
				require.Contains(t, err.Error(), "an approval rule that names an approver")
			}
		})
	}
}

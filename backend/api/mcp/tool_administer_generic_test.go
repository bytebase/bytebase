package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/google/go-cmp/cmp"
	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/bytebase/bytebase/backend/api/auth"
	apiv1 "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

// administration is a workspace whose administration the tool changes through
// the real gate, project limit, permission check and services. alice@example.com
// administers it, and it holds the project "hr".
type administration struct {
	db       *sql.DB
	stores   *store.Store
	endpoint string
	token    string
	// beforeSave, when set, runs after the confirmation check and before the handler.
	beforeSave func()
	profile    *config.Profile
}

type sampleManager struct{ sample.Manager }

func (sampleManager) CheckAvailable(context.Context) error { return nil }

func (sampleManager) ValidateInstanceRestore(context.Context, string, string) error { return nil }

func newAdministration(t *testing.T) *administration {
	t.Helper()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-test');
		INSERT INTO principal (name, email, password_hash) VALUES
			('Alice', 'alice@example.com', 'unused'), ('Bob', 'bob@example.com', 'unused'), ('Carol', 'carol@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('default-ws-test', 'ws-test', 'Default');`)
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "ws-test", storepb.Policy_WORKSPACE, common.FormatWorkspace("ws-test"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = []*storepb.Binding{
			{Role: "roles/workspaceAdmin", Members: []string{common.FormatUserEmail("alice@example.com")}},
			{Role: "roles/workspaceMember", Members: []string{common.FormatUserEmail("bob@example.com"), common.FormatUserEmail("carol@example.com")}},
		}
		return nil
	})
	require.NoError(t, err)
	for name, value := range map[storepb.SettingName]proto.Message{
		storepb.SettingName_SYSTEM:             &storepb.SystemSetting{License: devEnterpriseLicense},
		storepb.SettingName_WORKSPACE_APPROVAL: &storepb.WorkspaceApprovalSetting{},
		storepb.SettingName_WORKSPACE_PROFILE:  &storepb.WorkspaceProfileSetting{},
		storepb.SettingName_ENVIRONMENT: &storepb.EnvironmentSetting{Environments: []*storepb.EnvironmentSetting_Environment{
			{Id: "test", Title: "Test"}, {Id: "prod", Title: "Prod"},
		}},
		storepb.SettingName_MCP: &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE},
	} {
		_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: name, Workspace: "ws-test", Value: value})
		require.NoError(t, err)
	}
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	iamManager := iam.NewManager(stores, false)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)

	w := &administration{db: db, stores: stores, profile: profile}
	server := connect.NewServer(
		apiv1.ErrorInterceptor,
		auth.NewInternalMCPAuthInterceptor(stores, revalidationSecret, profile).Intercept,
		apiv1.NewInternalMCPGateInterceptor(stores),
		apiv1.NewMCPProjectLimitInterceptor(stores),
		apiv1.NewACLInterceptor(stores, revalidationSecret, iamManager, profile).Intercept,
		apiv1.NewMCPConfirmInterceptor(stores, licenses, iamManager, profile, sampleManager{}),
		func(next connect.ServerFunc) connect.ServerFunc {
			return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
				return next(ctx, spec, &common.HookedStream{ServerStream: stream, OnReceive: func(any) error {
					if w.beforeSave != nil {
						w.beforeSave()
					}
					return nil
				}})
			}
		},
	)
	v1connect.RegisterProjectServiceHandler(server, apiv1.NewProjectService(stores, profile, iamManager, nil, licenses))
	v1connect.RegisterSettingServiceHandler(server, apiv1.NewSettingService(stores, profile, licenses, iamManager))
	v1connect.RegisterServiceAccountServiceHandler(server, apiv1.NewServiceAccountService(stores, profile))
	v1connect.RegisterGroupServiceHandler(server, apiv1.NewGroupService(stores, iamManager, licenses))
	v1connect.RegisterDatabaseCatalogServiceHandler(server, apiv1.NewDatabaseCatalogService(stores))
	v1connect.RegisterRoleServiceHandler(server, apiv1.NewRoleService(stores, licenses))
	v1connect.RegisterUserServiceHandler(server, apiv1.NewUserService(stores, revalidationSecret, licenses, profile, iamManager))
	v1connect.RegisterWorkloadIdentityServiceHandler(server, apiv1.NewWorkloadIdentityService(stores, profile))
	v1connect.RegisterIdentityProviderServiceHandler(server, apiv1.NewIdentityProviderService(stores, licenses, profile))
	v1connect.RegisterReviewConfigServiceHandler(server, apiv1.NewReviewConfigService(stores))
	v1connect.RegisterDatabaseServiceHandler(server, apiv1.NewDatabaseService(stores, nil, profile, iamManager, licenses))
	v1connect.RegisterRevisionServiceHandler(server, apiv1.NewRevisionService(stores))
	v1connect.RegisterDatabaseGroupServiceHandler(server, apiv1.NewDatabaseGroupService(stores, licenses))
	v1connect.RegisterWorkspaceServiceHandler(server, apiv1.NewWorkspaceService(stores, iamManager, profile, licenses, nil))

	v1connect.RegisterOrgPolicyServiceHandler(server, apiv1.NewOrgPolicyService(stores, licenses, iamManager))
	v1connect.RegisterIssueServiceHandler(server, apiv1.NewIssueService(stores, nil, nil, licenses, iamManager, profile))
	v1connect.RegisterAccessGrantServiceHandler(server, apiv1.NewAccessGrantService(stores, licenses, nil, nil))

	factory := dbfactory.New(stores, licenses)
	v1connect.RegisterInstanceServiceHandler(server, apiv1.NewInstanceService(stores, revalidationSecret, profile, licenses, factory, schemasync.NewSyncer(stores, factory, licenses, nil), nil))

	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)

	s, err := NewServer(stores, profile, revalidationSecret, mux, licenses, apiv1.NewMCPProjectLimitCheck(stores))
	require.NoError(t, err)
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	w.endpoint = ts.URL + mcpResourcePath
	w.token = mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	w.exec(t, `INSERT INTO project (resource_id, workspace, name, setting) VALUES ('hr', 'ws-test', 'HR', '{"requireIssueApproval": true}')`)
	return w
}

func (w *administration) exec(t *testing.T, statement string) {
	t.Helper()
	_, err := w.db.ExecContext(context.Background(), statement)
	require.NoError(t, err)
}

func (w *administration) one(t *testing.T, query string) string {
	t.Helper()
	var value string
	require.NoError(t, w.db.QueryRowContext(context.Background(), query).Scan(&value))
	return value
}

// administer asks alice about a change and returns the tool's result.
func (w *administration) administer(t *testing.T, user *asker, operation string, body map[string]any) *mcp.CallToolResult {
	t.Helper()
	return w.call(t, user, "administer_workspace", operation, body)
}

func (w *administration) call(t *testing.T, user *asker, tool, operation string, body map[string]any) *mcp.CallToolResult {
	t.Helper()
	options := &mcp.ClientOptions{}
	if user != nil {
		options.ElicitationHandler = user.handle
	}
	res, err := connectLegacy(t, w.endpoint, w.token, options).CallTool(context.Background(), &mcp.CallToolParams{
		Name: tool, Arguments: map[string]any{"operationId": operation, "body": body},
	})
	require.NoError(t, err)
	return res
}

// form returns the message, the rows under the choice and the choice's label of
// the form a change gets. The user declines it.
func (w *administration) form(t *testing.T, operation string, body map[string]any) (message, rows, label string) {
	t.Helper()
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	res := w.administer(t, user, operation, body)
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	require.False(t, res.IsError, resultText(t, res))
	params := user.lastParams(t)
	encoded, err := json.Marshal(params.RequestedSchema)
	require.NoError(t, err)
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
			OneOf       []struct {
				Title string `json:"title"`
			} `json:"oneOf"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(encoded, &schema))
	field := schema.Properties[confirmChoiceField]
	require.NotEmpty(t, field.OneOf)
	return params.Message, field.Description, field.OneOf[0].Title
}

func TestAdministerWorkspaceConfirmsAnyChange(t *testing.T) {
	const stored = `SELECT deleted::text FROM project WHERE resource_id = 'hr'`
	remove := map[string]any{"name": "projects/hr"}
	w := newAdministration(t)

	message, rows, label := w.form(t, "ProjectService/DeleteProject", remove)
	require.Equal(t, `Archive project "hr", as alice@example.com?`, message)
	require.Empty(t, rows)
	require.Equal(t, "Archive", label)
	require.Equal(t, "false", w.one(t, stored), "the user declined")

	res := w.administer(t, nil, "ProjectService/DeleteProject", remove)
	require.True(t, res.IsError)
	require.Equal(t, "CONFIRMATION_UNAVAILABLE", resultToolError(t, res).Code)
	require.Equal(t, "false", w.one(t, stored), "a client that shows no form changes nothing")

	res = w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "ProjectService/DeleteProject", remove)
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, "true", w.one(t, stored))
}

func TestAdministerWorkspaceRunsAChangeThatDoesNotAsk(t *testing.T) {
	w := newAdministration(t)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "ProjectService/UpdateProject", map[string]any{
		"project": map[string]any{"name": "projects/hr", "title": "People"}, "updateMask": "title",
	})
	require.False(t, res.IsError, resultText(t, res))
	require.Zero(t, user.asked.Load())
	require.Equal(t, "People", w.one(t, `SELECT name FROM project WHERE resource_id = 'hr'`))
}

func TestAdministerWorkspaceShowsWhatAnUpdateChanges(t *testing.T) {
	w := newAdministration(t)
	message, rows, label := w.form(t, "ProjectService/UpdateProject", map[string]any{
		"project":    map[string]any{"name": "projects/hr", "title": "People", "allowSelfApproval": true, "requireIssueApproval": false},
		"updateMask": "title,allow_self_approval,require_issue_approval",
	})
	require.Equal(t, strings.Join([]string{
		`Change project "hr", as alice@example.com?`,
		`Title: "People" (was "HR")`,
		`Allow self approval: on (was off)`,
		`Require issue approval: off (was on)`,
	}, "\n"), message)
	require.Empty(t, rows)
	require.Equal(t, "Save", label)
}

func TestAdministerWorkspaceMovesALongChangeUnderTheChoice(t *testing.T) {
	w := newAdministration(t)
	message, rows, _ := w.form(t, "ProjectService/UpdateProject", map[string]any{
		"project": map[string]any{"name": "projects/hr", "title": "People", "allowSelfApproval": true, "requireIssueApproval": false,
			"enforceSqlReview": true, "enforceIssueTitle": true},
		"updateMask": "title,allow_self_approval,require_issue_approval,enforce_sql_review,enforce_issue_title",
	})
	require.Equal(t, strings.Join([]string{
		`Change project "hr", as alice@example.com?`,
		`Allow self approval: on (was off)`,
		`Require issue approval: off (was on)`,
		`3 more changes are listed under the choice.`,
	}, "\n"), message, "what the change turns off or lets people do stays in the message")
	require.Equal(t, strings.Join([]string{
		`Title: "People" (was "HR")`,
		`Enforce SQL review: on (was off)`,
		`Enforce issue title: on (was off)`,
	}, "\n"), rows)
}

func TestAdministerWorkspaceSharesRowsWhenAChangeHasManyFields(t *testing.T) {
	w := newAdministration(t)
	message, rows, _ := w.form(t, "IdentityProviderService/CreateIdentityProvider", map[string]any{
		"identityProviderId": "directory", "identityProvider": map[string]any{"title": "Directory", "domain": "example.com", "type": "LDAP", "config": map[string]any{"ldapConfig": map[string]any{
			"host": "ldap.example.com", "port": 636, "bindDn": "cn=reader,dc=example,dc=com", "bindPassword": "secret", "baseDn": "ou=users,dc=example,dc=com",
			"userFilter": "(uid=%s)", "securityProtocol": "LDAPS", "fieldMapping": map[string]any{"identifier": "mail"},
		}}},
	})
	require.Contains(t, message, "11 more changes are listed under the choice.")
	require.Equal(t, strings.Join([]string{
		`Title: "Directory"; Domain: "example.com"; Type: LDAP`,
		`Host: "ldap.example.com"; Port: 636`,
		`Bind DN: "cn=reader,dc=example,dc=com"; Bind password: set`,
		`Base DN: "ou=users,dc=example,dc=com"; User filter: "(uid=%s)"`,
		`Security protocol: LDAPS; Field mapping identifier: "mail"`,
	}, "\n"), rows)
}

func TestAdministerWorkspaceRefusesAChangeTheFormCannotHold(t *testing.T) {
	w := newAdministration(t)
	labels := map[string]any{}
	for _, key := range strings.Split("abcdefghijklmnop", "") {
		labels[key] = strings.Repeat("v", 60)
	}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "ProjectService/UpdateProject", map[string]any{
		"project": map[string]any{"name": "projects/hr", "labels": labels, "allowSelfApproval": true}, "updateMask": "labels,allow_self_approval",
	})
	require.True(t, res.IsError)
	refused := resultToolError(t, res)
	require.Equal(t, "CHANGE_TOO_LONG", refused.Code)
	require.Contains(t, refused.Suggestion, "fewer")
	require.Contains(t, refused.Suggestion, "cannot be split", "splitting does not shorten one long change")
	require.Zero(t, user.asked.Load())
}

func TestAdministerWorkspaceNamesAnEmptyPolicy(t *testing.T) {
	w := newAdministration(t)
	message, _, _ := w.form(t, "OrgPolicyService/UpdatePolicy", map[string]any{
		"policy":       map[string]any{"name": "projects/hr/policies/masking_exemption", "type": "MASKING_EXEMPTION", "maskingExemptionPolicy": map[string]any{}},
		"allowMissing": true,
	})
	require.Contains(t, message, "\nMasking exemption policy: set, with nothing in it")
}

func TestAdministerWorkspaceNeverShowsASecret(t *testing.T) {
	w := newAdministration(t)
	message, rows, _ := w.form(t, "SettingService/UpdateSetting", map[string]any{
		"setting": map[string]any{"name": "settings/AI", "value": map[string]any{"ai": map[string]any{
			"enabled": true, "provider": "OPEN_AI", "endpoint": "https://ai.example.com", "apiKey": "sk-very-secret", "model": "m1",
		}}}, "updateMask": "value.ai.enabled,value.ai.provider,value.ai.endpoint,value.ai.api_key,value.ai.model", "allowMissing": true,
	})
	require.NotContains(t, message+rows, "sk-very-secret")
	require.Contains(t, message+rows, "API key: set")
	require.Contains(t, message+rows, "https://ai.example.com")
}

func TestAdministerWorkspaceStopsWhenWhatTheUserSawChanged(t *testing.T) {
	w := newAdministration(t)
	user := &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() {
		_, _ = w.db.ExecContext(context.Background(), `UPDATE project SET name = 'Renamed' WHERE resource_id = 'hr'`)
	}}
	res := w.administer(t, user, "ProjectService/UpdateProject", map[string]any{
		"project":    map[string]any{"name": "projects/hr", "title": "People", "allowSelfApproval": true},
		"updateMask": "title,allow_self_approval",
	})
	require.True(t, res.IsError)
	require.Equal(t, "STALE_CONFIRMATION", resultToolError(t, res).Code)
	require.Equal(t, "Renamed", w.one(t, `SELECT name FROM project WHERE resource_id = 'hr'`))
}

func TestAdministerWorkspaceStopsWhenTheTargetChangesAfterTheAnswer(t *testing.T) {
	w := newAdministration(t)
	update := func() *mcp.CallToolResult {
		return w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "ProjectService/UpdateProject", map[string]any{
			"project":    map[string]any{"name": "projects/hr", "title": "People", "allowSelfApproval": true},
			"updateMask": "title,allow_self_approval",
		})
	}
	w.beforeSave = func() { w.exec(t, `UPDATE project SET name = 'Renamed' WHERE resource_id = 'hr'`) }
	res := update()
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultToolError(t, res).Message, "nothing changed: HTTP 400: what this replaces changed after the user was asked")
	require.Equal(t, "Renamed", w.one(t, `SELECT name FROM project WHERE resource_id = 'hr'`))

	w.beforeSave = nil
	res = update()
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, "People", w.one(t, `SELECT name FROM project WHERE resource_id = 'hr'`))
}

func TestAdministerWorkspaceReadsTheAnswerBeforeItSendsAgain(t *testing.T) {
	w := newAdministration(t)
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}, whileAsked: func() {
		_, _ = w.db.ExecContext(context.Background(), `INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "title": "Theirs"}')`)
	}}
	res := w.administer(t, user, "InstanceService/UpdateInstance", map[string]any{
		"instance": map[string]any{"name": "instances/pg", "title": "Mine", "engine": "POSTGRES", "dataSources": []any{
			map[string]any{"id": "admin", "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb"},
		}}, "updateMask": "title", "allowMissing": true,
	})
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	require.Contains(t, resultText(t, res), "Not changed")
	require.Equal(t, "Theirs", w.one(t, `SELECT metadata->>'title' FROM instance WHERE resource_id = 'pg'`), "a title alone does not ask once the instance exists")
}

func TestAdministerWorkspaceSaysThatACheckSavesNothing(t *testing.T) {
	w := newAdministration(t)
	group := map[string]any{"parent": "projects/hr", "databaseGroupId": "all", "databaseGroup": map[string]any{"title": "All", "databaseExpr": map[string]any{"expression": "true"}}}
	message, _, _ := w.form(t, "DatabaseGroupService/CreateDatabaseGroup", group)
	require.NotContains(t, message, "nothing is saved")
	group["validateOnly"] = true
	message, _, _ = w.form(t, "DatabaseGroupService/CreateDatabaseGroup", group)
	require.Contains(t, message, "This only checks the request: nothing is saved.")
}

func TestAdministerWorkspaceShowsEveryChangeOfABatchThatAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES
			('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "title": "A"}'), ('pg2', 'ws-test', 'prod', '{"engine": "POSTGRES", "title": "B"}');`)
	update := func(id, field, path string, value any) map[string]any {
		return map[string]any{"instance": map[string]any{"name": "instances/" + id, field: value}, "updateMask": path}
	}
	message, rows, _ := w.form(t, "InstanceService/BatchUpdateInstances", map[string]any{"requests": []any{
		update("pg", "activation", "activation", true), update("pg2", "title", "title", "Renamed"),
	}})
	require.Contains(t, message+rows, "Renamed", "a change that alone would not ask is saved with the one that does")
	require.Contains(t, message+rows, `"pg2"`)
}

func TestAdministerWorkspaceRestoresAnInstanceOfAnArchivedProject(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES ('old', 'ws-test', 'Old', true);
		INSERT INTO instance (resource_id, workspace, project, environment, metadata, deleted) VALUES ('pg', 'ws-test', 'old', 'prod', '{"engine": "POSTGRES"}', true);`)
	message, _, _ := w.form(t, "InstanceService/UndeleteInstance", map[string]any{"name": "projects/old/instances/pg"})
	require.Contains(t, message, `Restore instance "pg"`)
}

func TestAdministerWorkspaceAsksAboutTheCreateAnUpdateBecomes(t *testing.T) {
	w := newAdministration(t)
	message, rows, label := w.form(t, "GroupService/UpdateGroup", map[string]any{
		"group": map[string]any{"name": "groups/dba@example.com", "title": "DBAs", "description": "On call",
			"members": []any{map[string]any{"member": "users/bob@example.com", "role": "OWNER"}}},
		"updateMask": "title", "allowMissing": true,
	})
	require.True(t, strings.HasPrefix(message, `Create group "dba@example.com", as alice@example.com?`), message)
	require.Contains(t, message+rows, "On call", "a field outside the mask is saved too")
	require.Contains(t, message+rows, "bob@example.com")
	require.Equal(t, "Create", label)
}

func TestAdministerWorkspaceReturnsANewKeyOnce(t *testing.T) {
	w := newAdministration(t)
	res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "ServiceAccountService/CreateServiceAccount", map[string]any{
		"parent": "workspaces/ws-test", "serviceAccountId": "ci", "serviceAccount": map[string]any{"title": "CI"},
	})
	require.False(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "serviceKey")

	hash := w.one(t, `SELECT service_key_hash FROM service_account`)
	res = w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "ServiceAccountService/UpdateServiceAccount", map[string]any{
		"serviceAccount": map[string]any{"name": "serviceAccounts/ci@service.bytebase.com"}, "updateMask": "service_key",
	})
	require.False(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "serviceKey")
	require.NotEqual(t, hash, w.one(t, `SELECT service_key_hash FROM service_account`))
}

func TestNewProjectGetsTheConsoleDefaults(t *testing.T) {
	const (
		fromConsole = `{"allowRequestRole": true, "enforceSqlReview": true, "enforceIssueTitle": true, "requireIssueApproval": true, "requirePlanCheckNoError": true}`
		create      = "ProjectService/CreateProject"
	)
	w := newAdministration(t)
	settings := func(id string) string {
		return w.one(t, `SELECT coalesce(max(setting::text), '') FROM project WHERE resource_id = '`+id+`'`)
	}
	for _, tool := range []string{"administer_workspace", "call_api"} {
		id := strings.TrimPrefix(strings.ReplaceAll(tool, "_", "-"), "administer-")
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.call(t, user, tool, create, map[string]any{"projectId": id, "project": map[string]any{"title": "New", "enforce_sql_review": true, "requireIssueApproval": nil}})
		require.False(t, res.IsError, resultText(t, res))
		require.Zero(t, user.asked.Load())
		require.JSONEq(t, fromConsole, settings(id))

		// A setting that is sent as off stays off, so the project asks.
		off := map[string]any{"projectId": id + "-off", "project": map[string]any{"title": "Off", "enforceSqlReview": false}}
		user = &asker{answer: &mcp.ElicitResult{Action: "decline"}}
		res = w.call(t, user, tool, create, off)
		require.Empty(t, settings(id+"-off"), resultText(t, res))
		if tool == "administer_workspace" {
			require.Equal(t, int32(1), user.asked.Load())
			require.Contains(t, user.lastParams(t).Message, "Enforce SQL review: off")
		}
	}
}

// warned is one request, and the sentences its form has or lacks.
type warned struct {
	name, operation string
	body            map[string]any
	says, omits     []string
}

func (w *administration) requireWarnings(t *testing.T, cases []warned) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			message, rows, _ := w.form(t, tc.operation, tc.body)
			for _, sentence := range tc.says {
				require.Contains(t, strings.Split(message, "\n"), sentence, "a warning stays in the message, on one line of its four")
			}
			for _, sentence := range tc.omits {
				require.NotContains(t, message+rows, sentence)
			}
		})
	}
}

// An item of a batch is saved before the next one is tried.
func TestAdministerWorkspaceSaysABatchMayHaveChangedInPart(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project) VALUES ('pg', 'a', 'hr'), ('pg', 'b', 'hr');
		CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
		CREATE TRIGGER refuse BEFORE UPDATE ON db FOR EACH ROW WHEN (NEW.name = 'b') EXECUTE FUNCTION refuse();`)
	update := func(name string) map[string]any {
		return map[string]any{"database": map[string]any{"name": "instances/pg/databases/" + name, "environment": "environments/test"}, "updateMask": "environment"}
	}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "DatabaseService/BatchUpdateDatabases", map[string]any{"parent": "-", "requests": []any{update("a"), update("b")}})
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	refusal := resultToolError(t, res)
	require.Contains(t, refusal.Message, "the batch did not finish, but it saved 1 of its 2 items, in order")
	require.NotContains(t, refusal.Message, "nothing changed")
	var environment string
	require.NoError(t, w.db.QueryRowContext(context.Background(), `SELECT environment FROM db WHERE instance = 'pg' AND name = 'a'`).Scan(&environment))
	require.Equal(t, "test", environment)

	require.Contains(t, refusal.Message, "may have saved more", "the server failed on the second")

	res = w.administer(t, user, "bytebase.v1.DatabaseService.BatchUpdateDatabases", map[string]any{"parent": "-", "requests": []any{update("a"), update("a")}})
	require.Contains(t, resultToolError(t, res).Message, "nothing changed", "a refusal saves nothing")
	res = w.administer(t, user, "DatabaseService/UpdateDatabase", update("b"))
	require.Contains(t, resultToolError(t, res).Message, "the server failed and may have saved some of this")
	require.NotContains(t, resultToolError(t, res).Message, "nothing changed")
	res, _, err := administered(AdministerWorkspaceInput{}, &apiResponse{Status: http.StatusInternalServerError}, nil, true)
	require.NoError(t, err)
	require.Contains(t, resultToolError(t, res).Message, "nothing changed", "a check saves nothing")

	sheet := strings.Repeat("ab", 32)
	w.exec(t, `
		INSERT INTO sheet_blob (sha256, content) VALUES (decode('`+sheet+`', 'hex'), 'SELECT 1');
		INSERT INTO sheet_blob_ref (project, sha256) VALUES ('hr', decode('`+sheet+`', 'hex'));`)
	revision := func(version, kind string) map[string]any {
		return map[string]any{"parent": "instances/pg/databases/a", "revision": map[string]any{"version": version, "sheet": "projects/hr/sheets/" + sheet, "type": kind}}
	}
	res = w.administer(t, user, "RevisionService/BatchCreateRevisions", map[string]any{
		"parent":   "instances/pg/databases/a",
		"requests": []any{revision("1", "VERSIONED"), revision("2", "TYPE_UNSPECIFIED")},
	})
	require.Contains(t, resultToolError(t, res).Message, "it saved 1 of its 2 items, in order: HTTP 400")
	var revisions int
	require.NoError(t, w.db.QueryRowContext(context.Background(), `SELECT count(*) FROM revision WHERE instance = 'pg' AND db_name = 'a'`).Scan(&revisions))
	require.Equal(t, 1, revisions)
}

func TestChangeFormMinorFacts(t *testing.T) {
	const (
		oneRow  = `Request role "sqlEditorUser" in project "hr"`
		twoRows = `Request role "sqlEditorUser" in project "customer-data-platform" for "bob@example.com"`
		leads   = "\nIt will be granted without approval. It ends after 7 days.\nSQL Editor lets them change data without approval in any environment."
	)
	for name, tc := range map[string]struct {
		title string
		minor bool
		want  string
	}{
		"counted when a line is free":     {oneRow, true, oneRow + "?" + leads + "\n2 more changes are listed under the choice."},
		"left out when no line is free":   {twoRows, true, strings.Replace(twoRows, "for ", "for\n> ", 1) + "?" + leads},
		"a fact that is not minor counts": {twoRows, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			form, err := changeForm(context.Background(), &auth.MCPChange{Title: tc.title, Facts: []auth.MCPFact{
				{Text: "It will be granted without approval. It ends after 7 days.", Leads: true},
				{Text: "SQL Editor lets them change data without approval in any environment.", Leads: true},
				{Text: `Issue title: "a role for the migration"`, Minor: tc.minor},
				{Text: `Issue description: "to load the archive tables before the release"`, Minor: tc.minor},
			}})
			if tc.want == "" {
				require.ErrorContains(t, err, "no room to show everything")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, form.message)
			require.Equal(t, "Issue title: \"a role for the migration\"\nIssue description: \"to load the archive tables before the release\"", form.description)
		})
	}
}

func TestChangeFormFitsAnIssueInWideCharacters(t *testing.T) {
	form, err := changeForm(context.Background(), &auth.MCPChange{Title: `Request role "sqlEditorUser" in project "billing" for "alice@example.com"`, Facts: []auth.MCPFact{
		{Text: "It will be granted without approval. It ends after 7 days.", Leads: true},
		{Text: "SQL Editor lets them change data without approval in any environment.", Leads: true},
		{Text: `Condition: resource.database in ["instances/prod/databases/billing_db", "instances/prod/databases/orders_db"] && request.time < timestamp("2027-01-08T23:59:59Z")`, Minor: true},
		{Text: `Issue title: "` + strings.Repeat("申", 30) + `"`, Minor: true},
		{Text: `Issue description: "` + strings.Repeat("申", 100) + `"… (the first 100 of 1432 characters)`, Minor: true},
	}})
	require.NoError(t, err)
	require.Contains(t, form.description, "(the first 100 of 1432 characters)")
}

func TestAdministerWorkspaceWarnsAboutPeople(t *testing.T) {
	const (
		ownAccess = "You lose access to this workspace, and this connection stops."
		editor    = "SQL Editor lets them change data without approval"
		outside   = "outside MCP's limits"
	)
	w := newAdministration(t)
	w.exec(t, `UPDATE setting SET value = '{"environments": [{"id": "test", "title": "Test"}, {"id": "prod", "title": "Prod"}, {"id": "staging", "title": "Staging"}]}' WHERE name = 'ENVIRONMENT'`)
	w.exec(t, `
		INSERT INTO service_account (email, name, workspace, service_key_hash, deleted) VALUES
			('old@service.bytebase.com', 'Old', 'ws-test', 'x', true), ('ci@service.bytebase.com', 'CI', 'ws-test', 'x', false);
		INSERT INTO workspace (resource_id) VALUES ('ws-other');
		INSERT INTO project (resource_id, workspace, name) VALUES ('other', 'ws-other', 'Other'), ('web', 'ws-test', 'Web');
		INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES
			('ws-test', 'reader', 'Reader', '', '{"permissions": ["bb.roles.list", "bb.databases.get"]}'),
			('ws-test', 'spare', 'Spare', '', '{"permissions": ["bb.roles.list", "bb.databases.get"]}');
		INSERT INTO user_group (workspace, id, email, name, payload) VALUES
			('ws-test', 'ops', 'ops@example.com', 'Ops', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}'),
			('ws-test', 'idle', 'idle@example.com', 'Idle', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}'),
			('ws-test', 'admins', 'admins@example.com', 'Admins', '{"members": [{"member": "users/alice@example.com", "role": "OWNER"}, {"member": "users/bob@example.com", "role": "OWNER"}]}');
		UPDATE policy SET payload = '{"bindings": [{"role": "roles/workspaceAdmin", "members": ["users/alice@example.com", "users/bob@example.com"]}, {"role": "roles/workspaceMember", "members": ["users/carol@example.com"]}]}' WHERE resource_type = 'WORKSPACE' AND type = 'IAM';
		INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES
			('ws-test', 'PROJECT', 'projects/hr', 'IAM', '{"bindings": [{"role": "roles/projectOwner", "members": ["groups/ops@example.com", "serviceAccounts/old@service.bytebase.com"]}, {"role": "roles/reader", "members": ["groups/ops"]}]}', true),
			('ws-test', 'PROJECT', 'projects/web', 'IAM', '{"bindings": [{"role": "roles/reader", "members": ["users/bob@example.com"]}]}', true),
			('ws-other', 'PROJECT', 'projects/other', 'IAM', '{"bindings": [{"role": "roles/reader", "members": ["groups/idle@example.com", "users/bob@example.com"]}]}', true),
			('ws-test', 'PROJECT', 'projects/hr', 'MASKING_EXEMPTION', '{"exemptions": [{"members": ["groups/ops@example.com"]}]}', true);`)

	give := func(role, condition string) map[string]any {
		binding := map[string]any{"role": role, "members": []any{"user:carol@example.com"}}
		if condition != "" {
			binding["condition"] = map[string]any{"expression": condition}
		}
		return map[string]any{"resource": "projects/web", "policy": map[string]any{"bindings": []any{
			map[string]any{"role": "roles/reader", "members": []any{"user:bob@example.com"}}, binding,
		}}}
	}
	workspace := func(admins ...any) map[string]any {
		return map[string]any{"resource": "workspaces/ws-test", "policy": map[string]any{"bindings": []any{
			map[string]any{"role": "roles/workspaceAdmin", "members": admins},
			map[string]any{"role": "roles/workspaceMember", "members": []any{"user:carol@example.com"}},
		}}}
	}
	group := func(email, member string) map[string]any {
		return map[string]any{"group": map[string]any{"name": "groups/" + email, "members": []any{map[string]any{"member": "users/" + member, "role": "OWNER"}}}, "updateMask": "members"}
	}
	role := func(id string, permissions ...any) map[string]any {
		return map[string]any{"role": map[string]any{"name": "roles/" + id, "permissions": permissions}, "updateMask": "permissions"}
	}
	identity := func(subject string) map[string]any {
		return map[string]any{"parent": "workspaces/ws-test", "workloadIdentityId": "deploy", "workloadIdentity": map[string]any{"title": "Deploy", "workloadIdentityConfig": map[string]any{
			"providerType": "GITHUB", "issuerUrl": "https://token.actions.githubusercontent.com", "allowedAudiences": []any{"bytebase"}, "subjectPattern": subject,
		}}}
	}
	named := func(name string) map[string]any { return map[string]any{"name": name} }
	const over = `request.time < timestamp("2020-01-01T00:00:00Z")`
	expiredAdmin := map[string]any{"resource": "workspaces/ws-test", "policy": map[string]any{"bindings": []any{
		map[string]any{"role": "roles/workspaceAdmin", "members": []any{"user:bob@example.com"}},
		map[string]any{"role": "roles/workspaceAdmin", "members": []any{"user:alice@example.com"}, "condition": map[string]any{"expression": over}},
		map[string]any{"role": "roles/workspaceMember", "members": []any{"user:carol@example.com"}},
	}}}

	w.requireWarnings(t, []warned{
		{"a role that changes data", "ProjectService/SetIamPolicy", give("roles/projectOwner", ""), []string{editor + " in any environment."}, nil},
		{"a role that changes data in one environment", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id in ["test"]`), []string{editor + ` in "test".`}, nil},
		{"a role that changes data in none", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id in []`), nil, []string{editor}},
		{"a role that changes data where no environment is set", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id in ["", "test"]`), []string{`They can change data without approval in "test" or no environment.`}, nil},
		{"a role that changes data only where no environment is set", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id == ""`), []string{"They can change data without approval where no environment is set."}, nil},
		{"a role that changes data in more environments than a line has room for", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id != ""`), []string{editor + " in 3 environments."}, nil},
		{"a role that changes data later", "ProjectService/SetIamPolicy", give("roles/projectOwner", `request.time > timestamp("2099-01-01T00:00:00Z")`), []string{editor + " in any environment."}, nil},
		{"a role that changes data in one environment later", "ProjectService/SetIamPolicy", give("roles/projectOwner", `resource.environment_id == "test" && request.time >= timestamp('2099-01-01T00:00:00Z')`), []string{editor + ` in "test".`}, nil},
		{"a role that has ended", "ProjectService/SetIamPolicy", give("roles/projectOwner", over), nil, []string{editor}},
		{"a role that only reads", "ProjectService/SetIamPolicy", give("roles/reader", ""), nil, []string{editor, ownAccess}},
		{"a workspace policy without the user", "WorkspaceService/SetIamPolicy", workspace("user:bob@example.com"), []string{ownAccess}, nil},
		{"a workspace policy with the user through a group", "WorkspaceService/SetIamPolicy", workspace("group:admins@example.com", "user:bob@example.com"), nil, []string{ownAccess}},
		{"a group that holds roles", "GroupService/UpdateGroup", group("ops@example.com", "carol@example.com"), []string{"Its members get 2 roles and 1 masking exemption through it."}, []string{ownAccess}},
		{"deleting a group that holds roles", "GroupService/DeleteGroup", named("groups/ops@example.com"), []string{"Its members get 2 roles and 1 masking exemption through it."}, nil},
		{"a group that holds none here", "GroupService/UpdateGroup", group("idle@example.com", "carol@example.com"), nil, []string{"through it"}},
		{"a held role", "RoleService/UpdateRole", role("reader", "bb.roles.list", "bb.databases.get", "bb.databases.list"), []string{"People hold this role in 2 projects."}, []string{"open the console"}},
		{"a held role that loses a basic permission", "RoleService/UpdateRole", role("reader", "bb.databases.get"), []string{"People hold this role in 2 projects.", "Someone with only this role can no longer open the console."}, nil},
		{"a role nobody holds", "RoleService/UpdateRole", role("spare", "bb.databases.get"), nil, []string{"hold this role", "open the console"}},
		{"restoring a service account", "ServiceAccountService/UndeleteServiceAccount", named("serviceAccounts/old@service.bytebase.com"), []string{"It gets back 1 role.", "Its old key works again."}, nil},
		{"a new service account", "ServiceAccountService/CreateServiceAccount", map[string]any{"parent": "workspaces/ws-test", "serviceAccountId": "bot", "serviceAccount": map[string]any{"title": "Bot"}}, []string{"Its key works on the API directly, " + outside + "."}, []string{"stops working"}},
		{"a new key", "ServiceAccountService/UpdateServiceAccount", map[string]any{"serviceAccount": named("serviceAccounts/ci@service.bytebase.com"), "updateMask": "service_key"}, []string{"Service key: a new one. The current one stops working at once.", "Its key works on the API directly, " + outside + "."}, nil},
		{"an identity that trusts a GitHub name", "WorkloadIdentityService/CreateWorkloadIdentity", identity("repo:acme/*"), []string{`Whoever registers the GitHub name "acme" once it is free can sign in.`}, nil},
		{"an identity that pins the GitHub owner", "WorkloadIdentityService/CreateWorkloadIdentity", identity("repo:acme@123/*"), nil, []string{"registers"}},
		{"a new directory sync token", "WorkspaceService/RotateDirectorySyncToken", map[string]any{"name": "workspaces/ws-test"}, []string{"The current token stops working at once.", "The token can create users and change emails, " + outside + "."}, nil},
	})

	w.exec(t, `
		UPDATE policy SET payload = jsonb_build_object('bindings', jsonb_build_array(
			jsonb_build_object('role', 'roles/workspaceAdmin', 'members', jsonb_build_array('users/alice@example.com', 'users/bob@example.com')),
			jsonb_build_object('role', 'roles/workspaceAdmin', 'members', jsonb_build_array('users/alice@example.com'), 'condition', jsonb_build_object('expression', '`+over+`')),
			jsonb_build_object('role', 'roles/workspaceMember', 'members', jsonb_build_array('users/carol@example.com'))
		)) WHERE workspace = 'ws-test' AND resource_type = 'WORKSPACE' AND type = 'IAM'`)
	w.requireWarnings(t, []warned{
		{"a workspace policy whose role for the user has ended", "WorkspaceService/SetIamPolicy", expiredAdmin, []string{ownAccess}, nil},
	})

	// Only a client that loses its access has an own-membership warning, so the
	// group that gives alice hers is checked once her direct role is gone.
	w.exec(t, `UPDATE policy SET payload = '{"bindings": [{"role": "roles/workspaceAdmin", "members": ["groups/admins", "users/bob@example.com"]}]}' WHERE workspace = 'ws-test' AND resource_type = 'WORKSPACE' AND type = 'IAM'`)
	w.requireWarnings(t, []warned{
		{"leaving the group that gives access", "GroupService/UpdateGroup", group("admins@example.com", "bob@example.com"), []string{ownAccess}, nil},
		{"deleting the group that gives access", "GroupService/DeleteGroup", named("groups/admins@example.com"), []string{ownAccess}, nil},
	})

	w.exec(t, `
		UPDATE policy SET payload = jsonb_build_object('bindings', jsonb_build_array(jsonb_build_object('role', 'roles/reader', 'members', jsonb_build_array('groups/ops'), 'condition', jsonb_build_object('expression', '`+over+`')))) WHERE resource = 'projects/hr' AND type = 'IAM';
		UPDATE policy SET payload = jsonb_build_object('exemptions', jsonb_build_array(jsonb_build_object('members', jsonb_build_array('groups/ops'), 'condition', jsonb_build_object('expression', 'resource.column_name == "a" && `+over+`')))) WHERE resource = 'projects/hr' AND type = 'MASKING_EXEMPTION';`)
	w.requireWarnings(t, []warned{
		{"a group whose roles have ended", "GroupService/DeleteGroup", named("groups/ops@example.com"), nil, []string{"through it"}},
	})
}

func TestAdministerWorkspaceWarnsAboutSettings(t *testing.T) {
	w := newAdministration(t)
	// A URL from the command line cannot be changed.
	w.profile.ExternalURL = ""
	w.exec(t, `
		INSERT INTO workspace (resource_id) VALUES ('ws-other');
		INSERT INTO project (resource_id, workspace, name, setting) VALUES
			('open', 'ws-test', 'Open', '{"allowJustInTimeAccess": true, "allowRequestRole": true, "dataClassificationConfigId": "old", "exportSetting": {"sharepoint": {"url": "https://example.sharepoint.com/sites/x"}}}'),
			('other', 'ws-other', 'Other', '{"allowJustInTimeAccess": true, "dataClassificationConfigId": "old", "exportSetting": {"sharepoint": {"url": "https://example.sharepoint.com/sites/y"}}}');
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES
			('pg', 'ws-test', 'test', '{"engine": "POSTGRES"}'), ('pg-other', 'ws-other', 'test', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project, environment) VALUES ('pg', 'inherits', 'hr', NULL), ('pg', 'own', 'hr', 'prod'), ('pg-other', 'elsewhere', 'other', 'test');
		INSERT INTO db_group (project, resource_id, name, expression) VALUES ('hr', 'in-prod', 'Prod', '{"expression": "resource.environment_id == \"prod\""}');
		INSERT INTO access_grant (id, project, creator, status, expire_time) VALUES
			('g1', 'hr', 'bob@example.com', 'ACTIVE', now() + interval '1 day'), ('g2', 'hr', 'bob@example.com', 'ACTIVE', now() - interval '1 day'),
			('g3', 'open', 'bob@example.com', 'ACTIVE', now() + interval '1 day'), ('g4', 'open', 'carol@example.com', 'ACTIVE', now() + interval '1 day'),
			('g5', 'open', 'carol@example.com', 'PENDING', NULL), ('g6', 'other', 'bob@example.com', 'ACTIVE', now() + interval '1 day');
		INSERT INTO oauth2_client (client_id, client_secret_hash, config) VALUES ('c1', 'x', '{}'), ('c2', 'x', '{}');
		INSERT INTO oauth2_refresh_token (token_hash, client_id, user_email, workspace, expires_at) VALUES
			('t1', 'c1', 'bob@example.com', 'ws-test', now() + interval '1 day'), ('t2', 'c1', 'bob@example.com', 'ws-test', now() + interval '1 day'),
			('t3', 'c2', 'bob@example.com', 'ws-test', now() + interval '1 day'), ('t4', 'c2', 'carol@example.com', 'ws-test', now() - interval '1 day'),
			('t5', 'c2', 'carol@example.com', 'ws-other', now() + interval '1 day');
		INSERT INTO idp (resource_id, workspace, name, domain, type, config) VALUES
			('okta', 'ws-test', 'Okta', 'example.com', 'OAUTH2', '{"authUrl": "https://okta.example.com/auth", "tokenUrl": "https://okta.example.com/token", "userInfoUrl": "https://okta.example.com/user", "clientId": "c", "clientSecret": "s", "fieldMapping": {"identifier": "email"}}'),
			('ldap', 'ws-test', 'LDAP', 'example.com', 'LDAP', '{"host": "ldap.example.com", "port": 389, "bindDn": "cn=x", "bindPassword": "s", "securityProtocol": "START_TLS", "baseDn": "dc=x", "userFilter": "(uid=%s)", "fieldMapping": {"identifier": "mail"}}');
		INSERT INTO project_webhook (project, payload) VALUES ('hr', '{"type": "SLACK"}'), ('other', '{"type": "SLACK"}');
		UPDATE setting SET value = '{"externalUrl": "https://bb.example.com"}' WHERE workspace = 'ws-test' AND name = 'WORKSPACE_PROFILE';
		INSERT INTO setting (workspace, name, value) VALUES
			('ws-test', 'APP_IM', '{"settings": [{"type": "FEISHU", "feishu": {"appId": "a", "appSecret": "s"}}]}'),
			('ws-test', 'EMAIL', '{"from": "bb@example.com", "type": "SMTP", "smtp": {"host": "smtp.example.com", "port": 587, "username": "u", "password": "p", "encryption": "STARTTLS", "authentication": "PLAIN"}}'),
			('ws-test', 'DATA_CLASSIFICATION', '{}'),
			('ws-test', 'EXPORT', '{"sharepoint": {"tenantId": "t", "clientId": "c", "clientSecret": "s"}}'),
			('ws-test', 'AI', '{"enabled": true, "provider": "OPEN_AI", "endpoint": "https://ai.example.com/v1", "apiKey": "k", "model": "m"}');`)

	project := func(id, path, field string, on bool) map[string]any {
		return map[string]any{"project": map[string]any{"name": "projects/" + id, field: on}, "updateMask": path}
	}
	setting := func(name, mask string, value map[string]any) map[string]any {
		return map[string]any{"setting": map[string]any{"name": "settings/" + name, "value": value}, "updateMask": mask}
	}
	rule := func(source, expression string, roles ...any) map[string]any {
		return map[string]any{"source": source, "condition": map[string]any{"expression": expression},
			"template": map[string]any{"title": source, "flow": map[string]any{"roles": roles}}}
	}
	approval := func(rules ...any) map[string]any {
		return setting("WORKSPACE_APPROVAL", "value.workspace_approval", map[string]any{"workspaceApproval": map[string]any{"rules": rules}})
	}
	environments := func(ids ...string) map[string]any {
		var list []any
		for _, id := range ids {
			list = append(list, map[string]any{"id": id, "title": strings.ToUpper(id[:1]) + id[1:]})
		}
		return setting("ENVIRONMENT", "value.environment", map[string]any{"environment": map[string]any{"environments": list}})
	}
	classification := func(id string) map[string]any {
		return setting("DATA_CLASSIFICATION", "value.data_classification", map[string]any{"dataClassification": map[string]any{"configs": []any{map[string]any{
			"id": id, "title": "C", "levels": []any{map[string]any{"title": "L", "level": 1}}, "classification": map[string]any{"1": map[string]any{"id": "1", "title": "A", "level": 1}},
		}}}})
	}
	externalURL := func(url string) map[string]any {
		return setting("WORKSPACE_PROFILE", "value.workspace_profile.external_url", map[string]any{"workspaceProfile": map[string]any{"externalUrl": url}})
	}
	smtp := func(host, password string) map[string]any {
		config := map[string]any{"host": host, "port": 587, "username": "u", "encryption": "STARTTLS", "authentication": "PLAIN"}
		if password != "" {
			config["password"] = password
		}
		return map[string]any{"from": "bb@example.com", "type": "SMTP", "smtp": config}
	}
	email := func(host, password string) map[string]any {
		return setting("EMAIL", "value.email.smtp", map[string]any{"email": smtp(host, password)})
	}
	ai := func(mask, endpoint string) map[string]any {
		return setting("AI", mask, map[string]any{"ai": map[string]any{"endpoint": endpoint, "apiKey": "new", "model": "n", "provider": "OPEN_AI", "enabled": true}})
	}
	ldap := func(host, mail, title, password string) map[string]any {
		return map[string]any{"name": "idps/ldap", "title": title, "domain": "example.com", "type": "LDAP", "config": map[string]any{"ldapConfig": map[string]any{
			"host": host, "port": 389, "bindDn": "cn=x", "bindPassword": password, "securityProtocol": "START_TLS", "baseDn": "dc=x", "userFilter": "(uid=%s)", "fieldMapping": map[string]any{"identifier": mail},
		}}}
	}
	newLDAP := ldap("ldap.example.com", "mail", "New", "p")
	provider := func(host, mail, title, mask string) map[string]any {
		return map[string]any{"identityProvider": ldap(host, mail, title, ""), "updateMask": mask}
	}
	const (
		access   = "Access requests are granted at once: no rule names an approver."
		roles    = "Role requests are granted at once: no rule names an approver."
		signIn   = "Whoever runs it can sign in as any member, admins too, without 2FA."
		mail     = "This server gets everyone's sign-in codes and password reset codes."
		admin    = "roles/workspaceAdmin"
		noLonger = "no longer need approval"
	)
	jit := "allow_just_in_time_access"

	w.requireWarnings(t, []warned{
		{"access grants on, with no rule", "ProjectService/UpdateProject", project("hr", jit, "allowJustInTimeAccess", true), []string{"Makes 1 earlier access grant work again at once.", access}, []string{"Role requests"}},
		{"access grants off", "ProjectService/UpdateProject", project("open", jit, "allowJustInTimeAccess", false), []string{"Stops 2 active access grants at once."}, []string{"granted at once"}},
		{"role requests on, with no rule", "ProjectService/UpdateProject", project("hr", "allow_request_role", "allowRequestRole", true), []string{roles}, []string{"grant work"}},
		{"role requests off", "ProjectService/UpdateProject", project("open", "allow_request_role", "allowRequestRole", false), nil, []string{"granted at once"}},
		{"a new project with access grants", "ProjectService/CreateProject", map[string]any{"projectId": "new-project", "project": map[string]any{"title": "New", "allowJustInTimeAccess": true}}, []string{access}, nil},

		{"removing an environment in use", "SettingService/UpdateSetting", environments("prod"), []string{"1 database and 1 instance lose their environment."}, nil},
		{"removing another one", "SettingService/UpdateSetting", environments("test"), []string{"1 database loses its environment.", `Leaves database group "in-prod".`}, nil},
		{"adding an environment", "SettingService/UpdateSetting", environments("test", "prod", "staging"), nil, []string{"environment."}},
		{"another classification", "SettingService/UpdateSetting", classification("new"), []string{"Replaces the classification of 1 project."}, nil},
		{"the same classification", "SettingService/UpdateSetting", classification("old"), nil, []string{"Replaces the"}},
		{"another external URL", "SettingService/UpdateSetting", externalURL("https://new.example.com"), []string{"Ends 2 MCP connections.", "Sign-in through 1 provider stops until each accepts the new address."}, []string{"webhook"}},
		{"no external URL", "SettingService/UpdateSetting", externalURL(""), []string{"Ends 2 MCP connections.", "Stops 1 sign-in provider and 1 webhook."}, []string{"accepts"}},
		{"an app without its secret", "SettingService/UpdateSetting", setting("APP_IM", "value.app_im.feishu", map[string]any{"appIm": map[string]any{"settings": []any{map[string]any{"type": "FEISHU", "feishu": map[string]any{"appId": "b"}}}}}), []string{"Feishu loses its stored app secret, which the request leaves out."}, nil},
		{"an app with no credentials", "SettingService/UpdateSetting", setting("APP_IM", "value.app_im.feishu", map[string]any{"appIm": map[string]any{"settings": []any{map[string]any{"type": "FEISHU"}}}}), []string{"Feishu: removed"}, []string{"credentials set"}},
		{"an app with all it needs", "SettingService/UpdateSetting", setting("APP_IM", "value.app_im.feishu", map[string]any{"appIm": map[string]any{"settings": []any{map[string]any{"type": "FEISHU", "feishu": map[string]any{"appId": "b", "appSecret": "t"}}}}}), nil, []string{"loses"}},
		{"no SharePoint", "SettingService/UpdateSetting", setting("EXPORT", "value.export.sharepoint.tenant_id,value.export.sharepoint.client_id", map[string]any{"export": map[string]any{}}), []string{"1 project can no longer export to SharePoint."}, nil},
		{"another mail server", "SettingService/UpdateSetting", email("smtp.new.example.com", "q"), []string{mail}, []string{"stored secret"}},
		{"the same mail server", "SettingService/UpdateSetting", email("smtp.example.com", "q"), nil, []string{mail, "stored secret"}},
		{"a test email", "SettingService/TestEmailSetting", map[string]any{"parent": "workspaces/ws-test", "to": "alice@example.com", "emailSetting": smtp("smtp.example.com", "")}, nil, []string{"stored secret"}},
		{"another AI address", "SettingService/UpdateSetting", ai("value.ai.endpoint", "https://ai.new.example.com/v1"), []string{`The stored secret goes to "ai.new.example.com".`}, nil},
		{"another AI address with its key", "SettingService/UpdateSetting", ai("value.ai.endpoint,value.ai.api_key", "https://ai.new.example.com/v1"), nil, []string{"stored secret"}},
		{"another path of the AI address", "SettingService/UpdateSetting", ai("value.ai.endpoint", "https://ai.example.com/v2"), nil, []string{"stored secret"}},

		{"a new sign-in provider", "IdentityProviderService/CreateIdentityProvider", map[string]any{"identityProviderId": "new-ldap", "identityProvider": newLDAP}, []string{signIn}, nil},
		{"a provider at another address", "IdentityProviderService/UpdateIdentityProvider", map[string]any{"identityProvider": ldap("ldap.new.example.com", "mail", "LDAP", "p"), "updateMask": "config"}, []string{signIn}, []string{"stored secret"}},
		{"a provider with another email field", "IdentityProviderService/UpdateIdentityProvider", provider("ldap.example.com", "uid", "LDAP", "config"), []string{signIn}, []string{"stored secret"}},
		{"a provider's title", "IdentityProviderService/UpdateIdentityProvider", provider("ldap.new.example.com", "uid", "Directory", "title"), nil, []string{signIn, "stored secret"}},
		{"a provider's connection test", "IdentityProviderService/TestIdentityProvider", map[string]any{"identityProvider": ldap("ldap.example.com", "mail", "LDAP", "")}, []string{`The stored secret goes to "ldap.example.com:389".`}, nil},
	})

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	for mask, reason := range map[string]string{
		"config":                        "bind_password is required",
		"title,config.ldap_config.host": `unsupported update_mask "config.ldap_config.host"`,
		"":                              "update_mask must name title, domain or config",
	} {
		res := w.administer(t, user, "IdentityProviderService/UpdateIdentityProvider", provider("ldap.new.example.com", "mail", "Directory", mask))
		require.Contains(t, resultToolError(t, res).Message, reason)
		require.Zero(t, user.asked.Load(), "a refused change is not worth asking about")
	}

	// These rules send some or all of a kind of request to an approver.
	inProd, owner := `resource.environment_id == "prod"`, `request.role == "roles/projectOwner"`
	store := func(rules ...any) {
		value, err := json.Marshal(map[string]any{"rules": rules})
		require.NoError(t, err)
		_, err = w.db.ExecContext(context.Background(), `UPDATE setting SET value = $1 WHERE workspace = 'ws-test' AND name = 'WORKSPACE_APPROVAL'`, value)
		require.NoError(t, err)
	}
	someAccess, someRoles, allRoles, allElse := rule("REQUEST_ACCESS", inProd, admin), rule("REQUEST_ROLE", owner, admin), rule("REQUEST_ROLE", "true", admin), rule("SOURCE_UNSPECIFIED", "true", admin)
	store(someAccess, someRoles, allRoles)
	w.requireWarnings(t, []warned{
		{"access grants on, with a rule for some", "ProjectService/UpdateProject", project("hr", jit, "allowJustInTimeAccess", true), []string{"Access requests that no rule sends to an approver are granted at once."}, []string{access}},
		{"role requests on, with a rule for all", "ProjectService/UpdateProject", project("hr", "allow_request_role", "allowRequestRole", true), nil, []string{"granted at once"}},
		{"removing the only rule of a kind", "SettingService/UpdateSetting", approval(someRoles, allRoles), []string{"Access requests no longer need approval."}, []string{"ole requests no longer"}},
		{"removing the rule that matched everything", "SettingService/UpdateSetting", approval(someAccess, someRoles), []string{"Some role requests no longer need approval."}, nil},
	})
	store(someAccess, someRoles, allRoles, allElse)
	w.requireWarnings(t, []warned{
		{"removing a rule that a fallback one covers", "SettingService/UpdateSetting", approval(someAccess, someRoles, allElse), nil, []string{noLonger}},
	})

	// No rule here matches everything, so some requests need no approval already.
	inTest := `resource.environment_id == "test"`
	prodChange, testChange := rule("CHANGE_DATABASE", inProd, admin), rule("CHANGE_DATABASE", inTest, admin)
	const mayNot = "Some database changes may no longer need approval."
	store(prodChange, testChange)
	w.requireWarnings(t, []warned{
		{"removing one of two rules", "SettingService/UpdateSetting", approval(testChange), []string{mayNot}, nil},
		{"a rule that names no approver ahead of one that does", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", `statement.affected_rows < 10`), prodChange, testChange), []string{`Adds "CHANGE_DATABASE" for database changes, no approval needed: when`, "> statement.affected_rows < 10"}, []string{mayNot}},
		{"a rule that loses its approvers", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", inProd), testChange), []string{`Changes "CHANGE_DATABASE" for database changes, no approval needed.`, mayNot}, nil},
		{"a rule replaced by one for everything that names no approver", "SettingService/UpdateSetting", approval(testChange, rule("CHANGE_DATABASE", "true")), []string{`Adds "CHANGE_DATABASE" for database changes, no approval needed.`, mayNot}, nil},
		{"a rule replaced by one for everything that names an approver", "SettingService/UpdateSetting", approval(testChange, rule("CHANGE_DATABASE", "true", admin)), nil, []string{"no longer need approval"}},
		{"a rule with the same condition and no approver ahead of it", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", inProd), prodChange, testChange), []string{mayNot}, nil},
		{"another approver", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", inProd, "roles/projectOwner"), testChange), nil, []string{"need approval"}},
		{"the rules in another order", "SettingService/UpdateSetting", approval(testChange, prodChange), nil, []string{"need approval"}},
		{"one more rule", "SettingService/UpdateSetting", approval(prodChange, testChange, rule("CHANGE_DATABASE", `statement.affected_rows > 100`, admin)), nil, []string{"need approval"}},
		{"a rule that names no approver after those that do", "SettingService/UpdateSetting", approval(prodChange, testChange, rule("CHANGE_DATABASE", `statement.affected_rows > 100`)), nil, []string{"need approval"}},
	})
	const title = "Two approvals for anything risky in production"
	named := func(roles ...any) map[string]any {
		r := rule("SOURCE_UNSPECIFIED", `resource.project_id == "hr"`, roles...)
		r["template"].(map[string]any)["title"] = title
		return r
	}
	store(testChange, named(admin))
	w.requireWarnings(t, []warned{
		{"a fallback rule that loses its approvers", "SettingService/UpdateSetting", approval(testChange, named()), []string{"4 kinds of request lose approval, or may lose it."}, nil},
	})
	store(rule("CHANGE_DATABASE", inTest, admin), rule("CREATE_DATABASE", inTest, admin), rule("REQUEST_ROLE", inTest, admin), rule("REQUEST_ACCESS", inTest, admin), named(admin))
	w.requireWarnings(t, []warned{
		{"a fallback rule behind a rule of each kind", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", inTest, admin), rule("CREATE_DATABASE", inTest, admin), rule("REQUEST_ROLE", inTest, admin), rule("REQUEST_ACCESS", inTest, admin), named()), []string{"4 kinds of request lose approval, or may lose it."}, nil},
	})
	store(rule("CHANGE_DATABASE", inProd), prodChange, testChange)
	w.requireWarnings(t, []warned{
		{"removing a rule that never decided", "SettingService/UpdateSetting", approval(rule("CHANGE_DATABASE", inProd), testChange), nil, []string{mayNot}},
	})
}

// devEnterpriseLicense is the pre-signed dev-mode Enterprise license, under
// which each instance is activated on its own.
const devEnterpriseLicense = "eyJhbGciOiJSUzI1NiIsImtpZCI6InYxIiwidHlwIjoiSldUIn0.eyJpbnN0YW5jZUNvdW50Ijo5OTksInRyaWFsaW5nIjpmYWxzZSwicGxhbiI6IkVOVEVSUFJJU0UiLCJvcmdOYW1lIjoiYmIiLCJhdWQiOiJiYi5saWNlbnNlIiwiZXhwIjo3OTc0OTc5MjAwLCJpYXQiOjE2NjM2Njc1NjEsImlzcyI6ImJ5dGViYXNlIiwic3ViIjoiMDAwMDEwMDAuIn0.JjYCMeAAMB9FlVeDFLdN3jvFcqtPsbEzaIm1YEDhUrfekthCbIOeX_DB2Bg2OUji3HSX5uDvG9AkK4Gtrc4gLMPI3D5mk3L-6wUKZ0L4REztS47LT4oxVhpqPQayYa9lKJB1YoHaqeMV4Z5FXeOXwuACoELznlwpT6pXo9xXm_I6QwQiO7-zD83XOTO4PRjByc-q3GKQu_64zJMIKiCW0I8a3GvrdSnO7jUuYU1KPmCuk0ZRq3I91m29LTo478BMST59HqCLj1GGuCKtR3SL_376XsZfUUM0iSAur5scg99zNGWRj-sUo05wbAadYx6V6TKaWrBUi_8_0RnJyP5gbA"

func TestAdministerWorkspaceWarnsAboutDatabases(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'SYSTEM', jsonb_build_object('license', '`+devEnterpriseLicense+`')) ON CONFLICT (workspace, name) DO UPDATE SET value = setting.value || EXCLUDED.value`)
	w.exec(t, `
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('web', 'ws-test', 'Web', false), ('old', 'ws-test', 'Old', true), ('gone', 'ws-test', 'Gone', true), ('idle', 'ws-test', 'Idle', true);
		INSERT INTO service_account (email, name, workspace, project, service_key_hash) VALUES ('bot@old.service.bytebase.com', 'Bot', 'ws-test', 'old', 'x');
		INSERT INTO saved_query (resource_id, creator, project, name, statement) VALUES ('q1', 'bot@old.service.bytebase.com', 'web', 'q', 'SELECT 1'), ('q2', 'bob@example.com', 'web', 'q', 'SELECT 1');
		INSERT INTO instance (resource_id, workspace, project, environment, deleted, metadata) VALUES
			('pg', 'ws-test', NULL, 'test', false, '{"engine": "POSTGRES", "activation": true, "dataSources": [
				{"id": "admin", "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "u", "obfuscatedPassword": "cA==", "externalSecret": {"secretType": "VAULT_KV_V2", "url": "https://vault.example.com"}},
				{"id": "ro", "type": "READ_ONLY", "host": "db.example.com", "port": "5432", "username": "r", "obfuscatedPassword": "cA=="}]}'),
			('plain', 'ws-test', NULL, 'test', false, '{"engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "u", "obfuscatedPassword": "cA=="}]}'),
			('archived', 'ws-test', NULL, NULL, true, '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}'),
			('replica', 'ws-test', NULL, 'test', false, '{"engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN"}, {"id": "ro", "type": "READ_ONLY"}]}'),
			('vault', 'ws-test', NULL, 'test', false, '{"engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN", "externalSecret": {"secretType": "VAULT_KV_V2", "url": "https://vault.example.com"}}]}'),
			('hr-pg', 'ws-test', 'hr', NULL, true, '{"engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN"}]}');
		INSERT INTO db (instance, name, project, environment, metadata) VALUES
			('pg', 'inherits', 'hr', NULL, '{}'), ('pg', 'own', 'hr', 'prod', '{"labels": {"tier": "gold"}}'), ('pg', 'spare', 'default-ws-test', 'prod', '{}'),
			('plain', 'moved', 'old', NULL, '{}'), ('archived', 'past', 'gone', NULL, '{}'), ('hr-pg', 'past', 'hr', NULL, '{}');
		INSERT INTO db_group (project, resource_id, name, expression) VALUES
			('hr', 'gold', 'Gold', '{"expression": "resource.database_labels[\"tier\"] == \"gold\""}'),
			('hr', 'in-prod', 'Prod', '{"expression": "resource.environment_id == \"prod\""}'),
			('web', 'everything', 'All', '{"expression": "true"}');
		INSERT INTO plan (project, id, creator, name, description, deleted, config) VALUES
			('hr', 1, 'bob@example.com', 'p', '', false, '{"specs": [{"id": "s", "changeDatabaseConfig": {"targets": ["projects/hr/databaseGroups/gold"]}}]}'),
			('hr', 2, 'bob@example.com', 'p', '', false, '{"hasRollout": true, "specs": [{"id": "s", "changeDatabaseConfig": {"targets": ["projects/hr/databaseGroups/gold"]}}]}'),
			('hr', 3, 'bob@example.com', 'p', '', true, '{"specs": [{"id": "s", "changeDatabaseConfig": {"targets": ["projects/hr/databaseGroups/gold"]}}]}'),
			('gone', 1, 'bob@example.com', 'p', '', false, '{}'), ('web', 1, 'bob@example.com', 'p', '', false, '{}');
		INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES
			(1, 'gone', 1, 'plain', 'moved', 'DATABASE_MIGRATE'), (2, 'gone', 1, 'plain', 'moved', 'DATABASE_MIGRATE'), (1, 'web', 1, 'archived', 'past', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (1, 'gone', 1, 0, 'PENDING'), (2, 'gone', 2, 0, 'FAILED');
		INSERT INTO review_config (id, workspace, name) VALUES ('used', 'ws-test', 'Used'), ('unused', 'ws-test', 'Unused');
		INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
			('ws-test', 'ENVIRONMENT', 'environments/test', 'TAG', '{"tags": {"bb.tag.review_config": "reviewConfigs/used"}}'),
			('ws-test', 'PROJECT', 'projects/hr', 'TAG', '{"tags": {"bb.tag.review_config": "reviewConfigs/used"}}');`)

	const (
		notMasked = "Data on an instance that is not activated is not masked."
		admin     = "Queries then connect with the admin data source."
		readOnly  = "Queries through a read-only data source fail without activation."
		secrets   = "Connections stop using the secret manager without activation."
		secretTo  = "The stored secret goes to"
	)
	instance := func(name, path string, value any) map[string]any {
		return map[string]any{"instance": map[string]any{"name": "instances/" + name, path: value}, "updateMask": path}
	}
	database := func(name, path string, value any) map[string]any {
		return map[string]any{"database": map[string]any{"name": "instances/pg/databases/" + name, path: value}, "updateMask": path}
	}
	dataSource := func(id, mask string, fields map[string]any) map[string]any {
		fields["id"] = id
		return map[string]any{"name": "instances/pg", "dataSource": fields, "updateMask": mask}
	}
	named := func(name string, extra ...string) map[string]any {
		body := map[string]any{"name": name}
		for _, flag := range extra {
			body[flag] = true
		}
		return body
	}
	group := func(expression string) map[string]any {
		return map[string]any{"databaseGroup": map[string]any{"name": "projects/hr/databaseGroups/gold", "databaseExpr": map[string]any{"expression": expression}}, "updateMask": "database_expr"}
	}

	w.requireWarnings(t, []warned{
		{"activation off", "InstanceService/UpdateInstance", instance("pg", "activation", false), []string{notMasked, "Read-only data sources and the secret manager stop working."}, nil},
		{"activation off, with one plain data source", "InstanceService/UpdateInstance", instance("plain", "activation", false), []string{notMasked}, []string{readOnly, secrets}},
		{"activation off, with a read-only data source", "InstanceService/UpdateInstance", instance("replica", "activation", false), []string{notMasked, readOnly}, []string{secrets}},
		{"activation off, with an external secret", "InstanceService/UpdateInstance", instance("vault", "activation", false), []string{notMasked, secrets}, []string{readOnly}},
		{"restoring an instance", "InstanceService/UndeleteInstance", named("instances/archived"), []string{notMasked}, nil},
		{"restoring an activated instance", "InstanceService/UndeleteInstance", named("projects/hr/instances/hr-pg"), nil, []string{notMasked}},
		{"an instance's environment", "InstanceService/UpdateInstance", instance("pg", "environment", "environments/prod"), []string{"Also changes the environment of 1 database.", `Joins database group "in-prod".`}, []string{notMasked}},
		{"an instance's environment as it is", "InstanceService/UpdateInstance", instance("pg", "environment", "environments/test"), nil, []string{"Also changes", "Joins"}},
		{"fewer databases to sync", "InstanceService/UpdateInstance", map[string]any{"instance": map[string]any{"name": "instances/pg", "syncDatabases": map[string]any{"databases": []any{"own"}}}, "updateMask": "sync_databases"}, []string{"Removes 2 databases from Bytebase at the next sync."}, nil},
		{"removing the read-only data source", "InstanceService/RemoveDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"id": "ro"}}, []string{admin}, nil},
		{"a data source at another address", "InstanceService/UpdateDataSource", dataSource("ro", "host", map[string]any{"host": "new.example.com"}), []string{secretTo + ` "new.example.com:5432".`}, nil},
		{"a data source at another address with its password", "InstanceService/UpdateDataSource", dataSource("ro", "host,password", map[string]any{"host": "new.example.com", "password": "q"}), nil, []string{secretTo}},
		{"a data source through another tunnel", "InstanceService/UpdateDataSource", dataSource("ro", "ssh_host,ssh_port", map[string]any{"sshHost": "ssh.example.com", "sshPort": "22"}), []string{secretTo + ` "ssh.example.com:22".`}, nil},
		{"a data source's user", "InstanceService/UpdateDataSource", dataSource("ro", "username", map[string]any{"username": "x"}), nil, []string{secretTo}},
		{"archiving an instance with its databases", "InstanceService/DeleteInstance", named("instances/pg", "force"), []string{"Moves 2 databases to the default project. Restoring won't undo that."}, nil},
		{"deleting an instance for good", "InstanceService/DeleteInstance", named("instances/archived", "purge"), []string{"Deletes its tasks and query history in 1 project."}, nil},
		{"importing instances into a project", "InstanceService/ImportInstances", map[string]any{"parent": "projects/hr", "neonCredential": map[string]any{"apiKey": "k"}, "imports": []any{map[string]any{"instanceId": "new", "instance": map[string]any{"title": "New"}, "username": "bb", "connectionDatabase": "app", "neonBranch": map[string]any{"projectId": "quiet-sun-1", "branchId": "br-quiet-sun-1"}}}}, []string{"Their databases can never move to another project."}, []string{notMasked}},
		{"the sample instance", "InstanceService/PrepareSampleProjectInstance", map[string]any{"parent": "projects/hr"}, []string{"A workspace gets one sample instance."}, []string{"seven days"}},

		{"deleting a project for good", "ProjectService/DeleteProject", named("projects/old", "purge"), []string{"Moves 1 database to the default project.", "Deletes saved queries in 1 other project."}, nil},
		{"deleting an empty project for good", "ProjectService/DeleteProject", named("projects/idle", "purge"), nil, []string{"Moves", "saved queries"}},
		{"archiving a project", "ProjectService/DeleteProject", named("projects/hr"), nil, []string{"Moves", "saved queries"}},
		{"restoring a project with waiting task runs", "ProjectService/UndeleteProject", named("projects/gone"), []string{"Starts 1 waiting task run again."}, nil},
		{"restoring a project without any", "ProjectService/UndeleteProject", named("projects/idle"), nil, []string{"task run"}},

		{"a database's project", "DatabaseService/UpdateDatabase", database("own", "project", "projects/web"), []string{`The roles and policies of project "hr" stop applying.`, `Joins database group "everything".`}, []string{"Leaves"}},
		{"a database's environment", "DatabaseService/UpdateDatabase", database("own", "environment", "environments/test"), []string{`Leaves database group "in-prod".`}, []string{"stop applying", "of its instance"}},
		{"a database without its own environment", "DatabaseService/UpdateDatabase", database("own", "environment", ""), []string{`Takes the environment of its instance, "test".`, `Leaves database group "in-prod".`}, nil},
		{"a database's labels", "DatabaseService/UpdateDatabase", database("inherits", "labels", map[string]any{"tier": "gold"}), []string{`Joins database group "gold".`}, []string{"Leaves"}},
		{"a group's condition", "DatabaseGroupService/UpdateDatabaseGroup", group(`resource.database_name == "inherits"`), []string{"The group gains 1 database and loses 1."}, nil},
		{"a group's condition that matches the same", "DatabaseGroupService/UpdateDatabaseGroup", group(`resource.database_name == "own"`), nil, []string{"gains", "loses"}},
		{"deleting a group that a plan targets", "DatabaseGroupService/DeleteDatabaseGroup", named("projects/hr/databaseGroups/gold"), []string{"1 open plan targeting it can no longer roll out."}, nil},
		{"deleting another group", "DatabaseGroupService/DeleteDatabaseGroup", named("projects/hr/databaseGroups/in-prod"), nil, []string{"open plan"}},
		{"deleting a review config in use", "ReviewConfigService/DeleteReviewConfig", named("reviewConfigs/used"), []string{"Stops reviewing SQL with it in 1 environment and 1 project."}, nil},
		{"deleting another review config", "ReviewConfigService/DeleteReviewConfig", named("reviewConfigs/unused"), nil, []string{"Stops reviewing"}},
	})
}

func TestAdministerWorkspaceWarnsAboutMasking(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'SYSTEM', jsonb_build_object('license', '`+devEnterpriseLicense+`')) ON CONFLICT (workspace, name) DO UPDATE SET value = setting.value || EXCLUDED.value`)
	w.exec(t, `
		INSERT INTO project (resource_id, workspace, name, setting) VALUES ('web', 'ws-test', 'Web', '{"dataClassificationConfigId": "c"}');
		UPDATE project SET setting = setting || '{"dataClassificationConfigId": "c"}' WHERE resource_id = 'hr';
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES
			('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "activation": true}'), ('off', 'ws-test', 'prod', '{"engine": "POSTGRES"}');
		INSERT INTO project (resource_id, workspace, name, setting, deleted) VALUES ('old', 'ws-test', 'Old', '{"dataClassificationConfigId": "c"}', true);
		INSERT INTO instance (resource_id, workspace, project, environment, metadata) VALUES ('old-pg', 'ws-test', 'old', 'prod', '{"engine": "POSTGRES", "activation": true}');
		INSERT INTO db (instance, name, project) VALUES ('pg', 'staff', 'hr'), ('off', 'staff', 'hr'), ('pg', 'past', 'old'), ('old-pg', 'past', 'old');
		INSERT INTO db_schema (instance, db_name, metadata, config) SELECT instance, name,
			'{"name": "staff", "schemas": [{"name": "public", "tables": [{"name": "people", "columns": [{"name": "id"}, {"name": "email"}, {"name": "phone"}, {"name": "salary"}]}]}]}',
			'{"schemas": [{"name": "public", "tables": [{"name": "people", "columns": [{"name": "email", "semanticType": "contact"}, {"name": "phone", "semanticType": "contact"}, {"name": "salary", "classification": "1"}]}]}]}' FROM db;
		INSERT INTO setting (workspace, name, value) VALUES
			('ws-test', 'SEMANTIC_TYPES', '{"types": [{"id": "contact", "title": "Contact", "algorithm": {"fullMask": {"substitution": "*"}}}]}'),
			('ws-test', 'DATA_CLASSIFICATION', '{"configs": [{"id": "c", "title": "C", "levels": [{"title": "Low", "level": 1}, {"title": "High", "level": 2}], "classification": {"1": {"id": "1", "title": "Pay", "level": 2}}}]}');
		INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES ('ws-test', 'WORKSPACE', 'workspaces/ws-test', 'MASKING_RULE', '{"rules": [
			{"id": "r1", "condition": {"title": "Pay", "expression": "resource.classification_level >= 2 && resource.environment_id == \"prod\""}, "algorithm": {"fullMask": {"substitution": "*"}}}]}');`)

	const stops = "Stops masking"
	catalog := func(instance string, columns ...map[string]any) map[string]any {
		return map[string]any{"catalog": map[string]any{"name": "instances/" + instance + "/databases/staff/catalog", "schemas": []any{map[string]any{
			"name": "public", "tables": []any{map[string]any{"name": "people", "columns": map[string]any{"columns": columns}}},
		}}}}
	}
	setting := func(name, field string, value map[string]any) map[string]any {
		return map[string]any{"setting": map[string]any{"name": "settings/" + name, "value": map[string]any{field: value}}, "updateMask": "value." + field}
	}
	classification := func(level int) map[string]any {
		return setting("DATA_CLASSIFICATION", "dataClassification", map[string]any{"configs": []any{map[string]any{
			"id": "c", "title": "C", "levels": []any{map[string]any{"title": "Low", "level": 1}, map[string]any{"title": "High", "level": 2}},
			"classification": map[string]any{"1": map[string]any{"id": "1", "title": "Pay", "level": level}},
		}}})
	}
	semanticTypes := func(types ...any) map[string]any {
		return setting("SEMANTIC_TYPES", "semanticType", map[string]any{"types": types})
	}
	database := func(path, value string) map[string]any {
		return map[string]any{"database": map[string]any{"name": "instances/pg/databases/staff", path: value}, "updateMask": path}
	}

	w.requireWarnings(t, []warned{
		{"a column without its semantic type", "DatabaseCatalogService/UpdateDatabaseCatalog", catalog("pg", map[string]any{"name": "email", "semanticType": ""}), []string{"Stops masking 1 column."}, nil},
		{"a column with another semantic type", "DatabaseCatalogService/UpdateDatabaseCatalog", catalog("pg", map[string]any{"name": "email", "semanticType": "bb.default"}), nil, []string{stops}},
		{"a column on an instance that is not masked", "DatabaseCatalogService/UpdateDatabaseCatalog", catalog("off", map[string]any{"name": "email", "semanticType": ""}), nil, []string{stops}},
		{"a removed semantic type", "SettingService/UpdateSetting", semanticTypes(), []string{"Stops masking 6 columns."}, nil},
		{"another semantic type", "SettingService/UpdateSetting", semanticTypes(map[string]any{"id": "contact", "title": "Contact", "algorithm": map[string]any{"fullMask": map[string]any{"substitution": "*"}}}, map[string]any{"id": "more", "title": "More"}), nil, []string{stops}},
		{"a lower classification level", "SettingService/UpdateSetting", classification(1), []string{"Stops masking 3 columns."}, nil},
		{"a database in another environment", "DatabaseService/UpdateDatabase", database("environment", "environments/test"), []string{"Stops masking 1 column."}, nil},
		{"a database in another project", "DatabaseService/UpdateDatabase", database("project", "projects/web"), nil, []string{stops}},
		{"removing the environment a masking rule reads", "SettingService/UpdateSetting", setting("ENVIRONMENT", "environment", map[string]any{"environments": []any{map[string]any{"id": "test", "title": "Test"}}}), []string{"4 databases and 3 instances lose their environment.", "Stops masking 3 columns."}, nil},
		{"deleting a project for good", "ProjectService/DeleteProject", map[string]any{"name": "projects/old", "purge": true}, []string{"Moves 1 database to the default project, unmasking 1 column."}, nil},
	})

	// A workspace from before default projects had IDs of their own keeps one
	// named "default". Here only it has no masking rule.
	w.exec(t, `
		UPDATE project SET resource_id = 'default' WHERE resource_id = 'default-ws-test';
		UPDATE policy SET payload = '{"rules": [{"id": "r1", "condition": {"title": "Pay", "expression": "resource.project_id != \"default\""}, "algorithm": {"fullMask": {"substitution": "*"}}}]}' WHERE type = 'MASKING_RULE'`)
	w.requireWarnings(t, []warned{
		{"deleting a project for good, with an older default project", "ProjectService/DeleteProject", map[string]any{"name": "projects/old", "purge": true}, []string{"Moves 1 database to the default project, unmasking 2 columns."}, nil},
	})

	// A form reads at most a hundred schemas.
	w.exec(t, `
		INSERT INTO db (instance, name, project) SELECT 'pg', 'more' || n, 'hr' FROM generate_series(1, 100) n;
		INSERT INTO db_schema (instance, db_name, metadata, config) SELECT 'pg', 'more' || n, '{}', '{"schemas": [{"tables": [{"columns": [{"name": "email", "semanticType": "contact"}]}]}]}' FROM generate_series(1, 100) n`)
	w.requireWarnings(t, []warned{
		{"a removed semantic type in many databases", "SettingService/UpdateSetting", semanticTypes(), []string{"May stop masking columns in 103 databases."}, nil},
	})
}

func TestAdministerWorkspaceShowsTheReviewRulesInEffect(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('web', 'ws-test', 'Web');
		INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES
			('ws-test', 'WORKSPACE', 'workspaces/ws-test', 'REVIEW_RULE', '{"rules": ["SYNTAX", "WALK_THROUGH", "REQUIRE_WHERE"]}', true),
			('ws-test', 'PROJECT', 'projects/web', 'REVIEW_RULE', '{"rules": ["SYNTAX", "PRIOR_BACKUP"]}', true),
			('ws-test', 'PROJECT', 'projects/default-ws-test', 'REVIEW_RULE', '{"rules": ["SYNTAX", "PRIOR_BACKUP"]}', false);`)
	policy := func(resource, mask string, enforce bool, rules ...any) map[string]any {
		return map[string]any{"policy": map[string]any{"name": resource + "/policies/review_rule", "type": "REVIEW_RULE", "enforce": enforce, "reviewRulePolicy": map[string]any{"rules": rules}}, "updateMask": mask, "allowMissing": true}
	}
	create := func(rules ...any) map[string]any {
		return map[string]any{"parent": "projects/hr", "type": "REVIEW_RULE", "policy": map[string]any{"type": "REVIEW_RULE", "reviewRulePolicy": map[string]any{"rules": rules}}}
	}
	const (
		payload = "review_rule_policy"
		allOff  = "Turns every review rule off, because SYNTAX is off."
	)
	w.requireWarnings(t, []warned{
		{"a project's first policy", "OrgPolicyService/CreatePolicy", create("SYNTAX", "PRIOR_BACKUP"), []string{"Turns off WALK_THROUGH, REQUIRE_WHERE.", "Turns on PRIOR_BACKUP."}, nil},
		{"a project's first policy through an update", "OrgPolicyService/UpdatePolicy", policy("projects/hr", payload, true, "SYNTAX", "WALK_THROUGH"), []string{"Turns off REQUIRE_WHERE."}, []string{"Turns on"}},
		{"a policy without SYNTAX", "OrgPolicyService/CreatePolicy", create("WALK_THROUGH", "REQUIRE_WHERE"), []string{allOff}, nil},
		{"taking SYNTAX out", "OrgPolicyService/UpdatePolicy", policy("projects/web", payload, true, "PRIOR_BACKUP"), []string{allOff}, nil},
		{"a policy that is no longer enforced", "OrgPolicyService/UpdatePolicy", policy("projects/web", "enforce", false), []string{"Turns off PRIOR_BACKUP.", "Turns on WALK_THROUGH, REQUIRE_WHERE."}, nil},
		{"the rules of a policy that is off", "OrgPolicyService/UpdatePolicy", policy("projects/default-ws-test", payload, false, "SYNTAX"), []string{"Rules: removes PRIOR_BACKUP", "The same rules stay on."}, nil},
		{"removing a project's policy", "OrgPolicyService/DeletePolicy", map[string]any{"name": "projects/web/policies/review_rule"}, []string{"Turns off PRIOR_BACKUP.", "Turns on WALK_THROUGH, REQUIRE_WHERE."}, nil},
		{"the workspace's policy", "OrgPolicyService/UpdatePolicy", policy("workspaces/ws-test", payload, true, "SYNTAX", "REQUIRE_WHERE"), []string{"Turns off WALK_THROUGH."}, []string{"PRIOR_BACKUP"}},
	})
}

func TestAdministerWorkspaceChangesWhatAWebhookReports(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO project_webhook (resource_id, project, payload) VALUES ('hook', 'hr', '{"type": "SLACK", "title": "Chat", "url": "https://hooks.slack.com/services/x", "activities": ["ISSUE_CREATED"]}')`)
	for _, mask := range []string{"notification_type", "notification_types"} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, "ProjectService/UpdateWebhook", map[string]any{
			"webhook": map[string]any{"name": "projects/hr/webhooks/hook", "notificationTypes": []any{"ISSUE_CREATED", "PIPELINE_FAILED"}}, "updateMask": mask,
		})
		require.False(t, res.IsError, "%s: %s", mask, resultText(t, res))
		require.Contains(t, user.lastParams(t).Message, "PIPELINE_FAILED", mask)
		require.Contains(t, w.one(t, `SELECT payload->>'activities' FROM project_webhook WHERE resource_id = 'hook'`), "PIPELINE_FAILED", mask)
		w.exec(t, `UPDATE project_webhook SET payload = payload || '{"activities": ["ISSUE_CREATED"]}' WHERE resource_id = 'hook'`)
	}
}

func TestAdministerWorkspaceNamesWhoGetsAccessInTheMessage(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('ws-test', 'reader', 'Reader', '', '{"permissions": ["bb.roles.list"]}');
		INSERT INTO user_group (workspace, id, email, name, payload) VALUES ('ws-test', 'ops', 'ops@example.com', 'Ops', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}');`)
	long := strings.Repeat("Reads the reports of every team. ", 8)
	message, _, _ := w.form(t, "GroupService/UpdateGroup", map[string]any{
		"group": map[string]any{"name": "groups/ops@example.com", "description": long, "members": []any{
			map[string]any{"member": "users/bob@example.com", "role": "OWNER"}, map[string]any{"member": "users/carol@example.com", "role": "MEMBER"},
		}}, "updateMask": "description,members",
	})
	require.Contains(t, message, "carol@example.com")
	message, _, _ = w.form(t, "RoleService/UpdateRole", map[string]any{
		"role": map[string]any{"name": "roles/reader", "description": long, "permissions": []any{"bb.roles.list", "bb.sql.dml"}}, "updateMask": "description,permissions",
	})
	require.Contains(t, message, "bb.sql.dml")
}

func TestSetJustInTimeAccessSaysWhenRequestsAreGrantedAtOnce(t *testing.T) {
	w := newAdministration(t)
	for _, tc := range []struct{ name, rules, want string }{
		{"no rule", `[]`, "\nAccess requests are granted at once: no rule names an approver."},
		{"a rule with an approver", `[{"source": "REQUEST_ACCESS", "condition": {"expression": "true"}, "template": {"flow": {"roles": ["roles/projectOwner"]}}}]`, ""},
	} {
		w.exec(t, `INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'WORKSPACE_APPROVAL', '{"rules": `+tc.rules+`}') ON CONFLICT (workspace, name) DO UPDATE SET value = EXCLUDED.value`)
		user := &asker{answer: confirmAnswer(confirmChoiceChange)}
		_, err := connectLegacy(t, w.endpoint, w.token, &mcp.ClientOptions{ElicitationHandler: user.handle}).CallTool(context.Background(), &mcp.CallToolParams{
			Name: "set_just_in_time_access", Arguments: map[string]any{"project": "projects/hr", "enabled": true},
		})
		require.NoError(t, err)
		require.Equal(t, "Turn on just-in-time access, as alice@example.com?\nProject \"hr\"\nActive grants that have not expired apply again at once."+tc.want, user.lastParams(t).Message, tc.name)
	}
}

func TestAdministerWorkspaceTestsAConnectionBeforeSavingIt(t *testing.T) {
	const closed = "1"
	w := newAdministration(t)
	target := testcontainer.SharedTargetPgContainer(t)
	w.exec(t, `INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'ws-test',
		'{"title": "Prod", "engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN", "host": "old.example.com", "port": "5432"}]}')`)
	dataSource := func(port string) map[string]any {
		return map[string]any{"id": "admin", "type": "ADMIN", "host": target.GetHost(), "port": port, "username": "postgres", "password": "root-password"}
	}
	instance := func(id, port string) map[string]any {
		return map[string]any{"name": "instances/" + id, "title": id, "engine": "POSTGRES", "dataSources": []any{dataSource(port)}}
	}
	createdBy := func(id, port string) map[string]any {
		return map[string]any{"instance": instance(id, port), "updateMask": "title", "allowMissing": true}
	}
	for _, tc := range []struct {
		name, operation string
		body            func(port string) map[string]any
		// saved reads the port of what the request saves.
		saved, before string
	}{
		{"a data source", "InstanceService/UpdateDataSource", func(port string) map[string]any {
			return map[string]any{"name": "instances/prod", "dataSource": dataSource(port), "updateMask": "host,port,username,password"}
		}, "prod", "5432"},
		{"a new instance", "InstanceService/CreateInstance", func(port string) map[string]any {
			return map[string]any{"instanceId": "created", "instance": instance("created", port)}
		}, "created", ""},
		{"an update that creates an instance", "InstanceService/UpdateInstance", func(port string) map[string]any { return createdBy("upserted", port) }, "upserted", ""},
		{"a batch that creates an instance", "InstanceService/BatchUpdateInstances", func(port string) map[string]any {
			return map[string]any{"requests": []any{
				map[string]any{"instance": map[string]any{"name": "instances/prod", "title": "Prod"}, "updateMask": "title", "allowMissing": true},
				createdBy("batched", port),
			}}
		}, "batched", ""},
	} {
		port := func() string {
			return w.one(t, `SELECT coalesce(max(metadata->'dataSources'->0->>'port'), '') FROM instance WHERE resource_id = '`+tc.saved+`'`)
		}
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body(closed))
		require.True(t, res.IsError, tc.name)
		require.Equal(t, "CONNECTION_TEST_FAILED", resultToolError(t, res).Code, tc.name)
		require.Equal(t, int32(1), user.asked.Load(), tc.name)
		require.Equal(t, tc.before, port(), tc.name)

		res = w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, tc.operation, tc.body(target.GetPort()))
		require.False(t, res.IsError, "%s: %s", tc.name, resultText(t, res))
		require.Equal(t, target.GetPort(), port(), tc.name)
	}
}

// The connection test comes before the save, so an instance the batch adds may
// still wait for the license an earlier update frees.
func TestAdministerWorkspaceTestsAnInstanceThatTakesALicenseTheBatchFrees(t *testing.T) {
	w := newAdministration(t)
	target := testcontainer.SharedTargetPgContainer(t)
	one := 1
	w.stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Instances: store.InstanceLimits{Activated: &one}}, nil
	})
	w.exec(t, `UPDATE setting SET value = '{}' WHERE name = 'SYSTEM'`) // A plan without masking leaves out its warning, so the form fits.
	w.exec(t, `INSERT INTO instance (resource_id, workspace, metadata) VALUES ('old', 'ws-test', '{"title": "Old", "engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN"}]}')`)
	res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "InstanceService/BatchUpdateInstances", map[string]any{"requests": []any{
		map[string]any{"instance": map[string]any{"name": "instances/old", "activation": false}, "updateMask": "activation"},
		map[string]any{"instance": map[string]any{"name": "instances/new", "title": "New", "engine": "POSTGRES", "activation": true, "dataSources": []any{
			map[string]any{"id": "admin", "type": "ADMIN", "host": target.GetHost(), "port": target.GetPort(), "username": "postgres", "password": "root-password"},
		}}, "updateMask": "activation", "allowMissing": true},
	}})
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, "new", w.one(t, `SELECT string_agg(resource_id, ',') FROM instance WHERE (metadata->>'activation')::boolean`))
}

func TestAdministerWorkspaceTellsApartColumnsWithDotsInTheirNames(t *testing.T) {
	ctx := context.Background()
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'ws-test', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, project, name) VALUES ('prod', 'hr', 'app');`)
	_, err := w.stores.UpsertDBSchema(ctx, "prod", "app", &metadatapb.DatabaseSchemaMetadata{Name: "app"}, nil, time.Now())
	require.NoError(t, err)
	message, rows, _ := w.form(t, "DatabaseCatalogService/UpdateDatabaseCatalog", map[string]any{"catalog": map[string]any{
		"name": "instances/prod/databases/app/catalog", "schemas": []any{map[string]any{"name": "public", "tables": []any{
			map[string]any{"name": "a.b", "columns": map[string]any{"columns": []any{map[string]any{"name": "c", "classification": "1-1"}}}},
			map[string]any{"name": "a", "columns": map[string]any{"columns": []any{map[string]any{"name": "b.c", "classification": "1-2"}}}},
		}}},
	}})
	require.Contains(t, message+rows, `Classification "1-1" on public."a.b".c`)
	require.Contains(t, message+rows, `Classification "1-2" on public.a."b.c"`)
}

func TestAdministerWorkspaceAsksAgainWhenAPolicyIsGoneAfterTheAnswer(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES ('ws-test', 'PROJECT', 'projects/hr', 'QUERY_DATA', '{}', true)`)
	w.beforeSave = func() { w.exec(t, `DELETE FROM policy WHERE type = 'QUERY_DATA'`) }
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "OrgPolicyService/UpdatePolicy", map[string]any{
		"policy":     map[string]any{"name": "projects/hr/policies/data_query", "type": "DATA_QUERY", "queryDataPolicy": map[string]any{"disableCopyData": true}},
		"updateMask": "queryDataPolicy", "allowMissing": true,
	})
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "changed after the user was asked")
	require.Equal(t, "0", w.one(t, `SELECT count(*)::text FROM policy WHERE type = 'QUERY_DATA'`), "the user confirmed an update, not a policy of its own")
}

func TestAdministerWorkspaceKeepsTheCatalogARequestLeavesOut(t *testing.T) {
	ctx := context.Background()
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'ws-test', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, project, name) VALUES ('prod', 'hr', 'app');`)
	_, err := w.stores.UpsertDBSchema(ctx, "prod", "app", &metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}}, nil, time.Now())
	require.NoError(t, err)
	stored := func() *storepb.DatabaseConfig {
		object := func(semanticType string, properties map[string]*storepb.ObjectSchema) *storepb.ObjectSchema {
			o := &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING, SemanticType: semanticType}
			if properties != nil {
				o.Type, o.Kind = storepb.ObjectSchema_OBJECT, &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: properties}}
			}
			return o
		}
		return &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{
			{Name: "public", Tables: []*storepb.TableCatalog{
				{Name: "people", Columns: []*storepb.ColumnCatalog{
					{Name: "email", SemanticType: masker.EmailSemanticTypeID, Classification: "1-1"},
					{Name: "phone", SemanticType: masker.PhoneSemanticTypeID},
					{Name: "profile", ObjectSchema: object("", map[string]*storepb.ObjectSchema{
						"city": object(masker.AddressSemanticTypeID, nil), "ssn": object(masker.NationalIDSemanticTypeID, nil),
					})},
				}},
				{Name: "orders", Columns: []*storepb.ColumnCatalog{{Name: "card", SemanticType: masker.CreditCardSemanticTypeID}}},
			}},
			{Name: "audit", Tables: []*storepb.TableCatalog{{Name: "events", ObjectSchema: object("", map[string]*storepb.ObjectSchema{"ip": object(masker.IPAddressSemanticTypeID, nil)})}}},
		}}
	}
	// table is a request for one table of one schema.
	table := func(schema, name string, kind map[string]any) map[string]any {
		tableCatalog := map[string]any{"name": name}
		maps.Copy(tableCatalog, kind)
		return map[string]any{"catalog": map[string]any{"name": "instances/prod/databases/app/catalog", "schemas": []any{
			map[string]any{"name": schema, "tables": []any{tableCatalog}},
		}}}
	}
	column := func(column map[string]any) map[string]any {
		return table("public", "people", map[string]any{"columns": map[string]any{"columns": []any{column}}})
	}
	for name, tc := range map[string]struct {
		body   map[string]any
		change func(*storepb.DatabaseConfig)
	}{
		"one field of a column": {
			column(map[string]any{"name": "email", "classification": "1-2"}),
			func(c *storepb.DatabaseConfig) { c.Schemas[0].Tables[0].Columns[0].Classification = "1-2" },
		},
		"a field sent empty is removed": {
			column(map[string]any{"name": "email", "semantic_type": ""}),
			func(c *storepb.DatabaseConfig) { c.Schemas[0].Tables[0].Columns[0].SemanticType = "" },
		},
		"a column not classified before": {
			column(map[string]any{"name": "name", "semanticType": masker.PersonNameSemanticTypeID}),
			func(c *storepb.DatabaseConfig) {
				c.Schemas[0].Tables[0].Columns = append(c.Schemas[0].Tables[0].Columns, &storepb.ColumnCatalog{Name: "name", SemanticType: masker.PersonNameSemanticTypeID})
			},
		},
		"one property of a document column": {
			column(map[string]any{"name": "profile", "objectSchema": map[string]any{"structKind": map[string]any{"properties": map[string]any{
				"city": map[string]any{"semanticType": ""},
			}}}}),
			func(c *storepb.DatabaseConfig) {
				c.Schemas[0].Tables[0].Columns[2].ObjectSchema.GetStructKind().Properties["city"].SemanticType = ""
			},
		},
		"a new property of a document table": {
			table("audit", "events", map[string]any{"object_schema": map[string]any{"struct_kind": map[string]any{"properties": map[string]any{
				"actor": map[string]any{"type": "STRING", "semantic_type": masker.EmailSemanticTypeID},
			}}}}),
			func(c *storepb.DatabaseConfig) {
				c.Schemas[1].Tables[0].ObjectSchema.GetStructKind().Properties["actor"] = &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID}
			},
		},
		"a table and a schema not classified before": {
			table("sales", "leads", map[string]any{"columns": map[string]any{"columns": []any{map[string]any{"name": "email", "semanticType": masker.EmailSemanticTypeID}}}}),
			func(c *storepb.DatabaseConfig) {
				c.Schemas = append(c.Schemas, &storepb.SchemaCatalog{Name: "sales", Tables: []*storepb.TableCatalog{{Name: "leads", Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: masker.EmailSemanticTypeID}}}}})
			},
		},
	} {
		require.NoError(t, w.stores.UpdateDBSchema(ctx, "prod", "app", &store.UpdateDBSchemaMessage{Config: stored()}))
		res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "DatabaseCatalogService/UpdateDatabaseCatalog", tc.body)
		require.False(t, res.IsError, "%s: %s", name, resultText(t, res))
		want := stored()
		tc.change(want)
		schema, err := w.stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{Workspace: "ws-test", InstanceID: "prod", DatabaseName: "app"})
		require.NoError(t, err)
		require.Empty(t, cmp.Diff(want, schema.GetConfig(), protocmp.Transform()), name)
	}

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "DatabaseCatalogService/UpdateDatabaseCatalog", table("public", "people", map[string]any{"objectSchema": map[string]any{"type": "OBJECT"}}))
	require.True(t, res.IsError)
	require.Contains(t, resultToolError(t, res).Message, `table "public.people" lists columns`)
	require.Zero(t, user.asked.Load())
}

// One confirmation covers a database however many tables it has. Only a value
// set where there was none may be counted instead of listed.
func TestAdministerWorkspaceClassifiesManyTablesInOneForm(t *testing.T) {
	const update = "DatabaseCatalogService/UpdateDatabaseCatalog"
	ctx := context.Background()
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'ws-test', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, project, name) VALUES ('prod', 'hr', 'app');
		INSERT INTO setting (workspace, name, value) VALUES
			('ws-test', 'SEMANTIC_TYPES', '{"types": [{"id": "11111111-1111-4111-8111-111111111111", "title": "Contact"}, {"id": "twin-1", "title": "Twin"}, {"id": "twin-2", "title": "Twin"}]}');`)
	_, err := w.stores.UpsertDBSchema(ctx, "prod", "app", &metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}}, nil, time.Now())
	require.NoError(t, err)
	// body gives the same columns to the first tables of the database.
	body := func(tables int, columns ...any) map[string]any {
		var list []any
		for i := range tables {
			list = append(list, map[string]any{"name": fmt.Sprintf("t%03d", i), "columns": map[string]any{"columns": columns}})
		}
		return map[string]any{"catalog": map[string]any{"name": "instances/prod/databases/app/catalog", "schemas": []any{map[string]any{"name": "public", "tables": list}}}}
	}
	const question = `Classify columns in "instances/prod/databases/app", as alice@example.com?`
	contact := map[string]any{"name": "phone", "semanticType": "11111111-1111-4111-8111-111111111111"}
	email := map[string]any{"name": "email", "semanticType": masker.EmailSemanticTypeID, "classification": "1-2"}

	message, rows, _ := w.form(t, update, body(1, contact))
	require.Equal(t, question+"\n"+`Semantic type "Contact" on public.t000.phone`, message)
	require.Empty(t, rows)

	message, _, _ = w.form(t, update, body(1, map[string]any{"name": "a", "semanticType": "twin-1"}))
	require.Contains(t, message, `Semantic type "Twin" (ID twin-1) on public.t000.a`, "two types share the title")

	message, rows, _ = w.form(t, update, body(200, email, contact))
	require.Equal(t, question+"\n"+
		`Semantic type "Email" on 200 columns.`+"\n"+`Classification "1-2" on 200 columns.`+"\n"+`Semantic type "Contact" on 200 columns.`, message)
	lines := strings.Split(rows, "\n")
	require.LessOrEqual(t, len(lines), descriptionLines)
	listed := strings.ReplaceAll(strings.ReplaceAll(rows, "\n"+continuedLine, " "), "  ", " ")
	for _, change := range []string{`Semantic type "Email" on 200 columns: public.t000.email, `, `Semantic type "Contact" on 200 columns: public.t000.phone, `, `Classification "1-2" on 200 columns: public.t000.email, `} {
		require.Contains(t, listed, change)
	}
	require.Regexp(t, `, and \d+ more`, listed)
	for _, line := range lines {
		require.Regexp(t, `(^|[ :,])(public\.t\d+\.(email|phone),?|more|columns:)$`, line, "a row ends with a whole name")
	}

	res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, update, body(200, email, contact))
	require.False(t, res.IsError, resultText(t, res))
	require.NotContains(t, resultText(t, res), "t150", "the catalog can hold thousands of columns")
	schema, err := w.stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{Workspace: "ws-test", InstanceID: "prod", DatabaseName: "app"})
	require.NoError(t, err)
	require.Len(t, schema.GetConfig().GetSchemas()[0].GetTables(), 200)

	// Removed and replaced values are all named, or the form is refused.
	message, rows, _ = w.form(t, update, body(9, map[string]any{"name": "email", "semanticType": ""}))
	require.Equal(t, strings.Join([]string{question, `Semantic type "Email" removed from 9 columns.`, "The rest is listed under the choice."}, "\n"), message)
	for i := range 9 {
		require.Contains(t, rows, fmt.Sprintf("public.t%03d.email", i))
	}
	columns := []any{}
	for i := range 8 {
		columns = append(columns, map[string]any{"name": fmt.Sprintf("a%02d", i), "classification": fmt.Sprintf("3-%d", i)})
	}
	message, rows, _ = w.form(t, update, body(1, append(columns, map[string]any{"name": "email", "semanticType": ""})...))
	require.Contains(t, message, `Semantic type "Email" removed from public.t000.email`, "a removal stays where every client shows it")
	require.Contains(t, rows, "public.t000.a00")
	message, _, _ = w.form(t, update, body(1, map[string]any{"name": "email", "classification": "1-1"}))
	require.Equal(t, question+"\n"+`Classification "1-1" replaces "1-2" on public.t000.email`, message)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res = w.administer(t, user, update, body(200, map[string]any{"name": "email", "semanticType": ""}))
	require.Equal(t, "CHANGE_TOO_LONG", resultToolError(t, res).Code)
	require.Zero(t, user.asked.Load())
}

// The user is asked only about what the server could do. The handler refuses the
// rest anyway, and the agent can correct it before the user sees a form.
func TestAdministerWorkspaceRefusesWhatCannotWorkBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'SYSTEM', jsonb_build_object('license', '`+devEnterpriseLicense+`')) ON CONFLICT (workspace, name) DO UPDATE SET value = setting.value || EXCLUDED.value;
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}'), ('pg2', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}');
		INSERT INTO db (instance, name, project) VALUES ('pg', 'a', 'hr');
		INSERT INTO db_schema (instance, db_name, metadata, config) VALUES ('pg', 'a', '{"name": "a", "schemas": [{"name": "public"}]}', '{}');
		INSERT INTO user_group (id, workspace, email, name, description, payload) VALUES ('g1', 'ws-test', 'dba@example.com', 'DBA', '', '{}');
		INSERT INTO instance (resource_id, workspace, environment, metadata, deleted) VALUES ('gone', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}', true);
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES ('old', 'ws-test', 'Old', true);
		INSERT INTO instance (resource_id, workspace, project, environment, metadata) VALUES ('hr-taken', 'ws-test', 'hr', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}');
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('busy', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}');
		INSERT INTO plan (id, project, creator, name, description) VALUES (1, 'hr', 'alice@example.com', 'P', '');
		INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES (1, 'hr', 1, 'busy', 'a', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (1, 'hr', 1, 0, 'PENDING');
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'APP_IM', '{}'), ('ws-test', 'EMAIL', '{"from": "bb@example.com", "type": "SMTP", "smtp": {"host": "smtp.example.com", "port": 587, "username": "u", "password": "p"}}');
		INSERT INTO db_group (project, resource_id, name, expression) VALUES ('hr', 'all', 'All', '{"expression": "true"}');
		INSERT INTO review_config (id, workspace, name, payload) VALUES ('main', 'ws-test', 'Main', '{}');
		INSERT INTO project_webhook (resource_id, project, payload) VALUES ('w1', 'hr', '{"type": "SLACK", "title": "S", "url": "https://hooks.slack.com/x", "activities": ["ISSUE_CREATED"]}');`)
	oidc := map[string]any{"name": "idps/new", "title": "Okta", "type": "OIDC", "config": map[string]any{"oidcConfig": map[string]any{"issuer": "https://okta.example.com", "clientId": "c", "clientSecret": "s", "fieldMapping": map[string]any{"identifier": "email"}}}}
	export := func(url string) map[string]any {
		return map[string]any{"project": map[string]any{"name": "projects/hr", "exportSetting": map[string]any{"sharepoint": map[string]any{"url": url}}}, "updateMask": "export_setting"}
	}
	server := func(environment string) map[string]any {
		return map[string]any{"title": "X", "engine": "POSTGRES", "environment": environment, "dataSources": []any{map[string]any{"id": "admin", "type": "ADMIN", "host": "db.example.com"}}}
	}
	account := map[string]any{"title": "CI"}
	otherMail := map[string]any{"from": "bb@example.com", "type": "SMTP", "smtp": map[string]any{"host": "smtp.new.example.com", "port": 587, "username": "u"}}
	provider := map[string]any{"title": "Okta", "type": "OIDC"}
	role := map[string]any{"title": "Auditor", "permissions": []any{"bb.projects.get"}}
	grant := func(role, member string) map[string]any {
		return map[string]any{"bindings": []any{map[string]any{"role": role, "members": []any{member}}}}
	}
	database := func(environment string) map[string]any {
		return map[string]any{"name": "instances/pg/databases/a", "environment": environment}
	}
	for name, tc := range map[string]struct {
		operation string
		body      map[string]any
		says      string
	}{
		"an instance with no ID":              {"InstanceService/CreateInstance", map[string]any{"instance": server("environments/prod")}, "instance_id"},
		"an instance under a workspace":       {"InstanceService/CreateInstance", map[string]any{"parent": "workspaces/ws-test", "instanceId": "new", "instance": server("environments/prod")}, "invalid instance parent"},
		"an instance ID that is taken":        {"InstanceService/CreateInstance", map[string]any{"instanceId": "pg", "instance": server("environments/prod")}, "exists already"},
		"an instance in no environment":       {"InstanceService/CreateInstance", map[string]any{"instanceId": "new", "instance": server("environments/none")}, `environment "none" not found`},
		"instances imported to a workspace":   {"InstanceService/ImportInstances", map[string]any{"parent": "workspaces/ws-test"}, "invalid instance parent"},
		"an import whose second ID is taken":  {"InstanceService/ImportInstances", neonImport("environments/prod", "new", "pg"), "imports[1]: This instance ID already exists"},
		"an import to no environment":         {"InstanceService/ImportInstances", neonImport("environments/none", "new"), `environment "none" not found`},
		"a data source that is not there":     {"InstanceService/RemoveDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"id": "none"}}, "not found"},
		"an instance that is active":          {"InstanceService/UndeleteInstance", map[string]any{"name": "instances/pg"}, "already active"},
		"a project that is active":            {"ProjectService/UndeleteProject", map[string]any{"name": "projects/hr"}, "already active"},
		"a webhook that is not there":         {"ProjectService/RemoveWebhook", map[string]any{"webhook": map[string]any{"name": "projects/hr/webhooks/none"}}, "not found"},
		"a database in no environment":        {"DatabaseService/UpdateDatabase", map[string]any{"database": database("environments/none"), "updateMask": "environment"}, `environment "none" not found`},
		"a role with no ID":                   {"RoleService/CreateRole", map[string]any{"role": role}, "role_id"},
		"a role that is not there":            {"RoleService/DeleteRole", map[string]any{"name": "roles/none"}, "not found"},
		"a group with no email":               {"GroupService/CreateGroup", map[string]any{"group": map[string]any{"title": "DBA"}}, "group_email"},
		"a group email that is taken":         {"GroupService/CreateGroup", map[string]any{"groupEmail": "dba@example.com", "group": map[string]any{"title": "DBA"}}, "exists already"},
		"a group that is not there":           {"GroupService/DeleteGroup", map[string]any{"name": "groups/none@example.com"}, "not found"},
		"a user who is not there":             {"UserService/DeleteUser", map[string]any{"name": "users/none@example.com"}, "not found"},
		"a user who is active":                {"UserService/UndeleteUser", map[string]any{"name": "users/bob@example.com"}, "already active"},
		"a service account with no ID":        {"ServiceAccountService/CreateServiceAccount", map[string]any{"parent": "workspaces/ws-test", "serviceAccount": account}, "service_account_id"},
		"a service account with no parent":    {"ServiceAccountService/CreateServiceAccount", map[string]any{"serviceAccountId": "ci", "serviceAccount": account}, "invalid parent"},
		"a service account not there":         {"ServiceAccountService/DeleteServiceAccount", map[string]any{"name": "serviceAccounts/none@service.bytebase.com"}, "not found"},
		"a workload identity with no ID":      {"WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"parent": "projects/hr", "workloadIdentity": account}, "workload_identity_id"},
		"a workload identity with no parent":  {"WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"workloadIdentityId": "ci", "workloadIdentity": account}, "invalid parent"},
		"a workload identity not there":       {"WorkloadIdentityService/UndeleteWorkloadIdentity", map[string]any{"name": "workloadIdentities/none@workload.bytebase.com"}, "not found"},
		"a sign-in provider with no ID":       {"IdentityProviderService/CreateIdentityProvider", map[string]any{"identityProvider": provider}, "identity_provider_id"},
		"a sign-in provider not there":        {"IdentityProviderService/DeleteIdentityProvider", map[string]any{"name": "idps/none"}, "not found"},
		"a database group with no ID":         {"DatabaseGroupService/CreateDatabaseGroup", map[string]any{"parent": "projects/hr", "databaseGroup": map[string]any{"title": "All", "databaseExpr": map[string]any{"expression": "true"}}}, "database_group_id"},
		"a database group not there":          {"DatabaseGroupService/DeleteDatabaseGroup", map[string]any{"name": "projects/hr/databaseGroups/none"}, "not found"},
		"a review config with no name":        {"ReviewConfigService/CreateReviewConfig", map[string]any{"reviewConfig": map[string]any{"title": "R", "enabled": true}}, "review_config.name"},
		"a review config not there":           {"ReviewConfigService/DeleteReviewConfig", map[string]any{"name": "reviewConfigs/none"}, "not found"},
		"a policy that is not there":          {"OrgPolicyService/DeletePolicy", map[string]any{"name": "workspaces/ws-test/policies/masking_rule"}, "not found"},
		"a tag policy with no tags in it":     {"OrgPolicyService/UpdatePolicy", map[string]any{"policy": map[string]any{"name": "projects/hr/policies/tag", "type": "TAG"}, "allowMissing": true}, "must set"},
		"a rollout policy with other content": {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "environments/prod", "policy": map[string]any{"type": "ROLLOUT_POLICY", "tagPolicy": map[string]any{}}}, "must set"},
		"exemptions that are not sent":        {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "policy": map[string]any{"type": "MASKING_EXEMPTION"}}, "invalid policy"},
		"masking rules that are not sent":     {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "workspaces/ws-test", "policy": map[string]any{"type": "MASKING_RULE"}}, "invalid policy"},
		"a policy that is not sent":           {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr"}, "policy"},
		"a role no one can hold":              {"ProjectService/SetIamPolicy", map[string]any{"resource": "projects/hr", "policy": grant("roles/none", "user:bob@example.com")}, "roles/none"},
		"an instance ID in capitals":          {"InstanceService/CreateInstance", map[string]any{"instanceId": "New_One", "instance": server("environments/prod")}, "New_One"},
		"a role ID in capitals":               {"RoleService/CreateRole", map[string]any{"roleId": "queryAuditor", "role": role}, "queryAuditor"},
		"an update that creates such a role":  {"RoleService/UpdateRole", map[string]any{"role": map[string]any{"name": "roles/queryAuditor", "title": "Auditor", "permissions": []any{"bb.projects.get"}}, "updateMask": "title,permissions", "allowMissing": true}, "queryAuditor"},
		"a group email that is not one":       {"GroupService/CreateGroup", map[string]any{"groupEmail": "dba", "group": map[string]any{"title": "DBA"}}, "invalid email"},
		"a service account ID with a space":   {"ServiceAccountService/CreateServiceAccount", map[string]any{"parent": "workspaces/ws-test", "serviceAccountId": "ci bot", "serviceAccount": account}, "invalid service account email"},
		"a workload identity ID with a slash": {"WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"parent": "projects/hr", "workloadIdentityId": "ci/bot", "workloadIdentity": account}, "must not contain"},
		"a sign-in provider ID in capitals":   {"IdentityProviderService/CreateIdentityProvider", map[string]any{"identityProviderId": "Okta", "identityProvider": provider}, "Okta"},
		"a database group ID in capitals":     {"DatabaseGroupService/CreateDatabaseGroup", map[string]any{"parent": "projects/hr", "databaseGroupId": "All", "databaseGroup": map[string]any{"title": "All", "databaseExpr": map[string]any{"expression": "true"}}}, "All"},
		"a semantic type that is not there":   {"DatabaseCatalogService/UpdateDatabaseCatalog", map[string]any{"catalog": map[string]any{"name": "instances/pg/databases/a/catalog", "schemas": []any{map[string]any{"name": "public", "tables": []any{map[string]any{"name": "t", "columns": map[string]any{"columns": []any{map[string]any{"name": "c", "semanticType": "none"}}}}}}}}}, "none"},
		"a workspace with no admin":           {"WorkspaceService/SetIamPolicy", map[string]any{"resource": "workspaces/ws-test", "policy": map[string]any{"bindings": []any{map[string]any{"role": "roles/workspaceMember", "members": []any{"user:bob@example.com"}}}}}, "at least one admin"},
		"a test message to another site":      {"ProjectService/TestWebhook", map[string]any{"project": "projects/hr", "webhook": map[string]any{"type": "SLACK", "title": "S", "url": "https://hooks.example.com/x", "notificationTypes": []any{"ISSUE_CREATED"}}}, "invalid webhook URL"},
		"an import with no instances":         {"InstanceService/ImportInstances", map[string]any{"parent": "projects/hr", "neonCredential": map[string]any{"apiKey": "k"}}, "must contain between"},
		"a review config ID in capitals":      {"ReviewConfigService/CreateReviewConfig", map[string]any{"reviewConfig": map[string]any{"name": "reviewConfigs/Main", "title": "R", "enabled": true, "rules": []any{map[string]any{"type": "TABLE_REQUIRE_PK", "level": "ERROR", "engine": "POSTGRES"}}}}, "Main"},
		"a data source to change not there":   {"InstanceService/UpdateDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"id": "none", "host": "db.example.com"}, "updateMask": "host"}, "none"},
		"a data source with no ID":            {"InstanceService/AddDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"type": "READ_ONLY", "host": "db.example.com"}}, "id is required"},
		"a data source ID that is taken":      {"InstanceService/AddDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"id": "admin", "type": "READ_ONLY", "host": "db.example.com"}}, "already exists"},
		"an instance to change, archived":     {"InstanceService/UpdateInstance", map[string]any{"instance": map[string]any{"name": "instances/gone", "activation": true}, "updateMask": "activation"}, "has been deleted"},
		"a batch whose second change is wrong": {"InstanceService/BatchUpdateInstances", map[string]any{"requests": []any{
			map[string]any{"instance": map[string]any{"name": "instances/pg", "activation": true}, "updateMask": "activation"},
			map[string]any{"instance": map[string]any{"name": "instances/pg2", "environment": "environments/none"}, "updateMask": "environment"},
		}}, "none"},
		"a batch with an archived instance":    {"InstanceService/BatchUpdateInstances", map[string]any{"requests": []any{map[string]any{"instance": map[string]any{"name": "instances/pg", "activation": true}, "updateMask": "activation"}, map[string]any{"instance": map[string]any{"name": "instances/gone", "activation": true}, "updateMask": "activation"}}}, "has been deleted"},
		"an instance deleted unarchived":       {"InstanceService/DeleteInstance", map[string]any{"name": "instances/pg", "purge": true}, "must be archived"},
		"an instance archived twice":           {"InstanceService/DeleteInstance", map[string]any{"name": "instances/gone"}, "already archived"},
		"an instance whose databases are used": {"InstanceService/DeleteInstance", map[string]any{"name": "instances/pg"}, "should be transferred"},
		"an instance to archive not there":     {"InstanceService/DeleteInstance", map[string]any{"name": "instances/none"}, "not found"},
		"a project ID in capitals":             {"ProjectService/CreateProject", map[string]any{"projectId": "HR", "project": map[string]any{"title": "HR"}}, "invalid project ID"},
		"a project ID that is reserved":        {"ProjectService/CreateProject", map[string]any{"projectId": "default", "project": map[string]any{"title": "HR"}}, "reserved"},
		"a project ID that is taken":           {"ProjectService/CreateProject", map[string]any{"projectId": "hr", "project": map[string]any{"title": "HR"}}, "exists already"},
		"a project deleted unarchived":         {"ProjectService/DeleteProject", map[string]any{"name": "projects/hr", "purge": true}, "must be archived"},
		"a project archived twice":             {"ProjectService/DeleteProject", map[string]any{"name": "projects/old"}, "already archived"},
		"projects deleted unarchived":          {"ProjectService/BatchDeleteProjects", map[string]any{"names": []any{"projects/old", "projects/hr"}, "purge": true}, "must be archived"},
		"projects archived twice":              {"ProjectService/BatchDeleteProjects", map[string]any{"names": []any{"projects/hr", "projects/old"}}, "already archived"},
		"the default project":                  {"ProjectService/BatchDeleteProjects", map[string]any{"names": []any{"projects/default-ws-test"}}, "default project"},
		"review rules that are not sent":       {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "policy": map[string]any{"type": "REVIEW_RULE"}}, "invalid policy"},
		"AI review rules that are not sent":    {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "policy": map[string]any{"type": "REVIEW_AI"}}, "invalid policy"},
		"masking rules on a project":           {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "policy": map[string]any{"type": "MASKING_RULE", "maskingRulePolicy": map[string]any{}}}, "is not allowed"},
		"a password limit that is too short":   {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/WORKSPACE_PROFILE", "value": map[string]any{"workspaceProfile": map[string]any{"passwordRestriction": map[string]any{"minLength": 4}}}}, "updateMask": "value.workspace_profile.password_restriction"}, "at least 8"},
		"an instance that is running a change": {"InstanceService/DeleteInstance", map[string]any{"name": "instances/busy"}, "active task run"},
		"a project's instance ID that is taken": {"InstanceService/CreateInstance", map[string]any{"parent": "projects/hr", "instanceId": "hr-taken", "instance": map[string]any{
			"title": "X", "engine": "POSTGRES", "environment": "environments/prod", "activation": true,
			"dataSources": []any{map[string]any{"type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb", "password": "p"}},
		}}, "exists already"},
		"a repository's identity ID with a slash": {"WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"parent": "projects/hr", "workloadIdentityId": "ci/bot", "workloadIdentity": map[string]any{
			"title": "CI", "workloadIdentityConfig": map[string]any{"providerType": "GITHUB", "subjectPattern": "repo:example/app:*"},
		}}, "must not contain"},
		"a group with no update mask":                    {"GroupService/UpdateGroup", map[string]any{"group": map[string]any{"name": "groups/dba@example.com", "title": "X"}}, "update_mask"},
		"a database group with no update mask":           {"DatabaseGroupService/UpdateDatabaseGroup", map[string]any{"databaseGroup": map[string]any{"name": "projects/hr/databaseGroups/all", "title": "X"}}, "update_mask"},
		"a review config with no update mask":            {"ReviewConfigService/UpdateReviewConfig", map[string]any{"reviewConfig": map[string]any{"name": "reviewConfigs/main", "title": "X"}}, "update_mask"},
		"a webhook with no update mask":                  {"ProjectService/UpdateWebhook", map[string]any{"webhook": map[string]any{"name": "projects/hr/webhooks/w1", "title": "X"}}, "update_mask"},
		"a chat app of no known kind":                    {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/APP_IM", "value": map[string]any{"appIm": map[string]any{}}}, "updateMask": "value.app_im.irc"}, "invalid update mask"},
		"an export folder with no SharePoint":            {"ProjectService/UpdateProject", export("https://example.sharepoint.com/sites/hr/Shared%20Documents/Exports"), "SharePoint is not configured"},
		"an export folder that is not one":               {"ProjectService/UpdateProject", export("not a url"), "SharePoint"},
		"a test email with no server":                    {"SettingService/TestEmailSetting", map[string]any{"parent": "workspaces/ws-test", "to": "alice@example.com", "emailSetting": map[string]any{"from": "bb@example.com", "type": "SMTP"}}, "smtp config is nil"},
		"a test of another mail server with no password": {"SettingService/TestEmailSetting", map[string]any{"parent": "workspaces/ws-test", "to": "alice@example.com", "emailSetting": otherMail}, "SMTP password is required"},
		"another mail server with no password":           {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/EMAIL", "value": map[string]any{"email": otherMail}}, "updateMask": "value.email.smtp"}, "SMTP password is required"},
		"a sign-in test with no settings":                {"IdentityProviderService/TestIdentityProvider", map[string]any{"identityProvider": map[string]any{"name": "idps/new", "title": "Okta", "type": "OIDC"}}, "config.oidc_config is required"},
		"a sign-in test with no user mapping": {"IdentityProviderService/TestIdentityProvider", map[string]any{"identityProvider": map[string]any{"name": "idps/new", "title": "LDAP", "type": "LDAP", "config": map[string]any{"ldapConfig": map[string]any{
			"host": "ldap.example.com", "port": 389, "bindDn": "cn=b", "bindPassword": "p", "baseDn": "dc=example", "userFilter": "(uid=%s)",
		}}}}, "field_mapping.identifier"},
		"a sign-in test with no sign-in": {"IdentityProviderService/TestIdentityProvider", map[string]any{"identityProvider": oidc}, "missing OIDC context"},
		"a member of no known kind":      {"ProjectService/SetIamPolicy", map[string]any{"resource": "projects/hr", "policy": grant("roles/projectOwner", "bob@example.com")}, "bob@example.com"},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", name, resultText(t, res))
		require.True(t, res.IsError, name)
		require.Contains(t, resultToolError(t, res).Message, tc.says, name)
		require.Regexp(t, "nothing changed|no (instance|workload identity) was", resultToolError(t, res).Message, name)
	}
}

// These methods check the permission themselves, after the point where the user
// is asked.
func TestAdministerWorkspaceRefusesSomeoneWithoutThePermissionBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO user_group (id, workspace, email, name, description, payload) VALUES
			('g1', 'ws-test', 'dba@example.com', 'DBA', '', '{"members": [{"member": "users/carol@example.com", "role": "OWNER"}]}'),
			('g2', 'ws-test', 'own@example.com', 'Own', '', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}');
		UPDATE principal SET deleted = true WHERE email = 'carol@example.com';
		INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES ('ws-test', 'PROJECT', 'projects/hr', 'QUERY_DATA', '{}', true);`)
	w.exec(t, `
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'SYSTEM', jsonb_build_object('license', '`+devEnterpriseLicense+`')) ON CONFLICT (workspace, name) DO UPDATE SET value = setting.value || EXCLUDED.value;
		INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('ws-test', 'reader', 'Reader', '', '{"permissions": ["bb.projects.get", "bb.settings.get", "bb.settings.getEnvironment", "bb.settings.getWorkspaceProfile", "bb.policies.get"]}');
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'AI', '{"enabled": true, "provider": "OPEN_AI", "endpoint": "https://ai.example.com/v1", "apiKey": "k", "model": "m"}');
		UPDATE policy SET payload = replace(payload::text, 'roles/workspaceMember', 'roles/reader')::jsonb WHERE resource_type = 'WORKSPACE' AND type = 'IAM';`)
	w.token = mintMCPToken(t, "bob@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	policy := map[string]any{"name": "projects/hr/policies/masking_exemption", "type": "MASKING_EXEMPTION", "maskingExemptionPolicy": map[string]any{"exemptions": []any{}}}
	query := map[string]any{"name": "projects/hr/policies/data_query", "type": "DATA_QUERY", "queryDataPolicy": map[string]any{"disableCopyData": true}}
	for name, tc := range map[string]struct {
		operation  string
		body       map[string]any
		permission string
	}{
		"changing a group":                  {"GroupService/UpdateGroup", map[string]any{"group": map[string]any{"name": "groups/dba@example.com", "members": []any{map[string]any{"member": "users/bob@example.com", "role": "OWNER"}}}, "updateMask": "members"}, "bb.groups.update"},
		"an update that creates a group":    {"GroupService/UpdateGroup", map[string]any{"group": map[string]any{"name": "groups/new@example.com", "title": "New"}, "updateMask": "title", "allowMissing": true}, "bb.groups.create"},
		"deleting a group":                  {"GroupService/DeleteGroup", map[string]any{"name": "groups/dba@example.com"}, "bb.groups.delete"},
		"deactivating a user":               {"UserService/DeleteUser", map[string]any{"name": "users/alice@example.com"}, "bb.users.delete"},
		"reactivating a user":               {"UserService/UndeleteUser", map[string]any{"name": "users/carol@example.com"}, "bb.users.undelete"},
		"creating a policy":                 {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "policy": policy}, "bb.policies.createMaskingExemptionPolicy"},
		"an update that creates a policy":   {"OrgPolicyService/UpdatePolicy", map[string]any{"policy": policy, "updateMask": "maskingExemptionPolicy", "allowMissing": true}, "bb.policies.createMaskingExemptionPolicy"},
		"changing a policy":                 {"OrgPolicyService/UpdatePolicy", map[string]any{"policy": query, "updateMask": "queryDataPolicy"}, "bb.policies.update"},
		"removing a policy":                 {"OrgPolicyService/DeletePolicy", map[string]any{"name": "projects/hr/policies/data_query"}, "bb.policies.delete"},
		"changing the environments":         {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/ENVIRONMENT", "value": map[string]any{"environment": map[string]any{"environments": []any{map[string]any{"id": "prod", "title": "Prod"}}}}}, "updateMask": "value.environment"}, "bb.settings.setEnvironment"},
		"changing the workspace's settings": {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/WORKSPACE_PROFILE", "value": map[string]any{"workspaceProfile": map[string]any{"disallowSignup": true}}}, "updateMask": "value.workspace_profile.disallow_signup"}, "bb.settings.setWorkspaceProfile"},
		"moving the AI's key":               {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/AI", "value": map[string]any{"ai": map[string]any{"endpoint": "https://other.example.com"}}}, "updateMask": "value.ai.endpoint"}, "bb.settings.set"},
		"changing the semantic types":       {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/SEMANTIC_TYPES", "value": map[string]any{"semanticType": map[string]any{}}}, "updateMask": "value.semantic_type"}, "bb.settings.set"},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", name, resultText(t, res))
		require.True(t, res.IsError, name)
		require.Contains(t, resultText(t, res), tc.permission, name)
	}

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := callSetJustInTimeAccess(t, connectLegacy(t, w.endpoint, w.token, &mcp.ClientOptions{ElicitationHandler: user.handle}), true)
	require.Zero(t, user.asked.Load(), resultText(t, res))
	require.Contains(t, resultText(t, res), "bb.projects.update", "a tool with its own form")

	message, _, _ := w.form(t, "GroupService/DeleteGroup", map[string]any{"name": "groups/own@example.com"})
	require.Contains(t, message, `Delete group "own@example.com"`, "a group's owner may delete it")
}

func TestAdministerWorkspaceRefusesWhatThePlanLacksBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		UPDATE setting SET value = value - 'license' WHERE workspace = 'ws-test' AND name = 'SYSTEM';
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'DATA_CLASSIFICATION', '{}');
		INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES ('ws-test', 'PROJECT', 'projects/hr', 'QUERY_DATA', '{}', true);
		INSERT INTO idp (resource_id, workspace, name, domain, type, config) VALUES ('okta', 'ws-test', 'Okta', 'example.com', 'OIDC', '{"issuer": "https://okta.example.com", "clientId": "c", "clientSecret": "s", "fieldMapping": {"identifier": "email"}}');
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}, {"id": "ro", "type": "READ_ONLY"}]}'),
			('pg2', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}');`)
	setting := func(name, field string, value map[string]any) map[string]any {
		return map[string]any{"setting": map[string]any{"name": "settings/" + name, "value": map[string]any{field: value}}}
	}
	profile := func(path, field string, value any) map[string]any {
		body := setting("WORKSPACE_PROFILE", "workspaceProfile", map[string]any{field: value})
		body["updateMask"] = "value.workspace_profile." + path
		return body
	}
	for _, tc := range []struct {
		operation string
		body      map[string]any
	}{
		{"IdentityProviderService/UpdateIdentityProvider", map[string]any{"identityProvider": map[string]any{"name": "idps/okta", "domain": "new.example.com"}, "updateMask": "domain"}},
		{"InstanceService/AddDataSource", map[string]any{"name": "instances/pg2", "dataSource": map[string]any{"id": "ro2", "type": "READ_ONLY", "host": "db.example.com"}}},
		{"InstanceService/UpdateDataSource", map[string]any{"name": "instances/pg", "dataSource": map[string]any{"id": "ro", "host": "db.example.com"}, "updateMask": "host"}},
		{"SettingService/UpdateSetting", profile("require_mfa", "requireMfa", true)},
		{"SettingService/UpdateSetting", profile("disallow_signup", "disallowSignup", true)},
		{"SettingService/UpdateSetting", profile("inactive_session_timeout", "inactiveSessionTimeout", "3600s")},
		{"SettingService/UpdateSetting", profile("watermark", "watermark", true)},
		{"SettingService/UpdateSetting", setting("ENVIRONMENT", "environment", map[string]any{"environments": []any{map[string]any{"id": "test", "title": "Test"}, map[string]any{"id": "prod", "title": "Prod", "tags": map[string]any{"protected": "protected"}}}})},

		{"GroupService/CreateGroup", map[string]any{"groupEmail": "dba@example.com", "group": map[string]any{"title": "DBA"}}},
		{"RoleService/CreateRole", map[string]any{"roleId": "auditor", "role": map[string]any{"title": "Auditor", "permissions": []any{"bb.projects.get"}}}},
		{"DatabaseGroupService/CreateDatabaseGroup", map[string]any{"parent": "projects/hr", "databaseGroupId": "all", "databaseGroup": map[string]any{"title": "All", "databaseExpr": map[string]any{"expression": "true"}}}},
		{"IdentityProviderService/CreateIdentityProvider", map[string]any{"identityProviderId": "okta2", "identityProvider": map[string]any{"title": "Okta", "type": "OIDC", "domain": "example.com"}}},
		{"WorkspaceService/RotateDirectorySyncToken", map[string]any{"name": "workspaces/ws-test"}},
		{"OrgPolicyService/CreatePolicy", map[string]any{"parent": "workspaces/ws-test", "policy": map[string]any{"type": "DATA_QUERY", "queryDataPolicy": map[string]any{"disableCopyData": true}}}},
		{"OrgPolicyService/UpdatePolicy", map[string]any{"policy": map[string]any{"name": "workspaces/ws-test/policies/masking_rule", "type": "MASKING_RULE", "maskingRulePolicy": map[string]any{"rules": []any{
			map[string]any{"id": "r1", "condition": map[string]any{"title": "Mask", "expression": `resource.column_name == "a"`}, "algorithm": map[string]any{"fullMask": map[string]any{"substitution": "***"}}},
		}}}, "updateMask": "maskingRulePolicy", "allowMissing": true}},
		{"bytebase.v1.OrgPolicyService.UpdatePolicy", map[string]any{"policy": map[string]any{"name": "projects/hr/policies/data_query", "type": "DATA_QUERY", "enforce": false}, "updateMask": "enforce"}},
		{"SettingService/UpdateSetting", setting("DATA_CLASSIFICATION", "dataClassification", map[string]any{"configs": []any{map[string]any{"id": "c", "title": "C"}}})},
		{"bytebase.v1.SettingService.UpdateSetting", setting("WORKSPACE_APPROVAL", "workspaceApproval", map[string]any{"rules": []any{map[string]any{
			"source": "REQUEST_ACCESS", "condition": map[string]any{"expression": "true"},
			"template": map[string]any{"title": "Access", "flow": map[string]any{"roles": []any{"roles/projectOwner"}}},
		}}})},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", tc.operation, resultText(t, res))
		require.True(t, res.IsError, "%s: %s", tc.operation, resultText(t, res))
		require.Contains(t, resultText(t, res), "please upgrade", tc.operation)
	}
}

// Each tool with its own form sends its request to the server before it asks, and
// the server has to find nothing wrong with one that works.
func TestToolsWithTheirOwnFormsAskAboutWhatTheServerAccepts(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO setting (workspace, name, value) VALUES ('ws-test', 'SYSTEM', jsonb_build_object('license', '`+devEnterpriseLicense+`')) ON CONFLICT (workspace, name) DO UPDATE SET value = setting.value || EXCLUDED.value;
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "activation": true, "dataSources": [{"id": "admin", "type": "ADMIN"}]}');
		INSERT INTO db (instance, name, project) VALUES ('pg', 'a', 'hr');
		UPDATE setting SET value = '{"rules": [{"condition": {"expression": "true"}, "template": {"title": "Fallback Rule", "flow": {"roles": ["roles/projectOwner"]}}}]}' WHERE name = 'WORKSPACE_APPROVAL';`)
	administer := func(operation string, body map[string]any) *mcp.CallToolParams {
		return &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{"operationId": operation, "body": body}}
	}
	for name, tc := range map[string]struct {
		call *mcp.CallToolParams
		says string
	}{
		"an instance": {administer("InstanceService/CreateInstance", map[string]any{"parent": "projects/hr", "instanceId": "new", "instance": map[string]any{
			"title": "New", "engine": "POSTGRES", "environment": "environments/prod", "activation": true,
			"dataSources": []any{map[string]any{"type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb", "password": "p"}},
		}}), "Add instance"},
		"a workload identity": {administer("WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"parent": "projects/hr", "workloadIdentityId": "ci", "workloadIdentity": map[string]any{
			"title": "CI", "workloadIdentityConfig": map[string]any{"providerType": "GITHUB", "subjectPattern": "repo:example/app:*"},
		}}), "Create identity"},
		"approval rules":      {administer("SettingService/UpdateSetting", approvalBody(t, fallbackRule(), prodRule)), "Save rules"},
		"masking rules":       {administer("OrgPolicyService/UpdatePolicy", maskingBody(t, maskingRequest(true, algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))))), "Save rules"},
		"just-in-time access": {&mcp.CallToolParams{Name: "set_just_in_time_access", Arguments: map[string]any{"project": "projects/hr", "enabled": true}}, "Turn on"},
		"a masking exemption": {&mcp.CallToolParams{Name: "grant_masking_exemption", Arguments: map[string]any{"project": "projects/hr", "member": "user:bob@example.com", "database": "instances/pg/databases/a"}}, "Exempt"},
	} {
		user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
		res, err := connectLegacy(t, w.endpoint, w.token, &mcp.ClientOptions{ElicitationHandler: user.handle}).CallTool(context.Background(), tc.call)
		require.NoError(t, err, name)
		require.Equal(t, int32(1), user.asked.Load(), "%s: %s", name, resultText(t, res))
		_, labels := choiceLabels(t, user.lastParams(t))
		require.Equal(t, tc.says, labels[0], "%s: its own form, not the general one", name)
	}
	require.Equal(t, "0", w.one(t, `SELECT count(*) FROM instance WHERE resource_id = 'new'`))
	require.Equal(t, "0", w.one(t, `SELECT count(*) FROM policy WHERE type IN ('MASKING_RULE', 'MASKING_EXEMPTION')`))
}

// The store counts these as it saves, so the save is tried and rolled back.
func TestAdministerWorkspaceRefusesWhatIsOverTheLimitBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		UPDATE setting SET value = value - 'license' WHERE workspace = 'ws-test' AND name = 'SYSTEM';
		INSERT INTO instance (resource_id, workspace, environment, metadata) SELECT 'pg' || n, 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}' FROM generate_series(1, 10) n;
		INSERT INTO instance (resource_id, workspace, environment, metadata, deleted) VALUES ('gone', 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}', true);
		INSERT INTO principal (name, email, password_hash) SELECT 'U' || n, 'u' || n || '@example.com', '' FROM generate_series(1, 30) n;
		INSERT INTO principal (name, email, password_hash, deleted) VALUES ('Gone', 'gone@example.com', '', true);
		UPDATE policy SET payload = jsonb_set(payload, '{bindings}', payload->'bindings' || '[{"role": "roles/workspaceMember", "members": ["allUsers"]}]') WHERE resource_type = 'WORKSPACE' AND type = 'IAM';`)
	instance := func(id string) map[string]any {
		return map[string]any{"title": "X", "engine": "POSTGRES", "environment": "environments/prod", "activation": false, "dataSources": []any{map[string]any{"id": id, "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb", "password": "p"}}}
	}
	counts := `SELECT (SELECT count(*) FROM instance WHERE NOT deleted) || '/' || (SELECT count(*) FROM principal WHERE NOT deleted)`
	before := w.one(t, counts)
	for name, tc := range map[string]struct {
		operation string
		body      map[string]any
		says      string
	}{
		"one instance more":     {"InstanceService/CreateInstance", map[string]any{"instanceId": "new", "instance": instance("admin")}, "maximum instance count"},
		"one more in a project": {"InstanceService/CreateInstance", map[string]any{"parent": "projects/hr", "instanceId": "new", "instance": instance("")}, "maximum instance count"},
		"an instance imported":  {"InstanceService/ImportInstances", neonImport("environments/prod", "new"), "maximum instance count"},
		"an instance restored":  {"InstanceService/UndeleteInstance", map[string]any{"name": "instances/gone"}, "maximum instance count"},
		"a user who comes back": {"UserService/UndeleteUser", map[string]any{"name": "users/gone@example.com"}, "exceeding the limit"},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", name, resultText(t, res))
		require.True(t, res.IsError, name)
		require.Contains(t, resultText(t, res), tc.says, name)
	}
	require.Equal(t, before, w.one(t, counts))
}

// The free plan has room for one more instance, and none of its items alone is
// over that.
func TestAdministerWorkspaceCountsABatchTogetherBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		UPDATE setting SET value = value - 'license' WHERE workspace = 'ws-test' AND name = 'SYSTEM';
		INSERT INTO instance (resource_id, workspace, environment, metadata) SELECT 'pg' || n, 'ws-test', 'prod', '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}' FROM generate_series(1, 9) n;`)
	created := func(id string) map[string]any {
		return map[string]any{"instance": map[string]any{"name": "instances/" + id, "title": "X", "engine": "POSTGRES", "environment": "environments/prod", "dataSources": []any{map[string]any{"id": "admin", "type": "ADMIN", "host": "db.example.com"}}}, "updateMask": "title", "allowMissing": true}
	}
	for name, tc := range map[string]struct {
		operation string
		body      map[string]any
	}{
		"two imported":           {"InstanceService/ImportInstances", neonImport("environments/prod", "new1", "new2")},
		"two created by updates": {"InstanceService/BatchUpdateInstances", map[string]any{"requests": []any{created("new1"), created("new2")}}},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", name, resultText(t, res))
		require.True(t, res.IsError, name)
		require.Contains(t, resultText(t, res), "maximum instance count", name)
	}
	require.Equal(t, "9", w.one(t, `SELECT count(*)::text FROM instance`))
	message, _, _ := w.form(t, "InstanceService/ImportInstances", neonImport("environments/prod", "new1"))
	require.Contains(t, message, "Import instances", "one more fits")
}

// One more instance may be activated, and the limit holds after each update of a
// batch, in order.
func TestAdministerWorkspaceCountsActivationsTogetherBeforeItAsks(t *testing.T) {
	w := newAdministration(t)
	two := 2
	w.stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Instances: store.InstanceLimits{Activated: &two}}, nil
	})
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, environment, metadata) SELECT 'pg' || n, 'ws-test', 'prod', jsonb_build_object('title', 'PG ' || n, 'engine', 'POSTGRES', 'activation', n = 1, 'dataSources', '[{"id": "admin", "type": "ADMIN"}]'::jsonb) FROM generate_series(1, 3) n;`)
	batch := func(updates ...any) map[string]any { return map[string]any{"requests": updates} }
	set := func(id string, activation bool) map[string]any {
		return map[string]any{"instance": map[string]any{"name": "instances/" + id, "activation": activation}, "updateMask": "activation"}
	}
	const update = "InstanceService/BatchUpdateInstances"
	for name, tc := range map[string]struct {
		operation string
		body      map[string]any
	}{
		"two activated":                     {update, batch(set("pg2", true), set("pg3", true))},
		"two activated before one is freed": {update, batch(set("pg2", true), set("pg3", true), set("pg1", false))},
		"two imported":                      {"InstanceService/ImportInstances", neonImport("environments/prod", "new1", "new2")},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		require.Zero(t, user.asked.Load(), "%s: %s", name, resultText(t, res))
		require.True(t, res.IsError, name)
		require.Contains(t, resultText(t, res), "maximum activated instance count", name)
		require.Equal(t, "pg1", w.one(t, `SELECT string_agg(resource_id, ',') FROM instance WHERE (metadata->>'activation')::boolean`), name)
	}

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, update, batch(set("pg1", false), set("pg2", true), set("pg3", true)))
	require.False(t, res.IsError, resultText(t, res))
	res = w.administer(t, user, update, batch(set("pg2", false), set("pg1", true)))
	require.False(t, res.IsError, "an update may use what an earlier one frees: %s", resultText(t, res))
	require.Equal(t, "pg1,pg3", w.one(t, `SELECT string_agg(resource_id, ',' ORDER BY resource_id) FROM instance WHERE (metadata->>'activation')::boolean`))

	one := 1
	w.stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Instances: store.InstanceLimits{Activated: &one}}, nil
	})
	user = &asker{answer: confirmAnswer(confirmChoiceApply)}
	res = w.administer(t, user, update, batch(set("pg1", false), set("pg2", true)))
	require.Zero(t, user.asked.Load(), "a workspace over its limit frees one and has none to use: %s", resultText(t, res))
	require.Contains(t, resultText(t, res), "maximum activated instance count")
	res = w.administer(t, user, update, batch(set("pg1", false), set("pg3", false), set("pg2", true)))
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, "pg2", w.one(t, `SELECT string_agg(resource_id, ',') FROM instance WHERE (metadata->>'activation')::boolean`))
}

func neonImport(environment string, ids ...string) map[string]any {
	var imports []any
	for _, id := range ids {
		imports = append(imports, map[string]any{
			"instanceId": id, "instance": map[string]any{"title": "New", "environment": environment},
			"username": "bb", "connectionDatabase": "app",
			"neonBranch": map[string]any{"projectId": "quiet-sun-1", "branchId": "br-" + id},
		})
	}
	return map[string]any{"parent": "projects/hr", "neonCredential": map[string]any{"apiKey": "k"}, "imports": imports}
}

func TestAdministerWorkspaceMovesManyDatabasesInOneForm(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('ops', 'ws-test', 'Ops'), ('new', 'ws-test', 'New');
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project) SELECT 'pg', 'a' || n, 'hr' FROM generate_series(10, 21) n;
		INSERT INTO db (instance, name, project) VALUES ('pg', 'b1', 'ops');`)
	move := func(to string, names ...string) map[string]any {
		var requests []any
		for _, name := range names {
			requests = append(requests, map[string]any{"database": map[string]any{"name": "instances/pg/databases/" + name, "project": "projects/" + to}, "updateMask": "project"})
		}
		return map[string]any{"parent": "-", "requests": requests}
	}
	const batch = "DatabaseService/BatchUpdateDatabases"

	message, rows, _ := w.form(t, batch, move("new", "a10", "b1"))
	require.Equal(t, "Change 2 databases, as alice@example.com?\n"+
		"Project: \"projects/new\" (was \"projects/hr\") on 1 database.\n"+
		"Project: \"projects/new\" (was \"projects/ops\") on 1 database.\n"+
		"The roles and policies of projects \"hr\", \"ops\" stop applying.", message)
	require.Contains(t, rows, "instances/pg/databases/a10")
	require.Contains(t, rows, "instances/pg/databases/b1")

	var many []string
	for n := 10; n <= 21; n++ {
		many = append(many, fmt.Sprintf("a%d", n))
	}
	message, rows, _ = w.form(t, batch, move("new", many...))
	require.Contains(t, message, `Project: "projects/new" (was "projects/hr") on 12 databases.`)
	require.Contains(t, message, `The roles and policies of project "hr" stop applying.`)
	for _, name := range many {
		require.Contains(t, rows, "instances/pg/databases/"+name)
	}

	message, rows, _ = w.form(t, batch, move("new", "b1"))
	require.Contains(t, message, `Change database "instances/pg/databases/b1", as alice@example.com?`+"\n"+`Project: "projects/new" (was "projects/ops")`)
	require.Empty(t, rows)

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, batch, move("new", many...))
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, int32(1), user.asked.Load())
	require.Equal(t, "12", w.one(t, `SELECT count(*)::text FROM db WHERE project = 'new'`))
}

// The agent never sees the form, so without this it cannot say what else the
// change did.
func TestAdministerWorkspaceRepeatsWhatTheUserConfirmed(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'test', '{"engine": "POSTGRES"}')`)
	res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "SettingService/UpdateSetting", map[string]any{
		"setting":    map[string]any{"name": "settings/ENVIRONMENT", "value": map[string]any{"environment": map[string]any{"environments": []any{map[string]any{"id": "prod", "title": "Prod"}}}}},
		"updateMask": "value.environment",
	})
	require.False(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "Done: SettingService/UpdateSetting. The user confirmed: Change the environments\n")
	require.Contains(t, resultText(t, res), "\n- 1 instance loses its environment.")
}

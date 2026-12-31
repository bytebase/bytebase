package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

func TestAdministerWorkspaceRefusesARequestWithNoContents(t *testing.T) {
	w := newAdministration(t)
	named := map[string]any{"projectId": "empty"}
	for name, tc := range map[string]struct {
		operation string
		body      map[string]any
	}{
		"no project":   {"ProjectService/CreateProject", named},
		"null project": {"ProjectService/CreateProject", map[string]any{"projectId": "empty", "project": nil}},
		"no webhook":   {"ProjectService/AddWebhook", map[string]any{"project": "projects/hr"}},
		"no policy":    {"OrgPolicyService/CreatePolicy", map[string]any{"parent": "projects/hr", "type": "DATA_QUERY"}},
		"no group":     {"GroupService/CreateGroup", map[string]any{"groupEmail": "new@example.com"}},
		"no role":      {"RoleService/CreateRole", map[string]any{"roleId": "new"}},
		"no provider":  {"IdentityProviderService/CreateIdentityProvider", map[string]any{"identityProviderId": "new"}},
		"no config":    {"ReviewConfigService/CreateReviewConfig", map[string]any{}},
		"no instance":  {"InstanceService/CreateInstance", map[string]any{"instanceId": "new"}},
		"no source":    {"InstanceService/AddDataSource", map[string]any{"name": "instances/pg"}},
		"no databases": {"DatabaseGroupService/CreateDatabaseGroup", map[string]any{"parent": "projects/hr", "databaseGroupId": "new"}},
		"no account":   {"ServiceAccountService/CreateServiceAccount", map[string]any{"parent": "workspaces/ws-test", "serviceAccountId": "new"}},
		"no identity":  {"WorkloadIdentityService/CreateWorkloadIdentity", map[string]any{"parent": "workspaces/ws-test", "workloadIdentityId": "new"}},
		"no catalog":   {"DatabaseCatalogService/UpdateDatabaseCatalog", map[string]any{}},
		"no members":   {"WorkspaceService/SetIamPolicy", map[string]any{"resource": "workspaces/ws-test"}},
		"no setting":   {"SettingService/UpdateSetting", map[string]any{}},
		"no value":     {"SettingService/UpdateSetting", map[string]any{"setting": map[string]any{"name": "settings/ENVIRONMENT"}}},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, tc.operation, tc.body)
		assert.True(t, res.IsError, "%s: %s", name, resultText(t, res))
		assert.Zero(t, user.asked.Load(), name)
		assert.NotContains(t, resultText(t, res), "HTTP 500", name)
	}
	require.Equal(t, "0", w.one(t, `SELECT count(*)::text FROM project WHERE resource_id = 'empty'`))
}

func TestAdministerWorkspaceListsTheDatabasesOfASavedInstance(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES"}')`)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "InstanceService/ListInstanceDatabase", map[string]any{"name": "instances/pg"})
	require.Zero(t, user.asked.Load())
	require.Contains(t, resultText(t, res), "admin data source not found", "the request reaches the connection")
}

func TestAdministerWorkspaceNeverRunsAnAnsweredRequestUnasked(t *testing.T) {
	const theirs = `INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "title": "Theirs"}')`
	upsert := map[string]any{
		"instance": map[string]any{"name": "instances/pg", "title": "Mine", "engine": "POSTGRES", "dataSources": []any{
			map[string]any{"id": "admin", "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb"},
		}}, "updateMask": "title", "allowMissing": true,
	}
	w := newAdministration(t)
	user := &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() { w.exec(t, theirs) }}
	res := w.administer(t, user, "InstanceService/UpdateInstance", upsert)
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	require.True(t, res.IsError, resultText(t, res))
	require.Equal(t, "STALE_CONFIRMATION", resultToolError(t, res).Code)
	require.Equal(t, "Theirs", w.one(t, `SELECT metadata->>'title' FROM instance WHERE resource_id = 'pg'`), "the user confirmed a create, not a new title")
}

func TestAdministerWorkspaceCreatesNothingUnaskedForAnUpdate(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES", "title": "Theirs"}')`)
	w.beforeSave = func() { w.exec(t, `DELETE FROM instance WHERE resource_id = 'pg'`) }
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "InstanceService/UpdateInstance", map[string]any{
		"instance": map[string]any{"name": "instances/pg", "title": "Mine", "engine": "POSTGRES", "dataSources": []any{
			map[string]any{"id": "admin", "type": "ADMIN", "host": "db.example.com", "port": "5432", "username": "bb"},
		}}, "updateMask": "title", "allowMissing": true,
	})
	require.Zero(t, user.asked.Load(), "a title alone does not ask")
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "send the request again to ask them")
	require.Equal(t, "0", w.one(t, `SELECT count(*)::text FROM instance WHERE resource_id = 'pg'`))
}

// answeredLater sends a request as an MCP client that answers its own form does,
// with a request state signed at askedAt.
func answeredLater(t *testing.T, w *administration, change *administrationChange, body map[string]any, answer *mcp.ElicitResult, askedAt time.Time) *mcp.CallToolResult {
	t.Helper()
	s, err := newServerWithStore(newTestServerStore(), w.profile, revalidationSecret, nil)
	require.NoError(t, err)
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	params := &mcp.CallToolParams{
		Name:           "administer_workspace",
		Arguments:      map[string]any{"operationId": strings.TrimPrefix(change.procedure, "/bytebase.v1."), "body": body},
		InputResponses: mcp.InputResponseMap{confirmDecisionRequestID: answer},
		RequestState:   s.signConfirmationState(alice, change, []byte("as shown"), askedAt),
	}
	options := &mcp.ClientOptions{ElicitationHandler: (&asker{answer: answer}).handle}
	res, err := connectLegacy(t, w.endpoint, w.token, options).CallTool(context.Background(), params)
	require.NoError(t, err)
	return res
}

func TestAdministerWorkspaceSaysAnAnswerExpiredBeforeItSendsAgain(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `UPDATE project SET deleted = true WHERE resource_id = 'hr'`)
	change := &administrationChange{procedure: v1connect.ProjectServiceDeleteProjectProcedure}
	res := answeredLater(t, w, change, map[string]any{"name": "projects/hr"}, confirmAnswer(confirmChoiceApply), time.Now().Add(-confirmationLifetime-time.Minute))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "the user was asked more than 10 minutes ago")
}

func TestAdministerWorkspaceKeepsTheAnswerWhenTheOtherFormWouldAskNow(t *testing.T) {
	rules := func(values ...string) string {
		stored := make([]map[string]any, len(values))
		for i, condition := range values {
			stored[i] = map[string]any{"source": "CHANGE_DATABASE", "condition": map[string]any{"expression": condition}, "template": map[string]any{
				"title": condition, "flow": map[string]any{"roles": []any{"roles/projectOwner"}},
			}}
		}
		encoded, err := json.Marshal(map[string]any{"rules": stored})
		require.NoError(t, err)
		return string(encoded)
	}
	const prod, all = `resource.environment_id == "prod"`, "true"
	// A stored rule with a description is one the approval rules' own form cannot state.
	own, general := rules(all), strings.Replace(rules(all), `"expression"`, `"description": "set through the API", "expression"`, 1)
	require.NotEqual(t, own, general)
	for name, tc := range map[string]struct{ before, since string }{
		"their own form, then the general one": {own, general},
		"the general form, then their own":     {general, own},
	} {
		for answer, want := range map[string]struct {
			result *mcp.ElicitResult
			says   string
		}{
			"declined": {&mcp.ElicitResult{Action: "decline"}, "Not changed: the user declined"},
			"accepted": {confirmAnswer(confirmChoiceApply), "STALE_CONFIRMATION"},
		} {
			t.Run(name+", "+answer, func(t *testing.T) {
				w := newAdministration(t)
				store := func(value string) {
					_, _ = w.db.ExecContext(context.Background(), `UPDATE setting SET value = $1 WHERE workspace = 'ws-test' AND name = 'WORKSPACE_APPROVAL'`, value)
				}
				store(tc.before)
				var requested map[string]any
				require.NoError(t, json.Unmarshal([]byte(rules(prod, all)), &requested))
				user := &asker{answer: want.result, whileAsked: func() { store(tc.since) }}
				res := w.administer(t, user, "SettingService/UpdateSetting", map[string]any{"setting": map[string]any{
					"name": "settings/WORKSPACE_APPROVAL", "value": map[string]any{"workspaceApproval": requested},
				}})
				require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
				require.Contains(t, resultText(t, res), want.says)
				require.Equal(t, "1", w.one(t, `SELECT jsonb_array_length(value->'rules')::text FROM setting WHERE workspace = 'ws-test' AND name = 'WORKSPACE_APPROVAL'`))
			})
		}
	}
}

func TestAdministerWorkspaceReadsTheAnswerAboutACatalogThatChangedMeanwhile(t *testing.T) {
	for answer, want := range map[string]struct {
		result *mcp.ElicitResult
		says   string
	}{
		"declined": {&mcp.ElicitResult{Action: "decline"}, "Not changed: the user declined"},
		"accepted": {confirmAnswer(confirmChoiceApply), "STALE_CONFIRMATION"},
	} {
		t.Run(answer, func(t *testing.T) {
			ctx := context.Background()
			w := newAdministration(t)
			w.exec(t, `
				INSERT INTO instance (resource_id, workspace, metadata) VALUES ('prod', 'ws-test', '{"engine": "POSTGRES"}');
				INSERT INTO db (instance, project, name) VALUES ('prod', 'hr', 'app');`)
			_, err := w.stores.UpsertDBSchema(ctx, "prod", "app", &metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}}, nil, time.Now())
			require.NoError(t, err)
			classify := func(column string) map[string]any {
				return map[string]any{"catalog": map[string]any{"name": "instances/prod/databases/app/catalog", "schemas": []any{
					map[string]any{"name": "public", "tables": []any{map[string]any{"name": "people", "columns": map[string]any{"columns": []any{
						map[string]any{"name": column, "semanticType": masker.EmailSemanticTypeID},
					}}}}},
				}}}
			}
			const operation = "DatabaseCatalogService/UpdateDatabaseCatalog"
			user := &asker{answer: want.result, whileAsked: func() {
				_ = w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, operation, classify("backup_email"))
			}}
			res := w.administer(t, user, operation, classify("email"))
			require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
			require.Contains(t, resultText(t, res), want.says)
			stored := w.one(t, `SELECT config::text FROM db_schema WHERE instance = 'prod'`)
			require.Contains(t, stored, `"backup_email"`)
			require.NotContains(t, stored, `"email"`)
		})
	}
}

func TestAdministerWorkspaceReactivatesAnAccessGrant(t *testing.T) {
	w := newAdministration(t)
	person := strings.Repeat("a", 45) + "@example.com"
	grant := func(id int, creator string, targets ...string) map[string]any {
		payload, err := json.Marshal(map[string]any{"issueId": strconv.Itoa(id), "targets": targets, "query": "SELECT * FROM salary", "unmask": true})
		require.NoError(t, err)
		w.exec(t, fmt.Sprintf(`
			INSERT INTO access_grant (id, project, creator, status, expire_time, payload) VALUES ('g%d', 'hr', '%s', 'REVOKED', '2099-01-02T03:04:00Z', '%s');
			INSERT INTO issue (id, creator, project, name, status, type, payload) VALUES (%d, '%s', 'hr', 'Access', 'DONE', 'ACCESS_GRANT',
				'{"accessGrantId": "g%d", "approval": {"approvalFindingDone": true}}');`, id, creator, payload, id, creator, id))
		return map[string]any{"name": fmt.Sprintf("projects/hr/accessGrants/g%d", id)}
	}
	const holds = "\nUnmasked: yes. Export: no. Ends: 2099-01-02 03:04 UTC.\nQuery: \"SELECT * FROM salary\""
	app, orders := "instances/prod/databases/app", "instances/prod/databases/orders"

	message, _, _ := w.form(t, "AccessGrantService/ActivateAccessGrant", grant(101, "bob@example.com", app))
	require.Equal(t, "Reactivate an access grant, as alice@example.com?\n"+
		`For "bob@example.com", on "instances/prod/databases/app"`+holds, message)

	message, rows, _ := w.form(t, "AccessGrantService/ActivateAccessGrant", grant(102, person, app, orders))
	require.Equal(t, "Reactivate an access grant, as alice@example.com?\nFor 1 person, on 2 databases."+holds, message)
	for _, name := range []string{person, app, orders} {
		require.Contains(t, rows, name)
	}
}

// failingWrites answers every write with one failure, and leaves the reads to next.
type failingWrites struct {
	next http.Handler
	code connect.Code
}

func (f failingWrites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "/Get") {
		f.next.ServeHTTP(w, r)
		return
	}
	_ = connecthttp.NewErrorWriter().Write(w, r, connect.NewError(f.code, "the policy could not be read"))
}

func TestAFailureBeforeTheConfirmedWriteSavedNothing(t *testing.T) {
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	late := time.Now().Add(-confirmationLifetime - time.Minute)
	for tool, call := range map[string]struct {
		procedure, notDone string
		arguments          map[string]any
	}{
		"administer_workspace": {
			v1connect.ProjectServiceDeleteProjectProcedure, "nothing changed",
			map[string]any{"operationId": "ProjectService/DeleteProject", "body": map[string]any{"name": "projects/hr"}},
		},
		"request_access_grant": {
			v1connect.AccessGrantServiceCreateAccessGrantProcedure, "no access was requested",
			map[string]any{"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1", "reason": "report", "durationHours": 1},
		},
	} {
		for name, answer := range map[string]struct {
			choice  string
			askedAt time.Time
		}{
			"confirmed":         {confirmChoiceApply, time.Now()},
			"confirmed late":    {confirmChoiceApply, late},
			"change it in chat": {confirmChoiceChange, time.Now()},
		} {
			for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeInternal} {
				t.Run(fmt.Sprintf("%s/%s/%s", tool, name, code), func(t *testing.T) {
					result := confirmAnswer(answer.choice)
					user := &asker{answer: result}
					s, _, session := connectToGatedServer(t, failingWrites{&accessGrantMock{project: "projects/hr"}, code}, newCustomizedStore(), user)
					text := resultText(t, callConfirmedTool(t, session, &mcp.CallToolParams{
						Name: tool, Arguments: call.arguments,
						InputResponses: mcp.InputResponseMap{confirmDecisionRequestID: result},
						RequestState:   s.signConfirmationState(alice, &administrationChange{procedure: call.procedure}, nil, answer.askedAt),
					}))
					require.Zero(t, user.asked.Load())
					require.NotContains(t, text, "may have saved")
					if code == connect.CodeUnavailable {
						require.Contains(t, text, "CEILING_UNAVAILABLE")
						require.Contains(t, text, call.notDone+": ")
						require.NotContains(t, text, "again")
						require.Equal(t, answer.choice == confirmChoiceChange, strings.Contains(text, "the user wants to change this request"), text)
					}
				})
			}
		}
	}
}

// Only the stored rules tell which policy row a request for approval rules needs,
// so its answer is held to what the server says of a new call, also when the tool
// cannot read them.
func TestAnAnswerAboutApprovalRulesIsHeldToTheRowsOfANewCall(t *testing.T) {
	w := newAdministration(t)
	const changeRow, dataRow = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES
	form := &administrationChange{procedure: v1connect.SettingServiceUpdateSettingProcedure, resource: approvalSettingName}
	late := time.Now().Add(-confirmationLifetime - time.Minute)
	unreadable := func(procedure string) error {
		if procedure == v1connect.SettingServiceGetSettingProcedure {
			return connect.NewError(connect.CodeInternal, "the read failed")
		}
		return nil
	}
	for name, rules := range map[string]struct {
		body   map[string]any
		needed []auth.MCPRow // Any one is enough.
	}{
		"for database changes": {approvalBody(t, changeRule("Prod", `resource.environment_id == "prod"`, "roles/workspaceDBA")), []auth.MCPRow{changeRow}},
		"for role requests":    {approvalBody(t, roleRequestRule("roles/workspaceDBA")), []auth.MCPRow{dataRow}},
		"already saved":        {approvalBody(t), []auth.MCPRow{changeRow, dataRow}},
	} {
		for _, allowed := range [][]auth.MCPRow{{changeRow}, {dataRow}, {changeRow, dataRow}, {}} {
			asks := slices.ContainsFunc(rules.needed, func(row auth.MCPRow) bool { return slices.Contains(allowed, row) })
			for _, refuse := range []func(string) error{nil, unreadable} {
				for advice, answer := range map[string]*mcp.ElicitResult{
					"Ask them what to change":                     confirmAnswer(confirmChoiceChange),
					"the user was asked more than 10 minutes ago": confirmAnswer(confirmChoiceApply),
				} {
					t.Run(fmt.Sprintf("%s/%v/readable %t/%s", name, allowed, refuse == nil, advice), func(t *testing.T) {
						w.allow(t, append([]auth.MCPRow{storepb.MCPSetting_Customized_READ_POLICIES}, allowed...)...)
						w.refuse = refuse
						defer func() { w.refuse = nil }()
						text := resultText(t, answeredLater(t, w, form, rules.body, answer, late))
						require.Equal(t, asks, strings.Contains(text, advice), text)
						require.Equal(t, !asks, strings.Contains(text, "MCP access policy does not allow"), text)
						if !asks {
							require.Contains(t, text, auth.MCPRowLabel(rules.needed[0]))
							require.NotContains(t, text, "again")
						}
					})
				}
			}
		}
	}
}

func TestAdministerWorkspaceSaysNotToAskAgainForARowTurnedOffMeanwhile(t *testing.T) {
	w := newAdministration(t)
	change := &administrationChange{procedure: v1connect.ProjectServiceDeleteProjectProcedure}
	body := map[string]any{"name": "projects/hr"}
	late := time.Now().Add(-confirmationLifetime - time.Minute)
	for name, tc := range map[string]struct {
		answer *mcp.ElicitResult
		advice string
	}{
		"change it in chat": {confirmAnswer(confirmChoiceChange), "Ask them what to change"},
		"too late":          {confirmAnswer(confirmChoiceApply), "the user was asked more than 10 minutes ago"},
	} {
		t.Run(name, func(t *testing.T) {
			w.allow(t, storepb.MCPSetting_Customized_MANAGE_PROJECTS)
			require.Contains(t, resultText(t, answeredLater(t, w, change, body, tc.answer, late)), tc.advice)

			w.allow(t, storepb.MCPSetting_Customized_MANAGE_USERS)
			text := resultText(t, answeredLater(t, w, change, body, tc.answer, late))
			require.Contains(t, text, "Manage projects")
			require.NotContains(t, text, tc.advice)
			require.NotContains(t, text, "again")
			require.Equal(t, name == "change it in chat", strings.Contains(text, "the user wants to change this request"), text)
			require.Equal(t, "false", w.one(t, `SELECT deleted::text FROM project WHERE resource_id = 'hr'`))
		})
	}
}

// A form shows what is stored, so the row that reads it holds the question and
// the confirmed write, whichever form asks.
func TestAdministerWorkspaceSavesNothingOnceTheReadIsTurnedOff(t *testing.T) {
	const (
		basics   = storepb.MCPSetting_Customized_READ_WORKSPACE
		policies = storepb.MCPSetting_Customized_READ_POLICIES
	)
	approval := approvalBody(t, changeRule("New", "resource.environment_id == 'prod'", "roles/projectOwner"))
	general := approvalBody(t, changeRule("New", "resource.environment_id == 'prod'", "roles/projectOwner"))
	general["allowMissing"] = true
	const storedRules = `SELECT value::text FROM setting WHERE name = 'WORKSPACE_APPROVAL'`
	const storedRole = `SELECT count(*)::text FROM role WHERE resource_id = 'auditor' AND name = 'Auditor'`
	for _, tc := range []struct {
		name, operation string
		row             auth.MCPRow
		body            map[string]any
		read, stored    string
	}{
		{"approval rules in their own form", "SettingService/UpdateSetting", storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, approval, "SettingService/GetSetting", storedRules},
		{"approval rules in the general form", "SettingService/UpdateSetting", storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, general, "SettingService/GetSetting", storedRules},
		{"a role", "RoleService/UpdateRole", storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES, map[string]any{"role": map[string]any{"name": "roles/auditor", "title": "Reader"}, "updateMask": "title"}, "RoleService/GetRole", storedRole},
		{"a deleted role", "RoleService/DeleteRole", storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES, map[string]any{"name": "roles/auditor"}, "RoleService/GetRole", storedRole},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newAdministration(t)
			w.exec(t, `INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('ws-test', 'auditor', 'Auditor', '', '{"permissions": ["bb.projects.get"]}')`)
			before := w.one(t, tc.stored)
			refused := func(res *mcp.CallToolResult) {
				t.Helper()
				text := resultText(t, res)
				require.True(t, res.IsError, text)
				require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code, text)
				require.Contains(t, resultToolError(t, res).Message, tc.read+` uses "`+auth.MCPRowLabel(policies))
				require.Equal(t, before, w.one(t, tc.stored))
			}
			w.allow(t, basics, policies, tc.row)
			user := &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() { w.allow(t, basics, tc.row) }}
			refused(w.administer(t, user, tc.operation, tc.body))
			require.Equal(t, int32(1), user.asked.Load())

			user = &asker{answer: confirmAnswer(confirmChoiceApply)}
			refused(w.administer(t, user, tc.operation, tc.body))
			require.Zero(t, user.asked.Load())

			w.allow(t, basics, policies, tc.row)
			res := w.administer(t, user, tc.operation, tc.body)
			require.False(t, res.IsError, resultText(t, res))
			require.NotEqual(t, before, w.one(t, tc.stored))
		})
	}
}

func TestCallAPIShowsNoStoredIssueInTheReplyToAnUpdate(t *testing.T) {
	const (
		basics  = storepb.MCPSetting_Customized_READ_WORKSPACE
		changes = storepb.MCPSetting_Customized_READ_CHANGES
		propose = storepb.MCPSetting_Customized_PROPOSE_CHANGES
	)
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO plan (id, project, creator, name, description) VALUES (1, 'hr', 'bob@example.com', 'P', '');
		INSERT INTO issue (id, creator, project, plan_id, name, status, type, payload) VALUES (1, 'bob@example.com', 'hr', 1, 'Salary fix by Bob', 'OPEN', 'DATABASE_CHANGE', '{"approval": {"approvalFindingDone": true}}');`)
	get := map[string]any{"name": "projects/hr/issues/1"}
	update := map[string]any{"issue": map[string]any{"name": "projects/hr/issues/1", "draft": false}, "updateMask": "draft"}

	w.allow(t, basics, propose)
	refused := resultText(t, w.call(t, nil, "call_api", "IssueService/GetIssue", get))
	require.Contains(t, refused, auth.MCPRowLabel(changes))
	reply := resultText(t, w.call(t, nil, "call_api", "IssueService/UpdateIssue", update))
	require.Contains(t, reply, "200")
	require.Contains(t, reply, "projects/hr/issues/1")
	require.Contains(t, reply, `This reply shows only the name of what the request changes. Reading the rest uses "`+auth.MCPRowLabel(changes))
	for _, stored := range []string{"Salary", "bob@example.com", "OPEN", "approvalStatus", "createTime"} {
		require.NotContains(t, reply, stored)
	}

	w.allow(t, basics, propose, changes)
	require.Contains(t, resultText(t, w.call(t, nil, "call_api", "IssueService/GetIssue", get)), "Salary fix by Bob")
	reply = resultText(t, w.call(t, nil, "call_api", "IssueService/UpdateIssue", update))
	require.Contains(t, reply, "Salary fix by Bob")
	require.NotContains(t, reply, "shows only the name")
}

// A tag policy can name a review config before there is one of that name.
func TestANewReviewConfigDoesNotShowWhatAlreadyUsesItsName(t *testing.T) {
	const (
		basics   = storepb.MCPSetting_Customized_READ_WORKSPACE
		policies = storepb.MCPSetting_Customized_READ_POLICIES
		manage   = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES
	)
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
			('ws-test', 'ENVIRONMENT', 'environments/prod', 'TAG', '{"tags": {"bb.tag.review_config": "reviewConfigs/named"}}'),
			('ws-test', 'PROJECT', 'projects/hr', 'TAG', '{"tags": {"bb.tag.review_config": "reviewConfigs/named-too"}}');`)
	create := func(id string) string {
		res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, "ReviewConfigService/CreateReviewConfig", map[string]any{"reviewConfig": map[string]any{
			"name": "reviewConfigs/" + id, "title": "Main rules", "enabled": true,
			"rules": []any{map[string]any{"type": "TABLE_REQUIRE_PK", "level": "ERROR", "engine": "POSTGRES"}},
		}})
		require.False(t, res.IsError, resultText(t, res))
		reply := resultText(t, res)
		require.Contains(t, reply, "TABLE_REQUIRE_PK")
		return strings.ReplaceAll(reply, id, "ID")
	}

	w.allow(t, basics, manage)
	named := create("named")
	require.NotContains(t, named, "environments/prod")
	require.Contains(t, named, `This reply always leaves out the environments and projects that a new SQL review config applies to. Reading them uses "`+auth.MCPRowLabel(policies))
	require.Equal(t, named, create("free"), "the reply does not tell whether anything uses the name")

	w.allow(t, basics, manage, policies)
	reply := create("named-too")
	require.Contains(t, reply, "projects/hr")
	require.NotContains(t, reply, "leaves out")
}

// A failure says that nothing changed wherever it stopped a confirmed write short
// of its handler, and that it may have saved some of it from there on.
func TestAFailureTellsWhetherTheHandlerWasReached(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('ws-test', 'auditor', 'Auditor', '', '{"permissions": ["bb.projects.get"]}')`)
	update := func() string {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		res := w.administer(t, user, "RoleService/UpdateRole", map[string]any{"role": map[string]any{"name": "roles/auditor", "title": "Reader"}, "updateMask": "title"})
		require.True(t, res.IsError)
		require.Equal(t, int32(1), user.asked.Load())
		require.Equal(t, "Auditor", w.one(t, `SELECT name FROM role WHERE resource_id = 'auditor'`))
		return resultText(t, res)
	}
	defer func() { w.failWrite = nil }()
	const permission, confirmation = 3, 2 // Places, counted from the last.
	for place := 1; place < w.places; place++ {
		const panics connect.Code = 0
		for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeInternal, connect.CodeDeadlineExceeded, panics} {
			failed := false
			w.failWrite = func(at int) error {
				if at != place {
					return nil
				}
				failed = true
				if code == panics {
					panic("it broke")
				}
				return connect.NewError(code, "it broke")
			}
			text := update()
			require.True(t, failed, "place %d", place)
			// The permission check is what reports the handler reached.
			reached := place > w.places-permission
			require.Equal(t, reached, strings.Contains(text, "may have saved"), "place %d, %s: %s", place, code, text)
			require.Equal(t, !reached, strings.Contains(text, "nothing changed"), "place %d, %s: %s", place, code, text)
			require.Equal(t, !reached, strings.Contains(text, "CEILING_UNAVAILABLE"), "place %d, %s: %s", place, code, text)
		}
	}

	// The confirmation check reads what is stored, and is not the handler.
	w.failWrite = func(at int) error {
		if at == w.places-confirmation {
			w.exec(t, `ALTER TABLE role RENAME TO role_away`)
		}
		return nil
	}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, "RoleService/UpdateRole", map[string]any{"role": map[string]any{"name": "roles/auditor", "title": "Reader"}, "updateMask": "title"})
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "nothing changed")
	require.NotContains(t, resultText(t, res), "may have saved")
}

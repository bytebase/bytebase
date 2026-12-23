package tests

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// sessionDefaultFixture runs SQL Editor queries as a member who may query one
// database of the project and nothing else.
type sessionDefaultFixture struct {
	ctl        *controller
	ownerToken string
	token      string
	baseline   []*v1pb.Binding
	email      string
}

func newSessionDefaultFixture(ctx context.Context, t *testing.T, ctl *controller) *sessionDefaultFixture {
	t.Helper()
	a := require.New(t)
	f := &sessionDefaultFixture{ctl: ctl, ownerToken: ctl.authInterceptor.token}
	for _, role := range []struct{ id, permission string }{{"session-read", "bb.sql.select"}, {"session-write", "bb.sql.dml"}} {
		_, err := ctl.roleServiceClient.CreateRole(ctx, connect.NewRequest(&v1pb.CreateRoleRequest{
			Role:   &v1pb.Role{Title: role.id, Permissions: []string{role.permission}},
			RoleId: role.id,
		}))
		a.NoError(err)
	}
	policy, err := ctl.projectServiceClient.GetIamPolicy(ctx, connect.NewRequest(&v1pb.GetIamPolicyRequest{Resource: ctl.project.Name}))
	a.NoError(err)
	f.baseline = policy.Msg.Bindings

	f.email = fmt.Sprintf("session-%s@example.com", generateRandomString("u"))
	user, err := ctl.userServiceClient.CreateUser(ctx, connect.NewRequest(&v1pb.CreateUserRequest{
		User: &v1pb.User{Email: f.email, Password: "1024bytebase", Title: "Session User"},
	}))
	a.NoError(err)
	_, err = ctl.addMemberToWorkspaceIAM(ctx, user.Msg.Workspace, "user:"+f.email, "roles/workspaceMember")
	a.NoError(err)
	login, err := ctl.authServiceClient.Login(ctx, connect.NewRequest(&v1pb.LoginRequest{Email: f.email, Password: "1024bytebase"}))
	a.NoError(err)
	f.token = login.Msg.Token
	return f
}

// grant lets the member run Query (projectDeveloper holds bb.databases.get and
// no bb.sql.*) and gives it each role under its CEL condition.
func (f *sessionDefaultFixture) grant(ctx context.Context, t *testing.T, conditions map[string]string) {
	t.Helper()
	member := "user:" + f.email
	bindings := []*v1pb.Binding{{Role: "roles/projectDeveloper", Members: []string{member}}}
	for role, condition := range conditions {
		bindings = append(bindings, &v1pb.Binding{Role: role, Members: []string{member}, Condition: &expr.Expr{Expression: condition}})
	}
	policy, err := f.ctl.projectServiceClient.GetIamPolicy(ctx, connect.NewRequest(&v1pb.GetIamPolicyRequest{Resource: f.ctl.project.Name}))
	require.NoError(t, err)
	policy.Msg.Bindings = slices.Concat(f.baseline, bindings)
	_, err = f.ctl.projectServiceClient.SetIamPolicy(ctx, connect.NewRequest(&v1pb.SetIamPolicyRequest{Resource: f.ctl.project.Name, Policy: policy.Msg}))
	require.NoError(t, err)
}

func (f *sessionDefaultFixture) query(ctx context.Context, t *testing.T, database *v1pb.Database, statement string) []*v1pb.QueryResult {
	t.Helper()
	f.ctl.authInterceptor.token = f.token
	defer func() { f.ctl.authInterceptor.token = f.ownerToken }()
	resp, err := f.ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{Name: database.Name, Statement: statement, Limit: 100}))
	require.NoError(t, err)
	return resp.Msg.Results
}

// requireDenied asserts that the last statement was refused on a resource
// naming resource and returned no rows.
func requireDenied(t *testing.T, results []*v1pb.QueryResult, resource string) {
	t.Helper()
	require.NotEmpty(t, results)
	last := results[len(results)-1]
	require.NotNil(t, last.GetPermissionDenied(), "want a permission denial, got error %q", last.Error)
	require.Contains(t, fmt.Sprint(last.GetPermissionDenied().Resources), resource)
	require.Empty(t, last.Rows)
}

func requireRows(t *testing.T, results []*v1pb.QueryResult, want string) {
	t.Helper()
	require.NotEmpty(t, results)
	for _, result := range results {
		require.Empty(t, result.Error)
	}
	last := results[len(results)-1]
	require.Len(t, last.Rows, 1)
	require.Equal(t, want, last.Rows[0].Values[0].GetStringValue())
}

// TestSQLEditorChecksTheDatabaseUSESwitchesTo holds a statement after USE to
// the database USE switched to: a member who may query one database reads
// another only through a grant on it.
func TestSQLEditorChecksTheDatabaseUSESwitchesTo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	allowed := ctl.createTestMySQLDatabase(ctx, t)
	instanceName, allowedName, _ := strings.Cut(allowed.Name, "/databases/")
	instance, err := ctl.instanceServiceClient.GetInstance(ctx, connect.NewRequest(&v1pb.GetInstanceRequest{Name: instanceName}))
	require.NoError(t, err)
	secretName := generateRandomString("db")[:8]
	require.NoError(t, ctl.createDatabaseByRollout(ctx, ctl.project, instance.Msg, nil, secretName))
	secret, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{Name: instanceName + "/databases/" + secretName}))
	require.NoError(t, err)
	ctl.changeDatabase(ctx, t, ctl.project, allowed, "CREATE TABLE t (v varchar(16)); INSERT INTO t VALUES ('allowed');")
	ctl.changeDatabase(ctx, t, ctl.project, secret.Msg, "CREATE TABLE t (v varchar(16)); INSERT INTO t VALUES ('secret');")

	f := newSessionDefaultFixture(ctx, t, ctl)
	onAllowed := fmt.Sprintf(`resource.database == %q`, allowed.Name)
	f.grant(ctx, t, map[string]string{"roles/session-read": onAllowed, "roles/session-write": onAllowed})

	requireRows(t, f.query(ctx, t, allowed, "SELECT v FROM t"), "allowed")
	requireRows(t, f.query(ctx, t, allowed, fmt.Sprintf("USE `%s`; SELECT v FROM t", allowedName)), "allowed")
	requireDenied(t, f.query(ctx, t, allowed, fmt.Sprintf("USE `%s`; SELECT v FROM t", secretName)), secret.Msg.Name)
	requireDenied(t, f.query(ctx, t, allowed, fmt.Sprintf("USE `%s`; SELECT 1", secretName)), secret.Msg.Name)
	requireDenied(t, f.query(ctx, t, allowed, fmt.Sprintf("USE `%s`; DELETE FROM t", secretName)), secret.Msg.Name)

	f.ctl.authInterceptor.token = f.ownerToken
	ownerRows, err := ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{Name: secret.Msg.Name, Statement: "SELECT count(*) FROM t", Limit: 1}))
	require.NoError(t, err)
	require.Equal(t, int64(1), ownerRows.Msg.Results[0].Rows[0].Values[0].GetInt64Value(), "the refused DELETE must not run")
}

// TestSQLEditorMasksTheSchemaSearchPathSwitchesTo masks a statement after SET
// search_path as a read of the schema it switched to.
func TestSQLEditorMasksTheSchemaSearchPathSwitchesTo(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)
	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, `CREATE TABLE public.t (v text); INSERT INTO public.t VALUES ('allowed');
CREATE SCHEMA secret; CREATE TABLE secret.t (v text); INSERT INTO secret.t VALUES ('123-45-6789');`)
	// The seeded masking rules mask bb.national_id in full.
	_, err := ctl.databaseCatalogServiceClient.UpdateDatabaseCatalog(ctx, connect.NewRequest(&v1pb.UpdateDatabaseCatalogRequest{
		Catalog: &v1pb.DatabaseCatalog{
			Name: database.Name + "/catalog",
			Schemas: []*v1pb.SchemaCatalog{{
				Name: "secret",
				Tables: []*v1pb.TableCatalog{{
					Name: "t",
					Kind: &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{
						Columns: []*v1pb.ColumnCatalog{{Name: "v", SemanticType: "bb.national_id"}},
					}},
				}},
			}},
		},
	}))
	a.NoError(err)

	query := func(schema, statement string) []*v1pb.QueryResult {
		request := &v1pb.QueryRequest{Name: database.Name, Statement: statement, Limit: 100}
		if schema != "" {
			request.Schema = &schema
		}
		resp, err := ctl.sqlServiceClient.Query(ctx, connect.NewRequest(request))
		a.NoError(err)
		return resp.Msg.Results
	}
	requireRows(t, query("", "SELECT v FROM secret.t"), "******")
	requireRows(t, query("", "SET search_path TO secret; SELECT v FROM t"), "******")
	requireRows(t, query("", "BEGIN; SET LOCAL search_path TO secret; SELECT v FROM t"), "******")
	// SET LOCAL outside a transaction ends with its own statement.
	requireRows(t, query("", "SET LOCAL search_path TO secret; SELECT v FROM t"), "allowed")
	// The driver sets a selected schema before each statement, so a SET lasts
	// for itself alone.
	requireRows(t, query("public", "SET search_path TO secret; SELECT v FROM t"), "allowed")

	results := query("", "SELECT set_config('search_path', 'secret', false); SELECT v FROM t")
	a.NotEmpty(results)
	a.NotEmpty(results[0].Error, "set_config of the search path is refused")
	for _, result := range results {
		a.Empty(result.Rows)
	}
}

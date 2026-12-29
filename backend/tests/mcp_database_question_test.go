package tests

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Two databases match the name the agent gives. Until the user picks one,
// nothing is read, written or filed in either.
func TestMCPDatabaseQuestionWithoutAPick(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startWorkspace(context.Background(), t)
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))

	name := uniqueDB("payroll")
	databaseWith := func(suffix, rows string) (*v1pb.Database, string) {
		instance := createPgInstance(ctx, t, ctl, suffix)
		database := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, name+"_"+suffix)
		ctl.changeDatabase(ctx, t, ctl.project, database, "CREATE TABLE employee (id INT); INSERT INTO employee VALUES "+rows+";")
		return database, strings.TrimPrefix(instance.Name, "instances/")
	}
	prod, prodInstance := databaseWith("prod", "(1), (2), (3)")
	test, testInstance := databaseWith("test", "(1)")

	rowsIn := func(database *v1pb.Database) int64 {
		resp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{Name: database.Name, Statement: "SELECT count(*) FROM employee"})
		a.NoError(err)
		a.Empty(resp.Results[0].Error)
		return resp.Results[0].Rows[0].Values[0].GetInt64Value()
	}
	issues := func() int {
		resp, err := ctl.issueServiceClient.ListIssues(ctx, &v1pb.ListIssuesRequest{Parent: ctl.project.Name, PageSize: 1000})
		a.NoError(err)
		return len(resp.Issues)
	}
	issuesBefore := issues()

	token, _ := mintMCPOAuthToken(t, ctl, ctl.authInterceptor.token)
	calls := map[string]map[string]any{
		"query_database":          {"database": name, "statement": "INSERT INTO employee VALUES (9)"},
		"get_schema":              {"database": name},
		"propose_database_change": {"database": name, "sql": "CREATE TABLE note (id INT);", "title": "Add a note table"},
	}
	for action, did := range map[string]string{"cancel": "cancelled", "decline": "declined"} {
		user := &formAnswerer{answer: &mcp.ElicitResult{Action: action}}
		session := openMCPSessionWithOptions(ctx, t, ctl, token, &mcp.ClientOptions{ElicitationHandler: user.handle})
		t.Cleanup(func() { session.Close() })
		for tool, arguments := range calls {
			_, text := callToolOnSession(ctx, t, session, tool, arguments)
			a.Contains(text, "Nothing was done: the user was asked which database", tool)
			a.Contains(text, "and "+did+". Ask them which one they mean; do not choose for them.", tool)
			a.Contains(text, `instance "`+prodInstance+`"`, tool)
			a.Contains(text, `instance "`+testInstance+`"`, tool)
		}
		a.Len(user.asked(), len(calls), "one question per call")

		// The user then names one in the chat, and the agent passes it on.
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "query_database", Arguments: map[string]any{
			"database": name + "_test", "instance": testInstance, "statement": "SELECT id FROM employee",
		}})
		a.NoError(err)
		a.False(result.IsError)
		a.Contains(result.Content[0].(*mcp.TextContent).Text, test.Name)
		a.Len(user.asked(), len(calls), "a named database is not asked about")
	}

	// A client that cannot show a form still gets the listing.
	plain := openMCPSession(ctx, t, ctl, token)
	t.Cleanup(func() { plain.Close() })
	for tool, arguments := range calls {
		isError, text := callToolOnSession(ctx, t, plain, tool, arguments)
		a.True(isError, tool)
		a.Contains(text, "AMBIGUOUS_TARGET", tool)
		a.Contains(text, "If the user has not said which one, ask them; do not choose one for them.", tool)
		a.Contains(text, prod.Name, tool)
		a.Contains(text, test.Name, tool)
	}

	a.EqualValues(3, rowsIn(prod))
	a.EqualValues(1, rowsIn(test))
	a.Equal(issuesBefore, issues())
}

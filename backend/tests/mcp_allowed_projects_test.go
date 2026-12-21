package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func (ctl *controller) limitMCPToProjects(ctx context.Context, projects ...string) error {
	_, err := ctl.settingServiceClient.UpdateSetting(ctx, connect.NewRequest(&v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_MCP.String(),
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{
				Capability:      v1pb.MCPSetting_READ_ONLY,
				ProjectScope:    v1pb.MCPSetting_SELECTED_PROJECTS,
				AllowedProjects: projects,
			}}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.mcp.capability", "value.mcp.project_scope", "value.mcp.allowed_projects"}},
	}))
	return err
}

// TestMCPAllowedProjectsOnASharedInstance is the acceptance case: one MySQL
// instance holds a database of each of two projects, and MCP is limited to
// one of them.
func TestMCPAllowedProjectsOnASharedInstance(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startWorkspace(context.Background(), t)

	createProject := func(id string) *v1pb.Project {
		resp, err := ctl.projectServiceClient.CreateProject(ctx, connect.NewRequest(&v1pb.CreateProjectRequest{
			Project: &v1pb.Project{Title: id, AllowSelfApproval: true}, ProjectId: id,
		}))
		a.NoError(err)
		return resp.Msg
	}
	allowed, excluded := createProject("allowed"), createProject("excluded")
	// The server is shared, so the instance syncs only the databases this test creates.

	mysqlContainer := testcontainer.SharedLowerCaseMySQLContainer(t)
	instanceResp, err := ctl.instanceServiceClient.CreateInstance(ctx, connect.NewRequest(&v1pb.CreateInstanceRequest{
		InstanceId: shortInstanceID(),
		Instance: &v1pb.Instance{
			Title: "shared", Engine: v1pb.Engine_MYSQL, Environment: new("environments/prod"), Activation: true,
			SyncDatabases: &v1pb.SyncDatabases{},
			DataSources: []*v1pb.DataSource{{
				Type: v1pb.DataSourceType_ADMIN, Id: "admin", Host: mysqlContainer.GetHost(), Port: mysqlContainer.GetPort(),
				Username: "root", Password: "root-password",
			}},
		},
	}))
	a.NoError(err)
	instance := instanceResp.Msg
	databaseIn := func(project *v1pb.Project, name string) *v1pb.Database {
		a.NoError(ctl.createDatabaseByRollout(ctx, project, instance, nil, name))
		resp, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{
			Name: fmt.Sprintf("%s/databases/%s", instance.Name, name),
		}))
		a.NoError(err)
		ctl.changeDatabase(ctx, t, project, resp.Msg, "CREATE TABLE t (id INT PRIMARY KEY); INSERT INTO t VALUES (1);")
		return resp.Msg
	}
	allowedName, excludedName := uniqueDB("allowed"), uniqueDB("excluded")
	allowedDB, excludedDB := databaseIn(allowed, allowedName), databaseIn(excluded, excludedName)

	a.NoError(ctl.limitMCPToProjects(ctx, allowed.Name))
	token, _ := mintMCPOAuthToken(t, ctl, ctl.authInterceptor.token)
	session := openMCPSession(ctx, t, ctl, token)
	t.Cleanup(func() { session.Close() })

	// The SQL Editor is not limited.
	resp, err := ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{Name: excludedDB.Name, Statement: "SELECT * FROM t"}))
	a.NoError(err)
	a.Empty(resp.Msg.Results[0].Error)

	result := queryDatabaseOnSession(ctx, t, session, allowedName, "SELECT * FROM t")
	a.False(result.isError, result.text)
	a.Equal(1, result.output.RowCount)

	result = queryDatabaseOnSession(ctx, t, session, allowedName, "SELECT * FROM "+excludedName+".t")
	a.True(result.isError || result.output.RowCount == 0, result.text)
	a.Contains(result.text, "keeps out of MCP")
	// Refused before it ran, so no caution about what ran.
	a.NotContains(result.text, "cannot always tell which statements")

	result = queryDatabaseOnSession(ctx, t, session, allowedName, "SELECT table_name FROM information_schema.tables")
	a.Contains(result.text, "cannot tell which databases")

	result = queryDatabaseOnSession(ctx, t, session, excludedName, "SELECT * FROM t")
	a.True(result.isError, result.text)
	a.Contains(result.text, "keeps out of MCP")

	// A write the limit refuses is refused before the user is asked to run it.
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))
	user := &formAnswerer{answer: &mcp.ElicitResult{Action: "accept", Content: map[string]any{"choice": "run"}}}
	writer := openMCPSessionWithOptions(ctx, t, ctl, token, &mcp.ClientOptions{ElicitationHandler: user.handle})
	t.Cleanup(func() { writer.Close() })
	result = queryDatabaseOnSession(ctx, t, writer, allowedName, "INSERT INTO t VALUES (2)")
	a.True(result.isError, result.text)
	a.Contains(result.text, "cannot tell which databases")
	a.NotContains(result.text, "cannot always tell which statements")
	a.Empty(user.asked())

	// "ed" is part of both databases' names.
	result = queryDatabaseOnSession(ctx, t, session, "ed", "SELECT * FROM t")
	a.True(result.isError, result.text)
	a.Contains(result.text, allowedDB.Name)
	a.Contains(result.text, "keeps out of MCP")
	a.NotContains(result.text, excludedDB.Name)

	callAPI := func(operationID string, body map[string]any) (int, string) {
		out, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "call_api",
			Arguments: map[string]any{"operationId": operationID, "body": body},
		})
		a.NoError(err)
		raw, err := json.Marshal(out.StructuredContent)
		a.NoError(err)
		var parsed struct {
			Status int    `json:"status"`
			Error  string `json:"error"`
		}
		a.NoError(json.Unmarshal(raw, &parsed))
		return parsed.Status, string(raw)
	}
	status, raw := callAPI("DatabaseService/GetDatabase", map[string]any{"name": excludedDB.Name})
	a.Equal(403, status, raw)
	a.Contains(raw, "keeps out of MCP")
	status, raw = callAPI("DatabaseService/GetDatabase", map[string]any{"name": allowedDB.Name})
	a.Equal(200, status, raw)

	status, raw = callAPI("DatabaseService/ListDatabases", map[string]any{"parent": instance.Name})
	a.Equal(200, status, raw)
	a.Contains(raw, allowedDB.Name)
	a.NotContains(raw, excludedDB.Name)
	a.Contains(raw, "this list may be incomplete")

	status, raw = callAPI("ProjectService/SearchProjects", map[string]any{})
	a.Equal(200, status, raw)
	a.NotContains(raw, excluded.Name)
	a.Contains(raw, "this list may be incomplete")

	status, raw = callAPI("DatabaseService/ListDatabases", map[string]any{"parent": allowed.Name})
	a.Equal(200, status, raw)
	a.NotContains(raw, "may be incomplete")

	// With every project on the instance allowed, the write asks and runs.
	a.NoError(ctl.limitMCPToProjects(ctx, allowed.Name, excluded.Name))
	a.NoError(ctl.setMCPCapability(ctx, v1pb.MCPSetting_READ_WRITE))
	result = queryDatabaseOnSession(ctx, t, writer, allowedName, "INSERT INTO t VALUES (2)")
	a.False(result.isError, result.text)
	a.Len(user.asked(), 1)

	// Tightening the list binds the open session's next call.
	a.NoError(ctl.limitMCPToProjects(ctx, excluded.Name))
	status, raw = callAPI("DatabaseService/GetDatabase", map[string]any{"name": allowedDB.Name})
	a.Equal(403, status, raw)

	// Under all projects a list is complete and says nothing.
	_, err = ctl.settingServiceClient.UpdateSetting(ctx, connect.NewRequest(&v1pb.UpdateSettingRequest{
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_MCP.String(),
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{
				ProjectScope: v1pb.MCPSetting_ALL_PROJECTS,
			}}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.mcp.project_scope"}},
	}))
	a.NoError(err)
	status, raw = callAPI("ProjectService/SearchProjects", map[string]any{})
	a.Equal(200, status, raw)
	a.Contains(raw, allowed.Name)
	a.Contains(raw, excluded.Name)
	a.NotContains(raw, "may be incomplete")
}

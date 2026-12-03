package tests

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestAdminExecuteAuditLog(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	database := ctl.createTestDatabase(ctx, t)
	results, err := ctl.adminQuery(ctx, database, "SELECT 1")
	a.NoError(err)
	a.NotEmpty(results)

	logs, err := ctl.auditLogServiceClient.SearchAuditLogs(ctx, connect.NewRequest(&v1pb.SearchAuditLogsRequest{
		Parent:  ctl.project.Name,
		Filter:  `method == "/bytebase.v1.SQLService/AdminExecute"`,
		OrderBy: "create_time desc",
	}))
	a.NoError(err)
	a.NotEmpty(logs.Msg.AuditLogs, "AdminExecute must produce an audit entry")
	entry := logs.Msg.AuditLogs[0]
	a.Equal("/bytebase.v1.SQLService/AdminExecute", entry.Method)
	a.Equal(database.Name, entry.Resource)
}

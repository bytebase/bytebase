package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestListQueryHistoriesKeepsHistoryOfMissingCreator(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
		INSERT INTO principal (name, email, password_hash) VALUES ('Dev', 'dev@example.com', '');
		INSERT INTO query_history (creator, created_at, project, database, statement, type) VALUES
			('dev@example.com', '2026-01-02', 'project-a', 'instances/prod/databases/app', 'SELECT 2', 'QUERY'),
			('gone@example.com', '2026-01-01', 'project-a', 'instances/prod/databases/app', 'SELECT 1', 'EXPORT');
	`)
	require.NoError(t, err)

	resp, err := NewQueryHistoryService(stores).ListQueryHistories(ctx, connect.NewRequest(&v1pb.ListQueryHistoriesRequest{Parent: "projects/project-a"}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.QueryHistories, 2)
	require.Equal(t, "users/dev@example.com", resp.Msg.QueryHistories[0].Creator)
	require.Equal(t, "users/gone@example.com", resp.Msg.QueryHistories[1].Creator)
}

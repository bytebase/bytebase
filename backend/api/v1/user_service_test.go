package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUserReadsLoadGroupsOncePerRequest(t *testing.T) {
	t.Parallel()
	const workspaceID = "default"
	db, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, workspaceID)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, "admin@example.com")
	require.NoError(t, err)
	for _, email := range []string{"alice@example.com", "bob@example.com", "carol@example.com"} {
		_, err := stores.CreateUser(ctx, &store.UserMessage{Email: email, Name: email})
		require.NoError(t, err)
	}
	for email, members := range map[string][]string{
		"dev@example.com": {"users/alice@example.com", "users/bob@example.com"},
		"ops@example.com": {"users/bob@example.com"},
	} {
		payload := &storepb.GroupPayload{}
		for _, member := range members {
			payload.Members = append(payload.Members, &storepb.GroupMember{Member: member, Role: storepb.GroupMember_MEMBER})
		}
		_, err := stores.CreateGroup(ctx, &store.GroupMessage{Workspace: workspaceID, Email: email, Title: email, Payload: payload})
		require.NoError(t, err)
	}

	// Every query that reads user_group through this view advances the sequence once.
	_, err = db.ExecContext(ctx, `
		CREATE SEQUENCE group_loads MINVALUE 0 START 0;
		SELECT nextval('group_loads');
		ALTER TABLE user_group RENAME TO user_group_table;
		CREATE VIEW user_group AS SELECT * FROM user_group_table WHERE (SELECT nextval('group_loads')) > 0;
	`)
	require.NoError(t, err)
	groupLoads := func() (n int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT last_value FROM group_loads`).Scan(&n))
		return n
	}

	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := NewUserService(stores, "", nil, &config.Profile{}, iamManager)
	wantGroups := map[string][]string{
		"users/alice@example.com": {"groups/dev@example.com"},
		"users/bob@example.com":   {"groups/dev@example.com", "groups/ops@example.com"},
		"users/carol@example.com": nil,
	}

	listed, err := service.ListUsers(ctx, connect.NewRequest(&v1pb.ListUsersRequest{}))
	require.NoError(t, err)
	gotGroups := map[string][]string{}
	for _, user := range listed.Msg.Users {
		gotGroups[user.Name] = user.Groups
	}
	require.Equal(t, wantGroups, gotGroups)
	require.Equal(t, 1, groupLoads())

	stores.PurgeGroupCaches()
	names := []string{"users/carol@example.com", "users/bob@example.com", "users/alice@example.com", "users/bob@example.com"}
	batch, err := service.BatchGetUsers(ctx, connect.NewRequest(&v1pb.BatchGetUsersRequest{Names: names}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Users, len(names))
	for i, user := range batch.Msg.Users {
		require.Equal(t, names[i], user.Name)
		require.Equal(t, wantGroups[user.Name], user.Groups)
	}
	require.Equal(t, 2, groupLoads())
}

package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestBatchGetUserGroupsSnapshot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)

	const alice, bob, carol, nobody = "users/alice@example.com", "users/bob@example.com", "users/carol@example.com", "users/nobody@example.com"
	for _, workspace := range []string{"workspace-a", "workspace-b"} {
		_, err := s.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
		require.NoError(t, err)
	}
	createGroup := func(workspace, id, email string, members ...string) {
		payload := &storepb.GroupPayload{}
		for _, member := range members {
			payload.Members = append(payload.Members, &storepb.GroupMember{Member: member, Role: storepb.GroupMember_MEMBER})
		}
		_, err := s.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: id, Email: email, Title: id, Payload: payload})
		require.NoError(t, err)
	}
	createGroup("workspace-a", "dev-a", "dev@example.com", alice, bob)
	createGroup("workspace-a", "no-email", "", alice, "users/not-bob@example.com")
	createGroup("workspace-b", "dev-b", "dev@example.com", alice)
	createGroup("workspace-b", "ops-b", "ops@example.com", bob)

	// Cache bob alone, so that the batch below mixes a hit with misses.
	bobGroups, err := s.GetUserGroupsSnapshot(ctx, "workspace-a", bob)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com"}, bobGroups)
	_, err = db.ExecContext(ctx, `DELETE FROM user_group WHERE id = 'dev-a'`)
	require.NoError(t, err)
	createGroup("workspace-a", "new-a", "new@example.com", alice, bob, carol, alice)

	users := []string{alice, bob, carol, nobody, alice}
	got, err := s.BatchGetUserGroupsSnapshot(ctx, "workspace-a", users)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/new@example.com", "groups/no-email"}, got[alice])
	require.Equal(t, bobGroups, got[bob])
	require.Equal(t, []string{"groups/new@example.com"}, got[carol])
	require.Empty(t, got[nobody])

	got, err = s.BatchGetUserGroupsSnapshot(ctx, "workspace-b", users)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com"}, got[alice])
	require.Equal(t, []string{"groups/ops@example.com"}, got[bob])

	s.PurgeGroupCaches()
	got, err = s.BatchGetUserGroupsSnapshot(ctx, "workspace-a", users)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/new@example.com"}, got[bob])
}

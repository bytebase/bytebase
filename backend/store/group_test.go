package store_test

import (
	"database/sql"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestBatchGetUserGroupsSnapshot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)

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

	// Cache bob alone, so that the batch below mixes a hit with misses. Raw SQL
	// changes the groups without purging the cache.
	bobGroups, err := s.GetUserGroupsSnapshot(ctx, "workspace-a", bob)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com"}, bobGroups)
	_, err = db.ExecContext(ctx, `
		DELETE FROM user_group WHERE id = 'dev-a';
		INSERT INTO user_group (workspace, id, email, name, payload) VALUES ('workspace-a', 'new-a', 'new@example.com', 'new-a',
			'{"members": [{"member": "users/alice@example.com"}, {"member": "users/bob@example.com"}, {"member": "users/carol@example.com"}, {"member": "users/alice@example.com"}]}');
	`)
	require.NoError(t, err)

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

func TestGroupWritesPurgeSnapshots(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)

	const workspace, alice, renamed = "workspace-a", "users/alice@example.com", "users/alice2@example.com"
	_, err := s.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO principal (name, email, password_hash) VALUES ('alice', 'alice@example.com', 'x')`)
	require.NoError(t, err)
	payload := &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: alice, Role: storepb.GroupMember_MEMBER}}}
	// Each check also caches both members' groups for the next write to purge.
	requireGroups := func(aliceGroups, renamedGroups []string) {
		t.Helper()
		got, err := s.BatchGetUserGroupsSnapshot(ctx, workspace, []string{alice, renamed})
		require.NoError(t, err)
		require.Equal(t, aliceGroups, got[alice])
		require.Equal(t, renamedGroups, got[renamed])
	}
	getGroup := func(email string) *store.GroupMessage {
		t.Helper()
		group, err := s.GetGroup(ctx, &store.FindGroupMessage{Workspace: workspace, Email: &email})
		require.NoError(t, err)
		return group
	}
	_, err = s.BatchGetUserGroupsSnapshot(ctx, workspace, []string{alice, renamed})
	require.NoError(t, err)

	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: "dev", Email: "dev@example.com", Payload: payload})
	require.NoError(t, err)
	requireGroups([]string{"groups/dev@example.com"}, nil)
	require.NotNil(t, getGroup("dev@example.com"))

	newEmail := "new@example.com"
	_, err = s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: workspace, ID: "dev", Email: &newEmail})
	require.NoError(t, err)
	requireGroups([]string{"groups/new@example.com"}, nil)
	require.Nil(t, getGroup("dev@example.com"))
	require.NotNil(t, getGroup(newEmail))

	require.NoError(t, s.DeleteGroup(ctx, workspace, "dev"))
	requireGroups(nil, nil)
	require.Nil(t, getGroup(newEmail))
	require.ErrorIs(t, s.DeleteGroup(ctx, workspace, "dev"), sql.ErrNoRows)

	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: "no-email", Payload: payload})
	require.NoError(t, err)
	requireGroups([]string{"groups/no-email"}, nil)
	user, err := s.GetUserByEmail(ctx, "alice@example.com")
	require.NoError(t, err)
	_, err = s.UpdateUserEmail(ctx, user, "alice2@example.com")
	require.NoError(t, err)
	requireGroups(nil, []string{"groups/no-email"})
}

// A replica in HA must see another replica's change at once.
func TestSnapshotsBypassCacheInHA(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, writer, dsn := testcontainer.NewMetadataDB(t)
	reader, err := store.New(ctx, dsn, false /* enableCache */)
	require.NoError(t, err)
	defer reader.Close()

	const workspace, alice = "workspace-a", "users/alice@example.com"
	_, err = writer.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	requireGroups := func(want ...string) {
		t.Helper()
		groups, err := reader.GetUserGroupsSnapshot(ctx, workspace, alice)
		require.NoError(t, err)
		require.ElementsMatch(t, want, groups)
		names, err := reader.GetMemberGroupNamesSnapshot(ctx, workspace, alice)
		require.NoError(t, err)
		require.ElementsMatch(t, want, slices.Collect(maps.Keys(names)))
	}
	requirePermissions := func(want ...permission.Permission) {
		t.Helper()
		role, err := reader.GetRoleSnapshot(ctx, workspace, "reader")
		require.NoError(t, err)
		require.ElementsMatch(t, want, slices.Collect(maps.Keys(role.Permissions)))
	}

	requireGroups()
	_, err = writer.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: "dev", Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: alice}}}})
	require.NoError(t, err)
	requireGroups("groups/dev")
	_, err = writer.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: workspace, ID: "dev", Payload: &storepb.GroupPayload{}})
	require.NoError(t, err)
	requireGroups()

	_, err = writer.CreateRole(ctx, &store.RoleMessage{Workspace: workspace, ResourceID: "reader", Permissions: map[permission.Permission]bool{permission.ProjectsGet: true}})
	require.NoError(t, err)
	requirePermissions(permission.ProjectsGet)
	_, err = writer.UpdateRole(ctx, &store.UpdateRoleMessage{Workspace: workspace, ResourceID: "reader", Permissions: &map[permission.Permission]bool{permission.RolesGet: true}})
	require.NoError(t, err)
	requirePermissions(permission.RolesGet)
}

func TestGetMemberGroupNames(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)

	const alice, bot = "users/alice@example.com", "serviceAccounts/bot@service.bytebase.com"
	for _, workspace := range []string{"workspace-a", "workspace-b"} {
		_, err := s.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
		require.NoError(t, err)
	}
	payload := func(members ...string) *storepb.GroupPayload {
		payload := &storepb.GroupPayload{}
		for _, member := range members {
			payload.Members = append(payload.Members, &storepb.GroupMember{Member: member, Role: storepb.GroupMember_MEMBER})
		}
		return payload
	}
	for _, group := range []*store.GroupMessage{
		{Workspace: "workspace-a", ID: "dev-a", Email: "dev@example.com", Payload: payload("users/bob@example.com", alice)},
		{Workspace: "workspace-a", ID: "no-email", Payload: payload(alice, bot)},
		{Workspace: "workspace-a", ID: "no-at-sign", Email: "plain", Payload: payload(alice)},
		{Workspace: "workspace-a", ID: "plain", Payload: payload(bot)},
		{Workspace: "workspace-a", ID: "legacy@example.com", Payload: payload(alice)},
		// The ID of the first group is now the email of the second.
		{Workspace: "workspace-a", ID: "moved@example.com", Email: "renamed@example.com", Payload: payload(alice)},
		{Workspace: "workspace-a", ID: "successor", Email: "moved@example.com", Payload: payload(bot)},
		{Workspace: "workspace-a", ID: "others", Email: "others@example.com", Payload: payload("users/not-alice@example.com")},
		{Workspace: "workspace-a", ID: "empty", Email: "empty@example.com"},
		{Workspace: "workspace-a", ID: "deleted", Email: "deleted@example.com", Payload: payload(alice, bot)},
		{Workspace: "workspace-b", ID: "dev-b", Email: "dev@example.com", Payload: payload(bot)},
		{Workspace: "workspace-b", ID: "only-b", Email: "legacy@example.com", Payload: payload(alice)},
	} {
		_, err := s.CreateGroup(ctx, group)
		require.NoError(t, err)
	}
	require.NoError(t, s.DeleteGroup(ctx, "workspace-a", "deleted"))

	names := func(names ...string) map[string]bool {
		set := map[string]bool{}
		for _, name := range names {
			set["groups/"+name] = true
		}
		return set
	}
	candidates := []string{
		"dev-a", "dev@example.com", "no-email", "no-at-sign", "plain", "legacy@example.com", "moved@example.com", "renamed@example.com",
		"successor", "others", "others@example.com", "empty", "empty@example.com", "deleted", "deleted@example.com", "dev-b", "only-b", "missing",
	}
	for _, tc := range []struct {
		workspace, member string
		want              map[string]bool
	}{
		{"workspace-a", alice, names("dev-a", "dev@example.com", "no-email", "no-at-sign", "legacy@example.com", "renamed@example.com")},
		{"workspace-a", bot, names("no-email", "plain", "successor", "moved@example.com")},
		{"workspace-a", "users/nobody@example.com", names()},
		{"workspace-b", alice, names("only-b", "legacy@example.com")},
		{"workspace-b", bot, names("dev-b", "dev@example.com")},
	} {
		got, err := s.GetMemberGroupNames(ctx, tc.workspace, tc.member)
		require.NoError(t, err)
		require.Equal(t, tc.want, got, "%s in %s", tc.member, tc.workspace)

		for _, identifier := range candidates {
			group, err := s.GetGroupByName(ctx, tc.workspace, "groups/"+identifier)
			require.NoError(t, err)
			isMember := false
			if group != nil {
				isMember = slices.ContainsFunc(group.Payload.Members, func(m *storepb.GroupMember) bool { return m.Member == tc.member })
			}
			require.Equal(t, isMember, got["groups/"+identifier], "%s in %s of %s", tc.member, identifier, tc.workspace)
		}
	}

	snapshot := func() map[string]bool {
		got, err := s.GetMemberGroupNamesSnapshot(ctx, "workspace-b", alice)
		require.NoError(t, err)
		return got
	}
	require.Equal(t, names("only-b", "legacy@example.com"), snapshot())

	// A change made by another process reaches only the uncached read at once.
	_, err := db.ExecContext(ctx, `UPDATE user_group SET payload = '{}' WHERE workspace = 'workspace-b' AND id = 'only-b'`)
	require.NoError(t, err)
	fresh, err := s.GetMemberGroupNames(ctx, "workspace-b", alice)
	require.NoError(t, err)
	require.Empty(t, fresh)
	require.Equal(t, names("only-b", "legacy@example.com"), snapshot())

	// A change made by this process reaches both.
	_, err = s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "workspace-b", ID: "dev-b", Payload: payload(alice)})
	require.NoError(t, err)
	require.Equal(t, names("dev-b", "dev@example.com"), snapshot())
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "workspace-b", ID: "new-b", Payload: payload(alice)})
	require.NoError(t, err)
	require.Equal(t, names("dev-b", "dev@example.com", "new-b"), snapshot())
	require.NoError(t, s.DeleteGroup(ctx, "workspace-b", "dev-b"))
	require.Equal(t, names("new-b"), snapshot())
}

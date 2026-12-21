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

func TestBatchGetUserGroups(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, s, _ := testcontainer.NewMetadataDB(t)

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
	// A payload may list the same member more than once.
	createGroup("workspace-a", "dev-a", "dev@example.com", alice, bob, carol, alice)
	createGroup("workspace-a", "no-email", "", alice, "users/not-bob@example.com")
	createGroup("workspace-b", "dev-b", "dev@example.com", alice)
	createGroup("workspace-b", "ops-b", "ops@example.com", bob)

	users := []string{alice, bob, carol, nobody, alice}
	got, err := s.BatchGetUserGroups(ctx, "workspace-a", users)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com", "groups/no-email"}, got[alice])
	require.Equal(t, []string{"groups/dev@example.com"}, got[bob])
	require.Equal(t, []string{"groups/dev@example.com"}, got[carol])
	require.Empty(t, got[nobody])

	got, err = s.BatchGetUserGroups(ctx, "workspace-b", users)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com"}, got[alice])
	require.Equal(t, []string{"groups/ops@example.com"}, got[bob])

	// One user takes the query that filters by member.
	bobGroups, err := s.GetUserGroups(ctx, "workspace-a", bob)
	require.NoError(t, err)
	require.Equal(t, []string{"groups/dev@example.com"}, bobGroups)
	got, err = s.BatchGetUserGroups(ctx, "workspace-a", nil)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestGroupWritesChangeMemberships(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)

	const workspace, alice, renamed = "workspace-a", "users/alice@example.com", "users/alice2@example.com"
	_, err := s.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO principal (name, email, password_hash) VALUES ('alice', 'alice@example.com', 'x')`)
	require.NoError(t, err)
	payload := &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: alice, Role: storepb.GroupMember_MEMBER}}}
	requireGroups := func(aliceGroups, renamedGroups []string) {
		t.Helper()
		got, err := s.BatchGetUserGroups(ctx, workspace, []string{alice, renamed})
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
	requireGroups(nil, nil)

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

func TestReplicaSeesGroupAndRoleWritesAtOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, writer, dsn := testcontainer.NewMetadataDB(t)
	reader, err := store.New(ctx, dsn)
	require.NoError(t, err)
	defer reader.Close()

	const workspace, alice = "workspace-a", "users/alice@example.com"
	_, err = writer.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	requireGroups := func(want ...string) {
		t.Helper()
		groups, err := reader.GetUserGroups(ctx, workspace, alice)
		require.NoError(t, err)
		require.ElementsMatch(t, want, groups)
		names, err := reader.GetMemberGroupNames(ctx, workspace, alice)
		require.NoError(t, err)
		require.ElementsMatch(t, want, slices.Collect(maps.Keys(names)))
	}
	requirePermissions := func(want ...permission.Permission) {
		t.Helper()
		role, err := reader.GetRole(ctx, &store.FindRoleMessage{Workspace: workspace, ResourceID: new("reader")})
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

func TestGroupNameLookups(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, s, _ := testcontainer.NewMetadataDB(t)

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

	// The batch lookup resolves every name as the single one does.
	for _, workspace := range []string{"workspace-a", "workspace-b"} {
		var groupNames []string
		want := map[string]*store.GroupMessage{}
		for _, identifier := range candidates {
			name := "groups/" + identifier
			groupNames = append(groupNames, name)
			group, err := s.GetGroupByName(ctx, workspace, name)
			require.NoError(t, err)
			if group != nil {
				want[name] = group
			}
		}
		got, err := s.BatchGetGroupsByName(ctx, workspace, groupNames)
		require.NoError(t, err)
		require.Len(t, got, len(want), workspace)
		for name, group := range want {
			require.NotNil(t, got[name], "%s in %s", name, workspace)
			require.Equal(t, group.ID, got[name].ID, "%s in %s", name, workspace)
			require.Equal(t, workspace, got[name].Workspace)
		}
	}
}

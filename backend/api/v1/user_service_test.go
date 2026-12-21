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

// The UI reads users by email with ListUsers instead of BatchGetUsers, which
// fails as a whole on a missing user, so both must see the same users.
func TestListUsersByEmail(t *testing.T) {
	t.Parallel()
	const workspaceID = "default"
	db, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, workspaceID)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, "admin@example.com")
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "other"}, "outsider@example.com")
	require.NoError(t, err)
	for _, email := range []string{"member@example.com", "deactivated@example.com", "outsider@example.com", "unasked@example.com"} {
		_, err := stores.CreateUser(ctx, &store.UserMessage{Email: email, Name: email})
		require.NoError(t, err)
	}
	for _, email := range []string{"member@example.com", "deactivated@example.com", "invited@example.com", "unasked@example.com"} {
		_, err := stores.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
			Workspace: workspaceID, Member: common.FormatUserEmail(email), Roles: []string{common.FormatRole(store.WorkspaceMemberRole)},
		})
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `UPDATE principal SET deleted = TRUE WHERE email = 'deactivated@example.com'`)
	require.NoError(t, err)

	asked := []string{"member@example.com", "deactivated@example.com", "invited@example.com", "outsider@example.com"}
	const filter = `email in ["Member@Example.com", "deactivated@example.com", "invited@example.com", "outsider@example.com"]`
	for _, tc := range []struct {
		name string
		saas bool
		want map[string]v1pb.State
	}{
		{
			name: "self-hosted",
			want: map[string]v1pb.State{
				"users/member@example.com":      v1pb.State_ACTIVE,
				"users/deactivated@example.com": v1pb.State_DELETED,
				"users/outsider@example.com":    v1pb.State_ACTIVE,
			},
		},
		{
			name: "SaaS sees workspace members only",
			saas: true,
			want: map[string]v1pb.State{
				"users/member@example.com":      v1pb.State_ACTIVE,
				"users/deactivated@example.com": v1pb.State_DELETED,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			iamManager, err := iam.NewManager(stores, nil, tc.saas)
			require.NoError(t, err)
			service := NewUserService(stores, "", nil, &config.Profile{SaaS: tc.saas}, iamManager)

			listed, err := service.ListUsers(ctx, connect.NewRequest(&v1pb.ListUsersRequest{
				Filter: filter, PageSize: int32(len(asked)), ShowDeleted: true,
			}))
			require.NoError(t, err)
			got := map[string]v1pb.State{}
			for _, user := range listed.Msg.Users {
				got[user.Name] = user.State
			}
			require.Equal(t, tc.want, got)
			require.Empty(t, listed.Msg.NextPageToken)

			for _, email := range asked {
				batch, err := service.BatchGetUsers(ctx, connect.NewRequest(&v1pb.BatchGetUsersRequest{Names: []string{common.FormatUserEmail(email)}}))
				state, ok := tc.want[common.FormatUserEmail(email)]
				if !ok {
					require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), email)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, state, batch.Msg.Users[0].State, email)
			}

			_, err = service.ListUsers(ctx, connect.NewRequest(&v1pb.ListUsersRequest{Filter: `email in []`}))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

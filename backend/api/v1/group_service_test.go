package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSearchGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default'), ('other');
		INSERT INTO user_group (id, workspace, email, name, payload) VALUES
			('dev-id', 'default', 'dev@example.com', 'Dev', '{"members": [{"member": "users/owner@example.com", "role": "OWNER"}, {"member": "users/dev@example.com", "role": "MEMBER"}]}'),
			('no-email', 'default', NULL, 'No email', '{"members": [{"member": "users/dev@example.com", "role": "MEMBER"}]}'),
			('ops-id', 'default', 'ops@example.com', 'Ops', '{"members": [{"member": "users/not-dev@example.com", "role": "MEMBER"}]}'),
			('legacy@example.com', 'default', NULL, 'Legacy', '{}'),
			('renamed@example.com', 'default', 'new-name@example.com', 'Renamed', '{}'),
			('took-over-id', 'default', 'renamed@example.com', 'Took over', '{}'),
			('other-dev-id', 'other', 'dev@example.com', 'Other dev', '{"members": [{"member": "users/dev@example.com", "role": "MEMBER"}]}'),
			('other-only-id', 'other', 'other-only@example.com', 'Other only', '{"members": [{"member": "users/dev@example.com", "role": "MEMBER"}]}');
	`)
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = []*storepb.Binding{{Role: "roles/workspaceMember", Members: []string{"users/reader@example.com"}}}
		return nil
	})
	require.NoError(t, err)
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &GroupService{store: stores, iamManager: iamManager}

	as := func(email string) context.Context {
		callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
		return context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: email})
	}
	titles := func(groups []*v1pb.Group) []string {
		var titles []string
		for _, group := range groups {
			titles = append(titles, group.Title)
		}
		return titles
	}

	const everyName = `name in ["groups/dev@example.com", "groups/no-email", "groups/ops@example.com", "groups/missing@example.com", "groups/missing-id", "groups/other-only@example.com", "groups/other-only-id"]`
	for _, tc := range []struct {
		name   string
		caller string
		filter string
		want   []string
	}{
		{"a reader gets every group that exists in the workspace", "reader@example.com", everyName, []string{"Dev", "Ops", "No email"}},
		{"a member without the permission gets only their groups", "dev@example.com", everyName, []string{"Dev", "No email"}},
		{"an owner is a member", "owner@example.com", everyName, []string{"Dev"}},
		{"a non-member gets nothing", "nobody@example.com", everyName, nil},
		{"a group with an email also answers to its ID, once", "reader@example.com", `name in ["groups/dev-id", "groups/dev@example.com"]`, []string{"Dev"}},
		{"a legacy ID that is an email", "reader@example.com", `name in ["groups/legacy@example.com"]`, []string{"Legacy"}},
		{"an email wins over another group's equal legacy ID", "reader@example.com", `name in ["groups/renamed@example.com"]`, []string{"Took over"}},
		{"a filter cannot widen what a member reads", "dev@example.com", `title == "Ops" || title == "Dev"`, []string{"Dev"}},
		{"no filter", "dev@example.com", "", []string{"Dev", "No email"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, err := service.SearchGroups(as(tc.caller), connect.NewRequest(&v1pb.SearchGroupsRequest{Filter: tc.filter, PageSize: 100}))
			require.NoError(t, err)
			require.Equal(t, tc.want, titles(resp.Msg.Groups))
			require.Empty(t, resp.Msg.NextPageToken)
		})
	}

	t.Run("a member's pages hold only readable groups and stay full", func(t *testing.T) {
		t.Parallel()
		first, err := service.SearchGroups(as("dev@example.com"), connect.NewRequest(&v1pb.SearchGroupsRequest{PageSize: 1}))
		require.NoError(t, err)
		require.Equal(t, []string{"Dev"}, titles(first.Msg.Groups))
		require.NotEmpty(t, first.Msg.NextPageToken)
		second, err := service.SearchGroups(as("dev@example.com"), connect.NewRequest(&v1pb.SearchGroupsRequest{PageSize: 1, PageToken: first.Msg.NextPageToken}))
		require.NoError(t, err)
		require.Equal(t, []string{"No email"}, titles(second.Msg.Groups))
		require.Empty(t, second.Msg.NextPageToken)
	})

	t.Run("an invalid filter is the request's error", func(t *testing.T) {
		t.Parallel()
		_, err := service.SearchGroups(as("reader@example.com"), connect.NewRequest(&v1pb.SearchGroupsRequest{Filter: `name in ["dev@example.com"]`}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

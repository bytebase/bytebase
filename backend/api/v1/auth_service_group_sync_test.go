package v1

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSyncUserGroupsSeatChanges(t *testing.T) {
	t.Parallel()
	const workspace = "workspace"
	subscriptions, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, workspace)
	stores, licenses := subscriptions.store, subscriptions.licenseService
	manager, err := iam.NewManager(stores, licenses, false)
	require.NoError(t, err)
	service := &AuthService{store: stores, iamManager: manager}

	alice := &store.UserMessage{Email: "alice@example.com"}
	bob := &store.UserMessage{Email: "bob@example.com"}
	for id, user := range map[string]*store.UserMessage{"a": alice, "b": bob, "c": nil} {
		payload := &storepb.GroupPayload{}
		if user != nil {
			payload.Members = []*storepb.GroupMember{{Member: common.FormatUserEmail(user.Email), Role: storepb.GroupMember_MEMBER}}
		}
		_, err := stores.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: id, Email: id + "@example.com", Payload: payload})
		require.NoError(t, err)
	}
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: workspace, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(workspace),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{
			{Role: "roles/workspaceAdmin", Members: []string{"users/admin@example.com"}},
			{Role: "roles/workspaceMember", Members: []string{"groups/a@example.com", "groups/c@example.com"}},
		}},
	})
	require.NoError(t, err)
	token, err := licenses.CreateLicense(&enterprise.LicenseParams{Plan: v1pb.PlanType_ENTERPRISE.String(), WorkspaceID: workspace, Seats: 1})
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, workspace, token))

	checkMembership := func(user *store.UserMessage, want string) {
		t.Helper()
		groups, err := manager.GetUserGroups(ctx, workspace, user.Email)
		require.NoError(t, err)
		require.Equal(t, []string{"groups/" + want + "@example.com"}, groups)
	}
	checkMembership(alice, "a")
	require.NoError(t, service.syncUserGroups(ctx, alice, workspace, []string{"c@example.com"}))
	checkMembership(alice, "c")
	checkMembership(bob, "b")
	err = service.syncUserGroups(ctx, bob, workspace, []string{"c@example.com"})
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	checkMembership(bob, "b")
	groups, err := stores.ListGroups(ctx, &store.FindGroupMessage{Workspace: workspace})
	require.NoError(t, err)
	require.Len(t, groups, 3)
	require.Empty(t, memberNames(groups[0].Payload))
	require.Equal(t, []string{"users/bob@example.com"}, memberNames(groups[1].Payload))
	require.Equal(t, []string{"users/alice@example.com"}, memberNames(groups[2].Payload))
}

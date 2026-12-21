//nolint:revive
package utils

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUserMessageFromAccountPreservesPhone(t *testing.T) {
	a := require.New(t)

	got := userMessageFromAccount(&store.AccountMessage{
		Email:         "alice@example.com",
		Name:          "Alice",
		Type:          storepb.PrincipalType_END_USER,
		Phone:         "+8613800000000",
		MemberDeleted: true,
	})

	a.Equal("alice@example.com", got.Email)
	a.Equal("Alice", got.Name)
	a.Equal(storepb.PrincipalType_END_USER, got.Type)
	a.Equal("+8613800000000", got.Phone)
	a.True(got.MemberDeleted)
}

func TestMemberContainsUser(t *testing.T) {
	user := &store.UserMessage{Email: "alice@example.com", Type: storepb.PrincipalType_END_USER}
	for _, tc := range []struct {
		member     string
		want       bool
		readGroups bool
	}{
		{member: common.AllUsers, want: true},
		{member: "users/alice@example.com", want: true},
		{member: "users/bob@example.com"},
		{member: "serviceAccounts/bot@service.bytebase.com"},
		{member: "groups/dev@example.com", want: true, readGroups: true},
		{member: "groups/other@example.com", readGroups: true},
	} {
		readGroups := false
		got := MemberContainsUser(tc.member, user, func() map[string]bool {
			readGroups = true
			return map[string]bool{"groups/dev@example.com": true}
		})
		require.Equal(t, tc.want, got, tc.member)
		require.Equal(t, tc.readGroups, readGroups, tc.member)
	}
}

func TestGetUserIAMPolicyBindings(t *testing.T) {
	const (
		live       = `request.time < timestamp("2099-01-01T00:00:00Z")`
		expired    = `request.time < timestamp("2000-01-01T00:00:00Z")`
		unparsable = `request.time <`
		scoped     = `resource.database == "instances/i/databases/d"`
		self       = "users/alice@example.com"
		other      = "users/bob@example.com"
		ownGroup   = "groups/dev@example.com"
		otherGroup = "groups/ops@example.com"
	)
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "workspace-a"}, "admin@example.com")
	require.NoError(t, err)
	for email, member := range map[string]string{"dev@example.com": self, "ops@example.com": other} {
		_, err := stores.CreateGroup(ctx, &store.GroupMessage{
			Workspace: "workspace-a",
			Email:     email,
			Payload:   &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: member, Role: storepb.GroupMember_MEMBER}}},
		})
		require.NoError(t, err)
	}
	user := &store.UserMessage{Email: "alice@example.com", Type: storepb.PrincipalType_END_USER}

	policies := []*storepb.IamPolicy{{}, {}}
	var want []*storepb.Binding
	for _, tc := range []struct {
		policy     int
		expression string
		members    []string
		want       bool
	}{
		{0, "", []string{self}, true},
		{0, live, []string{self}, true},
		{0, scoped, []string{self}, true},
		{0, expired, []string{self}, false},
		{0, unparsable, []string{self}, false},
		{0, "", []string{other}, false},
		{0, live, []string{other}, false},
		{0, expired, []string{other}, false},
		{0, unparsable, []string{other}, false},
		{0, live, nil, false},
		{0, live, []string{"serviceAccounts/alice@example.com"}, false},
		{0, live, []string{ownGroup}, true},
		{0, expired, []string{ownGroup}, false},
		{0, unparsable, []string{ownGroup}, false},
		{0, live, []string{otherGroup}, false},
		{0, expired, []string{otherGroup}, false},
		{1, live, []string{common.AllUsers}, true},
		{1, expired, []string{common.AllUsers}, false},
		{1, unparsable, []string{common.AllUsers}, false},
		{1, live, []string{other, otherGroup, ownGroup, self}, true},
		{1, "", []string{self}, true},
	} {
		binding := &storepb.Binding{Role: "roles/dev", Members: tc.members, Condition: &expr.Expr{Expression: tc.expression}}
		policies[tc.policy].Bindings = append(policies[tc.policy].Bindings, binding)
		if tc.want {
			want = append(want, binding)
		}
	}

	got := GetUserIAMPolicyBindings(ctx, stores, "workspace-a", user, policies...)
	require.Len(t, got, len(want))
	for i := range want {
		require.Same(t, want[i], got[i], "binding %d is %v", i, got[i])
	}
}

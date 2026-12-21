//nolint:revive
package utils

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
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

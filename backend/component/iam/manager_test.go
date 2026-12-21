package iam

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCheck(t *testing.T) {
	testUser := &store.UserMessage{
		ID:    123,
		Email: "test@example.com",
		Type:  storepb.PrincipalType_END_USER,
	}

	rolePermissions := make(map[string]map[permission.Permission]bool)
	for _, role := range store.PredefinedRoles {
		rolePermissions[common.FormatRole(role.ResourceID)] = role.Permissions
	}
	getPermissions := func(role string) map[permission.Permission]bool {
		return rolePermissions[role]
	}

	tests := []struct {
		permission permission.Permission
		policy     *storepb.IamPolicy
		userGroups map[string]bool
		want       bool
	}{
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceMember",
						Members: []string{"users/test@example.com"},
					},
				},
			},
			want: false,
		},
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceAdmin",
						Members: []string{"users/test@example.com"},
					},
				},
			},
			want: true,
		},
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceAdmin",
						Members: []string{"users/other@example.com"},
					},
				},
			},
			want: false,
		},
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceAdmin",
						Members: []string{"users/other@example.com", common.AllUsers},
					},
				},
			},
			want: true,
		},
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceAdmin",
						Members: []string{"groups/eng@bytebase.com"},
					},
				},
			},
			userGroups: map[string]bool{"groups/eng@bytebase.com": true},
			want:       true,
		},
		{
			permission: permission.InstancesCreate,
			policy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role:    "roles/workspaceAdmin",
						Members: []string{"groups/eng@bytebase.com"},
					},
				},
			},
			userGroups: map[string]bool{"groups/other@bytebase.com": true},
			want:       false,
		}}

	for i, test := range tests {
		getUserGroups := func() map[string]bool { return test.userGroups }
		got := check(testUser, test.permission, test.policy, getPermissions, getUserGroups, false, false /* projectWideOnly */)
		if got != test.want {
			require.Equal(t, test.want, got, i)
		}
	}
}

func TestCheckProjectWideOnlySkipsResourceScopedBindings(t *testing.T) {
	testUser := &store.UserMessage{
		ID:    123,
		Email: "test@example.com",
		Type:  storepb.PrincipalType_END_USER,
	}

	rolePermissions := make(map[string]map[permission.Permission]bool)
	for _, role := range store.PredefinedRoles {
		rolePermissions[common.FormatRole(role.ResourceID)] = role.Permissions
	}
	getPermissions := func(role string) map[permission.Permission]bool {
		return rolePermissions[role]
	}
	getUserGroups := func() map[string]bool { return nil }

	policyWithCondition := func(expression string) *storepb.IamPolicy {
		binding := &storepb.Binding{
			Role:    "roles/projectOwner",
			Members: []string{"users/test@example.com"},
		}
		if expression != "" {
			binding.Condition = &expr.Expr{Expression: expression}
		}
		return &storepb.IamPolicy{Bindings: []*storepb.Binding{binding}}
	}

	testCases := []struct {
		name       string
		expression string
		// A resource-scoped grant must confer nothing project-wide, while the
		// generic check keeps honoring it.
		wantProjectWide bool
		wantGeneric     bool
	}{
		{name: "no condition", expression: "", wantProjectWide: true, wantGeneric: true},
		{
			name:            "expiry only",
			expression:      `request.time < timestamp("2099-01-01T00:00:00Z")`,
			wantProjectWide: true,
			wantGeneric:     true,
		},
		{
			name:            "database scoped",
			expression:      `resource.database == "instances/i/databases/d"`,
			wantProjectWide: false,
			wantGeneric:     true,
		},
		{
			name:            "environment scoped with expiry",
			expression:      `resource.environment_id == "prod" && request.time < timestamp("2099-01-01T00:00:00Z")`,
			wantProjectWide: false,
			wantGeneric:     true,
		},
		{
			name:            "expired",
			expression:      `request.time < timestamp("2000-01-01T00:00:00Z")`,
			wantProjectWide: false,
			wantGeneric:     false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			policy := policyWithCondition(tc.expression)
			require.Equal(t, tc.wantProjectWide,
				check(testUser, permission.SavedQueriesGet, policy, getPermissions, getUserGroups, false, true /* projectWideOnly */))
			require.Equal(t, tc.wantGeneric,
				check(testUser, permission.SavedQueriesGet, policy, getPermissions, getUserGroups, false, false /* projectWideOnly */))
		})
	}
}

func TestCheckConditionalBindings(t *testing.T) {
	const (
		live       = `request.time < timestamp("2099-01-01T00:00:00Z")`
		expired    = `request.time < timestamp("2000-01-01T00:00:00Z")`
		unparsable = `request.time <`
	)
	testUser := &store.UserMessage{Email: "test@example.com", Type: storepb.PrincipalType_END_USER}
	getPermissions := func(string) map[permission.Permission]bool {
		return map[permission.Permission]bool{permission.ProjectsGet: true}
	}
	getUserGroups := func() map[string]bool { return map[string]bool{"groups/eng@example.com": true} }

	for _, tc := range []struct {
		member       string
		conditions   []string
		skipAllUsers bool
		want         bool
	}{
		{member: "users/test@example.com", conditions: []string{live}, want: true},
		{member: "users/test@example.com", conditions: []string{expired}},
		{member: "users/test@example.com", conditions: []string{unparsable}},
		{member: "users/test@example.com", conditions: []string{unparsable, expired, live}, want: true},
		{member: "users/other@example.com", conditions: []string{live}},
		{member: "groups/eng@example.com", conditions: []string{live}, want: true},
		{member: "groups/eng@example.com", conditions: []string{expired}},
		{member: common.AllUsers, conditions: []string{live}, want: true},
		{member: common.AllUsers, conditions: []string{live}, skipAllUsers: true},
		{member: common.AllUsers, conditions: []string{expired}},
	} {
		policy := &storepb.IamPolicy{}
		for _, condition := range tc.conditions {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{
				Members:   []string{tc.member},
				Condition: &expr.Expr{Expression: condition},
			})
		}
		got := check(testUser, permission.ProjectsGet, policy, getPermissions, getUserGroups, tc.skipAllUsers, false /* projectWideOnly */)
		require.Equal(t, tc.want, got, "%+v", tc)
	}
}

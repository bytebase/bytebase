//nolint:revive
package utils

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	pkgerrors "github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// ValidateIAMBinding checks if the binding's condition expression is still valid (e.g., not expired).
func ValidateIAMBinding(binding *storepb.Binding) bool {
	ok, err := common.EvalBindingCondition(binding.Condition.GetExpression(), time.Now())
	if err != nil {
		slog.Error("failed to eval binding condition", slog.String("expression", binding.Condition.GetExpression()), log.BBError(err))
		return false
	}
	return ok
}

func FormatGroupName(group *store.GroupMessage) string {
	if group.Email != "" {
		return common.FormatGroupEmail(group.Email)
	}
	return common.FormatGroupEmail(group.ID)
}

// GetUsersByRoleInIAMPolicy returns the users bound to the role in the
// policies. A failed lookup is logged and its member skipped; a caller whose
// decision changes with a missing user uses UsersByRoleInIAMPolicy.
func GetUsersByRoleInIAMPolicy(
	ctx context.Context,
	stores *store.Store,
	workspace string,
	role string,
	allowAllUsers bool,
	policies ...*storepb.IamPolicy,
) []*store.UserMessage {
	users, err := UsersByRoleInIAMPolicy(ctx, stores, workspace, role, allowAllUsers, policies...)
	if err != nil {
		slog.Error("failed to resolve every user bound to the role", slog.String("role", role), log.BBError(err))
	}
	return users
}

// UsersByRoleInIAMPolicy returns the users bound to the role in the policies,
// and the failed lookups joined into one error. The users that resolved are
// returned either way.
func UsersByRoleInIAMPolicy(
	ctx context.Context,
	stores *store.Store,
	workspace string,
	role string,
	allowAllUsers bool,
	policies ...*storepb.IamPolicy,
) ([]*store.UserMessage, error) {
	roleFullName := role
	if !strings.HasPrefix(role, common.RolePrefix) {
		roleFullName = common.FormatRole(role)
	}
	var users []*store.UserMessage
	var failures []error

	seen := map[string]bool{}
	var members []string
	for _, policy := range policies {
		for _, binding := range policy.Bindings {
			if binding.Role != roleFullName {
				continue
			}

			if !ValidateIAMBinding(binding) {
				continue
			}

			for _, member := range binding.Members {
				if member == common.AllUsers && allowAllUsers {
					// TODO(d): make it more efficient.
					allUsers, err := stores.ListUsers(ctx, &store.FindUserMessage{
						ShowDeleted: false,
					})
					if err != nil {
						failures = append(failures, pkgerrors.Wrapf(err, "failed to list all users for role %s", role))
						continue
					}
					return allUsers, nil
				}
				members = append(members, member)
			}
		}
	}
	userMessages, err := usersByMembers(ctx, stores, workspace, members)
	if err != nil {
		failures = append(failures, err)
	}
	for _, user := range userMessages {
		if !seen[user.Email] {
			seen[user.Email] = true
			users = append(users, user)
		}
	}

	return users, errors.Join(failures...)
}

// GetUsersByMembers gets the users of the members, which are in users/{email},
// serviceAccounts/{email}, workloadIdentities/{email}, or groups/{email} format.
// A failed lookup is logged and skipped.
func GetUsersByMembers(ctx context.Context, stores *store.Store, workspace string, members []string) []*store.UserMessage {
	users, err := usersByMembers(ctx, stores, workspace, members)
	if err != nil {
		slog.Error("failed to resolve every user of the members", log.BBError(err))
	}
	return users
}

// usersByMembers reads the groups, then the end users of all the members, in one
// query each. The users that resolved are returned even with an error.
func usersByMembers(ctx context.Context, stores *store.Store, workspace string, members []string) ([]*store.UserMessage, error) {
	var users []*store.UserMessage
	var failures []error
	var userMembers, groupNames []string
	for _, member := range common.Uniq(members) {
		prefix := ""
		switch {
		case strings.HasPrefix(member, common.UserNamePrefix):
			userMembers = append(userMembers, member)
			continue
		case strings.HasPrefix(member, common.GroupPrefix):
			groupNames = append(groupNames, member)
			continue
		case strings.HasPrefix(member, common.ServiceAccountNamePrefix):
			prefix = common.ServiceAccountNamePrefix
		case strings.HasPrefix(member, common.WorkloadIdentityNamePrefix):
			prefix = common.WorkloadIdentityNamePrefix
		default:
			continue
		}
		user, err := userByIdentifier(ctx, stores, member, prefix)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		// The permission check matches a member by its typed name
		// (GetUserIAMPolicyBindings), so an account of another type that shares the
		// email is not this member.
		if user != nil && formatMemberNameByType(user) == member {
			users = append(users, user)
		}
	}

	groups, err := stores.BatchGetGroupsByName(ctx, workspace, groupNames)
	if err != nil {
		failures = append(failures, pkgerrors.Wrap(err, "failed to get groups"))
	}
	for _, name := range groupNames {
		group := groups[name]
		if group == nil {
			slog.Error("cannot found group", slog.String("group", name))
			continue
		}
		for _, groupMember := range group.Payload.Members {
			userMembers = append(userMembers, groupMember.Member)
		}
	}
	endUsers, err := usersByUserMembers(ctx, stores, common.Uniq(userMembers))
	if err != nil {
		failures = append(failures, err)
	}
	return append(users, endUsers...), errors.Join(failures...)
}

// usersByUserMembers gets the end users that users/{email} members name, with
// one query for all of them. A member that names no end user is skipped, and
// the users that resolved are returned even with an error.
func usersByUserMembers(ctx context.Context, stores *store.Store, members []string) ([]*store.UserMessage, error) {
	var emails []string
	var failures []error
	for _, member := range members {
		email, err := common.GetUserEmail(member)
		if err != nil {
			failures = append(failures, pkgerrors.Wrapf(err, "failed to parse email from identifier %s", member))
			continue
		}
		emails = append(emails, email)
	}
	found, err := stores.BatchGetUsersByEmails(ctx, "" /* workspace */, emails)
	if err != nil {
		failures = append(failures, pkgerrors.Wrap(err, "failed to get users"))
	}
	userByMember := map[string]*store.UserMessage{}
	for _, user := range found {
		userByMember[formatMemberNameByType(user)] = user
	}
	// The lookup ignores case, but the permission check matches a member by its
	// exact name.
	var users []*store.UserMessage
	for _, member := range members {
		if user, ok := userByMember[member]; ok {
			users = append(users, user)
		}
	}
	return users, errors.Join(failures...)
}

// userByIdentifier gets the user an identifier in {prefix}{email} format names,
// where prefix is users/, serviceAccounts/ or workloadIdentities/. A principal
// that does not exist is nil with no error.
func userByIdentifier(ctx context.Context, stores *store.Store, identifier, prefix string) (*store.UserMessage, error) {
	var email string
	var err error
	switch prefix {
	case common.ServiceAccountNamePrefix:
		email, err = common.GetServiceAccountEmail(identifier)
	case common.WorkloadIdentityNamePrefix:
		email, err = common.GetWorkloadIdentityEmail(identifier)
	default:
		email, err = common.GetUserEmail(identifier)
	}
	if err != nil {
		return nil, pkgerrors.Wrapf(err, "failed to parse email from identifier %s", identifier)
	}
	account, err := stores.GetAccountByEmail(ctx, email)
	if err != nil {
		return nil, pkgerrors.Wrapf(err, "failed to get principal %s", identifier)
	}
	if account == nil {
		return nil, nil
	}
	return userMessageFromAccount(account), nil
}

func userMessageFromAccount(account *store.AccountMessage) *store.UserMessage {
	return &store.UserMessage{
		Email:         account.Email,
		Name:          account.Name,
		Type:          account.Type,
		Phone:         account.Phone,
		MemberDeleted: account.MemberDeleted,
	}
}

// GetUserIAMPolicyBindings return the valid bindings for the user.
func GetUserIAMPolicyBindings(ctx context.Context, stores *store.Store, workspace string, user *store.UserMessage, policies ...*storepb.IamPolicy) []*storepb.Binding {
	userBindings := NewUserBindingsGetter(ctx, stores, workspace, user)
	var bindings []*storepb.Binding
	for _, policy := range policies {
		bindings = append(bindings, userBindings(policy)...)
	}
	return bindings
}

// NewUserBindingsGetter returns a function that returns the user's valid bindings
// in one policy. It looks up the user's groups once, however many policies it is
// called with.
func NewUserBindingsGetter(ctx context.Context, stores *store.Store, workspace string, user *store.UserMessage) func(policy *storepb.IamPolicy) []*storepb.Binding {
	userMemberName := formatMemberNameByType(user)
	getUserGroups := sync.OnceValue(func() map[string]bool {
		groupNames, err := stores.GetMemberGroupNames(ctx, workspace, userMemberName)
		if err != nil {
			slog.Error("failed to get the groups of the user", slog.String("user", userMemberName), log.BBError(err))
		}
		return groupNames
	})
	includesUser := func(member string) bool {
		return member == common.AllUsers || member == userMemberName ||
			strings.HasPrefix(member, common.GroupPrefix) && getUserGroups()[member]
	}

	return func(policy *storepb.IamPolicy) []*storepb.Binding {
		var bindings []*storepb.Binding
		for _, binding := range policy.GetBindings() {
			// Compiling a condition costs far more than the membership check, so
			// only the user's own bindings pay for it.
			if slices.ContainsFunc(binding.Members, includesUser) && ValidateIAMBinding(binding) {
				bindings = append(bindings, binding)
			}
		}
		return bindings
	}
}

// MemberContainsUser checks if a member (user, service account, workload identity, or group) contains the specified user.
// The member should be in users/{email}, serviceAccounts/{email}, workloadIdentities/{email}, or groups/{email} format.
// getUserGroups returns the names of the user's groups. It is called only for a group member.
func MemberContainsUser(member string, user *store.UserMessage, getUserGroups func() map[string]bool) bool {
	if member == common.AllUsers {
		return true
	}

	// Check if member is a user
	if strings.HasPrefix(member, common.UserNamePrefix) {
		memberEmail, err := common.GetUserEmail(member)
		if err != nil {
			slog.Error("failed to parse user email", slog.String("member", member), log.BBError(err))
			return false
		}
		return memberEmail == user.Email
	}

	// Check if member is a service account
	if strings.HasPrefix(member, common.ServiceAccountNamePrefix) {
		memberEmail, err := common.GetServiceAccountEmail(member)
		if err != nil {
			slog.Error("failed to parse service account email", slog.String("member", member), log.BBError(err))
			return false
		}
		return memberEmail == user.Email
	}

	// Check if member is a workload identity
	if strings.HasPrefix(member, common.WorkloadIdentityNamePrefix) {
		memberEmail, err := common.GetWorkloadIdentityEmail(member)
		if err != nil {
			slog.Error("failed to parse workload identity email", slog.String("member", member), log.BBError(err))
			return false
		}
		return memberEmail == user.Email
	}

	// Check if member is a group
	return strings.HasPrefix(member, common.GroupPrefix) && getUserGroups()[member]
}

// GetUserRolesInIamPolicy returns the `uniq`ed roles of a user, including workspace roles and the roles in the projects.
// the condition of role binding is respected and evaluated with request.time=time.Now().
// the returned role name should in the roles/{id} format.
func GetUserRolesInIamPolicy(ctx context.Context, stores *store.Store, workspace string, user *store.UserMessage, policies ...*storepb.IamPolicy) []string {
	var roles []string

	for _, binding := range GetUserIAMPolicyBindings(ctx, stores, workspace, user, policies...) {
		roles = append(roles, binding.Role)
	}
	roles = common.Uniq(roles)

	return roles
}

// See GetUserRoles. The returned map key format is roles/{role}.
func GetUserFormattedRolesMap(ctx context.Context, stores *store.Store, workspace string, user *store.UserMessage, projectPolicies ...*storepb.IamPolicy) map[string]bool {
	roles := GetUserRolesInIamPolicy(ctx, stores, workspace, user, projectPolicies...)

	rolesMap := make(map[string]bool)
	for _, role := range roles {
		rolesMap[role] = true
	}
	return rolesMap
}

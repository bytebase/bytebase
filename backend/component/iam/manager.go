package iam

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

type Manager struct {
	store *store.Store
	saas  bool
}

func NewManager(store *store.Store, saas bool) *Manager {
	return &Manager{store: store, saas: saas}
}

// Check if the user has permission on the resource hierarchy.
// CEL on the binding is not considered.
// When multiple projects are specified, the user should have permission on every projects.
func (m *Manager) CheckPermission(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string, projectIDs ...string) (bool, error) {
	return m.doCheckPermission(ctx, p, user, workspaceID, false /* projectWideOnly */, projectIDs...)
}

// CheckProjectWidePermission is CheckPermission for permissions that a
// resource-scoped grant must not confer. A binding whose condition narrows to
// specific databases, schemas, tables, or environments is skipped entirely,
// so a data-slice grant cannot widen into a project-wide surface. Expiry is
// unaffected: ValidateIAMBinding already drops bindings whose time window has
// closed.
func (m *Manager) CheckProjectWidePermission(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string, projectIDs ...string) (bool, error) {
	return m.doCheckPermission(ctx, p, user, workspaceID, true /* projectWideOnly */, projectIDs...)
}

// GetProjectsWithPermission returns the set of the given projects in which
// CheckPermission would grant the user the permission. It reads all the project
// policies in one query. The caller passes projects that exist in the workspace;
// unlike CheckPermission, it does not report an unknown one as an error.
func (m *Manager) GetProjectsWithPermission(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string, projectIDs []string) (map[string]bool, error) {
	granted := make(map[string]bool, len(projectIDs))
	workspaceGranted, err := m.CheckPermission(ctx, p, user, workspaceID)
	if err != nil {
		return nil, err
	}
	if workspaceGranted {
		for _, projectID := range projectIDs {
			granted[projectID] = true
		}
		return granted, nil
	}

	policies, err := m.store.ListProjectIamPolicies(ctx, workspaceID, projectIDs)
	if err != nil {
		return nil, err
	}
	policyGrants := m.newPolicyChecker(ctx, p, user, workspaceID)
	for projectID, policy := range policies {
		granted[projectID] = policyGrants(policy, false /* skipAllUsers */, false /* projectWideOnly */)
	}
	return granted, nil
}

func (m *Manager) doCheckPermission(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string, projectWideOnly bool, projectIDs ...string) (bool, error) {
	policyMessage, err := m.store.GetWorkspaceIamPolicy(ctx, workspaceID)
	if err != nil {
		return false, err
	}
	policyGrants := m.newPolicyChecker(ctx, p, user, workspaceID)
	// In SaaS mode, skip allUsers for workspace-level IAM (members must be explicit).
	if policyGrants(policyMessage.Policy, m.saas, projectWideOnly) {
		return true, nil
	}

	// Without a project, only the workspace policy can grant.
	if len(projectIDs) == 0 {
		return false, nil
	}
	projects, err := m.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceIDs: projectIDs, ShowDeleted: true})
	if err != nil {
		return false, err
	}
	exists := make(map[string]bool, len(projects))
	for _, project := range projects {
		exists[project.ResourceID] = true
	}
	policies, err := m.store.ListProjectIamPolicies(ctx, workspaceID, projectIDs)
	if err != nil {
		return false, err
	}
	for _, projectID := range projectIDs {
		if !exists[projectID] {
			return false, errors.Errorf("project %q not found", projectID)
		}
		// Project-level: allUsers means "all workspace members", which is safe.
		if !policyGrants(policies[projectID], false /* skipAllUsers */, projectWideOnly) {
			return false, nil
		}
	}
	return true, nil
}

// newPolicyChecker returns a function that reports whether one policy grants the
// user the permission. A role or group that cannot be looked up grants nothing.
// It looks up the user's groups and each role once, however many policies it checks.
func (m *Manager) newPolicyChecker(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string) func(policy *storepb.IamPolicy, skipAllUsers bool, projectWideOnly bool) bool {
	rolePermissions := map[string]map[permission.Permission]bool{}
	getPermissions := func(role string) map[permission.Permission]bool {
		perms, ok := rolePermissions[role]
		if !ok {
			perms, _ = m.GetPermissions(ctx, workspaceID, role)
			rolePermissions[role] = perms
		}
		return perms
	}
	getUserGroups := sync.OnceValue(func() map[string]bool {
		groupNames, _ := m.store.GetMemberGroupNames(ctx, workspaceID, formatUserNameByType(user))
		return groupNames
	})
	return func(policy *storepb.IamPolicy, skipAllUsers bool, projectWideOnly bool) bool {
		return check(user, p, policy, getPermissions, getUserGroups, skipAllUsers, projectWideOnly)
	}
}

// GetPermissions returns all permissions for the given role.
// Role format is roles/{role}. The caller must not modify the result.
func (m *Manager) GetPermissions(ctx context.Context, workspaceID string, roleName string) (map[permission.Permission]bool, error) {
	resourceID := strings.TrimPrefix(roleName, "roles/")
	role, err := m.store.GetRole(ctx, &store.FindRoleMessage{Workspace: workspaceID, ResourceID: &resourceID})
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, nil
	}
	return role.Permissions, nil
}

func check(user *store.UserMessage, p permission.Permission, policy *storepb.IamPolicy, getPermissions func(role string) map[permission.Permission]bool, getUserGroups func() map[string]bool, skipAllUsers bool, projectWideOnly bool) bool {
	userName := formatUserNameByType(user)
	includesUser := func(member string) bool {
		if member == common.AllUsers {
			return !skipAllUsers
		}
		if strings.HasPrefix(member, common.GroupPrefix) {
			return getUserGroups()[member]
		}
		return member == userName
	}

	for _, binding := range policy.GetBindings() {
		if !getPermissions(binding.GetRole())[p] {
			continue
		}
		if !slices.ContainsFunc(binding.GetMembers(), includesUser) {
			continue
		}
		// Compiling a condition is expensive, so check it last.
		if !utils.ValidateIAMBinding(binding) {
			continue
		}
		if projectWideOnly {
			scoped, err := conditionScopesResources(binding.Condition.GetExpression())
			if err != nil {
				// An unparsable condition is not a grant.
				slog.Error("failed to inspect binding condition", slog.String("expression", binding.Condition.GetExpression()), log.BBError(err))
				continue
			}
			if scoped {
				continue
			}
		}
		return true
	}
	return false
}

// formatUserNameByType returns the appropriate member name format based on user type.
// For regular users: users/{email}
// For service accounts: serviceAccounts/{email}
// For workload identities: workloadIdentities/{email}
func formatUserNameByType(user *store.UserMessage) string {
	return common.FormatPrincipalMember(user.Email, user.Type)
}

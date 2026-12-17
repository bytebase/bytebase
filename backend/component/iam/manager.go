package iam

import (
	"context"
	"log/slog"
	"maps"
	"strings"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

type Manager struct {
	store          *store.Store
	licenseService *enterprise.LicenseService
	saas           bool
}

func NewManager(store *store.Store, licenseService *enterprise.LicenseService, saas bool) (*Manager, error) {
	m := &Manager{
		store:          store,
		licenseService: licenseService,
		saas:           saas,
	}
	return m, nil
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
	getPermissions, getGroupMembers := m.policyLookups(ctx, workspaceID)
	for projectID, policy := range policies {
		if check(user, p, policy, getPermissions, getGroupMembers, false /* skipAllUsers */, false /* projectWideOnly */) {
			granted[projectID] = true
		}
	}
	return granted, nil
}

// policyLookups returns the role and group lookups check needs. A failed lookup
// grants nothing.
func (m *Manager) policyLookups(ctx context.Context, workspaceID string) (func(role string) map[permission.Permission]bool, func(groupName string) map[string]bool) {
	getPermissions := func(role string) map[permission.Permission]bool {
		perms, _ := m.GetPermissions(ctx, workspaceID, role)
		return perms
	}
	getGroupMembers := func(groupName string) map[string]bool {
		members, _ := m.store.GetGroupMembersSnapshot(ctx, workspaceID, groupName)
		return members
	}
	return getPermissions, getGroupMembers
}

func (m *Manager) doCheckPermission(ctx context.Context, p permission.Permission, user *store.UserMessage, workspaceID string, projectWideOnly bool, projectIDs ...string) (bool, error) {
	getPermissions, getGroupMembers := m.policyLookups(ctx, workspaceID)

	policyMessage, err := m.store.GetWorkspaceIamPolicySnapshot(ctx, workspaceID)
	if err != nil {
		return false, err
	}
	// In SaaS mode, skip allUsers for workspace-level IAM (members must be explicit).
	if ok := check(user, p, policyMessage.Policy, getPermissions, getGroupMembers, m.saas, projectWideOnly); ok {
		return true, nil
	}

	if len(projectIDs) > 0 {
		allOK := true
		for _, projectID := range projectIDs {
			project, err := m.store.GetProject(ctx, &store.FindProjectMessage{
				Workspace:   workspaceID,
				ResourceID:  &projectID,
				ShowDeleted: true,
			})
			if err != nil {
				return false, err
			}
			if project == nil {
				return false, errors.Errorf("project %q not found", projectID)
			}
			policyMessage, err := m.store.GetProjectIamPolicySnapshot(ctx, workspaceID, project.ResourceID)
			if err != nil {
				return false, err
			}
			// Project-level: allUsers means "all workspace members", which is safe.
			if ok := check(user, p, policyMessage.Policy, getPermissions, getGroupMembers, false, projectWideOnly); !ok {
				allOK = false
				break
			}
		}
		return allOK, nil
	}
	return false, nil
}

func (m *Manager) ReloadCache(_ context.Context) error {
	m.store.PurgeGroupCaches()
	return nil
}

// GetPermissions returns all permissions for the given role.
// Role format is roles/{role}.
func (m *Manager) GetPermissions(ctx context.Context, workspaceID string, roleName string) (map[permission.Permission]bool, error) {
	resourceID := strings.TrimPrefix(roleName, "roles/")
	role, err := m.store.GetRoleSnapshot(ctx, workspaceID, resourceID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, nil
	}
	return maps.Clone(role.Permissions), nil
}

func (m *Manager) GetUserGroups(ctx context.Context, workspaceID string, email string) ([]string, error) {
	return m.store.GetUserGroupsSnapshot(ctx, workspaceID, common.FormatUserEmail(email))
}

// BatchGetUserGroups returns the groups of each user, keyed by user name "users/{email}".
func (m *Manager) BatchGetUserGroups(ctx context.Context, workspaceID string, userNames []string) (map[string][]string, error) {
	return m.store.BatchGetUserGroupsSnapshot(ctx, workspaceID, userNames)
}

func check(user *store.UserMessage, p permission.Permission, policy *storepb.IamPolicy, getPermissions func(role string) map[permission.Permission]bool, getGroupMembers func(groupName string) map[string]bool, skipAllUsers bool, projectWideOnly bool) bool {
	userName := formatUserNameByType(user)

	for _, binding := range policy.GetBindings() {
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
		permissions := getPermissions(binding.GetRole())
		if permissions == nil {
			continue
		}
		if !permissions[p] {
			continue
		}
		for _, member := range binding.GetMembers() {
			if member == common.AllUsers && !skipAllUsers {
				return true
			}
			if member == userName {
				return true
			}
			if strings.HasPrefix(member, common.GroupPrefix) {
				if members := getGroupMembers(member); members != nil {
					if members[userName] {
						return true
					}
				}
			}
		}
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

// Package recovery implements self-hosted workspace recovery operations.
package recovery

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

const (
	enablePasswordSigninAuditMethod = "/bytebase.cli.Recovery/EnablePasswordSignin"
	resetUserPasswordAuditMethod    = "/bytebase.cli.Recovery/ResetUserPassword"
	addUserToWorkspaceAuditMethod   = "/bytebase.cli.Recovery/AddUserToWorkspace"
)

// Service performs self-hosted recovery operations against the metadata store.
// An action that stored what was asked for and then failed a later step, such
// as the audit record or clearing the lockout, returns its result together
// with the error.
type Service struct {
	store *store.Store
}

// EnablePasswordSigninResult describes an existing-administrator recovery.
type EnablePasswordSigninResult struct {
	WorkspaceID      string
	UsableAdminCount int
}

// ResetUserPasswordRequest describes a user password reset.
type ResetUserPasswordRequest struct {
	WorkspaceID string
	Email       string
	Password    []byte
}

// ResetUserPasswordResult describes a user password reset.
type ResetUserPasswordResult struct {
	WorkspaceID string
	Email       string
	Changed     bool
}

// Role describes a role available for workspace recovery.
type Role struct {
	Name  string
	Title string
}

// AddUserToWorkspaceRequest describes an IAM membership recovery.
type AddUserToWorkspaceRequest struct {
	WorkspaceID string
	Email       string
	Role        string
}

// AddUserToWorkspaceResult describes an IAM membership recovery.
type AddUserToWorkspaceResult struct {
	WorkspaceID string
	Email       string
	Role        string
	Changed     bool
}

// NewService creates a recovery service.
func NewService(stores *store.Store) *Service {
	return &Service{store: stores}
}

// GetWorkspaceID returns the only active workspace resource ID.
func (s *Service) GetWorkspaceID(ctx context.Context) (string, error) {
	count, err := s.store.CountWorkspaces(ctx)
	if err != nil {
		return "", errors.Wrap(err, "failed to count workspaces")
	}
	if count != 1 {
		return "", errors.Errorf("found %d workspaces; recovery requires exactly one workspace", count)
	}
	return s.store.GetWorkspaceID(ctx)
}

// EnablePasswordSignin enables password sign-in when the workspace already has
// an effective, active end-user administrator with a password credential.
func (s *Service) EnablePasswordSignin(ctx context.Context, workspaceID string) (*EnablePasswordSigninResult, error) {
	if err := s.requireWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}

	policy, err := s.store.GetWorkspaceIamPolicy(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace IAM policy")
	}
	effectiveAdmins := utils.GetUsersByRoleInIAMPolicy(
		ctx,
		s.store,
		workspaceID,
		store.WorkspaceAdminRole,
		true,
		policy.Policy,
	)
	var adminEmails []string
	for _, effectiveAdmin := range effectiveAdmins {
		if effectiveAdmin.Type == storepb.PrincipalType_END_USER {
			adminEmails = append(adminEmails, effectiveAdmin.Email)
		}
	}
	admins, err := s.store.BatchGetUsersByEmails(ctx, "" /* workspace */, adminEmails)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load effective administrators")
	}
	usableAdminCount := 0
	for _, admin := range admins {
		if !admin.MemberDeleted && admin.PasswordHash != "" {
			usableAdminCount++
		}
	}
	if usableAdminCount == 0 {
		return nil, errors.New("no usable workspace administrator has an active end-user identity with a password credential")
	}
	auditRequest, err := json.Marshal(struct {
		Workspace string `json:"workspace"`
	}{
		Workspace: common.FormatWorkspace(workspaceID),
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal recovery audit request")
	}

	if _, err := s.store.UpdateSettingAtomic(
		ctx,
		workspaceID,
		storepb.SettingName_WORKSPACE_PROFILE,
		func(current proto.Message) (proto.Message, error) {
			profile, ok := current.(*storepb.WorkspaceProfileSetting)
			if !ok {
				return nil, errors.New("workspace profile setting has an unexpected type")
			}
			profile.DisallowPasswordSignin = false
			return profile, nil
		},
		nil,
	); err != nil {
		return nil, errors.Wrap(err, "failed to enable password sign-in")
	}

	result := &EnablePasswordSigninResult{
		WorkspaceID:      workspaceID,
		UsableAdminCount: usableAdminCount,
	}
	if err := s.createAuditLog(ctx, workspaceID, enablePasswordSigninAuditMethod, string(auditRequest)); err != nil {
		return result, errors.Wrap(err, "password sign-in was enabled, but failed to create the recovery audit log")
	}
	return result, nil
}

// GetPasswordRestriction returns the workspace password restriction.
func (s *Service) GetPasswordRestriction(ctx context.Context, workspaceID string) (*storepb.WorkspaceProfileSetting_PasswordRestriction, error) {
	if err := s.requireWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}
	profile, err := s.store.GetWorkspaceProfileSetting(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace profile setting")
	}
	return profile.PasswordRestriction, nil
}

// IsUserInWorkspace reports whether the user has effective workspace membership.
func (s *Service) IsUserInWorkspace(ctx context.Context, workspaceID, email string) (bool, error) {
	if err := s.requireWorkspace(ctx, workspaceID); err != nil {
		return false, err
	}
	email, err := ParseEmail(email)
	if err != nil {
		return false, err
	}
	workspace, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
		WorkspaceID:    &workspaceID,
		Email:          email,
		IncludeAllUser: true,
	})
	if err != nil {
		return false, errors.Wrap(err, "failed to verify workspace membership")
	}
	return workspace != nil, nil
}

// ListRoles lists roles available for workspace membership recovery.
func (s *Service) ListRoles(ctx context.Context, workspaceID string) ([]*Role, error) {
	if err := s.requireWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}

	roleMessages, err := s.store.ListRoles(ctx, &store.FindRoleMessage{Workspace: workspaceID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list workspace roles")
	}
	roles := make([]*Role, 0, len(roleMessages))
	for _, role := range roleMessages {
		roles = append(roles, &Role{Name: common.FormatRole(role.ResourceID), Title: role.Name})
	}
	priority := map[string]int{
		common.FormatRole(store.WorkspaceAdminRole):  0,
		common.FormatRole(store.WorkspaceDBARole):    1,
		common.FormatRole(store.WorkspaceMemberRole): 2,
	}
	slices.SortFunc(roles, func(left, right *Role) int {
		leftPriority, leftPreferred := priority[left.Name]
		rightPriority, rightPreferred := priority[right.Name]
		if leftPreferred != rightPreferred {
			if leftPreferred {
				return -1
			}
			return 1
		}
		if leftPreferred && leftPriority != rightPriority {
			return leftPriority - rightPriority
		}
		leftTitle := strings.ToLower(left.Title)
		rightTitle := strings.ToLower(right.Title)
		if leftTitle != rightTitle {
			return strings.Compare(leftTitle, rightTitle)
		}
		return strings.Compare(left.Name, right.Name)
	})
	return roles, nil
}

// AddUserToWorkspace assigns one direct role to an existing, active end user.
func (s *Service) AddUserToWorkspace(ctx context.Context, request AddUserToWorkspaceRequest) (*AddUserToWorkspaceResult, error) {
	if err := s.requireWorkspace(ctx, request.WorkspaceID); err != nil {
		return nil, err
	}

	email, err := ParseEmail(request.Email)
	if err != nil {
		return nil, err
	}
	profile, err := s.store.GetWorkspaceProfileSetting(ctx, request.WorkspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace profile setting")
	}
	if profile.EnforceIdentityDomain && !emailBelongsToDomains(email, profile.Domains) {
		return nil, errDomainNotAllowed
	}
	if _, err := s.getActiveEndUser(ctx, email); err != nil {
		return nil, err
	}

	roleID, err := common.GetRoleID(request.Role)
	if err != nil {
		return nil, errors.Wrap(err, "invalid role")
	}
	role, err := s.store.GetRole(ctx, &store.FindRoleMessage{Workspace: request.WorkspaceID, ResourceID: &roleID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to find role")
	}
	if role == nil {
		return nil, errors.Errorf("role %q does not exist", request.Role)
	}

	member := common.FormatUserEmail(email)
	// Deciding on the locked policy keeps a role that a running server grants
	// this user while recovery runs.
	granted := false
	_, err = s.store.PatchIamPolicy(ctx, request.WorkspaceID, storepb.Policy_WORKSPACE, common.FormatWorkspace(request.WorkspaceID),
		func(policy *storepb.IamPolicy) error {
			if granted = addRoleMember(policy, request.Role, member); !granted {
				return errRoleAlreadyGranted
			}
			return nil
		})
	if err != nil && !errors.Is(err, errRoleAlreadyGranted) {
		return nil, errors.Wrap(err, "failed to add user to workspace IAM policy")
	}
	result := &AddUserToWorkspaceResult{
		WorkspaceID: request.WorkspaceID,
		Email:       email,
		Role:        request.Role,
		Changed:     granted,
	}

	auditRequest, err := json.Marshal(struct {
		Workspace string `json:"workspace"`
		Email     string `json:"email"`
		Role      string `json:"role"`
	}{
		Workspace: common.FormatWorkspace(request.WorkspaceID),
		Email:     email,
		Role:      request.Role,
	})
	if err != nil {
		return result, errors.Wrap(err, "failed to marshal recovery audit request")
	}
	if err := s.createAuditLog(ctx, request.WorkspaceID, addUserToWorkspaceAuditMethod, string(auditRequest)); err != nil {
		if result.Changed {
			return result, errors.Wrap(err, "user was added to the workspace, but failed to create the recovery audit log")
		}
		return result, errors.Wrap(err, "failed to create the recovery audit log")
	}
	return result, nil
}

// ResetUserPassword replaces the password of an existing, active end user and
// clears the user's password-lockout counter so the fresh password works
// immediately (the API-path ResetPassword does the same); no other access
// state changes.
func (s *Service) ResetUserPassword(ctx context.Context, request ResetUserPasswordRequest) (*ResetUserPasswordResult, error) {
	if err := s.requireWorkspace(ctx, request.WorkspaceID); err != nil {
		return nil, err
	}

	email, err := ParseEmail(request.Email)
	if err != nil {
		return nil, err
	}

	profile, err := s.store.GetWorkspaceProfileSetting(ctx, request.WorkspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace profile setting")
	}
	if profile.EnforceIdentityDomain && !emailBelongsToDomains(email, profile.Domains) {
		return nil, errDomainNotAllowed
	}
	if err := common.ValidatePassword(string(request.Password), profile.PasswordRestriction); err != nil {
		return nil, errors.Wrap(err, "password does not satisfy the workspace restriction")
	}

	user, err := s.getActiveEndUser(ctx, email)
	if err != nil {
		return nil, err
	}

	auditRequest, err := json.Marshal(struct {
		Workspace string `json:"workspace"`
		Email     string `json:"email"`
	}{
		Workspace: common.FormatWorkspace(request.WorkspaceID),
		Email:     email,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal recovery audit request")
	}

	result := &ResetUserPasswordResult{WorkspaceID: request.WorkspaceID, Email: email}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), request.Password) != nil {
		passwordHash, err := bcrypt.GenerateFromPassword(request.Password, bcrypt.DefaultCost)
		if err != nil {
			return nil, errors.Wrap(err, "failed to hash user password")
		}
		if _, err := s.store.UpdateUser(ctx, user, &store.UpdateUserMessage{PasswordHash: new(string(passwordHash))}); err != nil {
			return nil, errors.Wrap(err, "failed to reset user password")
		}
		result.Changed = true
	}

	// A lockout the user guessed themselves into must not outlive the reset:
	// without this, the operator hands over a password that Login keeps
	// refusing with ResourceExhausted until the window lapses.
	clearErr := s.store.ClearLoginAttempt(ctx, email, storepb.LoginAttemptKind_PASSWORD)
	// The stored password is audited even when clearing the lockout failed.
	auditErr := s.createAuditLog(ctx, request.WorkspaceID, resetUserPasswordAuditMethod, string(auditRequest))
	if clearErr != nil {
		if result.Changed {
			return result, errors.Wrap(clearErr, "password was reset, but failed to clear the login attempt counter")
		}
		return result, errors.Wrap(clearErr, "failed to clear the login attempt counter")
	}
	if auditErr != nil {
		return result, errors.Wrap(auditErr, "user password reset completed, but failed to create the recovery audit log")
	}
	return result, nil
}

func (s *Service) getActiveEndUser(ctx context.Context, email string) (*store.UserMessage, error) {
	account, err := s.store.GetAccountByEmail(ctx, email)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find user identity")
	}
	if account == nil {
		return nil, errors.New("the user does not exist")
	}
	if account.Type != storepb.PrincipalType_END_USER || account.MemberDeleted {
		return nil, errors.Errorf("user %q is not an active end user", email)
	}
	user, err := s.store.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load user identity")
	}
	if user == nil || user.MemberDeleted {
		return nil, errors.Errorf("user %q is not an active end user", email)
	}
	return user, nil
}

func (s *Service) requireWorkspace(ctx context.Context, workspaceID string) error {
	workspace, err := s.store.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return errors.Wrap(err, "failed to find workspace")
	}
	if workspace == nil {
		return errors.Errorf("workspace %q was not found", workspaceID)
	}
	return nil
}

// ParseEmail returns email canonicalized as sign-in does, so that a reset
// clears the lockout sign-in counted, or an error when it is not an email
// address.
func ParseEmail(email string) (string, error) {
	email = common.NormalizeEmail(email)
	if err := common.ValidateEmail(email); err != nil {
		return "", errors.Wrap(err, "invalid user email")
	}
	return email, nil
}

// errRoleAlreadyGranted ends the IAM write without a change.
var errRoleAlreadyGranted = errors.New("the user already has the role")

// An error names the email only after it matched an account. Until then the
// value can be a password given as the email by mistake, and a password can
// look like an email address, so the checks before the match do not repeat it.
var errDomainNotAllowed = errors.New("the email does not belong to the workspace's allowed domains")

// addRoleMember adds member to the unconditional binding for role, creating
// it when there is none. It reports false when member is already there; a
// conditional binding does not count, because its condition can expire.
func addRoleMember(policy *storepb.IamPolicy, role, member string) bool {
	var target *storepb.Binding
	for _, binding := range policy.Bindings {
		if binding.Role != role || binding.GetCondition().GetExpression() != "" {
			continue
		}
		if slices.Contains(binding.Members, member) {
			return false
		}
		if target == nil {
			target = binding
		}
	}
	if target == nil {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{member}})
		return true
	}
	target.Members = append(target.Members, member)
	return true
}

func emailBelongsToDomains(email string, domains []string) bool {
	if len(domains) == 0 {
		return true
	}
	for _, domain := range domains {
		if strings.HasSuffix(email, "@"+strings.ToLower(domain)) {
			return true
		}
	}
	return false
}

func (s *Service) createAuditLog(ctx context.Context, workspaceID, method, request string) error {
	workspace := common.FormatWorkspace(workspaceID)
	return s.store.CreateAuditLog(context.WithoutCancel(ctx), workspaceID, &storepb.AuditLog{
		Parent:   workspace,
		Method:   method,
		Resource: workspace,
		Severity: storepb.AuditLog_WARNING,
		Request:  request,
		Status:   &statuspb.Status{},
	})
}

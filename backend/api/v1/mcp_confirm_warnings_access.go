package v1

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
	"github.com/bytebase/bytebase/backend/store"
)

const mcpOwnAccessWarning = "You lose access to this workspace, and this connection stops."

func warnProjectMembers(ctx context.Context, b *mcpFormBuilder, r *v1pb.SetIamPolicyRequest) error {
	stored, err := fetchStored(ctx, b.projects.GetIamPolicy, &v1pb.GetIamPolicyRequest{Resource: r.GetResource()})
	if err != nil {
		return err
	}
	return b.warnDataChanges(ctx, r.GetPolicy(), stored)
}

func warnWorkspaceMembers(ctx context.Context, b *mcpFormBuilder, r *v1pb.SetIamPolicyRequest) error {
	stored, err := fetchStored(ctx, b.workspaces.GetIamPolicy, &v1pb.GetIamPolicyRequest{Resource: r.GetResource()})
	if err != nil {
		return err
	}
	if err := b.warnDataChanges(ctx, r.GetPolicy(), stored); err != nil {
		return err
	}
	var after []string
	for _, binding := range r.GetPolicy().GetBindings() {
		if !stillHolds(common.EvalBindingCondition, binding.GetCondition()) {
			continue
		}
		for _, member := range binding.GetMembers() {
			stored, err := convertToStoreIamPolicyMember(member)
			if err != nil {
				return err
			}
			after = append(after, stored)
		}
	}
	return b.warnOwnAccess(ctx, after, nil, nil)
}

// warnDataChanges says where the roles policy adds let people change data in
// SQL Editor. With no environment condition that is everywhere.
func (b *mcpFormBuilder) warnDataChanges(ctx context.Context, policy, stored *v1pb.IamPolicy) error {
	held := map[string][]string{}
	for _, binding := range stored.GetBindings() {
		key := binding.GetRole() + "\n" + binding.GetCondition().GetExpression()
		held[key] = append(held[key], binding.GetMembers()...)
	}
	var added []*iam.RoleGrant
	for _, binding := range policy.GetBindings() {
		expression := binding.GetCondition().GetExpression()
		if len(missingFrom(binding.GetMembers(), held[binding.GetRole()+"\n"+expression])) > 0 {
			added = append(added, &iam.RoleGrant{Role: binding.GetRole(), Condition: expression})
		}
	}
	warning, err := b.projects.iamManager.DataChangeWarning(ctx, common.GetWorkspaceIDFromContext(ctx), added...)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if warning != "" {
		b.lead("%s", warning)
	}
	return nil
}

// warnOwnAccess warns when none of members, as the store names them, includes
// the signed-in user. The group known by the names in changed holds
// changedMembers in place of its stored members.
func (b *mcpFormBuilder) warnOwnAccess(ctx context.Context, members, changed, changedMembers []string) error {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil
	}
	self := common.FormatPrincipalMember(user.Email, user.Type)
	var groupNames []string
	for _, member := range members {
		if member == self || (member == common.AllUsers && !b.profile.SaaS) {
			return nil
		}
		if slices.Contains(changed, member) && slices.Contains(changedMembers, self) {
			return nil
		}
		if !slices.Contains(changed, member) && strings.HasPrefix(member, common.GroupPrefix) {
			groupNames = append(groupNames, member)
		}
	}
	groups, err := b.store.BatchGetGroupsByName(ctx, common.GetWorkspaceIDFromContext(ctx), groupNames)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get groups: %v", err).WithCause(err)
	}
	for _, group := range groups {
		if slices.ContainsFunc(group.Payload.GetMembers(), func(m *storepb.GroupMember) bool { return m.GetMember() == self }) {
			return nil
		}
	}
	b.lead(mcpOwnAccessWarning)
	return nil
}

func warnGroupUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateGroupRequest) error {
	if !slices.Contains(r.GetUpdateMask().GetPaths(), "members") {
		return nil
	}
	members := make([]string, 0, len(r.GetGroup().GetMembers()))
	for _, member := range r.GetGroup().GetMembers() {
		members = append(members, member.GetMember())
	}
	return b.warnGroupMembers(ctx, r.GetGroup().GetName(), members)
}

func warnGroupDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteGroupRequest) error {
	return b.warnGroupMembers(ctx, r.GetName(), nil)
}

func (b *mcpFormBuilder) warnGroupMembers(ctx context.Context, name string, members []string) error {
	names := []string{name}
	group, err := b.store.GetGroupByName(ctx, common.GetWorkspaceIDFromContext(ctx), name)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get group: %v", err).WithCause(err)
	}
	if group != nil {
		names = groupMemberNames(group)
	}
	held, err := b.held(ctx, names...)
	if err != nil {
		return err
	}
	if held != "" {
		b.lead("Its members get %s through it.", held)
	}
	policy, err := b.store.GetWorkspaceIamPolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get workspace IAM policy: %v", err).WithCause(err)
	}
	var inWorkspace []string
	for _, binding := range policy.Policy.GetBindings() {
		if !stillHolds(common.EvalBindingCondition, binding.GetCondition()) {
			continue
		}
		inWorkspace = append(inWorkspace, binding.GetMembers()...)
	}
	if !containsAny(inWorkspace, names) {
		return nil
	}
	return b.warnOwnAccess(ctx, inWorkspace, names, members)
}

// stillHolds reports whether what condition limits has not ended. A condition
// that cannot be read grants nothing.
func stillHolds(eval func(string, time.Time) (bool, error), condition *expr.Expr) bool {
	holds, err := eval(condition.GetExpression(), time.Now())
	return err == nil && holds
}

// held counts the roles and masking exemptions of the one member known by names,
// in the workspace and its projects, leaving out those that have ended.
func (b *mcpFormBuilder) held(ctx context.Context, names ...string) (string, error) {
	roles, err := b.countBindings(ctx, storepb.Policy_IAM, func(payload string) (int, error) {
		policy := &storepb.IamPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payload), policy); err != nil {
			return 0, err
		}
		count := 0
		for _, binding := range policy.GetBindings() {
			if containsAny(binding.GetMembers(), names) && stillHolds(common.EvalBindingCondition, binding.GetCondition()) {
				count++
			}
		}
		return count, nil
	})
	if err != nil {
		return "", err
	}
	exemptions, err := b.countBindings(ctx, storepb.Policy_MASKING_EXEMPTION, func(payload string) (int, error) {
		policy := &storepb.MaskingExemptionPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(payload), policy); err != nil {
			return 0, err
		}
		count := 0
		for _, exemption := range policy.GetExemptions() {
			if containsAny(exemption.GetMembers(), names) && stillHolds(common.EvalMaskingExemptionCondition, exemption.GetCondition()) {
				count++
			}
		}
		return count, nil
	})
	if err != nil {
		return "", err
	}
	var parts []string
	if roles > 0 {
		parts = append(parts, countOf(roles, "role"))
	}
	if exemptions > 0 {
		parts = append(parts, countOf(exemptions, "masking exemption"))
	}
	return strings.Join(parts, " and "), nil
}

func (b *mcpFormBuilder) countBindings(ctx context.Context, policyType storepb.Policy_Type, count func(payload string) (int, error)) (int, error) {
	policies, err := b.store.ListPolicies(ctx, &store.FindPolicyMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), Type: &policyType, ShowAll: true})
	if err != nil {
		return 0, connect.Errorf(connect.CodeInternal, "failed to list %s policies: %v", policyType, err).WithCause(err)
	}
	total := 0
	for _, policy := range policies {
		n, err := count(policy.Payload)
		if err != nil {
			return 0, connect.Errorf(connect.CodeInternal, "failed to read the %s policy of %s: %v", policyType, policy.Resource, err).WithCause(err)
		}
		total += n
	}
	return total, nil
}

// basicConsolePermissions are what the console needs to open. It mirrors
// BASIC_WORKSPACE_PERMISSIONS in frontend/src/types/iam/index.ts.
var basicConsolePermissions = []permission.Permission{permission.RolesList, permission.WorkspacesGetIamPolicy, permission.WorkspaceProfileSettingsGet}

func warnRoleUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateRoleRequest) error {
	if !slices.Contains(r.GetUpdateMask().GetPaths(), "permissions") {
		return nil
	}
	uses, err := b.store.GetResourcesUsedByRole(ctx, common.GetWorkspaceIDFromContext(ctx), r.GetRole().GetName())
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to find who holds the role: %v", err).WithCause(err)
	}
	if len(uses) == 0 {
		return nil
	}
	var where []string
	if slices.ContainsFunc(uses, func(use *store.RoleUsedByResource) bool { return use.ResourceType == storepb.Policy_WORKSPACE }) {
		where = append(where, "the workspace")
	}
	if projects := len(uses) - len(where); projects > 0 {
		where = append(where, countOf(projects, "project"))
	}
	b.lead("People hold this role in %s.", strings.Join(where, " and "))

	stored, err := storedRole(ctx, b.mcpForms, r.GetRole().GetName())
	if err != nil {
		return err
	}
	role, ok := stored.(*v1pb.Role)
	if !ok {
		return nil
	}
	for _, basic := range basicConsolePermissions {
		if slices.Contains(role.GetPermissions(), string(basic)) && !slices.Contains(r.GetRole().GetPermissions(), string(basic)) {
			b.lead("Someone with only this role can no longer open the console.")
			break
		}
	}
	return nil
}

func (b *mcpFormBuilder) warnRestored(ctx context.Context, member string) error {
	held, err := b.held(ctx, member)
	if err != nil {
		return err
	}
	if held != "" {
		b.lead("It gets back %s.", held)
	}
	return nil
}

func warnRestoredUser(ctx context.Context, b *mcpFormBuilder, r *v1pb.UndeleteUserRequest) error {
	return b.warnRestored(ctx, r.GetName())
}

func warnRestoredServiceAccount(ctx context.Context, b *mcpFormBuilder, r *v1pb.UndeleteServiceAccountRequest) error {
	if err := b.warnRestored(ctx, r.GetName()); err != nil {
		return err
	}
	b.lead("Its old key works again.")
	return nil
}

func warnRestoredWorkloadIdentity(ctx context.Context, b *mcpFormBuilder, r *v1pb.UndeleteWorkloadIdentityRequest) error {
	return b.warnRestored(ctx, r.GetName())
}

const mcpServiceKeyWarning = "Its key works on the API directly, outside MCP's limits."

func warnNewServiceAccount(_ context.Context, b *mcpFormBuilder, _ *v1pb.CreateServiceAccountRequest) error {
	b.lead(mcpServiceKeyWarning)
	return nil
}

func warnServiceAccountUpdate(_ context.Context, b *mcpFormBuilder, r *v1pb.UpdateServiceAccountRequest) error {
	if slices.Contains(r.GetUpdateMask().GetPaths(), "service_key") {
		b.lead(mcpServiceKeyWarning)
	}
	return nil
}

func warnDirectorySyncToken(_ context.Context, b *mcpFormBuilder, _ *v1pb.RotateDirectorySyncTokenRequest) error {
	b.lead("The current token stops working at once.")
	b.lead("The token can create users and change emails, outside MCP's limits.")
	return nil
}

func warnNewWorkloadIdentity(_ context.Context, b *mcpFormBuilder, r *v1pb.CreateWorkloadIdentityRequest) error {
	b.warnOwnerName(r.GetWorkloadIdentity().GetWorkloadIdentityConfig())
	return nil
}

func warnWorkloadIdentityUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateWorkloadIdentityRequest) error {
	config := r.GetWorkloadIdentity().GetWorkloadIdentityConfig()
	if config == nil {
		return nil
	}
	stored, err := storedWorkloadIdentity(ctx, b.mcpForms, r.GetWorkloadIdentity().GetName())
	if err != nil {
		return err
	}
	if identity, ok := stored.(*v1pb.WorkloadIdentity); ok && proto.Equal(identity.GetWorkloadIdentityConfig(), config) {
		return nil
	}
	b.warnOwnerName(config)
	return nil
}

func (b *mcpFormBuilder) warnOwnerName(config *v1pb.WorkloadIdentityConfig) {
	if config.GetProviderType() != v1pb.WorkloadIdentityConfig_GITHUB {
		return
	}
	if owner := wif.UnpinnedGitHubOwner(config.GetSubjectPattern()); owner != "" {
		b.lead("Whoever registers the GitHub name %q once it is free can sign in.", owner)
	}
}

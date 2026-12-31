package v1

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

var (
	// allowedResourceTypes includes allowed resource types for each policy type.
	allowedResourceTypes = map[storepb.Policy_Type][]storepb.Policy_Resource{
		storepb.Policy_ROLLOUT:           {storepb.Policy_ENVIRONMENT},
		storepb.Policy_TAG:               {storepb.Policy_ENVIRONMENT, storepb.Policy_PROJECT},
		storepb.Policy_QUERY_DATA:        {storepb.Policy_WORKSPACE, storepb.Policy_PROJECT},
		storepb.Policy_MASKING_RULE:      {storepb.Policy_WORKSPACE},
		storepb.Policy_MASKING_EXEMPTION: {storepb.Policy_PROJECT},
		storepb.Policy_REVIEW_RULE:       {storepb.Policy_WORKSPACE, storepb.Policy_PROJECT},
		storepb.Policy_REVIEW_AI:         {storepb.Policy_WORKSPACE, storepb.Policy_PROJECT},
	}

	policyMaskPath = map[string]storepb.Policy_Type{
		"rollout_policy":           storepb.Policy_ROLLOUT,
		"masking_rule_policy":      storepb.Policy_MASKING_RULE,
		"masking_exemption_policy": storepb.Policy_MASKING_EXEMPTION,
		"tag_policy":               storepb.Policy_TAG,
		"query_data_policy":        storepb.Policy_QUERY_DATA,
		"review_rule_policy":       storepb.Policy_REVIEW_RULE,
		"review_ai_policy":         storepb.Policy_REVIEW_AI,
	}
)

type policyPermSet struct {
	get, create, update, del permission.Permission
}

func policyPermissions(policyType storepb.Policy_Type) policyPermSet {
	switch policyType {
	case storepb.Policy_MASKING_EXEMPTION:
		return policyPermSet{
			get:    permission.PoliciesGetMaskingExemptionPolicy,
			create: permission.PoliciesCreateMaskingExemptionPolicy,
			update: permission.PoliciesUpdateMaskingExemptionPolicy,
			del:    permission.PoliciesDeleteMaskingExemptionPolicy,
		}
	case storepb.Policy_MASKING_RULE:
		return policyPermSet{
			get:    permission.PoliciesGetMaskingRulePolicy,
			create: permission.PoliciesCreateMaskingRulePolicy,
			update: permission.PoliciesUpdateMaskingRulePolicy,
			del:    permission.PoliciesDeleteMaskingRulePolicy,
		}
	default:
		return policyPermSet{
			get:    permission.PoliciesGet,
			create: permission.PoliciesCreate,
			update: permission.PoliciesUpdate,
			del:    permission.PoliciesDelete,
		}
	}
}

// OrgPolicyService implements the workspace policy service.
type OrgPolicyService struct {
	v1connect.UnimplementedOrgPolicyServiceHandler
	store          *store.Store
	licenseService *enterprise.LicenseService
	iamManager     *iam.Manager
}

// NewOrgPolicyService creates a new OrgPolicyService.
func NewOrgPolicyService(
	store *store.Store,
	licenseService *enterprise.LicenseService,
	iamManager *iam.Manager,
) *OrgPolicyService {
	return &OrgPolicyService{
		store:          store,
		licenseService: licenseService,
		iamManager:     iamManager,
	}
}

// GetPolicy gets a policy in a specific resource.
func (s *OrgPolicyService) GetPolicy(ctx context.Context, req *v1pb.GetPolicyRequest) (*v1pb.Policy, error) {
	policy, parent, err := s.findPolicyMessage(ctx, req.Name)
	if err != nil {
		connectErr := connect.CodeOf(err)
		// Some policy types have a default that stands in for a missing row.
		if connectErr == connect.CodeNotFound {
			policyType, extractErr := extractPolicyTypeFromName(req.Name)
			if extractErr == nil {
				switch policyType {
				case storepb.Policy_ROLLOUT:
					defaultPolicy, defaultErr := s.getDefaultRolloutPolicy(parent)
					if defaultErr != nil {
						return nil, defaultErr
					}
					policy = defaultPolicy
				case storepb.Policy_REVIEW_RULE:
					defaultPolicy, defaultErr := getDefaultReviewRulePolicy(parent)
					if defaultErr != nil {
						return nil, defaultErr
					}
					policy = defaultPolicy
				default:
				}
			}
		} else {
			return nil, err
		}
	}
	if policy == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "cannot found the policy %v", req.Name)
	}

	if err := validatePolicyType(policy.Type, policy.ResourceType); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	if err := s.checkPolicyPermission(ctx, policyPermissions(policy.Type).get, policy); err != nil {
		return nil, err
	}

	response, err := convertToPolicy(policy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if mcpSession(ctx) {
		stripMaskingRuleSalts(response)
	}

	return response, nil
}

// ListPolicies lists policies in a specific resource.
func (s *OrgPolicyService) ListPolicies(ctx context.Context, req *v1pb.ListPoliciesRequest) (*v1pb.ListPoliciesResponse, error) {
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	find := &store.FindPolicyMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		ResourceType: &resourceType,
		Resource:     resource,
		ShowAll:      req.ShowDeleted,
	}

	if v := req.PolicyType; v != nil {
		policyType, err := convertV1PBToStorePBPolicyType(*v)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		find.Type = &policyType
	}

	policies, err := s.store.ListPolicies(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	response := &v1pb.ListPoliciesResponse{}
	for _, policy := range policies {
		if validatePolicyType(policy.Type, policy.ResourceType) != nil {
			continue
		}
		p, err := convertToPolicy(policy)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		if p.Type == v1pb.PolicyType_POLICY_TYPE_UNSPECIFIED {
			// skip unknown type policy and environment tier policy
			continue
		}
		if mcpSession(ctx) {
			stripMaskingRuleSalts(p)
		}
		response.Policies = append(response.Policies, p)
	}
	return response, nil
}

func stripMaskingRuleSalts(policy *v1pb.Policy) {
	for _, rule := range policy.GetMaskingRulePolicy().GetRules() {
		if md5 := rule.GetAlgorithm().GetMd5Mask(); md5 != nil {
			md5.Salt = ""
		}
	}
}

// preserveMaskingRuleSalts carries stored MD5 salts forward when an update
// submits an md5_mask rule with an empty salt (e.g. MCP updates after
// GetPolicy stripped salts).
func preserveMaskingRuleSalts(existing *storepb.MaskingRulePolicy, incoming *v1pb.MaskingRulePolicy) {
	if existing == nil || incoming == nil {
		return
	}
	type saltKey struct {
		kind     byte
		id, expr string
	}
	type saltEntry struct {
		salt      string
		ambiguous bool
	}
	entries := make(map[saltKey]saltEntry)
	record := func(k saltKey, salt string) {
		if prev, ok := entries[k]; ok {
			if prev.salt != salt {
				prev.ambiguous = true
				entries[k] = prev
			}
			return
		}
		entries[k] = saltEntry{salt: salt}
	}

	for _, rule := range existing.GetRules() {
		salt := rule.GetAlgorithm().GetMd5Mask().GetSalt()
		if salt == "" {
			continue
		}
		id, expr := rule.GetId(), rule.GetCondition().GetExpression()
		if id != "" {
			record(saltKey{1, id, expr}, salt)
			record(saltKey{2, id, ""}, salt)
		} else if expr != "" {
			record(saltKey{3, "", expr}, salt)
		}
	}

	for _, rule := range incoming.GetRules() {
		md5 := rule.GetAlgorithm().GetMd5Mask()
		if md5 == nil || md5.Salt != "" {
			continue
		}
		id, expr := rule.GetId(), rule.GetCondition().GetExpression()
		for _, k := range []saltKey{{1, id, expr}, {2, id, ""}, {3, "", expr}} {
			if entry, ok := entries[k]; ok && !entry.ambiguous {
				md5.Salt = entry.salt
				break
			}
		}
	}
}

func carryForwardMaskingRuleSalts(existingPayload string, incoming *v1pb.MaskingRulePolicy) error {
	if existingPayload == "" {
		return nil
	}
	existing := &storepb.MaskingRulePolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(existingPayload), existing); err != nil {
		return errors.Wrap(err, "failed to unmarshal existing masking rule policy")
	}
	preserveMaskingRuleSalts(existing, incoming)
	return nil
}

// CreatePolicy creates a policy in a specific resource.
func (s *OrgPolicyService) CreatePolicy(ctx context.Context, req *v1pb.CreatePolicyRequest) (*v1pb.Policy, error) {
	if req.Policy == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "policy must be set")
	}

	if err := s.checkPolicyFeatureGuard(ctx, req.Policy.Type); err != nil {
		return nil, err
	}

	// TODO(d): validate policy.
	response, err := s.createPolicyMessage(ctx, req)
	if err != nil {
		return nil, err
	}
	if mcpSession(ctx) {
		stripMaskingRuleSalts(response)
	}
	return response, nil
}

// UpdatePolicy updates a policy in a specific resource.
func (s *OrgPolicyService) UpdatePolicy(ctx context.Context, req *v1pb.UpdatePolicyRequest) (*v1pb.Policy, error) {
	if req.Policy == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "policy must be set")
	}

	if err := s.checkPolicyFeatureGuard(ctx, req.Policy.Type); err != nil {
		return nil, err
	}

	policy, parent, err := s.findPolicyMessage(ctx, req.Policy.Name)
	if err != nil {
		connectErr := connect.CodeOf(err)
		if connectErr == connect.CodeNotFound && req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			response, err := s.CreatePolicy(ctx, &v1pb.CreatePolicyRequest{
				Parent: parent,
				Policy: req.Policy,
			})
			if mcpSession(ctx) && connect.CodeOf(err) == connect.CodeAlreadyExists {
				return nil, errStoredChangedSinceAsked()
			}
			if err != nil {
				return nil, err
			}
			return response, nil
		}
		return nil, err
	}

	if err := s.checkPolicyPermission(ctx, policyPermissions(policy.Type).update, policy); err != nil {
		return nil, err
	}

	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}

	patch := &store.UpdatePolicyMessage{
		ResourceType: policy.ResourceType,
		Type:         policy.Type,
		Resource:     policy.Resource,
		Workspace:    policy.Workspace,
		ValidateReplaced: func(previous *store.PolicyMessage) error {
			shown, err := convertToPolicy(previous)
			if err != nil {
				return err
			}
			if mcpSession(ctx) {
				stripMaskingRuleSalts(shown)
			}
			if confirmedAsCreate(ctx) || !storedAsConfirmed(ctx, shown) {
				return errStoredChangedSinceAsked()
			}
			return nil
		},
	}
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "inherit_from_parent":
			patch.InheritFromParent = &req.Policy.InheritFromParent
		case "enforce":
			patch.Enforce = &req.Policy.Enforce
		default:
			targetType, ok := policyMaskPath[path]
			if !ok {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "unexpected path %s", path)
			}
			if targetType != policy.Type {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid path %s for policy type %s", path, policy.Type.String())
			}
			// The payload is serialized by the type the request declares, so a
			// request that names another type would store that type's empty
			// payload under this policy.
			if requestType, err := convertV1PBToStorePBPolicyType(req.Policy.Type); err != nil || requestType != policy.Type {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "policy type %s does not match the policy's type %s", req.Policy.Type, policy.Type)
			}
			incoming := req.Policy
			// Restore the salts MCP reads strip before validation, so an untouched
			// md5_mask rule compares equal to its stored form.
			if mcpSession(ctx) && policy.Type == storepb.Policy_MASKING_RULE {
				incoming = proto.CloneOf(req.Policy)
				if err := carryForwardMaskingRuleSalts(policy.Payload, incoming.GetMaskingRulePolicy()); err != nil {
					return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
				}
			}
			if err := validatePolicyPayloadWithExisting(policy.Type, incoming, policy.Payload); err != nil {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid policy: %v", err).WithCause(err)
			}
			payloadStr, err := s.convertPolicyPayloadToString(ctx, incoming)
			if err != nil {
				return nil, err
			}
			patch.Payload = &payloadStr
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	p, err := s.store.UpdatePolicy(ctx, patch)
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, connectErr
		}
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if p == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "policy %q not found", req.Policy.Name)
	}

	response, err := convertToPolicy(p)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if mcpSession(ctx) {
		stripMaskingRuleSalts(response)
	}

	return response, nil
}

func pathMatchType(path string, policyType storepb.Policy_Type) bool {
	t, ok := policyMaskPath[path]
	return ok && t == policyType
}

// DeletePolicy deletes a policy for a specific resource.
func (s *OrgPolicyService) DeletePolicy(ctx context.Context, req *v1pb.DeletePolicyRequest) (*emptypb.Empty, error) {
	policy, _, err := s.findPolicyMessage(ctx, req.Name)
	if err != nil {
		return nil, err
	}

	if err := s.checkPolicyPermission(ctx, policyPermissions(policy.Type).del, policy); err != nil {
		return nil, err
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := s.store.DeletePolicy(ctx, policy); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	return &emptypb.Empty{}, nil
}

// extractPolicyTypeFromName extracts the policy type from a policy name.
func extractPolicyTypeFromName(policyName string) (storepb.Policy_Type, error) {
	tokens := strings.Split(policyName, common.PolicyNamePrefix)
	if len(tokens) != 2 {
		return storepb.Policy_TYPE_UNSPECIFIED, errors.Errorf("invalid policy name %s", policyName)
	}

	v1PolicyType, ok := v1pb.PolicyType_value[strings.ToUpper(tokens[1])]
	if !ok {
		return storepb.Policy_TYPE_UNSPECIFIED, errors.Errorf("invalid policy type %v", tokens[1])
	}

	return convertV1PBToStorePBPolicyType(v1pb.PolicyType(v1PolicyType))
}

// getDefaultRolloutPolicy returns the default rollout policy when no custom policy exists.
// Uses the shared store.GetDefaultRolloutPolicy to ensure consistency across API and store layers.
func (*OrgPolicyService) getDefaultRolloutPolicy(parent string) (*store.PolicyMessage, error) {
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	// Get the default rollout policy from the shared store function
	defaultRolloutPolicy := store.GetDefaultRolloutPolicy()
	payloadBytes, err := protojson.Marshal(defaultRolloutPolicy)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal rollout policy")
	}

	policy := &store.PolicyMessage{
		ResourceType:      resourceType,
		Type:              storepb.Policy_ROLLOUT,
		InheritFromParent: false,
		Enforce:           true,
		Payload:           string(payloadBytes),
	}
	if v := resource; v != nil {
		policy.Resource = *v
	}
	return policy, nil
}

// getDefaultReviewRulePolicy returns the review rule policy that stands in for
// a missing workspace row, which workspaces created before the default row
// lack: every rule on, the default the store applies when neither the project
// nor the workspace has a policy. A project without its own policy follows the
// workspace's, so it has no stand-in and gets nil.
func getDefaultReviewRulePolicy(parent string) (*store.PolicyMessage, error) {
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if resourceType != storepb.Policy_WORKSPACE {
		return nil, nil
	}

	payloadBytes, err := protojson.Marshal(store.GetDefaultReviewRulePolicy())
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal review rule policy")
	}

	policy := &store.PolicyMessage{
		ResourceType:      resourceType,
		Type:              storepb.Policy_REVIEW_RULE,
		InheritFromParent: false,
		Enforce:           true,
		Payload:           string(payloadBytes),
	}
	if v := resource; v != nil {
		policy.Resource = *v
	}
	return policy, nil
}

// findPolicyMessage finds the policy and the parent name by the policy name.
func (s *OrgPolicyService) findPolicyMessage(ctx context.Context, policyName string) (*store.PolicyMessage, string, error) {
	tokens := strings.Split(policyName, common.PolicyNamePrefix)
	if len(tokens) != 2 {
		return nil, "", connect.Errorf(connect.CodeInvalidArgument, "invalid request %s", policyName)
	}

	policyParent := tokens[0]
	if strings.HasSuffix(policyParent, "/") {
		policyParent = policyParent[:(len(policyParent) - 1)]
	}
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(policyParent)
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if resource == nil {
		return nil, policyParent, connect.Errorf(connect.CodeInvalidArgument, "resource for %s must be specific", resourceType)
	}

	// Parse the policy type from the string in the policy name
	v1PolicyType, ok := v1pb.PolicyType_value[strings.ToUpper(tokens[1])]
	if !ok {
		return nil, policyParent, connect.Errorf(connect.CodeInvalidArgument, "invalid policy type %v", tokens[1])
	}

	policyType, err := convertV1PBToStorePBPolicyType(v1pb.PolicyType(v1PolicyType))
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	policy, err := s.store.GetPolicy(ctx, &store.FindPolicyMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		ResourceType: &resourceType,
		Type:         &policyType,
		Resource:     resource,
	})
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if policy == nil {
		return nil, policyParent, connect.Errorf(connect.CodeNotFound, "policy %q not found", policyName)
	}

	return policy, policyParent, nil
}

func (s *OrgPolicyService) createPolicyMessage(ctx context.Context, req *v1pb.CreatePolicyRequest) (*v1pb.Policy, error) {
	parent := req.Parent
	policy := req.Policy

	resourceType, _, err := common.GetPolicyResourceTypeAndResource(parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	policyType, err := convertV1PBToStorePBPolicyType(policy.Type)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	if err := validatePolicyType(policyType, resourceType); err != nil {
		return nil, err
	}

	if err := validatePolicyPayload(policyType, policy); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid policy: %v", err).WithCause(err)
	}

	payloadStr, err := s.convertPolicyPayloadToString(ctx, policy)
	if err != nil {
		return nil, err
	}

	create := &store.PolicyMessage{
		Workspace:         common.GetWorkspaceIDFromContext(ctx),
		ResourceType:      resourceType,
		Resource:          parent,
		Payload:           payloadStr,
		Type:              policyType,
		InheritFromParent: policy.InheritFromParent,
		// Enforce cannot be false while creating a policy.
		Enforce: true,
	}

	if err := s.checkPolicyPermission(ctx, policyPermissions(create.Type).create, create); err != nil {
		return nil, err
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	createPolicy := s.store.CreatePolicy
	if mcpSession(ctx) {
		createPolicy = s.store.CreateMissingPolicy
	}
	p, err := createPolicy(ctx, create)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if p == nil {
		return nil, errPolicyExists(ctx, parent, policy.Type)
	}

	response, err := convertToPolicy(p)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	return response, nil
}

// errPolicyExists refuses a create that would replace a stored policy, which
// over MCP would hide from the user what it replaces.
func errPolicyExists(ctx context.Context, parent string, policyType v1pb.PolicyType) error {
	step := auth.MCPStepUpdatePolicy
	if policyType == v1pb.PolicyType_MASKING_EXEMPTION {
		step = auth.MCPStepChangeExemption
	}
	how := "signed in to the Bytebase console"
	if name, ok := mcpStepName(ctx, step); ok {
		how = "with " + name
	}
	return connect.Errorf(connect.CodeAlreadyExists, "%s has a policy of type %s already. Change it %s", parent, policyType, how)
}

func (s *OrgPolicyService) checkPolicyPermission(ctx context.Context, perm permission.Permission, policy *store.PolicyMessage) error {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeInternal, "user not found")
	}

	projectIDs := []string{}
	if policy.ResourceType == storepb.Policy_PROJECT {
		projectID, err := common.GetProjectID(policy.Resource)
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to get project id from %v", policy.Resource)
		}
		projectIDs = append(projectIDs, projectID)
	}

	ok, err := s.iamManager.CheckPermission(ctx, perm, user, common.GetWorkspaceIDFromContext(ctx), projectIDs...)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check permission with error: %v", err.Error())
	}
	if !ok {
		err := permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", perm))
		if detail, detailErr := connectproto.NewErrorDetail(&v1pb.PermissionDeniedDetail{
			Method:              currentProcedure(ctx),
			RequiredPermissions: []string{string(perm)},
		}); detailErr == nil {
			err = err.WithDetail(detail)
		}
		return err
	}
	return nil
}

func validatePolicyType(policyType storepb.Policy_Type, policyResourceType storepb.Policy_Resource) error {
	allowedTypes, ok := allowedResourceTypes[policyType]
	if !ok {
		return connect.Errorf(connect.CodeInvalidArgument, "unknown policy type %v", policyType)
	}
	if slices.Contains(allowedTypes, policyResourceType) {
		return nil
	}
	return connect.Errorf(connect.CodeInvalidArgument, "policy %v is not allowed in resource %v", policyType, policyResourceType)
}

func (s *OrgPolicyService) checkPolicyFeatureGuard(ctx context.Context, policyType v1pb.PolicyType) error {
	if policyType != v1pb.PolicyType_DATA_QUERY {
		return nil
	}
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_QUERY_POLICY); err != nil {
		return featureAccessError(err)
	}
	return nil
}

func validatePolicyPayload(policyType storepb.Policy_Type, policy *v1pb.Policy) error {
	return validatePolicyPayloadWithExisting(policyType, policy, "")
}

func validatePolicyPayloadWithExisting(policyType storepb.Policy_Type, policy *v1pb.Policy, existingPayload string) error {
	switch policyType {
	case storepb.Policy_MASKING_RULE:
		maskingRulePolicy, ok := policy.Policy.(*v1pb.Policy_MaskingRulePolicy)
		if !ok {
			return connect.Errorf(connect.CodeInvalidArgument, "unmatched policy type %v and policy %v", policyType, policy.Policy)
		}
		if maskingRulePolicy.MaskingRulePolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, "masking rule policy must be set")
		}
		var existingAlgByID map[string]*storepb.Algorithm
		if existingPayload != "" {
			existing := &storepb.MaskingRulePolicy{}
			if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(existingPayload), existing); err == nil {
				existingAlgByID = make(map[string]*storepb.Algorithm, len(existing.GetRules()))
				for _, r := range existing.GetRules() {
					if r.GetId() != "" {
						existingAlgByID[r.GetId()] = r.GetAlgorithm()
					}
				}
			}
		}
		seenIDs := make(map[string]bool, len(maskingRulePolicy.MaskingRulePolicy.Rules))
		for _, rule := range maskingRulePolicy.MaskingRulePolicy.Rules {
			if rule.Id == "" {
				return connect.NewError(connect.CodeInvalidArgument, "masking rule must have ID set")
			}
			if seenIDs[rule.Id] {
				return connect.Errorf(connect.CodeInvalidArgument, "duplicate masking rule id %q", rule.Id)
			}
			seenIDs[rule.Id] = true
			if rule.Condition == nil {
				return connect.Errorf(connect.CodeInvalidArgument, "masking rule %q must have condition set", rule.Id)
			}
			if _, err := common.ValidateMaskingRuleCELExpr(rule.Condition.Expression); err != nil {
				return connect.Errorf(connect.CodeInvalidArgument, "invalid masking rule expression: %v", err).WithCause(err)
			}
			hasSemanticType := rule.GetSemanticType() != "" //nolint:staticcheck // validates mutual exclusion with legacy semantic_type rules
			hasAlgorithm := rule.GetAlgorithm() != nil
			if hasSemanticType && hasAlgorithm {
				return connect.Errorf(connect.CodeInvalidArgument, "masking rule %q cannot set both semantic_type and algorithm", rule.Id)
			}
			if hasAlgorithm {
				convertedAlg := masker.AlgorithmFromV1(rule.GetAlgorithm())
				// Skip strict validation when an existing stored rule's algorithm is unchanged so
				// untouched pre-v1.1 rules do not block sibling updates or Terraform/MCP round-trips.
				if prevAlg, existed := existingAlgByID[rule.Id]; !existed || !proto.Equal(prevAlg, convertedAlg) {
					if err := masker.ValidateAlgorithm(convertedAlg); err != nil {
						return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
					}
				}
			}
		}
	case storepb.Policy_MASKING_EXEMPTION:
		maskingExemptionPolicy, ok := policy.Policy.(*v1pb.Policy_MaskingExemptionPolicy)
		if !ok {
			return connect.Errorf(connect.CodeInvalidArgument, "unmatched policy type %v and policy %v", policyType, policy.Policy)
		}
		if maskingExemptionPolicy.MaskingExemptionPolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, "masking exception policy must be set")
		}
		for _, exemption := range maskingExemptionPolicy.MaskingExemptionPolicy.Exemptions {
			if _, err := common.ValidateMaskingExemptionCELExpr(exemption.Condition); err != nil {
				return connect.Errorf(connect.CodeInvalidArgument, "invalid masking exemption expression: %v", err)
			}
			for _, member := range exemption.Members {
				if err := validateMember(member); err != nil {
					return err
				}
			}
		}
	case storepb.Policy_REVIEW_RULE:
		reviewRulePolicy, ok := policy.Policy.(*v1pb.Policy_ReviewRulePolicy)
		if !ok {
			return connect.Errorf(connect.CodeInvalidArgument, "unmatched policy type %v and policy %v", policyType, policy.Policy)
		}
		if reviewRulePolicy.ReviewRulePolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, "review rule policy must be set")
		}
		if err := validateReviewRules(reviewRulePolicy.ReviewRulePolicy.Rules); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	case storepb.Policy_REVIEW_AI:
		reviewAIPolicy, ok := policy.Policy.(*v1pb.Policy_ReviewAiPolicy)
		if !ok {
			return connect.Errorf(connect.CodeInvalidArgument, "unmatched policy type %v and policy %v", policyType, policy.Policy)
		}
		if reviewAIPolicy.ReviewAiPolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, "AI review policy must be set")
		}
		if err := validateReviewAIPolicyContent(reviewAIPolicy.ReviewAiPolicy.Content); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	default:
	}
	return nil
}

// validateReviewRules rejects unspecified, unknown, and repeated rules. The
// list is a switch, so every entry must name one rule the server knows.
func validateReviewRules(rules []v1pb.ReviewRuleType) error {
	seen := make(map[v1pb.ReviewRuleType]bool, len(rules))
	for _, rule := range rules {
		if rule == v1pb.ReviewRuleType_REVIEW_RULE_TYPE_UNSPECIFIED {
			return errors.New("review rule must be specified")
		}
		if _, ok := v1pb.ReviewRuleType_name[int32(rule)]; !ok {
			return errors.Errorf("unknown review rule %d", rule)
		}
		if seen[rule] {
			return errors.Errorf("review rule %s is listed twice", rule)
		}
		seen[rule] = true
	}
	return nil
}

// maxReviewAIPolicyBytes bounds the policy text. The whole text goes into
// every review prompt, so the bound is a prompt budget, not a storage limit.
const maxReviewAIPolicyBytes = 64 << 10

// validateReviewAIPolicyContent rejects blank text, which would count as a
// policy in force that says nothing, and text over the prompt budget. To
// switch the AI review off for a resource, delete the policy or set enforce
// to false.
func validateReviewAIPolicyContent(content string) error {
	if strings.TrimSpace(content) == "" {
		return errors.New("AI review policy content must not be blank")
	}
	if len(content) > maxReviewAIPolicyBytes {
		return errors.Errorf("AI review policy content is %d bytes, the limit is %d", len(content), maxReviewAIPolicyBytes)
	}
	return nil
}

func (s *OrgPolicyService) convertPolicyPayloadToString(ctx context.Context, policy *v1pb.Policy) (string, error) {
	var payload proto.Message
	unset := func() (string, error) {
		return "", connect.Errorf(connect.CodeInvalidArgument, "a policy of type %v must set the policy it names", policy.GetType())
	}
	switch policy.GetType() {
	case v1pb.PolicyType_ROLLOUT_POLICY:
		if policy.GetRolloutPolicy() == nil {
			return unset()
		}
		payload = convertToStorePBRolloutPolicy(policy.GetRolloutPolicy())
	case v1pb.PolicyType_TAG:
		if policy.GetTagPolicy() == nil {
			return unset()
		}
		payload = &storepb.TagPolicy{Tags: policy.GetTagPolicy().Tags}
	case v1pb.PolicyType_DATA_QUERY:
		var err error
		payload, err = convertToQueryDataPolicyPayload(policy.GetQueryDataPolicy())
		if err != nil {
			return "", err
		}
		if policy.GetQueryDataPolicy() != nil && policy.GetQueryDataPolicy().DisableCopyData {
			if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_RESTRICT_COPYING_DATA); err != nil {
				return "", featureAccessError(err)
			}
		}
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_QUERY_POLICY); err != nil {
			return "", featureAccessError(err)
		}
	case v1pb.PolicyType_REVIEW_RULE:
		payload = convertToStorePBReviewRulePolicy(policy.GetReviewRulePolicy())
	case v1pb.PolicyType_REVIEW_AI:
		payload = convertToStorePBReviewAIPolicy(policy.GetReviewAiPolicy())
	case v1pb.PolicyType_MASKING_RULE:
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING); err != nil {
			return "", featureAccessError(err)
		}
		if policy.GetMaskingRulePolicy() == nil {
			return unset()
		}
		payload = convertToStorePBMaskingRulePolicy(policy.GetMaskingRulePolicy())
	case v1pb.PolicyType_MASKING_EXEMPTION:
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING); err != nil {
			return "", featureAccessError(err)
		}
		if policy.GetMaskingExemptionPolicy() == nil {
			return unset()
		}
		var err error
		payload, err = convertToStorePBMaskingExemptionPolicyPayload(policy.GetMaskingExemptionPolicy())
		if err != nil {
			return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	default:
		return "", connect.Errorf(connect.CodeInvalidArgument, "invalid policy %v", policy.GetType())
	}

	payloadBytes, err := protojson.Marshal(payload)
	if err != nil {
		return "", errors.Wrapf(err, "failed to marshal %s policy", policy.Type)
	}
	return string(payloadBytes), nil
}

func convertToPolicy(policyMessage *store.PolicyMessage) (*v1pb.Policy, error) {
	resourceType := v1pb.PolicyResourceType_RESOURCE_TYPE_UNSPECIFIED
	switch policyMessage.ResourceType {
	case storepb.Policy_WORKSPACE:
		resourceType = v1pb.PolicyResourceType_WORKSPACE
	case storepb.Policy_ENVIRONMENT:
		resourceType = v1pb.PolicyResourceType_ENVIRONMENT
	case storepb.Policy_PROJECT:
		resourceType = v1pb.PolicyResourceType_PROJECT
	default:
	}
	policy := &v1pb.Policy{
		InheritFromParent: policyMessage.InheritFromParent,
		Enforce:           policyMessage.Enforce,
		ResourceType:      resourceType,
	}

	pType := convertStorePBToV1PBPolicyType(policyMessage.Type)
	switch policyMessage.Type {
	case storepb.Policy_ROLLOUT:
		payload, err := convertToV1RolloutPolicyPayload(policyMessage.Payload)
		if err != nil {
			return nil, err
		}
		policy.Policy = payload
	case storepb.Policy_TAG:
		p := &v1pb.TagPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(policyMessage.Payload), p); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal tag policy payload")
		}
		policy.Policy = &v1pb.Policy_TagPolicy{
			TagPolicy: p,
		}
	case storepb.Policy_QUERY_DATA:
		payload, err := convertToV1PBQueryDataPolicy(policyMessage.Payload)
		if err != nil {
			return nil, err
		}
		policy.Policy = payload
	case storepb.Policy_REVIEW_RULE:
		payload, err := convertToV1PBReviewRulePolicy(policyMessage.Payload)
		if err != nil {
			return nil, err
		}
		policy.Policy = payload
	case storepb.Policy_REVIEW_AI:
		payload, err := convertToV1PBReviewAIPolicy(policyMessage.Payload)
		if err != nil {
			return nil, err
		}
		policy.Policy = payload
	case storepb.Policy_MASKING_RULE:
		maskingRulePolicy := &storepb.MaskingRulePolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(policyMessage.Payload), maskingRulePolicy); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal masking rule policy")
		}
		payload := convertToV1PBMaskingRulePolicy(maskingRulePolicy)
		policy.Policy = &v1pb.Policy_MaskingRulePolicy{
			MaskingRulePolicy: payload,
		}
	case storepb.Policy_MASKING_EXEMPTION:
		maskingExemptionPolicy := &storepb.MaskingExemptionPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(policyMessage.Payload), maskingExemptionPolicy); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal masking exemption policy")
		}
		payload := convertToV1PBMaskingExemptionPolicyPayload(maskingExemptionPolicy)
		policy.Policy = &v1pb.Policy_MaskingExemptionPolicy{
			MaskingExemptionPolicy: payload,
		}
	default:
	}

	policy.Type = pType
	policy.Name = fmt.Sprintf("%s%s", common.PolicyNamePrefix, strings.ToLower(pType.String()))
	if policyMessage.Resource != "" {
		policy.Name = fmt.Sprintf("%s/%s", policyMessage.Resource, policy.Name)
	}

	return policy, nil
}

package v1

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/iam"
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
)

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
func (s *OrgPolicyService) GetPolicy(ctx context.Context, req *connect.Request[v1pb.GetPolicyRequest]) (*connect.Response[v1pb.Policy], error) {
	policy, parent, err := s.findPolicyMessage(ctx, req.Msg.Name)
	if err != nil {
		connectErr := connect.CodeOf(err)
		// Some policy types have a default that stands in for a missing row.
		if connectErr == connect.CodeNotFound {
			policyType, extractErr := extractPolicyTypeFromName(req.Msg.Name)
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
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("cannot found the policy %v", req.Msg.Name))
	}

	if err := validatePolicyType(policy.Type, policy.ResourceType); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	var perm permission.Permission
	switch policy.Type {
	case storepb.Policy_MASKING_EXEMPTION:
		perm = permission.PoliciesGetMaskingExemptionPolicy
	case storepb.Policy_MASKING_RULE:
		perm = permission.PoliciesGetMaskingRulePolicy
	default:
		perm = permission.PoliciesGet
	}
	if err := s.checkPolicyPermission(ctx, req, perm, policy); err != nil {
		return nil, err
	}

	response, err := convertToPolicy(policy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if mcpSession(ctx) {
		stripMaskingRuleSalts(response)
	}

	return connect.NewResponse(response), nil
}

// ListPolicies lists policies in a specific resource.
func (s *OrgPolicyService) ListPolicies(ctx context.Context, req *connect.Request[v1pb.ListPoliciesRequest]) (*connect.Response[v1pb.ListPoliciesResponse], error) {
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(req.Msg.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	find := &store.FindPolicyMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		ResourceType: &resourceType,
		Resource:     resource,
		ShowAll:      req.Msg.ShowDeleted,
	}

	if v := req.Msg.PolicyType; v != nil {
		policyType, err := convertV1PBToStorePBPolicyType(*v)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		find.Type = &policyType
	}

	policies, err := s.store.ListPolicies(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	response := &v1pb.ListPoliciesResponse{}
	for _, policy := range policies {
		if validatePolicyType(policy.Type, policy.ResourceType) != nil {
			continue
		}
		p, err := convertToPolicy(policy)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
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
	return connect.NewResponse(response), nil
}

func stripMaskingRuleSalts(policy *v1pb.Policy) {
	for _, rule := range policy.GetMaskingRulePolicy().GetRules() {
		if md5 := rule.GetAlgorithm().GetMd5Mask(); md5 != nil {
			md5.Salt = ""
		}
	}
}

type maskingRuleKey struct {
	id         string
	expression string
}

// preserveMaskingRuleSalts carries stored MD5 salts forward when an update
// submits an md5_mask rule with an empty salt (e.g. MCP updates after
// GetPolicy stripped salts).
func preserveMaskingRuleSalts(existing, incoming *storepb.MaskingRulePolicy) {
	if existing == nil || incoming == nil {
		return
	}
	type saltEntry struct {
		salt      string
		ambiguous bool
	}
	recordKey := func(m map[maskingRuleKey]saltEntry, k maskingRuleKey, salt string) {
		if prev, ok := m[k]; ok {
			if prev.salt != salt {
				prev.ambiguous = true
				m[k] = prev
			}
			return
		}
		m[k] = saltEntry{salt: salt}
	}
	recordStr := func(m map[string]saltEntry, k, salt string) {
		if prev, ok := m[k]; ok {
			if prev.salt != salt {
				prev.ambiguous = true
				m[k] = prev
			}
			return
		}
		m[k] = saltEntry{salt: salt}
	}

	byIDAndExpr := make(map[maskingRuleKey]saltEntry)
	byID := make(map[string]saltEntry)
	byExprWithoutID := make(map[string]saltEntry)

	for _, rule := range existing.GetRules() {
		salt := rule.GetAlgorithm().GetMd5Mask().GetSalt()
		if salt == "" {
			continue
		}
		id := rule.GetId()
		expr := rule.GetCondition().GetExpression()
		if id != "" {
			recordKey(byIDAndExpr, maskingRuleKey{id: id, expression: expr}, salt)
			recordStr(byID, id, salt)
		} else if expr != "" {
			recordStr(byExprWithoutID, expr, salt)
		}
	}

	for _, rule := range incoming.GetRules() {
		md5 := rule.GetAlgorithm().GetMd5Mask()
		if md5 == nil || md5.Salt != "" {
			continue
		}
		id := rule.GetId()
		expr := rule.GetCondition().GetExpression()
		if id != "" {
			if entry, ok := byIDAndExpr[maskingRuleKey{id: id, expression: expr}]; ok && !entry.ambiguous {
				md5.Salt = entry.salt
				continue
			}
			if entry, ok := byID[id]; ok && !entry.ambiguous {
				md5.Salt = entry.salt
				continue
			}
		}
		if expr != "" {
			if entry, ok := byExprWithoutID[expr]; ok && !entry.ambiguous {
				md5.Salt = entry.salt
			}
		}
	}
}

func carryForwardMaskingRuleSalts(existingPayload string, incoming *storepb.MaskingRulePolicy) error {
	existing := &storepb.MaskingRulePolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(existingPayload), existing); err != nil {
		return errors.Wrap(err, "failed to unmarshal existing masking rule policy")
	}
	preserveMaskingRuleSalts(existing, incoming)
	return nil
}

// CreatePolicy creates a policy in a specific resource.
func (s *OrgPolicyService) CreatePolicy(ctx context.Context, req *connect.Request[v1pb.CreatePolicyRequest]) (*connect.Response[v1pb.Policy], error) {
	if req.Msg.Policy == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("policy must be set"))
	}

	if err := s.checkPolicyFeatureGuard(ctx, req.Msg.Policy.Type); err != nil {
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
	return connect.NewResponse(response), nil
}

// UpdatePolicy updates a policy in a specific resource.
func (s *OrgPolicyService) UpdatePolicy(ctx context.Context, req *connect.Request[v1pb.UpdatePolicyRequest]) (*connect.Response[v1pb.Policy], error) {
	if req.Msg.Policy == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("policy must be set"))
	}

	if err := s.checkPolicyFeatureGuard(ctx, req.Msg.Policy.Type); err != nil {
		return nil, err
	}

	policy, parent, err := s.findPolicyMessage(ctx, req.Msg.Policy.Name)
	if err != nil {
		connectErr := connect.CodeOf(err)
		if connectErr == connect.CodeNotFound && req.Msg.AllowMissing {
			response, err := s.CreatePolicy(ctx, connect.NewRequest(&v1pb.CreatePolicyRequest{
				Parent: parent,
				Policy: req.Msg.Policy,
			}))
			if err != nil {
				return nil, err
			}
			return response, nil
		}
		return nil, err
	}

	var perm permission.Permission
	switch policy.Type {
	case storepb.Policy_MASKING_EXEMPTION:
		perm = permission.PoliciesUpdateMaskingExemptionPolicy
	case storepb.Policy_MASKING_RULE:
		perm = permission.PoliciesUpdateMaskingRulePolicy
	default:
		perm = permission.PoliciesUpdate
	}
	if err := s.checkPolicyPermission(ctx, req, perm, policy); err != nil {
		return nil, err
	}

	if req.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask must be set"))
	}

	patch := &store.UpdatePolicyMessage{
		ResourceType: policy.ResourceType,
		Type:         policy.Type,
		Resource:     policy.Resource,
		Workspace:    policy.Workspace,
	}
	for _, path := range req.Msg.UpdateMask.Paths {
		switch path {
		case "inherit_from_parent":
			patch.InheritFromParent = &req.Msg.Policy.InheritFromParent
		case
			"rollout_policy",
			"disable_copy_data_policy",
			"masking_rule_policy",
			"masking_exemption_policy",
			"restrict_issue_creation_for_sql_review_policy",
			"tag_policy",
			"data_source_query_policy",
			"export_data_policy",
			"query_data_policy",
			"review_rule_policy",
			"review_ai_policy":
			if !pathMatchType(path, policy.Type) {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid path %s for policy type %s", path, policy.Type.String()))
			}
			// The payload is serialized by the type the request declares, so a
			// request that names another type would store that type's empty
			// payload under this policy.
			if requestType, err := convertV1PBToStorePBPolicyType(req.Msg.Policy.Type); err != nil || requestType != policy.Type {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("policy type %s does not match the policy's type %s", req.Msg.Policy.Type, policy.Type))
			}
			if err := validatePolicyPayload(policy.Type, req.Msg.Policy); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid policy"))
			}
			payloadStr, err := s.convertPolicyPayloadToStringWithExisting(ctx, req.Msg.Policy, policy.Payload)
			if err != nil {
				return nil, err
			}
			patch.Payload = &payloadStr
		case "enforce":
			patch.Enforce = &req.Msg.Policy.Enforce
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unexpected path %s", path))
		}
	}

	p, err := s.store.UpdatePolicy(ctx, patch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	response, err := convertToPolicy(p)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if mcpSession(ctx) {
		stripMaskingRuleSalts(response)
	}

	return connect.NewResponse(response), nil
}

func pathMatchType(path string, policyType storepb.Policy_Type) bool {
	switch policyType {
	case storepb.Policy_ROLLOUT:
		return path == "rollout_policy"
	case storepb.Policy_MASKING_RULE:
		return path == "masking_rule_policy"
	case storepb.Policy_MASKING_EXEMPTION:
		return path == "masking_exemption_policy"
	case storepb.Policy_TAG:
		return path == "tag_policy"
	case storepb.Policy_QUERY_DATA:
		return path == "query_data_policy"
	case storepb.Policy_REVIEW_RULE:
		return path == "review_rule_policy"
	case storepb.Policy_REVIEW_AI:
		return path == "review_ai_policy"
	default:
		return false
	}
}

// DeletePolicy deletes a policy for a specific resource.
func (s *OrgPolicyService) DeletePolicy(ctx context.Context, req *connect.Request[v1pb.DeletePolicyRequest]) (*connect.Response[emptypb.Empty], error) {
	policy, _, err := s.findPolicyMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}

	var perm permission.Permission
	switch policy.Type {
	case storepb.Policy_MASKING_EXEMPTION:
		perm = permission.PoliciesDeleteMaskingExemptionPolicy
	case storepb.Policy_MASKING_RULE:
		perm = permission.PoliciesDeleteMaskingRulePolicy
	default:
		perm = permission.PoliciesDelete
	}
	if err := s.checkPolicyPermission(ctx, req, perm, policy); err != nil {
		return nil, err
	}

	if err := s.store.DeletePolicy(ctx, policy); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&emptypb.Empty{}), nil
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
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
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
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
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
		return nil, "", connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid request %s", policyName))
	}

	policyParent := tokens[0]
	if strings.HasSuffix(policyParent, "/") {
		policyParent = policyParent[:(len(policyParent) - 1)]
	}
	resourceType, resource, err := common.GetPolicyResourceTypeAndResource(policyParent)
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if resource == nil {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("resource for %s must be specific", resourceType))
	}

	// Parse the policy type from the string in the policy name
	v1PolicyType, ok := v1pb.PolicyType_value[strings.ToUpper(tokens[1])]
	if !ok {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid policy type %v", tokens[1]))
	}

	policyType, err := convertV1PBToStorePBPolicyType(v1pb.PolicyType(v1PolicyType))
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInvalidArgument, err)
	}

	policy, err := s.store.GetPolicy(ctx, &store.FindPolicyMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		ResourceType: &resourceType,
		Type:         &policyType,
		Resource:     resource,
	})
	if err != nil {
		return nil, policyParent, connect.NewError(connect.CodeInternal, err)
	}
	if policy == nil {
		return nil, policyParent, connect.NewError(connect.CodeNotFound, errors.Errorf("policy %q not found", policyName))
	}

	return policy, policyParent, nil
}

func (s *OrgPolicyService) createPolicyMessage(ctx context.Context, req *connect.Request[v1pb.CreatePolicyRequest]) (*v1pb.Policy, error) {
	parent := req.Msg.Parent
	policy := req.Msg.Policy

	resourceType, _, err := common.GetPolicyResourceTypeAndResource(parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	policyType, err := convertV1PBToStorePBPolicyType(policy.Type)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	if err := validatePolicyType(policyType, resourceType); err != nil {
		return nil, err
	}

	if err := validatePolicyPayload(policyType, policy); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid policy"))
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

	var perm permission.Permission
	switch create.Type {
	case storepb.Policy_MASKING_EXEMPTION:
		perm = permission.PoliciesCreateMaskingExemptionPolicy
	case storepb.Policy_MASKING_RULE:
		perm = permission.PoliciesCreateMaskingRulePolicy
	default:
		perm = permission.PoliciesCreate
	}
	if err := s.checkPolicyPermission(ctx, req, perm, create); err != nil {
		return nil, err
	}

	p, err := s.store.CreatePolicy(ctx, create)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	response, err := convertToPolicy(p)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return response, nil
}

func (s *OrgPolicyService) checkPolicyPermission(ctx context.Context, req connect.AnyRequest, perm permission.Permission, policy *store.PolicyMessage) error {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}

	projectIDs := []string{}
	if policy.ResourceType == storepb.Policy_PROJECT {
		projectID, err := common.GetProjectID(policy.Resource)
		if err != nil {
			return connect.NewError(connect.CodeInternal, errors.Errorf("failed to get project id from %v", policy.Resource))
		}
		projectIDs = append(projectIDs, projectID)
	}

	ok, err := s.iamManager.CheckPermission(ctx, perm, user, common.GetWorkspaceIDFromContext(ctx), projectIDs...)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Errorf("failed to check permission with error: %v", err.Error()))
	}
	if !ok {
		err := permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", perm))
		if detail, detailErr := connect.NewErrorDetail(&v1pb.PermissionDeniedDetail{
			Method:              req.Spec().Procedure,
			RequiredPermissions: []string{string(perm)},
		}); detailErr == nil {
			err.AddDetail(detail)
		}
		return err
	}
	return nil
}

func validatePolicyType(policyType storepb.Policy_Type, policyResourceType storepb.Policy_Resource) error {
	allowedTypes, ok := allowedResourceTypes[policyType]
	if !ok {
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unknown policy type %v", policyType))
	}
	if slices.Contains(allowedTypes, policyResourceType) {
		return nil
	}
	return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("policy %v is not allowed in resource %v", policyType, policyResourceType))
}

func (s *OrgPolicyService) checkPolicyFeatureGuard(ctx context.Context, policyType v1pb.PolicyType) error {
	var feature v1pb.PlanFeature
	switch policyType {
	case v1pb.PolicyType_DATA_QUERY:
		feature = v1pb.PlanFeature_FEATURE_QUERY_POLICY
	case v1pb.PolicyType_REVIEW_AI:
		feature = v1pb.PlanFeature_FEATURE_AI_SQL_REVIEW
	default:
		return nil
	}
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), feature); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return nil
}

func validatePolicyPayload(policyType storepb.Policy_Type, policy *v1pb.Policy) error {
	switch policyType {
	case storepb.Policy_MASKING_RULE:
		maskingRulePolicy, ok := policy.Policy.(*v1pb.Policy_MaskingRulePolicy)
		if !ok {
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unmatched policy type %v and policy %v", policyType, policy.Policy))
		}
		if maskingRulePolicy.MaskingRulePolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("masking rule policy must be set"))
		}
		for _, rule := range maskingRulePolicy.MaskingRulePolicy.Rules {
			if rule.Id == "" {
				return connect.NewError(connect.CodeInvalidArgument, errors.New("masking rule must have ID set"))
			}
			if rule.Condition == nil {
				return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("masking rule %q must have condition set", rule.Id))
			}
			if _, err := common.ValidateMaskingRuleCELExpr(rule.Condition.Expression); err != nil {
				return connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid masking rule expression"))
			}
			hasSemanticType := rule.GetSemanticType() != "" //nolint:staticcheck // validates mutual exclusion with legacy semantic_type rules
			hasAlgorithm := rule.GetAlgorithm() != nil
			if hasSemanticType && hasAlgorithm {
				return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("masking rule %q cannot set both semantic_type and algorithm", rule.Id))
			}
			if hasAlgorithm {
				if err := validateStoreAlgorithm(convertAlgorithm(rule.GetAlgorithm())); err != nil {
					return connect.NewError(connect.CodeInvalidArgument, err)
				}
			}
		}
	case storepb.Policy_MASKING_EXEMPTION:
		maskingExemptionPolicy, ok := policy.Policy.(*v1pb.Policy_MaskingExemptionPolicy)
		if !ok {
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unmatched policy type %v and policy %v", policyType, policy.Policy))
		}
		if maskingExemptionPolicy.MaskingExemptionPolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("masking exception policy must be set"))
		}
		for _, exemption := range maskingExemptionPolicy.MaskingExemptionPolicy.Exemptions {
			if _, err := common.ValidateMaskingExemptionCELExpr(exemption.Condition); err != nil {
				return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid masking exemption expression: %v", err))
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
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unmatched policy type %v and policy %v", policyType, policy.Policy))
		}
		if reviewRulePolicy.ReviewRulePolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("review rule policy must be set"))
		}
		if err := validateReviewRules(reviewRulePolicy.ReviewRulePolicy.Rules); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
		}
	case storepb.Policy_REVIEW_AI:
		reviewAIPolicy, ok := policy.Policy.(*v1pb.Policy_ReviewAiPolicy)
		if !ok {
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unmatched policy type %v and policy %v", policyType, policy.Policy))
		}
		if reviewAIPolicy.ReviewAiPolicy == nil {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("AI review policy must be set"))
		}
		if err := validateReviewAIPolicyContent(reviewAIPolicy.ReviewAiPolicy.Content); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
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
	return s.convertPolicyPayloadToStringWithExisting(ctx, policy, "")
}

func (s *OrgPolicyService) convertPolicyPayloadToStringWithExisting(ctx context.Context, policy *v1pb.Policy, existingPayload string) (string, error) {
	switch policy.Type {
	case v1pb.PolicyType_ROLLOUT_POLICY:
		rolloutPolicy := convertToStorePBRolloutPolicy(policy.GetRolloutPolicy())
		payloadBytes, err := protojson.Marshal(rolloutPolicy)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal rollout policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_TAG:
		tagPolicy := &storepb.TagPolicy{
			Tags: policy.GetTagPolicy().Tags,
		}
		payloadBytes, err := protojson.Marshal(tagPolicy)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal tag policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_DATA_QUERY:
		payload, err := convertToQueryDataPolicyPayload(policy.GetQueryDataPolicy())
		if err != nil {
			return "", err
		}
		// Check license for both query policy and restrict copying data features
		if policy.GetQueryDataPolicy() != nil && policy.GetQueryDataPolicy().DisableCopyData {
			if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_RESTRICT_COPYING_DATA); err != nil {
				return "", connect.NewError(connect.CodePermissionDenied, err)
			}
		}
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_QUERY_POLICY); err != nil {
			return "", connect.NewError(connect.CodePermissionDenied, err)
		}
		payloadBytes, err := protojson.Marshal(payload)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_REVIEW_RULE:
		payload := convertToStorePBReviewRulePolicy(policy.GetReviewRulePolicy())
		payloadBytes, err := protojson.Marshal(payload)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal review rule policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_REVIEW_AI:
		payloadBytes, err := protojson.Marshal(convertToStorePBReviewAIPolicy(policy.GetReviewAiPolicy()))
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal AI review policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_MASKING_RULE:
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING); err != nil {
			return "", connect.NewError(connect.CodePermissionDenied, err)
		}
		payload := convertToStorePBMskingRulePolicy(policy.GetMaskingRulePolicy())
		if mcpSession(ctx) && existingPayload != "" {
			if err := carryForwardMaskingRuleSalts(existingPayload, payload); err != nil {
				return "", connect.NewError(connect.CodeInternal, err)
			}
		}
		payloadBytes, err := protojson.Marshal(payload)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal masking rule policy")
		}
		return string(payloadBytes), nil
	case v1pb.PolicyType_MASKING_EXEMPTION:
		if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING); err != nil {
			return "", connect.NewError(connect.CodePermissionDenied, err)
		}
		payload, err := convertToStorePBMaskingExemptionPolicyPayload(policy.GetMaskingExemptionPolicy())
		if err != nil {
			return "", connect.NewError(connect.CodeInvalidArgument, err)
		}
		payloadBytes, err := protojson.Marshal(payload)
		if err != nil {
			return "", errors.Wrap(err, "failed to marshal masking exemption policy")
		}
		return string(payloadBytes), nil
	default:
	}

	return "", connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid policy %v", policy.Type))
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

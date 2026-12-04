package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

const (
	// maskingRulesApply is the fixed text of the masking form. It is one line,
	// so it goes in the message whenever a line is left.
	maskingRulesApply = "First matching rule decides; unmatched columns keep their own mask."

	// maskingRulesEffect is the change's effect on the user: masking applies to
	// their own queries too.
	maskingRulesEffect             = "can unmask data, for you too"
	maskingRulesUnmask             = "This " + maskingRulesEffect + "."
	maskingRulesQuestion           = "Change the masking rules"
	maskingRulesQuestionWithEffect = maskingRulesQuestion + " (" + maskingRulesEffect + ")"
)

var maskingRules = adminRules{
	name:     "the masking rules",
	read:     "call_api OrgPolicyService/GetPolicy",
	question: maskingRulesQuestion,
	apply:    maskingRulesApply,
	replace:  "add a rule under a new UUID before removing the one it replaces (two rules cannot share an id)",
}

// maskingRulesPath is where the rules sit in an UpdatePolicyRequest, as
// maskingRequestFields names them.
const maskingRulesPath = "policy.masking_rule_policy.rules"

// maskingRequestFields are the UpdatePolicyRequest fields the masking entry
// takes: what the console's rule editor writes, and policy.enforce and
// policy.resource_type, which GetPolicy returns and this write ignores. A
// request that sets any other field is refused before the form, since the form
// could not state it.
var maskingRequestFields = map[string]bool{
	"policy":                                                       true,
	"policy.name":                                                  true,
	"policy.type":                                                  true,
	"policy.enforce":                                               true,
	"policy.resource_type":                                         true,
	"policy.masking_rule_policy":                                   true,
	maskingRulesPath:                                               true,
	maskingRulesPath + ".id":                                       true,
	maskingRulesPath + ".condition":                                true,
	maskingRulesPath + ".condition.expression":                     true,
	maskingRulesPath + ".condition.title":                          true,
	maskingRulesPath + ".semantic_type":                            true,
	maskingRulesPath + ".algorithm":                                true,
	maskingRulesPath + ".algorithm.full_mask":                      true,
	maskingRulesPath + ".algorithm.full_mask.substitution":         true,
	maskingRulesPath + ".algorithm.range_mask":                     true,
	maskingRulesPath + ".algorithm.range_mask.slices":              true,
	maskingRulesPath + ".algorithm.range_mask.slices.start":        true,
	maskingRulesPath + ".algorithm.range_mask.slices.end":          true,
	maskingRulesPath + ".algorithm.range_mask.slices.substitution": true,
	maskingRulesPath + ".algorithm.md5_mask":                       true,
	maskingRulesPath + ".algorithm.md5_mask.salt":                  true,
	maskingRulesPath + ".algorithm.inner_outer_mask":               true,
	maskingRulesPath + ".algorithm.inner_outer_mask.prefix_len":    true,
	maskingRulesPath + ".algorithm.inner_outer_mask.suffix_len":    true,
	maskingRulesPath + ".algorithm.inner_outer_mask.type":          true,
	maskingRulesPath + ".algorithm.inner_outer_mask.substitution":  true,
	maskingRulesPath + ".algorithm.sha256_mask":                    true,
	"update_mask":       true,
	"update_mask.paths": true,
	"allow_missing":     true,
}

// maskingRulesChange is a request to replace the workspace's masking rules.
type maskingRulesChange struct {
	request *v1pb.UpdatePolicyRequest
}

func (*maskingRulesChange) confirmedProcedure() string {
	return v1connect.OrgPolicyServiceUpdatePolicyProcedure
}

func (c *maskingRulesChange) confirmedResource() string { return c.request.GetPolicy().GetName() }

func (s *Server) administerMaskingRules(ctx context.Context, req *mcp.CallToolRequest, input AdministerWorkspaceInput) (*mcp.CallToolResult, any, error) {
	link := s.consoleLink(ctx, "global-masking")
	change, err := parseMaskingRulesChange(input.Body, getWorkspaceID(ctx), link)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	unasked := unaskedWrite{
		tool:      "administer_workspace",
		notDone:   "the masking rules were not changed",
		inConsole: "change them signed in to the Bytebase console: " + link,
	}
	if refused := s.refuseWithoutForm(ctx, req, change, unasked); refused != nil {
		return refused, nil, nil
	}

	// Read on both rounds: the form describes the rules and types as stored now,
	// and an answer is acted on only while they read as they did when the user
	// was asked.
	stored, found, err := s.readMaskingRules(ctx, change.confirmedResource())
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if !found && !change.request.GetAllowMissing() {
		return formatToolError(&toolError{
			Code:       "INVALID_REQUEST",
			Message:    "this workspace has no masking rules stored yet, so the policy is created and the request needs allowMissing set",
			Suggestion: "send the same request with allowMissing: true",
		}), nil, nil
	}
	types, storedTypes, err := s.readSemanticTypes(ctx)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	diff, err := diffMaskingRules(stored, change.request.GetPolicy().GetMaskingRulePolicy().GetRules(), types, link)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if len(diff.changes) == 0 {
		text := "Nothing to change: the request holds the masking rules as they are stored.\nMasking rules: " + link
		return textResult(text), &AdministerWorkspaceOutput{OperationID: input.OperationID, Message: text, Link: link}, nil
	}
	form, err := maskingRulesForm(ctx, diff, link)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	digest := maskingFormDigest(form, change.request, stored, storedTypes)
	if result := s.confirmAdminChange(ctx, req, change, digest, form, maskingRules, unasked, "the masking rules, the semantic types or this request"); result != nil {
		return result, nil, nil
	}

	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: change.confirmedProcedure(),
		Resource:  change.confirmedResource(),
	})
	body, err := protojson.Marshal(change.request)
	if err != nil {
		return formatToolError(errors.Wrap(err, "failed to build the update")), nil, nil
	}
	resp, err := s.apiRequest(confirmedCtx, change.confirmedProcedure(), json.RawMessage(body))
	if err != nil {
		return formatToolError(errors.Wrap(err, "failed to update the masking rules")), nil, nil
	}
	if resp.Status >= http.StatusBadRequest {
		return formatToolError(errors.Errorf("failed to update the masking rules: HTTP %d: %s", resp.Status, parseError(resp.Body))), nil, nil
	}
	text := fmt.Sprintf("Applied: the masking rules now hold %s. %s\nMasking rules: %s", countRules(len(diff.requested)), maskingRulesApply, link)
	return textResult(text), &AdministerWorkspaceOutput{OperationID: input.OperationID, Changed: true, Message: text, Link: link}, nil
}

func parseMaskingRulesChange(body map[string]any, workspace, link string) (*maskingRulesChange, error) {
	// The masking rules change through one update mask path, which the tool
	// sets. Protojson reads a field mask only in its JSON form, so the path as
	// the API names it is taken too.
	body = maps.Clone(body)
	for _, key := range []string{"updateMask", "update_mask"} {
		if body[key] == "masking_rule_policy" {
			body[key] = "maskingRulePolicy"
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, &toolError{Code: "INVALID_REQUEST", Message: "the request body could not be read: " + err.Error()}
	}
	request := &v1pb.UpdatePolicyRequest{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, request); err != nil {
		return nil, &toolError{Code: "INVALID_REQUEST", Message: "the request body is not an UpdatePolicyRequest: " + err.Error()}
	}
	want := common.WorkspacePrefix + workspace + "/" + common.PolicyNamePrefix + "masking_rule"
	if name := request.GetPolicy().GetName(); name != want || request.GetPolicy().GetType() != v1pb.PolicyType_MASKING_RULE {
		return nil, &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("administer_workspace does not change the policy %q of type %s", name, request.GetPolicy().GetType()),
			Suggestion: "it changes this workspace's masking rules, " + want + " with type MASKING_RULE; change other policies signed in to the Bytebase console",
		}
	}
	if request.GetPolicy().GetMaskingRulePolicy() == nil {
		return nil, &toolError{
			Code:       "INVALID_REQUEST",
			Message:    "the request has no policy.maskingRulePolicy, so it holds no rule list",
			Suggestion: "send the whole rule list in policy.maskingRulePolicy.rules: the rules GetPolicy returns, with the user's change made",
		}
	}
	if paths := request.GetUpdateMask().GetPaths(); len(paths) > 0 && !slices.Equal(paths, []string{"masking_rule_policy"}) {
		return nil, &toolError{
			Code:       "INVALID_REQUEST",
			Message:    fmt.Sprintf("the request's updateMask is %q, and the masking rules change through masking_rule_policy alone", paths),
			Suggestion: "leave updateMask out: the tool sets it",
		}
	}
	request.UpdateMask = &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}}
	if field := unlistedField(request.ProtoReflect(), "", maskingRequestFields); field != "" {
		return nil, &toolError{
			Code:       "FIELD_NOT_SUPPORTED",
			Message:    fmt.Sprintf("the request sets %s, which administer_workspace does not change", field),
			Suggestion: "send policy.name, policy.type, updateMask, allowMissing and each rule's id, condition.expression, condition.title and algorithm (or preserved legacy semanticType) only, or change the rules signed in to the Bytebase console: " + link,
		}
	}
	if err := checkMaskingRules(request.GetPolicy().GetMaskingRulePolicy().GetRules()); err != nil {
		return nil, err
	}
	return &maskingRulesChange{request: request}, nil
}

// checkMaskingRules refuses what the handler would refuse or fail on, so the
// user is never asked about a write that cannot happen. It also refuses two
// rules with one id, which the handler stores but the console cannot edit: it
// finds a rule by its id.
func checkMaskingRules(rules []*v1pb.MaskingRulePolicy_MaskingRule) error {
	ids := make(map[string]bool, len(rules))
	for i, rule := range rules {
		switch {
		case rule.GetId() == "":
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d has no id", i+1),
				Suggestion: "keep each stored rule's id, and give each new rule a new UUID",
			}
		case ids[rule.GetId()]:
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("two rules have the id %q", rule.GetId()),
				Suggestion: "keep each stored rule's id, and give each new rule a new UUID",
			}
		case rule.GetCondition() == nil:
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d has no condition", i+1),
				Suggestion: "give each rule a condition.expression, the CEL the console's rule editor writes",
			}
		case rule.GetAlgorithm() != nil && legacyRuleSemanticType(rule) != "":
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d sets both algorithm and semanticType", i+1),
				Suggestion: "set algorithm only (semanticType is deprecated); to migrate a legacy rule, set algorithm and clear semanticType",
			}
		}
		ids[rule.GetId()] = true
		if _, err := common.ValidateMaskingRuleCELExpr(rule.GetCondition().GetExpression()); err != nil {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's condition %q is not a masking rule condition: %v", i+1, rule.GetCondition().GetExpression(), err),
				Suggestion: "use the variables the masking rule condition takes, such as resource.environment_id, resource.database_name, resource.schema_name, resource.table_name, resource.column_name, resource.semantic_type and resource.classification_level",
			}
		}
	}
	return nil
}

// checkMaskingAlgorithm validates a masking algorithm authored on a new or
// changed rule. Untouched stored rules are not run through it so legacy md5Mask
// or imperfect stored algorithms can be preserved verbatim while other rules change.
func checkMaskingAlgorithm(ruleNumber int, algorithm *v1pb.Algorithm) error {
	if algorithm == nil || algorithm.GetMask() == nil {
		return &toolError{
			Code:       "INVALID_REQUEST",
			Message:    fmt.Sprintf("rule %d has no algorithm", ruleNumber),
			Suggestion: "set algorithm.fullMask, algorithm.rangeMask, algorithm.innerOuterMask, or algorithm.sha256Mask",
		}
	}
	switch m := algorithm.GetMask().(type) {
	case *v1pb.Algorithm_FullMask_:
		if len(m.FullMask.GetSubstitution()) > 16 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's fullMask.substitution exceeds the 16-byte limit", ruleNumber),
				Suggestion: "use a substitution of at most 16 bytes, or leave it empty for the default ******",
			}
		}
	case *v1pb.Algorithm_RangeMask_:
		slices := m.RangeMask.GetSlices()
		if len(slices) == 0 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's rangeMask has no slices", ruleNumber),
				Suggestion: "add at least one slice with start, end and substitution, or use fullMask, innerOuterMask, or sha256Mask",
			}
		}
		for j, sl := range slices {
			if sl == nil {
				return &toolError{
					Code:       "INVALID_REQUEST",
					Message:    fmt.Sprintf("rule %d's rangeMask slice %d is empty", ruleNumber, j+1),
					Suggestion: "give each slice start, end and substitution",
				}
			}
			start, end := sl.GetStart(), sl.GetEnd()
			if (start >= 0 && end >= 0 && start >= end) || (start < 0 && end < 0 && start >= end) {
				return &toolError{
					Code:       "INVALID_REQUEST",
					Message:    fmt.Sprintf("rule %d's rangeMask slice %d must have start (%d) less than end (%d)", ruleNumber, j+1, start, end),
					Suggestion: "ensure start is less than end in each rangeMask slice",
				}
			}
			if start < 0 && end >= 0 {
				return &toolError{
					Code:       "INVALID_REQUEST",
					Message:    fmt.Sprintf("rule %d's rangeMask slice %d cannot have negative start (%d) with non-negative end (%d)", ruleNumber, j+1, start, end),
					Suggestion: "use non-negative bounds or negative bounds for both start and end",
				}
			}
		}
	case *v1pb.Algorithm_InnerOuterMask_:
		switch m.InnerOuterMask.GetType() {
		case v1pb.Algorithm_InnerOuterMask_INNER, v1pb.Algorithm_InnerOuterMask_OUTER:
		default:
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's innerOuterMask.type must be INNER or OUTER", ruleNumber),
				Suggestion: "set innerOuterMask.type to INNER or OUTER",
			}
		}
		if m.InnerOuterMask.GetPrefixLen() < 0 || m.InnerOuterMask.GetSuffixLen() < 0 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's innerOuterMask prefixLen and suffixLen must be non-negative", ruleNumber),
				Suggestion: "set prefixLen and suffixLen to 0 or greater",
			}
		}
		if m.InnerOuterMask.GetType() == v1pb.Algorithm_InnerOuterMask_OUTER &&
			m.InnerOuterMask.GetPrefixLen() == 0 && m.InnerOuterMask.GetSuffixLen() == 0 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's outer innerOuterMask requires prefixLen or suffixLen greater than 0", ruleNumber),
				Suggestion: "set prefixLen or suffixLen to at least 1, or use INNER or fullMask",
			}
		}
		if m.InnerOuterMask.GetSubstitution() == "" {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's innerOuterMask.substitution cannot be empty", ruleNumber),
				Suggestion: "set innerOuterMask.substitution to a non-empty string of at most 16 bytes (e.g. \"*\")",
			}
		}
		if len(m.InnerOuterMask.GetSubstitution()) > 16 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's innerOuterMask.substitution exceeds the 16-byte limit", ruleNumber),
				Suggestion: "use a substitution of at most 16 bytes",
			}
		}
	case *v1pb.Algorithm_Sha256Mask:
	case *v1pb.Algorithm_Md5Mask:
		return &toolError{
			Code:       "INVALID_REQUEST",
			Message:    fmt.Sprintf("rule %d uses deprecated md5Mask", ruleNumber),
			Suggestion: "use algorithm.sha256Mask instead; md5Mask is only preserved on untouched stored rules",
		}
	default:
		return &toolError{
			Code:       "INVALID_REQUEST",
			Message:    fmt.Sprintf("rule %d has an unsupported algorithm", ruleNumber),
			Suggestion: "set algorithm.fullMask, algorithm.rangeMask, algorithm.innerOuterMask, or algorithm.sha256Mask",
		}
	}
	return nil
}

// readMaskingRules reads the stored masking rules with the user's permissions.
// found is false for a workspace that never saved one.
func (s *Server) readMaskingRules(ctx context.Context, name string) ([]*v1pb.MaskingRulePolicy_MaskingRule, bool, error) {
	resp, err := s.apiRequest(ctx, v1connect.OrgPolicyServiceGetPolicyProcedure, map[string]any{"name": name})
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to read the masking rules")
	}
	if resp.Status == http.StatusNotFound {
		return nil, false, nil
	}
	if err := checkAPIResponse(resp, "read the masking rules", "bb.policies.getMaskingRulePolicy"); err != nil {
		return nil, false, err
	}
	policy := &v1pb.Policy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(resp.Body, policy); err != nil {
		return nil, false, errors.Wrap(err, "failed to parse the masking rules")
	}
	return policy.GetMaskingRulePolicy().GetRules(), true, nil
}

// readSemanticTypes reads the workspace's semantic types with the user's
// permissions. A workspace that stores none has only the built-in types.
func (s *Server) readSemanticTypes(ctx context.Context) (map[string]*storepb.SemanticTypeSetting_SemanticType, []*v1pb.SemanticTypeSetting_SemanticType, error) {
	resp, err := s.apiRequest(ctx, v1connect.SettingServiceGetSettingProcedure, map[string]any{"name": common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String()})
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to read the semantic types")
	}
	if resp.Status == http.StatusNotFound {
		types, err := semanticTypesFromSetting(nil)
		return types, nil, err
	}
	if err := checkAPIResponse(resp, "read the semantic types", "bb.settings.get"); err != nil {
		return nil, nil, err
	}
	setting := &v1pb.Setting{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(resp.Body, setting); err != nil {
		return nil, nil, errors.Wrap(err, "failed to parse the semantic types")
	}
	stored := setting.GetValue().GetSemanticType().GetTypes()
	types, err := semanticTypesFromSetting(stored)
	return types, stored, err
}

// semanticTypesFromSetting maps the semantic types masking reads by their ID:
// the stored types and the built-in ones.
func semanticTypesFromSetting(stored []*v1pb.SemanticTypeSetting_SemanticType) (map[string]*storepb.SemanticTypeSetting_SemanticType, error) {
	converted := make([]*storepb.SemanticTypeSetting_SemanticType, 0, len(stored))
	for _, semanticType := range stored {
		c, err := storeSemanticType(semanticType)
		if err != nil {
			return nil, err
		}
		converted = append(converted, c)
	}
	types := make(map[string]*storepb.SemanticTypeSetting_SemanticType)
	for _, semanticType := range masker.WithBuiltinSemanticTypes(converted) {
		types[semanticType.GetId()] = semanticType
	}
	return types, nil
}

// storeSemanticType converts an API semantic type to the store's message,
// which has the same fields, so the masker builds it as masking does.
func storeSemanticType(semanticType *v1pb.SemanticTypeSetting_SemanticType) (*storepb.SemanticTypeSetting_SemanticType, error) {
	encoded, err := protojson.Marshal(semanticType)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read a semantic type")
	}
	stored := &storepb.SemanticTypeSetting_SemanticType{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, stored); err != nil {
		return nil, errors.Wrap(err, "failed to read a semantic type")
	}
	return stored, nil
}

// storeAlgorithm converts an API algorithm to the store's message, which has
// the same fields, so the masker builds it as masking does.
func storeAlgorithm(algorithm *v1pb.Algorithm) (*storepb.Algorithm, error) {
	if algorithm == nil {
		return nil, nil
	}
	encoded, err := protojson.Marshal(algorithm)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read an algorithm")
	}
	stored := &storepb.Algorithm{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, stored); err != nil {
		return nil, errors.Wrap(err, "failed to read an algorithm")
	}
	return stored, nil
}

// maskingRulesDiff is how a request changes the masking rules.
type maskingRulesDiff struct {
	// changes are the form's change lines: the removed rules, then the
	// requested rules that differ, in the order masking tries them. A change
	// that can show data unmasked has the effect.
	changes []formChange
	// requested are the rules as the request orders them, and marks say of
	// each whether it is new, changed or kept as stored.
	requested []*v1pb.MaskingRulePolicy_MaskingRule
	marks     []string
	// types describe each legacy rule's semantic type, and typeLabels memoizes
	// how the form names each of them.
	types      map[string]*storepb.SemanticTypeSetting_SemanticType
	typeLabels map[string]string
	// moves counts the kept rules the change lines call moved.
	moves int
	// conditions are the conditions of the stored and the requested rules, each
	// once. scopes memoizes their parses and texts how the form states them;
	// literals, byAttr and unruled find the conditions that may read as one
	// scope (indexLiterals).
	conditions []string
	scopes     map[string]*maskingScope
	texts      map[string]string
	literals   map[string][]string
	byAttr     map[string][]string
	unruled    []string
}

// diffMaskingRules compares the requested rule list with the stored one. Rules
// are matched by their condition, the text masking evaluates, as the approval
// rules are; a kept rule must keep its stored ID, so the form states every
// change the write makes.
//
// Masking gives a column the type of the first rule that matches it, and a
// column no rule matches keeps its own type. So a removed or moved rule can
// hand columns to a rule that masks them less, and so can a rule given a type
// that is not a full mask; these changes say they can unmask data.
func diffMaskingRules(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule, types map[string]*storepb.SemanticTypeSetting_SemanticType, link string) (*maskingRulesDiff, error) {
	// The request cannot carry such a field, so the write would drop it unstated.
	for _, rule := range stored {
		if field := unlistedField(rule.ProtoReflect(), maskingRulesPath, maskingRequestFields); field != "" {
			return nil, &toolError{
				Code:       "FIELD_NOT_SUPPORTED",
				Message:    fmt.Sprintf("a stored masking rule sets %s, which the confirmation form cannot show and the write would drop, so the masking rules were not changed", field),
				Suggestion: "change the rules signed in to the Bytebase console: " + link,
			}
		}
	}
	storedByCondition, duplicate, shared := rulesByCondition(stored)
	if shared {
		return nil, &toolError{
			Code:       "DUPLICATE_CONDITION",
			Message:    fmt.Sprintf("two stored masking rules have the condition %q, so the form could not tell which one changes", duplicate),
			Suggestion: "change the rules signed in to the Bytebase console: " + link,
		}
	}
	requestedByCondition, duplicate, shared := rulesByCondition(requested)
	if shared {
		return nil, &toolError{
			Code:       "DUPLICATE_CONDITION",
			Message:    fmt.Sprintf("two requested masking rules have the condition %q, and only the first could ever match", duplicate),
			Suggestion: "keep one rule per condition",
		}
	}
	for i, rule := range requested {
		condition := rule.GetCondition().GetExpression()
		before := storedByCondition[condition]
		if before != nil && before.GetId() != rule.GetId() {
			return nil, &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("the rule for %q has the id %q, and the stored rule for that condition has the id %q", condition, rule.GetId(), before.GetId()),
				Suggestion: "keep each stored rule's id, and give each new rule a new UUID",
			}
		}
		if rule.GetAlgorithm() != nil && legacyRuleSemanticType(rule) != "" {
			return nil, &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d sets both algorithm and semanticType", i+1),
				Suggestion: "set algorithm only (semanticType is deprecated); to migrate a legacy rule, set algorithm and clear semanticType",
			}
		}
		if before == nil && hasUnguardedClassificationUpperBound(condition) {
			return nil, &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's condition %q compares resource.classification_level with an upper bound without excluding unclassified columns (level 0)", i+1, condition),
				Suggestion: "add resource.classification_level > 0 && ... so unclassified columns (level 0) do not match",
			}
		}
		if before == nil || ruleMaskChanged(before, rule) {
			if st := legacyRuleSemanticType(rule); st != "" {
				return nil, &toolError{
					Code:       "INVALID_REQUEST",
					Message:    fmt.Sprintf("rule %d sets deprecated semanticType %q", i+1, st),
					Suggestion: "set algorithm (fullMask, rangeMask, innerOuterMask, or sha256Mask) instead; to match columns tagged with a semantic type, use resource.semantic_type in condition.expression",
				}
			}
			if err := checkMaskingAlgorithm(i+1, rule.GetAlgorithm()); err != nil {
				return nil, err
			}
		}
	}

	diff := &maskingRulesDiff{requested: requested, types: types}
	for _, rule := range stored {
		diff.conditions = append(diff.conditions, rule.GetCondition().GetExpression())
	}
	for _, rule := range requested {
		if condition := rule.GetCondition().GetExpression(); storedByCondition[condition] == nil {
			diff.conditions = append(diff.conditions, condition)
		}
	}
	var storedKept, requestedKept []string
	storedPlace := map[string]int{}
	for _, rule := range stored {
		condition := rule.GetCondition().GetExpression()
		if _, kept := requestedByCondition[condition]; kept {
			storedPlace[condition] = len(storedKept)
			storedKept = append(storedKept, condition)
			continue
		}
		diff.changes = append(diff.changes, formChange{
			text:   fmt.Sprintf("Remove, %s: %s", diff.rulePhrase(rule), diff.conditionText(condition)),
			effect: true,
		})
	}
	var kept []keptRule
	kinds := map[string]keptRule{}
	for i, rule := range requested {
		condition := rule.GetCondition().GetExpression()
		before := storedByCondition[condition]
		if before == nil {
			continue
		}
		requestedKept = append(requestedKept, condition)
		key := ruleMaskKey(rule)
		entry, ok := kinds[key]
		if !ok {
			entry = keptRule{kind: len(kinds), weak: !diff.masksEveryValue(rule)}
			kinds[key] = entry
		}
		entry.was = storedPlace[condition]
		entry.name = func() string {
			if rule.GetCondition().GetTitle() == "" {
				return fmt.Sprintf("rule %d (%s)", i+1, diff.rulePhrase(rule))
			}
			return fmt.Sprintf("%s (%s)", maskingRuleTitle(rule), diff.rulePhrase(rule))
		}
		entry.line = func(moved bool, passed string) string { return diff.keptRuleLine(before, rule, moved, i+1, passed) }
		kept = append(kept, entry)
	}
	// A kept rule outside the common order moved. When two rules trade places
	// either one moved, so each rule that traded order is priced as moved and
	// the common order leaves the cheapest moves. Nothing comes before a
	// masking form's rule list, so its changes have every row.
	inPlace, moved, costs := keptRuleLines(kept, descriptionLines, masksPassed)
	inOrder := longestCommonOrder(storedKept, requestedKept, costs)
	next := 0
	for i, rule := range requested {
		condition := rule.GetCondition().GetExpression()
		before := storedByCondition[condition]
		if before == nil {
			// An added rule's place is part of its change, and its line states
			// every field of the rule, its title after its place as in the
			// rule list: that list can be cut before the rule's row.
			line := fmt.Sprintf("Add rule %d", i+1)
			if title := rule.GetCondition().GetTitle(); title != "" {
				line += fmt.Sprintf(" %q", title)
			}
			line += fmt.Sprintf(", %s: %s", diff.rulePhrase(rule), diff.conditionText(condition))
			diff.changes = append(diff.changes, formChange{text: line, effect: !diff.masksEveryValue(rule)})
			diff.marks = append(diff.marks, "new")
			continue
		}
		change := formChange{text: inPlace[next], effect: ruleMaskChanged(before, rule) && !diff.masksEveryValue(rule)}
		if !inOrder[next] {
			change = formChange{text: moved[next], effect: true}
			diff.moves++
		}
		next++
		if change.text == "" {
			diff.marks = append(diff.marks, "kept")
			continue
		}
		diff.changes = append(diff.changes, change)
		diff.marks = append(diff.marks, "changed")
	}
	return diff, nil
}

// masksPassed counts the rules a masking rule's move passes. Only a full mask
// hides every value, so a rule with none is counted apart.
var masksPassed = passedWords{same: "with the same mask", weak: "with no full mask", other: "with other masks"}

// keptRuleLine states how a kept rule changes, one clause per field the form
// shows: the mask, the place and the title. It is empty for a rule that does
// not change. A move gives the rule's mask, unless the line states a change of
// it, and passed, what rulesPassed says of the rules it traded order with: the
// first matching rule decides a column's mask, and the rule list under the
// choice can be cut.
func (d *maskingRulesDiff) keptRuleLine(before, rule *v1pb.MaskingRulePolicy_MaskingRule, moved bool, position int, passed string) string {
	var clauses []string
	maskChanged := ruleMaskChanged(before, rule)
	if maskChanged {
		beforePhrase := d.rulePhrase(before)
		// Disambiguate migrating a legacy built-in semantic type (e.g. bb.default)
		// to an explicit algorithm when both read as "Full mask".
		if beforeST := legacyRuleSemanticType(before); beforeST != "" && masker.IsLegacyBuiltinSemanticTypeID(beforeST) && rule.GetAlgorithm() != nil {
			beforePhrase = fmt.Sprintf("legacy %q (%s)", beforeST, beforePhrase)
		}
		clauses = append(clauses, fmt.Sprintf("change mask, %s to %s", beforePhrase, d.rulePhrase(rule)))
	}
	if moved {
		clause := fmt.Sprintf("move to rule %d", position)
		if !maskChanged {
			clause += ", " + d.rulePhrase(rule)
		}
		clauses = append(clauses, clause+passed)
	}
	if title := rule.GetCondition().GetTitle(); title != before.GetCondition().GetTitle() {
		clauses = append(clauses, "rename to "+maskingRuleTitle(rule))
	}
	if len(clauses) == 0 {
		return ""
	}
	line := strings.Join(clauses, "; ")
	return fmt.Sprintf("%s%s: %s", strings.ToUpper(line[:1]), line[1:], d.conditionText(rule.GetCondition().GetExpression()))
}

func legacyRuleSemanticType(rule *v1pb.MaskingRulePolicy_MaskingRule) string {
	return rule.GetSemanticType() //nolint:staticcheck // backward compatibility for legacy semantic_type rules
}

func ruleMaskChanged(before, rule *v1pb.MaskingRulePolicy_MaskingRule) bool {
	return legacyRuleSemanticType(rule) != legacyRuleSemanticType(before) || !proto.Equal(rule.GetAlgorithm(), before.GetAlgorithm())
}

func ruleMaskKey(rule *v1pb.MaskingRulePolicy_MaskingRule) string {
	if alg := rule.GetAlgorithm(); alg != nil {
		if encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(alg); err == nil {
			return "alg:" + string(encoded)
		}
	}
	return "type:" + legacyRuleSemanticType(rule)
}

// rulePhrase names what rule applies to matching columns: its algorithm when
// set, or its legacy semantic type otherwise.
func (d *maskingRulesDiff) rulePhrase(rule *v1pb.MaskingRulePolicy_MaskingRule) string {
	if alg := rule.GetAlgorithm(); alg != nil {
		return algorithmPhrase(alg)
	}
	return d.typePhrase(legacyRuleSemanticType(rule))
}

// algorithmPhrase describes an explicit masking algorithm with every parameter
// that determines its masking output, so two distinct algorithms read apart.
func algorithmPhrase(alg *v1pb.Algorithm) string {
	switch m := alg.GetMask().(type) {
	case *v1pb.Algorithm_FullMask_:
		if sub := m.FullMask.GetSubstitution(); sub != "" {
			return fmt.Sprintf("Full mask (%q)", sub)
		}
		return "Full mask"
	case *v1pb.Algorithm_RangeMask_:
		slices := m.RangeMask.GetSlices()
		if len(slices) == 0 {
			return "Partial mask (no slices, masks nothing)"
		}
		parts := make([]string, 0, len(slices))
		for _, sl := range slices {
			parts = append(parts, fmt.Sprintf("[%d:%d]=%q", sl.GetStart(), sl.GetEnd(), sl.GetSubstitution()))
		}
		return fmt.Sprintf("Partial mask (%s)", strings.Join(parts, ", "))
	case *v1pb.Algorithm_InnerOuterMask_:
		name := "Inner/Outer mask"
		switch m.InnerOuterMask.GetType() {
		case v1pb.Algorithm_InnerOuterMask_INNER:
			name = "Inner mask"
		case v1pb.Algorithm_InnerOuterMask_OUTER:
			name = "Outer mask"
		default:
		}
		return fmt.Sprintf("%s (prefix %d, suffix %d, %q)", name, m.InnerOuterMask.GetPrefixLen(), m.InnerOuterMask.GetSuffixLen(), m.InnerOuterMask.GetSubstitution())
	case *v1pb.Algorithm_Sha256Mask:
		return "Hash (SHA-256)"
	case *v1pb.Algorithm_Md5Mask:
		return "Hash (MD5)"
	default:
		return "no algorithm (masks nothing)"
	}
}

// typePhrase names a rule's semantic type and what masking does with it. A
// rule with no type still matches, and leaves each column it matches to the
// column's own type.
func (d *maskingRulesDiff) typePhrase(id string) string {
	if id == "" {
		return "no type (each column's own type)"
	}
	semanticType, ok := d.types[id]
	if !ok {
		return fmt.Sprintf("%q (no such type, masks nothing)", id)
	}
	// A stored type cannot take a built-in ID (masker.WithBuiltinSemanticTypes
	// drops it), so the algorithm alone names a built-in type.
	if id == masker.DefaultSemanticTypeID || id == masker.DefaultPartialSemanticTypeID {
		return masker.AlgorithmName(semanticType.GetAlgorithm())
	}
	if d.typeLabels == nil {
		d.typeLabels = d.customTypeLabels()
	}
	return d.typeLabels[id]
}

// customTypeLabels names each stored type by its title and what masking does
// with it. Two types can share both, and a rule can be given either, so each
// of them is named with its ID as well.
func (d *maskingRulesDiff) customTypeLabels() map[string]string {
	labels, shared := make(map[string]string, len(d.types)), map[string]int{}
	for id, semanticType := range d.types {
		if id == masker.DefaultSemanticTypeID || id == masker.DefaultPartialSemanticTypeID {
			continue
		}
		does := "masks nothing"
		if m := d.typeMasker(id); m != nil && masker.MasksValues(m) {
			does = masker.AlgorithmName(semanticType.GetAlgorithm())
		}
		labels[id] = fmt.Sprintf("%q (%s", semanticType.GetTitle(), does)
		shared[labels[id]]++
	}
	for id, label := range labels {
		if shared[label] > 1 {
			label += fmt.Sprintf(", ID %q", id)
		}
		labels[id] = label + ")"
	}
	return labels
}

// masksEveryValue reports whether rule hides every value of the columns it
// matches.
func (d *maskingRulesDiff) masksEveryValue(rule *v1pb.MaskingRulePolicy_MaskingRule) bool {
	return masker.MasksEveryValue(d.ruleMasker(rule))
}

// ruleMasker returns the masker that rule applies, or nil for no mask, an
// unknown semantic type, or an algorithm masking cannot build.
func (d *maskingRulesDiff) ruleMasker(rule *v1pb.MaskingRulePolicy_MaskingRule) masker.Masker {
	if alg := rule.GetAlgorithm(); alg != nil {
		stored, err := storeAlgorithm(alg)
		if err != nil {
			return nil
		}
		m, err := masker.ForAlgorithm(stored, nil)
		if err != nil {
			return nil
		}
		return m
	}
	return d.typeMasker(legacyRuleSemanticType(rule))
}

// typeMasker returns the masker the semantic type id applies, or nil for no
// type, an unknown one, or one whose algorithm masking cannot build.
func (d *maskingRulesDiff) typeMasker(id string) masker.Masker {
	semanticType, ok := d.types[id]
	if id == "" || !ok {
		return nil
	}
	m, err := masker.ForSemanticType(semanticType)
	if err != nil {
		return nil
	}
	return m
}

func maskingRuleTitle(rule *v1pb.MaskingRulePolicy_MaskingRule) string {
	if title := rule.GetCondition().GetTitle(); title != "" {
		return fmt.Sprintf("%q", title)
	}
	return "untitled"
}

// maskingRulesForm builds the masking form. When a change can show data
// unmasked, the form says so on a line of its own, or in the question when
// that line does not fit.
func maskingRulesForm(ctx context.Context, diff *maskingRulesDiff, link string) (*adminForm, error) {
	rules := maskingRules
	if len(diff.requested) < 2 {
		rules.apply = ""
	}
	list := maskingRuleSection(diff)
	if form := rules.whole(ctx, maskingRulesQuestion, diff.changes, maskingRulesUnmask, list); form != nil {
		return form, nil
	}
	// A removal shows the effect and adding a full-mask rule does not, so
	// without this the message could state a rule's add whole and only count
	// its removal. The question may pass messageLineWidth: Claude Code cuts a
	// long row, which costs a narrow terminal only the account at its end.
	if form := rules.whole(ctx, maskingRulesQuestionWithEffect, diff.changes, "", list); form != nil {
		return form, nil
	}
	alone := func(change formChange) bool {
		return messageHolds(ctx, maskingRulesQuestion, change, maskingRulesUnmask) || messageHolds(ctx, maskingRulesQuestionWithEffect, change, "")
	}
	// A step is a request of its own, and its rules decide which of two rules
	// that trade places it calls moved. So a change with a move is offered no
	// steps, as on the approval form.
	eachAlone := diff.moves == 0 && !slices.ContainsFunc(diff.changes, func(change formChange) bool { return !alone(change) })
	return rules.listed(ctx, diff.changes, countLine(len(diff.changes), diff.marks, 0), maskingRulesUnmask, list, link, eachAlone)
}

// maskingRuleSection is what the description says of the rules a change leaves.
// Every line names its rule's type: the order decides which rule masks a
// column. A kept rule, which no change line shows, gives its scope. A new or
// changed one gives the CEL it stores, unless the description lists the
// changes itself, right above it.
func maskingRuleSection(diff *maskingRulesDiff) ruleSection {
	if len(diff.requested) == 0 {
		return ruleSection{empty: "No masking rule is left, so each column keeps its own mask."}
	}
	return ruleSection{name: "Masking rules", header: "The masking rules, in the order masking tries them:", total: len(diff.requested), rule: func(i int, listed bool) string {
		rule := diff.requested[i]
		line := fmt.Sprintf("%d. %s (%s), %s", i+1, maskingRuleTitle(rule), diff.marks[i], diff.rulePhrase(rule))
		switch {
		case diff.marks[i] == "kept":
			line += ": " + diff.conditionText(rule.GetCondition().GetExpression())
		case !listed:
			line += ": " + conditionText(rule.GetCondition().GetExpression())
		default:
		}
		return line
	}}
}

// maskingFormDigest binds an answer to the form, the request, and the stored
// rules and semantic types the form was built from, as an MCP session reads
// them: SettingService.GetSetting returns it no MD5 salt. A type's other
// settings show only as its algorithm's name, so the form alone does not
// cover them.
func maskingFormDigest(form *adminForm, request *v1pb.UpdatePolicyRequest, stored []*v1pb.MaskingRulePolicy_MaskingRule, types []*v1pb.SemanticTypeSetting_SemanticType) []byte {
	h := sha256.New()
	_, _ = h.Write(adminFormDigest(form, request))
	_, _ = h.Write(auth.MCPValueDigest(&v1pb.MaskingRulePolicy{Rules: stored}))
	_, _ = h.Write(auth.MCPValueDigest(&v1pb.SemanticTypeSetting{Types: types}))
	return h.Sum(nil)
}

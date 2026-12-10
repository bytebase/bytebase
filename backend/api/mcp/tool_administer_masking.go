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
	maskingRulesApply              = "First matching rule decides; unmatched columns keep their own mask."
	maskingRulesEffect             = "can unmask data, for you too"
	maskingRulesUnmask             = "This " + maskingRulesEffect + "."
	maskingRulesQuestion           = "Change the masking rules"
	maskingRulesQuestionWithEffect = maskingRulesQuestion + " (" + maskingRulesEffect + ")"
	maskingRulesPath               = "policy.masking_rule_policy.rules"
)

var (
	maskingRules = adminRules{
		name:     "the masking rules",
		read:     "call_api OrgPolicyService/GetPolicy",
		question: maskingRulesQuestion,
		apply:    maskingRulesApply,
		replace:  "add a rule under a new UUID before removing the one it replaces (two rules cannot share an id)",
	}
	masksPassed = passedWords{same: "with the same mask", weak: "with no full mask", other: "with other masks"}
	// policy.enforce and policy.resource_type are returned by GetPolicy and ignored on write.
	maskingRequestFields = func() map[string]bool {
		m := map[string]bool{
			"policy": true, "policy.name": true, "policy.type": true, "policy.enforce": true,
			"policy.resource_type": true, "policy.masking_rule_policy": true, maskingRulesPath: true,
			"update_mask": true, "update_mask.paths": true, "allow_missing": true,
		}
		for _, suffix := range []string{
			"id", "condition", "condition.expression", "condition.title", "semantic_type", "algorithm",
			"algorithm.full_mask", "algorithm.full_mask.substitution",
			"algorithm.range_mask", "algorithm.range_mask.slices",
			"algorithm.range_mask.slices.start", "algorithm.range_mask.slices.end", "algorithm.range_mask.slices.substitution",
			"algorithm.md5_mask", "algorithm.md5_mask.salt",
			"algorithm.inner_outer_mask", "algorithm.inner_outer_mask.prefix_len", "algorithm.inner_outer_mask.suffix_len",
			"algorithm.inner_outer_mask.type", "algorithm.inner_outer_mask.substitution", "algorithm.sha256_mask",
		} {
			m[maskingRulesPath+"."+suffix] = true
		}
		return m
	}()
)

type maskingRulesChange struct{ request *v1pb.UpdatePolicyRequest }

func (*maskingRulesChange) confirmedProcedure() string {
	return v1connect.OrgPolicyServiceUpdatePolicyProcedure
}
func (c *maskingRulesChange) confirmedResource() string { return c.request.GetPolicy().GetName() }
func ruleInvalidErr(msg, hint string) error {
	return &toolError{Code: "INVALID_REQUEST", Message: msg, Suggestion: hint}
}

func (s *Server) administerMaskingRules(ctx context.Context, req *mcp.CallToolRequest, input AdministerWorkspaceInput) (*mcp.CallToolResult, any, error) {
	link := s.consoleLink(ctx, "global-masking")
	change, err := parseMaskingRulesChange(input.Body, getWorkspaceID(ctx), link)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	unasked := unaskedWrite{tool: "administer_workspace", notDone: "the masking rules were not changed", inConsole: "change them signed in to the Bytebase console: " + link}
	if refused := s.refuseWithoutForm(ctx, req, change, unasked); refused != nil {
		return refused, nil, nil
	}
	// Read on both rounds so confirmation applies only while rules and types still match.
	stored, found, err := s.readMaskingRules(ctx, change.confirmedResource())
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if !found && !change.request.GetAllowMissing() {
		return formatToolError(ruleInvalidErr(
			"this workspace has no masking rules stored yet, so the policy is created and the request needs allowMissing set",
			"send the same request with allowMissing: true",
		)), nil, nil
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
	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{Procedure: change.confirmedProcedure(), Resource: change.confirmedResource()})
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
	body = maps.Clone(body)
	for _, key := range []string{"updateMask", "update_mask"} {
		if body[key] == "masking_rule_policy" {
			body[key] = "maskingRulePolicy"
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, ruleInvalidErr("the request body could not be read: "+err.Error(), "")
	}
	request := &v1pb.UpdatePolicyRequest{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, request); err != nil {
		return nil, ruleInvalidErr("the request body is not an UpdatePolicyRequest: "+err.Error(), "")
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
		return nil, ruleInvalidErr("the request has no policy.maskingRulePolicy, so it holds no rule list", "send the whole rule list in policy.maskingRulePolicy.rules: the rules GetPolicy returns, with the user's change made")
	}
	if paths := request.GetUpdateMask().GetPaths(); len(paths) > 0 && !slices.Equal(paths, []string{"masking_rule_policy"}) {
		return nil, ruleInvalidErr(fmt.Sprintf("the request's updateMask is %q, and the masking rules change through masking_rule_policy alone", paths), "leave updateMask out: the tool sets it")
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

func checkMaskingRules(rules []*v1pb.MaskingRulePolicy_MaskingRule) error {
	const idHint = "keep each stored rule's id, and give each new rule a new UUID"
	ids := make(map[string]bool, len(rules))
	for i, rule := range rules {
		switch {
		case rule.GetId() == "":
			return ruleInvalidErr(fmt.Sprintf("rule %d has no id", i+1), idHint)
		case ids[rule.GetId()]:
			return ruleInvalidErr(fmt.Sprintf("two rules have the id %q", rule.GetId()), idHint)
		case rule.GetCondition() == nil:
			return ruleInvalidErr(fmt.Sprintf("rule %d has no condition", i+1), "give each rule a condition.expression, the CEL the console's rule editor writes")
		case rule.GetAlgorithm() != nil && legacyRuleSemanticType(rule) != "":
			return ruleInvalidErr(fmt.Sprintf("rule %d sets both algorithm and semanticType", i+1), "set algorithm only (semanticType is deprecated); to migrate a legacy rule, set algorithm and clear semanticType")
		default:
		}
		ids[rule.GetId()] = true
		if _, err := common.ValidateMaskingRuleCELExpr(rule.GetCondition().GetExpression()); err != nil {
			return ruleInvalidErr(
				fmt.Sprintf("rule %d's condition %q is not a masking rule condition: %v", i+1, rule.GetCondition().GetExpression(), err),
				"use the variables the masking rule condition takes, such as resource.environment_id, resource.database_name, resource.schema_name, resource.table_name, resource.column_name, resource.semantic_type and resource.classification_level",
			)
		}
	}
	return nil
}

// checkMaskingAlgorithm validates algorithms on new or changed rules; untouched
// stored rules bypass it so legacy md5Mask configs stay preserved.
func checkMaskingAlgorithm(n int, algorithm *v1pb.Algorithm) error {
	if _, isMD5 := algorithm.GetMask().(*v1pb.Algorithm_Md5Mask); isMD5 {
		return ruleInvalidErr(fmt.Sprintf("rule %d uses deprecated md5Mask", n), "use algorithm.sha256Mask instead; md5Mask is only preserved on untouched stored rules")
	}
	if problem, hint := masker.ValidateAlgorithmWithHint(masker.AlgorithmFromV1(algorithm)); problem != "" {
		if strings.HasPrefix(problem, "has ") {
			return ruleInvalidErr(fmt.Sprintf("rule %d %s", n, problem), hint)
		}
		return ruleInvalidErr(fmt.Sprintf("rule %d's %s", n, problem), hint)
	}
	return nil
}

func (s *Server) readMaskingRules(ctx context.Context, name string) ([]*v1pb.MaskingRulePolicy_MaskingRule, bool, error) {
	policy := &v1pb.Policy{}
	found, err := s.readOptionalAPI(ctx, v1connect.OrgPolicyServiceGetPolicyProcedure, map[string]any{"name": name}, "the masking rules", "bb.policies.getMaskingRulePolicy", policy)
	if err != nil || !found {
		return nil, false, err
	}
	return policy.GetMaskingRulePolicy().GetRules(), true, nil
}

func (s *Server) readSemanticTypes(ctx context.Context) (map[string]*storepb.SemanticTypeSetting_SemanticType, []*v1pb.SemanticTypeSetting_SemanticType, error) {
	setting := &v1pb.Setting{}
	found, err := s.readOptionalAPI(ctx, v1connect.SettingServiceGetSettingProcedure, map[string]any{"name": common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String()}, "the semantic types", "bb.settings.get", setting)
	if err != nil {
		return nil, nil, err
	}
	var stored []*v1pb.SemanticTypeSetting_SemanticType
	if found {
		stored = setting.GetValue().GetSemanticType().GetTypes()
	}
	return semanticTypesFromSetting(stored), stored, nil
}

func semanticTypesFromSetting(stored []*v1pb.SemanticTypeSetting_SemanticType) map[string]*storepb.SemanticTypeSetting_SemanticType {
	converted := make([]*storepb.SemanticTypeSetting_SemanticType, len(stored))
	for i, st := range stored {
		converted[i] = masker.SemanticTypeFromV1(st)
	}
	types := make(map[string]*storepb.SemanticTypeSetting_SemanticType)
	for _, st := range masker.WithBuiltinSemanticTypes(converted) {
		types[st.GetId()] = st
	}
	return types
}

type maskingRulesDiff struct {
	changes    []formChange
	requested  []*v1pb.MaskingRulePolicy_MaskingRule
	marks      []string
	types      map[string]*storepb.SemanticTypeSetting_SemanticType
	typeLabels map[string]string
	moves      int
	conditions []string
	scopes     map[string]*maskingScope
	texts      map[string]string
}

func diffMaskingRules(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule, types map[string]*storepb.SemanticTypeSetting_SemanticType, link string) (*maskingRulesDiff, error) {
	diff := &maskingRulesDiff{requested: requested, types: types}
	seenCond := make(map[string]bool, len(stored)+len(requested))
	for _, rule := range slices.Concat(stored, requested) {
		if cond := rule.GetCondition().GetExpression(); !seenCond[cond] {
			seenCond[cond] = true
			diff.conditions = append(diff.conditions, cond)
		}
	}
	res, err := diffOrderedRules(stored, requested, ruleDiffSpec[*v1pb.MaskingRulePolicy_MaskingRule]{
		storedPath: maskingRulesPath, allowedFields: maskingRequestFields,
		storedFieldKind: "masking", storedFieldListName: "the masking rules",
		storedDupMessage:    "two stored masking rules have the condition %q, so the form could not tell which one changes",
		requestedDupMessage: "two requested masking rules have the condition %q, and only the first could ever match",
		link:                link, room: descriptionLines, words: masksPassed,
		validate: func(i int, rule, before *v1pb.MaskingRulePolicy_MaskingRule, exists bool) error {
			cond := rule.GetCondition().GetExpression()
			if exists && before.GetId() != rule.GetId() {
				return ruleInvalidErr(fmt.Sprintf("the rule for %q has the id %q, and the stored rule for that condition has the id %q", cond, rule.GetId(), before.GetId()), "keep each stored rule's id, and give each new rule a new UUID")
			}
			if rule.GetAlgorithm() != nil && legacyRuleSemanticType(rule) != "" {
				return ruleInvalidErr(fmt.Sprintf("rule %d sets both algorithm and semanticType", i+1), "set algorithm only (semanticType is deprecated); to migrate a legacy rule, set algorithm and clear semanticType")
			}
			if !exists && hasUnguardedClassificationUpperBound(cond) {
				return ruleInvalidErr(fmt.Sprintf("rule %d's condition %q compares resource.classification_level with an upper bound without excluding unclassified columns (level 0)", i+1, cond), "add resource.classification_level > 0 && ... so unclassified columns (level 0) do not match")
			}
			if !exists || ruleMaskChanged(before, rule) {
				if st := legacyRuleSemanticType(rule); st != "" {
					return ruleInvalidErr(fmt.Sprintf("rule %d sets deprecated semanticType %q", i+1, st), "set algorithm (fullMask, rangeMask, innerOuterMask, or sha256Mask) instead; to match columns tagged with a semantic type, use resource.semantic_type in condition.expression")
				}
				return checkMaskingAlgorithm(i+1, rule.GetAlgorithm())
			}
			return nil
		},
		title:       func(rule *v1pb.MaskingRulePolicy_MaskingRule) string { return rule.GetCondition().GetTitle() },
		valuePhrase: diff.rulePhrase,
		valueChange: func(before, rule *v1pb.MaskingRulePolicy_MaskingRule) string {
			if !ruleMaskChanged(before, rule) {
				return ""
			}
			beforePhrase := diff.rulePhrase(before)
			if beforeST := legacyRuleSemanticType(before); masker.IsLegacyBuiltinSemanticTypeID(beforeST) && rule.GetAlgorithm() != nil {
				beforePhrase = fmt.Sprintf("legacy %q (%s)", beforeST, beforePhrase)
			}
			return fmt.Sprintf("change mask, %s to %s", beforePhrase, diff.rulePhrase(rule))
		},
		condText:  diff.conditionText,
		kindKey:   ruleMaskKey,
		weak:      func(rule *v1pb.MaskingRulePolicy_MaskingRule) bool { return !diff.masksEveryValue(rule) },
		addEffect: func(rule *v1pb.MaskingRulePolicy_MaskingRule) bool { return !diff.masksEveryValue(rule) },
		changedEffect: func(before, rule *v1pb.MaskingRulePolicy_MaskingRule) bool {
			return ruleMaskChanged(before, rule) && !diff.masksEveryValue(rule)
		},
	})
	if err != nil {
		return nil, err
	}
	diff.changes, diff.marks, diff.moves = res.changes, res.marks, res.moves
	return diff, nil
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

func (d *maskingRulesDiff) rulePhrase(rule *v1pb.MaskingRulePolicy_MaskingRule) string {
	if alg := rule.GetAlgorithm(); alg != nil {
		return algorithmPhrase(alg)
	}
	return d.typePhrase(legacyRuleSemanticType(rule))
}

func algorithmPhrase(alg *v1pb.Algorithm) string {
	switch m := alg.GetMask().(type) {
	case *v1pb.Algorithm_FullMask_:
		if sub := m.FullMask.GetSubstitution(); sub != "" {
			return fmt.Sprintf("Full mask (%q)", sub)
		}
		return "Full mask"
	case *v1pb.Algorithm_RangeMask_:
		raw := m.RangeMask.GetSlices()
		if len(raw) == 0 {
			return "Partial mask (no slices, masks nothing)"
		}
		parts := make([]string, len(raw))
		for i, sl := range raw {
			parts[i] = fmt.Sprintf("[%d:%d]=%q", sl.GetStart(), sl.GetEnd(), sl.GetSubstitution())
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

func (d *maskingRulesDiff) typePhrase(id string) string {
	if id == "" {
		return "no type (each column's own type)"
	}
	st, ok := d.types[id]
	if !ok {
		return fmt.Sprintf("%q (no such type, %s)", id, masker.AlgorithmName(&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{}}))
	}
	if masker.IsLegacyBuiltinSemanticTypeID(id) {
		return masker.AlgorithmName(st.GetAlgorithm())
	}
	if d.typeLabels == nil {
		d.typeLabels = d.customTypeLabels()
	}
	return d.typeLabels[id]
}

func (d *maskingRulesDiff) customTypeLabels() map[string]string {
	labels, shared := make(map[string]string, len(d.types)), map[string]int{}
	for id, st := range d.types {
		if masker.IsLegacyBuiltinSemanticTypeID(id) {
			continue
		}
		does := "masks nothing"
		if masker.MasksValues(d.typeMasker(id)) {
			does = masker.AlgorithmName(st.GetAlgorithm())
		}
		labels[id] = fmt.Sprintf("%q (%s", st.GetTitle(), does)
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

func (d *maskingRulesDiff) masksEveryValue(rule *v1pb.MaskingRulePolicy_MaskingRule) bool {
	if alg := rule.GetAlgorithm(); alg != nil {
		m, err := masker.ForAlgorithm(masker.AlgorithmFromV1(alg), nil)
		return err == nil && masker.MasksEveryValue(m)
	}
	return masker.MasksEveryValue(d.typeMasker(legacyRuleSemanticType(rule)))
}

func (d *maskingRulesDiff) typeMasker(id string) masker.Masker {
	if id == "" {
		return nil
	}
	if st := d.types[id]; st != nil {
		m, _ := masker.ForSemanticType(st, nil)
		return m
	}
	// The query-time evaluator fully masks columns matched by a rule whose semantic type is missing.
	return masker.NewDefaultFullMasker()
}

func maskingRulesForm(ctx context.Context, diff *maskingRulesDiff, link string) (*adminForm, error) {
	rules := maskingRules
	if len(diff.requested) < 2 {
		rules.apply = ""
	}
	list := maskingRuleSection(diff)
	for _, q := range [][2]string{{maskingRulesQuestion, maskingRulesUnmask}, {maskingRulesQuestionWithEffect, ""}} {
		if form := rules.whole(ctx, q[0], diff.changes, q[1], list); form != nil {
			return form, nil
		}
	}
	eachAlone := diff.moves == 0 && !slices.ContainsFunc(diff.changes, func(c formChange) bool {
		return !messageHolds(ctx, maskingRulesQuestion, c, maskingRulesUnmask) && !messageHolds(ctx, maskingRulesQuestionWithEffect, c, "")
	})
	return rules.listed(ctx, diff.changes, countLine(len(diff.changes), diff.marks, 0), maskingRulesUnmask, list, link, eachAlone)
}

func maskingRuleSection(diff *maskingRulesDiff) ruleSection {
	if len(diff.requested) == 0 {
		return ruleSection{empty: "No masking rule is left, so each column keeps its own mask."}
	}
	return ruleSection{name: "Masking rules", header: "The masking rules, in the order masking tries them:", total: len(diff.requested), rule: func(i int, listed bool) string {
		rule := diff.requested[i]
		line := fmt.Sprintf("%d. %s (%s), %s", i+1, quotedTitle(rule.GetCondition().GetTitle()), diff.marks[i], diff.rulePhrase(rule))
		if diff.marks[i] == "kept" {
			return line + ": " + diff.conditionText(rule.GetCondition().GetExpression())
		}
		if !listed {
			return line + ": " + conditionText(rule.GetCondition().GetExpression())
		}
		return line
	}}
}

// maskingFormDigest binds the confirmation to the form, request, stored rules, and semantic types.
func maskingFormDigest(form *adminForm, request *v1pb.UpdatePolicyRequest, stored []*v1pb.MaskingRulePolicy_MaskingRule, types []*v1pb.SemanticTypeSetting_SemanticType) []byte {
	h := sha256.New()
	_, _ = h.Write(adminFormDigest(form, request))
	_, _ = h.Write(auth.MCPValueDigest(&v1pb.MaskingRulePolicy{Rules: stored}))
	_, _ = h.Write(auth.MCPValueDigest(&v1pb.SemanticTypeSetting{Types: types}))
	return h.Sum(nil)
}

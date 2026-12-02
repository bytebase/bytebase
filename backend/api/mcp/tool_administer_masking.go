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
	maskingRulesApply = "First matching rule decides; unmatched columns are not masked."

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

// maskingAlgorithmPath is where a rule's algorithm sits in an
// UpdatePolicyRequest.
const maskingAlgorithmPath = maskingRulesPath + ".algorithm"

// maskingRequestFields are the UpdatePolicyRequest fields the masking entry
// takes: what the console's rule editor writes, and policy.enforce and
// policy.resource_type, which GetPolicy returns and this write ignores. A
// request that sets any other field is refused before the form, since the form
// could not state it. That includes a SHA-256 salt, which the form never shows.
var maskingRequestFields = map[string]bool{
	"policy":                                                 true,
	"policy.name":                                            true,
	"policy.type":                                            true,
	"policy.enforce":                                         true,
	"policy.resource_type":                                   true,
	"policy.masking_rule_policy":                             true,
	maskingRulesPath:                                         true,
	maskingRulesPath + ".id":                                 true,
	maskingRulesPath + ".condition":                          true,
	maskingRulesPath + ".condition.expression":               true,
	maskingRulesPath + ".condition.title":                    true,
	maskingAlgorithmPath:                                     true,
	maskingAlgorithmPath + ".full_mask":                      true,
	maskingAlgorithmPath + ".full_mask.substitution":         true,
	maskingAlgorithmPath + ".range_mask":                     true,
	maskingAlgorithmPath + ".range_mask.slices":              true,
	maskingAlgorithmPath + ".range_mask.slices.start":        true,
	maskingAlgorithmPath + ".range_mask.slices.end":          true,
	maskingAlgorithmPath + ".range_mask.slices.substitution": true,
	maskingAlgorithmPath + ".sha256_mask":                    true,
	maskingAlgorithmPath + ".inner_outer_mask":               true,
	maskingAlgorithmPath + ".inner_outer_mask.prefix_len":    true,
	maskingAlgorithmPath + ".inner_outer_mask.suffix_len":    true,
	maskingAlgorithmPath + ".inner_outer_mask.type":          true,
	maskingAlgorithmPath + ".inner_outer_mask.substitution":  true,
	maskingAlgorithmPath + ".default_partial_mask":           true,
	maskingAlgorithmPath + ".reveal":                         true,
	"update_mask":                                            true,
	"update_mask.paths":                                      true,
	"allow_missing":                                          true,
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
	if !canShowConfirmation(req) {
		return formatToolError(&toolError{
			Code:       "CONFIRMATION_UNAVAILABLE",
			Message:    "this MCP client cannot show the confirmation form administer_workspace needs, so the masking rules were not changed",
			Suggestion: "change them signed in to the Bytebase console: " + link,
		}), nil, nil
	}

	// Read on both rounds: the form describes the rules as stored now, and an
	// answer is acted on only while they read as they did when the user was
	// asked.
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
	diff, err := diffMaskingRules(stored, change.request.GetPolicy().GetMaskingRulePolicy().GetRules(), link)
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
	digest := maskingFormDigest(form, change.request, stored)
	if result := s.confirmAdminChange(ctx, req, change, digest, form, maskingRules, "the masking rules or this request"); result != nil {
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
		if field == maskingAlgorithmPath+".sha256_mask.salt" {
			return nil, &toolError{
				Code:       "FIELD_NOT_SUPPORTED",
				Message:    "the request sets a SHA-256 salt, which the confirmation form does not show",
				Suggestion: "send sha256Mask with no salt, as GetPolicy returns it: a rule that keeps its id keeps its stored salt. Set a salt signed in to the Bytebase console: " + link,
			}
		}
		return nil, &toolError{
			Code:       "FIELD_NOT_SUPPORTED",
			Message:    fmt.Sprintf("the request sets %s, which administer_workspace does not change", field),
			Suggestion: "send policy.name, policy.type, updateMask, allowMissing and each rule's id, condition.expression, condition.title and algorithm only, or change the rules signed in to the Bytebase console: " + link,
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
		case rule.GetAlgorithm().GetMask() == nil:
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d has no algorithm", i+1),
				Suggestion: "give each rule an algorithm: fullMask, rangeMask, sha256Mask, innerOuterMask, defaultPartialMask, or reveal {} to leave the columns it matches unmasked",
			}
		}
		ids[rule.GetId()] = true
		if _, err := common.ValidateMaskingRuleCELExpr(rule.GetCondition().GetExpression()); err != nil {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's condition %q is not a masking rule condition: %v", i+1, rule.GetCondition().GetExpression(), err),
				Suggestion: "use the variables the masking rule condition takes: resource.environment_id, resource.project_id, resource.instance_id, resource.database_name, resource.schema_name, resource.table_name, resource.column_name, resource.tags.bb.semantic_type and resource.tags.bb.level",
			}
		}
		algorithm, err := storeAlgorithm(rule.GetAlgorithm())
		if err != nil {
			return err
		}
		if err := masker.ValidateAlgorithm(algorithm); err != nil {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("rule %d's algorithm is not valid: %v", i+1, err),
				Suggestion: "fix the algorithm as the message says",
			}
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

// storeAlgorithm converts an API masking algorithm to the store's message,
// which has the same fields, so the masker builds it as masking does.
func storeAlgorithm(algorithm *v1pb.MaskingAlgorithm) (*storepb.MaskingAlgorithm, error) {
	stored := &storepb.MaskingAlgorithm{}
	if algorithm == nil {
		return stored, nil
	}
	encoded, err := protojson.Marshal(algorithm)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read a masking algorithm")
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, stored); err != nil {
		return nil, errors.Wrap(err, "failed to read a masking algorithm")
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
	// moves counts the kept rules the change lines call moved.
	moves int
	// conditions are the conditions of the stored and the requested rules, each
	// once. scopes memoizes their parses and texts how the form states them;
	// literals and unruled find the conditions that may read as one scope
	// (indexLiterals).
	conditions []string
	scopes     map[string]maskingScope
	texts      map[string]string
	literals   map[string][]string
	unruled    []string
}

// diffMaskingRules compares the requested rule list with the stored one. Rules
// are matched by their condition, the text masking evaluates, as the approval
// rules are; a kept rule must keep its stored ID, so the form states every
// change the write makes.
//
// Masking applies the algorithm of the first rule that matches a column, and
// leaves a column no rule matches unmasked. So a removed or moved rule can
// hand columns to a rule that masks them less, or to none, and so can a rule
// given an algorithm that is not a full mask; these changes say they can
// unmask data.
func diffMaskingRules(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule, link string) (*maskingRulesDiff, error) {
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
		// A stored condition is kept as it is, so a workspace whose rules
		// predate the convention can still change its other rules.
		if before == nil && hasUnflooredLevelCeiling(condition) {
			return nil, &toolError{
				Code: "INVALID_REQUEST",
				Message: fmt.Sprintf("rule %d's condition %q bounds the level from above with no lower bound, so it also matches every column with no level: "+
					"their resource.tags.bb.level is 0", i+1, condition),
				Suggestion: "write the bound as resource.tags.bb.level > 0 && resource.tags.bb.level <= K, or change the rule signed in to the Bytebase console: " + link,
			}
		}
	}

	diff := &maskingRulesDiff{requested: requested}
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
			text:   fmt.Sprintf("Remove, %s: %s", algorithmPhrase(rule.GetAlgorithm()), diff.conditionText(condition)),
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
		key := algorithmKey(rule.GetAlgorithm())
		entry, ok := kinds[key]
		if !ok {
			entry = keptRule{kind: len(kinds), weak: !masksEveryValue(rule.GetAlgorithm())}
			kinds[key] = entry
		}
		entry.was = storedPlace[condition]
		entry.name = func() string {
			if rule.GetCondition().GetTitle() == "" {
				return fmt.Sprintf("rule %d (%s)", i+1, algorithmPhrase(rule.GetAlgorithm()))
			}
			return fmt.Sprintf("%s (%s)", maskingRuleTitle(rule), algorithmPhrase(rule.GetAlgorithm()))
		}
		entry.line = func(moved bool, passed string) string { return diff.keptRuleLine(before, rule, moved, i+1, passed) }
		kept = append(kept, entry)
	}
	// A kept rule outside the common order moved. When two rules trade places
	// either one moved, so each rule that traded order is priced as moved and
	// the common order leaves the cheapest moves. Nothing comes before a
	// masking form's rule list, so its changes have every row.
	inPlace, moved, costs := keptRuleLines(kept, descriptionLines, algorithmsPassed)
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
			line += fmt.Sprintf(", %s: %s", algorithmPhrase(rule.GetAlgorithm()), diff.conditionText(condition))
			diff.changes = append(diff.changes, formChange{text: line, effect: !masksEveryValue(rule.GetAlgorithm())})
			diff.marks = append(diff.marks, "new")
			continue
		}
		change := formChange{text: inPlace[next], effect: !proto.Equal(rule.GetAlgorithm(), before.GetAlgorithm()) && !masksEveryValue(rule.GetAlgorithm())}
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

// algorithmsPassed counts the rules a masking rule's move passes. Only a full
// mask hides every value, so a rule with another algorithm is counted apart.
var algorithmsPassed = passedWords{same: "with the same algorithm", weak: "with no full mask", other: "with other algorithms"}

// keptRuleLine states how a kept rule changes, one clause per field the form
// shows: the algorithm, the place and the title. It is empty for a rule that
// does not change. A move gives the rule's algorithm, unless the line states a
// change of it, and passed, what rulesPassed says of the rules it traded order
// with: the first matching rule decides a column's mask, and the rule list
// under the choice can be cut.
func (d *maskingRulesDiff) keptRuleLine(before, rule *v1pb.MaskingRulePolicy_MaskingRule, moved bool, position int, passed string) string {
	var clauses []string
	algorithmChanged := !proto.Equal(rule.GetAlgorithm(), before.GetAlgorithm())
	if algorithmChanged {
		clauses = append(clauses, fmt.Sprintf("change algorithm, %s to %s", algorithmPhrase(before.GetAlgorithm()), algorithmPhrase(rule.GetAlgorithm())))
	}
	if moved {
		clause := fmt.Sprintf("move to rule %d", position)
		if !algorithmChanged {
			clause += ", " + algorithmPhrase(rule.GetAlgorithm())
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

// algorithmPhrase states a rule's algorithm with every setting an MCP session
// reads, so two algorithms that mask differently read apart. A SHA-256 salt is
// never read, and never shown. An algorithm that would leave values as they
// are says so, except Reveal, whose name says it.
func algorithmPhrase(algorithm *v1pb.MaskingAlgorithm) string {
	var phrase string
	switch m := algorithm.GetMask().(type) {
	case *v1pb.MaskingAlgorithm_FullMask_:
		phrase = "Full mask"
		if substitution := m.FullMask.GetSubstitution(); substitution != "" {
			phrase += fmt.Sprintf(" as %q", substitution)
		}
	case *v1pb.MaskingAlgorithm_RangeMask_:
		var slices []string
		for _, slice := range m.RangeMask.GetSlices() {
			characters := fmt.Sprintf("characters %d-%d", slice.GetStart()+1, slice.GetEnd())
			if slice.GetEnd() == slice.GetStart()+1 {
				characters = fmt.Sprintf("character %d", slice.GetEnd())
			}
			slices = append(slices, fmt.Sprintf("%s as %q", characters, slice.GetSubstitution()))
		}
		phrase = "Range mask of no characters"
		if len(slices) > 0 {
			phrase = "Range mask of " + strings.Join(slices, " and ")
		}
	case *v1pb.MaskingAlgorithm_Sha256Mask:
		phrase = "Hash (SHA-256)"
	case *v1pb.MaskingAlgorithm_InnerOuterMask_:
		io := m.InnerOuterMask
		switch io.GetType() {
		case v1pb.MaskingAlgorithm_InnerOuterMask_INNER:
			phrase = fmt.Sprintf("Inner mask between the first %d and last %d characters as %q", io.GetPrefixLen(), io.GetSuffixLen(), io.GetSubstitution())
		case v1pb.MaskingAlgorithm_InnerOuterMask_OUTER:
			phrase = fmt.Sprintf("Outer mask of the first %d and last %d characters as %q", io.GetPrefixLen(), io.GetSuffixLen(), io.GetSubstitution())
		default:
			phrase = fmt.Sprintf("Inner/Outer mask of no type, %d and %d characters as %q", io.GetPrefixLen(), io.GetSuffixLen(), io.GetSubstitution())
		}
	case *v1pb.MaskingAlgorithm_DefaultPartialMask_:
		phrase = "Partial mask"
	case *v1pb.MaskingAlgorithm_Reveal_:
		return "Reveal"
	default:
		phrase = "no algorithm"
	}
	if m := algorithmMasker(algorithm); m == nil || !masker.MasksValues(m) {
		phrase += " (masks nothing)"
	}
	return phrase
}

// algorithmKey is the same for two algorithms that mask alike.
func algorithmKey(algorithm *v1pb.MaskingAlgorithm) string {
	encoded, _ := proto.MarshalOptions{Deterministic: true}.Marshal(algorithm)
	return string(encoded)
}

// masksEveryValue reports whether algorithm hides every value of the columns
// a rule masks with it.
func masksEveryValue(algorithm *v1pb.MaskingAlgorithm) bool {
	return masker.MasksEveryValue(algorithmMasker(algorithm))
}

// algorithmMasker returns the masker algorithm applies, or nil for none or
// one masking cannot build.
func algorithmMasker(algorithm *v1pb.MaskingAlgorithm) masker.Masker {
	stored, err := storeAlgorithm(algorithm)
	if err != nil {
		return nil
	}
	m, err := masker.ForAlgorithm(stored)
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
// Every line names its rule's algorithm: the order decides which rule masks a
// column. A kept rule, which no change line shows, gives its scope. A new or
// changed one gives the CEL it stores, unless the description lists the
// changes itself, right above it.
func maskingRuleSection(diff *maskingRulesDiff) ruleSection {
	if len(diff.requested) == 0 {
		return ruleSection{empty: "No masking rule is left, so no column is masked."}
	}
	return ruleSection{name: "Masking rules", header: "The masking rules, in the order masking tries them:", total: len(diff.requested), rule: func(i int, listed bool) string {
		rule := diff.requested[i]
		line := fmt.Sprintf("%d. %s (%s), %s", i+1, maskingRuleTitle(rule), diff.marks[i], algorithmPhrase(rule.GetAlgorithm()))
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
// rules the form was built from, as an MCP session reads them:
// OrgPolicyService.GetPolicy returns it no SHA-256 salt.
func maskingFormDigest(form *adminForm, request *v1pb.UpdatePolicyRequest, stored []*v1pb.MaskingRulePolicy_MaskingRule) []byte {
	h := sha256.New()
	_, _ = h.Write(adminFormDigest(form, request))
	_, _ = h.Write(auth.MCPValueDigest(&v1pb.MaskingRulePolicy{Rules: stored}))
	return h.Sum(nil)
}

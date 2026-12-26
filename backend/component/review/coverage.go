package review

import (
	"fmt"
	"slices"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Coverage says what the approval rules for one source leave without approval.
type Coverage struct {
	// Approved is set when some request needs an approver, and Open when some
	// request may need none.
	Approved, Open bool
}

// CoverageOf reads rules for one source.
func CoverageOf(rules []*storepb.WorkspaceApprovalSetting_Rule, source storepb.WorkspaceApprovalSetting_Rule_Source) Coverage {
	var c Coverage
	all := false
	for _, rule := range rulesTried(rules, source) {
		if namesApprover(rule) {
			c.Approved = true
		} else {
			c.Open = true
		}
		all = all || matchesAll(rule)
	}
	c.Open = c.Open || !all
	return c
}

// rulesTried returns the rules that can match a request from source, in the
// order the evaluator tries them: the source's own, then the fallback ones.
func rulesTried(rules []*storepb.WorkspaceApprovalSetting_Rule, source storepb.WorkspaceApprovalSetting_Rule_Source) []*storepb.WorkspaceApprovalSetting_Rule {
	var tried []*storepb.WorkspaceApprovalSetting_Rule
	for _, from := range []storepb.WorkspaceApprovalSetting_Rule_Source{source, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED} {
		for _, rule := range rules {
			if rule.GetSource() != from || rule.GetCondition().GetExpression() == "" {
				continue
			}
			tried = append(tried, rule)
			if matchesAll(rule) {
				return tried
			}
		}
	}
	return tried
}

func matchesAll(rule *storepb.WorkspaceApprovalSetting_Rule) bool {
	return rule.GetCondition().GetExpression() == "true"
}

func namesApprover(rule *storepb.WorkspaceApprovalSetting_Rule) bool {
	return len(rule.GetTemplate().GetFlow().GetRoles()) > 0
}

// GrantedAtOnce says that requests, such as "Access requests", are granted with
// no approver, or is empty when each one needs an approver.
func (c Coverage) GrantedAtOnce(requests string) string {
	switch {
	case !c.Open:
		return ""
	case c.Approved:
		return fmt.Sprintf("%s that no rule sends to an approver are granted at once.", requests)
	default:
		return fmt.Sprintf("%s are granted at once: no rule names an approver.", requests)
	}
}

// MayLoseApproval reports whether a rule that sends requests from source to an
// approver goes, and the first rule of after with its condition, or for every
// request, names none or is missing. It compares conditions as written, so a
// reworded one counts.
func MayLoseApproval(before, after []*storepb.WorkspaceApprovalSetting_Rule, source storepb.WorkspaceApprovalSetting_Rule_Source) bool {
	was, is := rulesTried(before, source), rulesTried(after, source)
	return slices.ContainsFunc(was, func(rule *storepb.WorkspaceApprovalSetting_Rule) bool {
		return namesApprover(ruleFor(was, rule)) && !namesApprover(ruleFor(is, rule))
	})
}

// ruleFor returns the first of tried that takes every request rule matches, as
// far as their conditions as written tell.
func ruleFor(tried []*storepb.WorkspaceApprovalSetting_Rule, rule *storepb.WorkspaceApprovalSetting_Rule) *storepb.WorkspaceApprovalSetting_Rule {
	i := slices.IndexFunc(tried, func(r *storepb.WorkspaceApprovalSetting_Rule) bool {
		return matchesAll(r) || r.GetCondition().GetExpression() == rule.GetCondition().GetExpression()
	})
	if i < 0 {
		return nil
	}
	return tried[i]
}

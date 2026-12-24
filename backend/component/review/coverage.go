package review

import (
	"fmt"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Coverage says what the approval rules for one source leave without approval.
type Coverage struct {
	// Approved is set when some request needs an approver, and Open when some
	// request may need none.
	Approved, Open bool
}

// CoverageOf tries the rules in the order the evaluator does: the source's own,
// then the fallback ones.
func CoverageOf(rules []*storepb.WorkspaceApprovalSetting_Rule, source storepb.WorkspaceApprovalSetting_Rule_Source) Coverage {
	var c Coverage
	for _, from := range []storepb.WorkspaceApprovalSetting_Rule_Source{source, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED} {
		for _, rule := range rules {
			if rule.GetSource() != from || rule.GetCondition().GetExpression() == "" {
				continue
			}
			if len(rule.GetTemplate().GetFlow().GetRoles()) == 0 {
				c.Open = true
			} else {
				c.Approved = true
			}
			if rule.GetCondition().GetExpression() == "true" {
				return c
			}
		}
	}
	c.Open = true
	return c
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

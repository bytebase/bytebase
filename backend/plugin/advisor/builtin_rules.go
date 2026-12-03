package advisor

import (
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func GetBuiltinRules(engine storepb.Engine) []*storepb.SQLReviewRule {
	rules := []*storepb.SQLReviewRule{
		{
			Type:   storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE,
			Level:  storepb.SQLReviewRule_WARNING,
			Engine: engine,
			Payload: &storepb.SQLReviewRule_NumberPayload{
				NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{
					Number: common.MaxSheetCheckSize,
				},
			},
		},
	}

	for _, ruleType := range []storepb.SQLReviewRule_Type{storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK, storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK} {
		if IsRegistered(engine, ruleType) {
			rules = append(rules, &storepb.SQLReviewRule{Type: ruleType, Level: storepb.SQLReviewRule_WARNING, Engine: engine})
		}
	}
	return rules
}

package advisor

import (
	"context"
	"fmt"
	"slices"

	"github.com/bytebase/omni/v1review/code"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

// SQLReviewCheck checks the statements with sql review rules.
func SQLReviewCheck(
	ctx context.Context,
	sm *sheet.Manager,
	statements string,
	ruleList []*storepb.SQLReviewRule,
	checkContext Context,
) ([]*storepb.Advice, error) {
	if !checkContext.NoAppendBuiltin {
		// Append builtin rules only if the user hasn't overridden them in their config.
		for _, r := range GetBuiltinRules(checkContext.DBType) {
			if slices.ContainsFunc(ruleList, func(userRule *storepb.SQLReviewRule) bool {
				return userRule.Type == r.Type && userRule.Engine == r.Engine
			}) {
				continue
			}
			ruleList = append(ruleList, r)
		}
	}

	preParseAdvices := sqlReviewCheckPreParseRules(statements, ruleList, checkContext)
	if len(preParseAdvices) > 0 {
		// The maximum SQL size rule guards parser-based review. Once it fires,
		// stop here so large SQL does not continue into parsing.
		return preParseAdvices, nil
	}

	stmts, parseResult := sm.GetStatementsForChecks(checkContext.DBType, statements)
	asts := base.ExtractASTs(stmts)

	if asts == nil || len(ruleList) == 0 {
		return parseResult, nil
	}

	if checkContext.FinalMetadata != nil {
		if advice := schema.WalkThrough(ctx, checkContext.DBType, statements, checkContext.SessionUser, checkContext.FinalMetadata, asts); advice != nil {
			for _, rule := range ruleList {
				if rule.Engine == checkContext.DBType && rule.Type == storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK {
					if status, err := NewStatusBySQLReviewRuleLevel(rule.Level); err == nil {
						advice.Status = status
					}
					return []*storepb.Advice{advice}, nil
				}
			}
		}
	}

	checkContext.memo = new(any)

	var errorAdvices, warningAdvices []*storepb.Advice
	for _, rule := range ruleList {
		if rule.Type == storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE {
			continue
		}
		if rule.Engine != checkContext.DBType {
			continue
		}

		ruleType := rule.Type

		// Set per-rule fields
		checkContext.StatementsTotalSize = len(statements)
		checkContext.Rule = rule
		checkContext.ParsedStatements = stmts

		adviceList, err := Check(
			ctx,
			checkContext.DBType,
			ruleType,
			checkContext,
		)
		if err != nil {
			errorAdvices = append(errorAdvices, &storepb.Advice{
				Status:  storepb.Advice_ERROR,
				Code:    int32(code.Internal),
				Title:   ruleType.String(),
				Content: fmt.Sprintf("Rule check failed: %v", err),
			})
			continue
		}

		for _, advice := range adviceList {
			switch advice.Status {
			case storepb.Advice_ERROR:
				if len(errorAdvices) < common.MaximumAdvicePerStatus {
					errorAdvices = append(errorAdvices, advice)
				}
			case storepb.Advice_WARNING:
				if len(warningAdvices) < common.MaximumAdvicePerStatus {
					warningAdvices = append(warningAdvices, advice)
				}
			default:
			}
		}
		// Skip remaining rules if we have enough error and warning advices.
		if len(errorAdvices) >= common.MaximumAdvicePerStatus && len(warningAdvices) >= common.MaximumAdvicePerStatus {
			break
		}
	}

	var advices []*storepb.Advice
	advices = append(advices, errorAdvices...)
	advices = append(advices, warningAdvices...)
	return advices, nil
}

func sqlReviewCheckPreParseRules(statements string, ruleList []*storepb.SQLReviewRule, checkContext Context) []*storepb.Advice {
	for _, rule := range ruleList {
		if rule.Engine == storepb.Engine_ENGINE_UNSPECIFIED || rule.Engine != checkContext.DBType {
			continue
		}
		if rule.Type == storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE {
			advice := checkStatementMaximumSQLSize(statements, rule)
			if advice != nil {
				return []*storepb.Advice{advice}
			}
			return nil
		}
	}
	return nil
}

func checkStatementMaximumSQLSize(statements string, rule *storepb.SQLReviewRule) *storepb.Advice {
	status, err := NewStatusBySQLReviewRuleLevel(rule.Level)
	if err != nil {
		return &storepb.Advice{
			Status:  storepb.Advice_ERROR,
			Code:    int32(code.Internal),
			Title:   rule.Type.String(),
			Content: fmt.Sprintf("Rule check failed: %v", err),
		}
	}
	numberPayload := rule.GetNumberPayload()
	if numberPayload == nil {
		return &storepb.Advice{
			Status:  storepb.Advice_ERROR,
			Code:    int32(code.Internal),
			Title:   rule.Type.String(),
			Content: "number_payload is required for this rule",
		}
	}

	size := len(statements)
	maximum := int(numberPayload.Number)
	if size <= maximum {
		return nil
	}
	return &storepb.Advice{
		Status:  status,
		Code:    int32(code.StatementExceedMaximumSQLSize),
		Title:   rule.Type.String(),
		Content: fmt.Sprintf("The SQL size is %d bytes, which exceeds the maximum SQL size of %d bytes.", size, maximum),
	}
}

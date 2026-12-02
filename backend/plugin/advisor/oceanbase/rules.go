// Package oceanbase implements the SQL advisor rules for OceanBase.
package oceanbase

import (
	"context"
	"fmt"

	oceanbaseanalysis "github.com/bytebase/omni/oceanbase/analysis"
	"github.com/bytebase/omni/oceanbase/ast"
	oceanbasev1review "github.com/bytebase/omni/oceanbase/v1review"
	"github.com/bytebase/omni/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	oceanbaseparser "github.com/bytebase/bytebase/backend/plugin/parser/oceanbase"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_OCEANBASE, oceanbaseparser.GetNode, oceanbasev1review.Engine)
	v.RegisterMySQLLive(storepb.Engine_OCEANBASE, advisor.MySQLLiveRules[ast.Node]{
		DMLDryRunProbes: oceanbasev1review.StatementDMLDryRunProbes,
		DMLDryRun:       oceanbasev1review.StatementDMLDryRun,
	})
	advisor.RegisterRules(storepb.Engine_OCEANBASE, map[storepb.SQLReviewRule_Type]advisor.Advisor{
		storepb.SQLReviewRule_STATEMENT_INSERT_ROW_LIMIT:     oceanbaseRowLimitAdvisor(v, oceanbasev1review.StatementInsertRowLimitProbes, oceanbasev1review.StatementInsertRowLimit, code.InsertTooManyRows, "inserts"),
		storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT:   oceanbaseRowLimitAdvisor(v, oceanbasev1review.StatementAffectedRowLimitProbes, oceanbasev1review.StatementAffectedRowLimit, code.StatementAffectedRowExceedsLimit, "affected"),
		storepb.SQLReviewRule_STATEMENT_DISALLOW_OFFLINE_DDL: disallowOfflineDDL(v),
	})
}

func disallowOfflineDDL(v *advisor.V1[ast.Node]) advisor.Func {
	return func(ctx context.Context, checkCtx advisor.Context) ([]*storepb.Advice, error) {
		level, err := advisor.NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		stmts, nodes := v.Nodes(checkCtx)
		lookup, err := advisor.ColumnExtraOf(checkCtx)
		if err != nil {
			return nil, err
		}
		currentDB := checkCtx.CurrentDatabase
		var adviceList []*storepb.Advice
		for i, stmt := range stmts {
			stmtNodes := nodes[i : i+1 : i+1]
			extras := make(map[v1review.ColumnRef]string)
			for _, ref := range oceanbasev1review.StatementDisallowOfflineDDLLookups(stmtNodes, currentDB) {
				if extra, err := lookup.ColumnExtra(ctx, ref.Database, ref.Table, ref.Column); err == nil {
					extras[ref] = extra
				}
			}
			for _, f := range oceanbasev1review.StatementDisallowOfflineDDL(stmtNodes, currentDB, extras) {
				adviceList = append(adviceList, advisor.NewAdvice(level, code.StatementOfflineDDL, checkCtx.Rule.Type.String(), fmt.Sprintf("%s is an offline DDL operation.", f.Name), v.Engine.PosFindingOrFirstLine(stmt, f)))
			}
		}
		return adviceList, nil
	}
}

func oceanbaseRowLimitAdvisor(
	v *advisor.V1[ast.Node],
	probesFn func([]ast.Node) []int,
	judgeFn func([]ast.Node, map[int]v1review.Probe, int) []v1review.Finding,
	exceededCode code.Code,
	verb string,
) advisor.Func {
	return v.RowLimit(advisor.V1RowLimitConfig[ast.Node]{
		Probes:       probesFn,
		Judge:        judgeFn,
		ExceededCode: exceededCode,
		ExceededVerb: verb,
		StatementText: func(stmt v1review.Statement[ast.Node], _ ast.Node) string {
			return stmt.Text
		},
		Estimate: func(ctx context.Context, checkCtx advisor.Context, stmt v1review.Statement[ast.Node], _ ast.Node, _ []string) (v1review.Probe, error) {
			return advisor.ExplainPlanRows(ctx, checkCtx, nil, fmt.Sprintf("EXPLAIN format=json %s", stmt.Text), oceanbaseanalysis.EstimateAffectedRowsFromExplainJSON)
		},
		BudgetPos: func(stmt v1review.Statement[ast.Node], node ast.Node) *v1review.Position {
			start := oceanbasev1review.DMLStart(node)
			return v.Engine.PosFindingOrFirstLine(stmt, v1review.Finding{Start: start, End: start})
		},
		Pos: v.Engine.PosFindingOrFirstLine,
	})
}

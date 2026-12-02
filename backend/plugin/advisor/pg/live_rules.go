package pg

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	pganalysis "github.com/bytebase/omni/pg/analysis"
	"github.com/bytebase/omni/pg/ast"
	pgv1review "github.com/bytebase/omni/pg/v1review"
	"github.com/bytebase/omni/v1review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func pgInsertRowLimit(e *advisor.V1Engine[ast.Node]) advisor.Func {
	return pgRowLimit(e, pgv1review.StatementInsertRowLimitProbes, pganalysis.EstimatedInsertedRowsFromExplainJSON, pgv1review.StatementInsertRowLimit, code.InsertTooManyRows, "inserts")
}

func pgAffectedRowLimit(e *advisor.V1Engine[ast.Node]) advisor.Func {
	return pgRowLimit(e, pgv1review.StatementAffectedRowLimitProbes, pganalysis.EstimatedAffectedRowsFromExplainJSON, pgv1review.StatementAffectedRowLimit, code.StatementAffectedRowExceedsLimit, "affected")
}

func pgRowLimit(
	e *advisor.V1Engine[ast.Node],
	probesFn func([]ast.Node) []int,
	parsePlan func(string) (int64, error),
	judgeFn func([]ast.Node, map[int]v1review.Probe, int) []v1review.Finding,
	exceededCode code.Code,
	verb string,
) advisor.Func {
	return e.RowLimit(advisor.V1RowLimitConfig[ast.Node]{
		Probes:         probesFn,
		Judge:          judgeFn,
		ExceededCode:   exceededCode,
		ExceededVerb:   verb,
		ExceededPrefix: "The statement ",
		PositiveOnly:   true,
		StatementText: func(stmt advisor.V1Stmt[ast.Node], node ast.Node) string {
			return probeText(e, stmt, node)
		},
		Estimate: func(ctx context.Context, checkCtx advisor.Context, stmt advisor.V1Stmt[ast.Node], node ast.Node, settings []string) (v1review.Probe, error) {
			return advisor.ExplainPlanRows(ctx, checkCtx, settings, fmt.Sprintf("EXPLAIN (FORMAT JSON) %s", probeText(e, stmt, node)), parsePlan)
		},
		PreExecutions: probeEach,
	})
}

func pgDMLDryRun(e *advisor.V1Engine[ast.Node]) advisor.Func {
	return e.DMLDryRun(advisor.V1DMLDryRunConfig[ast.Node]{
		Probes: pgv1review.StatementDMLDryRunProbes,
		Judge:  pgv1review.StatementDMLDryRun,
		StatementText: func(stmt advisor.V1Stmt[ast.Node]) string {
			return probeText(e, stmt, stmt.Node)
		},
		PreExecutions: probeEach,
	})
}

func pgObjectOwnerCheck(e *advisor.V1Engine[ast.Node]) advisor.Func {
	return func(ctx context.Context, checkCtx advisor.Context) ([]*storepb.Advice, error) {
		level, err := advisor.NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		currentRole := checkCtx.DBSchema.Owner
		if !checkCtx.TenantMode {
			prober, probeErr := advisor.ProbeFor(checkCtx)
			if probeErr != nil {
				return nil, probeErr
			}
			currentRole, err = getCurrentUser(ctx, prober)
			if err != nil {
				slog.Debug("Failed to get current user", log.BBError(err))
				currentRole = checkCtx.DBSchema.Owner
			}
		}
		stmts, nodes, err := e.Nodes(checkCtx)
		if err != nil {
			return nil, err
		}
		schema := e.SchemaOf(checkCtx)
		title := checkCtx.Rule.Type.String()
		var adviceList []*storepb.Advice
		for i, stmt := range stmts {
			for _, f := range pgv1review.StatementObjectOwnerCheck(nodes[i:i+1:i+1], schema, currentRole) {
				adviceList = append(adviceList, &storepb.Advice{
					Status:        level,
					Title:         title,
					Content:       fmt.Sprintf("%s \"%s\" is owned by \"%s\", but the current role is \"%s\".", f.Name, f.Table, f.Value, currentRole),
					Code:          code.StatementObjectOwnerCheck.Int32(),
					StartPosition: e.PosContentStart(stmt, f),
				})
			}
		}
		return adviceList, nil
	}
}

func getCurrentUser(ctx context.Context, prober db.Prober) (string, error) {
	res, err := prober.Probe(ctx, "SELECT CURRENT_USER", odriver.ProbeOptions{})
	if err != nil {
		return "", err
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		return "", errors.Errorf("expected one row with one column but got %d rows", len(res.Rows))
	}
	if cell := res.Rows[0][0]; cell.Kind != odriver.String {
		return "", errors.Errorf("expected a string but got %s", cell.Kind)
	}
	return res.Rows[0][0].String, nil
}

func probeText(e *advisor.V1Engine[ast.Node], stmt advisor.V1Stmt[ast.Node], node ast.Node) string {
	_, text := pganalysis.UnwrapExplainAnalyze(node, stmt.Text)
	return e.TrimmedText(text)
}

func probeEach(stmts []advisor.V1Stmt[ast.Node], nodes []ast.Node, want []int, probe func(i int, settings []string)) {
	texts := make([]string, len(stmts))
	for i, stmt := range stmts {
		texts[i] = strings.TrimRight(strings.TrimSpace(stmt.Text), ";")
	}
	settings := pgv1review.ProbeSessionSettings(nodes, texts, want)
	for i := range nodes {
		if s, ok := settings[i]; ok {
			probe(i, s)
		}
	}
}

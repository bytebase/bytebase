package advisor

import (
	"context"
	"fmt"

	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/v1review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// V1RowLimitConfig configures STATEMENT_INSERT_ROW_LIMIT or STATEMENT_AFFECTED_ROW_LIMIT.
type V1RowLimitConfig[N any] struct {
	Probes         func([]N) []int
	Judge          func([]N, map[int]v1review.Probe, int) []v1review.Finding
	ExceededCode   code.Code
	ExceededVerb   string
	ExceededPrefix string
	PositiveOnly   bool
	TrimEstimate   bool
	StatementText  func(v1review.Statement[N], N) string
	Estimate       func(ctx context.Context, checkCtx Context, stmt v1review.Statement[N], node N, settings []string) (v1review.Probe, error)
	BudgetPos      func(v1review.Statement[N], N) *v1review.Position
	Pos            v1review.PosFunc[N]
	PreExecutions  func(stmts []v1review.Statement[N], nodes []N, want []int, visit func(i int, settings []string))
}

// V1DMLDryRunConfig configures STATEMENT_DML_DRY_RUN.
type V1DMLDryRunConfig[N any] struct {
	Probes        func([]N) []int
	Judge         func([]N, map[int]v1review.Probe) []v1review.Finding
	StatementText func(v1review.Statement[N]) string
	Probe         func(ctx context.Context, prober db.Prober, stmt v1review.Statement[N], settings []string) v1review.Probe
	FormatContent func(v1review.Statement[N], v1review.Finding) string
	Pos           v1review.PosFunc[N]
	PreExecutions func(stmts []v1review.Statement[N], nodes []N, want []int, visit func(i int, settings []string))
}

func dryRunText(text string) string {
	return v1review.TrimmedText(text) + ";"
}

// RowLimit builds a row limit rule: it estimates the statements omni asks for,
// at most common.MaximumLintExplainSize of them, and renders omni's judgment.
func (v *V1[N]) RowLimit(cfg V1RowLimitConfig[N]) Func {
	pos := cfg.Pos
	if pos == nil {
		pos = v.Engine.PosDefault
	}
	stmtText := cfg.StatementText
	if stmtText == nil {
		stmtText = func(stmt v1review.Statement[N], _ N) string { return dryRunText(stmt.Text) }
	}
	budgetPos := cfg.BudgetPos
	if budgetPos == nil {
		budgetPos = func(stmt v1review.Statement[N], _ N) *v1review.Position { return pos(stmt, v1review.Finding{}) }
	}
	estimate := cfg.Estimate
	if estimate == nil {
		estimate = func(ctx context.Context, checkCtx Context, stmt v1review.Statement[N], _ N, _ []string) (v1review.Probe, error) {
			text := stmt.Text
			if cfg.TrimEstimate {
				text = dryRunText(text)
			}
			return Estimate(ctx, checkCtx.DBType, checkCtx.Prober, text)
		}
	}
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		level, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		maxRow, err := requireNumberPayload(checkCtx.Rule)
		if err != nil {
			return nil, err
		}
		if cfg.PositiveOnly && maxRow <= 0 {
			return nil, nil
		}
		stmts, nodes := v.Nodes(checkCtx)
		title := checkCtx.Rule.Type.String()
		var explains explainBudget
		probes := make(map[int]v1review.Probe)
		var probeErr error
		runProbes(stmts, nodes, cfg.Probes(nodes), cfg.PreExecutions,
			func() bool { return probeErr != nil },
			func(i int, settings []string) {
				if probeErr != nil || !explains.spend(v1PositionPB(budgetPos(stmts[i], nodes[i]))) {
					return
				}
				probe, err := estimate(ctx, checkCtx, stmts[i], nodes[i], settings)
				if err != nil {
					probeErr = err
					return
				}
				probes[i] = probe
			},
		)
		if probeErr != nil {
			return nil, probeErr
		}

		suffix := ""
		if cfg.ExceededCode == code.StatementAffectedRowExceedsLimit {
			suffix = " (estimated)"
		}
		var adviceList []*storepb.Advice
		for _, f := range cfg.Judge(nodes, probes, maxRow) {
			stmt := stmts[f.Statement]
			text := stmtText(stmt, nodes[f.Statement])
			adviceCode, content := cfg.ExceededCode, ""
			switch f.Code {
			case v1review.DryRunFailed:
				content = fmt.Sprintf("\"%s\" dry runs failed: %s", text, f.Value)
			case v1review.RowCountFailed:
				adviceCode, content = code.Internal, fmt.Sprintf("failed to get row count for \"%s\": %s", text, f.Value)
			case v1review.RowLimitExceeded:
				content = fmt.Sprintf("%s\"%s\" %s %s rows%s. The count exceeds %d.", cfg.ExceededPrefix, text, cfg.ExceededVerb, f.Value, suffix, maxRow)
			default:
				continue
			}
			adviceList = append(adviceList, NewAdvice(level, adviceCode, title, content, pos(stmt, f)))
		}
		return explains.appendSkippedAdvice(adviceList, title, cfg.ExceededCode), nil
	}
}

// DMLDryRun builds STATEMENT_DML_DRY_RUN: it explains the statements omni asks
// for, at most common.MaximumLintExplainSize of them, and renders omni's judgment.
func (v *V1[N]) DMLDryRun(cfg V1DMLDryRunConfig[N]) Func {
	pos := cfg.Pos
	if pos == nil {
		pos = v.Engine.PosDefault
	}
	stmtText := cfg.StatementText
	if stmtText == nil {
		stmtText = func(stmt v1review.Statement[N]) string { return dryRunText(stmt.Text) }
	}
	probeFn := cfg.Probe
	if probeFn == nil {
		probeFn = func(ctx context.Context, prober db.Prober, stmt v1review.Statement[N], settings []string) v1review.Probe {
			return ExplainProbe(ctx, prober, odriver.ProbeOptions{PreExecutions: settings}, fmt.Sprintf("EXPLAIN %s", stmtText(stmt)))
		}
	}
	formatContent := cfg.FormatContent
	if formatContent == nil {
		formatContent = func(stmt v1review.Statement[N], f v1review.Finding) string {
			return fmt.Sprintf("\"%s\" dry runs failed: %s", stmtText(stmt), f.Value)
		}
	}
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		level, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		// BYT-8855: Skip DML dry run if DDL statements are mixed in, because DML
		// statements often reference objects created by DDL statements, causing false positives.
		if ContainsDDL(checkCtx.DBType, checkCtx.ParsedStatements) {
			return nil, nil
		}
		prober, err := ProbeFor(checkCtx)
		if err != nil {
			return nil, err
		}
		stmts, nodes := v.Nodes(checkCtx)
		probes := make(map[int]v1review.Probe)
		explained := 0
		runProbes(stmts, nodes, cfg.Probes(nodes), cfg.PreExecutions,
			func() bool { return explained >= common.MaximumLintExplainSize },
			func(i int, settings []string) {
				if explained >= common.MaximumLintExplainSize {
					return
				}
				explained++
				probes[i] = probeFn(ctx, prober, stmts[i], settings)
			},
		)

		title := checkCtx.Rule.Type.String()
		var adviceList []*storepb.Advice
		for _, f := range cfg.Judge(nodes, probes) {
			stmt := stmts[f.Statement]
			adviceList = append(adviceList, NewAdvice(level, code.StatementDMLDryRunFailed, title, formatContent(stmt, f), pos(stmt, f)))
		}
		return adviceList, nil
	}
}

func runProbes[N any](
	stmts []v1review.Statement[N],
	nodes []N,
	want []int,
	preExec func([]v1review.Statement[N], []N, []int, func(int, []string)),
	stop func() bool,
	visit func(int, []string),
) {
	if preExec != nil {
		preExec(stmts, nodes, want, visit)
		return
	}
	for _, i := range want {
		visit(i, nil)
		if stop() {
			break
		}
	}
}

// MySQLLiveRules are a MySQL-family engine's rules that read the live connection.
type MySQLLiveRules[N any] struct {
	OnlineMigration        func([]N, v1review.Schema, string, int64) []v1review.Finding
	InsertRowLimitProbes   func([]N) []int
	InsertRowLimit         func([]N, map[int]v1review.Probe, int) []v1review.Finding
	AffectedRowLimitProbes func([]N) []int
	AffectedRowLimit       func([]N, map[int]v1review.Probe, int) []v1review.Finding
	DMLDryRunProbes        func([]N) []int
	DMLDryRun              func([]N, map[int]v1review.Probe) []v1review.Finding
}

// RegisterMySQLLive registers BUILTIN_WALK_THROUGH_CHECK and the non-nil rules of rules for engine.
func (v *V1[N]) RegisterMySQLLive(engine storepb.Engine, rules MySQLLiveRules[N]) {
	Register(engine, storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK, &BuiltinWalkThroughCheckAdvisor{})
	if rules.OnlineMigration != nil {
		Register(engine, storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION, v.onlineMigration(engine, rules.OnlineMigration))
	}
	if rules.InsertRowLimit != nil {
		Register(engine, storepb.SQLReviewRule_STATEMENT_INSERT_ROW_LIMIT, v.RowLimit(V1RowLimitConfig[N]{
			Probes:       rules.InsertRowLimitProbes,
			Judge:        rules.InsertRowLimit,
			ExceededCode: code.InsertTooManyRows,
			ExceededVerb: "inserts",
			TrimEstimate: true,
		}))
	}
	if rules.AffectedRowLimit != nil {
		Register(engine, storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, v.RowLimit(V1RowLimitConfig[N]{
			Probes:       rules.AffectedRowLimitProbes,
			Judge:        rules.AffectedRowLimit,
			ExceededCode: code.StatementAffectedRowExceedsLimit,
			ExceededVerb: "affected",
		}))
	}
	if rules.DMLDryRun != nil {
		Register(engine, storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, v.DMLDryRun(V1DMLDryRunConfig[N]{
			Probes: rules.DMLDryRunProbes,
			Judge:  rules.DMLDryRun,
		}))
	}
}

func (v *V1[N]) onlineMigration(engine storepb.Engine, fn func([]N, v1review.Schema, string, int64) []v1review.Finding) Func {
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		n, err := requireNumberPayload(checkCtx.Rule)
		if err != nil {
			return nil, err
		}
		minRows := int64(n)
		level, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		title := checkCtx.Rule.Type.String()
		if checkCtx.EnableGhost {
			ghostDB := common.BackupDatabaseNameOfEngine(engine)
			if !DatabaseExists(ctx, checkCtx, ghostDB) {
				return []*storepb.Advice{NewAdvice(level, code.DatabaseNotExists, title, fmt.Sprintf("Needs database %q to save temporary data for online migration but it does not exist", ghostDB), nil)}, nil
			}
		}
		stmts, nodes := v.Nodes(checkCtx)
		var schema v1review.Schema
		if checkCtx.DBSchema != nil {
			schema = v1review.Schema{Metadata: checkCtx.DBSchema, ObjectCaseSensitive: checkCtx.IsObjectCaseSensitive}
		}
		var adviceList []*storepb.Advice
		for _, f := range fn(nodes, schema, checkCtx.CurrentDatabase, minRows) {
			stmt := stmts[f.Statement]
			a := NewAdvice(level, code.AdviseOnlineMigrationForStatement, title, fmt.Sprintf("Estimated table row count of %q is %s exceeding the set value %d. Consider using online migration for this statement", f.Table, f.Value, minRows), v.Engine.PosFinding(stmt, f))
			a.EndPosition = v1PositionPB(v.Engine.PosContentEnd(stmt, f))
			adviceList = append(adviceList, a)
		}
		if len(adviceList) > 1 || (len(adviceList) == 1 && len(checkCtx.ParsedStatements) > 1) {
			return adviceList, nil
		}
		if len(adviceList) == 1 && len(checkCtx.ParsedStatements) == 1 {
			if checkCtx.EnableGhost {
				return nil, nil
			}
			adviceList[0].Code = code.AdviseOnlineMigration.Int32()
			return adviceList, nil
		}
		if len(adviceList) == 0 && checkCtx.EnableGhost {
			return []*storepb.Advice{NewAdvice(level, code.AdviseNoOnlineMigration, title, "Advise to disable online migration because found no statements that need online migration", nil)}, nil
		}
		return nil, nil
	}
}

func requireNumberPayload(rule *storepb.SQLReviewRule) (int, error) {
	p := rule.GetNumberPayload()
	if p == nil {
		return 0, errors.New("number_payload is required for this rule")
	}
	return int(p.Number), nil
}

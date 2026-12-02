package advisor

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/bytebase/omni/v1review"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// liveTestV1 returns an adapter over one statement per text, statement i on line i+1.
func liveTestV1(texts ...string) (*V1[int], []base.ParsedStatement) {
	v := &V1[int]{
		Engine:  v1review.NewEngine(v1review.EngineOptions[int]{Mode: v1review.PosContentStart}),
		getNode: func(a base.AST) (int, bool) { return a.(fakeAST).node, true },
		memoKey: "live-test",
	}
	var parsed []base.ParsedStatement
	for i, text := range texts {
		parsed = append(parsed, base.ParsedStatement{Statement: base.Statement{Text: text, Start: &storepb.Position{Line: int32(i + 1)}}, AST: fakeAST{node: i}})
	}
	return v, parsed
}

func rowLimitRule(maxRow int32) *storepb.SQLReviewRule {
	return &storepb.SQLReviewRule{
		Type:    storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT,
		Level:   storepb.SQLReviewRule_ERROR,
		Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: maxRow}},
	}
}

func TestV1RowLimit(t *testing.T) {
	texts := make([]string, common.MaximumLintExplainSize+2)
	for i := range texts {
		texts[i] = fmt.Sprintf("UPDATE t SET a = %d;", i)
	}
	v, parsed := liveTestV1(texts...)
	rule := v.RowLimit(V1RowLimitConfig[int]{
		Probes: func(nodes []int) []int { return nodes },
		Judge: func(_ []int, probes map[int]v1review.Probe, maxRow int) []v1review.Finding {
			var out []v1review.Finding
			for i := range texts {
				if p, ok := probes[i]; ok && p.Rows > int64(maxRow) {
					out = append(out, v1review.Finding{Statement: i, Code: v1review.RowLimitExceeded, Value: fmt.Sprint(p.Rows)})
				}
			}
			return out
		},
		ExceededCode:   code.StatementAffectedRowExceedsLimit,
		ExceededVerb:   "affected",
		ExceededPrefix: "The statement ",
		PositiveOnly:   true,
		Estimate: func(_ context.Context, _ Context, _ v1review.Statement[int], node int, _ []string) (v1review.Probe, error) {
			if node == 0 {
				return v1review.Probe{Rows: 100}, nil
			}
			return v1review.Probe{Rows: 1}, nil
		},
	})

	advice, err := rule.Check(context.Background(), Context{ParsedStatements: parsed, Rule: rowLimitRule(0)})
	require.NoError(t, err)
	require.Empty(t, advice, "a limit of 0 is not checked")

	advice, err = rule.Check(context.Background(), Context{ParsedStatements: parsed, Rule: rowLimitRule(10)})
	require.NoError(t, err)
	require.Equal(t, []*storepb.Advice{
		{
			Status: storepb.Advice_ERROR, Code: code.StatementAffectedRowExceedsLimit.Int32(), Title: "STATEMENT_AFFECTED_ROW_LIMIT",
			Content:       `The statement "UPDATE t SET a = 0;" affected 100 rows (estimated). The count exceeds 10.`,
			StartPosition: &storepb.Position{Line: 1},
		},
		{
			Status: storepb.Advice_WARNING, Code: code.StatementAffectedRowExceedsLimit.Int32(), Title: "STATEMENT_AFFECTED_ROW_LIMIT",
			Content:       fmt.Sprintf("Only the first %d statements were estimated; 2 more were not checked against the row limit.", common.MaximumLintExplainSize),
			StartPosition: &storepb.Position{Line: int32(common.MaximumLintExplainSize + 1)},
		},
	}, advice)

	_, err = rule.Check(context.Background(), Context{ParsedStatements: parsed, Rule: &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT, Level: storepb.SQLReviewRule_ERROR}})
	require.EqualError(t, err, "number_payload is required for this rule")
}

func TestV1DMLDryRun(t *testing.T) {
	v, parsed := liveTestV1("UPDATE t SET a = 1;", "DELETE FROM t;")
	dryRun := v.DMLDryRun(V1DMLDryRunConfig[int]{
		Probes: func(nodes []int) []int { return nodes },
		Judge: func(_ []int, probes map[int]v1review.Probe) []v1review.Finding {
			var out []v1review.Finding
			for i := range 2 {
				if p := probes[i]; p.Error != "" {
					out = append(out, v1review.Finding{Statement: i, Value: p.Error})
				}
			}
			return out
		},
		StatementText: func(stmt v1review.Statement[int]) string { return v1review.TrimmedText(stmt.Text) },
	})
	rule := &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, Level: storepb.SQLReviewRule_WARNING}

	_, err := dryRun.Check(context.Background(), Context{DBType: storepb.Engine_MYSQL, ParsedStatements: parsed, Rule: rule})
	require.ErrorContains(t, err, "cannot probe the database")

	prober := &ProbeRecorder{ProbeErr: errors.New("boom")}
	advice, err := dryRun.Check(context.Background(), Context{DBType: storepb.Engine_MYSQL, Prober: prober, ParsedStatements: parsed, Rule: rule})
	require.NoError(t, err)
	require.Equal(t, []ProbeCall{{Statement: "EXPLAIN UPDATE t SET a = 1"}, {Statement: "EXPLAIN DELETE FROM t"}}, prober.Probes)
	require.Len(t, advice, 2)
	require.Equal(t, `"DELETE FROM t" dry runs failed: boom`, advice[1].Content)
	require.Equal(t, int32(2), advice[1].GetStartPosition().GetLine())
}

package tidb

import (
	"context"
	"fmt"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/tidb/ast"
	tidbv1review "github.com/bytebase/omni/tidb/v1review"
	"github.com/bytebase/omni/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/db"
	tidbparser "github.com/bytebase/bytebase/backend/plugin/parser/tidb"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_TIDB, tidbparser.GetNode, tidbv1review.Engine)
	v.RegisterMySQLLive(storepb.Engine_TIDB, advisor.MySQLLiveRules[ast.Node]{})
	advisor.Register(storepb.Engine_TIDB, storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, v.DMLDryRun(advisor.V1DMLDryRunConfig[ast.Node]{
		Probes:        tidbv1review.StatementDMLDryRunProbes,
		Judge:         tidbv1review.StatementDMLDryRun,
		StatementText: func(stmt v1review.Statement[ast.Node]) string { return strings.TrimSpace(stmt.Text) },
		Probe: func(ctx context.Context, prober db.Prober, stmt v1review.Statement[ast.Node], _ []string) v1review.Probe {
			return probeTiDBDML(ctx, prober, stmt)
		},
		Pos: v.Engine.PosStatement,
	}))
}

func probeTiDBDML(ctx context.Context, prober db.Prober, stmt v1review.Statement[ast.Node]) v1review.Probe {
	explain := func(sql string) v1review.Probe {
		return advisor.ExplainProbe(ctx, prober, odriver.ProbeOptions{}, fmt.Sprintf("EXPLAIN %s", sql))
	}
	node, ok := stmt.Node.(*ast.BatchStmt)
	if !ok {
		return explain(v1review.TrimmedText(stmt.Text))
	}
	dryRunSQL, inner, ok := tidbv1review.BatchDMLDryRunSQL(node, stmt.Text)
	if !ok {
		return v1review.Probe{Error: "failed to extract inner DML"}
	}
	if p := advisor.ExplainProbe(ctx, prober, odriver.ProbeOptions{Autocommit: true}, dryRunSQL); p.Error != "" {
		return p
	}
	return explain(v1review.TrimmedText(inner))
}

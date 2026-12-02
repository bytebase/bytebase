// Package oracle implements the SQL advisor rules for Oracle.
package oracle

import (
	"context"
	"fmt"

	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/oracle/ast"
	oraclev1review "github.com/bytebase/omni/oracle/v1review"
	"github.com/bytebase/omni/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/db"
	oracleparser "github.com/bytebase/bytebase/backend/plugin/parser/oracle"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_ORACLE, oracleparser.GetNode, oraclev1review.Engine)
	advisor.Register(storepb.Engine_ORACLE, storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, v.DMLDryRun(advisor.V1DMLDryRunConfig[ast.Node]{
		Probes: oraclev1review.StatementDMLDryRunProbes,
		Judge:  oraclev1review.StatementDMLDryRun,
		Probe: func(ctx context.Context, prober db.Prober, stmt v1review.Statement[ast.Node], _ []string) v1review.Probe {
			// BEGIN opens a PL/SQL block in Oracle, so the dry run runs alone.
			return advisor.ExplainProbe(ctx, prober, odriver.ProbeOptions{Autocommit: true}, fmt.Sprintf("EXPLAIN PLAN FOR %s", stmt.Text))
		},
		FormatContent: func(stmt v1review.Statement[ast.Node], f v1review.Finding) string {
			return fmt.Sprintf("Failed to dry run statement at line %d: %v", stmt.BaseLine+1, f.Value)
		},
		Pos: func(stmt v1review.Statement[ast.Node], _ v1review.Finding) *v1review.Position {
			return v1review.LinePosition(stmt.BaseLine + 1)
		},
	}))
}

// Package bigquery implements the SQL advisor rules for BigQuery.
package bigquery

import (
	omniast "github.com/bytebase/omni/bigquery/ast"
	bigqueryv1review "github.com/bytebase/omni/bigquery/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"

	// Registers the BigQuery parser so ParseStatements resolves the engine.
	_ "github.com/bytebase/bytebase/backend/plugin/parser/bigquery"
)

func init() {
	advisor.RegisterV1(storepb.Engine_BIGQUERY, func(a base.AST) (omniast.Node, bool) {
		node, ok := base.ExtractNode[omniast.Node](a)
		return node, ok && node != nil
	}, bigqueryv1review.Engine)
}

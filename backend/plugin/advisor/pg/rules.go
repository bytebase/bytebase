// Package pg implements the SQL advisor rules for PostgreSQL.
package pg

import (
	pgv1review "github.com/bytebase/omni/pg/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	pgparser "github.com/bytebase/bytebase/backend/plugin/parser/pg"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_POSTGRES, pgparser.GetNode, pgv1review.Engine)
	advisor.RegisterRules(storepb.Engine_POSTGRES, map[storepb.SQLReviewRule_Type]advisor.Advisor{
		storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK:   &advisor.BuiltinWalkThroughCheckAdvisor{},
		storepb.SQLReviewRule_STATEMENT_INSERT_ROW_LIMIT:   pgInsertRowLimit(v),
		storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT: pgAffectedRowLimit(v),
		storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN:        pgDMLDryRun(v),
		storepb.SQLReviewRule_STATEMENT_OBJECT_OWNER_CHECK: pgObjectOwnerCheck(v),
	})
}

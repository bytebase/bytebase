// Package mysql implements the SQL advisor rules for MySQL.
package mysql

import (
	"github.com/bytebase/omni/mysql/ast"
	mysqlv1review "github.com/bytebase/omni/mysql/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	mysqlparser "github.com/bytebase/bytebase/backend/plugin/parser/mysql"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_MYSQL, mysqlparser.GetNode, mysqlv1review.Engine)
	v.RegisterMySQLLive(storepb.Engine_MYSQL, advisor.MySQLLiveRules[ast.Node]{
		OnlineMigration:        mysqlv1review.OnlineMigration,
		InsertRowLimitProbes:   mysqlv1review.StatementInsertRowLimitProbes,
		InsertRowLimit:         mysqlv1review.StatementInsertRowLimit,
		AffectedRowLimitProbes: mysqlv1review.StatementAffectedRowLimitProbes,
		AffectedRowLimit:       mysqlv1review.StatementAffectedRowLimit,
		DMLDryRunProbes:        mysqlv1review.StatementDMLDryRunProbes,
		DMLDryRun:              mysqlv1review.StatementDMLDryRun,
	})
}

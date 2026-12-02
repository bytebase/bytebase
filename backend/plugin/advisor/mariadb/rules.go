// Package mariadb implements the SQL advisor rules for MariaDB.
package mariadb

import (
	"github.com/bytebase/omni/mariadb/ast"
	mariadbv1review "github.com/bytebase/omni/mariadb/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	mariadbparser "github.com/bytebase/bytebase/backend/plugin/parser/mariadb"
)

func init() {
	v := advisor.RegisterV1(storepb.Engine_MARIADB, mariadbparser.GetNode, mariadbv1review.Engine)
	v.RegisterMySQLLive(storepb.Engine_MARIADB, advisor.MySQLLiveRules[ast.Node]{
		OnlineMigration:        mariadbv1review.OnlineMigration,
		InsertRowLimitProbes:   mariadbv1review.StatementInsertRowLimitProbes,
		InsertRowLimit:         mariadbv1review.StatementInsertRowLimit,
		AffectedRowLimitProbes: mariadbv1review.StatementAffectedRowLimitProbes,
		AffectedRowLimit:       mariadbv1review.StatementAffectedRowLimit,
		DMLDryRunProbes:        mariadbv1review.StatementDMLDryRunProbes,
		DMLDryRun:              mariadbv1review.StatementDMLDryRun,
	})
}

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
	e := advisor.RegisterMySQLFamily(storepb.Engine_MARIADB, advisor.MySQLFamilyOptions[ast.Node]{
		Extract:         advisor.NodeExtractor(mariadbparser.GetNode),
		DefinesColumn:   mariadbv1review.DefinesColumn,
		ReadsColumnType: mariadbv1review.ReadsColumnType,
		DropsColumn:     mariadbv1review.DropsColumn,
	}, advisor.MySQLFamilyRuleSet[ast.Node]{
		OnlineMigration:                     mariadbv1review.OnlineMigration,
		InsertRowLimitProbes:                mariadbv1review.StatementInsertRowLimitProbes,
		InsertRowLimit:                      mariadbv1review.StatementInsertRowLimit,
		AffectedRowLimitProbes:              mariadbv1review.StatementAffectedRowLimitProbes,
		AffectedRowLimit:                    mariadbv1review.StatementAffectedRowLimit,
		DMLDryRunProbes:                     mariadbv1review.StatementDMLDryRunProbes,
		DMLDryRun:                           mariadbv1review.StatementDMLDryRun,
		ColumnAutoIncrementInitialValue:     mariadbv1review.ColumnAutoIncrementInitialValue,
		ColumnAutoIncrementMustInteger:      mariadbv1review.ColumnAutoIncrementMustInteger,
		ColumnAutoIncrementMustUnsigned:     mariadbv1review.ColumnAutoIncrementMustUnsigned,
		ColumnComment:                       mariadbv1review.ColumnComment,
		ColumnCurrentTimeCountLimit:         mariadbv1review.ColumnCurrentTimeCountLimit,
		ColumnDisallowChange:                mariadbv1review.ColumnDisallowChange,
		ColumnDisallowChangeType:            mariadbv1review.ColumnDisallowChangeType,
		ColumnDisallowChangingOrder:         mariadbv1review.ColumnDisallowChangingOrder,
		ColumnDisallowDropInIndex:           mariadbv1review.ColumnDisallowDropInIndex,
		ColumnDisallowSetCharset:            mariadbv1review.ColumnDisallowSetCharset,
		ColumnMaximumCharacterLength:        mariadbv1review.ColumnMaximumCharacterLength,
		ColumnMaximumVarcharLength:          mariadbv1review.ColumnMaximumVarcharLength,
		ColumnNoNull:                        mariadbv1review.ColumnNoNull,
		ColumnRequireDefault:                mariadbv1review.ColumnRequireDefault,
		ColumnRequired:                      mariadbv1review.ColumnRequired,
		ColumnSetDefaultForNotNull:          mariadbv1review.ColumnSetDefaultForNotNull,
		ColumnTypeDisallowList:              mariadbv1review.ColumnTypeDisallowList,
		DatabaseDropEmptyDatabase:           mariadbv1review.DatabaseDropEmptyDatabase,
		EngineMySQLUseInnoDB:                mariadbv1review.EngineMySQLUseInnoDB,
		IndexKeyNumberLimit:                 mariadbv1review.IndexKeyNumberLimit,
		IndexNoDuplicateColumn:              mariadbv1review.IndexNoDuplicateColumn,
		IndexPKTypeLimit:                    mariadbv1review.IndexPKTypeLimit,
		IndexTotalNumberLimit:               mariadbv1review.IndexTotalNumberLimit,
		IndexTypeNoBlob:                     mariadbv1review.IndexTypeNoBlob,
		NamingAutoIncrementColumn:           mariadbv1review.NamingAutoIncrementColumn,
		NamingColumn:                        mariadbv1review.NamingColumn,
		NamingForeignKey:                    mariadbv1review.NamingForeignKey,
		NamingIndex:                         mariadbv1review.NamingIndex,
		NamingTable:                         mariadbv1review.NamingTable,
		NamingUniqueKey:                     mariadbv1review.NamingUniqueKey,
		SchemaBackwardCompatibility:         mariadbv1review.SchemaBackwardCompatibility,
		StatementDisallowCommit:             mariadbv1review.StatementDisallowCommit,
		StatementDisallowLimit:              mariadbv1review.StatementDisallowLimit,
		StatementDisallowOrderBy:            mariadbv1review.StatementDisallowOrderBy,
		StatementDisallowTruncate:           mariadbv1review.StatementDisallowTruncate,
		StatementInsertDisallowOrderByRand:  mariadbv1review.StatementInsertDisallowOrderByRand,
		StatementInsertMustSpecifyColumn:    mariadbv1review.StatementInsertMustSpecifyColumn,
		StatementMaxExecutionTime:           mariadbv1review.StatementMaxExecutionTime,
		StatementMergeAlterTable:            mariadbv1review.StatementMergeAlterTable,
		StatementRequireAlgorithmOption:     mariadbv1review.StatementRequireAlgorithmOption,
		StatementRequireLockOption:          mariadbv1review.StatementRequireLockOption,
		StatementSelectNoSelectAll:          mariadbv1review.StatementSelectNoSelectAll,
		StatementWhereNoLeadingWildcardLike: mariadbv1review.StatementWhereNoLeadingWildcardLike,
		StatementWhereRequireSelect:         mariadbv1review.StatementWhereRequireSelect,
		StatementWhereRequireUpdateDelete:   mariadbv1review.StatementWhereRequireUpdateDelete,
		SystemCharsetAllowlist:              mariadbv1review.SystemCharsetAllowlist,
		SystemCollationAllowlist:            mariadbv1review.SystemCollationAllowlist,
		TableComment:                        mariadbv1review.TableComment,
		TableDisallowPartition:              mariadbv1review.TableDisallowPartition,
		TableDropNaming:                     mariadbv1review.TableDropNaming,
		TableNoForeignKey:                   mariadbv1review.TableNoForeignKey,
		TableRequirePK:                      mariadbv1review.TableRequirePK,
	})

	advisor.RegisterRules(storepb.Engine_MARIADB, map[storepb.SQLReviewRule_Type]advisor.Advisor{
		storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK: advisor.NewMySQLPriorBackupAdvisor(e, storepb.Engine_MARIADB, func(node ast.Node, text string) mariadbv1review.PriorBackupStatement {
			return mariadbv1review.PriorBackupStatement{Node: node, Text: text}
		}, mariadbv1review.PriorBackupCheck),
	})
}

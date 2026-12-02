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
	e := advisor.RegisterMySQLFamily(storepb.Engine_TIDB, advisor.MySQLFamilyOptions[ast.Node]{
		Extract:             advisor.NodeExtractor(tidbparser.GetNode),
		TiDBQuirks:          true,
		DefinesColumn:       tidbv1review.DefinesColumn,
		ReadsColumnType:     tidbv1review.ReadsColumnType,
		DropsColumn:         tidbv1review.DropsColumn,
		IsAlterTable:        tidbv1review.IsAlterTable,
		CreateTableLocStart: tidbv1review.CreateTableLocStart,
	}, advisor.MySQLFamilyRuleSet[ast.Node]{
		ColumnAutoIncrementInitialValue:     tidbv1review.ColumnAutoIncrementInitialValue,
		ColumnAutoIncrementMustInteger:      tidbv1review.ColumnAutoIncrementMustInteger,
		ColumnAutoIncrementMustUnsigned:     tidbv1review.ColumnAutoIncrementMustUnsigned,
		ColumnComment:                       tidbv1review.ColumnComment,
		ColumnCurrentTimeCountLimit:         tidbv1review.ColumnCurrentTimeCountLimit,
		ColumnDisallowChange:                tidbv1review.ColumnDisallowChange,
		ColumnDisallowChangeType:            tidbv1review.ColumnDisallowChangeType,
		ColumnDisallowChangingOrder:         tidbv1review.ColumnDisallowChangingOrder,
		ColumnDisallowDropInIndex:           tidbv1review.ColumnDisallowDropInIndex,
		ColumnDisallowSetCharset:            tidbv1review.ColumnDisallowSetCharset,
		ColumnMaximumCharacterLength:        tidbv1review.ColumnMaximumCharacterLength,
		ColumnNoNull:                        tidbv1review.ColumnNoNull,
		ColumnRequireDefault:                tidbv1review.ColumnRequireDefault,
		ColumnRequired:                      tidbv1review.ColumnRequired,
		ColumnSetDefaultForNotNull:          tidbv1review.ColumnSetDefaultForNotNull,
		ColumnTypeDisallowList:              tidbv1review.ColumnTypeDisallowList,
		DatabaseDropEmptyDatabase:           tidbv1review.DatabaseDropEmptyDatabase,
		IndexKeyNumberLimit:                 tidbv1review.IndexKeyNumberLimit,
		IndexNoDuplicateColumn:              tidbv1review.IndexNoDuplicateColumn,
		IndexPKTypeLimit:                    tidbv1review.IndexPKTypeLimit,
		IndexPrimaryKeyTypeAllowlist:        tidbv1review.IndexPrimaryKeyTypeAllowlist,
		IndexTotalNumberLimit:               tidbv1review.IndexTotalNumberLimit,
		IndexTypeNoBlob:                     tidbv1review.IndexTypeNoBlob,
		NamingAutoIncrementColumn:           tidbv1review.NamingAutoIncrementColumn,
		NamingColumn:                        tidbv1review.NamingColumn,
		NamingForeignKey:                    tidbv1review.NamingForeignKey,
		NamingIndex:                         tidbv1review.NamingIndex,
		NamingTable:                         tidbv1review.NamingTable,
		NamingUniqueKey:                     tidbv1review.NamingUniqueKey,
		SchemaBackwardCompatibility:         tidbv1review.SchemaBackwardCompatibility,
		StatementDisallowCommit:             tidbv1review.StatementDisallowCommit,
		StatementDisallowLimit:              tidbv1review.StatementDisallowLimit,
		StatementDisallowOrderBy:            tidbv1review.StatementDisallowOrderBy,
		StatementInsertDisallowOrderByRand:  tidbv1review.StatementInsertDisallowOrderByRand,
		StatementInsertMustSpecifyColumn:    tidbv1review.StatementInsertMustSpecifyColumn,
		StatementMergeAlterTable:            tidbv1review.StatementMergeAlterTable,
		StatementSelectNoSelectAll:          tidbv1review.StatementSelectNoSelectAll,
		StatementWhereNoLeadingWildcardLike: tidbv1review.StatementWhereNoLeadingWildcardLike,
		StatementWhereRequireSelect:         tidbv1review.StatementWhereRequireSelect,
		StatementWhereRequireUpdateDelete:   tidbv1review.StatementWhereRequireUpdateDelete,
		SystemCharsetAllowlist:              tidbv1review.SystemCharsetAllowlist,
		SystemCollationAllowlist:            tidbv1review.SystemCollationAllowlist,
		TableComment:                        tidbv1review.TableComment,
		TableDisallowPartition:              tidbv1review.TableDisallowPartition,
		TableDropNaming:                     tidbv1review.TableDropNaming,
		TableNoForeignKey:                   tidbv1review.TableNoForeignKey,
		TableRequirePK:                      tidbv1review.TableRequirePK,
	})

	advisor.RegisterRules(storepb.Engine_TIDB, map[storepb.SQLReviewRule_Type]advisor.Advisor{
		storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK: e.PriorBackup(advisor.V1PriorBackupConfig[ast.Node]{
			Engine: storepb.Engine_TIDB,
			Check: func(checkCtx advisor.Context, _ []advisor.V1Stmt[ast.Node], nodes []ast.Node, facts v1review.PriorBackupFacts) ([]v1review.Finding, error) {
				defaultDB := checkCtx.DBSchema.GetName()
				if defaultDB == "" {
					defaultDB = checkCtx.CurrentDatabase
				}
				return tidbv1review.PriorBackupCheck(nodes, defaultDB, e.SchemaOf(checkCtx), facts), nil
			},
			MixedLine: e.FirstTokenLine,
		}),
		storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN: e.DMLDryRun(advisor.V1DMLDryRunConfig[ast.Node]{
			Probes:        tidbv1review.StatementDMLDryRunProbes,
			Judge:         tidbv1review.StatementDMLDryRun,
			StatementText: func(stmt advisor.V1Stmt[ast.Node]) string { return strings.TrimSpace(stmt.Text) },
			Probe: func(ctx context.Context, prober db.Prober, stmt advisor.V1Stmt[ast.Node], _ []string) v1review.Probe {
				return probeTiDBDML(ctx, prober, e, stmt)
			},
			Pos: e.PosStatement,
		}),
	})
}

func probeTiDBDML(ctx context.Context, prober db.Prober, e *advisor.V1Engine[ast.Node], stmt advisor.V1Stmt[ast.Node]) v1review.Probe {
	explain := func(sql string) v1review.Probe {
		return advisor.ExplainProbe(ctx, prober, odriver.ProbeOptions{}, fmt.Sprintf("EXPLAIN %s", sql))
	}
	node, ok := stmt.Node.(*ast.BatchStmt)
	if !ok {
		return explain(e.TrimmedText(stmt.Text))
	}
	dryRunSQL, inner, ok := tidbv1review.BatchDMLDryRunSQL(node, stmt.Text)
	if !ok {
		return v1review.Probe{Error: "failed to extract inner DML"}
	}
	if p := advisor.ExplainProbe(ctx, prober, odriver.ProbeOptions{Autocommit: true}, dryRunSQL); p.Error != "" {
		return p
	}
	return explain(e.TrimmedText(inner))
}

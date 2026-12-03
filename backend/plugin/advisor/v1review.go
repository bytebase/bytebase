package advisor

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	bigqueryv1review "github.com/bytebase/omni/bigquery/v1review"
	mariadbv1review "github.com/bytebase/omni/mariadb/v1review"
	mssqlv1review "github.com/bytebase/omni/mssql/v1review"
	mysqlv1review "github.com/bytebase/omni/mysql/v1review"
	oceanbasev1review "github.com/bytebase/omni/oceanbase/v1review"
	oraclev1review "github.com/bytebase/omni/oracle/v1review"
	pgv1review "github.com/bytebase/omni/pg/v1review"
	redshiftv1review "github.com/bytebase/omni/redshift/v1review"
	snowflakev1review "github.com/bytebase/omni/snowflake/v1review"
	tidbv1review "github.com/bytebase/omni/tidb/v1review"
	"github.com/bytebase/omni/v1review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/schema"
	"github.com/bytebase/bytebase/backend/store/model"
)

func init() {
	registerV1(storepb.Engine_POSTGRES, pgv1review.Engine)
	registerV1(storepb.Engine_MYSQL, mysqlv1review.Engine)
	registerV1(storepb.Engine_MARIADB, mariadbv1review.Engine)
	registerV1(storepb.Engine_TIDB, tidbv1review.Engine)
	registerV1(storepb.Engine_OCEANBASE, oceanbasev1review.Engine)
	registerV1(storepb.Engine_ORACLE, oraclev1review.Engine)
	registerV1(storepb.Engine_MSSQL, mssqlv1review.Engine)
	registerV1(storepb.Engine_SNOWFLAKE, snowflakev1review.Engine)
	registerV1(storepb.Engine_REDSHIFT, redshiftv1review.Engine)
	registerV1(storepb.Engine_BIGQUERY, bigqueryv1review.Engine)
}

// registerV1 registers every rule of e for engine.
func registerV1[N any](engine storepb.Engine, e *v1review.Engine[N]) {
	rules := make(map[storepb.SQLReviewRule_Type]Func)
	for name, rule := range e.Rules {
		rules[v1RuleType(engine, name)] = v1Rule(rule)
	}
	for name, rule := range e.LiveRules {
		rules[v1RuleType(engine, name)] = v1LiveRule(rule)
	}
	// SQLReviewCheck runs the walk-through itself, before the rules.
	if schema.HasWalkThrough(engine) {
		rules[storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK] = func(context.Context, Context) ([]*storepb.Advice, error) { return nil, nil }
	}
	advisors[engine] = rules
}

func v1RuleType(engine storepb.Engine, name string) storepb.SQLReviewRule_Type {
	ruleType, ok := storepb.SQLReviewRule_Type_value[name]
	if !ok {
		panic(fmt.Sprintf("advisor: omni %v rule %q is not a SQL review rule type", engine, name))
	}
	return storepb.SQLReviewRule_Type(ruleType)
}

type v1Nodes[N any] struct {
	stmts []v1review.Statement[N]
	nodes []N
}

// v1Statements returns the review's statements and their nodes, extracted once per review.
func v1Statements[N any](checkCtx Context) ([]v1review.Statement[N], []N) {
	if checkCtx.memo != nil {
		if c, ok := (*checkCtx.memo).(v1Nodes[N]); ok {
			return c.stmts, c.nodes
		}
	}
	var c v1Nodes[N]
	for _, stmt := range checkCtx.ParsedStatements {
		node, ok := stmt.Node.(N)
		if !ok {
			continue
		}
		c.stmts = append(c.stmts, v1review.Statement[N]{Node: node, Text: stmt.Text, BaseLine: int(stmt.Start.Line) - 1, Start: &v1review.Position{Line: stmt.Start.Line, Column: stmt.Start.Column}})
		c.nodes = append(c.nodes, node)
	}
	if checkCtx.memo != nil {
		*checkCtx.memo = c
	}
	return c.stmts, c.nodes
}

func v1Rule[N any](rule v1review.Rule[N]) Func {
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		priorBackup := checkCtx.Rule.Type == storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
		if priorBackup && !checkCtx.EnablePriorBackup {
			return nil, nil
		}
		status, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		in := v1Input[N](checkCtx)
		if priorBackup {
			in.PriorBackup = priorBackupFacts(ctx, checkCtx)
		}
		advices, err := rule(in)
		if err != nil {
			return nil, err
		}
		return v1Advices(status, in.Type, advices), nil
	}
}

// v1LiveRule runs a rule that reads the database through checkCtx.Prober.
func v1LiveRule[N any](rule v1review.LiveRule[N]) Func {
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		status, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		live := &v1review.Live{
			Prober:        checkCtx.Prober,
			MaxProbes:     common.MaximumLintExplainSize,
			EnableGhost:   checkCtx.EnableGhost,
			GhostDatabase: common.BackupDatabaseNameOfEngine(checkCtx.DBType),
			DatabaseExists: func(ctx context.Context, name string) bool {
				return databaseExists(ctx, checkCtx, name)
			},
			TenantMode: checkCtx.TenantMode,
		}
		live.RowEstimator, _ = db.As[db.RowEstimator](checkCtx.Prober)
		live.ColumnExtra, _ = db.As[db.ColumnExtraLookup](checkCtx.Prober)
		in := v1Input[N](checkCtx)
		advices, err := rule(ctx, in, live)
		if err != nil {
			var unsupported *v1review.UnsupportedError
			if errors.As(err, &unsupported) {
				return nil, errors.Wrapf(err, "%v", checkCtx.DBType)
			}
			return nil, err
		}
		return v1Advices(status, in.Type, advices), nil
	}
}

func v1Input[N any](checkCtx Context) *v1review.Input[N] {
	stmts, nodes := v1Statements[N](checkCtx)
	return &v1review.Input[N]{
		Type:                checkCtx.Rule.Type.String(),
		Statements:          stmts,
		Nodes:               nodes,
		Payload:             v1Payload(checkCtx.Rule),
		Original:            v1Schema(checkCtx.OriginalMetadata),
		Final:               v1Schema(checkCtx.FinalMetadata),
		DBSchema:            checkCtx.DBSchema,
		ObjectCaseSensitive: checkCtx.IsObjectCaseSensitive,
		CurrentDatabase:     checkCtx.CurrentDatabase,
		SessionUser:         checkCtx.SessionUser,
	}
}

func v1Advices(status storepb.Advice_Status, ruleType string, advices []v1review.Advice) []*storepb.Advice {
	var adviceList []*storepb.Advice
	for _, a := range advices {
		s, title := status, ruleType
		if a.Warning {
			s = storepb.Advice_WARNING
		}
		if a.Title != "" {
			title = a.Title
		}
		adviceList = append(adviceList, &storepb.Advice{Status: s, Code: int32(a.Code), Title: title, Content: a.Content, StartPosition: v1PositionPB(a.Start), EndPosition: v1PositionPB(a.End)})
	}
	return adviceList
}

func v1Payload(rule *storepb.SQLReviewRule) v1review.Payload {
	var p v1review.Payload
	if n := rule.GetNumberPayload(); n != nil {
		p.Number = &v1review.NumberPayload{Number: int(n.Number)}
	}
	if s := rule.GetStringArrayPayload(); s != nil {
		p.StringArray = &v1review.StringArrayPayload{List: s.List}
	}
	if n := rule.GetNamingPayload(); n != nil {
		p.Naming = &v1review.NamingPayload{Format: n.Format, MaxLength: int(n.MaxLength)}
	}
	if c := rule.GetNamingCasePayload(); c != nil {
		p.NamingCase = &v1review.CaseConfig{Upper: c.Upper}
	}
	if c := rule.GetCommentConventionPayload(); c != nil {
		p.Comment = &v1review.CommentPayload{Required: c.Required, MaxLength: int(c.MaxLength)}
	}
	return p
}

// priorBackupFacts resolves where a prior backup goes and whether it exists. A
// PostgreSQL backup goes to a schema of the reviewed database.
func priorBackupFacts(ctx context.Context, checkCtx Context) *v1review.PriorBackupFacts {
	database := common.BackupDatabaseNameOfEngine(checkCtx.DBType)
	var exists bool
	if checkCtx.DBType == storepb.Engine_POSTGRES {
		exists = checkCtx.OriginalMetadata.GetSchemaMetadata(database) != nil
	} else {
		exists = databaseExists(ctx, checkCtx, database)
	}
	return &v1review.PriorBackupFacts{
		TotalSize:      checkCtx.StatementsTotalSize,
		MaxSize:        common.MaxSheetCheckSize,
		Database:       database,
		DatabaseExists: exists,
	}
}

// databaseExists reports whether the reviewed instance has database.
func databaseExists(ctx context.Context, checkCtx Context, database string) bool {
	if checkCtx.ListDatabaseNamesFunc == nil {
		return false
	}

	names, err := checkCtx.ListDatabaseNamesFunc(ctx)
	if err != nil {
		slog.Debug("failed to list databases", log.BBError(err))
		return false
	}

	return slices.Contains(names, database)
}

func v1PositionPB(p *v1review.Position) *storepb.Position {
	if p == nil {
		return nil
	}
	return &storepb.Position{Line: p.Line, Column: p.Column}
}

// v1Schema converts a DatabaseMetadata snapshot to a v1review.Schema, nil for nil metadata.
func v1Schema(m *model.DatabaseMetadata) *v1review.Schema {
	if m == nil {
		return nil
	}
	return &v1review.Schema{Metadata: m.GetProto(), ObjectCaseSensitive: m.GetIsObjectCaseSensitive()}
}

// Package advisor runs SQL Review V1: a review config's rules over omni's V1
// rules for the engine, which it finds as the engine's v1review.Reviewer.
package parser

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review"
	"github.com/bytebase/omni/v1review/code"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store/model"
)

// Context is what a review reads besides the statements and the rules.
type Context struct {
	DBType                storepb.Engine
	DBSchema              *metadatapb.DatabaseSchemaMetadata
	OriginalMetadata      *model.DatabaseMetadata
	FinalMetadata         *model.DatabaseMetadata
	IsObjectCaseSensitive bool
	CurrentDatabase       string
	SessionUser           string
	EnablePriorBackup     bool
	EnableGhost           bool
	ListDatabaseNamesFunc func(context.Context) ([]string, error)
	// Prober runs the live probes the rules need. Nil means the review has no
	// live connection; a rule that needs one reports that it was not checked
	// (omni's v1review.UnsupportedError) rather than returning no advice.
	Prober db.Prober
	// TenantMode indicates whether to use database owner role for PostgreSQL tenant mode.
	// The probe's role switch belongs to the driver, which reads its own connection
	// context, so a caller that opens the driver for a review must pass this same value to
	// it (db.ConnectionContext.TenantMode); this field only decides whether a rule probes
	// as the owner or trusts the synced schema's owner.
	TenantMode bool
	// NoAppendBuiltin leaves out the builtin rules; tests only.
	NoAppendBuiltin bool
}

// StatementParser parses a script for SQL review, as StatementsForChecks does.
type StatementParser func(engine storepb.Engine, statements string) ([]omnianalysis.ParsedStatement, []*storepb.Advice)

// SQLReviewCheck checks the statements with sql review rules. parse runs only
// once the maximum SQL size rule passes.
func SQLReviewCheck(ctx context.Context, parse StatementParser, statements string, ruleList []*storepb.SQLReviewRule, checkContext Context) ([]*storepb.Advice, error) {
	if !checkContext.NoAppendBuiltin {
		// Append builtin rules only if the user hasn't overridden them in their config.
		for _, r := range GetBuiltinRules(checkContext.DBType) {
			if !slices.ContainsFunc(ruleList, func(userRule *storepb.SQLReviewRule) bool {
				return userRule.Type == r.Type && userRule.Engine == r.Engine
			}) {
				ruleList = append(ruleList, r)
			}
		}
	}

	// The maximum SQL size rule guards parser-based review. Once it fires,
	// stop here so large SQL does not continue into parsing.
	if i := slices.IndexFunc(ruleList, func(rule *storepb.SQLReviewRule) bool {
		return rule.Engine != storepb.Engine_ENGINE_UNSPECIFIED && rule.Engine == checkContext.DBType && rule.Type == storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE
	}); i >= 0 {
		if advice := checkStatementMaximumSQLSize(statements, ruleList[i]); advice != nil {
			return []*storepb.Advice{advice}, nil
		}
	}

	stmts, parseResult := parse(checkContext.DBType, statements)
	if len(stmts) == 0 || len(ruleList) == 0 {
		return parseResult, nil
	}

	if checkContext.FinalMetadata != nil {
		if advice := WalkThrough(ctx, checkContext.DBType, statements, checkContext.SessionUser, checkContext.FinalMetadata, stmts); advice != nil {
			for _, rule := range ruleList {
				if rule.Engine == checkContext.DBType && rule.Type == storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK {
					if status, err := statusOf(rule.Level); err == nil {
						advice.Status = status
					}
					return []*storepb.Advice{advice}, nil
				}
			}
		}
	}

	reviewer, _ := Capability[v1review.Reviewer](checkContext.DBType)
	r := &ruleReview{Context: checkContext, reviewer: reviewer, script: newScript(statements, stmts), size: len(statements)}

	var errorAdvices, warningAdvices []*storepb.Advice
	for _, rule := range ruleList {
		if rule.Engine != checkContext.DBType || rule.Type == storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE {
			continue
		}
		adviceList, err := r.check(ctx, rule)
		if err != nil {
			errorAdvices = append(errorAdvices, &storepb.Advice{
				Status:  storepb.Advice_ERROR,
				Code:    int32(code.Internal),
				Title:   rule.Type.String(),
				Content: fmt.Sprintf("Rule check failed: %v", err),
			})
			continue
		}
		for _, advice := range adviceList {
			switch advice.Status {
			case storepb.Advice_ERROR:
				if len(errorAdvices) < common.MaximumAdvicePerStatus {
					errorAdvices = append(errorAdvices, advice)
				}
			case storepb.Advice_WARNING:
				if len(warningAdvices) < common.MaximumAdvicePerStatus {
					warningAdvices = append(warningAdvices, advice)
				}
			default:
			}
		}
		// Skip remaining rules if we have enough error and warning advices.
		if len(errorAdvices) >= common.MaximumAdvicePerStatus && len(warningAdvices) >= common.MaximumAdvicePerStatus {
			break
		}
	}
	return append(errorAdvices, warningAdvices...), nil
}

// GetBuiltinRules returns the rules every review of engine runs unless its
// config sets them.
func GetBuiltinRules(engine storepb.Engine) []*storepb.SQLReviewRule {
	rules := []*storepb.SQLReviewRule{{
		Type:    storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE,
		Level:   storepb.SQLReviewRule_WARNING,
		Engine:  engine,
		Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: common.MaxSheetCheckSize}},
	}}
	reviewer, _ := Capability[v1review.Reviewer](engine)
	for _, ruleType := range []storepb.SQLReviewRule_Type{storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK, storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK} {
		if hasRule(reviewer, engine, ruleType) {
			rules = append(rules, &storepb.SQLReviewRule{Type: ruleType, Level: storepb.SQLReviewRule_WARNING, Engine: engine})
		}
	}
	return rules
}

// hasRule reports whether a review of engine with its reviewer, nil for none,
// can run rules of ruleType. SQLReviewCheck runs the walk-through itself,
// before the rules.
func hasRule(reviewer v1review.Reviewer, engine storepb.Engine, ruleType storepb.SQLReviewRule_Type) bool {
	if reviewer == nil {
		return false
	}
	if ruleType == storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK {
		return HasWalkThrough(engine)
	}
	return reviewer.HasRule(ruleType.String())
}

func statusOf(level storepb.SQLReviewRule_Level) (storepb.Advice_Status, error) {
	switch level {
	case storepb.SQLReviewRule_ERROR:
		return storepb.Advice_ERROR, nil
	case storepb.SQLReviewRule_WARNING:
		return storepb.Advice_WARNING, nil
	default:
		return storepb.Advice_STATUS_UNSPECIFIED, errors.Errorf("unexpected rule level type: %s", level)
	}
}

func newScript(statements string, stmts []omnianalysis.ParsedStatement) *v1review.Script {
	positions := omnianalysis.NewPositions(statements)
	script := make([]v1review.Statement[any], 0, len(stmts))
	for _, stmt := range stmts {
		at := positions.At(stmt.Start)
		start := &v1review.Position{Line: int32(at.Line), Column: int32(at.Column)}
		script = append(script, v1review.Statement[any]{Node: stmt.Node, Text: stmt.Text, BaseLine: at.Line - 1, Start: start})
	}
	return v1review.NewScript(script)
}

// review is one SQLReviewCheck's context and statements.
type ruleReview struct {
	Context
	reviewer v1review.Reviewer
	script   *v1review.Script
	size     int
}

func (r *ruleReview) check(ctx context.Context, rule *storepb.SQLReviewRule) (adviceList []*storepb.Advice, err error) {
	defer func() {
		if panicErr := recover(); panicErr != nil {
			panicErr, ok := panicErr.(error)
			if !ok {
				panicErr = errors.Errorf("%v", panicErr)
			}
			err = errors.Errorf("advisor check PANIC RECOVER, type: %v, err: %v", rule.Type, panicErr)
			slog.Error("advisor check PANIC RECOVER", log.BBError(panicErr), log.BBStack("panic-stack"))
		}
	}()

	if r.reviewer == nil {
		return nil, errors.Errorf("advisor: unknown db advisor type %v", r.DBType)
	}
	if !hasRule(r.reviewer, r.DBType, rule.Type) {
		return nil, errors.Errorf("advisor: unknown advisor %v for %v", rule.Type, r.DBType)
	}
	priorBackup := rule.Type == storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
	if rule.Type == storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK || (priorBackup && !r.EnablePriorBackup) {
		return nil, nil
	}
	status, err := statusOf(rule.Level)
	if err != nil {
		return nil, err
	}

	req := &v1review.Request{
		Type:                rule.Type.String(),
		Payload:             payloadOf(rule),
		Original:            schemaOf(r.OriginalMetadata),
		Final:               schemaOf(r.FinalMetadata),
		DBSchema:            r.DBSchema,
		ObjectCaseSensitive: r.IsObjectCaseSensitive,
		CurrentDatabase:     r.CurrentDatabase,
		SessionUser:         r.SessionUser,
	}
	if priorBackup {
		database := engines.BackupDatabaseName(r.DBType)
		var exists bool
		if location, _ := engines.PriorBackup(r.DBType); location == engines.BackupInSchema {
			exists = r.OriginalMetadata.GetSchemaMetadata(database) != nil
		} else {
			exists = r.databaseExists(ctx, database)
		}
		req.PriorBackup = &v1review.PriorBackupFacts{TotalSize: r.size, MaxSize: common.MaxSheetCheckSize, Database: database, DatabaseExists: exists}
	}
	live := &v1review.Live{
		Prober:         r.Prober,
		MaxProbes:      common.MaximumLintExplainSize,
		EnableGhost:    r.EnableGhost,
		GhostDatabase:  engines.BackupDatabaseName(r.DBType),
		DatabaseExists: r.databaseExists,
		TenantMode:     r.TenantMode,
	}
	live.RowEstimator, _ = db.As[db.RowEstimator](r.Prober)
	live.ColumnExtra, _ = db.As[db.ColumnExtraLookup](r.Prober)

	advices, err := r.reviewer.CheckRule(ctx, r.script, req, live)
	if err != nil {
		var unsupported *v1review.UnsupportedError
		if errors.As(err, &unsupported) {
			return nil, errors.Wrapf(err, "%v", r.DBType)
		}
		return nil, err
	}
	for _, a := range advices {
		advice := &storepb.Advice{Status: status, Code: int32(a.Code), Title: a.Title, Content: a.Content, StartPosition: positionOf(a.Start), EndPosition: positionOf(a.End)}
		if a.Warning {
			advice.Status = storepb.Advice_WARNING
		}
		if a.Title == "" {
			advice.Title = req.Type
		}
		adviceList = append(adviceList, advice)
	}
	return adviceList, nil
}

// databaseExists reports whether the reviewed instance has database.
func (r *ruleReview) databaseExists(ctx context.Context, database string) bool {
	if r.ListDatabaseNamesFunc == nil {
		return false
	}
	names, err := r.ListDatabaseNamesFunc(ctx)
	if err != nil {
		slog.Debug("failed to list databases", log.BBError(err))
		return false
	}
	return slices.Contains(names, database)
}

func payloadOf(rule *storepb.SQLReviewRule) v1review.Payload {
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

func schemaOf(m *model.DatabaseMetadata) *v1review.Schema {
	if m == nil {
		return nil
	}
	return &v1review.Schema{Metadata: m.GetProto(), ObjectCaseSensitive: m.GetIsObjectCaseSensitive()}
}

func positionOf(p *v1review.Position) *storepb.Position {
	if p == nil {
		return nil
	}
	return &storepb.Position{Line: p.Line, Column: p.Column}
}

func checkStatementMaximumSQLSize(statements string, rule *storepb.SQLReviewRule) *storepb.Advice {
	advice := &storepb.Advice{Status: storepb.Advice_ERROR, Code: int32(code.Internal), Title: rule.Type.String()}
	status, err := statusOf(rule.Level)
	if err != nil {
		advice.Content = fmt.Sprintf("Rule check failed: %v", err)
		return advice
	}
	payload := rule.GetNumberPayload()
	if payload == nil {
		advice.Content = "number_payload is required for this rule"
		return advice
	}
	size, maximum := len(statements), int(payload.Number)
	if size <= maximum {
		return nil
	}
	advice.Status, advice.Code = status, int32(code.StatementExceedMaximumSQLSize)
	advice.Content = fmt.Sprintf("The SQL size is %d bytes, which exceeds the maximum SQL size of %d bytes.", size, maximum)
	return advice
}

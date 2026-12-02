package advisor

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/bytebase/omni/v1review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

var v1MemoSeq atomic.Int64

// v1Adapter runs one engine's omni v1review rules as advisors.
type v1Adapter[N any] struct {
	getNode func(base.AST) (N, bool)
	memoKey string
}

// RegisterV1 registers every rule of e for engine. getNode unwraps a parsed
// statement's AST; a statement it rejects is not reviewed.
func RegisterV1[N any](engine storepb.Engine, getNode func(base.AST) (N, bool), e *v1review.Engine[N]) {
	v := &v1Adapter[N]{getNode: getNode, memoKey: fmt.Sprintf("v1review:%d", v1MemoSeq.Add(1))}
	for name, rule := range e.Rules {
		Register(engine, v1RuleType(engine, name), v.advisor(rule))
	}
	for name, rule := range e.LiveRules {
		Register(engine, v1RuleType(engine, name), v.liveAdvisor(rule))
	}
	for _, rule := range GetBuiltinRules(engine) {
		if rule.Type == storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK {
			Register(engine, rule.Type, &BuiltinWalkThroughCheckAdvisor{})
		}
	}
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

// statements returns the review's statements and their nodes, extracted once per review.
func (v *v1Adapter[N]) statements(checkCtx Context) ([]v1review.Statement[N], []N) {
	if cached, ok := checkCtx.Memo(v.memoKey); ok {
		if c, ok := cached.(v1Nodes[N]); ok {
			return c.stmts, c.nodes
		}
	}
	var c v1Nodes[N]
	for _, stmt := range checkCtx.ParsedStatements {
		if stmt.AST == nil {
			continue
		}
		node, ok := v.getNode(stmt.AST)
		if !ok {
			continue
		}
		var start *v1review.Position
		if stmt.Start != nil {
			start = &v1review.Position{Line: stmt.Start.Line, Column: stmt.Start.Column}
		}
		c.stmts = append(c.stmts, v1review.Statement[N]{Node: node, Text: stmt.Text, BaseLine: stmt.BaseLine(), Start: start})
		c.nodes = append(c.nodes, node)
	}
	checkCtx.SetMemo(v.memoKey, c)
	return c.stmts, c.nodes
}

func (v *v1Adapter[N]) advisor(rule v1review.Rule[N]) Func {
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		priorBackup := checkCtx.Rule.Type == storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
		if priorBackup && !checkCtx.EnablePriorBackup {
			return nil, nil
		}
		status, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		in := v.input(checkCtx)
		if err := checkTemplateTokens(checkCtx.Rule); err != nil {
			return nil, err
		}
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

// liveAdvisor runs a rule that reads the database through checkCtx.Prober.
func (v *v1Adapter[N]) liveAdvisor(rule v1review.LiveRule[N]) Func {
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
		in := v.input(checkCtx)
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

func (v *v1Adapter[N]) input(checkCtx Context) *v1review.Input[N] {
	stmts, nodes := v.statements(checkCtx)
	return &v1review.Input[N]{
		Type:                checkCtx.Rule.Type.String(),
		Statements:          stmts,
		Nodes:               nodes,
		Payload:             v1Payload(checkCtx.Rule),
		Original:            V1SchemaPtrOf(checkCtx.OriginalMetadata),
		Final:               V1SchemaPtrOf(checkCtx.FinalMetadata),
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

// checkTemplateTokens rejects a template naming payload holding a token its rule does not fill.
func checkTemplateTokens(rule *storepb.SQLReviewRule) error {
	allowed, ok := TemplateNamingTokens[rule.Type]
	if !ok || rule.GetNamingPayload() == nil {
		return nil
	}
	tokens, _ := ParseTemplateTokens(rule.GetNamingPayload().Format)
	for _, token := range tokens {
		if !allowed[token] {
			return errors.Errorf("invalid template %s for rule %s", token, rule.Type)
		}
	}
	return nil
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

func v1PositionPB(p *v1review.Position) *storepb.Position {
	if p == nil {
		return nil
	}
	return &storepb.Position{Line: p.Line, Column: p.Column}
}

// V1SchemaPtrOf converts a DatabaseMetadata snapshot to a v1review.Schema, nil for nil metadata.
func V1SchemaPtrOf(m *model.DatabaseMetadata) *v1review.Schema {
	if m == nil {
		return nil
	}
	return &v1review.Schema{Metadata: m.GetProto(), ObjectCaseSensitive: m.GetIsObjectCaseSensitive()}
}

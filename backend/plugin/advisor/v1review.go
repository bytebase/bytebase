package advisor

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/bytebase/omni/v1review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

var v1MemoSeq atomic.Int64

// V1 runs one engine's omni v1review rules as advisors.
type V1[N any] struct {
	// Engine holds the engine's rules and the positions their advice uses.
	Engine  *v1review.Engine[N]
	getNode func(base.AST) (N, bool)
	memoKey string
}

// RegisterV1 registers every rule of e for engine. getNode unwraps a parsed
// statement's AST; a statement it rejects is not reviewed.
func RegisterV1[N any](engine storepb.Engine, getNode func(base.AST) (N, bool), e *v1review.Engine[N]) *V1[N] {
	v := &V1[N]{Engine: e, getNode: getNode, memoKey: fmt.Sprintf("v1review:%d", v1MemoSeq.Add(1))}
	for name, rule := range e.Rules {
		ruleType, ok := storepb.SQLReviewRule_Type_value[name]
		if !ok {
			panic(fmt.Sprintf("advisor: omni %v rule %q is not a SQL review rule type", engine, name))
		}
		Register(engine, storepb.SQLReviewRule_Type(ruleType), v.advisor(rule))
	}
	return v
}

type v1Nodes[N any] struct {
	stmts []v1review.Statement[N]
	nodes []N
}

// Nodes returns the review's statements and their nodes, extracted once per review.
func (v *V1[N]) Nodes(checkCtx Context) ([]v1review.Statement[N], []N) {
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

func (v *V1[N]) advisor(rule v1review.Rule[N]) Func {
	return func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error) {
		priorBackup := checkCtx.Rule.Type == storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
		if priorBackup && !checkCtx.EnablePriorBackup {
			return nil, nil
		}
		status, err := NewStatusBySQLReviewRuleLevel(checkCtx.Rule.Level)
		if err != nil {
			return nil, err
		}
		stmts, nodes := v.Nodes(checkCtx)
		if err := checkTemplateTokens(checkCtx.Rule); err != nil {
			return nil, err
		}
		in := &v1review.Input[N]{
			Type:                checkCtx.Rule.Type.String(),
			Statements:          stmts,
			Nodes:               nodes,
			Payload:             v1Payload(checkCtx.Rule),
			Original:            V1SchemaPtrOf(checkCtx.OriginalMetadata),
			Final:               V1SchemaPtrOf(checkCtx.FinalMetadata),
			DBSchema:            checkCtx.DBSchema,
			ObjectCaseSensitive: checkCtx.IsObjectCaseSensitive,
			CurrentDatabase:     checkCtx.CurrentDatabase,
			SearchPath: func() []string {
				return model.NewDatabaseMetadata(checkCtx.DBSchema, nil, nil, checkCtx.DBType, checkCtx.IsObjectCaseSensitive).GetSearchPathForCurrentUser(checkCtx.SessionUser)
			},
		}
		if priorBackup {
			in.PriorBackup = priorBackupFacts(ctx, checkCtx)
		}
		advices, err := rule(in)
		if err != nil {
			return nil, err
		}
		var adviceList []*storepb.Advice
		for _, a := range advices {
			s, title := status, in.Type
			if a.Warning {
				s = storepb.Advice_WARNING
			}
			if a.Title != "" {
				title = a.Title
			}
			adviceList = append(adviceList, &storepb.Advice{Status: s, Code: int32(a.Code), Title: title, Content: a.Content, StartPosition: v1PositionPB(a.Start)})
		}
		return adviceList, nil
	}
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
		exists = DatabaseExists(ctx, checkCtx, database)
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

// NewAdvice returns advice placed at an omni v1review position.
func NewAdvice(status storepb.Advice_Status, c code.Code, title, content string, pos *v1review.Position) *storepb.Advice {
	return &storepb.Advice{Status: status, Code: c.Int32(), Title: title, Content: content, StartPosition: v1PositionPB(pos)}
}

// V1SchemaPtrOf converts a DatabaseMetadata snapshot to a v1review.Schema, nil for nil metadata.
func V1SchemaPtrOf(m *model.DatabaseMetadata) *v1review.Schema {
	if m == nil {
		return nil
	}
	return &v1review.Schema{Metadata: m.GetProto(), ObjectCaseSensitive: m.GetIsObjectCaseSensitive()}
}

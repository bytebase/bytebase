package mongodb

import (
	"context"

	"github.com/bytebase/omni/mongo"
	"github.com/bytebase/omni/mongo/analysis"
	omnicompletion "github.com/bytebase/omni/mongo/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine, omnicompletion.Engine)
	engine.QuerySpan = GetQuerySpan
	base.Register(engine, storepb.Engine_MONGODB)
}

// GetQuerySpan returns a QuerySpan for a MongoDB shell statement: its query
// type, and for a read, the analysis masking checks it by.
func GetQuerySpan(_ context.Context, _ base.GetQuerySpanContext, stmt base.Statement, _ string, _ string, _ bool) (*base.QuerySpan, error) {
	qt, _ := analysis.ClassifyStatement(stmt.Text)
	span := &base.QuerySpan{Type: qt}
	stmts, err := mongo.Parse(stmt.Text)
	if err != nil {
		return span, err
	}
	if len(stmts) != 1 {
		return span, nil
	}
	if a := analysis.Analyze(stmts[0].AST); a != nil && a.Operation.IsRead() {
		span.MongoDBAnalysis = a
	}
	return span, nil
}

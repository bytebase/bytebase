package mongodb

import (
	"context"
	"strings"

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

// GetQuerySpan returns a QuerySpan for a MongoDB shell statement, classifying
// the statement type and populating PredicatePaths from masking analysis.
func GetQuerySpan(_ context.Context, _ base.GetQuerySpanContext, stmt base.Statement, _ string, _ string, _ bool) (*base.QuerySpan, error) {
	span := &base.QuerySpan{
		Type: getQueryType(stmt.Text),
	}

	masking, err := analyzeMaskingStatement(stmt.Text)
	if err != nil {
		return span, err
	}
	if masking == nil {
		return span, nil
	}

	span.MongoDBAnalysis = masking

	if len(masking.PredicateFields) > 0 {
		span.PredicatePaths = make(map[string]*base.PathAST, len(masking.PredicateFields))
		for _, field := range masking.PredicateFields {
			span.PredicatePaths[field] = dotPathToPathAST(field)
		}
	}

	return span, nil
}

// getQueryType parses a MongoDB shell statement and returns its query type.
func getQueryType(statement string) base.QueryType {
	qt, _ := analysis.ClassifyStatement(statement)
	return base.OmniQueryType(qt)
}

// dotPathToPathAST converts a dot-delimited field path (e.g. "contact.phone")
// into a PathAST with ItemSelector nodes.
func dotPathToPathAST(dotPath string) *base.PathAST {
	parts := strings.Split(dotPath, ".")
	nodes := make([]base.SelectorNode, len(parts))
	for i, part := range parts {
		nodes[i] = base.NewItemSelector(part)
	}
	return base.BuildPathAST(nodes)
}

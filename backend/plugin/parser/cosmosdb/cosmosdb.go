package cosmosdb

import (
	"context"
	"log/slog"

	"github.com/bytebase/omni/cosmosdb/analysis"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine)
	engine.QuerySpan = GetQuerySpan
	base.Register(engine, storepb.Engine_COSMOSDB)
}

func GetQuerySpan(_ context.Context, _ base.GetQuerySpanContext, stmt base.Statement, _, _ string, _ bool) (*base.QuerySpan, error) {
	return getQuerySpanImpl(stmt.Text)
}

func getQuerySpanImpl(statement string) (*base.QuerySpan, error) {
	qa, err := analysis.AnalyzeQuery(statement)
	if err != nil {
		return nil, err
	}
	if qa == nil {
		return &base.QuerySpan{
			Results:        []base.QuerySpanResult{},
			PredicatePaths: nil,
		}, nil
	}

	sourceFieldPaths := make(map[string][]*base.PathAST)
	if !qa.SelectStar {
		for _, proj := range qa.Projections {
			for _, fp := range proj.SourcePaths {
				if len(fp) == 0 {
					continue
				}
				sourceFieldPaths[proj.Name] = append(sourceFieldPaths[proj.Name], fieldPathToPathAST(fp))
			}
		}
	}

	result := base.QuerySpanResult{
		SourceFieldPaths: sourceFieldPaths,
		SelectAsterisk:   qa.SelectStar,
	}

	var predicatePaths map[string]*base.PathAST
	if len(qa.Predicates) > 0 {
		predicatePaths = make(map[string]*base.PathAST)
		for _, fp := range qa.Predicates {
			if len(fp) == 0 {
				continue
			}
			pathAST := fieldPathToPathAST(fp)
			str, err := pathAST.String()
			if err != nil {
				slog.Warn("failed to convert path ast to string", log.BBError(err))
				continue
			}
			predicatePaths[str] = pathAST
		}
	}

	return &base.QuerySpan{
		Results:        []base.QuerySpanResult{result},
		PredicatePaths: predicatePaths,
	}, nil
}

// fieldPathToPathAST converts an omni analysis.FieldPath to a base.PathAST,
// folding consecutive (property, array-index) selectors into one base.ArraySelector.
func fieldPathToPathAST(fp analysis.FieldPath) *base.PathAST {
	if len(fp) == 0 {
		return nil
	}
	return base.BuildPathAST(mergeSelectors(fp))
}

// mergeSelectors converts omni selectors to base.SelectorNode values,
// merging an array selector into the preceding item selector when possible.
func mergeSelectors(fp analysis.FieldPath) []base.SelectorNode {
	var nodes []base.SelectorNode
	for i := 0; i < len(fp); i++ {
		s := fp[i]
		if s.IsArray() && len(nodes) > 0 {
			prev := nodes[len(nodes)-1]
			nodes[len(nodes)-1] = base.NewArraySelector(prev.GetIdentifier(), s.ArrayIndex)
		} else if s.IsArray() {
			nodes = append(nodes, base.NewArraySelector(s.Name, s.ArrayIndex))
		} else {
			nodes = append(nodes, base.NewItemSelector(s.Name))
		}
	}
	return nodes
}

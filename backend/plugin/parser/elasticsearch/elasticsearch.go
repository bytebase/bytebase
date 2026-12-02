package elasticsearch

import (
	"context"

	es "github.com/bytebase/omni/elasticsearch"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(es.Engine)
	engine.QuerySpan = GetQuerySpan
	base.Register(engine, storepb.Engine_ELASTICSEARCH)
}

// GetQuerySpan returns the query span for an ElasticSearch REST API request.
func GetQuerySpan(_ context.Context, _ base.GetQuerySpanContext, stmt base.Statement, _, _ string, _ bool) (*base.QuerySpan, error) {
	rawSpan, err := es.GetQuerySpan(stmt.Text)
	if err != nil {
		return nil, err
	}
	span := &base.QuerySpan{Type: rawSpan.Type, ElasticsearchAnalysis: rawSpan.ElasticsearchAnalysis}
	if rawSpan.PredicatePaths != nil {
		span.PredicatePaths = make(map[string]*base.PathAST, len(rawSpan.PredicatePaths))
		for key, p := range rawSpan.PredicatePaths {
			span.PredicatePaths[key] = convertPathAST(p)
		}
	}
	return span, nil
}

func convertPathAST(p *es.PathAST) *base.PathAST {
	if p == nil || p.Root == nil {
		return nil
	}
	var nodes []base.SelectorNode
	for src := p.Root; src != nil; src = src.Next {
		nodes = append(nodes, base.NewItemSelector(src.Name))
	}
	return base.BuildPathAST(nodes)
}

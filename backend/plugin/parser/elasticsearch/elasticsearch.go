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
	return &base.QuerySpan{Type: rawSpan.Type, ElasticsearchAnalysis: rawSpan.ElasticsearchAnalysis}, nil
}

package cosmosdb

import (
	"context"

	"github.com/bytebase/omni/cosmosdb/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine)
	engine.QuerySpan = GetQuerySpan
	base.Register(engine, storepb.Engine_COSMOSDB)
}

// GetQuerySpan returns the span of a Cosmos DB query, which carries only its
// analysis: masking reads the fields it returns and filters on from it.
func GetQuerySpan(_ context.Context, _ base.GetQuerySpanContext, stmt base.Statement, _, _ string, _ bool) (*base.QuerySpan, error) {
	qa, err := analysis.AnalyzeQuery(stmt.Text)
	if err != nil {
		return nil, err
	}
	return &base.QuerySpan{CosmosDBAnalysis: qa}, nil
}

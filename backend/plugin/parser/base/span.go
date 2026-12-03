package base

import (
	"context"
	"errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	"github.com/bytebase/omni/elasticsearch"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	"github.com/bytebase/omni/mongo"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// QueryType is the permission class of a query.
type QueryType = omnianalysis.QueryType

const (
	QueryTypeUnknown = omnianalysis.QueryTypeUnknown
	Select           = omnianalysis.Select
	Explain          = omnianalysis.Explain
	SelectInfoSchema = omnianalysis.SelectInfoSchema
	DDL              = omnianalysis.DDL
	DML              = omnianalysis.DML
)

// SourceColumnSet is the set of source columns contributing to a query span.
type SourceColumnSet = omnianalysis.ColumnSet

// QuerySpan is the span for a query.
type QuerySpan struct {
	Type QueryType
	// ExplainAnalyze marks a typed EXPLAIN ANALYZE: Type is the executed
	// statement's, and the result is its plan, so the caller must hold the
	// explain permission as well as Type's.
	ExplainAnalyze bool
	// Results are the result columns of a query span.
	// Currently, SourceColumns in the QuerySpanResult are only for the fields in the Query.
	Results []QuerySpanResult
	// SourceColumns are the source columns contributing to the span.
	// SourceColumns here are the source columns for the whole query span, containing fields, where conditions, join conditions, etc.
	// A statement that is not a SELECT carries the tables it touches here, at the table level.
	// It holds a view the statement names and never what the view reads, so the
	// access check authorizes a read of a view on the view alone.
	SourceColumns SourceColumnSet
	// TablesBehindViews are the tables and views that the views in SourceColumns
	// read, which the access check never authorizes on. A stale snapshot of their
	// databases fails the span as a view's definition reads them, so they are
	// re-synced with the databases of SourceColumns.
	TablesBehindViews SourceColumnSet
	// PredicateColumns are the source columns contributing to the span.
	// PredicateColumns here are the source columns for the where conditions.
	PredicateColumns SourceColumnSet
	// CosmosDBAnalysis is a Cosmos DB query's analysis, nil for a blank statement.
	CosmosDBAnalysis *cosmosanalysis.QueryAnalysis
	// MongoDBAnalysis is a MongoDB read's analysis, nil for any other statement.
	MongoDBAnalysis *mongoanalysis.StatementAnalysis
	// ElasticsearchAnalysis caches the masking analysis for Elasticsearch statements, populated by GetQuerySpan.
	ElasticsearchAnalysis     *esanalysis.RequestAnalysis
	NotFoundError             error
	FunctionNotSupportedError error
	// UnresolvedColumnsError prevents masking consumers from treating missing
	// column metadata as an absence of masking policies. Other consumers may ignore it.
	UnresolvedColumnsError *UnresolvedColumnsError
}

// UnresolvedColumnsError identifies relations whose synced metadata has no columns.
type UnresolvedColumnsError = omnianalysis.UnresolvedColumnsError

// QuerySpanResult is the result column of a query span.
type QuerySpanResult = omnianalysis.QuerySpanResult

// ColumnResource is the resource key for a column, or a whole table when Column is empty.
type ColumnResource = omnianalysis.ColumnResource

// GetQuerySpanContext is the session query spans are resolved in. GetQuerySpan
// sets its default database, schema and case rule.
type GetQuerySpanContext = omnianalysis.QuerySpanRequest

// SchemaResource is a ColumnResource that names a whole table.
type SchemaResource = omnianalysis.ColumnResource

// GetQuerySpan gets the span of a query from pre-split statements.
// The interface will return the query spans with non-critical errors, or return an error if the query is invalid.
// Callers should split the SQL first using SplitMultiSQL and pass the resulting []Statement.
func GetQuerySpan(ctx context.Context, gCtx GetQuerySpanContext, engine storepb.Engine, statements []Statement, database, schema string, ignoreCaseSensitive bool) ([]*QuerySpan, error) {
	var nonEmpty []Statement
	for _, stmt := range statements {
		if !stmt.Empty {
			nonEmpty = append(nonEmpty, stmt)
		}
	}
	if len(nonEmpty) == 0 {
		return nil, nil
	}
	if documentSpan := documentSpans[engine]; documentSpan != nil {
		var results []*QuerySpan
		for _, stmt := range nonEmpty {
			span, err := documentSpan(stmt.Text)
			if err != nil {
				return nil, err
			}
			results = append(results, span)
		}
		return results, nil
	}
	resolver, ok := Capability[omnianalysis.QuerySpanResolver](engine)
	if !ok {
		return nil, nil
	}
	var omniStatements []omnianalysis.QuerySpanStatement
	for _, stmt := range nonEmpty {
		start := omnianalysis.Position{Line: 1, Column: 1}
		if stmt.Start != nil {
			start = omnianalysis.Position{Line: int(stmt.Start.Line), Column: int(stmt.Start.Column)}
		}
		omniStatements = append(omniStatements, omnianalysis.QuerySpanStatement{Text: stmt.Text, Start: start})
	}
	gCtx.DefaultDatabase, gCtx.DefaultSchema, gCtx.IgnoreCaseSensitive = database, schema, ignoreCaseSensitive
	if get := gCtx.Catalog.GetDatabase; get != nil {
		// Each database is read once per script.
		databases := map[string]*omnianalysis.Database{}
		gCtx.Catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
			if database, ok := databases[name]; ok {
				return database, nil
			}
			database, err := get(ctx, name)
			if err != nil {
				return nil, err
			}
			databases[name] = database
			return database, nil
		}
	}
	spans, err := resolver.QuerySpans(ctx, gCtx, omniStatements)
	if err != nil {
		return nil, querySpanError(err)
	}
	results := make([]*QuerySpan, 0, len(spans))
	for _, span := range spans {
		results = append(results, omniResolvedSpan(span))
	}
	return results, nil
}

// documentSpans resolve a document engine's statement, whose span carries the
// analysis that masks its documents.
var documentSpans = map[storepb.Engine]func(statement string) (*QuerySpan, error){
	storepb.Engine_COSMOSDB: func(statement string) (*QuerySpan, error) {
		a, err := cosmosanalysis.AnalyzeQuery(statement)
		return &QuerySpan{CosmosDBAnalysis: a}, err
	},
	storepb.Engine_ELASTICSEARCH: func(statement string) (*QuerySpan, error) {
		span, err := elasticsearch.GetQuerySpan(statement)
		if err != nil {
			return nil, err
		}
		return &QuerySpan{Type: span.Type, ElasticsearchAnalysis: span.ElasticsearchAnalysis}, nil
	},
	storepb.Engine_MONGODB: func(statement string) (*QuerySpan, error) {
		queryType, _ := mongoanalysis.ClassifyStatement(statement)
		span := &QuerySpan{Type: queryType}
		stmts, err := mongo.Parse(statement)
		if len(stmts) == 1 {
			if a := mongoanalysis.Analyze(stmts[0].AST); a != nil && a.Operation.IsRead() {
				span.MongoDBAnalysis = a
			}
		}
		return span, err
	},
}

// querySpanError returns the not-found or unsupported-type error inside err,
// which carries less noise, or err.
// TODO(d): remove resource not found error checks.
func querySpanError(err error) error {
	var resourceNotFound *omnianalysis.ResourceNotFoundError
	if errors.As(err, &resourceNotFound) {
		return resourceNotFound
	}
	var typeNotSupported *omnianalysis.TypeNotSupportedError
	if errors.As(err, &typeNotSupported) {
		return typeNotSupported
	}
	return err
}

// omniResolvedSpan is an omni span as GetQuerySpan returns it.
func omniResolvedSpan(span *omnianalysis.ResolvedSpan) *QuerySpan {
	if span == nil {
		return nil
	}
	out := &QuerySpan{
		Type:                   span.Type,
		ExplainAnalyze:         span.ExplainAnalyze,
		SourceColumns:          span.SourceColumns,
		TablesBehindViews:      span.TablesBehindViews,
		Results:                span.Results,
		PredicateColumns:       span.PredicateColumns,
		UnresolvedColumnsError: span.UnresolvedColumnsError,
	}
	if span.NotFoundError != nil {
		out.NotFoundError = span.NotFoundError
	} else if span.LookupError != nil {
		out.NotFoundError = span.LookupError
	}
	if span.FunctionNotSupportedError != nil {
		out.FunctionNotSupportedError = span.FunctionNotSupportedError
	}
	return out
}

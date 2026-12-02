package base

import (
	"context"
	"fmt"

	omnianalysis "github.com/bytebase/omni/analysis"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"

	"github.com/bytebase/bytebase/backend/store/model"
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

// MixUserSystemTablesError reports a query that reads user and system tables together.
var MixUserSystemTablesError = omnianalysis.ErrMixUserSystemTables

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
	SourceColumns SourceColumnSet
	// PredicateColumns are the source columns contributing to the span.
	// PredicateColumns here are the source columns for the where conditions.
	PredicateColumns SourceColumnSet
	// PredicatePaths stores the paths of fields used in query predicates for document databases
	// (CosmosDB, MongoDB, Elasticsearch). For CosmosDB, paths begin with the container name.
	// For MongoDB and Elasticsearch, paths are dot-delimited field names (e.g. "contact.phone").
	PredicatePaths map[string]*PathAST
	// MongoDBAnalysis caches the masking analysis for MongoDB statements, populated by GetQuerySpan.
	MongoDBAnalysis *MongoDBAnalysis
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
type QuerySpanResult struct {
	// Name is the result name of a query.
	Name string
	// SourceColumns are the source columns contributing to the span result.
	SourceColumns SourceColumnSet
	// IsPlainField indicates whether the field is a plain column reference (true) or an expression (false).
	IsPlainField bool
	// SourceFieldPaths is used for Cosmos DB only, to store the source field paths for each projected output name.
	// Multiple paths per key support expression projections (e.g., CONCAT(c.name, c.email) references two fields).
	SourceFieldPaths map[string][]*PathAST
	// SelectAsterisk indicates whether the field is selected by asterisk, used by Cosmos DB.
	SelectAsterisk bool
	// Invisible marks a table column that SELECT * leaves out, such as an
	// Oracle INVISIBLE column. A reference by name still resolves it.
	Invisible bool
}

// ColumnResource is the resource key for a column, or a whole table when Column is empty.
type ColumnResource = omnianalysis.ColumnResource

type GetQuerySpanContext struct {
	InstanceID                    string
	GetDatabaseMetadataFunc       GetDatabaseMetadataFunc
	ListDatabaseNamesFunc         ListDatabaseNamesFunc
	GetLinkedDatabaseMetadataFunc GetLinkedDatabaseMetadataFunc
	// CaseSensitiveDatabaseNames matches database names as written even when
	// the span ignores case.
	CaseSensitiveDatabaseNames bool
}

// GetDatabaseMetadataFunc is the function to get database metadata.
// It may return nil metadata and a nil error when Bytebase has not synced the
// database's schema, as in the window after an instance is added; callers must
// check for nil before use.
type GetDatabaseMetadataFunc func(context.Context, string, string) (string, *model.DatabaseMetadata, error)

// ListDatabaseNamesFunc is the function to list database names.
type ListDatabaseNamesFunc func(context.Context, string) ([]string, error)

type GetLinkedDatabaseMetadataFunc func(context.Context, string, string, string) (string, string, *model.DatabaseMetadata, error)

// SchemaResource is the resource of the schema.
type SchemaResource struct {
	Database string
	Schema   string
	Table    string

	// LinkedServer is the remote reference as the statement wrote it: an MSSQL linked server or
	// an Oracle database link. Empty for a table on the connected server.
	LinkedServer string
}

// String implements fmt.Stringer interface.
func (r SchemaResource) String() string {
	return fmt.Sprintf("%s.%s.%s", r.Database, r.Schema, r.Table)
}

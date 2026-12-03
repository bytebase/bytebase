package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	"github.com/bytebase/omni/document"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
)

// documentMasker masks query results for document-oriented databases
// (CosmosDB, MongoDB, Elasticsearch) that require per-engine masking logic.
type documentMasker func(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	queryContext db.QueryContext,
	check *maskingCheck,
) error

// getDocumentMasker returns the appropriate documentMasker for the given engine,
// or nil if the engine does not use document-based masking.
func getDocumentMasker(engine storepb.Engine) documentMasker {
	switch engine {
	case storepb.Engine_COSMOSDB:
		return maskCosmosDB
	case storepb.Engine_MONGODB:
		return maskMongoDB
	case storepb.Engine_ELASTICSEARCH:
		return maskElasticsearch
	default:
		return nil
	}
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// loadDocumentDatabase returns the synced metadata of a database and the
// masking schemas of its tables, neither for one that is not synced.
func loadDocumentDatabase(ctx context.Context, stores *store.Store, instanceID, databaseName string) (*document.Database, error) {
	dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: databaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema: %q", databaseName)
	}
	if dbSchema == nil {
		return &document.Database{}, nil
	}
	database := &document.Database{Metadata: dbSchema.GetProto()}
	for _, schema := range dbSchema.GetConfig().GetSchemas() {
		for _, table := range schema.GetTables() {
			database.Tables = append(database.Tables, document.Table{Name: table.GetName(), Schema: documentSchema(table.GetObjectSchema())})
		}
	}
	return database, nil
}

// errPredicateRefusal refuses, before execution, a statement whose conditions
// or scripts test a masked field; the caller reports it as the statement's
// error.
type errPredicateRefusal struct {
	message string
}

func (e *errPredicateRefusal) Error() string {
	return e.message
}

// maskingCheck is what preExecuteMaskingCheck read to check the statements,
// which their results are masked by.
type maskingCheck struct {
	// elasticsearch is the Elasticsearch masking of the database, and
	// elasticsearchMappings, per span, the field mappings it was checked by.
	elasticsearch         *esanalysis.Masking
	elasticsearchMappings []esanalysis.Mappings
}

// preExecuteMaskingCheck refuses the statements masking cannot cover. A
// MongoDB or Elasticsearch condition on a masked field returns
// *errPredicateRefusal.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	driver db.Driver,
	spans []*parserbase.QuerySpan,
) (*maskingCheck, error) {
	switch engine {
	case storepb.Engine_MONGODB:
		return nil, checkMongoDB(newMongoDBMasking(ctx, stores, database), spans)
	case storepb.Engine_ELASTICSEARCH:
		documents, err := loadDocumentDatabase(ctx, stores, database.InstanceID, database.DatabaseName)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		reader, ok := db.As[elasticsearchMappingReader](driver)
		if !ok {
			return nil, connect.NewError(connect.CodeInternal, errors.New("the Elasticsearch driver reads no field mappings"))
		}
		return checkElasticsearch(ctx, esanalysis.NewMasking(documents), reader, spans)
	default:
		return nil, nil
	}
}

// ---------------------------------------------------------------------------
// Shared JSON masking utilities
// ---------------------------------------------------------------------------

// documentSchema converts a masking schema for omni's document walks.
func documentSchema(schema *storepb.ObjectSchema) *document.Schema {
	if schema == nil {
		return nil
	}
	converted := &document.Schema{Tag: schema.GetSemanticType()}
	switch schema.GetType() {
	case storepb.ObjectSchema_OBJECT:
		converted.Type = document.Object
	case storepb.ObjectSchema_ARRAY:
		converted.Type = document.Array
	default:
	}
	if structKind := schema.GetStructKind(); structKind != nil {
		converted.Properties = map[string]*document.Schema{}
		for name, property := range structKind.GetProperties() {
			converted.Properties[name] = documentSchema(property)
		}
	}
	if arrayKind := schema.GetArrayKind(); arrayKind != nil {
		converted.Items = documentSchema(arrayKind.GetKind())
	}
	return converted
}

// documentMask masks a value by the masker of its semantic type: an object or
// an array whole, as the JSON text it encodes.
func documentMask(semanticTypeToMasker map[string]masker.Masker) document.MaskFunc {
	return func(semanticType string, value any) (any, bool, error) {
		m, ok := semanticTypeToMasker[semanticType]
		if !ok {
			return value, false, nil
		}
		switch value.(type) {
		case map[string]any, []any:
			jsonBytes, err := json.Marshal(value)
			if err != nil {
				return nil, true, errors.Wrap(err, "failed to marshal JSON member")
			}
			value = string(jsonBytes)
		default:
		}
		rowValue, ok := getRowValueFromJSONAtomicMember(value)
		if !ok {
			return nil, true, errors.Errorf("cannot mask JSON member of type %T", value)
		}
		return getJSONMemberFromRowValue(m.Mask(&masker.MaskData{Data: rowValue})), true, nil
	}
}

// getJSONMemberFromRowValue returns a masked member. A masker returns its
// input's kind, one of those getRowValueFromJSONAtomicMember gives, or a string.
func getJSONMemberFromRowValue(rowValue *v1pb.RowValue) any {
	switch rowValue := rowValue.Kind.(type) {
	case *v1pb.RowValue_BoolValue:
		return rowValue.BoolValue
	case *v1pb.RowValue_DoubleValue:
		return rowValue.DoubleValue
	case *v1pb.RowValue_StringValue:
		return rowValue.StringValue
	default:
		return nil
	}
}

func getRowValueFromJSONAtomicMember(data any) (result *v1pb.RowValue, ok bool) {
	if data == nil {
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_NullValue{},
		}, true
	}
	switch data := data.(type) {
	case string:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{StringValue: data},
		}, true
	case float64:
		// https://pkg.go.dev/encoding/json#Unmarshal
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_DoubleValue{DoubleValue: data},
		}, true
	case json.Number:
		// A number about to be masked is masked as a double, as one decoded
		// without UseNumber is; one a double cannot hold, such as 1e400, by its text.
		f, err := data.Float64()
		if err != nil {
			return &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{StringValue: data.String()},
			}, true
		}
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_DoubleValue{DoubleValue: f},
		}, true
	case bool:
		return &v1pb.RowValue{
			Kind: &v1pb.RowValue_BoolValue{BoolValue: data},
		}, true
	}
	return nil, false
}

// ---------------------------------------------------------------------------
// CosmosDB
// ---------------------------------------------------------------------------

func maskCosmosDB(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	queryContext db.QueryContext,
	_ *maskingCheck,
) error {
	if len(spans) != 1 {
		return connect.NewError(connect.CodeInternal, errors.New("expected one span for CosmosDB"))
	}
	documents, err := loadDocumentDatabase(ctx, stores, database.InstanceID, database.DatabaseName)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return maskCosmosDBResults(spans[0].CosmosDBAnalysis, results, documents.Schema(queryContext.Container), semanticTypeToMaskerMap)
}

func maskCosmosDBResults(analysis *cosmosanalysis.QueryAnalysis, results []*v1pb.QueryResult, objectSchema *document.Schema, semanticTypeToMaskerMap map[string]masker.Masker) error {
	if path, semanticType := analysis.MaskedPredicate(objectSchema); semanticType != "" {
		for _, result := range results {
			result.Error = fmt.Sprintf("using path %q tagged by semantic type %q in WHERE clause is not allowed", path.String(), semanticType)
			result.Rows = nil
			result.RowsCount = 0
		}
		return nil
	}
	mask := documentMask(semanticTypeToMaskerMap)
	for _, result := range results {
		for _, row := range result.Rows {
			if len(row.Values) != 1 {
				continue
			}
			value := row.Values[0].GetStringValue()
			masked, err := analysis.MaskResult(value, objectSchema, mask)
			if err != nil {
				return connect.NewError(connect.CodeInternal, err)
			}
			if masked != value {
				row.Values[0] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: masked}}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// MongoDB
// ---------------------------------------------------------------------------

func newMongoDBMasking(ctx context.Context, stores *store.Store, database *store.DatabaseMessage) *mongoanalysis.Masking {
	return mongoanalysis.NewMasking(database.DatabaseName, func(name string) (*document.Database, error) {
		return loadDocumentDatabase(ctx, stores, database.InstanceID, name)
	})
}

func checkMongoDB(masking *mongoanalysis.Masking, spans []*parserbase.QuerySpan) error {
	for _, span := range spans {
		refusal, err := masking.Check(span.MongoDBAnalysis)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		if refusal != nil {
			return mongoDBRefusal(span.MongoDBAnalysis, refusal)
		}
	}
	return nil
}

func mongoDBRefusal(analysis *mongoanalysis.StatementAnalysis, refusal *mongoanalysis.MaskingRefusal) error {
	if condition := refusal.Condition; condition != nil {
		switch {
		case condition.Opaque:
			return &errPredicateRefusal{message: fmt.Sprintf("using %q in query predicate is not allowed on a collection with fields tagged by a semantic type", condition.Path)}
		case condition.Field == condition.Path:
			return &errPredicateRefusal{message: fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", condition.Path, condition.Tag)}
		default:
			return &errPredicateRefusal{message: fmt.Sprintf("using field %q, which holds field %q tagged by semantic type %q, in query predicate is not allowed", condition.Path, condition.Field, condition.Tag)}
		}
	}
	switch {
	case refusal.Read != nil:
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("the query reads collection %q of database %q, which has data masking, through a view, another database, $unionWith, $facet, a $lookup pipeline or a $lookup whose \"as\" is a dotted path; MongoDB dynamic masking supports reading it directly or joining it by localField and foreignField", refusal.Read.Collection, refusal.Read.Database))
	case analysis.Operation == mongoanalysis.OpAggregate && analysis.UnsupportedStage != "":
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("MongoDB aggregate() with stage %q on collection %q is not supported for dynamic masking. Supported operations are find(), findOne(), and aggregate() with shape-preserving stages only", analysis.UnsupportedStage, analysis.Collection))
	case analysis.Operation == mongoanalysis.OpFind || analysis.Operation == mongoanalysis.OpFindOne:
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("MongoDB %s() with a projection that computes a field on collection %q is not supported for dynamic masking. A projection may only include or exclude fields", analysis.MethodName, analysis.Collection))
	default:
		operation := analysis.MethodName
		if operation == "" {
			operation = "unknown"
		}
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("MongoDB operation %q on collection %q is not supported for dynamic masking in this release. Supported operations are find() and findOne()", operation+"()", analysis.Collection))
	}
}

func maskMongoDB(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	_ db.QueryContext,
	_ *maskingCheck,
) error {
	return maskMongoDBResults(newMongoDBMasking(ctx, stores, database), spans, results, semanticTypeToMaskerMap)
}

func maskMongoDBResults(masking *mongoanalysis.Masking, spans []*parserbase.QuerySpan, results []*v1pb.QueryResult, semanticTypeToMaskerMap map[string]masker.Masker) error {
	mask := documentMask(semanticTypeToMaskerMap)
	for i, result := range results {
		if i >= len(spans) {
			continue
		}
		schema, err := masking.ResultSchema(spans[i].MongoDBAnalysis)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		if schema == nil {
			continue
		}
		for _, row := range result.Rows {
			if len(row.Values) == 0 {
				continue
			}
			value := row.Values[0].GetStringValue()
			if value == "" {
				continue
			}
			masked, err := document.MaskJSON(value, schema, mask)
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to mask MongoDB response"))
			}
			row.Values[0] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: masked}}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Elasticsearch
// ---------------------------------------------------------------------------

// elasticsearchMappingReader reads the field mappings of indices and data
// streams, which Elasticsearch masking checks and masks a request by.
type elasticsearchMappingReader interface {
	FieldMappings(ctx context.Context, tables []string) (esanalysis.Mappings, error)
}

// checkElasticsearch reads, for each span, the field mappings of the masked
// tables it reads and checks it by them. A mapping it cannot read refuses the
// span.
func checkElasticsearch(ctx context.Context, masking *esanalysis.Masking, reader elasticsearchMappingReader, spans []*parserbase.QuerySpan) (*maskingCheck, error) {
	check := &maskingCheck{elasticsearch: masking}
	for _, span := range spans {
		var mappings esanalysis.Mappings
		if tables := masking.TablesNeedingMapping(span.ElasticsearchAnalysis); len(tables) > 0 {
			var err error
			if mappings, err = reader.FieldMappings(ctx, tables); err != nil {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err, "data masking is configured and cannot read the field mappings of %s", quoteNames(tables)))
			}
		}
		if refusal := masking.Check(span.ElasticsearchAnalysis, mappings); refusal != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, elasticsearchRefusal(refusal))
		}
		check.elasticsearchMappings = append(check.elasticsearchMappings, mappings)
	}
	return check, nil
}

func elasticsearchRefusal(refusal *esanalysis.MaskingRefusal) error {
	switch {
	case len(refusal.Unresolved) > 0:
		return errors.Errorf("cannot tell which indices %s read when data masking is configured; name synced indices, aliases or data streams, or sync the database", quoteNames(refusal.Unresolved))
	case len(refusal.Features) > 0:
		names := make([]string, 0, len(refusal.Features))
		for _, f := range refusal.Features {
			names = append(names, esanalysis.BlockedFeatureNames[f])
		}
		return errors.Errorf("the following features are not supported when data masking is configured: %s", strings.Join(names, ", "))
	case len(refusal.SourceTables) > 0:
		return errors.Errorf("a _source read of %s is not supported when data masking is configured; name one index", quoteNames(refusal.SourceTables))
	case refusal.Tag != "" && refusal.TaggedField != "":
		return &errPredicateRefusal{message: fmt.Sprintf("using field %q, which holds field %q tagged by semantic type %q, in query predicate is not allowed", refusal.Field, refusal.TaggedField, refusal.Tag)}
	case refusal.Tag != "":
		return &errPredicateRefusal{message: fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", refusal.Field, refusal.Tag)}
	case refusal.ScriptSort:
		return &errPredicateRefusal{message: fmt.Sprintf("the values of a script sort %v; sort by fields", esanalysis.ErrUnmaskable)}
	case refusal.RuntimeField != "":
		return &errPredicateRefusal{message: fmt.Sprintf("using runtime field %q of index %q in a query, sort or fields parameter is not allowed when data masking is configured: its script may read masked fields", refusal.RuntimeField, refusal.Table)}
	case refusal.MissingMapping != "":
		return errors.Errorf("the field mapping of index %q, which has data masking configured, was not read", refusal.MissingMapping)
	default:
		return errors.New("this Elasticsearch API is not supported when data masking is configured on the target index")
	}
}

func quoteNames(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = fmt.Sprintf("%q", name)
	}
	return strings.Join(quoted, ", ")
}

// maskElasticsearch masks the results by the masking and field mappings their
// statements were checked by.
func maskElasticsearch(
	_ context.Context,
	_ *store.Store,
	_ *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	_ db.QueryContext,
	check *maskingCheck,
) error {
	if check == nil || check.elasticsearch == nil {
		return connect.NewError(connect.CodeInternal, errors.New("the Elasticsearch results were not checked for masking"))
	}
	return maskElasticsearchResults(check.elasticsearch, check.elasticsearchMappings, spans, results, semanticTypeToMaskerMap)
}

// maskElasticsearchResults masks each result by the mappings its span was
// checked by, or refuses one holding a document or a value masking cannot
// place.
func maskElasticsearchResults(masking *esanalysis.Masking, mappings []esanalysis.Mappings, spans []*parserbase.QuerySpan, results []*v1pb.QueryResult, semanticTypeToMaskerMap map[string]masker.Masker) error {
	mask := documentMask(semanticTypeToMaskerMap)
	for i, result := range results {
		if i >= len(spans) {
			continue
		}
		for _, row := range result.Rows {
			values := make([]string, len(row.Values))
			for j, value := range row.Values {
				values[j] = value.GetStringValue()
			}
			var spanMappings esanalysis.Mappings
			if i < len(mappings) {
				spanMappings = mappings[i]
			}
			err := masking.MaskRow(spans[i].ElasticsearchAnalysis, spanMappings, result.ColumnNames, values, mask)
			var unsynced *esanalysis.UnsyncedIndexError
			switch {
			case errors.As(err, &unsynced):
				result.Error = fmt.Sprintf("the result holds documents of index %q, which is not synced, and data masking is configured; sync the database and run the query again", unsynced.Index)
			case errors.Is(err, esanalysis.ErrUnmaskable):
				result.Error = err.Error()
			case err != nil:
				return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to mask ES response"))
			default:
				for j, value := range values {
					if value != row.Values[j].GetStringValue() {
						row.Values[j] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value}}
					}
				}
				continue
			}
			result.Rows = nil
			result.RowsCount = 0
			break
		}
	}
	return nil
}

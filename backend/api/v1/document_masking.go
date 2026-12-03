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

// newDocumentMasking returns the masking of a document database's statements,
// nil for an engine whose results are masked by column.
func newDocumentMasking(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	driver db.Driver,
	spans []*parserbase.QuerySpan,
	container string,
) (document.Masking, error) {
	load := func(name string) (*document.Database, error) {
		return loadDocumentDatabase(ctx, stores, database.InstanceID, name)
	}
	switch engine {
	case storepb.Engine_COSMOSDB:
		documents, err := load(database.DatabaseName)
		if err != nil {
			return nil, err
		}
		return cosmosanalysis.NewMasking(spanAnalyses(spans, func(s *parserbase.QuerySpan) *cosmosanalysis.QueryAnalysis { return s.CosmosDBAnalysis }), documents.Schema(container)), nil
	case storepb.Engine_MONGODB:
		return mongoanalysis.NewMasking(database.DatabaseName, load).Statements(spanAnalyses(spans, func(s *parserbase.QuerySpan) *mongoanalysis.StatementAnalysis { return s.MongoDBAnalysis })), nil
	case storepb.Engine_ELASTICSEARCH:
		documents, err := load(database.DatabaseName)
		if err != nil {
			return nil, err
		}
		reader, ok := db.As[esanalysis.MappingReader](driver)
		if !ok {
			return nil, errors.New("the Elasticsearch driver reads no field mappings")
		}
		return esanalysis.NewMasking(documents).Requests(spanAnalyses(spans, func(s *parserbase.QuerySpan) *esanalysis.RequestAnalysis { return s.ElasticsearchAnalysis }), mappingReader{reader}), nil
	default:
		return nil, nil
	}
}

func spanAnalyses[T any](spans []*parserbase.QuerySpan, analysis func(*parserbase.QuerySpan) T) []T {
	analyses := make([]T, len(spans))
	for i, span := range spans {
		analyses[i] = analysis(span)
	}
	return analyses
}

// mappingReader reads the field mappings Elasticsearch masking asks for. A
// mapping it cannot read fails the request before it runs.
type mappingReader struct {
	esanalysis.MappingReader
}

func (r mappingReader) FieldMappings(ctx context.Context, tables []string) (esanalysis.Mappings, error) {
	mappings, err := r.MappingReader.FieldMappings(ctx, tables)
	if err != nil {
		quoted := make([]string, len(tables))
		for i, table := range tables {
			quoted[i] = fmt.Sprintf("%q", table)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err, "data masking is configured and cannot read the field mappings of %s", strings.Join(quoted, ", ")))
	}
	return mappings, nil
}

// preExecuteMaskingCheck returns the masking of a document database's
// statements, nil for another engine, once it covers them. A statement that
// tests a masked value returns its *document.Refusal, the statement's answer.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	driver db.Driver,
	spans []*parserbase.QuerySpan,
	container string,
) (document.Masking, error) {
	masking, err := newDocumentMasking(ctx, stores, engine, database, driver, spans, container)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if masking == nil {
		return nil, nil
	}
	return masking, checkDocumentMasking(ctx, masking)
}

// checkDocumentMasking returns a condition's refusal, the statement's answer,
// or else the request's error.
func checkDocumentMasking(ctx context.Context, masking document.Masking) error {
	err := masking.Check(ctx)
	var refusal *document.Refusal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal) && refusal.Condition:
		return refusal
	case refusal != nil:
		return connect.NewError(connect.CodeInvalidArgument, errors.New(refusal.Message))
	case connect.CodeOf(err) != connect.CodeUnknown:
		return err
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

// maskDocumentResults masks each result by the statement it answers. A result
// masking refuses holds the refusal in place of its rows.
func maskDocumentResults(masking document.Masking, results []*v1pb.QueryResult, semanticTypeToMasker map[string]masker.Masker) error {
	mask := documentMask(semanticTypeToMasker)
	for i, result := range results {
		rows := make([][]string, len(result.Rows))
		for j, row := range result.Rows {
			rows[j] = make([]string, len(row.Values))
			for k, value := range row.Values {
				rows[j][k] = value.GetStringValue()
			}
		}
		err := masking.MaskResult(i, result.ColumnNames, rows, mask)
		var refusal *document.Refusal
		if errors.As(err, &refusal) {
			result.Error, result.Rows, result.RowsCount = refusal.Message, nil, 0
			continue
		}
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		for j, row := range result.Rows {
			for k, value := range rows[j] {
				if value != row.Values[k].GetStringValue() {
					row.Values[k] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value}}
				}
			}
		}
	}
	return nil
}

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

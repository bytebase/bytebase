package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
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
type documentMasker interface {
	maskResults(
		ctx context.Context,
		stores *store.Store,
		database *store.DatabaseMessage,
		spans []*parserbase.QuerySpan,
		results []*v1pb.QueryResult,
		semanticTypeToMaskerMap map[string]masker.Masker,
		queryContext db.QueryContext,
	) error
}

// getDocumentMasker returns the appropriate documentMasker for the given engine,
// or nil if the engine does not use document-based masking.
func getDocumentMasker(engine storepb.Engine) documentMasker {
	switch engine {
	case storepb.Engine_COSMOSDB:
		return &cosmosDBMasker{}
	case storepb.Engine_MONGODB:
		return &mongoDBMasker{}
	case storepb.Engine_ELASTICSEARCH:
		return &elasticsearchMasker{}
	default:
		return nil
	}
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// preExecuteMaskingCheck runs engine-specific pre-execution checks that block
// queries masking cannot cover. A MongoDB or Elasticsearch condition on a
// masked field returns *errPredicateRefusal.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	switch engine {
	case storepb.Engine_MONGODB:
		return newMongoDBDatabases(ctx, stores, database).checkSpans(spans)
	case storepb.Engine_ELASTICSEARCH:
		return preExecuteMaskingCheckElasticsearch(ctx, stores, database, spans)
	default:
		return nil
	}
}

// mongoDBDatabases reads, per database of the instance, the views a sync
// stored and the masking schemas of its collections.
type mongoDBDatabases struct {
	current string
	load    func(database string) (*metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error)
	loaded  map[string]*mongoDBDatabase
}

type mongoDBDatabase struct {
	views   map[string]string
	schemas map[string]*storepb.ObjectSchema
}

func newMongoDBDatabases(ctx context.Context, stores *store.Store, database *store.DatabaseMessage) *mongoDBDatabases {
	return &mongoDBDatabases{
		current: database.DatabaseName,
		load: func(name string) (*metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error) {
			dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
				Workspace:    common.GetWorkspaceIDFromContext(ctx),
				InstanceID:   database.InstanceID,
				DatabaseName: name,
			})
			if err != nil {
				return nil, nil, errors.Wrapf(err, "failed to get database schema: %q", name)
			}
			if dbSchema == nil {
				return nil, nil, nil
			}
			return dbSchema.GetProto(), dbSchema.GetConfig(), nil
		},
		loaded: map[string]*mongoDBDatabase{},
	}
}

func (d *mongoDBDatabases) get(name string) (*mongoDBDatabase, error) {
	if db, ok := d.loaded[name]; ok {
		return db, nil
	}
	metadata, config, err := d.load(name)
	if err != nil {
		return nil, err
	}
	db := &mongoDBDatabase{views: map[string]string{}, schemas: map[string]*storepb.ObjectSchema{}}
	for _, schema := range metadata.GetSchemas() {
		for _, view := range schema.GetViews() {
			db.views[view.GetName()] = view.GetDefinition()
		}
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			if _, ok := db.schemas[table.GetName()]; !ok {
				db.schemas[table.GetName()] = table.GetObjectSchema()
			}
		}
	}
	d.loaded[name] = db
	return db, nil
}

// schema returns the masking schema of a collection of the database the
// statement runs in, nil when it has none.
func (d *mongoDBDatabases) schema(collection string) (*storepb.ObjectSchema, error) {
	db, err := d.get(d.current)
	if err != nil {
		return nil, err
	}
	return db.schemas[collection], nil
}

// checkSpans refuses, before execution, a statement whose result masking
// cannot cover.
func (d *mongoDBDatabases) checkSpans(spans []*parserbase.QuerySpan) error {
	for _, span := range spans {
		analysis := span.MongoDBAnalysis
		if analysis == nil {
			continue
		}
		if analysis.Collection != "" {
			objectSchema, err := d.schema(analysis.Collection)
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection))
			}
			if objectSchema != nil {
				if err := checkMongoDBRequestBlocked(analysis); err != nil {
					return connect.NewError(connect.CodeInvalidArgument, err)
				}
			}
		}
		if err := d.checkReads(analysis); err != nil {
			var refusal *errMongoDBUncoveredRead
			if errors.As(err, &refusal) {
				return connect.NewError(connect.CodeInvalidArgument, err)
			}
			return connect.NewError(connect.CodeInternal, err)
		}
		if analysis.Collection == "" || !analysis.Maskable() {
			continue
		}
		source, joined, err := mongoDBSchemas(analysis, d.schema)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		if refusal := mongoDBPredicateRefusal(analysis, source, joined); refusal != "" {
			return &errPredicateRefusal{message: refusal}
		}
	}
	return nil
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

// namespace names ns by its database, the one the statement runs in for "".
func (d *mongoDBDatabases) namespace(ns mongoanalysis.Namespace) mongoanalysis.Namespace {
	if ns.Database == "" {
		ns.Database = d.current
	}
	return ns
}

// errMongoDBUncoveredRead reports a read of a masked collection whose
// documents masking cannot place in the result.
type errMongoDBUncoveredRead struct {
	read mongoanalysis.Namespace
}

func (e *errMongoDBUncoveredRead) Error() string {
	return fmt.Sprintf("the query reads collection %q of database %q, which has data masking, through a view, another database, $unionWith, $facet, a $lookup pipeline or a $lookup whose \"as\" is a dotted path; MongoDB dynamic masking supports reading it directly or joining it by localField and foreignField", e.read.Collection, e.read.Database)
}

// checkReads refuses a read whose result may carry documents of a masked
// collection that masking does not cover, which is any read of it but those
// MaskedReads names.
func (d *mongoDBDatabases) checkReads(analysis *mongoanalysis.StatementAnalysis) error {
	covered := map[mongoanalysis.Namespace]int{}
	for _, read := range analysis.MaskedReads() {
		covered[d.namespace(read)]++
	}
	for _, read := range analysis.Reads {
		read := d.namespace(read)
		var loadErr error
		expanded, err := mongoanalysis.ExpandViews([]mongoanalysis.Namespace{read}, func(ns mongoanalysis.Namespace) (string, bool) {
			db, err := d.get(ns.Database)
			if err != nil {
				loadErr = err
				return "", false
			}
			definition, ok := db.views[ns.Collection]
			return definition, ok
		})
		if loadErr != nil {
			return loadErr
		}
		if err != nil {
			return &errMongoDBUncoveredRead{read: read}
		}
		for i, ns := range expanded {
			db, err := d.get(ns.Database)
			if err != nil {
				return err
			}
			if !objectSchemaHasSemanticTypes(db.schemas[ns.Collection]) {
				continue
			}
			// The read itself is covered once per place masking puts it; what
			// a view reads is never covered, since a view has no schema.
			if i == 0 && covered[ns] > 0 {
				covered[ns]--
				continue
			}
			return &errMongoDBUncoveredRead{read: ns}
		}
	}
	return nil
}

func preExecuteMaskingCheckElasticsearch(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	tables, err := loadElasticsearchTables(ctx, stores, database)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	if err := tables.checkRequests(spans); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return nil
}

// mongoDBPredicateRefusal checks each field a read's conditions test against
// the schema of the document it tests, which holds the joins before it. A
// condition on a field holding a masked field compares the masked value too,
// and one analysis cannot follow may test any field.
func mongoDBPredicateRefusal(analysis *mongoanalysis.StatementAnalysis, source *storepb.ObjectSchema, joined []joinedSchema) string {
	if analysis.OpaquePredicate != "" && objectSchemaHasSemanticTypes(injectJoinedSchemas(source, joined)) {
		return fmt.Sprintf("using %q in query predicate is not allowed on a collection with fields tagged by a semantic type", analysis.OpaquePredicate)
	}
	for _, predicate := range analysis.Predicates {
		schema := injectJoinedSchemas(source, joined[:min(predicate.Joins, len(joined))])
		semanticType, node := mongoDBSchemaAt(predicate.Path, schema)
		if semanticType != "" {
			return fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", predicate.Path, semanticType)
		}
		if inner, semanticType := firstSemanticField(node, predicate.Path); inner != "" {
			return fmt.Sprintf("using field %q, which holds field %q tagged by semantic type %q, in query predicate is not allowed", predicate.Path, inner, semanticType)
		}
	}
	return ""
}

// mongoDBSchemaAt walks a dotted MongoDB path through the schema, stepping
// into arrays as MongoDB does, a number step indexing one. It returns the
// first semantic type on the way, or else the schema of the field the path
// names; both are empty when the schema does not hold the path.
func mongoDBSchemaAt(path string, schema *storepb.ObjectSchema) (string, *storepb.ObjectSchema) {
	current := schema
	for part := range strings.SplitSeq(path, ".") {
		inArray := false
		for current.GetSemanticType() == "" && current.GetArrayKind() != nil {
			current = current.GetArrayKind().GetKind()
			inArray = true
		}
		if current.GetSemanticType() != "" {
			return current.GetSemanticType(), nil
		}
		child, ok := current.GetStructKind().GetProperties()[part]
		if !ok {
			if _, err := strconv.Atoi(part); err == nil && inArray {
				continue
			}
			return "", nil
		}
		current = child
	}
	for current.GetSemanticType() == "" && current.GetArrayKind() != nil {
		current = current.GetArrayKind().GetKind()
	}
	return current.GetSemanticType(), current
}

// firstSemanticField returns the path and semantic type of the first field
// below schema, at path, that has a semantic type, in name order.
func firstSemanticField(schema *storepb.ObjectSchema, path string) (string, string) {
	for schema.GetSemanticType() == "" && schema.GetArrayKind() != nil {
		schema = schema.GetArrayKind().GetKind()
	}
	properties := schema.GetStructKind().GetProperties()
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		child := properties[name]
		if child.GetSemanticType() != "" {
			return path + "." + name, child.GetSemanticType()
		}
		if inner, semanticType := firstSemanticField(child, path+"."+name); inner != "" {
			return inner, semanticType
		}
	}
	return "", ""
}

// predicateRefusal returns the refusal for predicates that use a field the
// schema tags with a semantic type, or "" if none does.
func predicateRefusal(fields []string, objectSchema *storepb.ObjectSchema) string {
	if objectSchema == nil {
		return ""
	}
	for _, pathStr := range fields {
		semanticType := lookupSemanticTypeByDotPath(pathStr, objectSchema)
		if semanticType != "" {
			return fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", pathStr, semanticType)
		}
	}
	return ""
}

func getFirstSemanticTypeInPath(path cosmosanalysis.FieldPath, objectSchema *storepb.ObjectSchema) string {
	steps := cosmosDBDocumentPath(path)
	if len(steps) == 0 || objectSchema == nil {
		return ""
	}
	if objectSchema.SemanticType != "" {
		return objectSchema.SemanticType
	}
	os := objectSchema
	for _, step := range steps {
		if step.name == "" || os.Type != storepb.ObjectSchema_OBJECT {
			return ""
		}
		child, ok := os.GetStructKind().GetProperties()[step.name]
		if !ok {
			return ""
		}
		os = child
		if step.indexed {
			if os.Type != storepb.ObjectSchema_ARRAY {
				return ""
			}
			os = os.GetArrayKind().GetKind()
			if os == nil {
				return ""
			}
		}
		if os.SemanticType != "" {
			return os.SemanticType
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Shared JSON masking utilities
// ---------------------------------------------------------------------------

// maskDocumentString unmarshals a JSON string, masks it recursively using
// the ObjectSchema and semantic type maskers, and marshals it back.
func maskDocumentString(document string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	if document == "" || objectSchema == nil {
		return document, nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(document), &parsed); err != nil {
		return "", errors.Wrap(err, "failed to unmarshal document")
	}

	masked, err := walkAndMaskJSONRecursive(parsed, objectSchema, semanticTypeToMasker)
	if err != nil {
		return "", errors.Wrap(err, "failed to mask document")
	}

	out, err := json.Marshal(masked)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal masked document")
	}
	return string(out), nil
}

func walkAndMaskJSON(data map[string]any, fieldPaths map[string][]cosmosanalysis.FieldPath, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (map[string]any, error) {
	result := make(map[string]any)
	for key, value := range data {
		masked, err := maskJSONField(key, value, fieldPaths, objectSchema, semanticTypeToMasker)
		if err != nil {
			return nil, err
		}
		result[key] = masked
	}
	return result, nil
}

// maskJSONField masks a single field value based on its source field paths or direct schema lookup.
func maskJSONField(key string, value any, fieldPaths map[string][]cosmosanalysis.FieldPath, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if paths, ok := fieldPaths[key]; ok && len(paths) > 0 {
		return maskFieldBySourcePaths(value, paths, objectSchema, semanticTypeToMasker)
	}
	return maskFieldByDirectLookup(key, value, objectSchema, semanticTypeToMasker)
}

// maskFieldBySourcePaths checks all source paths for sensitivity, then falls back to recursive walk.
func maskFieldBySourcePaths(value any, paths []cosmosanalysis.FieldPath, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if m := findMaskerForPaths(paths, objectSchema, semanticTypeToMasker); m != nil {
		return applyMaskerToJSONMember(value, m)
	}
	o, _ := getObjectSchemaByPath(objectSchema, cosmosDBFieldNames(paths[0]))
	return walkAndMaskJSONRecursive(value, o, semanticTypeToMasker)
}

// maskFieldByDirectLookup looks up the key directly in the schema (used when no field paths are recorded).
func maskFieldByDirectLookup(key string, value any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	o, semanticType := getObjectSchemaByPath(objectSchema, []string{key})
	if semanticType != "" {
		if m, ok := semanticTypeToMasker[semanticType]; ok {
			return applyMaskerToJSONMember(value, m)
		}
	}
	return walkAndMaskJSONRecursive(value, o, semanticTypeToMasker)
}

// findMaskerForPaths returns the masker of the first source field path that
// resolves to a semantic type with one, or nil.
func findMaskerForPaths(paths []cosmosanalysis.FieldPath, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) masker.Masker {
	for _, path := range paths {
		_, semanticType := getObjectSchemaByPath(objectSchema, cosmosDBFieldNames(path))
		if m, ok := semanticTypeToMasker[semanticType]; semanticType != "" && ok {
			return m
		}
	}
	return nil
}

func getObjectSchemaByPath(objectSchema *storepb.ObjectSchema, path []string) (*storepb.ObjectSchema, string) {
	outer := objectSchema
	outerSemanticType := outer.SemanticType
	if outerSemanticType != "" {
		return outer, outer.SemanticType
	}
	for _, identifier := range path {
		switch outer.Type {
		case storepb.ObjectSchema_OBJECT:
			v := outer.GetStructKind().GetProperties()
			if v == nil {
				return nil, outerSemanticType
			}
			inner, ok := v[identifier]
			if !ok {
				return nil, outerSemanticType
			}
			outer = inner
			outerSemanticType = outer.SemanticType
		case storepb.ObjectSchema_ARRAY:
			v := outer.GetArrayKind().GetKind()
			if v == nil {
				return nil, outerSemanticType
			}
			if v.Type != storepb.ObjectSchema_OBJECT {
				return nil, outerSemanticType
			}
			p := v.GetStructKind().GetProperties()
			if p == nil {
				return nil, outerSemanticType
			}
			inner, ok := p[identifier]
			if !ok {
				return nil, outerSemanticType
			}
			outer = inner
			outerSemanticType = outer.SemanticType
		default:
			// Other schema types
			return nil, outerSemanticType
		}
	}

	return outer, outerSemanticType
}

func walkAndMaskJSONRecursive(data any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if objectSchema == nil {
		return data, nil
	}
	// Schema is ARRAY but data is a single element (e.g. field unwound by $unwind).
	// When there is no array-level semantic type, descend into the item schema so
	// that item-level masking still applies to the unwound scalar or object.
	if objectSchema.Type == storepb.ObjectSchema_ARRAY && objectSchema.SemanticType == "" {
		if _, isArray := data.([]any); !isArray {
			if itemSchema := objectSchema.GetArrayKind().GetKind(); itemSchema != nil {
				return walkAndMaskJSONRecursive(data, itemSchema, semanticTypeToMasker)
			}
			return data, nil
		}
	}
	switch data := data.(type) {
	case map[string]any:
		if objectSchema.SemanticType != "" {
			// If the semantic type is found, replace the entire value directly.
			if m, ok := semanticTypeToMasker[objectSchema.SemanticType]; ok {
				return applyMaskerToJSONMember(data, m)
			}
		} else {
			// Otherwise, recursively walk the object.
			structKind := objectSchema.GetStructKind()
			// Quick return if there is no struct kind in object schema.
			if structKind == nil {
				return data, nil
			}
			for key, value := range data {
				if childObjectSchema, ok := structKind.Properties[key]; ok {
					// Recursively walk the property if child object schema found.
					var err error
					data[key], err = walkAndMaskJSONRecursive(value, childObjectSchema, semanticTypeToMasker)
					if err != nil {
						return nil, err
					}
				}
			}
		}
		return data, nil
	case []any:
		if objectSchema.SemanticType != "" {
			// If the semantic type is found, replace the entire value directly.
			if m, ok := semanticTypeToMasker[objectSchema.SemanticType]; ok {
				return applyMaskerToJSONMember(data, m)
			}
		} else {
			// A schema that is not an array's describes each item: an
			// Elasticsearch field of any type, and a MongoDB or Cosmos DB field,
			// may hold a list of its values.
			childObjectSchema := objectSchema
			if arrayKind := objectSchema.GetArrayKind(); arrayKind != nil {
				childObjectSchema = arrayKind.GetKind()
			}
			if childObjectSchema == nil {
				return data, nil
			}
			// Otherwise, recursively walk the array.
			for i, value := range data {
				maskedValue, err := walkAndMaskJSONRecursive(value, childObjectSchema, semanticTypeToMasker)
				if err != nil {
					return nil, err
				}
				data[i] = maskedValue
			}
		}
	default:
		// For JSON atomic member, apply the masker if semantic type is found.
		if objectSchema.SemanticType != "" {
			if m, ok := semanticTypeToMasker[objectSchema.SemanticType]; ok {
				maskedData, err := applyMaskerToData(data, m)
				if err != nil {
					return nil, err
				}
				return maskedData, nil
			}
		}
	}
	return data, nil
}

func applyMaskerToJSONMember(data any, m masker.Masker) (any, error) {
	if rowValue, ok := getRowValueFromJSONAtomicMember(data); ok {
		return getJSONMemberFromRowValue(m.Mask(&masker.MaskData{Data: rowValue})), nil
	}

	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal JSON member")
	}
	return getJSONMemberFromRowValue(m.Mask(&masker.MaskData{
		Data: &v1pb.RowValue{
			Kind: &v1pb.RowValue_StringValue{
				StringValue: string(jsonBytes),
			},
		},
	})), nil
}

func applyMaskerToData(data any, m masker.Masker) (any, error) {
	switch data := data.(type) {
	case map[string]any:
		// Recursively apply the masker to the object.
		for key, value := range data {
			maskedValue, err := applyMaskerToData(value, m)
			if err != nil {
				return nil, err
			}
			data[key] = maskedValue
		}
	case []any:
		// Recursively apply the masker to the array.
		for i, value := range data {
			maskedValue, err := applyMaskerToData(value, m)
			if err != nil {
				return nil, err
			}
			data[i] = maskedValue
		}
	default:
		// Apply the masker to the atomic value.
		if wrappedValue, ok := getRowValueFromJSONAtomicMember(data); ok {
			maskedValue := m.Mask(&masker.MaskData{Data: wrappedValue})
			return getJSONMemberFromRowValue(maskedValue), nil
		}
	}

	return data, nil
}

func getJSONMemberFromRowValue(rowValue *v1pb.RowValue) any {
	switch rowValue := rowValue.Kind.(type) {
	case *v1pb.RowValue_NullValue:
		return nil
	case *v1pb.RowValue_BoolValue:
		return rowValue.BoolValue
	case *v1pb.RowValue_BytesValue:
		return string(rowValue.BytesValue)
	case *v1pb.RowValue_DoubleValue:
		return rowValue.DoubleValue
	case *v1pb.RowValue_FloatValue:
		return rowValue.FloatValue
	case *v1pb.RowValue_Int32Value:
		return rowValue.Int32Value
	case *v1pb.RowValue_StringValue:
		return rowValue.StringValue
	case *v1pb.RowValue_Uint32Value:
		return rowValue.Uint32Value
	case *v1pb.RowValue_Uint64Value:
		return rowValue.Uint64Value
	}
	return nil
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
		// without UseNumber is.
		f, err := data.Float64()
		if err != nil {
			return nil, false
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

// cosmosDBMasker implements documentMasker for CosmosDB.
type cosmosDBMasker struct{}

func (*cosmosDBMasker) maskResults(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	queryContext db.QueryContext,
) error {
	if len(spans) != 1 {
		return connect.NewError(connect.CodeInternal, errors.New("expected one span for CosmosDB"))
	}
	objectSchema, err := getTableObjectSchema(ctx, stores, database.InstanceID, database.DatabaseName, queryContext.Container)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.New(err.Error()))
	}
	return maskCosmosDBResults(spans[0].CosmosDBAnalysis, results, objectSchema, semanticTypeToMaskerMap)
}

func maskCosmosDBResults(analysis *cosmosanalysis.QueryAnalysis, results []*v1pb.QueryResult, objectSchema *storepb.ObjectSchema, semanticTypeToMaskerMap map[string]masker.Masker) error {
	if refusal := cosmosDBPredicateRefusal(analysis, objectSchema); refusal != "" {
		for _, result := range results {
			result.Error = refusal
			result.Rows = nil
			result.RowsCount = 0
		}
		return nil
	}
	if objectSchema == nil {
		return nil
	}
	sourcePaths := cosmosDBSourcePaths(analysis)
	for _, result := range results {
		for _, row := range result.Rows {
			if len(row.Values) != 1 {
				continue
			}
			value := row.Values[0].GetStringValue()
			if value == "" {
				continue
			}
			doc := make(map[string]any)
			if err := json.Unmarshal([]byte(value), &doc); err != nil {
				// VALUE query: result is a scalar, not a JSON object.
				masked, maskErr := maskCosmosDBScalarValue(sourcePaths, value, objectSchema, semanticTypeToMaskerMap)
				if maskErr != nil {
					return connect.NewError(connect.CodeInternal, errors.Errorf("failed to mask scalar value: %v", maskErr))
				}
				row.Values[0] = &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{StringValue: masked},
				}
				continue
			}
			maskedDoc, err := walkAndMaskJSON(doc, sourcePaths, objectSchema, semanticTypeToMaskerMap)
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Errorf("failed to mask document: %v", err))
			}
			maskedValue, err := json.Marshal(maskedDoc)
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Errorf("failed to marshal masked document: %v", err))
			}
			row.Values[0] = &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: string(maskedValue),
				},
			}
		}
	}
	return nil
}

// cosmosDBPredicateRefusal returns the refusal for a query whose WHERE clause
// uses a path the schema tags with a semantic type, or "" if none does.
func cosmosDBPredicateRefusal(analysis *cosmosanalysis.QueryAnalysis, objectSchema *storepb.ObjectSchema) string {
	if analysis == nil {
		return ""
	}
	for _, path := range analysis.Predicates {
		if semanticType := getFirstSemanticTypeInPath(path, objectSchema); semanticType != "" {
			return fmt.Sprintf("using path %q tagged by semantic type %q in WHERE clause is not allowed", path.String(), semanticType)
		}
	}
	return ""
}

// cosmosDBStep is a property a Cosmos DB field path selects, marked when an
// array index follows it.
type cosmosDBStep struct {
	name    string
	indexed bool
}

// cosmosDBDocumentPath returns the properties a field path selects below the
// alias it starts at. Consecutive array indexes mark their property once.
func cosmosDBDocumentPath(path cosmosanalysis.FieldPath) []cosmosDBStep {
	var steps []cosmosDBStep
	for i, selector := range path {
		if selector.IsArray() && i > 0 {
			steps[len(steps)-1].indexed = true
			continue
		}
		steps = append(steps, cosmosDBStep{name: selector.Name, indexed: selector.IsArray()})
	}
	if len(steps) == 0 {
		return nil
	}
	return steps[1:]
}

// cosmosDBFieldNames returns the property names a field path selects below the
// alias it starts at.
func cosmosDBFieldNames(path cosmosanalysis.FieldPath) []string {
	var names []string
	for _, step := range cosmosDBDocumentPath(path) {
		names = append(names, step.name)
	}
	return names
}

// cosmosDBSourcePaths returns the source field paths of each property a query
// returns, by its name.
func cosmosDBSourcePaths(analysis *cosmosanalysis.QueryAnalysis) map[string][]cosmosanalysis.FieldPath {
	paths := map[string][]cosmosanalysis.FieldPath{}
	if analysis == nil {
		return paths
	}
	for _, projection := range analysis.Projections {
		for _, path := range projection.SourcePaths {
			if len(path) > 0 {
				paths[projection.Name] = append(paths[projection.Name], path)
			}
		}
	}
	return paths
}

// maskCosmosDBScalarValue handles VALUE query results where the JSON is a scalar
// (string, number, bool) rather than an object. It checks if any projected source
// field path resolves to a sensitive semantic type and masks the raw JSON accordingly.
func maskCosmosDBScalarValue(fieldPaths map[string][]cosmosanalysis.FieldPath, rawJSON string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	var m masker.Masker
	for _, paths := range fieldPaths {
		if m = findMaskerForPaths(paths, objectSchema, semanticTypeToMasker); m != nil {
			break
		}
	}
	if m == nil {
		return rawJSON, nil
	}
	return applyMaskerToScalarJSON(rawJSON, m)
}

// applyMaskerToScalarJSON parses a raw JSON scalar, masks it, and re-serializes.
func applyMaskerToScalarJSON(rawJSON string, m masker.Masker) (string, error) {
	var parsed any
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return rawJSON, nil //nolint:nilerr // Unparseable JSON: pass through as-is.
	}
	masked, err := applyMaskerToJSONMember(parsed, m)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(masked)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ---------------------------------------------------------------------------
// MongoDB
// ---------------------------------------------------------------------------

// mongoDBMasker implements documentMasker for MongoDB.
type mongoDBMasker struct{}

func (*mongoDBMasker) maskResults(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	_ db.QueryContext,
) error {
	databases := newMongoDBDatabases(ctx, stores, database)
	for i, result := range results {
		if i >= len(spans) {
			continue
		}
		if err := maskMongoDBResult(spans[i].MongoDBAnalysis, result, databases.schema, semanticTypeToMaskerMap); err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
	}
	return nil
}

// mongoDBSchemas returns the masking schemas of a maskable read's collection
// and of each collection it joins, in the order of its Joins.
func mongoDBSchemas(analysis *mongoanalysis.StatementAnalysis, schemaOf func(collection string) (*storepb.ObjectSchema, error)) (*storepb.ObjectSchema, []joinedSchema, error) {
	source, err := schemaOf(analysis.Collection)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection)
	}
	var joined []joinedSchema
	for _, join := range analysis.Joins {
		js, err := schemaOf(join.Collection)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "failed to get object schema for joined collection %q", join.Collection)
		}
		joined = append(joined, joinedSchema{asField: join.AsField, schema: js})
	}
	return source, joined, nil
}

// maskMongoDBResult masks the documents of a maskable read's result by its
// result schema.
func maskMongoDBResult(analysis *mongoanalysis.StatementAnalysis, result *v1pb.QueryResult, schemaOf func(collection string) (*storepb.ObjectSchema, error), semanticTypeToMaskerMap map[string]masker.Masker) error {
	if analysis == nil || analysis.Collection == "" || !analysis.Maskable() {
		return nil
	}
	source, joined, err := mongoDBSchemas(analysis, schemaOf)
	if err != nil {
		return err
	}
	objectSchema := injectJoinedSchemas(source, joined)
	if objectSchema == nil {
		return nil
	}
	for _, row := range result.Rows {
		if len(row.Values) == 0 {
			continue
		}
		value := row.Values[0].GetStringValue()
		if value == "" {
			continue
		}
		maskedValue, err := maskDocumentString(value, objectSchema, semanticTypeToMaskerMap)
		if err != nil {
			return errors.Wrapf(err, "failed to mask MongoDB response")
		}
		row.Values[0] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: maskedValue}}
	}
	return nil
}

// checkMongoDBRequestBlocked refuses a read masking cannot cover.
func checkMongoDBRequestBlocked(analysis *mongoanalysis.StatementAnalysis) error {
	if analysis.Maskable() {
		return nil
	}
	switch {
	case analysis.Operation == mongoanalysis.OpAggregate && analysis.UnsupportedStage != "":
		return errors.Errorf("MongoDB aggregate() with stage %q on collection %q is not supported for dynamic masking. Supported operations are find(), findOne(), and aggregate() with shape-preserving stages only", analysis.UnsupportedStage, analysis.Collection)
	case analysis.Operation == mongoanalysis.OpFind || analysis.Operation == mongoanalysis.OpFindOne:
		return errors.Errorf("MongoDB %s() with a projection that computes a field on collection %q is not supported for dynamic masking. A projection may only include or exclude fields", analysis.MethodName, analysis.Collection)
	default:
		operation := analysis.MethodName
		if operation == "" {
			operation = "unknown"
		}
		return errors.Errorf("MongoDB operation %q on collection %q is not supported for dynamic masking in this release. Supported operations are find() and findOne()", operation+"()", analysis.Collection)
	}
}

// injectJoinedSchemas adds array-of-objects schemas for each $lookup/$graphLookup join
// into the source objectSchema so masking covers the joined field.
// The as field holds an array of joined documents, so the injected schema is ARRAY{item: joinedSchema}.
// A source collection with no schema starts from an empty one, so its joins are
// still masked; one whose whole document has a semantic type is masked whole.
// A joined collection with no schema is skipped.
func injectJoinedSchemas(objectSchema *storepb.ObjectSchema, joins []joinedSchema) *storepb.ObjectSchema {
	hasSchema := func(j joinedSchema) bool { return j.schema != nil }
	if !slices.ContainsFunc(joins, hasSchema) || objectSchema.GetSemanticType() != "" {
		return objectSchema
	}

	// Clone properties map so we don't mutate the cached schema.
	properties := objectSchema.GetStructKind().GetProperties()
	props := make(map[string]*storepb.ObjectSchema, len(properties)+len(joins))
	maps.Copy(props, properties)
	for _, j := range joins {
		if j.schema == nil {
			continue
		}
		props[j.asField] = &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_ARRAY,
			Kind: &storepb.ObjectSchema_ArrayKind_{
				ArrayKind: &storepb.ObjectSchema_ArrayKind{
					Kind: j.schema,
				},
			},
		}
	}
	return &storepb.ObjectSchema{
		Type: storepb.ObjectSchema_OBJECT,
		Kind: &storepb.ObjectSchema_StructKind_{
			StructKind: &storepb.ObjectSchema_StructKind{
				Properties: props,
			},
		},
	}
}

// joinedSchema pairs an as-field name with its resolved ObjectSchema.
type joinedSchema struct {
	asField string
	schema  *storepb.ObjectSchema
}

// ---------------------------------------------------------------------------
// Elasticsearch
// ---------------------------------------------------------------------------

// elasticsearchMasker implements documentMasker for Elasticsearch.
type elasticsearchMasker struct{}

// elasticsearchTables is what a sync stored about an Elasticsearch database:
// the indices, data streams and aliases a request's targets resolve against,
// and the masking schema of each table that has one.
type elasticsearchTables struct {
	metadata *metadatapb.DatabaseSchemaMetadata
	known    map[string]bool
	masked   map[string]*storepb.ObjectSchema
}

func loadElasticsearchTables(ctx context.Context, stores *store.Store, database *store.DatabaseMessage) (*elasticsearchTables, error) {
	dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema: %q", database.DatabaseName)
	}
	if dbSchema == nil {
		return newElasticsearchTables(nil, nil), nil
	}
	return newElasticsearchTables(dbSchema.GetProto(), dbSchema.GetConfig()), nil
}

func newElasticsearchTables(metadata *metadatapb.DatabaseSchemaMetadata, config *storepb.DatabaseConfig) *elasticsearchTables {
	t := &elasticsearchTables{
		metadata: metadata,
		known:    map[string]bool{},
		masked:   map[string]*storepb.ObjectSchema{},
	}
	for _, schema := range metadata.GetSchemas() {
		for _, table := range schema.GetTables() {
			t.known[table.GetName()] = true
		}
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			if objectSchemaHasSemanticTypes(table.GetObjectSchema()) {
				t.masked[table.GetName()] = table.GetObjectSchema()
			}
		}
	}
	return t
}

// schemaOf returns the masking schema of the table an index name reads, nil
// when that table has none, and false when the name reads no synced table.
func (t *elasticsearchTables) schemaOf(index string) (*storepb.ObjectSchema, bool) {
	table, ok := esanalysis.IndexTable(index, func(name string) bool { return t.known[name] })
	if !ok {
		return nil, false
	}
	return t.masked[table], true
}

// maskedSchemas returns the masking schemas of the tables given.
func (t *elasticsearchTables) maskedSchemas(tables []string) []*storepb.ObjectSchema {
	var schemas []*storepb.ObjectSchema
	for _, table := range tables {
		if schema := t.masked[table]; schema != nil {
			schemas = append(schemas, schema)
		}
	}
	return schemas
}

// checkRequests refuses, before execution, a request masking cannot cover: one
// whose targets name something the sync did not store while any table has
// masking, since nothing tells what it reads, and a blocked API or feature, a
// _source read of more than one table, a query on a masked field or a script
// sort, on a masked table. A refused query or script that ran could still
// answer through an error or the time it took.
func (t *elasticsearchTables) checkRequests(spans []*parserbase.QuerySpan) error {
	if len(t.masked) == 0 {
		return nil
	}
	for _, span := range spans {
		analysis := span.ElasticsearchAnalysis
		if analysis == nil || analysis.API == esanalysis.APIUnsupported {
			continue
		}
		tables, unresolved := esanalysis.ResolveTables(analysis.Targets, analysis.ExpandsHidden, t.metadata)
		if len(unresolved) > 0 {
			return errors.Errorf("cannot tell which indices %s read when data masking is configured; name synced indices, aliases or data streams, or sync the database", quoteNames(unresolved))
		}
		schemas := t.maskedSchemas(tables)
		if len(schemas) == 0 {
			continue
		}
		if err := checkElasticsearchRequestBlocked(analysis); err != nil {
			return err
		}
		if analysis.API == esanalysis.APIMaskGetSource && len(tables) > 1 {
			return errors.Errorf("a _source read of %s is not supported when data masking is configured; name one index", quoteNames(tables))
		}
		for _, schema := range schemas {
			if refusal := predicateRefusal(analysis.PredicateFields, schema); refusal != "" {
				return &errPredicateRefusal{message: refusal}
			}
		}
		if slices.ContainsFunc(analysis.SortFields, func(keys []string) bool { return slices.Contains(keys, "_script") }) {
			return &errPredicateRefusal{message: fmt.Sprintf("the values of a script sort %v; sort by fields", esanalysis.ErrUnmaskable)}
		}
	}
	return nil
}

func quoteNames(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = fmt.Sprintf("%q", name)
	}
	return strings.Join(quoted, ", ")
}

// errElasticsearchUnresolvedIndex reports a hit or document from an index the
// sync did not store; its result is refused rather than returned unmasked.
type errElasticsearchUnresolvedIndex struct {
	index string
}

func (e *errElasticsearchUnresolvedIndex) Error() string {
	return fmt.Sprintf("the result holds documents of index %q, which is not synced, and data masking is configured; sync the database and run the query again", e.index)
}

func (*elasticsearchMasker) maskResults(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	semanticTypeToMaskerMap map[string]masker.Masker,
	_ db.QueryContext,
) error {
	tables, err := loadElasticsearchTables(ctx, stores, database)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return tables.maskResults(spans, results, semanticTypeToMaskerMap)
}

func (t *elasticsearchTables) maskResults(spans []*parserbase.QuerySpan, results []*v1pb.QueryResult, semanticTypeToMaskerMap map[string]masker.Masker) error {
	if len(t.masked) == 0 {
		return nil
	}
	for i, result := range results {
		if i >= len(spans) {
			continue
		}
		analysis := spans[i].ElasticsearchAnalysis
		if analysis == nil || analysis.API == esanalysis.APIUnsupported || analysis.API == esanalysis.APIBlocked {
			continue
		}
		tables, _ := esanalysis.ResolveTables(analysis.Targets, analysis.ExpandsHidden, t.metadata)
		err := maskElasticsearchResult(result, analysis, tables, t, semanticTypeToMaskerMap)
		var unresolved *errElasticsearchUnresolvedIndex
		if errors.As(err, &unresolved) || errors.Is(err, esanalysis.ErrUnmaskable) {
			result.Error = err.Error()
			result.Rows = nil
			result.RowsCount = 0
		} else if err != nil {
			return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to mask ES response"))
		}
	}
	return nil
}

// maskElasticsearchResult masks one request's result. A hit or document is
// masked by the schema of the index it names in _index; a _source read names
// none, so it takes the one table its target resolves to.
func maskElasticsearchResult(result *v1pb.QueryResult, analysis *esanalysis.RequestAnalysis, tables []string, t *elasticsearchTables, semanticTypeToMaskerMap map[string]masker.Masker) error {
	if analysis.API == esanalysis.APIMaskGetSource {
		return maskElasticsearchGetSource(result, tables, t, semanticTypeToMaskerMap)
	}
	maskers := func(index string) (esanalysis.DocumentMasker, error) {
		schema, ok := t.schemaOf(index)
		if !ok {
			return nil, &errElasticsearchUnresolvedIndex{index: index}
		}
		if schema == nil {
			return nil, nil
		}
		return &elasticsearchDocument{schema: schema, maskers: semanticTypeToMaskerMap}, nil
	}
	for _, row := range result.Rows {
		values := make([]string, len(row.Values))
		for i, value := range row.Values {
			values[i] = value.GetStringValue()
		}
		if err := esanalysis.MaskResponse(analysis.API, result.ColumnNames, values, analysis.SortFields, maskers); err != nil {
			return err
		}
		for i, value := range values {
			if value != row.Values[i].GetStringValue() {
				row.Values[i] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value}}
			}
		}
	}
	return nil
}

// elasticsearchDocument masks the documents of one index by its schema.
type elasticsearchDocument struct {
	schema  *storepb.ObjectSchema
	maskers map[string]masker.Masker
}

func (d *elasticsearchDocument) Source(source any) (any, error) {
	return walkAndMaskJSONRecursive(source, d.schema, d.maskers)
}

func (d *elasticsearchDocument) Field(path string, value any) (any, error) {
	semanticType := lookupSemanticTypeByDotPath(path, d.schema)
	if semanticType == "" {
		return value, nil
	}
	m, ok := d.maskers[semanticType]
	if !ok {
		return value, nil
	}
	return applyMaskerToData(value, m)
}

// maskElasticsearchGetSource masks a _source read, whose columns are the
// document's top-level fields.
func maskElasticsearchGetSource(result *v1pb.QueryResult, tables []string, t *elasticsearchTables, semanticTypeToMaskerMap map[string]masker.Masker) error {
	for _, row := range result.Rows {
		for colIdx, colName := range result.ColumnNames {
			if colIdx >= len(row.Values) {
				break
			}
			value := row.Values[colIdx].GetStringValue()
			if value == "" {
				continue
			}
			schemas := t.maskedSchemas(tables)
			if len(schemas) == 0 {
				continue
			}
			if len(tables) != 1 {
				return errors.Errorf("a _source read of %s cannot be masked", quoteNames(tables))
			}
			maskedValue, err := maskElasticsearchGetSourceColumn(colName, value, schemas[0], semanticTypeToMaskerMap)
			if err != nil {
				return err
			}
			row.Values[colIdx] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: maskedValue}}
		}
	}
	return nil
}

// lookupSemanticTypeByDotPath splits a dot-delimited field path and walks the ObjectSchema,
// through the items of arrays, to find the semantic type at the leaf.
func lookupSemanticTypeByDotPath(dotPath string, objectSchema *storepb.ObjectSchema) string {
	parts := strings.Split(dotPath, ".")
	current := objectSchema
	for _, part := range parts {
		// A dotted path reaches into the documents of an array, as a
		// $lookup's joined field holds them.
		for current != nil && current.SemanticType == "" && current.GetArrayKind() != nil {
			current = current.GetArrayKind().GetKind()
		}
		if current == nil {
			return ""
		}
		if current.SemanticType != "" {
			return current.SemanticType
		}
		structKind := current.GetStructKind()
		if structKind == nil {
			return ""
		}
		props := structKind.GetProperties()
		if props == nil {
			return ""
		}
		child, ok := props[part]
		if !ok {
			return ""
		}
		current = child
	}
	// A condition on an array field matches its items too.
	for current != nil && current.SemanticType == "" && current.GetArrayKind() != nil {
		current = current.GetArrayKind().GetKind()
	}
	if current != nil {
		return current.SemanticType
	}
	return ""
}

// maskElasticsearchGetSourceColumn masks a single field value from a GET _source response.
// In _source responses, each top-level document field becomes a separate column.
// fieldName is the column name (= field name), valueJSON is the marshaled value.
func maskElasticsearchGetSourceColumn(fieldName, valueJSON string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	var childSchema *storepb.ObjectSchema
	if structKind := objectSchema.GetStructKind(); structKind != nil {
		if props := structKind.GetProperties(); props != nil {
			childSchema = props[fieldName]
		}
	}
	if childSchema == nil {
		return valueJSON, nil
	}

	var value any
	if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
		return "", errors.Wrapf(err, "failed to unmarshal field %q", fieldName)
	}

	masked, err := walkAndMaskJSONRecursive(value, childSchema, semanticTypeToMasker)
	if err != nil {
		return "", err
	}

	out, err := json.Marshal(masked)
	if err != nil {
		return "", errors.Wrapf(err, "failed to marshal masked field %q", fieldName)
	}
	return string(out), nil
}

// checkElasticsearchRequestBlocked returns an error if the request must be blocked
// because masking policies exist on the target index.
func checkElasticsearchRequestBlocked(analysis *esanalysis.RequestAnalysis) error {
	if analysis.API == esanalysis.APIBlocked {
		return errors.New("this Elasticsearch API is not supported when data masking is configured on the target index")
	}
	if len(analysis.BlockedFeatures) > 0 {
		names := make([]string, 0, len(analysis.BlockedFeatures))
		for _, f := range analysis.BlockedFeatures {
			names = append(names, esanalysis.BlockedFeatureNames[f])
		}
		return errors.Errorf("the following features are not supported when data masking is configured: %s", strings.Join(names, ", "))
	}
	return nil
}

// getTableObjectSchema retrieves the ObjectSchema for a table/collection/index/container
// by name from the database config. This is the shared implementation for all document
// databases (CosmosDB containers, MongoDB collections, Elasticsearch indices).
func getTableObjectSchema(ctx context.Context, stores *store.Store, instanceID, databaseName, tableName string) (*storepb.ObjectSchema, error) {
	dbMetadata, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: databaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema: %q", databaseName)
	}

	if dbMetadata == nil {
		return nil, nil
	}

	for _, schema := range dbMetadata.GetConfig().GetSchemas() {
		for _, table := range schema.GetTables() {
			if table.GetName() == tableName {
				return table.GetObjectSchema(), nil
			}
		}
	}

	return nil, nil
}

// objectSchemaHasSemanticTypes recursively checks if any node in the ObjectSchema has a semantic type set.
func objectSchemaHasSemanticTypes(os *storepb.ObjectSchema) bool {
	if os == nil {
		return false
	}
	if os.SemanticType != "" {
		return true
	}
	if sk := os.GetStructKind(); sk != nil {
		for _, prop := range sk.GetProperties() {
			if objectSchemaHasSemanticTypes(prop) {
				return true
			}
		}
	}
	if ak := os.GetArrayKind(); ak != nil {
		if objectSchemaHasSemanticTypes(ak.GetKind()) {
			return true
		}
	}
	return false
}

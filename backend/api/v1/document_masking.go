package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"connectrpc.com/connect"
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
// queries with unsupported APIs. Sensitive predicate checks are handled
// post-execution on a per-statement basis by checkSensitivePredicates.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	switch engine {
	case storepb.Engine_MONGODB:
		return preExecuteMaskingCheckMongoDB(ctx, stores, database, spans)
	case storepb.Engine_ELASTICSEARCH:
		return preExecuteMaskingCheckElasticsearch(ctx, stores, database, spans)
	default:
		return nil
	}
}

func preExecuteMaskingCheckMongoDB(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	databases := newMongoDBDatabases(ctx, stores, database)
	for _, span := range spans {
		if span.MongoDBAnalysis == nil {
			continue
		}
		analysis := span.MongoDBAnalysis
		if err := databases.checkReads(analysis); err != nil {
			var refusal *errMongoDBUncoveredRead
			if errors.As(err, &refusal) {
				return connect.NewError(connect.CodeInvalidArgument, err)
			}
			return connect.NewError(connect.CodeInternal, err)
		}
		if analysis.Collection == "" {
			continue
		}

		objectSchema, err := getTableObjectSchema(ctx, stores, database.InstanceID, database.DatabaseName, analysis.Collection)
		if err != nil {
			return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection))
		}
		if objectSchema == nil {
			continue
		}

		if err := checkMongoDBRequestBlocked(analysis); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	return nil
}

// mongoDBDatabases reads, per database of the instance, the views a sync
// stored and the collections that have masking, for the reads of a statement.
type mongoDBDatabases struct {
	current string
	load    func(database string) (*metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error)
	loaded  map[string]*mongoDBDatabase
}

type mongoDBDatabase struct {
	views  map[string]string
	masked map[string]bool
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
	db := &mongoDBDatabase{views: map[string]string{}, masked: map[string]bool{}}
	for _, schema := range metadata.GetSchemas() {
		for _, view := range schema.GetViews() {
			db.views[view.GetName()] = view.GetDefinition()
		}
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			if objectSchemaHasSemanticTypes(table.GetObjectSchema()) {
				db.masked[table.GetName()] = true
			}
		}
	}
	d.loaded[name] = db
	return db, nil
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
// collection that masking does not cover. find(), findOne() and a
// shape-preserving aggregate() mask their collection, and an aggregate masks
// the documents each $lookup or $graphLookup with a plain "as" joins by its
// collection's schema. Any other read of a masked collection is refused: one
// through a view, in another database, by $unionWith, $facet or a $lookup
// pipeline, or by an operation masking does not cover.
func (d *mongoDBDatabases) checkReads(analysis *parserbase.MongoDBAnalysis) error {
	covered := map[mongoanalysis.Namespace]int{}
	switch analysis.API {
	case parserbase.MongoDBMaskableAPIFind, parserbase.MongoDBMaskableAPIFindOne, parserbase.MongoDBMaskableAPIAggregate:
		covered[d.namespace(mongoanalysis.Namespace{Collection: analysis.Collection})]++
		for _, join := range analysis.JoinedCollections {
			if !strings.Contains(join.AsField, ".") {
				covered[d.namespace(mongoanalysis.Namespace{Collection: join.Collection})]++
			}
		}
	default:
	}
	for _, read := range analysis.Reads {
		read := d.namespace(mongoanalysis.Namespace{Database: read.Database, Collection: read.Collection})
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
			if !db.masked[ns.Collection] {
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

// checkSensitivePredicates checks whether a span uses sensitive fields in
// predicates. Returns an error message if so, or "" if clean. This is used
// post-execution to blank individual statement results (matching SQL/CosmosDB
// behavior) rather than blocking the entire request.
func checkSensitivePredicates(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	span *parserbase.QuerySpan,
) (string, error) {
	if len(span.PredicatePaths) == 0 {
		return "", nil
	}

	if analysis := span.MongoDBAnalysis; analysis != nil && analysis.Collection != "" {
		source, err := getTableObjectSchema(ctx, stores, database.InstanceID, database.DatabaseName, analysis.Collection)
		if err != nil {
			return "", errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection)
		}
		result, err := getMongoDBResultSchema(ctx, stores, database, analysis)
		if err != nil {
			return "", err
		}
		return mongoDBPredicateRefusal(span, source, result), nil
	}
	return "", nil
}

// mongoDBPredicateRefusal checks a read's predicates against its collection's
// schema and against its result's: a $match before a $lookup reads the source
// fields, which the join's "as" may then overwrite, and one after it reads the
// joined fields.
func mongoDBPredicateRefusal(span *parserbase.QuerySpan, source, result *storepb.ObjectSchema) string {
	if refusal := predicateRefusal(span, source); refusal != "" {
		return refusal
	}
	return predicateRefusal(span, result)
}

// predicateRefusal returns the refusal for a span whose predicates use a field
// the schema tags with a semantic type, or "" if none does.
func predicateRefusal(span *parserbase.QuerySpan, objectSchema *storepb.ObjectSchema) string {
	if objectSchema == nil {
		return ""
	}
	for pathStr := range span.PredicatePaths {
		semanticType := lookupSemanticTypeByDotPath(pathStr, objectSchema)
		if semanticType != "" {
			return fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", pathStr, semanticType)
		}
	}
	return ""
}

func getFirstSemanticTypeInPath(ast *parserbase.PathAST, objectSchema *storepb.ObjectSchema) string {
	if ast == nil || ast.Root == nil || objectSchema == nil {
		return ""
	}

	// Skip the first node because it always represents the container.
	astWoutContainer := parserbase.NewPathAST(ast.Root.GetNext())
	if astWoutContainer == nil || astWoutContainer.Root == nil {
		return ""
	}

	if objectSchema.SemanticType != "" {
		return objectSchema.SemanticType
	}

	os := objectSchema

	for node := astWoutContainer.Root; node != nil; node = node.GetNext() {
		if node.GetIdentifier() == "" {
			return ""
		}

		switch node := node.(type) {
		case *parserbase.ItemSelector:
			if os.Type != storepb.ObjectSchema_OBJECT {
				return ""
			}
			var valid bool
			if v := os.GetStructKind().GetProperties(); v != nil {
				if child, ok := v[node.GetIdentifier()]; ok {
					os = child
					valid = true
				}
			}
			if !valid {
				return ""
			}
		case *parserbase.ArraySelector:
			if os.Type != storepb.ObjectSchema_OBJECT {
				return ""
			}
			var valid bool
			if v := os.GetStructKind().GetProperties(); v != nil {
				if child, ok := v[node.GetIdentifier()]; ok {
					os = child
					valid = true
				}
			}
			if !valid {
				return ""
			}

			if os.Type != storepb.ObjectSchema_ARRAY {
				return ""
			}

			os = os.GetArrayKind().GetKind()
			if os == nil {
				return ""
			}
		default:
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

func walkAndMaskJSON(data map[string]any, fieldPaths map[string][]*parserbase.PathAST, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (map[string]any, error) {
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
func maskJSONField(key string, value any, fieldPaths map[string][]*parserbase.PathAST, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if paths, ok := fieldPaths[key]; ok && len(paths) > 0 {
		return maskFieldBySourcePaths(value, paths, objectSchema, semanticTypeToMasker)
	}
	return maskFieldByDirectLookup(key, value, objectSchema, semanticTypeToMasker)
}

// maskFieldBySourcePaths checks all source paths for sensitivity, then falls back to recursive walk.
func maskFieldBySourcePaths(value any, paths []*parserbase.PathAST, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if maskedValue, masked, err := maskBySourcePaths(value, paths, objectSchema, semanticTypeToMasker); err != nil {
		return nil, err
	} else if masked {
		return maskedValue, nil
	}
	ast := stripContainerFromPath(paths[0])
	o, _ := getObjectSchemaByPath(objectSchema, ast)
	return walkAndMaskJSONRecursive(value, o, semanticTypeToMasker)
}

// maskFieldByDirectLookup looks up the key directly in the schema (used when no field paths are recorded).
func maskFieldByDirectLookup(key string, value any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	ast := parserbase.NewPathAST(parserbase.NewItemSelector(key))
	o, semanticType := getObjectSchemaByPath(objectSchema, ast)
	if semanticType != "" {
		if m, ok := semanticTypeToMasker[semanticType]; ok {
			return applyMaskerToJSONMember(value, m)
		}
	}
	return walkAndMaskJSONRecursive(value, o, semanticTypeToMasker)
}

// stripContainerFromPath returns a PathAST with the first node (container) removed.
func stripContainerFromPath(path *parserbase.PathAST) *parserbase.PathAST {
	if path != nil && path.Root != nil {
		return parserbase.NewPathAST(path.Root.GetNext())
	}
	return parserbase.NewPathAST(nil)
}

// maskBySourcePaths checks if any source field path resolves to a sensitive semantic type.
// Returns (maskedValue, true, nil) if masked, or (nil, false, nil) if no path is sensitive.
func maskBySourcePaths(value any, paths []*parserbase.PathAST, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, bool, error) {
	for _, path := range paths {
		ast := stripContainerFromPath(path)
		_, parentSemanticType := getObjectSchemaByPath(objectSchema, ast)
		if parentSemanticType != "" {
			if m, ok := semanticTypeToMasker[parentSemanticType]; ok {
				maskedValue, err := applyMaskerToJSONMember(value, m)
				if err != nil {
					return nil, false, err
				}
				return maskedValue, true, nil
			}
		}
	}
	return nil, false, nil
}

func getObjectSchemaByPath(objectSchema *storepb.ObjectSchema, path *parserbase.PathAST) (*storepb.ObjectSchema, string) {
	outer := objectSchema
	outerSemanticType := outer.SemanticType
	if outerSemanticType != "" {
		return outer, outer.SemanticType
	}
	for node := path.Root; node != nil; node = node.GetNext() {
		identifier := node.GetIdentifier()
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
	for pathStr, predicatePath := range spans[0].PredicatePaths {
		semanticType := getFirstSemanticTypeInPath(predicatePath, objectSchema)
		if semanticType != "" {
			for _, result := range results {
				result.Error = fmt.Sprintf("using path %q tagged by semantic type %q in WHERE clause is not allowed", pathStr, semanticType)
				result.Rows = nil
				result.RowsCount = 0
			}
			return nil
		}
	}
	if objectSchema == nil {
		return nil
	}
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
				masked, maskErr := maskCosmosDBScalarValue(spans[0], value, objectSchema, semanticTypeToMaskerMap)
				if maskErr != nil {
					return connect.NewError(connect.CodeInternal, errors.Errorf("failed to mask scalar value: %v", maskErr))
				}
				row.Values[0] = &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{StringValue: masked},
				}
				continue
			}
			maskedDoc, err := maskCosmosDB(spans[0], doc, objectSchema, semanticTypeToMaskerMap)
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

func maskCosmosDB(span *parserbase.QuerySpan, data map[string]any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (map[string]any, error) {
	if len(span.Results) != 1 {
		return nil, errors.Errorf("expected 1 result, but got %d", len(span.Results))
	}
	return walkAndMaskJSON(data, span.Results[0].SourceFieldPaths, objectSchema, semanticTypeToMasker)
}

// maskCosmosDBScalarValue handles VALUE query results where the JSON is a scalar
// (string, number, bool) rather than an object. It checks if any projected source
// field path resolves to a sensitive semantic type and masks the raw JSON accordingly.
func maskCosmosDBScalarValue(span *parserbase.QuerySpan, rawJSON string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	if len(span.Results) != 1 {
		return rawJSON, nil
	}
	m := findMaskerForScalarValue(span.Results[0].SourceFieldPaths, objectSchema, semanticTypeToMasker)
	if m == nil {
		return rawJSON, nil
	}
	return applyMaskerToScalarJSON(rawJSON, m)
}

// findMaskerForScalarValue checks all source field paths across all projected fields
// and returns the first masker found for a sensitive semantic type, or nil.
func findMaskerForScalarValue(fieldPaths map[string][]*parserbase.PathAST, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) masker.Masker {
	for _, paths := range fieldPaths {
		for _, path := range paths {
			ast := stripContainerFromPath(path)
			_, semanticType := getObjectSchemaByPath(objectSchema, ast)
			if semanticType == "" {
				continue
			}
			if m, ok := semanticTypeToMasker[semanticType]; ok {
				return m
			}
		}
	}
	return nil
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
	for i, result := range results {
		if i < len(spans) {
			if errMsg, err := checkSensitivePredicates(ctx, stores, database, spans[i]); err != nil {
				return connect.NewError(connect.CodeInternal, err)
			} else if errMsg != "" {
				result.Error = errMsg
				result.Rows = nil
				result.RowsCount = 0
				continue
			}
		}

		var analysis *parserbase.MongoDBAnalysis
		if i < len(spans) {
			analysis = spans[i].MongoDBAnalysis
		}
		if analysis == nil || analysis.Collection == "" {
			continue
		}
		if analysis.API != parserbase.MongoDBMaskableAPIFind && analysis.API != parserbase.MongoDBMaskableAPIFindOne && analysis.API != parserbase.MongoDBMaskableAPIAggregate {
			continue
		}

		objectSchema, err := getMongoDBResultSchema(ctx, stores, database, analysis)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		if objectSchema == nil {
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

			maskedValue, maskErr := maskDocumentString(value, objectSchema, semanticTypeToMaskerMap)
			if maskErr != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrapf(maskErr, "failed to mask MongoDB response"))
			}

			row.Values[0] = &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: maskedValue,
				},
			}
		}
	}
	return nil
}

func checkMongoDBRequestBlocked(analysis *parserbase.MongoDBAnalysis) error {
	if analysis == nil {
		return nil
	}
	if analysis.API == parserbase.MongoDBMaskableAPIUnsupportedRead {
		operation := analysis.Operation
		if operation == "" {
			operation = "unknown"
		}
		if analysis.UnsupportedStage != "" {
			return errors.Errorf("MongoDB aggregate() with stage %q on collection %q is not supported for dynamic masking. Supported operations are find(), findOne(), and aggregate() with shape-preserving stages only", analysis.UnsupportedStage, analysis.Collection)
		}
		return errors.Errorf("MongoDB operation %q on collection %q is not supported for dynamic masking in this release. Supported operations are find() and findOne()", operation+"()", analysis.Collection)
	}
	return nil
}

// getMongoDBResultSchema returns the schema a read's result documents are
// masked by: its collection's, with each joined collection's schema at the
// field its $lookup or $graphLookup writes. It is nil when none of them has a
// schema.
func getMongoDBResultSchema(ctx context.Context, stores *store.Store, database *store.DatabaseMessage, analysis *parserbase.MongoDBAnalysis) (*storepb.ObjectSchema, error) {
	objectSchema, err := getTableObjectSchema(ctx, stores, database.InstanceID, database.DatabaseName, analysis.Collection)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection)
	}
	var joined []joinedSchema
	for _, jc := range analysis.JoinedCollections {
		js, err := getTableObjectSchema(ctx, stores, database.InstanceID, database.DatabaseName, jc.Collection)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get object schema for joined collection %q", jc.Collection)
		}
		if js != nil {
			joined = append(joined, joinedSchema{asField: jc.AsField, schema: js})
		}
	}
	return injectJoinedSchemas(objectSchema, joined), nil
}

// injectJoinedSchemas adds array-of-objects schemas for each $lookup/$graphLookup join
// into the source objectSchema so masking covers the joined field.
// The as field holds an array of joined documents, so the injected schema is ARRAY{item: joinedSchema}.
// A source collection with no schema starts from an empty one, so its joins are
// still masked; one whose whole document has a semantic type is masked whole.
// A joined collection with no schema is skipped.
func injectJoinedSchemas(objectSchema *storepb.ObjectSchema, joins []joinedSchema) *storepb.ObjectSchema {
	if len(joins) == 0 || objectSchema.GetSemanticType() != "" {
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
// masking, since nothing tells what it reads, and a blocked API or feature, or
// a _source read of more than one table, on a masked table.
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
		if len(t.maskedSchemas(tables)) == 0 {
			continue
		}
		if err := checkElasticsearchRequestBlocked(analysis); err != nil {
			return err
		}
		if analysis.API == esanalysis.APIMaskGetSource && len(tables) > 1 {
			return errors.Errorf("a _source read of %s is not supported when data masking is configured; name one index", quoteNames(tables))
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
		refusal := ""
		for _, schema := range t.maskedSchemas(tables) {
			if refusal = predicateRefusal(spans[i], schema); refusal != "" {
				break
			}
		}
		if refusal == "" {
			err := maskElasticsearchResult(result, analysis, tables, t, semanticTypeToMaskerMap)
			var unresolved *errElasticsearchUnresolvedIndex
			if errors.As(err, &unresolved) || errors.Is(err, esanalysis.ErrUnmaskable) {
				refusal = err.Error()
			} else if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to mask ES response"))
			}
		}
		if refusal != "" {
			result.Error = refusal
			result.Rows = nil
			result.RowsCount = 0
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

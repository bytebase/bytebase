package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	cosmosanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	"github.com/bytebase/omni/document"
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
	schemas map[string]*document.Schema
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
	db := &mongoDBDatabase{views: map[string]string{}, schemas: map[string]*document.Schema{}}
	for _, schema := range metadata.GetSchemas() {
		for _, view := range schema.GetViews() {
			db.views[view.GetName()] = view.GetDefinition()
		}
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			if _, ok := db.schemas[table.GetName()]; !ok {
				db.schemas[table.GetName()] = documentSchema(table.GetObjectSchema())
			}
		}
	}
	d.loaded[name] = db
	return db, nil
}

// schema returns the masking schema of a collection of the database the
// statement runs in, nil when it has none.
func (d *mongoDBDatabases) schema(collection string) (*document.Schema, error) {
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
		if condition := analysis.MaskedCondition(source, joined); condition != nil {
			return &errPredicateRefusal{message: mongoDBPredicateRefusal(condition)}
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
			if !db.schemas[ns.Collection].Tagged() {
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

// mongoDBPredicateRefusal returns the refusal of a condition on a masked
// field.
func mongoDBPredicateRefusal(condition *mongoanalysis.MaskedCondition) string {
	switch {
	case condition.Opaque:
		return fmt.Sprintf("using %q in query predicate is not allowed on a collection with fields tagged by a semantic type", condition.Path)
	case condition.Field == condition.Path:
		return fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", condition.Path, condition.Tag)
	default:
		return fmt.Sprintf("using field %q, which holds field %q tagged by semantic type %q, in query predicate is not allowed", condition.Path, condition.Field, condition.Tag)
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
			return value, true, nil
		}
		return getJSONMemberFromRowValue(m.Mask(&masker.MaskData{Data: rowValue})), true, nil
	}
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
	return maskCosmosDBResults(spans[0].CosmosDBAnalysis, results, documentSchema(objectSchema), semanticTypeToMaskerMap)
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
func mongoDBSchemas(analysis *mongoanalysis.StatementAnalysis, schemaOf func(collection string) (*document.Schema, error)) (*document.Schema, []*document.Schema, error) {
	source, err := schemaOf(analysis.Collection)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get object schema for collection %q", analysis.Collection)
	}
	var joined []*document.Schema
	for _, join := range analysis.Joins {
		js, err := schemaOf(join.Collection)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "failed to get object schema for joined collection %q", join.Collection)
		}
		joined = append(joined, js)
	}
	return source, joined, nil
}

// maskMongoDBResult masks the documents of a maskable read's result by its
// result schema.
func maskMongoDBResult(analysis *mongoanalysis.StatementAnalysis, result *v1pb.QueryResult, schemaOf func(collection string) (*document.Schema, error), semanticTypeToMaskerMap map[string]masker.Masker) error {
	if analysis == nil || analysis.Collection == "" || !analysis.Maskable() {
		return nil
	}
	source, joined, err := mongoDBSchemas(analysis, schemaOf)
	if err != nil {
		return err
	}
	objectSchema := analysis.ResultSchema(source, joined)
	if objectSchema == nil {
		return nil
	}
	mask := documentMask(semanticTypeToMaskerMap)
	for _, row := range result.Rows {
		if len(row.Values) == 0 {
			continue
		}
		value := row.Values[0].GetStringValue()
		if value == "" {
			continue
		}
		maskedValue, err := document.MaskJSON(value, objectSchema, mask)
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
	masked   map[string]*document.Schema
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
		masked:   map[string]*document.Schema{},
	}
	for _, schema := range metadata.GetSchemas() {
		for _, table := range schema.GetTables() {
			t.known[table.GetName()] = true
		}
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			if schema := documentSchema(table.GetObjectSchema()); schema.Tagged() {
				t.masked[table.GetName()] = schema
			}
		}
	}
	return t
}

// schemaOf returns the masking schema of the table an index name reads, nil
// when that table has none, and false when the name reads no synced table.
func (t *elasticsearchTables) schemaOf(index string) (*document.Schema, bool) {
	table, ok := esanalysis.IndexTable(index, func(name string) bool { return t.known[name] })
	if !ok {
		return nil, false
	}
	return t.masked[table], true
}

// maskedSchemas returns the masking schemas of the tables given.
func (t *elasticsearchTables) maskedSchemas(tables []string) []*document.Schema {
	var schemas []*document.Schema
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
			if field, semanticType := analysis.MaskedPredicate(schema); semanticType != "" {
				return &errPredicateRefusal{message: fmt.Sprintf("using field %q tagged by semantic type %q in query predicate is not allowed", field, semanticType)}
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
	mask := documentMask(semanticTypeToMaskerMap)
	maskers := func(index string) (esanalysis.DocumentMasker, error) {
		schema, ok := t.schemaOf(index)
		if !ok {
			return nil, &errElasticsearchUnresolvedIndex{index: index}
		}
		if schema == nil {
			return nil, nil
		}
		return esanalysis.SchemaMasker(schema, mask), nil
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
			maskedValue, err := esanalysis.MaskSourceField(colName, value, schemas[0], documentMask(semanticTypeToMaskerMap))
			if err != nil {
				return err
			}
			row.Values[colIdx] = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: maskedValue}}
		}
	}
	return nil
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

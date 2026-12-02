package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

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
		user *store.UserMessage,
		spans []*parserbase.QuerySpan,
		results []*v1pb.QueryResult,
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

// documentMaskingPolicy decides, for one user's query, which semantic types
// of a collection's (or index's or container's) object schema mask, and how.
type documentMaskingPolicy struct {
	evaluator *maskingEvaluator
	// exemptions returns the querying user's masking exemptions in a project.
	exemptions func(projectID string) ([]*storepb.MaskingExemptionPolicy_Exemption, error)
}

func loadDocumentMaskingPolicy(ctx context.Context, stores *store.Store, user *store.UserMessage) (*documentMaskingPolicy, error) {
	evaluator, err := loadMaskingEvaluator(ctx, stores)
	if err != nil {
		return nil, err
	}
	byProject := map[string][]*storepb.MaskingExemptionPolicy_Exemption{}
	return &documentMaskingPolicy{
		evaluator: evaluator,
		exemptions: func(projectID string) ([]*storepb.MaskingExemptionPolicy_Exemption, error) {
			if exemptions, ok := byProject[projectID]; ok {
				return exemptions, nil
			}
			policy, err := stores.GetMaskingExemptionPolicyByProject(ctx, common.GetWorkspaceIDFromContext(ctx), projectID)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to get masking exemption policy for project %q", projectID)
			}
			exemptions := exemptionsForUser(ctx, stores, policy, user)
			byProject[projectID] = exemptions
			return exemptions, nil
		},
	}, nil
}

// maskedSchema returns a copy of a table's object schema that keeps a node's
// semantic type only where it masks, and the masker of each type it keeps. The
// schema is nil when nothing in it masks, so masking, guards and predicate
// refusals all treat a semantic type the policy leaves unmasked as untagged.
//
// When the table's effective level makes its untagged values mask, every
// untagged node, and the root of a table with no schema, is tagged
// levelSemanticType(level) with an untaggedMasker instead. A tagged node keeps
// its own masker at that level, and one its own rules or exemptions leave
// unmasked is untagged along with its untagged descendants.
func (p *documentMaskingPolicy) maskedSchema(database *store.DatabaseMessage, table string, level int32, objectSchema *storepb.ObjectSchema) (*storepb.ObjectSchema, map[string]masker.Masker, error) {
	if level <= 0 && len(objectSchemaSemanticTypes(objectSchema)) == 0 {
		return nil, nil, nil
	}
	exemptions, err := p.exemptions(database.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	levelMasker, err := p.evaluator.documentLevelMasker(database, table, level, exemptions)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking of %q", table)
	}
	maskers, err := p.evaluator.documentMaskers(database, table, level, objectSchema, exemptions)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking of %q", table)
	}
	if levelMasker != nil {
		masked := proto.CloneOf(objectSchema)
		if masked == nil {
			masked = &storepb.ObjectSchema{Type: storepb.ObjectSchema_OBJECT}
		}
		key := levelSemanticType(level)
		tagUntagged(masked, key, maskers, true)
		maskers[key] = untaggedMasker{levelMasker}
		return masked, maskers, nil
	}
	if len(maskers) == 0 {
		return nil, nil, nil
	}
	masked := proto.CloneOf(objectSchema)
	renameSemanticTypes(masked, func(semanticType string) string {
		if _, ok := maskers[semanticType]; ok {
			return semanticType
		}
		return ""
	})
	return masked, maskers, nil
}

// tableSchema reads a table's object schema and level and returns it as
// maskedSchema does.
func (p *documentMaskingPolicy) tableSchema(ctx context.Context, stores *store.Store, database *store.DatabaseMessage, table string) (*storepb.ObjectSchema, map[string]masker.Masker, error) {
	config, err := getDatabaseConfig(ctx, stores, database.InstanceID, database.DatabaseName)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get object schema for %q", table)
	}
	objectSchema, level := documentTableCatalog(config, table)
	return p.maskedSchema(database, table, level, objectSchema)
}

// tagUntagged tags with key the untagged nodes of a schema whose untagged
// values mask, and untags the nodes whose semantic type has no masker.
func tagUntagged(node *storepb.ObjectSchema, key string, maskers map[string]masker.Masker, masks bool) {
	if node == nil {
		return
	}
	switch {
	case node.SemanticType == "":
		if masks {
			node.SemanticType = key
		}
	case maskers[node.SemanticType] != nil:
		return
	default:
		node.SemanticType = ""
		masks = false
	}
	for _, child := range node.GetStructKind().GetProperties() {
		tagUntagged(child, key, maskers, masks)
	}
	tagUntagged(node.GetArrayKind().GetKind(), key, maskers, masks)
}

// levelSemanticTypePrefix starts the semantic type maskedSchema tags the
// nodes a level masks with. Semantic type IDs cannot use the built-in "bb."
// prefix, and a documentMaskerSet rename keeps the prefix.
const levelSemanticTypePrefix = masker.LevelTagKey + ":"

func levelSemanticType(level int32) string {
	return fmt.Sprintf("%s%d", levelSemanticTypePrefix, level)
}

func isLevelSemanticType(semanticType string) bool {
	return strings.HasPrefix(semanticType, levelSemanticTypePrefix)
}

// describeSemanticType names what a semantic type of a masked schema masks by,
// for refusals.
func describeSemanticType(semanticType string) string {
	if rest, ok := strings.CutPrefix(semanticType, levelSemanticTypePrefix); ok {
		level, _, _ := strings.Cut(rest, " ")
		return "sensitivity level " + level
	}
	return fmt.Sprintf("semantic type %q", semanticType)
}

// untaggedMasker is the masker of the nodes a level masks. Such a node masks
// each atomic value under it, keeping its shape, except where a descendant
// node decides otherwise; other maskers mask a member's serialized text whole.
type untaggedMasker struct {
	masker.Masker
}

func (m untaggedMasker) Equal(other masker.Masker) bool {
	o, ok := other.(untaggedMasker)
	return ok && m.Masker.Equal(o.Masker)
}

// documentTableCatalog returns a document table's object schema and its
// effective level: the highest "bb.level" on the table, its schema and its
// database. A table the catalog does not list takes unlistedTableLevel.
func documentTableCatalog(config *storepb.DatabaseConfig, table string) (*storepb.ObjectSchema, int32) {
	for _, schema := range config.GetSchemas() {
		for _, t := range schema.GetTables() {
			if t.GetName() == table {
				return t.GetObjectSchema(), tableCatalogLevel(config, schema, t)
			}
		}
	}
	return nil, unlistedTableLevel(config)
}

func tableCatalogLevel(config *storepb.DatabaseConfig, schema *storepb.SchemaCatalog, table *storepb.TableCatalog) int32 {
	return max(tagLevel(config.GetTags()), tagLevel(schema.GetTags()), tagLevel(table.GetTags()))
}

// unlistedTableLevel is the level of a table the catalog does not list: the
// highest on its database and on any of its schemas, since document databases
// have one.
func unlistedTableLevel(config *storepb.DatabaseConfig) int32 {
	level := tagLevel(config.GetTags())
	for _, schema := range config.GetSchemas() {
		level = max(level, tagLevel(schema.GetTags()))
	}
	return level
}

func renameSemanticTypes(objectSchema *storepb.ObjectSchema, rename func(string) string) {
	if objectSchema == nil {
		return
	}
	if objectSchema.SemanticType != "" {
		objectSchema.SemanticType = rename(objectSchema.SemanticType)
	}
	for _, child := range objectSchema.GetStructKind().GetProperties() {
		renameSemanticTypes(child, rename)
	}
	renameSemanticTypes(objectSchema.GetArrayKind().GetKind(), rename)
}

// documentMaskerSet gathers under one masker map the masked schemas of the
// tables one result holds. Rules can mask a semantic type differently per
// table, so a type a later table masks differently is renamed in its schema.
type documentMaskerSet struct {
	maskers map[string]masker.Masker
}

func newDocumentMaskerSet() *documentMaskerSet {
	return &documentMaskerSet{maskers: map[string]masker.Masker{}}
}

// add takes a schema and maskers from maskedSchema, and may rename the schema's
// semantic types in place.
func (s *documentMaskerSet) add(table string, maskedSchema *storepb.ObjectSchema, maskers map[string]masker.Masker) {
	renamed := map[string]string{}
	for semanticType, m := range maskers {
		key := semanticType
		for n := 1; ; n++ {
			existing, ok := s.maskers[key]
			if !ok || existing.Equal(m) {
				break
			}
			if n == 1 {
				key = fmt.Sprintf("%s (%s)", semanticType, table)
			} else {
				key = fmt.Sprintf("%s (%s %d)", semanticType, table, n)
			}
		}
		renamed[semanticType] = key
	}
	for semanticType, key := range renamed {
		s.maskers[key] = maskers[semanticType]
	}
	renameSemanticTypes(maskedSchema, func(semanticType string) string { return renamed[semanticType] })
}

// preExecuteMaskingCheck runs engine-specific pre-execution checks that block
// queries with unsupported APIs. Sensitive predicate checks are handled
// post-execution on a per-statement basis by checkSensitivePredicates.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	user *store.UserMessage,
	spans []*parserbase.QuerySpan,
) error {
	switch engine {
	case storepb.Engine_MONGODB, storepb.Engine_ELASTICSEARCH:
	default:
		return nil
	}
	policy, err := loadDocumentMaskingPolicy(ctx, stores, user)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	if engine == storepb.Engine_MONGODB {
		return preExecuteMaskingCheckMongoDB(ctx, stores, policy, database, spans)
	}
	return preExecuteMaskingCheckElasticsearch(ctx, stores, policy, database, spans)
}

func preExecuteMaskingCheckMongoDB(
	ctx context.Context,
	stores *store.Store,
	policy *documentMaskingPolicy,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	databases := newMongoDBDatabases(ctx, stores, policy, database)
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
		if err := databases.checkBlocked(analysis); err != nil {
			var blocked *errMongoDBBlocked
			if errors.As(err, &blocked) {
				return connect.NewError(connect.CodeInvalidArgument, err)
			}
			return connect.NewError(connect.CodeInternal, err)
		}
	}
	return nil
}

// mongoDBDatabases reads, per database of the instance, the views a sync
// stored and the collections that mask for the querying user, for the reads of
// a statement.
type mongoDBDatabases struct {
	current string
	policy  *documentMaskingPolicy
	// load returns nil for a database that does not exist.
	load   func(database string) (*store.DatabaseMessage, *metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error)
	loaded map[string]*mongoDBDatabase
}

type mongoDBDatabase struct {
	// database is nil for a database that does not exist.
	database *store.DatabaseMessage
	config   *storepb.DatabaseConfig
	views    map[string]string
	// masked caches masks by collection.
	masked map[string]bool
}

// masks reports whether a collection of the database masks for the querying
// user. A collection the catalog does not list masks when the database's level
// does.
func (d *mongoDBDatabases) masks(db *mongoDBDatabase, collection string) (bool, error) {
	if db.database == nil {
		return false, nil
	}
	if masked, ok := db.masked[collection]; ok {
		return masked, nil
	}
	objectSchema, level := documentTableCatalog(db.config, collection)
	schema, _, err := d.policy.maskedSchema(db.database, collection, level, objectSchema)
	if err != nil {
		return false, err
	}
	db.masked[collection] = schema != nil
	return schema != nil, nil
}

func newMongoDBDatabases(ctx context.Context, stores *store.Store, policy *documentMaskingPolicy, database *store.DatabaseMessage) *mongoDBDatabases {
	return &mongoDBDatabases{
		current: database.DatabaseName,
		policy:  policy,
		load: func(name string) (*store.DatabaseMessage, *metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error) {
			db := database
			if name != database.DatabaseName {
				var err error
				db, err = stores.GetDatabase(ctx, &store.FindDatabaseMessage{
					Workspace:    common.GetWorkspaceIDFromContext(ctx),
					InstanceID:   &database.InstanceID,
					DatabaseName: &name,
					ShowDeleted:  true,
				})
				if err != nil {
					return nil, nil, nil, errors.Wrapf(err, "failed to get database %q", name)
				}
				if db == nil {
					return nil, nil, nil, nil
				}
			}
			dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
				Workspace:    common.GetWorkspaceIDFromContext(ctx),
				InstanceID:   database.InstanceID,
				DatabaseName: name,
			})
			if err != nil {
				return nil, nil, nil, errors.Wrapf(err, "failed to get database schema: %q", name)
			}
			if dbSchema == nil {
				return db, nil, nil, nil
			}
			return db, dbSchema.GetProto(), dbSchema.GetConfig(), nil
		},
		loaded: map[string]*mongoDBDatabase{},
	}
}

func (d *mongoDBDatabases) get(name string) (*mongoDBDatabase, error) {
	if db, ok := d.loaded[name]; ok {
		return db, nil
	}
	database, metadata, config, err := d.load(name)
	if err != nil {
		return nil, err
	}
	db := &mongoDBDatabase{database: database, config: config, views: map[string]string{}, masked: map[string]bool{}}
	for _, schema := range metadata.GetSchemas() {
		for _, view := range schema.GetViews() {
			db.views[view.GetName()] = view.GetDefinition()
		}
	}
	d.loaded[name] = db
	return db, nil
}

// errMongoDBBlocked reports an operation masking does not cover on a
// collection that masks.
type errMongoDBBlocked struct {
	err error
}

func (e *errMongoDBBlocked) Error() string {
	return e.err.Error()
}

// checkBlocked refuses an operation masking does not cover on the statement's
// collection when that collection masks.
func (d *mongoDBDatabases) checkBlocked(analysis *parserbase.MongoDBAnalysis) error {
	db, err := d.get(d.current)
	if err != nil {
		return err
	}
	masked, err := d.masks(db, analysis.Collection)
	if err != nil || !masked {
		return err
	}
	if err := checkMongoDBRequestBlocked(analysis); err != nil {
		return &errMongoDBBlocked{err: err}
	}
	return nil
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
			masked, err := d.masks(db, ns.Collection)
			if err != nil {
				return err
			}
			if !masked {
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
	policy *documentMaskingPolicy,
	database *store.DatabaseMessage,
	spans []*parserbase.QuerySpan,
) error {
	tables, err := loadElasticsearchTables(ctx, stores, policy, database)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	if err := tables.checkRequests(spans); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return nil
}

// checkSensitivePredicates checks whether a span uses masked fields in
// predicates. Returns an error message if so, or "" if clean. This is used
// post-execution to blank individual statement results (matching SQL/CosmosDB
// behavior) rather than blocking the entire request.
func checkSensitivePredicates(
	ctx context.Context,
	stores *store.Store,
	policy *documentMaskingPolicy,
	database *store.DatabaseMessage,
	span *parserbase.QuerySpan,
) (string, error) {
	if len(span.PredicatePaths) == 0 {
		return "", nil
	}

	if analysis := span.MongoDBAnalysis; analysis != nil && analysis.Collection != "" {
		source, _, err := policy.tableSchema(ctx, stores, database, analysis.Collection)
		if err != nil {
			return "", err
		}
		result, _, err := getMongoDBResultSchema(ctx, stores, policy, database, analysis)
		if err != nil {
			return "", err
		}
		return mongoDBPredicateRefusal(span, source, result), nil
	}
	return "", nil
}

// mongoDBPredicateRefusal checks a read's predicates against its collection's
// masked schema and against its result's: a $match before a $lookup reads the
// source fields, which the join's "as" may then overwrite, and one after it
// reads the joined fields.
func mongoDBPredicateRefusal(span *parserbase.QuerySpan, source, result *storepb.ObjectSchema) string {
	if refusal := predicateRefusal(span, source); refusal != "" {
		return refusal
	}
	return predicateRefusal(span, result)
}

// predicateRefusal returns the refusal for a span whose predicates use a field
// the masked schema tags with a semantic type, or "" if none does.
func predicateRefusal(span *parserbase.QuerySpan, objectSchema *storepb.ObjectSchema) string {
	if objectSchema == nil {
		return ""
	}
	for pathStr := range span.PredicatePaths {
		semanticType := lookupSemanticTypeByDotPath(pathStr, objectSchema)
		if semanticType != "" {
			return fmt.Sprintf("using field %q tagged by %s in query predicate is not allowed", pathStr, describeSemanticType(semanticType))
		}
	}
	return ""
}

func getFirstSemanticTypeInPath(ast *parserbase.PathAST, objectSchema *storepb.ObjectSchema) string {
	if ast == nil || ast.Root == nil || objectSchema == nil {
		return ""
	}
	// Skip the first node because it always represents the container.
	if ast.Root.GetNext() == nil {
		return ""
	}
	var names []string
	for node := ast.Root.GetNext(); node != nil && node.GetIdentifier() != ""; node = node.GetNext() {
		names = append(names, node.GetIdentifier())
	}
	_, semanticType := resolvePath(objectSchema, names, true)
	return semanticType
}

// resolvePath walks a masked schema along field names, through the items of
// arrays, and returns the node it reaches, nil when the schema does not have
// it, and the semantic type that decides the node's masking: the first one on
// the way other than a level's, or else the reached node's or, for a node the
// schema does not have, its parent's. With items, a path that ends on an
// array resolves through to its items, as a condition on an array matches
// them.
func resolvePath(objectSchema *storepb.ObjectSchema, names []string, items bool) (*storepb.ObjectSchema, string) {
	node := objectSchema
	semanticType := ""
	decided := func() bool {
		semanticType = node.GetSemanticType()
		return semanticType != "" && !isLevelSemanticType(semanticType)
	}
	enterItems := func() bool {
		for node.GetArrayKind().GetKind() != nil {
			node = node.GetArrayKind().GetKind()
			if decided() {
				return true
			}
		}
		return false
	}
	if node == nil || decided() {
		return node, semanticType
	}
	for _, name := range names {
		if enterItems() {
			return node, semanticType
		}
		child, ok := node.GetStructKind().GetProperties()[name]
		if !ok {
			return nil, semanticType
		}
		node = child
		if decided() {
			return node, semanticType
		}
	}
	if items {
		enterItems()
	}
	return node, semanticType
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
	if m, ok := semanticTypeToMasker[semanticType]; ok {
		// A node a level masks is walked, so its tagged descendants keep their own maskers.
		if _, untagged := m.(untaggedMasker); !untagged || o == nil {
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
		o, semanticType := getObjectSchemaByPath(objectSchema, ast)
		m, ok := semanticTypeToMasker[semanticType]
		if !ok {
			continue
		}
		// maskFieldBySourcePaths walks the value of a single path to an object
		// or array a level masks, so its tagged descendants keep their own maskers.
		if _, untagged := m.(untaggedMasker); untagged && len(paths) == 1 && (o.GetStructKind() != nil || o.GetArrayKind() != nil) {
			continue
		}
		maskedValue, err := applyMaskerToJSONMember(value, m)
		if err != nil {
			return nil, false, err
		}
		return maskedValue, true, nil
	}
	return nil, false, nil
}

func getObjectSchemaByPath(objectSchema *storepb.ObjectSchema, path *parserbase.PathAST) (*storepb.ObjectSchema, string) {
	var names []string
	for node := path.Root; node != nil; node = node.GetNext() {
		names = append(names, node.GetIdentifier())
	}
	return resolvePath(objectSchema, names, false)
}

func walkAndMaskJSONRecursive(data any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (any, error) {
	if objectSchema == nil {
		return data, nil
	}
	// levelMasker masks the values under a node a level masks that no
	// descendant node decides.
	var levelMasker masker.Masker
	if objectSchema.SemanticType != "" {
		m, ok := semanticTypeToMasker[objectSchema.SemanticType]
		if !ok {
			return data, nil
		}
		untagged, isUntagged := m.(untaggedMasker)
		if !isUntagged {
			// Replace the entire value directly.
			if _, isAtomic := getRowValueFromJSONAtomicMember(data); isAtomic {
				return applyMaskerToData(data, m)
			}
			return applyMaskerToJSONMember(data, m)
		}
		levelMasker = untagged.Masker
	}
	// Schema is ARRAY but data is a single element (e.g. field unwound by $unwind):
	// descend into the item schema so that item-level masking still applies to
	// the unwound scalar or object.
	if objectSchema.Type == storepb.ObjectSchema_ARRAY {
		if _, isArray := data.([]any); !isArray {
			if itemSchema := objectSchema.GetArrayKind().GetKind(); itemSchema != nil {
				return walkAndMaskJSONRecursive(data, itemSchema, semanticTypeToMasker)
			}
		}
	}
	var err error
	switch data := data.(type) {
	case map[string]any:
		properties := objectSchema.GetStructKind().GetProperties()
		for key, value := range data {
			if child, ok := properties[key]; ok {
				data[key], err = walkAndMaskJSONRecursive(value, child, semanticTypeToMasker)
			} else if levelMasker != nil {
				data[key], err = applyMaskerToData(value, levelMasker)
			}
			if err != nil {
				return nil, err
			}
		}
	case []any:
		item := objectSchema.GetArrayKind().GetKind()
		for i, value := range data {
			if item != nil {
				data[i], err = walkAndMaskJSONRecursive(value, item, semanticTypeToMasker)
			} else if levelMasker != nil {
				data[i], err = applyMaskerToData(value, levelMasker)
			}
			if err != nil {
				return nil, err
			}
		}
	default:
		if levelMasker != nil {
			return applyMaskerToData(data, levelMasker)
		}
	}
	return data, nil
}

func applyMaskerToJSONMember(data any, m masker.Masker) (any, error) {
	if m, ok := m.(untaggedMasker); ok {
		return applyMaskerToData(data, m.Masker)
	}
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

// unmarshalKeepingNumbers decodes a response whose documents may be returned
// unmasked, keeping each number's digits as a json.Number: a long past 2^53
// read as a float64 would come back rounded.
func unmarshalKeepingNumbers(text string, v any) error {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	return decoder.Decode(v)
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
	user *store.UserMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	queryContext db.QueryContext,
) error {
	if len(spans) != 1 {
		return connect.NewError(connect.CodeInternal, errors.New("expected one span for CosmosDB"))
	}
	policy, err := loadDocumentMaskingPolicy(ctx, stores, user)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	objectSchema, maskers, err := policy.tableSchema(ctx, stores, database, queryContext.Container)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return maskCosmosDBResults(spans[0], results, objectSchema, maskers)
}

// maskCosmosDBResults masks a query's results by its container's masked schema,
// or refuses them when its WHERE clause uses a masked path.
func maskCosmosDBResults(span *parserbase.QuerySpan, results []*v1pb.QueryResult, objectSchema *storepb.ObjectSchema, semanticTypeToMaskerMap map[string]masker.Masker) error {
	for pathStr, predicatePath := range span.PredicatePaths {
		semanticType := getFirstSemanticTypeInPath(predicatePath, objectSchema)
		if semanticType != "" {
			for _, result := range results {
				result.Error = fmt.Sprintf("using path %q tagged by %s in WHERE clause is not allowed", pathStr, describeSemanticType(semanticType))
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
				masked, maskErr := maskCosmosDBScalarValue(span, value, objectSchema, semanticTypeToMaskerMap)
				if maskErr != nil {
					return connect.NewError(connect.CodeInternal, errors.Errorf("failed to mask scalar value: %v", maskErr))
				}
				row.Values[0] = &v1pb.RowValue{
					Kind: &v1pb.RowValue_StringValue{StringValue: masked},
				}
				continue
			}
			maskedDoc, err := maskCosmosDB(span, doc, objectSchema, semanticTypeToMaskerMap)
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
	user *store.UserMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	_ db.QueryContext,
) error {
	policy, err := loadDocumentMaskingPolicy(ctx, stores, user)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	for i, result := range results {
		if i < len(spans) {
			if errMsg, err := checkSensitivePredicates(ctx, stores, policy, database, spans[i]); err != nil {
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

		objectSchema, semanticTypeToMaskerMap, err := getMongoDBResultSchema(ctx, stores, policy, database, analysis)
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

// getMongoDBResultSchema returns the masked schema a read's result documents
// are masked by, and its maskers: its collection's, with each joined
// collection's at the field its $lookup or $graphLookup writes, each masked by
// its own collection's rules. It is nil when none of them masks.
func getMongoDBResultSchema(ctx context.Context, stores *store.Store, policy *documentMaskingPolicy, database *store.DatabaseMessage, analysis *parserbase.MongoDBAnalysis) (*storepb.ObjectSchema, map[string]masker.Masker, error) {
	set := newDocumentMaskerSet()
	objectSchema, maskers, err := policy.tableSchema(ctx, stores, database, analysis.Collection)
	if err != nil {
		return nil, nil, err
	}
	set.add(analysis.Collection, objectSchema, maskers)
	var joined []joinedSchema
	for _, jc := range analysis.JoinedCollections {
		js, jm, err := policy.tableSchema(ctx, stores, database, jc.Collection)
		if err != nil {
			return nil, nil, err
		}
		if js != nil {
			set.add(jc.Collection, js, jm)
		}
		joined = append(joined, joinedSchema{asField: jc.AsField, schema: js})
	}
	return injectJoinedSchemas(objectSchema, joined), set.maskers, nil
}

// injectJoinedSchemas adds array-of-objects schemas for each $lookup/$graphLookup join
// into the source objectSchema so masking covers the joined field.
// The as field holds an array of joined documents, so the injected schema is ARRAY{item: joinedSchema}.
// A source collection with no masked schema starts from an empty one, so its
// joins are still masked; one whose whole document masks is masked whole.
// A joined collection with no masked schema is skipped.
func injectJoinedSchemas(objectSchema *storepb.ObjectSchema, joins []joinedSchema) *storepb.ObjectSchema {
	semanticType := objectSchema.GetSemanticType()
	if semanticType != "" && !isLevelSemanticType(semanticType) {
		return objectSchema
	}

	// Clone properties map so we don't mutate the cached schema.
	properties := objectSchema.GetStructKind().GetProperties()
	props := make(map[string]*storepb.ObjectSchema, len(properties)+len(joins))
	maps.Copy(props, properties)
	injected := false
	for _, j := range joins {
		item := j.schema
		if item == nil {
			if semanticType == "" {
				continue
			}
			// The joined documents are unmasked, though the source's level masks
			// the fields its schema does not have.
			item = &storepb.ObjectSchema{Type: storepb.ObjectSchema_OBJECT}
		}
		props[j.asField] = &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_ARRAY,
			Kind: &storepb.ObjectSchema_ArrayKind_{
				ArrayKind: &storepb.ObjectSchema_ArrayKind{
					Kind: item,
				},
			},
		}
		injected = true
	}
	if !injected {
		return objectSchema
	}
	return &storepb.ObjectSchema{
		Type:         storepb.ObjectSchema_OBJECT,
		SemanticType: semanticType,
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
// and the masked schema of each table that masks for the querying user, with
// the maskers of them all.
type elasticsearchTables struct {
	metadata *metadatapb.DatabaseSchemaMetadata
	known    map[string]bool
	masked   map[string]*storepb.ObjectSchema
	maskers  map[string]masker.Masker
}

func loadElasticsearchTables(ctx context.Context, stores *store.Store, policy *documentMaskingPolicy, database *store.DatabaseMessage) (*elasticsearchTables, error) {
	dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema: %q", database.DatabaseName)
	}
	if dbSchema == nil {
		return newElasticsearchTables(policy, database, nil, nil)
	}
	return newElasticsearchTables(policy, database, dbSchema.GetProto(), dbSchema.GetConfig())
}

func newElasticsearchTables(policy *documentMaskingPolicy, database *store.DatabaseMessage, metadata *metadatapb.DatabaseSchemaMetadata, config *storepb.DatabaseConfig) (*elasticsearchTables, error) {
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
	set := newDocumentMaskerSet()
	add := func(table string, level int32, objectSchema *storepb.ObjectSchema) error {
		masked, maskers, err := policy.maskedSchema(database, table, level, objectSchema)
		if err != nil {
			return err
		}
		if masked != nil {
			set.add(table, masked, maskers)
			t.masked[table] = masked
		}
		return nil
	}
	listed := map[string]bool{}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			listed[table.GetName()] = true
			if err := add(table.GetName(), tableCatalogLevel(config, schema, table), table.GetObjectSchema()); err != nil {
				return nil, err
			}
		}
	}
	if level := unlistedTableLevel(config); level > 0 {
		for _, schema := range metadata.GetSchemas() {
			for _, table := range schema.GetTables() {
				if listed[table.GetName()] {
					continue
				}
				if err := add(table.GetName(), level, nil); err != nil {
					return nil, err
				}
			}
		}
	}
	t.maskers = set.maskers
	return t, nil
}

// table returns the synced table an index name reads: the name itself, or the
// data stream whose backing or failure-store index it is.
func (t *elasticsearchTables) table(index string) (string, bool) {
	if t.known[index] {
		return index, true
	}
	rest, ok := strings.CutPrefix(index, ".ds-")
	if !ok {
		rest, ok = strings.CutPrefix(index, ".fs-")
	}
	if !ok {
		return "", false
	}
	// .ds-<stream>-<yyyy.MM.dd>-<generation>, or .ds-<stream>-<generation>
	// before Elasticsearch 7.11.
	i := strings.LastIndexByte(rest, '-')
	if i < 0 || !isDigits(rest[i+1:]) {
		return "", false
	}
	rest = rest[:i]
	if j := strings.LastIndexByte(rest, '-'); j >= 0 && backingIndexDate.MatchString(rest[j+1:]) && t.known[rest[:j]] {
		return rest[:j], true
	}
	if t.known[rest] {
		return rest, true
	}
	return "", false
}

var backingIndexDate = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}$`)

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// schemaOf returns the masked schema of the table an index name reads, nil
// when that table has none, and false when the name reads no synced table.
func (t *elasticsearchTables) schemaOf(index string) (*storepb.ObjectSchema, bool) {
	table, ok := t.table(index)
	if !ok {
		return nil, false
	}
	return t.masked[table], true
}

// resolve returns the synced tables a request reads and the target names it
// cannot place: an index, alias or data stream created since the last sync, a
// remote or date-math name, or a wildcard that may reach hidden indices.
func (t *elasticsearchTables) resolve(analysis *parserbase.ElasticsearchAnalysis) (tables, unresolved []string) {
	for _, names := range analysis.Targets {
		if len(names) == 0 && analysis.ExpandsHidden {
			unresolved = append(unresolved, "_all")
		}
		for i, name := range names {
			if i > 0 && strings.HasPrefix(name, "-") {
				continue
			}
			wildcard := name == "_all" || strings.Contains(name, "*")
			if wildcard && (analysis.ExpandsHidden || strings.HasPrefix(name, ".")) {
				unresolved = append(unresolved, name)
			}
		}
	}
	for _, name := range esanalysis.ExpandIndices(analysis.Targets, t.metadata) {
		if table, ok := t.table(name); ok {
			tables = append(tables, table)
		} else {
			unresolved = append(unresolved, name)
		}
	}
	slices.Sort(tables)
	slices.Sort(unresolved)
	return slices.Compact(tables), slices.Compact(unresolved)
}

// maskedSchemas returns the masked schemas of the tables given.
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
// whose targets name something the sync did not store while any table masks,
// since nothing tells what it reads, and a blocked API or feature, or a _source
// read of more than one table, on a table that masks.
func (t *elasticsearchTables) checkRequests(spans []*parserbase.QuerySpan) error {
	if len(t.masked) == 0 {
		return nil
	}
	for _, span := range spans {
		analysis := span.ElasticsearchAnalysis
		if analysis == nil || analysis.API == parserbase.ElasticsearchAPIUnsupported {
			continue
		}
		tables, unresolved := t.resolve(analysis)
		if len(unresolved) > 0 {
			return errors.Errorf("cannot tell which indices %s read when data masking is configured; name synced indices, aliases or data streams, or sync the database", quoteNames(unresolved))
		}
		if len(t.maskedSchemas(tables)) == 0 {
			continue
		}
		if err := checkElasticsearchRequestBlocked(analysis); err != nil {
			return err
		}
		if analysis.API == parserbase.ElasticsearchAPIMaskGetSource && len(tables) > 1 {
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

// elasticsearchIndexLookup returns the masked schema for the index a hit or
// document names (nil when it has none), and false when it reads no synced table.
type elasticsearchIndexLookup func(index string) (*storepb.ObjectSchema, bool)

// errElasticsearchUnresolvedIndex reports a hit or document from an index the
// sync did not store; its result is refused rather than returned unmasked.
type errElasticsearchUnresolvedIndex struct {
	index string
}

func (e *errElasticsearchUnresolvedIndex) Error() string {
	return fmt.Sprintf("the result holds documents of index %q, which is not synced, and data masking is configured; sync the database and run the query again", e.index)
}

func hitSchema(doc map[string]any, lookup elasticsearchIndexLookup) (*storepb.ObjectSchema, error) {
	// Elasticsearch names the index of every hit and document; one that names
	// none looks up "", which no synced table is.
	index, isString := doc["_index"].(string)
	if !isString {
		index = ""
	}
	schema, ok := lookup(index)
	if !ok {
		return nil, &errElasticsearchUnresolvedIndex{index: index}
	}
	return schema, nil
}

func (*elasticsearchMasker) maskResults(
	ctx context.Context,
	stores *store.Store,
	database *store.DatabaseMessage,
	user *store.UserMessage,
	spans []*parserbase.QuerySpan,
	results []*v1pb.QueryResult,
	_ db.QueryContext,
) error {
	policy, err := loadDocumentMaskingPolicy(ctx, stores, user)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	tables, err := loadElasticsearchTables(ctx, stores, policy, database)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return tables.maskResults(spans, results)
}

func (t *elasticsearchTables) maskResults(spans []*parserbase.QuerySpan, results []*v1pb.QueryResult) error {
	if len(t.masked) == 0 {
		return nil
	}
	for i, result := range results {
		if i >= len(spans) {
			continue
		}
		analysis := spans[i].ElasticsearchAnalysis
		if analysis == nil || analysis.API == parserbase.ElasticsearchAPIUnsupported || analysis.API == parserbase.ElasticsearchAPIBlocked {
			continue
		}
		tables, _ := t.resolve(analysis)
		refusal := ""
		for _, schema := range t.maskedSchemas(tables) {
			if refusal = predicateRefusal(spans[i], schema); refusal != "" {
				break
			}
		}
		if refusal == "" {
			err := maskElasticsearchResult(result, analysis, tables, t)
			var unresolved *errElasticsearchUnresolvedIndex
			if errors.As(err, &unresolved) {
				refusal = unresolved.Error()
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
func maskElasticsearchResult(result *v1pb.QueryResult, analysis *parserbase.ElasticsearchAnalysis, tables []string, t *elasticsearchTables) error {
	lookup := t.schemaOf
	semanticTypeToMaskerMap := t.maskers
	for _, row := range result.Rows {
		docIndex := ""
		for colIdx, colName := range result.ColumnNames {
			if colName == "_index" && colIdx < len(row.Values) {
				_ = json.Unmarshal([]byte(row.Values[colIdx].GetStringValue()), &docIndex)
			}
		}
		for colIdx, colName := range result.ColumnNames {
			if colIdx >= len(row.Values) {
				break
			}
			value := row.Values[colIdx].GetStringValue()
			if value == "" {
				continue
			}

			var maskedValue string
			var err error
			switch analysis.API {
			case parserbase.ElasticsearchAPIMaskSearch:
				switch colName {
				case "hits":
					maskedValue, err = maskElasticsearchHitsColumn(value, analysis.SortFields, lookup, semanticTypeToMaskerMap)
				case "responses":
					maskedValue, err = maskElasticsearchMSearchResponses(value, analysis.SortFields, lookup, semanticTypeToMaskerMap)
				default:
					continue
				}
			case parserbase.ElasticsearchAPIMaskGetDoc, parserbase.ElasticsearchAPIMaskExplain:
				if colName != "_source" {
					continue
				}
				schema, ok := lookup(docIndex)
				if !ok {
					return &errElasticsearchUnresolvedIndex{index: docIndex}
				}
				maskedValue, err = maskDocumentString(value, schema, semanticTypeToMaskerMap)
			case parserbase.ElasticsearchAPIMaskGetSource:
				schemas := t.maskedSchemas(tables)
				if len(schemas) == 0 {
					continue
				}
				if len(tables) != 1 {
					return errors.Errorf("a _source read of %s cannot be masked", quoteNames(tables))
				}
				maskedValue, err = maskElasticsearchGetSourceColumn(colName, value, schemas[0], semanticTypeToMaskerMap)
			case parserbase.ElasticsearchAPIMaskMGet:
				if colName != "docs" {
					continue
				}
				maskedValue, err = maskElasticsearchMGetSource(value, lookup, semanticTypeToMaskerMap)
			default:
				continue
			}
			if err != nil {
				return err
			}
			row.Values[colIdx] = &v1pb.RowValue{
				Kind: &v1pb.RowValue_StringValue{
					StringValue: maskedValue,
				},
			}
		}
	}
	return nil
}

// lookupSemanticTypeByDotPath splits a dot-delimited field path and walks the ObjectSchema,
// through the items of arrays, to find the semantic type at the leaf.
func lookupSemanticTypeByDotPath(dotPath string, objectSchema *storepb.ObjectSchema) string {
	_, semanticType := resolvePath(objectSchema, strings.Split(dotPath, "."), true)
	return semanticType
}

// maskElasticsearchHitFields masks the "fields" section of a hit.
// Fields use dot-path keys with array values.
func maskElasticsearchHitFields(hitMap map[string]any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	fieldsVal, ok := hitMap["fields"]
	if !ok {
		return nil
	}
	fieldsMap, ok := fieldsVal.(map[string]any)
	if !ok {
		return nil
	}
	for dotPath, values := range fieldsMap {
		semanticType := lookupSemanticTypeByDotPath(dotPath, objectSchema)
		if semanticType == "" {
			continue
		}
		m, ok := semanticTypeToMasker[semanticType]
		if !ok {
			continue
		}
		arr, ok := values.([]any)
		if !ok {
			continue
		}
		for i, val := range arr {
			masked, err := applyMaskerToData(val, m)
			if err != nil {
				return err
			}
			arr[i] = masked
		}
		fieldsMap[dotPath] = arr
	}
	hitMap["fields"] = fieldsMap
	return nil
}

// maskElasticsearchHitHighlight masks the "highlight" section of a hit.
// Highlight uses dot-path keys with array values (HTML fragment strings).
func maskElasticsearchHitHighlight(hitMap map[string]any, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	highlightVal, ok := hitMap["highlight"]
	if !ok {
		return nil
	}
	highlightMap, ok := highlightVal.(map[string]any)
	if !ok {
		return nil
	}
	for dotPath, values := range highlightMap {
		semanticType := lookupSemanticTypeByDotPath(dotPath, objectSchema)
		if semanticType == "" {
			continue
		}
		m, ok := semanticTypeToMasker[semanticType]
		if !ok {
			continue
		}
		arr, ok := values.([]any)
		if !ok {
			continue
		}
		for i, val := range arr {
			masked, err := applyMaskerToData(val, m)
			if err != nil {
				return err
			}
			arr[i] = masked
		}
		highlightMap[dotPath] = arr
	}
	hitMap["highlight"] = highlightMap
	return nil
}

// maskElasticsearchHitSort masks the "sort" array of a hit based on the sort fields from the request.
// sortFields is the ordered list of field names used in the sort clause (from request analysis).
func maskElasticsearchHitSort(hitMap map[string]any, sortFields []string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	sortVal, ok := hitMap["sort"]
	if !ok {
		return nil
	}
	sortArr, ok := sortVal.([]any)
	if !ok {
		return nil
	}
	for i, val := range sortArr {
		if i >= len(sortFields) {
			break
		}
		fieldName := sortFields[i]
		if fieldName == "" {
			continue
		}
		semanticType := lookupSemanticTypeByDotPath(fieldName, objectSchema)
		if semanticType == "" {
			continue
		}
		m, ok := semanticTypeToMasker[semanticType]
		if !ok {
			continue
		}
		masked, err := applyMaskerToData(val, m)
		if err != nil {
			return err
		}
		sortArr[i] = masked
	}
	hitMap["sort"] = sortArr
	return nil
}

// maskElasticsearchSingleHit masks _source, fields, highlight, sort, and inner_hits for a single hit.
func maskElasticsearchSingleHit(hitMap map[string]any, sortFields []string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	if source, ok := hitMap["_source"].(map[string]any); ok {
		masked, err := walkAndMaskJSONRecursive(source, objectSchema, semanticTypeToMasker)
		if err != nil {
			return err
		}
		hitMap["_source"] = masked
	}
	if err := maskElasticsearchHitFields(hitMap, objectSchema, semanticTypeToMasker); err != nil {
		return err
	}
	if err := maskElasticsearchHitHighlight(hitMap, objectSchema, semanticTypeToMasker); err != nil {
		return err
	}
	if err := maskElasticsearchHitSort(hitMap, sortFields, objectSchema, semanticTypeToMasker); err != nil {
		return err
	}
	return maskElasticsearchHitInnerHits(hitMap, sortFields, objectSchema, semanticTypeToMasker)
}

// maskElasticsearchHitInnerHits masks the inner_hits section of a hit.
// inner_hits.<name>.hits.hits[] has the same structure as outer hits,
// so masking is applied recursively using the same ObjectSchema.
func maskElasticsearchHitInnerHits(hitMap map[string]any, sortFields []string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	innerHitsVal, ok := hitMap["inner_hits"]
	if !ok {
		return nil
	}
	innerHitsMap, ok := innerHitsVal.(map[string]any)
	if !ok {
		return nil
	}
	for name, ihVal := range innerHitsMap {
		if err := maskElasticsearchInnerHitGroup(name, ihVal, sortFields, objectSchema, semanticTypeToMasker); err != nil {
			return err
		}
	}
	return nil
}

// maskElasticsearchInnerHitGroup masks a single named inner_hits group (e.g. inner_hits.comments).
func maskElasticsearchInnerHitGroup(name string, ihVal any, sortFields []string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) error {
	ihObj, ok := ihVal.(map[string]any)
	if !ok {
		return nil
	}
	hitsVal, ok := ihObj["hits"]
	if !ok {
		return nil
	}
	hitsObj, ok := hitsVal.(map[string]any)
	if !ok {
		return nil
	}
	hitsArray, ok := hitsObj["hits"].([]any)
	if !ok {
		return nil
	}
	for i, innerHit := range hitsArray {
		innerHitMap, ok := innerHit.(map[string]any)
		if !ok {
			continue
		}
		if err := maskElasticsearchSingleHit(innerHitMap, sortFields, objectSchema, semanticTypeToMasker); err != nil {
			return errors.Wrapf(err, "failed to mask inner_hits.%s hit %d", name, i)
		}
		hitsArray[i] = innerHitMap
	}
	return nil
}

// maskElasticsearchHitsColumn masks _source, fields, highlight, sort, and inner_hits in each hit
// within a hits column value. The hitsColumnJSON is the JSON string from the "hits" column,
// e.g. {"total":{"value":1},"hits":[{"_source":{...},"fields":{...},"highlight":{...},"sort":[...]}]}.
// sortFields is the ordered list of field names from the request's sort clause.
func maskElasticsearchHitsColumn(hitsColumnJSON string, sortFields []string, lookup elasticsearchIndexLookup, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	var hitsObj map[string]any
	if err := unmarshalKeepingNumbers(hitsColumnJSON, &hitsObj); err != nil {
		return "", errors.Wrap(err, "failed to unmarshal hits column")
	}

	hitsArray, ok := hitsObj["hits"].([]any)
	if !ok {
		return hitsColumnJSON, nil
	}

	if err := maskElasticsearchHits(hitsArray, sortFields, lookup, semanticTypeToMasker); err != nil {
		return "", err
	}
	hitsObj["hits"] = hitsArray

	out, err := json.Marshal(hitsObj)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal masked hits column")
	}
	return string(out), nil
}

// maskElasticsearchGetSourceColumn masks a single field value from a GET _source response.
// In _source responses, each top-level document field becomes a separate column.
// fieldName is the column name (= field name), valueJSON is the marshaled value.
func maskElasticsearchGetSourceColumn(fieldName, valueJSON string, objectSchema *storepb.ObjectSchema, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	childSchema := objectSchema.GetStructKind().GetProperties()[fieldName]
	switch semanticType := objectSchema.GetSemanticType(); {
	case semanticType != "" && !isLevelSemanticType(semanticType):
		// The whole document masks.
		childSchema = objectSchema
	case semanticType != "" && childSchema == nil:
		// The level masks a field the sync has not sampled.
		childSchema = &storepb.ObjectSchema{SemanticType: semanticType}
	default:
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

// maskElasticsearchMGetSource masks _source in each doc within a _mget response.
// The docsColumnJSON is the JSON string from the "docs" column.
func maskElasticsearchMGetSource(docsColumnJSON string, lookup elasticsearchIndexLookup, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	var docs []any
	if err := unmarshalKeepingNumbers(docsColumnJSON, &docs); err != nil {
		return "", errors.Wrap(err, "failed to unmarshal docs column")
	}

	for i, doc := range docs {
		docMap, ok := doc.(map[string]any)
		if !ok {
			continue
		}
		source, ok := docMap["_source"].(map[string]any)
		if !ok {
			continue
		}
		objectSchema, err := hitSchema(docMap, lookup)
		if err != nil {
			return "", err
		}
		masked, err := walkAndMaskJSONRecursive(source, objectSchema, semanticTypeToMasker)
		if err != nil {
			return "", errors.Wrapf(err, "failed to mask _source in doc %d", i)
		}
		docMap["_source"] = masked
	}

	out, err := json.Marshal(docs)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal masked docs column")
	}
	return string(out), nil
}

// maskElasticsearchMSearchResponses masks the "responses" column from a _msearch response.
// Each element in the responses array is a full search response with hits.
func maskElasticsearchMSearchResponses(responsesColumnJSON string, sortFields []string, lookup elasticsearchIndexLookup, semanticTypeToMasker map[string]masker.Masker) (string, error) {
	var responses []any
	if err := unmarshalKeepingNumbers(responsesColumnJSON, &responses); err != nil {
		return "", errors.Wrap(err, "failed to unmarshal responses column")
	}

	for _, resp := range responses {
		respMap, ok := resp.(map[string]any)
		if !ok {
			continue
		}
		if err := maskElasticsearchMSearchSingleResponse(respMap, sortFields, lookup, semanticTypeToMasker); err != nil {
			return "", err
		}
	}

	out, err := json.Marshal(responses)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal masked responses column")
	}
	return string(out), nil
}

// maskElasticsearchMSearchSingleResponse masks the hits in a single _msearch response element.
func maskElasticsearchMSearchSingleResponse(respMap map[string]any, sortFields []string, lookup elasticsearchIndexLookup, semanticTypeToMasker map[string]masker.Masker) error {
	hitsObj, ok := respMap["hits"].(map[string]any)
	if !ok {
		return nil
	}
	hitsArray, ok := hitsObj["hits"].([]any)
	if !ok {
		return nil
	}
	return maskElasticsearchHits(hitsArray, sortFields, lookup, semanticTypeToMasker)
}

// maskElasticsearchHits masks each hit by the schema of the index it names in
// _index, so a search over several indices, an alias or a data stream masks
// every hit by its own table.
func maskElasticsearchHits(hitsArray []any, sortFields []string, lookup elasticsearchIndexLookup, semanticTypeToMasker map[string]masker.Masker) error {
	for i, hit := range hitsArray {
		hitMap, ok := hit.(map[string]any)
		if !ok {
			continue
		}
		objectSchema, err := hitSchema(hitMap, lookup)
		if err != nil {
			return err
		}
		if objectSchema == nil {
			continue
		}
		if err := maskElasticsearchSingleHit(hitMap, sortFields, objectSchema, semanticTypeToMasker); err != nil {
			return errors.Wrapf(err, "failed to mask hit %d", i)
		}
		hitsArray[i] = hitMap
	}
	return nil
}

// checkElasticsearchRequestBlocked returns an error if the request must be blocked
// because masking policies exist on the target index.
func checkElasticsearchRequestBlocked(analysis *parserbase.ElasticsearchAnalysis) error {
	if analysis.API == parserbase.ElasticsearchAPIBlocked {
		return errors.New("this Elasticsearch API is not supported when data masking is configured on the target index")
	}
	if len(analysis.BlockedFeatures) > 0 {
		names := make([]string, 0, len(analysis.BlockedFeatures))
		for _, f := range analysis.BlockedFeatures {
			names = append(names, parserbase.ElasticsearchBlockedFeatureNames[f])
		}
		return errors.Errorf("the following features are not supported when data masking is configured: %s", strings.Join(names, ", "))
	}
	return nil
}

// getDatabaseConfig reads a document database's catalog: its tags and each
// collection's (or index's or container's) object schema and tags.
func getDatabaseConfig(ctx context.Context, stores *store.Store, instanceID, databaseName string) (*storepb.DatabaseConfig, error) {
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
	return dbMetadata.GetConfig(), nil
}

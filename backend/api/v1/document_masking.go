package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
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
	"github.com/bytebase/bytebase/backend/store"
)

type resolvedDocNode struct {
	masker   masker.Masker
	exempt   bool
	children map[string]*resolvedDocNode
	items    *resolvedDocNode
}

type documentCollectionMask struct {
	tableName  string
	collMasker masker.Masker
	fieldTree  *resolvedDocNode
}

// documentMaskerSet holds all resolved field and collection maskers for a
// single document query execution, sharing one per-query SHA-256 salt.
type documentMaskerSet struct {
	maskers     map[string]masker.Masker
	collections map[string]*documentCollectionMask
	nextSeq     int
}

func newDocumentMaskerSet() *documentMaskerSet {
	return &documentMaskerSet{
		maskers:     map[string]masker.Masker{},
		collections: map[string]*documentCollectionMask{},
	}
}

// registerMasker registers a resolved masker under semanticType when unused or
// identical (via Equal), or allocates a unique key when the same semantic type
// resolves to a different masker across collections or rules.
func (s *documentMaskerSet) registerMasker(semanticType string, m masker.Masker) string {
	if existing, ok := s.maskers[semanticType]; !ok || existing.Equal(m) {
		s.maskers[semanticType] = m
		return semanticType
	}
	for {
		s.nextSeq++
		key := fmt.Sprintf("%s#%d", semanticType, s.nextSeq)
		if _, exists := s.maskers[key]; !exists {
			s.maskers[key] = m
			return key
		}
	}
}

func (s *documentMaskerSet) registerCollection(coll *documentCollectionMask) string {
	s.nextSeq++
	key := fmt.Sprintf("__bb_coll_%s#%d", coll.tableName, s.nextSeq)
	s.collections[key] = coll
	return key
}

func (s *documentMaskerSet) maskFunc() document.MaskFunc {
	return func(tag string, value any) (any, bool, error) {
		if coll, ok := s.collections[tag]; ok {
			masked, err := maskCollectionValue(value, coll.fieldTree, coll.collMasker)
			return masked, true, err
		}
		m, ok := s.maskers[tag]
		if !ok {
			return value, false, nil
		}
		masked, err := maskSingleValue(m, value)
		return masked, true, err
	}
}

func maskSingleValue(m masker.Masker, value any) (any, error) {
	switch value.(type) {
	case map[string]any, []any:
		jsonBytes, err := json.Marshal(value)
		if err != nil {
			return nil, errors.Wrap(err, "failed to marshal JSON member")
		}
		value = string(jsonBytes)
	default:
	}
	rowValue, ok := getRowValueFromJSONAtomicMember(value)
	if !ok {
		return nil, errors.Errorf("cannot mask JSON member of type %T", value)
	}
	return getJSONMemberFromRowValue(m.Mask(&masker.MaskData{Data: rowValue})), nil
}

// maskCollectionValue masks a document value-by-value when a coordinate-scoped
// rule matches a collection: tagged fields use their resolved masker, exempt
// fields stay unmasked (while still descending into non-exempt descendants),
// and untagged or unsampled leaf values use collMasker.
func maskCollectionValue(value any, node *resolvedDocNode, collMasker masker.Masker) (any, error) {
	if node != nil && masker.MasksValues(node.masker) {
		return maskSingleValue(node.masker, value)
	}
	effectiveFallback := collMasker
	if node != nil && node.exempt {
		effectiveFallback = masker.NewNoneMasker()
	}
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			var childNode *resolvedDocNode
			if node != nil {
				childNode = node.children[key]
			}
			masked, err := maskCollectionValue(child, childNode, effectiveFallback)
			if err != nil {
				return nil, err
			}
			v[key] = masked
		}
		return v, nil
	case []any:
		var itemNode *resolvedDocNode
		if node != nil {
			itemNode = node.items
		}
		for i, item := range v {
			masked, err := maskCollectionValue(item, itemNode, effectiveFallback)
			if err != nil {
				return nil, err
			}
			v[i] = masked
		}
		return v, nil
	default:
		if !masker.MasksValues(effectiveFallback) {
			return value, nil
		}
		return maskSingleValue(effectiveFallback, value)
	}
}

// newDocumentMasking returns the masking and per-query MaskFunc of a document
// database's statements, nil for an engine whose results are masked by column.
func newDocumentMasking(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	user *store.UserMessage,
	driver db.Driver,
	spans []*omnianalysis.ResolvedSpan,
	container string,
) (document.Masking, document.MaskFunc, error) {
	switch engine {
	case storepb.Engine_COSMOSDB, storepb.Engine_MONGODB, storepb.Engine_ELASTICSEARCH:
	default:
		return nil, nil, nil
	}

	eval, err := NewQueryResultMasker(stores).newEvaluator(ctx)
	if err != nil {
		return nil, nil, err
	}
	maskerSet := newDocumentMaskerSet()
	load := func(name string) (*document.Database, error) {
		return loadDocumentDatabase(ctx, stores, database.InstanceID, name, user, eval, maskerSet)
	}

	switch engine {
	case storepb.Engine_COSMOSDB:
		documents, err := load(database.DatabaseName)
		if err != nil {
			return nil, nil, err
		}
		return cosmosanalysis.NewMasking(spanAnalyses[*cosmosanalysis.QueryAnalysis](spans), documents.Schema(container)), maskerSet.maskFunc(), nil
	case storepb.Engine_MONGODB:
		return mongoanalysis.NewMasking(database.DatabaseName, load).Statements(spanAnalyses[*mongoanalysis.StatementAnalysis](spans)), maskerSet.maskFunc(), nil
	case storepb.Engine_ELASTICSEARCH:
		documents, err := load(database.DatabaseName)
		if err != nil {
			return nil, nil, err
		}
		reader, ok := db.As[esanalysis.MappingReader](driver)
		if !ok {
			return nil, nil, errors.New("the Elasticsearch driver reads no field mappings")
		}
		return esanalysis.NewMasking(documents).Requests(spanAnalyses[*esanalysis.RequestAnalysis](spans), mappingReader{reader}), maskerSet.maskFunc(), nil
	default:
		return nil, nil, nil
	}
}

func spanAnalyses[T any](spans []*omnianalysis.ResolvedSpan) []T {
	analyses := make([]T, len(spans))
	for i, span := range spans {
		if analysis, ok := span.Document.(T); ok {
			analyses[i] = analysis
		}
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

// preExecuteMaskingCheck returns the masking and per-query MaskFunc of a
// document database's statements, nil for another engine, once it covers them.
// A statement that tests a masked value returns its *document.Refusal, the
// statement's answer.
func preExecuteMaskingCheck(
	ctx context.Context,
	stores *store.Store,
	engine storepb.Engine,
	database *store.DatabaseMessage,
	user *store.UserMessage,
	driver db.Driver,
	spans []*omnianalysis.ResolvedSpan,
	container string,
) (document.Masking, document.MaskFunc, error) {
	masking, maskFn, err := newDocumentMasking(ctx, stores, engine, database, user, driver, spans, container)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, err)
	}
	if masking == nil {
		return nil, nil, nil
	}
	return masking, maskFn, checkDocumentMasking(ctx, masking)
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
func maskDocumentResults(masking document.Masking, results []*v1pb.QueryResult, mask document.MaskFunc) error {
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
// policy-evaluated masking schemas of its tables, neither for one that is not
// synced.
func loadDocumentDatabase(
	ctx context.Context,
	stores *store.Store,
	instanceID string,
	databaseName string,
	user *store.UserMessage,
	eval *maskingLevelEvaluator,
	maskerSet *documentMaskerSet,
) (*document.Database, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	dbSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    workspaceID,
		InstanceID:   instanceID,
		DatabaseName: databaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema: %q", databaseName)
	}
	if dbSchema == nil {
		return &document.Database{}, nil
	}

	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:     workspaceID,
		InstanceID:    &instanceID,
		DatabaseNames: []string{databaseName},
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database %q", databaseName)
	}
	var dbMsg *store.DatabaseMessage
	if len(databases) > 0 {
		dbMsg = databases[0]
	} else {
		dbMsg = &store.DatabaseMessage{
			InstanceID:   instanceID,
			DatabaseName: databaseName,
		}
	}

	classificationConfigID := ""
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	if dbMsg.ProjectID != "" {
		projects, err := stores.ListProjects(ctx, &store.FindProjectMessage{
			Workspace:   workspaceID,
			ResourceIDs: []string{dbMsg.ProjectID},
			ShowDeleted: true,
		})
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get project %q", dbMsg.ProjectID)
		}
		if len(projects) > 0 {
			classificationConfigID = projects[0].Setting.DataClassificationConfigId
		}
		policy, err := stores.GetMaskingExemptionPolicyByProject(ctx, workspaceID, dbMsg.ProjectID)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get masking exemption policy for project %q", dbMsg.ProjectID)
		}
		if policy != nil {
			provider := newEmptyMaskingDataProvider()
			provider.policies[dbMsg.ProjectID] = policy
			exemptions = NewQueryResultMasker(stores).exemptionsForPrincipal(ctx, provider, dbMsg.ProjectID, user)
		}
	}

	result := &document.Database{Metadata: dbSchema.GetProto()}
	seenTables := map[string]bool{}
	for _, schema := range dbSchema.GetConfig().GetSchemas() {
		for _, table := range schema.GetTables() {
			seenTables[table.GetName()] = true
			docSchema, err := evaluateDocumentTable(dbMsg, classificationConfigID, table, eval, exemptions, maskerSet)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to evaluate masking for collection %q", table.GetName())
			}
			result.Tables = append(result.Tables, document.Table{Name: table.GetName(), Schema: docSchema})
		}
	}
	// Evaluate synced collections without a TableCatalog entry so coordinate-scoped
	// rules (e.g. resource.table_name == "users") still apply to them.
	for _, schema := range dbSchema.GetProto().GetSchemas() {
		for _, table := range schema.GetTables() {
			if seenTables[table.GetName()] {
				continue
			}
			docSchema, err := evaluateDocumentTable(dbMsg, classificationConfigID, &storepb.TableCatalog{Name: table.GetName()}, eval, exemptions, maskerSet)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to evaluate masking for collection %q", table.GetName())
			}
			if docSchema != nil {
				result.Tables = append(result.Tables, document.Table{Name: table.GetName(), Schema: docSchema})
			}
		}
	}
	return result, nil
}

// evaluateDocumentTable evaluates a Document DB collection and its ObjectSchema
// through the unified masking evaluator. Returns nil when neither a
// collection-level rule nor any tagged field masks for the caller.
func evaluateDocumentTable(
	database *store.DatabaseMessage,
	classificationConfigID string,
	table *storepb.TableCatalog,
	eval *maskingLevelEvaluator,
	exemptions []*storepb.MaskingExemptionPolicy_Exemption,
	maskerSet *documentMaskerSet,
) (*document.Schema, error) {
	collMasker, _, err := eval.evaluateColumnMasking(
		database,
		"",
		table.GetName(),
		"",
		classificationConfigID,
		nil,
		exemptions,
	)
	if err != nil {
		return nil, err
	}
	collMasks := masker.MasksValues(collMasker)

	docSchema, resolvedTree, err := evaluateObjectSchema(
		database,
		classificationConfigID,
		table.GetName(),
		table.GetObjectSchema(),
		eval,
		exemptions,
		maskerSet,
	)
	if err != nil {
		return nil, err
	}

	if collMasks {
		if resolvedTree == nil {
			resolvedTree = &resolvedDocNode{}
		}
		collTag := maskerSet.registerCollection(&documentCollectionMask{
			tableName:  table.GetName(),
			collMasker: collMasker,
			fieldTree:  resolvedTree,
		})
		if docSchema == nil {
			docSchema = &document.Schema{Type: document.Object}
		}
		docSchema.Tag = collTag
		return docSchema, nil
	}

	if !docSchema.Tagged() {
		return nil, nil
	}
	return docSchema, nil
}

func evaluateObjectSchema(
	database *store.DatabaseMessage,
	classificationConfigID string,
	tableName string,
	schema *storepb.ObjectSchema,
	eval *maskingLevelEvaluator,
	exemptions []*storepb.MaskingExemptionPolicy_Exemption,
	maskerSet *documentMaskerSet,
) (*document.Schema, *resolvedDocNode, error) {
	if schema == nil {
		return nil, nil, nil
	}
	converted := &document.Schema{}
	resolved := &resolvedDocNode{}
	switch schema.GetType() {
	case storepb.ObjectSchema_OBJECT:
		converted.Type = document.Object
	case storepb.ObjectSchema_ARRAY:
		converted.Type = document.Array
	default:
	}

	if st := schema.GetSemanticType(); st != "" {
		mk, _, exempted, err := eval.evaluateColumnMaskingDetailed(
			database,
			"",
			tableName,
			"",
			classificationConfigID,
			&storepb.ColumnCatalog{SemanticType: st},
			exemptions,
		)
		if err != nil {
			return nil, nil, err
		}
		if exempted {
			resolved.exempt = true
		} else if masker.MasksValues(mk) {
			converted.Tag = maskerSet.registerMasker(st, mk)
			resolved.masker = mk
		}
	}

	if structKind := schema.GetStructKind(); structKind != nil {
		converted.Properties = map[string]*document.Schema{}
		resolved.children = map[string]*resolvedDocNode{}
		for name, property := range structKind.GetProperties() {
			childDoc, childResolved, err := evaluateObjectSchema(
				database,
				classificationConfigID,
				tableName,
				property,
				eval,
				exemptions,
				maskerSet,
			)
			if err != nil {
				return nil, nil, err
			}
			converted.Properties[name] = childDoc
			resolved.children[name] = childResolved
		}
	}
	if arrayKind := schema.GetArrayKind(); arrayKind != nil {
		itemDoc, itemResolved, err := evaluateObjectSchema(
			database,
			classificationConfigID,
			tableName,
			arrayKind.GetKind(),
			eval,
			exemptions,
			maskerSet,
		)
		if err != nil {
			return nil, nil, err
		}
		converted.Items = itemDoc
		resolved.items = itemResolved
	}
	return converted, resolved, nil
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
		masked, err := maskSingleValue(m, value)
		return masked, true, err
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

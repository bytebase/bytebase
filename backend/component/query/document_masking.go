package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"

	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

type documentMaskingPlan struct {
	masking document.Masking
	maskers *documentMaskerSet
}

type documentMaskerSet struct {
	maskers map[string]masker.Masker
	nextSeq int
}

func newDocumentMaskerSet() *documentMaskerSet {
	return &documentMaskerSet{maskers: map[string]masker.Masker{}}
}

func (s *documentMaskerSet) registerMasker(semanticType string, m masker.Masker) string {
	key := semanticType
	for existing, ok := s.maskers[key]; ok && !existing.Equal(m); existing, ok = s.maskers[key] {
		s.nextSeq++
		key = fmt.Sprintf("%s#%d", semanticType, s.nextSeq)
	}
	s.maskers[key] = m
	return key
}

// masks reports whether a database the request loaded has a field to mask.
func (s *documentMaskerSet) masks() bool {
	return s != nil && len(s.maskers) > 0
}

func (s *documentMaskerSet) maskFunc() document.MaskFunc {
	return func(tag string, value any) (any, bool, error) {
		if tag == document.DerivedTag {
			masked, err := maskSingleValue(masker.NewDefaultFullMasker(), value)
			return masked, true, err
		}
		if m, ok := s.maskers[tag]; ok {
			masked, err := maskSingleValue(m, value)
			return masked, true, err
		}
		return value, false, nil
	}
}

func maskSingleValue(m masker.Masker, value any) (any, error) {
	var rv *v1pb.RowValue
	switch v := value.(type) {
	case nil:
		rv = &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{}}
	case map[string]any, []any:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, errors.Wrap(err, "failed to marshal JSON member")
		}
		rv = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: string(b)}}
	case string:
		rv = &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: v}}
	case float64:
		rv = &v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: v}}
	case json.Number:
		rv = numberRowValue(v)
	case bool:
		rv = &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: v}}
	default:
		return nil, errors.Errorf("cannot mask JSON member of type %T", value)
	}
	switch k := m.Mask(rv).Kind.(type) {
	case *v1pb.RowValue_BoolValue:
		return k.BoolValue, nil
	case *v1pb.RowValue_Int64Value:
		return json.Number(strconv.FormatInt(k.Int64Value, 10)), nil
	case *v1pb.RowValue_Uint64Value:
		return json.Number(strconv.FormatUint(k.Uint64Value, 10)), nil
	case *v1pb.RowValue_DoubleValue:
		return k.DoubleValue, nil
	case *v1pb.RowValue_StringValue:
		return k.StringValue, nil
	default:
		return nil, nil
	}
}

// numberRowValue keeps an integer's exact digits, which a float64 rounds past
// 2^53, so partial masks show and hashes digest the stored value. Integers
// wider than 64 bits and out-of-range literals such as 1e400 keep their text.
func numberRowValue(n json.Number) *v1pb.RowValue {
	text := n.String()
	if !strings.ContainsAny(text, ".eE") {
		if i, err := strconv.ParseInt(text, 10, 64); err == nil {
			return &v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: i}}
		}
		if u, err := strconv.ParseUint(text, 10, 64); err == nil {
			return &v1pb.RowValue{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: u}}
		}
		return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: text}}
	}
	if f, err := n.Float64(); err == nil {
		return &v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: f}}
	}
	return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: text}}
}

func prepareDocumentMasking(ctx context.Context, qm *queryMasker, engine storepb.Engine, database *store.DatabaseMessage, user *store.UserMessage, driver db.Driver, spans []*omnianalysis.ResolvedSpan, container string) (*documentMaskingPlan, *maskingRefusal, error) {
	if !engines.Supports(engine, engines.DocumentMasking) {
		return nil, nil, nil
	}
	docMasker, ok := parser.Capability[omnianalysis.DocumentMasker](engine)
	if !ok {
		return nil, nil, connect.Errorf(connect.CodeInternal, "engine %v offers document masking but omni has no DocumentMasker for it", engine)
	}
	maskerSet := newDocumentMaskerSet()
	req := omnianalysis.DocumentMaskingRequest{
		Spans: spans, Database: database.DatabaseName, Container: container,
		Load: func(name string) (*document.Database, error) {
			return loadDocumentDatabase(ctx, qm, database.InstanceID, name, user, maskerSet)
		},
	}
	if reader, ok := db.As[document.MappingReader](driver); ok {
		req.Mappings = mappingReader{reader}
	}
	dm, err := docMasker.DocumentMasking(req)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if err := checkDocumentMasking(ctx, dm); err != nil {
		var refusal *document.Refusal
		if errors.As(err, &refusal) {
			return nil, &maskingRefusal{message: refusal.Message, reason: v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION}, nil
		}
		return nil, nil, err
	}
	return &documentMaskingPlan{masking: dm, maskers: maskerSet}, nil, nil
}

type mappingReader struct{ document.MappingReader }

func (r mappingReader) FieldMappings(ctx context.Context, tables []string) (document.Mappings, error) {
	mappings, err := r.MappingReader.FieldMappings(ctx, tables)
	if err != nil {
		quoted := make([]string, len(tables))
		for i, table := range tables {
			quoted[i] = strconv.Quote(table)
		}
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "data masking is configured and cannot read the field mappings of %s: %v", strings.Join(quoted, ", "), err).WithCause(err)
	}
	return mappings, nil
}

func checkDocumentMasking(ctx context.Context, masking document.Masking) error {
	err := masking.Check(ctx)
	var refusal *document.Refusal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal) && refusal.Condition:
		return refusal
	case refusal != nil:
		return connect.NewError(connect.CodeInvalidArgument, refusal.Message)
	case connect.CodeOf(err) != connect.CodeUnknown:
		return err
	default:
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
}

// maskResults masks results in place. An error is redacted whenever a database
// the request reads masks a field, since which collection the error quotes is
// unknown.
func (p *documentMaskingPlan) maskResults(results []*v1pb.QueryResult) error {
	maskFn := p.maskers.maskFunc()
	for i, result := range results {
		if result.Error != "" && p.maskers.masks() {
			result.Error, result.DetailedError = maskedQueryErrorMessage, nil
		}
		rows := make([][]string, len(result.Rows))
		for j, row := range result.Rows {
			rows[j] = make([]string, len(row.Values))
			for k, value := range row.Values {
				rows[j][k] = value.GetStringValue()
			}
		}
		err := p.masking.MaskResult(i, result.ColumnNames, rows, maskFn)
		var refusal *document.Refusal
		if errors.As(err, &refusal) {
			result.Error, result.DetailedError, result.Rows, result.RowsCount = refusal.Message, nil, nil, 0
			continue
		}
		if err != nil {
			return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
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

func loadDocumentDatabase(ctx context.Context, qm *queryMasker, instanceID, databaseName string, user *store.UserMessage, maskerSet *documentMaskerSet) (*document.Database, error) {
	if err := qm.preload(ctx, instanceID, []string{databaseName}, user); err != nil {
		return nil, err
	}
	scope := qm.dbs[databaseName]
	if scope == nil || scope.schema == nil {
		return &document.Database{}, nil
	}
	dbMsg := scope.db
	if dbMsg == nil {
		dbMsg = &store.DatabaseMessage{InstanceID: instanceID, DatabaseName: databaseName}
	}
	var classID string
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	if proj := qm.projects[dbMsg.ProjectID]; proj != nil {
		classID, exemptions = proj.classificationID, proj.exemptions
	}
	result := &document.Database{Metadata: scope.schema.GetProto()}
	seen := map[string]bool{}
	for _, s := range slices.Backward(scope.schema.GetConfig().GetSchemas()) {
		for _, t := range slices.Backward(s.GetTables()) {
			if seen[t.GetName()] {
				continue
			}
			seen[t.GetName()] = true
			docSchema, err := evaluateDocumentTable(dbMsg, classID, t, qm.eval, exemptions, maskerSet)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to evaluate masking for collection %q", t.GetName())
			}
			if docSchema != nil {
				result.Tables = append(result.Tables, document.Table{Name: t.GetName(), Schema: docSchema})
			}
		}
	}
	return result, nil
}

var docSchemaTypes = map[storepb.ObjectSchema_Type]document.Type{
	storepb.ObjectSchema_OBJECT: document.Object,
	storepb.ObjectSchema_ARRAY:  document.Array,
}

func evaluateDocumentTable(database *store.DatabaseMessage, classificationID string, table *storepb.TableCatalog, eval *maskingEvaluator, exemptions []*storepb.MaskingExemptionPolicy_Exemption, maskerSet *documentMaskerSet) (*document.Schema, error) {
	var evalNode func(*storepb.ObjectSchema) (*document.Schema, error)
	evalNode = func(schema *storepb.ObjectSchema) (*document.Schema, error) {
		if schema == nil {
			return nil, nil
		}
		node := &document.Schema{Type: docSchemaTypes[schema.GetType()]}
		if st := schema.GetSemanticType(); st != "" {
			mk, _, _, err := eval.evaluate(maskTarget{
				db: database, table: table.GetName(), classificationID: classificationID,
				catalog: &storepb.ColumnCatalog{SemanticType: st}, exemptions: exemptions,
			})
			if err != nil {
				return nil, err
			}
			if masker.MasksValues(mk) {
				node.Tag = maskerSet.registerMasker(st, mk)
			}
		}
		if sk := schema.GetStructKind(); sk != nil {
			if node.Type == document.Other {
				node.Type = document.Object
			}
			if props := sk.GetProperties(); len(props) > 0 {
				node.Properties = make(map[string]*document.Schema, len(props))
				for name, prop := range props {
					child, err := evalNode(prop)
					if err != nil {
						return nil, err
					}
					node.Properties[name] = child
				}
			}
		}
		if ak := schema.GetArrayKind(); ak != nil {
			if node.Type == document.Other {
				node.Type = document.Array
			}
			items, err := evalNode(ak.GetKind())
			if err != nil {
				return nil, err
			}
			node.Items = items
		}
		return node, nil
	}
	docSchema, err := evalNode(table.GetObjectSchema())
	if err != nil {
		return nil, err
	}
	if !docSchema.Tagged() {
		return nil, nil
	}
	return docSchema, nil
}

package query

import (
	"maps"
	"slices"

	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// MaskingCheck tells which columns are masked for people no exemption covers.
type MaskingCheck struct {
	eval *maskingEvaluator
}

// NewMaskingCheck returns a check under the given rules and settings, with the
// built-in semantic types added.
func NewMaskingCheck(rules *storepb.MaskingRulePolicy, classification *storepb.DataClassificationSetting, semanticTypes *storepb.SemanticTypeSetting) *MaskingCheck {
	merged := &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(semanticTypes.GetTypes())}
	return &MaskingCheck{eval: newMaskingEvaluator(rules, classification, merged)}
}

// MaskedColumns returns the masked columns of a database, or the masked fields
// of a document database, each by its path. classificationID is the
// classification the database's project uses.
func (c *MaskingCheck) MaskedColumns(database *store.DatabaseMessage, classificationID string, metadata *store.DatabaseMetadata) (map[string]bool, error) {
	masked := map[string]bool{}
	add := func(path string, target maskTarget) error {
		target.db, target.classificationID = database, classificationID
		mk, _, _, err := c.eval.evaluate(target)
		if err == nil && masker.MasksValues(mk) {
			masked[path] = true
		}
		return err
	}
	if engines.Supports(database.Engine, engines.DocumentMasking) {
		for _, schema := range metadata.GetConfig().GetSchemas() {
			for _, table := range schema.GetTables() {
				if err := addFields(table.GetName(), table.GetObjectSchema(), func(path, semanticType string) error {
					return add(path, maskTarget{table: table.GetName(), catalog: &storepb.ColumnCatalog{SemanticType: semanticType}})
				}); err != nil {
					return nil, err
				}
			}
		}
		return masked, nil
	}
	for _, schema := range metadata.GetProto().GetSchemas() {
		for _, table := range schema.GetTables() {
			for _, column := range table.GetColumns() {
				_, catalog := metadata.Column(schema.GetName(), table.GetName(), column.GetName())
				target := maskTarget{schema: schema.GetName(), table: table.GetName(), column: column.GetName(), catalog: catalog}
				if err := add(schema.GetName()+"\n"+table.GetName()+"\n"+column.GetName(), target); err != nil {
					return nil, err
				}
			}
		}
	}
	return masked, nil
}

// addFields visits every field of an object schema that has a semantic type.
func addFields(path string, schema *storepb.ObjectSchema, visit func(path, semanticType string) error) error {
	if schema == nil {
		return nil
	}
	if semanticType := schema.GetSemanticType(); semanticType != "" {
		if err := visit(path, semanticType); err != nil {
			return err
		}
	}
	properties := schema.GetStructKind().GetProperties()
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		if err := addFields(path+"\n"+name, properties[name], visit); err != nil {
			return err
		}
	}
	return addFields(path+"\n[]", schema.GetArrayKind().GetKind(), visit)
}

package v1

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// maskingEvaluator decides how a workspace masks one column or document node:
// the caller's masking exemptions first, then the masking rules in order.
// It compiles each CEL condition once, so one evaluator serves a whole query.
type maskingEvaluator struct {
	rules         []*compiledMaskingRule
	semanticTypes map[string]*storepb.CatalogTagSetting_SemanticType

	mu                sync.Mutex
	exemptionPrograms map[string]cel.Program
}

type compiledMaskingRule struct {
	rule    *storepb.MaskingRulePolicy_MaskingRule
	program cel.Program
	masker  masker.Masker
}

// maskingTarget is what masking evaluates: a column, or a tagged document node
// whose column is empty.
type maskingTarget struct {
	database     *store.DatabaseMessage
	schema       string
	table        string
	column       string
	semanticType string
	level        int32
}

// MaskingEvaluation is why a column is masked.
type MaskingEvaluation struct {
	SemanticTypeID    string
	SemanticTypeTitle string
	SemanticTypeIcon  string
	MaskingRuleID     string
	Algorithm         string
	Context           string
	Level             int32
}

var (
	maskingRuleEnv = sync.OnceValues(func() (*cel.Env, error) {
		return cel.NewEnv(common.MaskingRulePolicyCELAttributes...)
	})
	maskingExemptionEnv = sync.OnceValues(func() (*cel.Env, error) {
		return cel.NewEnv(common.MaskingExemptionPolicyCELAttributes...)
	})
)

// loadMaskingEvaluator reads the workspace's masking rules and catalog tags.
func loadMaskingEvaluator(ctx context.Context, stores *store.Store) (*maskingEvaluator, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	policy, err := stores.GetMaskingRulePolicy(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find masking rule policy")
	}
	tags, err := stores.GetCatalogTagSetting(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find catalog tag setting")
	}
	return newMaskingEvaluator(policy, tags)
}

func newMaskingEvaluator(policy *storepb.MaskingRulePolicy, tags *storepb.CatalogTagSetting) (*maskingEvaluator, error) {
	env, err := maskingRuleEnv()
	if err != nil {
		return nil, errors.Wrap(err, "failed to create CEL environment for masking rules")
	}
	m := &maskingEvaluator{
		semanticTypes:     make(map[string]*storepb.CatalogTagSetting_SemanticType),
		exemptionPrograms: make(map[string]cel.Program),
	}
	for _, semanticType := range masker.WithBuiltinSemanticTypes(tags.GetSemanticTypes()) {
		m.semanticTypes[semanticType.GetId()] = semanticType
	}
	for _, rule := range policy.GetRules() {
		compiled := &compiledMaskingRule{rule: rule}
		if expression := rule.GetCondition().GetExpression(); expression != "" {
			ast, issues := env.Compile(expression)
			if issues != nil && issues.Err() != nil {
				return nil, errors.Wrapf(issues.Err(), "failed to compile masking rule %q", rule.GetId())
			}
			program, err := env.Program(ast)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to build masking rule %q", rule.GetId())
			}
			compiled.program = program
		}
		mk, err := masker.ForAlgorithm(rule.GetAlgorithm())
		if err != nil {
			// UpdatePolicy rejects such a rule, so this is a damaged payload; masking
			// everything it matches keeps it from leaking data.
			mk = masker.NewDefaultFullMasker()
		}
		compiled.masker = mk
		m.rules = append(m.rules, compiled)
	}
	return m, nil
}

// evaluate returns the masker for target and the reason for it. A target that
// no rule masks, or that an exemption covers, gets a NoneMasker and no reason.
func (m *maskingEvaluator) evaluate(target maskingTarget, exemptions []*storepb.MaskingExemptionPolicy_Exemption) (masker.Masker, *MaskingEvaluation, error) {
	rule, err := m.matchRule(target)
	if err != nil {
		return nil, nil, err
	}
	if rule == nil || !masker.MasksValues(rule.masker) {
		return masker.NewNoneMasker(), nil, nil
	}
	exempted, err := m.matchExemption(target, exemptions)
	if err != nil {
		return nil, nil, err
	}
	if exempted {
		return masker.NewNoneMasker(), nil, nil
	}

	ruleTitle := rule.rule.GetCondition().GetTitle()
	if ruleTitle == "" {
		ruleTitle = rule.rule.GetId()
	}
	evaluation := &MaskingEvaluation{
		SemanticTypeID: target.semanticType,
		MaskingRuleID:  rule.rule.GetId(),
		Algorithm:      masker.AlgorithmName(rule.rule.GetAlgorithm()),
		Context:        fmt.Sprintf("Global masking rule: %s", ruleTitle),
		Level:          target.level,
	}
	if semanticType := m.semanticTypes[target.semanticType]; semanticType != nil {
		evaluation.SemanticTypeTitle = semanticType.GetTitle()
		evaluation.SemanticTypeIcon = semanticType.GetIcon()
	}
	return rule.masker, evaluation, nil
}

func (m *maskingEvaluator) matchRule(target maskingTarget) (*compiledMaskingRule, error) {
	environmentID := ""
	if target.database.EffectiveEnvironmentID != nil {
		environmentID = *target.database.EffectiveEnvironmentID
	}
	attributes := map[string]any{
		common.CELAttributeResourceEnvironmentID:       environmentID,
		common.CELAttributeResourceProjectID:           target.database.ProjectID,
		common.CELAttributeResourceInstanceID:          target.database.InstanceID,
		common.CELAttributeResourceDatabaseName:        target.database.DatabaseName,
		common.CELAttributeResourceSchemaName:          target.schema,
		common.CELAttributeResourceTableName:           target.table,
		common.CELAttributeResourceColumnName:          target.column,
		common.CELAttributeResourceTagSemanticType:     target.semanticType,
		common.CELAttributeResourceTagLevel:            int64(target.level),
		common.CELAttributeResourceClassificationLevel: int64(target.level),
	}
	for _, rule := range m.rules {
		if rule.program == nil {
			return rule, nil
		}
		pass, err := evalBool(rule.program, attributes)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to evaluate masking rule %q", rule.rule.GetId())
		}
		if pass {
			return rule, nil
		}
	}
	return nil, nil
}

func (m *maskingEvaluator) matchExemption(target maskingTarget, exemptions []*storepb.MaskingExemptionPolicy_Exemption) (bool, error) {
	if len(exemptions) == 0 {
		return false, nil
	}
	attributes := map[string]any{
		common.CELAttributeResourceInstanceID:          target.database.InstanceID,
		common.CELAttributeResourceDatabaseName:        target.database.DatabaseName,
		common.CELAttributeResourceSchemaName:          target.schema,
		common.CELAttributeResourceTableName:           target.table,
		common.CELAttributeResourceColumnName:          target.column,
		common.CELAttributeResourceTagSemanticType:     target.semanticType,
		common.CELAttributeResourceTagLevel:            int64(target.level),
		common.CELAttributeResourceClassificationLevel: int64(target.level),
		common.CELAttributeRequestTime:                 time.Now(),
	}
	for _, exemption := range exemptions {
		expression := exemption.GetCondition().GetExpression()
		if expression == "" {
			return true, nil
		}
		program, err := m.exemptionProgram(expression)
		if err != nil {
			return false, err
		}
		pass, err := evalBool(program, attributes)
		if err != nil {
			return false, errors.Wrap(err, "failed to evaluate masking exemption condition")
		}
		if pass {
			return true, nil
		}
	}
	return false, nil
}

func (m *maskingEvaluator) exemptionProgram(expression string) (cel.Program, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if program, ok := m.exemptionPrograms[expression]; ok {
		return program, nil
	}
	env, err := maskingExemptionEnv()
	if err != nil {
		return nil, errors.Wrap(err, "failed to create CEL environment for masking exemptions")
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, errors.Wrap(issues.Err(), "failed to compile masking exemption condition")
	}
	program, err := env.Program(ast)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build masking exemption condition")
	}
	m.exemptionPrograms[expression] = program
	return program, nil
}

func evalBool(program cel.Program, attributes map[string]any) (bool, error) {
	out, _, err := program.Eval(attributes)
	if err != nil {
		return false, err
	}
	val, err := out.ConvertToNative(reflect.TypeFor[bool]())
	if err != nil {
		return false, errors.Wrap(err, "expect bool result")
	}
	boolVal, ok := val.(bool)
	if !ok {
		return false, errors.New("expect bool result")
	}
	return boolVal, nil
}

// documentMaskers returns the masker of each semantic type in a document
// collection's (or index's) object schema that masks for the holder of
// exemptions, at the collection's effective level. A semantic type the rules
// leave unmasked is absent, so callers treat the map's keys as the
// collection's masked semantic types.
func (m *maskingEvaluator) documentMaskers(database *store.DatabaseMessage, table string, level int32, objectSchema *storepb.ObjectSchema, exemptions []*storepb.MaskingExemptionPolicy_Exemption) (map[string]masker.Masker, error) {
	result := make(map[string]masker.Masker)
	for semanticType := range objectSchemaSemanticTypes(objectSchema) {
		mk, _, err := m.evaluate(maskingTarget{
			database:     database,
			table:        table,
			semanticType: semanticType,
			level:        level,
		}, exemptions)
		if err != nil {
			return nil, err
		}
		if masker.MasksValues(mk) {
			result[semanticType] = mk
		}
	}
	return result, nil
}

// documentLevelMasker returns the masker of a document collection's untagged
// values when its effective level selects a rule that masks them for the
// holder of exemptions, or nil. A rule that untagged values match at level 0
// too, such as one on the collection name alone, masks only tagged nodes, as
// it does without a level.
func (m *maskingEvaluator) documentLevelMasker(database *store.DatabaseMessage, table string, level int32, exemptions []*storepb.MaskingExemptionPolicy_Exemption) (masker.Masker, error) {
	if level <= 0 {
		return nil, nil
	}
	target := maskingTarget{database: database, table: table, level: level}
	rule, err := m.matchRule(target)
	if err != nil || rule == nil || !masker.MasksValues(rule.masker) {
		return nil, err
	}
	unleveled, err := m.matchRule(maskingTarget{database: database, table: table})
	if err != nil || unleveled == rule {
		return nil, err
	}
	exempted, err := m.matchExemption(target, exemptions)
	if err != nil || exempted {
		return nil, err
	}
	return rule.masker, nil
}

// objectSchemaSemanticTypes returns the distinct semantic types tagged in an
// object schema.
func objectSchemaSemanticTypes(objectSchema *storepb.ObjectSchema) map[string]bool {
	result := make(map[string]bool)
	var walk func(*storepb.ObjectSchema)
	walk = func(node *storepb.ObjectSchema) {
		if node == nil {
			return
		}
		if node.GetSemanticType() != "" {
			result[node.GetSemanticType()] = true
		}
		for _, child := range node.GetStructKind().GetProperties() {
			walk(child)
		}
		walk(node.GetArrayKind().GetKind())
	}
	walk(objectSchema)
	return result
}

// columnTags resolves the built-in tags masking reads for a column:
// "bb.semantic_type" from the column alone, and "bb.level" as the highest level
// on the column, its table, its schema, or its database.
func columnTags(dbSchema *model.DatabaseMetadata, schemaName, tableName, columnName string) (semanticType string, level int32) {
	if dbSchema == nil {
		return "", 0
	}
	level = tagLevel(dbSchema.GetConfig().GetTags())
	schema := dbSchema.GetSchemaMetadata(schemaName)
	if schema == nil {
		return "", level
	}
	level = max(level, tagLevel(schema.GetCatalog().GetTags()))
	table := schema.GetTable(tableName)
	if table == nil {
		return "", level
	}
	level = max(level, tagLevel(table.GetCatalog().GetTags()))
	column := table.GetColumn(columnName)
	if column == nil {
		return "", level
	}
	tags := column.GetCatalog().GetTags()
	return tags[masker.SemanticTypeTagKey].GetStringValue(), max(level, tagLevel(tags))
}

func tagLevel(tags map[string]*storepb.TagValue) int32 {
	return tags[masker.LevelTagKey].GetIntValue()
}

func evaluateQueryExportPolicyCondition(expression string, attributes map[string]any) (bool, error) {
	if expression == "" {
		return true, nil
	}
	env, err := cel.NewEnv(common.IAMPolicyConditionCELAttributes...)
	if err != nil {
		return false, err
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return false, issues.Err()
	}
	prg, err := env.Program(ast)
	if err != nil {
		return false, err
	}
	return evalBool(prg, attributes)
}

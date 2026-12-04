package query

import (
	"fmt"
	"reflect"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

type compiledMaskingRule struct {
	rule    *storepb.MaskingRulePolicy_MaskingRule
	program cel.Program
	err     error
}

type compiledMaskingExemption struct {
	program cel.Program
	err     error
}

type maskingLevelEvaluator struct {
	maskingRules            []*storepb.MaskingRulePolicy_MaskingRule
	compiledRules           []compiledMaskingRule
	ruleEnv                 *cel.Env
	ruleEnvErr              error
	exemptionEnv            *cel.Env
	exemptionEnvErr         error
	compiledExemptions      map[*storepb.MaskingExemptionPolicy_Exemption]compiledMaskingExemption
	dataClassificationIDMap map[string]*storepb.DataClassificationSetting_DataClassificationConfig
	semanticTypesMap        map[string]*storepb.SemanticTypeSetting_SemanticType
	querySalt               []byte
	querySaltErr            error
}

// MaskingEvaluation contains the result of masking evaluation including the reason.
type MaskingEvaluation struct {
	SemanticTypeID      string
	SemanticTypeTitle   string
	SemanticTypeIcon    string
	MaskingRuleID       string
	Algorithm           string
	Context             string
	ClassificationLevel int32
}

func newEmptyMaskingLevelEvaluator() *maskingLevelEvaluator {
	ruleEnv, ruleEnvErr := cel.NewEnv(common.MaskingRulePolicyCELAttributes...)
	exemptionEnv, exemptionEnvErr := cel.NewEnv(common.MaskingExemptionPolicyCELAttributes...)
	querySalt, querySaltErr := masker.NewQuerySalt()
	return &maskingLevelEvaluator{
		ruleEnv:                 ruleEnv,
		ruleEnvErr:              ruleEnvErr,
		exemptionEnv:            exemptionEnv,
		exemptionEnvErr:         exemptionEnvErr,
		compiledExemptions:      make(map[*storepb.MaskingExemptionPolicy_Exemption]compiledMaskingExemption),
		dataClassificationIDMap: make(map[string]*storepb.DataClassificationSetting_DataClassificationConfig),
		semanticTypesMap:        make(map[string]*storepb.SemanticTypeSetting_SemanticType),
		querySalt:               querySalt,
		querySaltErr:            querySaltErr,
	}
}

func (m *maskingLevelEvaluator) withMaskingRulePolicy(maskingRulePolicy *storepb.MaskingRulePolicy) *maskingLevelEvaluator {
	if maskingRulePolicy == nil {
		return m
	}

	m.maskingRules = make([]*storepb.MaskingRulePolicy_MaskingRule, 0, len(maskingRulePolicy.Rules))
	m.maskingRules = append(m.maskingRules, maskingRulePolicy.Rules...)

	// Compile each rule condition once per query rather than per column.
	m.compiledRules = make([]compiledMaskingRule, 0, len(m.maskingRules))
	for _, rule := range m.maskingRules {
		compiled := compiledMaskingRule{rule: rule}
		expression := rule.GetCondition().GetExpression()
		if expression != "" {
			if m.ruleEnvErr != nil {
				compiled.err = errors.Wrap(m.ruleEnvErr, "failed to create CEL environment for masking rule policy")
			} else {
				ast, issues := m.ruleEnv.Compile(expression)
				if issues != nil && issues.Err() != nil {
					compiled.err = errors.Wrap(issues.Err(), "failed to get the ast of CEL program for masking rule")
				} else {
					prg, err := m.ruleEnv.Program(ast)
					if err != nil {
						compiled.err = errors.Wrap(err, "failed to create CEL program for masking rule")
					} else {
						compiled.program = prg
					}
				}
			}
		}
		m.compiledRules = append(m.compiledRules, compiled)
	}

	return m
}

func (m *maskingLevelEvaluator) withDataClassificationSetting(dataClassification *storepb.DataClassificationSetting) *maskingLevelEvaluator {
	if dataClassification == nil {
		return m
	}
	for _, dataClassificationConfig := range dataClassification.Configs {
		m.dataClassificationIDMap[dataClassificationConfig.Id] = dataClassificationConfig
	}
	return m
}

func (m *maskingLevelEvaluator) withSemanticTypeSetting(semanticTypeSetting *storepb.SemanticTypeSetting) *maskingLevelEvaluator {
	if semanticTypeSetting == nil {
		return m
	}
	for _, semanticType := range semanticTypeSetting.Types {
		m.semanticTypesMap[semanticType.Id] = semanticType
	}
	return m
}

func (m *maskingLevelEvaluator) getDataClassificationConfig(classificationID string) *storepb.DataClassificationSetting_DataClassificationConfig {
	return m.dataClassificationIDMap[classificationID]
}

// evaluateColumnMasking evaluates masking for a column (or Document DB collection/field)
// in v1.1 order:
//  1. Resolve attributes (semantic_type and column-level classification_level).
//  2. Project MaskingExemptionPolicy -> unmask on match.
//  3. Workspace MaskingRulePolicy top-to-bottom (algorithm rule, legacy semantic_type rule,
//     or legacy empty-both fall-through).
//  4. Legacy fallback to column semantic_type's embedded algorithm (or bb.default / bb.default-partial).
func (m *maskingLevelEvaluator) evaluateColumnMasking(
	databaseMessage *store.DatabaseMessage,
	schemaName, tableName, columnName,
	databaseProjectDataClassificationID string,
	columnConfig *storepb.ColumnCatalog,
	filteredMaskingExemptions []*storepb.MaskingExemptionPolicy_Exemption,
) (masker.Masker, *MaskingEvaluation, error) {
	mk, eval, _, err := m.evaluateColumnMaskingDetailed(
		databaseMessage,
		schemaName,
		tableName,
		columnName,
		databaseProjectDataClassificationID,
		columnConfig,
		filteredMaskingExemptions,
	)
	return mk, eval, err
}

func (m *maskingLevelEvaluator) evaluateColumnMaskingDetailed(
	databaseMessage *store.DatabaseMessage,
	schemaName, tableName, columnName,
	databaseProjectDataClassificationID string,
	columnConfig *storepb.ColumnCatalog,
	filteredMaskingExemptions []*storepb.MaskingExemptionPolicy_Exemption,
) (masker.Masker, *MaskingEvaluation, bool, error) {
	if m.querySaltErr != nil {
		return nil, nil, false, errors.Wrap(m.querySaltErr, "failed to generate per-query masking salt")
	}

	dataClassificationConfig := m.getDataClassificationConfig(databaseProjectDataClassificationID)
	semanticTypeID := columnConfig.GetSemanticType()
	colSemanticType := m.semanticTypesMap[semanticTypeID]
	classificationLevel := resolveClassificationLevel(columnConfig, dataClassificationConfig)

	// Step 2b: Project MaskingExemptionPolicy runs before Workspace MaskingRulePolicy.
	exempted, err := m.evaluateExemptionOfColumn(databaseMessage, schemaName, tableName, columnName, semanticTypeID, classificationLevel, filteredMaskingExemptions)
	if err != nil {
		return nil, nil, false, err
	}
	if exempted {
		return masker.NewNoneMasker(), nil, true, nil
	}

	// Step 2c: Workspace MaskingRulePolicy top-to-bottom.
	envID := ""
	if databaseMessage != nil && databaseMessage.EffectiveEnvironmentID != nil {
		envID = *databaseMessage.EffectiveEnvironmentID
	}
	ruleAttributes := map[string]any{
		common.CELAttributeResourceEnvironmentID:       envID,
		common.CELAttributeResourceProjectID:           databaseMessage.ProjectID,
		common.CELAttributeResourceInstanceID:          databaseMessage.InstanceID,
		common.CELAttributeResourceDatabaseName:        databaseMessage.DatabaseName,
		common.CELAttributeResourceSchemaName:          schemaName,
		common.CELAttributeResourceTableName:           tableName,
		common.CELAttributeResourceColumnName:          columnName,
		common.CELAttributeResourceSemanticType:        semanticTypeID,
		common.CELAttributeResourceClassificationLevel: int64(classificationLevel),
	}

	for _, compiled := range m.compiledRules {
		pass, err := evalCompiledProgram(compiled.program, compiled.err, ruleAttributes, "masking rule")
		if err != nil {
			return nil, nil, false, errors.Wrap(err, "failed to evaluate masking rule policy condition")
		}
		if !pass {
			continue
		}

		rule := compiled.rule
		ruleTitle := rule.GetCondition().GetTitle()
		if ruleTitle == "" {
			ruleTitle = rule.GetId()
		}
		ruleContext := fmt.Sprintf("Global masking rule: %s", ruleTitle)

		// v1.1 rule with algorithm set.
		if alg := rule.GetAlgorithm(); alg != nil && alg.GetMask() != nil {
			mk, err := masker.ForAlgorithm(alg, m.querySalt)
			if err != nil {
				return nil, nil, false, errors.Wrapf(err, "failed to create masker for rule %q", rule.GetId())
			}
			if !masker.MasksValues(mk) {
				return masker.NewNoneMasker(), nil, false, nil
			}
			return mk, &MaskingEvaluation{
				SemanticTypeID:      semanticTypeID,
				SemanticTypeTitle:   colSemanticType.GetTitle(),
				SemanticTypeIcon:    colSemanticType.GetIcon(),
				MaskingRuleID:       rule.GetId(),
				Algorithm:           masker.AlgorithmName(alg),
				Context:             ruleContext,
				ClassificationLevel: classificationLevel,
			}, false, nil
		}

		// Legacy rule with semantic_type set.
		if ruleSTID := rule.GetSemanticType(); ruleSTID != "" { //nolint:staticcheck // backward compatibility for legacy semantic_type rules
			ruleST, ok := m.semanticTypesMap[ruleSTID]
			if !ok || ruleST == nil {
				return masker.NewNoneMasker(), nil, false, nil
			}
			mk, err := masker.ForSemanticTypeWithSalt(ruleST, m.querySalt)
			if err != nil {
				return nil, nil, false, errors.Wrapf(err, "failed to create masker for semantic type %q", ruleSTID)
			}
			if !masker.MasksValues(mk) {
				return masker.NewNoneMasker(), nil, false, nil
			}
			// Preserve the column's own semantic type metadata when present.
			reasonSTID := semanticTypeID
			reasonSTTitle := colSemanticType.GetTitle()
			reasonSTIcon := colSemanticType.GetIcon()
			if reasonSTID == "" {
				reasonSTID = ruleST.GetId()
				reasonSTTitle = ruleST.GetTitle()
				reasonSTIcon = ruleST.GetIcon()
			}
			return mk, &MaskingEvaluation{
				SemanticTypeID:      reasonSTID,
				SemanticTypeTitle:   reasonSTTitle,
				SemanticTypeIcon:    reasonSTIcon,
				MaskingRuleID:       rule.GetId(),
				Algorithm:           masker.AlgorithmName(ruleST.GetAlgorithm()),
				Context:             ruleContext,
				ClassificationLevel: classificationLevel,
			}, false, nil
		}

		// Legacy empty-both rule falls through to step 2d (column-level legacy fallback).
		break
	}

	// Step 2d: Legacy fallback — column semantic type with an embedded algorithm
	// (or legacy bb.default / bb.default-partial).
	if semanticTypeID != "" && colSemanticType != nil {
		mk, err := masker.ForSemanticTypeWithSalt(colSemanticType, m.querySalt)
		if err != nil {
			return nil, nil, false, errors.Wrapf(err, "failed to create masker for semantic type %q", semanticTypeID)
		}
		if masker.MasksValues(mk) {
			var colContext string
			if schemaName != "" {
				colContext = fmt.Sprintf("Column-level semantic type: %s.%s.%s.%s.%s", databaseMessage.InstanceID, databaseMessage.DatabaseName, schemaName, tableName, columnName)
			} else {
				colContext = fmt.Sprintf("Column-level semantic type: %s.%s.%s.%s", databaseMessage.InstanceID, databaseMessage.DatabaseName, tableName, columnName)
			}
			return mk, &MaskingEvaluation{
				SemanticTypeID:      semanticTypeID,
				SemanticTypeTitle:   colSemanticType.GetTitle(),
				SemanticTypeIcon:    colSemanticType.GetIcon(),
				Algorithm:           masker.AlgorithmName(colSemanticType.GetAlgorithm()),
				Context:             colContext,
				ClassificationLevel: classificationLevel,
			}, false, nil
		}
	}

	return masker.NewNoneMasker(), nil, false, nil
}

func (m *maskingLevelEvaluator) compileExemption(exemption *storepb.MaskingExemptionPolicy_Exemption) compiledMaskingExemption {
	if cached, ok := m.compiledExemptions[exemption]; ok {
		return cached
	}
	compiled := compiledMaskingExemption{}
	expression := exemption.GetCondition().GetExpression()
	if expression != "" {
		if m.exemptionEnvErr != nil {
			compiled.err = errors.Wrap(m.exemptionEnvErr, "failed to create CEL environment for masking exemption policy")
		} else {
			ast, issues := m.exemptionEnv.Compile(expression)
			if issues != nil && issues.Err() != nil {
				compiled.err = errors.Wrap(issues.Err(), "failed to get the ast of CEL program for masking exemption policy")
			} else {
				prg, err := m.exemptionEnv.Program(ast)
				if err != nil {
					compiled.err = errors.Wrap(err, "failed to create CEL program for masking exemption policy")
				} else {
					compiled.program = prg
				}
			}
		}
	}
	m.compiledExemptions[exemption] = compiled
	return compiled
}

func (m *maskingLevelEvaluator) evaluateExemptionOfColumn(
	databaseMessage *store.DatabaseMessage,
	schemaName, tableName, columnName, semanticTypeID string,
	classificationLevel int32,
	filteredMaskingExemptions []*storepb.MaskingExemptionPolicy_Exemption,
) (bool, error) {
	if len(filteredMaskingExemptions) == 0 {
		return false, nil
	}
	now := time.Now()
	attributes := map[string]any{
		common.CELAttributeResourceInstanceID:          databaseMessage.InstanceID,
		common.CELAttributeResourceDatabaseName:        databaseMessage.DatabaseName,
		common.CELAttributeResourceSchemaName:          schemaName,
		common.CELAttributeResourceTableName:           tableName,
		common.CELAttributeResourceColumnName:          columnName,
		common.CELAttributeResourceSemanticType:        semanticTypeID,
		common.CELAttributeResourceClassificationLevel: int64(classificationLevel),
		common.CELAttributeRequestTime:                 now,
	}
	for _, exemption := range filteredMaskingExemptions {
		compiled := m.compileExemption(exemption)
		pass, err := evalCompiledProgram(compiled.program, compiled.err, attributes, "masking exemption policy")
		if err != nil {
			return false, errors.Wrap(err, "failed to evaluate masking exemption policy condition")
		}
		if pass {
			return true, nil
		}
	}
	return false, nil
}

func evaluateExemptionOfColumn(databaseMessage *store.DatabaseMessage, schemaName, tableName, columnName string, classificationLevel int32, filteredMaskingExemptions []*storepb.MaskingExemptionPolicy_Exemption) (bool, error) {
	return newEmptyMaskingLevelEvaluator().evaluateExemptionOfColumn(databaseMessage, schemaName, tableName, columnName, "", classificationLevel, filteredMaskingExemptions)
}

// resolveClassificationLevel resolves resource.classification_level strictly
// from ColumnCatalog.classification (0 when unset or referencing a level-less
// parent category).
func resolveClassificationLevel(
	columnCatalog *storepb.ColumnCatalog,
	classificationConfig *storepb.DataClassificationSetting_DataClassificationConfig,
) int32 {
	if level, ok := lookupClassificationLevel(columnCatalog.GetClassification(), classificationConfig); ok {
		return level
	}
	return 0
}

func lookupClassificationLevel(
	classificationID string,
	classificationConfig *storepb.DataClassificationSetting_DataClassificationConfig,
) (int32, bool) {
	if classificationID == "" || classificationConfig == nil {
		return 0, false
	}
	classification, ok := classificationConfig.Classification[classificationID]
	if !ok || classification == nil || classification.Level == nil {
		return 0, false
	}
	return *classification.Level, true
}

func evalCompiledProgram(prg cel.Program, compileErr error, attributes map[string]any, kind string) (bool, error) {
	if compileErr != nil {
		return false, compileErr
	}
	// nil program corresponds to an empty expression, which matches everything.
	if prg == nil {
		return true, nil
	}
	out, _, err := prg.Eval(attributes)
	if err != nil {
		return false, errors.Wrapf(err, "failed to eval CEL program for %s", kind)
	}
	val, err := out.ConvertToNative(reflect.TypeFor[bool]())
	if err != nil {
		return false, errors.Wrapf(err, "expect bool result for %s", kind)
	}
	boolVar, ok := val.(bool)
	if !ok {
		return false, errors.Wrapf(err, "expect bool result for %s", kind)
	}
	return boolVar, nil
}

// EvaluateQueryExportPolicyCondition evaluates a query and export policy
// condition against attributes.
func EvaluateQueryExportPolicyCondition(expression string, attributes map[string]any) (bool, error) {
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

	out, _, err := prg.Eval(attributes)
	if err != nil {
		return false, err
	}
	val, err := out.ConvertToNative(reflect.TypeFor[bool]())
	if err != nil {
		return false, errors.Wrap(err, "expect bool result")
	}
	boolVal, ok := val.(bool)
	if !ok {
		return false, errors.Wrap(err, "failed to convert to bool")
	}
	return boolVal, nil
}

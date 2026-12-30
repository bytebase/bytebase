package query

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

type compiledCEL struct {
	prg cel.Program
	err error
}

type compiledMaskingRule struct {
	rule *storepb.MaskingRulePolicy_MaskingRule
	compiledCEL
}

type maskTarget struct {
	db                                      *store.DatabaseMessage
	schema, table, column, classificationID string
	catalog                                 *storepb.ColumnCatalog
	exemptions                              []*storepb.MaskingExemptionPolicy_Exemption
}

type maskingEvaluator struct {
	rules           []compiledMaskingRule
	exemptions      map[string]compiledCEL
	classifications map[string]*storepb.DataClassificationSetting_DataClassificationConfig
	semanticTypes   map[string]*storepb.SemanticTypeSetting_SemanticType
	querySalt       []byte
	querySaltErr    error
	evalTime        time.Time
	// reaches are the conditions ruleCanMask reads, compiled on first use.
	reaches []*common.PartialCondition
}

func newMaskingEvaluator(rulePolicy *storepb.MaskingRulePolicy, classification *storepb.DataClassificationSetting, semanticTypes *storepb.SemanticTypeSetting) *maskingEvaluator {
	salt, saltErr := masker.NewQuerySalt()
	e := &maskingEvaluator{
		exemptions:      make(map[string]compiledCEL),
		classifications: make(map[string]*storepb.DataClassificationSetting_DataClassificationConfig, len(classification.GetConfigs())),
		semanticTypes:   make(map[string]*storepb.SemanticTypeSetting_SemanticType, len(semanticTypes.GetTypes())),
		querySalt:       salt,
		querySaltErr:    saltErr,
		evalTime:        time.Now(),
	}
	for _, cfg := range classification.GetConfigs() {
		e.classifications[cfg.Id] = cfg
	}
	for _, st := range semanticTypes.GetTypes() {
		e.semanticTypes[st.Id] = st
	}
	for _, rule := range rulePolicy.GetRules() {
		prg, err := compileCEL(common.MaskingRuleCELEnv, rule.GetCondition().GetExpression())
		e.rules = append(e.rules, compiledMaskingRule{rule: rule, compiledCEL: compiledCEL{prg: prg, err: err}})
	}
	return e
}

// evaluate resolves masking for t in order: exemptions, workspace rules
// top-to-bottom (v1.1 algorithm, legacy semantic_type, or legacy empty-both
// fallthrough), and legacy column semantic_type algorithm fallback.
func (m *maskingEvaluator) evaluate(t maskTarget) (masker.Masker, *v1pb.MaskingReason, bool, error) {
	if m.querySaltErr != nil {
		return nil, nil, false, errors.Wrap(m.querySaltErr, "failed to generate per-query masking salt")
	}
	var envID, projectID, instID, dbName string
	if t.db != nil {
		if t.db.EffectiveEnvironmentID != nil {
			envID = *t.db.EffectiveEnvironmentID
		}
		projectID, instID, dbName = t.db.ProjectID, t.db.InstanceID, t.db.DatabaseName
	}
	stID := t.catalog.GetSemanticType()
	colST := m.semanticTypes[stID]
	classLevel := m.classificationLevel(t)
	attrs := map[string]any{
		common.CELAttributeResourceEnvironmentID:       envID,
		common.CELAttributeResourceProjectID:           projectID,
		common.CELAttributeResourceInstanceID:          instID,
		common.CELAttributeResourceDatabaseName:        dbName,
		common.CELAttributeResourceSchemaName:          t.schema,
		common.CELAttributeResourceTableName:           t.table,
		common.CELAttributeResourceColumnName:          t.column,
		common.CELAttributeResourceSemanticType:        stID,
		common.CELAttributeResourceClassificationLevel: int64(classLevel),
		common.CELAttributeRequestTime:                 m.evalTime,
	}

	for _, ex := range t.exemptions {
		expr := ex.GetCondition().GetExpression()
		c, ok := m.exemptions[expr]
		if !ok {
			c.prg, c.err = compileCEL(common.MaskingExemptionCELEnv, expr)
			m.exemptions[expr] = c
		}
		pass, err := evalProgram(c.prg, c.err, attrs)
		if err != nil {
			return nil, nil, false, errors.Wrap(err, "failed to evaluate masking exemption policy condition")
		}
		if pass {
			return masker.NewNoneMasker(), nil, true, nil
		}
	}

	for _, compiled := range m.rules {
		pass, err := evalProgram(compiled.prg, compiled.err, attrs)
		if err != nil {
			return nil, nil, false, errors.Wrap(err, "failed to evaluate masking rule policy condition")
		}
		if !pass {
			continue
		}
		rule := compiled.rule
		var mk masker.Masker
		var algName string
		reasonSTID, reasonST := stID, colST
		if alg := rule.GetAlgorithm(); alg != nil && alg.GetMask() != nil {
			mk, err = masker.ForAlgorithm(alg, m.querySalt)
			algName = masker.AlgorithmName(alg)
		} else if ruleSTID := rule.GetSemanticType(); ruleSTID != "" { //nolint:staticcheck // backward compatibility for legacy semantic_type rules
			ruleST := m.semanticTypes[ruleSTID]
			if ruleST == nil {
				return masker.NewNoneMasker(), nil, false, nil
			}
			mk, err = masker.ForSemanticType(ruleST, m.querySalt)
			algName = masker.AlgorithmName(ruleST.GetAlgorithm())
			if reasonSTID == "" {
				reasonSTID, reasonST = ruleST.GetId(), ruleST
			}
		} else {
			break // legacy empty-both rule falls through to column fallback
		}
		if err != nil {
			return nil, nil, false, errors.Wrapf(err, "failed to create masker for rule %q", rule.GetId())
		}
		if !masker.MasksValues(mk) {
			return masker.NewNoneMasker(), nil, false, nil
		}
		return mk, newMaskingReason(reasonSTID, reasonST, rule.GetId(), algName, "Global masking rule: "+cmp.Or(rule.GetCondition().GetTitle(), rule.GetId()), classLevel), false, nil
	}

	if stID != "" && colST != nil {
		mk, err := masker.ForSemanticType(colST, m.querySalt)
		if err != nil {
			return nil, nil, false, errors.Wrapf(err, "failed to create masker for semantic type %q", stID)
		}
		if masker.MasksValues(mk) {
			coords := []string{instID, dbName, t.table, t.column}
			if t.schema != "" {
				coords = []string{instID, dbName, t.schema, t.table, t.column}
			}
			return mk, newMaskingReason(stID, colST, "", masker.AlgorithmName(colST.GetAlgorithm()), "Column-level semantic type: "+strings.Join(coords, "."), classLevel), false, nil
		}
	}
	return masker.NewNoneMasker(), nil, false, nil
}

// classificationLevel returns the level of t's classification, 0 for none.
func (m *maskingEvaluator) classificationLevel(t maskTarget) int32 {
	return m.classifications[t.classificationID].GetClassification()[t.catalog.GetClassification()].GetLevel()
}

// exempts reports whether one of exemptions covers every column of database,
// whatever the column's schema, table, name and tags. One that cannot be read
// covers none.
func (m *maskingEvaluator) exempts(database *store.DatabaseMessage, exemptions []*storepb.MaskingExemptionPolicy_Exemption) bool {
	attributes := map[string]any{
		common.CELAttributeResourceInstanceID:   database.InstanceID,
		common.CELAttributeResourceDatabaseName: database.DatabaseName,
		common.CELAttributeRequestTime:          m.evalTime,
	}
	return slices.ContainsFunc(exemptions, func(exemption *storepb.MaskingExemptionPolicy_Exemption) bool {
		condition, err := common.CompilePartialMaskingExemption(exemption.GetCondition().GetExpression())
		if err != nil {
			return false
		}
		holds, err := condition.MustHold(attributes)
		return holds && err == nil
	})
}

// canMask reports whether a rule or a tag can mask a column of database for a
// reader without exemptions, told from the database and the tags its columns
// have, without reading its schema. An answer it cannot tell is true.
func (m *maskingEvaluator) canMask(database *store.DatabaseMessage, tags store.CatalogTags) bool {
	if tags.SemanticType {
		return true
	}
	attributes := map[string]any{common.CELAttributeResourceSemanticType: ""}
	if !tags.Classification {
		attributes[common.CELAttributeResourceClassificationLevel] = int64(0)
	}
	return m.ruleCanMask(database, attributes)
}

// canMaskTable reports whether a rule or a tag can mask a column of t's table
// for a reader without exemptions. tagged are the table's tagged columns. Any
// name may be that of another column, since the table may have one the sync has
// not seen, so a rule on the names of columns reaches every table it does not
// rule out by something else.
func (m *maskingEvaluator) canMaskTable(t maskTarget, tagged []*storepb.ColumnCatalog) bool {
	return slices.ContainsFunc(append([]*storepb.ColumnCatalog{nil}, tagged...), func(column *storepb.ColumnCatalog) bool {
		t.catalog = column
		if semanticType := m.semanticTypes[column.GetSemanticType()]; semanticType != nil {
			if mk, err := masker.ForSemanticType(semanticType, m.querySalt); err != nil || masker.MasksValues(mk) {
				return true
			}
		}
		attributes := map[string]any{
			common.CELAttributeResourceSchemaName:          t.schema,
			common.CELAttributeResourceTableName:           t.table,
			common.CELAttributeResourceSemanticType:        column.GetSemanticType(),
			common.CELAttributeResourceClassificationLevel: int64(m.classificationLevel(t)),
		}
		if column != nil {
			attributes[common.CELAttributeResourceColumnName] = column.GetName()
		}
		return m.ruleCanMask(t.db, attributes)
	})
}

// ruleCanMask reports whether a rule can mask a column of database that has
// attributes, where one left out may have any value.
func (m *maskingEvaluator) ruleCanMask(database *store.DatabaseMessage, attributes map[string]any) bool {
	if m.reaches == nil {
		m.reaches = m.ruleReaches()
	}
	attributes[common.CELAttributeResourceEnvironmentID] = ""
	if database.EffectiveEnvironmentID != nil {
		attributes[common.CELAttributeResourceEnvironmentID] = *database.EffectiveEnvironmentID
	}
	attributes[common.CELAttributeResourceProjectID] = database.ProjectID
	attributes[common.CELAttributeResourceInstanceID] = database.InstanceID
	attributes[common.CELAttributeResourceDatabaseName] = database.DatabaseName
	return slices.ContainsFunc(m.reaches, func(reach *common.PartialCondition) bool {
		can, err := reach.CanHold(attributes)
		return can || err != nil
	})
}

// ruleReaches returns the conditions of the rules that mask values. A rule
// that cannot be read counts as one that masks everywhere.
func (m *maskingEvaluator) ruleReaches() []*common.PartialCondition {
	reaches := []*common.PartialCondition{}
	for _, compiled := range m.rules {
		rule := compiled.rule
		var mk masker.Masker
		var err error
		if alg := rule.GetAlgorithm(); alg.GetMask() != nil {
			mk, err = masker.ForAlgorithm(alg, m.querySalt)
		} else if semanticType := m.semanticTypes[rule.GetSemanticType()]; semanticType != nil { //nolint:staticcheck // backward compatibility for legacy semantic_type rules
			mk, err = masker.ForSemanticType(semanticType, m.querySalt)
		} else {
			continue
		}
		if err == nil && !masker.MasksValues(mk) {
			continue
		}
		reach, err := common.CompilePartialMaskingRule(rule.GetCondition().GetExpression())
		if err != nil {
			reach = &common.PartialCondition{}
		}
		reaches = append(reaches, reach)
	}
	return reaches
}

func newMaskingReason(stID string, st *storepb.SemanticTypeSetting_SemanticType, ruleID, alg, ctx string, level int32) *v1pb.MaskingReason {
	return &v1pb.MaskingReason{
		SemanticTypeId: stID, SemanticTypeTitle: st.GetTitle(), SemanticTypeIcon: st.GetIcon(),
		MaskingRuleId: ruleID, Algorithm: alg, Context: ctx, ClassificationLevel: level,
	}
}

func compileCEL(envFn func() (*cel.Env, error), expression string) (cel.Program, error) {
	if expression == "" {
		return nil, nil
	}
	env, err := envFn()
	if err != nil {
		return nil, errors.Wrap(err, "failed to create CEL environment")
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, errors.Wrap(issues.Err(), "failed to compile CEL expression")
	}
	prg, err := env.Program(ast)
	return prg, errors.Wrap(err, "failed to create CEL program")
}

func evalProgram(prg cel.Program, compileErr error, attrs map[string]any) (bool, error) {
	if compileErr != nil || prg == nil {
		return compileErr == nil, compileErr
	}
	out, _, err := prg.Eval(attrs)
	if err != nil {
		return false, errors.Wrap(err, "failed to evaluate CEL program")
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, errors.New("expect bool result")
	}
	return b, nil
}

// EvaluateQueryExportPolicyCondition evaluates a query and export policy condition.
func EvaluateQueryExportPolicyCondition(expression string, attributes map[string]any) (bool, error) {
	prg, err := compileCEL(common.IAMConditionCELEnv, expression)
	return evalProgram(prg, err, attributes)
}

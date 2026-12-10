package query

import (
	"cmp"
	"fmt"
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
	var classLevel int32
	if id, cfg := t.catalog.GetClassification(), m.classifications[t.classificationID]; id != "" && cfg != nil {
		if c := cfg.Classification[id]; c != nil && c.Level != nil {
			classLevel = *c.Level
		}
	}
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
		ruleContext := "Global masking rule: " + cmp.Or(rule.GetCondition().GetTitle(), rule.GetId())
		reasonSTID, reasonST := stID, colST
		if alg := rule.GetAlgorithm(); alg != nil && alg.GetMask() != nil {
			mk, err = masker.ForAlgorithm(alg, m.querySalt)
			algName = masker.AlgorithmName(alg)
		} else if ruleSTID := rule.GetSemanticType(); ruleSTID != "" { //nolint:staticcheck // backward compatibility for legacy semantic_type rules
			if ruleST := m.semanticTypes[ruleSTID]; ruleST != nil {
				mk, err = masker.ForSemanticType(ruleST, m.querySalt)
				algName = masker.AlgorithmName(ruleST.GetAlgorithm())
				if reasonSTID == "" {
					reasonSTID, reasonST = ruleST.GetId(), ruleST
				}
			} else {
				// The rule still asks for masking after its semantic type was deleted, so mask fully rather than reveal the value.
				mk, algName = masker.NewDefaultFullMasker(), masker.AlgorithmName(&storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{}})
				ruleContext += fmt.Sprintf(" (semantic type %q not found)", ruleSTID)
				if reasonSTID == "" {
					reasonSTID = ruleSTID
				}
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
		return mk, newMaskingReason(reasonSTID, reasonST, rule.GetId(), algName, ruleContext, classLevel), false, nil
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

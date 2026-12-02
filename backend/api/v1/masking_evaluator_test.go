package v1

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func maskingRule(id, expression string, algorithm *storepb.MaskingAlgorithm) *storepb.MaskingRulePolicy_MaskingRule {
	return &storepb.MaskingRulePolicy_MaskingRule{Id: id, Condition: &expr.Expr{Expression: expression}, Algorithm: algorithm}
}

func sha256Algorithm(salt string) *storepb.MaskingAlgorithm {
	return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_Sha256Mask{Sha256Mask: &storepb.MaskingAlgorithm_SHA256Mask{Salt: salt}}}
}

// evaluateMasks reports whether target is masked for the holder of exemptions.
func evaluateMasks(m *maskingEvaluator, target maskingTarget, exemptions []*storepb.MaskingExemptionPolicy_Exemption) (bool, error) {
	mk, _, err := m.evaluate(target, exemptions)
	if err != nil {
		return false, err
	}
	return masker.MasksValues(mk), nil
}

func prodDatabase() *store.DatabaseMessage {
	return &store.DatabaseMessage{
		EffectiveEnvironmentID: new("prod"),
		ProjectID:              "example-project",
		InstanceID:             "example-instance",
		DatabaseName:           "example-database",
	}
}

func TestMaskingEvaluatorFirstMatchWins(t *testing.T) {
	t.Parallel()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("non-prod", `resource.environment_id != "prod"`, masker.RevealAlgorithm()),
		maskingRule("email", `resource.tags.bb.semantic_type == "bb.email"`, sha256Algorithm("salt")),
		maskingRule("sensitive", `resource.tags.bb.level >= 3 || resource.tags.bb.semantic_type != ""`, masker.FullMaskAlgorithm()),
	}}
	m, err := newMaskingEvaluator(policy, &storepb.CatalogTagSetting{})
	require.NoError(t, err)

	evaluate := func(database *store.DatabaseMessage, semanticType string, level int32) (masker.Masker, *MaskingEvaluation) {
		mk, evaluation, err := m.evaluate(maskingTarget{database: database, schema: "public", table: "users", column: "c", semanticType: semanticType, level: level}, nil)
		require.NoError(t, err)
		return mk, evaluation
	}

	mk, evaluation := evaluate(prodDatabase(), masker.EmailSemanticTypeID, 0)
	require.IsType(t, &masker.SHA256Masker{}, mk)
	require.Equal(t, "email", evaluation.MaskingRuleID)
	require.Equal(t, "Email", evaluation.SemanticTypeTitle)
	require.Equal(t, "Hash (SHA-256)", evaluation.Algorithm)

	mk, evaluation = evaluate(prodDatabase(), "", 3)
	require.True(t, masker.MasksEveryValue(mk))
	require.Equal(t, "sensitive", evaluation.MaskingRuleID)
	require.Equal(t, int32(3), evaluation.Level, "the reason names the level when no semantic type is attached")

	mk, evaluation = evaluate(prodDatabase(), "", 2)
	require.False(t, masker.MasksValues(mk), "no rule matches")
	require.Nil(t, evaluation)

	dev := prodDatabase()
	dev.EffectiveEnvironmentID = new("dev")
	mk, evaluation = evaluate(dev, masker.EmailSemanticTypeID, 4)
	require.False(t, masker.MasksValues(mk), "an earlier Reveal rule stops later rules")
	require.Nil(t, evaluation)
}

func TestMaskingEvaluatorDeprecatedLevelAlias(t *testing.T) {
	t.Parallel()
	m, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("legacy", `resource.classification_level >= 2 && resource.schema_name == "public"`, masker.FullMaskAlgorithm()),
	}}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)
	masked, err := evaluateMasks(m, maskingTarget{database: prodDatabase(), schema: "public", level: 2}, nil)
	require.NoError(t, err)
	require.True(t, masked)
}

func TestMaskingEvaluatorFailsClosedOnAStoredRuleWithoutAlgorithm(t *testing.T) {
	t.Parallel()
	m, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("broken", "true", nil),
	}}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)
	mk, _, err := m.evaluate(maskingTarget{database: prodDatabase()}, nil)
	require.NoError(t, err)
	require.True(t, masker.MasksEveryValue(mk))
}

func TestMaskingEvaluatorExemptions(t *testing.T) {
	t.Parallel()
	m, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("all", "", masker.FullMaskAlgorithm()),
	}}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)
	target := maskingTarget{database: prodDatabase(), schema: "public", table: "users", column: "email", semanticType: masker.EmailSemanticTypeID, level: 2}

	for name, tc := range map[string]struct {
		expression string
		exempted   bool
	}{
		"semantic type":       {`resource.tags.bb.semantic_type == "bb.email"`, true},
		"other semantic type": {`resource.tags.bb.semantic_type == "bb.phone"`, false},
		"level at most":       {`resource.tags.bb.level <= 2`, true},
		"deprecated alias":    {`resource.classification_level <= 1`, false},
		"expired":             {`resource.table_name == "users" && request.time < timestamp("2020-01-01T00:00:00Z")`, false},
		"no condition":        {"", true},
	} {
		exemption := &storepb.MaskingExemptionPolicy_Exemption{Condition: &expr.Expr{Expression: tc.expression}}
		if tc.expression != "" {
			_, err := common.ValidateMaskingExemptionCELExpr(exemption.Condition)
			require.NoError(t, err, name)
		}
		masked, err := evaluateMasks(m, target, []*storepb.MaskingExemptionPolicy_Exemption{exemption})
		require.NoError(t, err, name)
		require.Equal(t, !tc.exempted, masked, name)
	}
}

func TestMaskingExemptionStringOperators(t *testing.T) {
	t.Parallel()
	m, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("all", "", masker.FullMaskAlgorithm()),
	}}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)

	operators := []struct {
		name       string
		expression string
		wantMatch  bool
	}{
		{"equals", `resource.table_name == "orders_archive"`, true},
		{"not equals", `resource.table_name != "orders_archive"`, false},
		{"in", `resource.table_name in ["orders_archive", "audit_log"]`, true},
		{"not in", `!(resource.table_name in ["orders_archive", "audit_log"])`, false},
		{"contains", `resource.table_name.contains("archive")`, true},
		{"not contains", `!resource.table_name.contains("archive")`, false},
		{"starts with", `resource.table_name.startsWith("orders_")`, true},
		{"ends with", `resource.table_name.endsWith("_archive")`, true},
		{"matches", `resource.table_name.matches("^orders_[a-z]+$")`, true},
	}
	for _, operator := range operators {
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: operator.expression}}}
		for _, input := range []struct {
			table string
			want  bool
		}{
			{"orders_archive", operator.wantMatch},
			{"customers", !operator.wantMatch},
		} {
			masked, err := evaluateMasks(m, maskingTarget{database: prodDatabase(), schema: "public", table: input.table, column: "email"}, exemptions)
			require.NoError(t, err, operator.name)
			require.Equal(t, !input.want, masked, "%s on %s", operator.name, input.table)
		}
	}
}

func TestDocumentMaskersKeepOnlyActiveMasks(t *testing.T) {
	t.Parallel()
	m, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("notes", `resource.table_name == "orders" && resource.tags.bb.semantic_type == "bb.sensitive"`, masker.RevealAlgorithm()),
		maskingRule("any", `resource.tags.bb.semantic_type != "" && resource.tags.bb.level == 0 && resource.column_name == ""`, masker.FullMaskAlgorithm()),
	}}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)
	objectSchema := &storepb.ObjectSchema{Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
		"email": {SemanticType: masker.EmailSemanticTypeID},
		"tags":  {Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{Kind: &storepb.ObjectSchema{SemanticType: masker.SensitiveSemanticTypeID}}}},
	}}}}

	maskers, err := m.documentMaskers(prodDatabase(), "orders", 0, objectSchema, nil)
	require.NoError(t, err)
	require.Contains(t, maskers, masker.EmailSemanticTypeID)
	require.NotContains(t, maskers, masker.SensitiveSemanticTypeID)

	maskers, err = m.documentMaskers(prodDatabase(), "customers", 0, objectSchema, nil)
	require.NoError(t, err)
	require.Len(t, maskers, 2)
}

func TestColumnTagsTakeTheHighestLevel(t *testing.T) {
	t.Parallel()
	metadata := &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name: "public",
		Tables: []*metadatapb.TableMetadata{{
			Name:       "orders",
			Columns:    []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "email"}},
			Partitions: []*metadatapb.TablePartitionMetadata{{Name: "orders_2026"}},
		}},
	}}}
	level := func(level int32) map[string]*storepb.TagValue {
		return map[string]*storepb.TagValue{masker.LevelTagKey: {Value: &storepb.TagValue_IntValue{IntValue: level}}}
	}
	config := &storepb.DatabaseConfig{
		Tags: level(1),
		Schemas: []*storepb.SchemaCatalog{{
			Name: "public",
			Tags: level(2),
			Tables: []*storepb.TableCatalog{{
				Name: "orders",
				Tags: level(3),
				Columns: []*storepb.ColumnCatalog{{Name: "email", Tags: map[string]*storepb.TagValue{
					masker.LevelTagKey:        {Value: &storepb.TagValue_IntValue{IntValue: 2}},
					masker.SemanticTypeTagKey: {Value: &storepb.TagValue_StringValue{StringValue: masker.EmailSemanticTypeID}},
				}}},
			}},
		}},
	}
	dbSchema := model.NewDatabaseMetadata(metadata, nil, config, storepb.Engine_POSTGRES, true)

	semanticType, got := columnTags(dbSchema, "public", "orders", "email")
	require.Equal(t, masker.EmailSemanticTypeID, semanticType)
	require.Equal(t, int32(3), got, "the table's level is a floor for its columns")

	semanticType, got = columnTags(dbSchema, "public", "orders", "id")
	require.Empty(t, semanticType)
	require.Equal(t, int32(3), got)

	semanticType, got = columnTags(dbSchema, "public", "orders_2026", "email")
	require.Equal(t, masker.EmailSemanticTypeID, semanticType, "a partition carries its root table's catalog")
	require.Equal(t, int32(3), got)

	_, got = columnTags(dbSchema, "public", "missing", "id")
	require.Equal(t, int32(2), got)
}

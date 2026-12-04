package query

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	"github.com/bytebase/bytebase/backend/store"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestEvalMaskingLevelOfColumn(t *testing.T) {
	t.Parallel()
	environment := "prod"
	defaultDatabaseMessage := &store.DatabaseMessage{
		EffectiveEnvironmentID: &environment,
		ProjectID:              "bytebase",
		InstanceID:             "neon-host",
		DatabaseName:           "bb",
	}

	defaultProjectDatabaseDataClassificationID := "2b599739-41da-4c35-a9ff-4a73c6cfe32c"

	defaultClassification := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{
			{
				Id: defaultProjectDatabaseDataClassificationID,
				Levels: []*storepb.DataClassificationSetting_DataClassificationConfig_Level{
					{
						Level: 1,
					},
					{
						Level: 2,
					},
				},
				Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{
					"1-1-1": {
						Id:    "1-1-1",
						Title: "personal",
						Level: new(int32(2)),
					},
				},
			},
		},
	}
	fullAlgorithm := &storepb.Algorithm{
		Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "******"}},
	}
	hashAlgorithm := &storepb.Algorithm{
		Mask: &storepb.Algorithm_Md5Mask{
			Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "123"},
		},
	}
	defaultSemanticType := &storepb.SemanticTypeSetting{
		Types: []*storepb.SemanticTypeSetting_SemanticType{
			{
				Id:    masker.DefaultSemanticTypeID,
				Title: "Default",
				Algorithm: &storepb.Algorithm{
					Mask: &storepb.Algorithm_FullMask_{
						FullMask: &storepb.Algorithm_FullMask{},
					},
				},
			},
			{
				Id:    masker.DefaultPartialSemanticTypeID,
				Title: "Default Partial",
				Algorithm: &storepb.Algorithm{
					Mask: &storepb.Algorithm_RangeMask_{
						RangeMask: &storepb.Algorithm_RangeMask{},
					},
				},
			},
			{
				Id:        "default",
				Algorithm: fullAlgorithm,
			},
			{
				Id:        "salary-amount",
				Algorithm: hashAlgorithm,
			},
		},
	}

	testCases := []struct {
		description                             string
		databaseMessage                         *store.DatabaseMessage
		databaseProjectDatabaseClassificationID string
		schemaName                              string
		tableName                               string
		columnName                              string
		columnCatalog                           *storepb.ColumnCatalog
		maskingRulePolicy                       *storepb.MaskingRulePolicy
		filteredMaskingExemptions               []*storepb.MaskingExemptionPolicy_Exemption
		dataClassification                      *storepb.DataClassificationSetting

		want           string
		wantTitle      string
		wantAlgorithm  string
		wantContext    string
		wantClassLevel int32
	}{
		{
			description:     "Follow The Global Masking Rule",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						// Classification hit.
						Condition:    &expr.Expr{Expression: `(resource.table_name == "no_table") || (resource.classification_level == 2)`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions:               []*storepb.MaskingExemptionPolicy_Exemption{},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:           "default",
			wantAlgorithm:  "Full mask",
			wantClassLevel: 2,
		},
		{
			description:     "Follow The Global Masking Rule With Built-in Semantic Type",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog:   &storepb.ColumnCatalog{},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						Condition:    &expr.Expr{Expression: "true"},
						SemanticType: masker.DefaultSemanticTypeID,
					},
				},
			},
			filteredMaskingExemptions:               []*storepb.MaskingExemptionPolicy_Exemption{},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:          masker.DefaultSemanticTypeID,
			wantTitle:     "Default",
			wantAlgorithm: "Full mask",
		},
		{
			description:     "Respect The Exception",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						// Classification hit.
						Condition:    &expr.Expr{Expression: `(resource.table_name == "no_table") || (resource.classification_level == 2)`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions: []*storepb.MaskingExemptionPolicy_Exemption{
				{
					Condition: &expr.Expr{
						Expression: `(resource.instance_id == "neon-host") && (resource.database_name == "bb") && (resource.schema_name == "hiring") && (resource.table_name == "employees") && (resource.column_name == "salary")`,
					},
					Members: []string{"users/1234"},
				},
			},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want: "",
		},
		{
			description:     "Respect An Exception That Lists The Column",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						Condition:    &expr.Expr{Expression: `resource.classification_level == 2`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions: []*storepb.MaskingExemptionPolicy_Exemption{
				{
					Condition: &expr.Expr{
						Expression: `(resource.instance_id == "neon-host" && resource.database_name == "bb" && resource.schema_name == "hiring" && resource.table_name == "employees" && resource.column_name in ["bonus", "salary"])`,
					},
					Members: []string{"users/1234"},
				},
			},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want: "",
		},
		{
			description:     "An Exception That Lists Other Columns",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						Condition:    &expr.Expr{Expression: `resource.classification_level == 2`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions: []*storepb.MaskingExemptionPolicy_Exemption{
				{
					Condition: &expr.Expr{
						Expression: `(resource.instance_id == "neon-host" && resource.database_name == "bb" && resource.schema_name == "hiring" && resource.table_name == "employees" && resource.column_name in ["bonus", "commission"])`,
					},
					Members: []string{"users/1234"},
				},
			},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:           "default",
			wantAlgorithm:  "Full mask",
			wantClassLevel: 2,
		},
		{
			description:     "Exemption By Classification Level",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						Condition:    &expr.Expr{Expression: `resource.classification_level == 2`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions: []*storepb.MaskingExemptionPolicy_Exemption{
				{
					Condition: &expr.Expr{
						Expression: `resource.classification_level <= 3`,
					},
					Members: []string{"users/1234"},
				},
			},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want: "",
		},
		{
			description:     "Exemption By Classification Level Not Matched",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				Classification: "1-1-1",
			},
			maskingRulePolicy: &storepb.MaskingRulePolicy{
				Rules: []*storepb.MaskingRulePolicy_MaskingRule{
					{
						Condition:    &expr.Expr{Expression: `resource.classification_level == 2`},
						SemanticType: "default",
					},
				},
			},
			filteredMaskingExemptions: []*storepb.MaskingExemptionPolicy_Exemption{
				{
					Condition: &expr.Expr{
						Expression: `resource.classification_level <= 1`,
					},
					Members: []string{"users/1234"},
				},
			},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:           "default",
			wantAlgorithm:  "Full mask",
			wantClassLevel: 2,
		},
		{
			description:     "Column Catalog",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				SemanticType: "salary-amount",
			},
			maskingRulePolicy:                       &storepb.MaskingRulePolicy{},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:          "salary-amount",
			wantAlgorithm: "Hash (MD5)",
		},
		{
			description:     "Built-in Full Mask Column Catalog",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				SemanticType: masker.DefaultSemanticTypeID,
			},
			maskingRulePolicy:                       &storepb.MaskingRulePolicy{},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:          masker.DefaultSemanticTypeID,
			wantTitle:     "Default",
			wantAlgorithm: "Full mask",
		},
		{
			description:     "Built-in Partial Mask Column Catalog",
			databaseMessage: defaultDatabaseMessage,
			schemaName:      "hiring",
			tableName:       "employees",
			columnName:      "salary",
			columnCatalog: &storepb.ColumnCatalog{
				SemanticType: masker.DefaultPartialSemanticTypeID,
			},
			maskingRulePolicy:                       &storepb.MaskingRulePolicy{},
			dataClassification:                      defaultClassification,
			databaseProjectDatabaseClassificationID: defaultProjectDatabaseDataClassificationID,

			want:          masker.DefaultPartialSemanticTypeID,
			wantTitle:     "Default Partial",
			wantAlgorithm: "Partial mask",
		},
	}

	a := require.New(t)

	for _, tc := range testCases {
		m := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(tc.maskingRulePolicy).withDataClassificationSetting(tc.dataClassification).withSemanticTypeSetting(defaultSemanticType)
		mk, result, err := m.evaluateColumnMasking(tc.databaseMessage, tc.schemaName, tc.tableName, tc.columnName, tc.databaseProjectDatabaseClassificationID, tc.columnCatalog, tc.filteredMaskingExemptions)
		a.NoError(err, tc.description)
		if tc.want == "" {
			a.Nil(result, tc.description)
			a.False(masker.MasksValues(mk), tc.description)
		} else {
			a.NotNil(result, tc.description)
			a.True(masker.MasksValues(mk), tc.description)
			a.Equal(tc.want, result.SemanticTypeID, tc.description)
			if tc.wantTitle != "" {
				a.Equal(tc.wantTitle, result.SemanticTypeTitle, tc.description)
			}
			if tc.wantAlgorithm != "" {
				a.Equal(tc.wantAlgorithm, result.Algorithm, tc.description)
			}
			if tc.wantContext != "" {
				a.Equal(tc.wantContext, result.Context, tc.description)
			}
			if tc.wantClassLevel != 0 {
				a.Equal(tc.wantClassLevel, result.ClassificationLevel, tc.description)
			}
		}
	}
}

func TestEvaluateColumnMaskingV11(t *testing.T) {
	t.Parallel()
	envProd := "prod"
	envDev := "dev"
	prodDB := &store.DatabaseMessage{
		EffectiveEnvironmentID: &envProd,
		ProjectID:              "proj-1",
		InstanceID:             "inst-1",
		DatabaseName:           "app",
	}
	devDB := &store.DatabaseMessage{
		EffectiveEnvironmentID: &envDev,
		ProjectID:              "proj-1",
		InstanceID:             "inst-1",
		DatabaseName:           "app",
	}

	const classCfgID = "cfg-1"
	classSetting := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
			Id: classCfgID,
			Levels: []*storepb.DataClassificationSetting_DataClassificationConfig_Level{
				{Level: 1, Title: "L1"},
				{Level: 2, Title: "L2"},
				{Level: 3, Title: "L3"},
			},
			Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{
				"1":   {Id: "1", Title: "Parent Without Level", Level: nil},
				"1-1": {Id: "1-1", Title: "Public ID", Level: new(int32(1))},
				"1-2": {Id: "1-2", Title: "Confidential", Level: new(int32(3))},
			},
		}},
	}
	stSetting := &storepb.SemanticTypeSetting{
		Types: masker.WithBuiltinSemanticTypes([]*storepb.SemanticTypeSetting_SemanticType{
			{
				Id:    "legacy_custom",
				Title: "Legacy Custom",
				Algorithm: &storepb.Algorithm{
					Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "REDACTED"}},
				},
			},
		}),
	}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	shaAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
		Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*",
	}}}

	t.Run("algorithm-free builtin stays unmasked without matching rule", func(t *testing.T) {
		t.Parallel()
		m := newEmptyMaskingLevelEvaluator().
			withMaskingRulePolicy(&storepb.MaskingRulePolicy{}).
			withDataClassificationSetting(classSetting).
			withSemanticTypeSetting(stSetting)
		mk, eval, err := m.evaluateColumnMasking(devDB, "public", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.False(t, masker.MasksValues(mk))
		require.Nil(t, eval)
	})

	t.Run("rule matching resource.semantic_type and resource.schema_name applies algorithm and preserves identity", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{
					Id:        "r-email",
					Condition: &expr.Expr{Title: "Prod Email", Expression: `resource.environment_id == "prod" && resource.schema_name == "pii" && resource.semantic_type == "bb.email"`},
					Algorithm: innerAlg,
				},
				{
					Id:        "r-broad",
					Condition: &expr.Expr{Title: "Prod Broad", Expression: `resource.environment_id == "prod"`},
					Algorithm: fullAlg,
				},
			},
		}
		m := newEmptyMaskingLevelEvaluator().
			withMaskingRulePolicy(policy).
			withDataClassificationSetting(classSetting).
			withSemanticTypeSetting(stSetting)

		// Matches first rule.
		mk, eval, err := m.evaluateColumnMasking(prodDB, "pii", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.True(t, masker.MasksValues(mk))
		require.Equal(t, masker.EmailSemanticTypeID, eval.SemanticTypeID)
		require.Equal(t, "Email", eval.SemanticTypeTitle)
		require.Equal(t, "Inner/Outer mask", eval.Algorithm)
		require.Equal(t, "r-email", eval.MaskingRuleID)

		// Matches broad rule in public schema, still preserves column's semantic type metadata!
		mk2, eval2, err := m.evaluateColumnMasking(prodDB, "public", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.True(t, masker.MasksEveryValue(mk2))
		require.Equal(t, masker.EmailSemanticTypeID, eval2.SemanticTypeID)
		require.Equal(t, "Email", eval2.SemanticTypeTitle)
		require.Equal(t, "Full mask", eval2.Algorithm)
		require.Equal(t, "r-broad", eval2.MaskingRuleID)
	})

	t.Run("column-only classification level and level-less parent", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id:        "r-l3",
				Condition: &expr.Expr{Expression: `resource.classification_level >= 3`},
				Algorithm: fullAlg,
			}},
		}
		m := newEmptyMaskingLevelEvaluator().
			withMaskingRulePolicy(policy).
			withDataClassificationSetting(classSetting).
			withSemanticTypeSetting(stSetting)

		// Column tagged with level 3 -> masked.
		mk, eval, err := m.evaluateColumnMasking(prodDB, "public", "users", "secret", classCfgID,
			&storepb.ColumnCatalog{Classification: "1-2"}, nil)
		require.NoError(t, err)
		require.True(t, masker.MasksValues(mk))
		require.Equal(t, int32(3), eval.ClassificationLevel)

		// Column tagged with level 1 -> unmasked.
		mk, eval, err = m.evaluateColumnMasking(prodDB, "public", "users", "id", classCfgID,
			&storepb.ColumnCatalog{Classification: "1-1"}, nil)
		require.NoError(t, err)
		require.False(t, masker.MasksValues(mk))
		require.Nil(t, eval)

		// Column tagged with level-less parent node resolves to level 0 -> unmasked.
		mk, eval, err = m.evaluateColumnMasking(prodDB, "public", "users", "note", classCfgID,
			&storepb.ColumnCatalog{Classification: "1"}, nil)
		require.NoError(t, err)
		require.False(t, masker.MasksValues(mk))
		require.Nil(t, eval)

		// Unclassified column resolves to level 0 -> unmasked.
		mk, eval, err = m.evaluateColumnMasking(prodDB, "public", "users", "bio", classCfgID, nil, nil)
		require.NoError(t, err)
		require.False(t, masker.MasksValues(mk))
		require.Nil(t, eval)
	})

	t.Run("exemption by resource.semantic_type unmasks before global rule", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id:        "r-all",
				Condition: &expr.Expr{Expression: `resource.semantic_type != ""`},
				Algorithm: fullAlg,
			}},
		}
		m := newEmptyMaskingLevelEvaluator().
			withMaskingRulePolicy(policy).
			withDataClassificationSetting(classSetting).
			withSemanticTypeSetting(stSetting)
		exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{
			Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		}}
		mk, eval, err := m.evaluateColumnMasking(prodDB, "public", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, exemptions)
		require.NoError(t, err)
		require.False(t, masker.MasksValues(mk))
		require.Nil(t, eval)
	})

	t.Run("legacy empty-both rule falls through to column legacy algorithm", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{
				{
					Id:        "r-empty-fallthrough",
					Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`},
				},
				{
					Id:        "r-never-reached",
					Condition: &expr.Expr{Expression: `true`},
					Algorithm: shaAlg,
				},
			},
		}
		m := newEmptyMaskingLevelEvaluator().
			withMaskingRulePolicy(policy).
			withDataClassificationSetting(classSetting).
			withSemanticTypeSetting(stSetting)
		mk, eval, err := m.evaluateColumnMasking(prodDB, "public", "users", "legacy", classCfgID,
			&storepb.ColumnCatalog{SemanticType: "legacy_custom"}, nil)
		require.NoError(t, err)
		require.True(t, masker.MasksValues(mk))
		require.Equal(t, "legacy_custom", eval.SemanticTypeID)
		require.Equal(t, "REDACTED", mk.Mask(&masker.MaskData{Data: nil}).GetStringValue())
	})

	t.Run("SHA256Mask shares per-query salt within one evaluator and differs across queries", func(t *testing.T) {
		t.Parallel()
		policy := &storepb.MaskingRulePolicy{
			Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id:        "r-sha",
				Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
				Algorithm: shaAlg,
			}},
		}
		q1 := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
		q2 := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)

		m1a, eval1, err := q1.evaluateColumnMasking(prodDB, "public", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.Equal(t, "Hash (SHA-256)", eval1.Algorithm)

		m1b, _, err := q1.evaluateColumnMasking(prodDB, "public", "orders", "contact_email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.True(t, m1a.Equal(m1b))

		m2, _, err := q2.evaluateColumnMasking(prodDB, "public", "users", "email", classCfgID,
			&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
		require.NoError(t, err)
		require.False(t, m1a.Equal(m2))
	})
}

func TestEvaluateExemptionOfColumnStringOperators(t *testing.T) {
	t.Parallel()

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
		t.Run(operator.name, func(t *testing.T) {
			t.Parallel()
			condition := &expr.Expr{Expression: operator.expression}
			_, err := common.ValidateMaskingExemptionCELExpr(condition)
			require.NoError(t, err)
			exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{Condition: condition}}
			database := &store.DatabaseMessage{InstanceID: "example-instance", DatabaseName: "example-database"}
			for _, input := range []struct {
				table string
				want  bool
			}{
				{"orders_archive", operator.wantMatch},
				{"customers", !operator.wantMatch},
			} {
				allowed, err := evaluateExemptionOfColumn(database, "public", input.table, "email", 0, exemptions)
				require.NoError(t, err, input.table)
				require.Equal(t, input.want, allowed, input.table)
			}
		})
	}
}

func TestEvaluateColumnMaskingQuerySaltErrorFailsClosed(t *testing.T) {
	t.Parallel()
	eval := newEmptyMaskingLevelEvaluator()
	eval.querySaltErr = errors.New("entropy unavailable")
	_, _, err := eval.evaluateColumnMasking(
		&store.DatabaseMessage{InstanceID: "inst", DatabaseName: "db"},
		"public", "users", "email", "", nil, nil,
	)
	require.ErrorContains(t, err, "entropy unavailable")
}

func TestEvaluateColumnMaskingLegacyOuterZeroMarginsTreatedAsUnmasked(t *testing.T) {
	t.Parallel()
	env := "prod"
	dbMsg := &store.DatabaseMessage{
		EffectiveEnvironmentID: &env,
		InstanceID:             "inst",
		DatabaseName:           "db",
	}
	policy := &storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{
			{
				Id:        "r-legacy-outer-noop",
				Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
				Algorithm: &storepb.Algorithm{
					Mask: &storepb.Algorithm_InnerOuterMask_{
						InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
							Type:         storepb.Algorithm_InnerOuterMask_OUTER,
							PrefixLen:    0,
							SuffixLen:    0,
							Substitution: "*",
						},
					},
				},
			},
		},
	}
	eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy)
	m, evalRes, exempted, err := eval.evaluateColumnMaskingDetailed(
		dbMsg, "public", "users", "email", "",
		&storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil,
	)
	require.NoError(t, err)
	require.False(t, exempted)
	require.False(t, masker.MasksValues(m))
	require.Nil(t, evalRes)
}

package query

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestMaskingEvaluator(t *testing.T) {
	t.Parallel()
	envProd, envDev := "prod", "dev"
	prodDB := &store.DatabaseMessage{EffectiveEnvironmentID: &envProd, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "app"}
	devDB := &store.DatabaseMessage{EffectiveEnvironmentID: &envDev, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "app"}
	const classCfgID = "cfg-1"
	classSetting := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
			Id: classCfgID,
			Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{
				"1":   {Id: "1", Title: "Parent Without Level"},
				"1-1": {Id: "1-1", Title: "Public ID", Level: new(int32(1))},
				"1-2": {Id: "1-2", Title: "Confidential", Level: new(int32(3))},
			},
		}},
	}
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "******"}}}
	md5Alg := &storepb.Algorithm{Mask: &storepb.Algorithm_Md5Mask{Md5Mask: &storepb.Algorithm_MD5Mask{Salt: "123"}}}
	shaAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}}
	innerAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
		Type: storepb.Algorithm_InnerOuterMask_INNER, PrefixLen: 2, SuffixLen: 4, Substitution: "*",
	}}}
	outerZeroAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{
		Type: storepb.Algorithm_InnerOuterMask_OUTER, Substitution: "*",
	}}}
	stSetting := &storepb.SemanticTypeSetting{
		Types: masker.WithBuiltinSemanticTypes([]*storepb.SemanticTypeSetting_SemanticType{
			{Id: "legacy_full", Title: "Legacy Full", Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "REDACTED"}}}},
			{Id: "salary-amount", Algorithm: md5Alg},
		}),
	}
	rule := func(id, cond string, alg *storepb.Algorithm, legacyST string) *storepb.MaskingRulePolicy_MaskingRule {
		return &storepb.MaskingRulePolicy_MaskingRule{Id: id, Condition: &expr.Expr{Expression: cond}, Algorithm: alg, SemanticType: legacyST} //nolint:staticcheck // backward compatibility test for legacy semantic_type rules
	}
	ex := func(cond string) []*storepb.MaskingExemptionPolicy_Exemption {
		return []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: cond}}}
	}
	l3Rule := []*storepb.MaskingRulePolicy_MaskingRule{rule("r-l3", `resource.classification_level >= 3`, fullAlg, "")}

	cases := []struct {
		name, schema, wantST, wantTitle, wantRule, wantAlg, wantOut, wantContext string
		db                                                                       *store.DatabaseMessage
		cat                                                                      *storepb.ColumnCatalog
		rules                                                                    []*storepb.MaskingRulePolicy_MaskingRule
		exemptions                                                               []*storepb.MaskingExemptionPolicy_Exemption
		wantMasked, wantExempt                                                   bool
		wantLevel                                                                int32
	}{
		{name: "legacy rule by classification", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r1", `resource.table_name == "nope" || resource.classification_level == 3`, nil, "legacy_full")}, wantMasked: true, wantST: "legacy_full", wantTitle: "Legacy Full", wantRule: "r1", wantAlg: "Full mask", wantLevel: 3},
		{name: "legacy rule builtin semantic type", rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r1", "true", nil, masker.DefaultSemanticTypeID)}, wantMasked: true, wantST: masker.DefaultSemanticTypeID, wantTitle: "Default", wantRule: "r1", wantAlg: "Full mask"},
		{name: "exemption exact coordinates", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: l3Rule, exemptions: ex(`resource.instance_id == "inst-1" && resource.database_name == "app" && resource.schema_name == "public" && resource.table_name == "users" && resource.column_name == "email"`), wantExempt: true},
		{name: "exemption column in list", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: l3Rule, exemptions: ex(`resource.column_name in ["bonus", "email"]`), wantExempt: true},
		{name: "exemption other columns", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: l3Rule, exemptions: ex(`resource.column_name in ["bonus", "commission"]`), wantMasked: true, wantRule: "r-l3", wantAlg: "Full mask", wantLevel: 3},
		{name: "exemption classification matched", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: l3Rule, exemptions: ex(`resource.classification_level <= 3`), wantExempt: true},
		{name: "exemption classification unmatched", cat: &storepb.ColumnCatalog{Classification: "1-2"}, rules: l3Rule, exemptions: ex(`resource.classification_level <= 1`), wantMasked: true, wantRule: "r-l3", wantAlg: "Full mask", wantLevel: 3},
		{name: "exemption by semantic_type", cat: &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-all", `resource.semantic_type != ""`, fullAlg, "")}, exemptions: ex(`resource.semantic_type == "bb.email"`), wantExempt: true},
		{name: "legacy column MD5 fallback", cat: &storepb.ColumnCatalog{SemanticType: "salary-amount"}, wantMasked: true, wantST: "salary-amount", wantAlg: "Hash (MD5)"},
		{name: "legacy builtin full fallback", cat: &storepb.ColumnCatalog{SemanticType: masker.DefaultSemanticTypeID}, wantMasked: true, wantST: masker.DefaultSemanticTypeID, wantTitle: "Default", wantAlg: "Full mask"},
		{name: "legacy builtin partial fallback", cat: &storepb.ColumnCatalog{SemanticType: masker.DefaultPartialSemanticTypeID}, wantMasked: true, wantST: masker.DefaultPartialSemanticTypeID, wantTitle: "Default Partial", wantAlg: "Partial mask"},
		{name: "algorithm-free builtin unmasked without rule", db: devDB, cat: &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}},
		{name: "v1.1 rule semantic_type and schema", schema: "pii", cat: &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-email", `resource.environment_id == "prod" && resource.schema_name == "pii" && resource.semantic_type == "bb.email"`, innerAlg, ""), rule("r-broad", `resource.environment_id == "prod"`, fullAlg, "")}, wantMasked: true, wantST: masker.EmailSemanticTypeID, wantTitle: "Email", wantRule: "r-email", wantAlg: "Inner/Outer mask"},
		{name: "v1.1 broad rule preserves column semantic type", cat: &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-email", `resource.schema_name == "pii"`, innerAlg, ""), rule("r-broad", `resource.environment_id == "prod"`, fullAlg, "")}, wantMasked: true, wantST: masker.EmailSemanticTypeID, wantTitle: "Email", wantRule: "r-broad", wantAlg: "Full mask"},
		{name: "classification below threshold", cat: &storepb.ColumnCatalog{Classification: "1-1"}, rules: l3Rule},
		{name: "level-less parent resolves to 0", cat: &storepb.ColumnCatalog{Classification: "1"}, rules: l3Rule},
		{name: "unclassified resolves to 0", rules: l3Rule},
		{name: "legacy empty-both falls through to column algorithm", cat: &storepb.ColumnCatalog{SemanticType: "legacy_full"}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-empty", `resource.environment_id == "prod"`, nil, ""), rule("r-never", "true", shaAlg, "")}, wantMasked: true, wantST: "legacy_full", wantTitle: "Legacy Full", wantAlg: "Full mask", wantOut: "REDACTED"},
		{name: "legacy rule with deleted semantic type full masks", rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-gone", "true", nil, "deleted-type")}, wantMasked: true, wantST: "deleted-type", wantRule: "r-gone", wantAlg: "Full mask", wantOut: "******", wantContext: `Global masking rule: r-gone (semantic type "deleted-type" not found)`},
		{name: "legacy rule with deleted semantic type wins over later rules", rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-gone", "true", nil, "deleted-type"), rule("r-sha", "true", shaAlg, "")}, wantMasked: true, wantST: "deleted-type", wantRule: "r-gone", wantAlg: "Full mask", wantOut: "******"},
		{name: "legacy rule with deleted semantic type wins over column algorithm", cat: &storepb.ColumnCatalog{SemanticType: "salary-amount"}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-gone", "true", nil, "deleted-type")}, wantMasked: true, wantST: "salary-amount", wantRule: "r-gone", wantAlg: "Full mask", wantOut: "******"},
		{name: "legacy OUTER (0,0) no-op", cat: &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, rules: []*storepb.MaskingRulePolicy_MaskingRule{rule("r-noop", `resource.semantic_type == "bb.email"`, outerZeroAlg, "")}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, schema := tc.db, tc.schema
			if db == nil {
				db = prodDB
			}
			if schema == "" {
				schema = "public"
			}
			eval := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: tc.rules}, classSetting, stSetting)
			mk, reason, exempt, err := eval.evaluate(maskTarget{
				db: db, schema: schema, table: "users", column: "email",
				classificationID: classCfgID, catalog: tc.cat, exemptions: tc.exemptions,
			})
			require.NoError(t, err)
			require.Equal(t, tc.wantExempt, exempt)
			require.Equal(t, tc.wantMasked, masker.MasksValues(mk))
			if !tc.wantMasked {
				require.Nil(t, reason)
				return
			}
			require.NotNil(t, reason)
			require.Equal(t, tc.wantST, reason.SemanticTypeId)
			if tc.wantTitle != "" {
				require.Equal(t, tc.wantTitle, reason.SemanticTypeTitle)
			}
			require.Equal(t, tc.wantRule, reason.MaskingRuleId)
			require.Equal(t, tc.wantAlg, reason.Algorithm)
			require.Equal(t, tc.wantLevel, reason.ClassificationLevel)
			if tc.wantContext != "" {
				require.Equal(t, tc.wantContext, reason.Context)
			}
			if tc.wantOut != "" {
				require.Equal(t, tc.wantOut, mk.Mask(&v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "secret"}}).GetStringValue())
			}
		})
	}
}

func TestMaskingEvaluatorSHA256SaltAndEdgeCases(t *testing.T) {
	t.Parallel()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id:        "r-sha",
		Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_Sha256Mask{Sha256Mask: &storepb.Algorithm_SHA256Mask{}}},
	}}}
	stSetting := &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)}
	q1, q2 := newMaskingEvaluator(policy, nil, stSetting), newMaskingEvaluator(policy, nil, stSetting)
	cat := &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}

	m1a, r1, _, err := q1.evaluate(maskTarget{table: "users", column: "email", catalog: cat}) // nil db safe
	require.NoError(t, err)
	require.Equal(t, "Hash (SHA-256)", r1.Algorithm)
	m1b, _, _, err := q1.evaluate(maskTarget{table: "orders", column: "contact_email", catalog: cat})
	require.NoError(t, err)
	require.True(t, m1a.Equal(m1b))
	m2, _, _, err := q2.evaluate(maskTarget{table: "users", column: "email", catalog: cat})
	require.NoError(t, err)
	require.False(t, m1a.Equal(m2))

	eval := newMaskingEvaluator(nil, nil, nil)
	eval.querySaltErr = errors.New("entropy unavailable")
	_, _, _, err = eval.evaluate(maskTarget{table: "users", column: "email"})
	require.ErrorContains(t, err, "entropy unavailable")
}

func TestEvaluateExemptionStringOperators(t *testing.T) {
	t.Parallel()
	db := &store.DatabaseMessage{InstanceID: "example-instance", DatabaseName: "example-database"}
	for _, op := range []struct {
		name, expr string
		want       bool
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
	} {
		t.Run(op.name, func(t *testing.T) {
			t.Parallel()
			cond := &expr.Expr{Expression: op.expr}
			_, err := common.ValidateMaskingExemptionCELExpr(cond)
			require.NoError(t, err)
			eval := newMaskingEvaluator(nil, nil, nil)
			exemptions := []*storepb.MaskingExemptionPolicy_Exemption{{Condition: cond}}
			for _, in := range []struct {
				table string
				want  bool
			}{{"orders_archive", op.want}, {"customers", !op.want}} {
				_, _, got, err := eval.evaluate(maskTarget{db: db, schema: "public", table: in.table, column: "email", exemptions: exemptions})
				require.NoError(t, err, in.table)
				require.Equal(t, in.want, got, in.table)
			}
		})
	}
}

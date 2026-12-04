package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func instanceOn(engine storepb.Engine) *store.InstanceMessage {
	return &store.InstanceMessage{
		ResourceID: "inst",
		Metadata:   &storepb.Instance{Engine: engine},
	}
}

func unresolvedSpan() *omnianalysis.ResolvedSpan {
	return &omnianalysis.ResolvedSpan{
		Type: omnianalysis.Select,
		UnresolvedColumnsError: &omnianalysis.UnresolvedColumnsError{
			Relations: []omnianalysis.ColumnResource{
				{Database: "db", Schema: "public", Table: "t"},
			},
		},
	}
}

func TestMaskingBlockedByUnresolvedColumns(t *testing.T) {
	testCases := []struct {
		name     string
		span     *omnianalysis.ResolvedSpan
		instance *store.InstanceMessage
		want     bool
	}{
		{
			name:     "unresolved columns on a masking engine blocks",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     true,
		},
		{
			// CockroachDB shares the PostgreSQL extractor but does not support masking.
			name:     "engine that never masks does not block",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_COCKROACHDB),
			want:     false,
		},
		{
			name:     "resolved span does not block",
			span:     &omnianalysis.ResolvedSpan{Type: omnianalysis.Select},
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil span does not block",
			span:     nil,
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil instance does not block",
			span:     unresolvedSpan(),
			instance: nil,
			want:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, maskingBlockedByUnresolvedColumns(tc.span, tc.instance))
		})
	}
}

// These engines must enforce the signal once their extractors produce it.
func TestMaskingEnginesAgreeWithSignalProducers(t *testing.T) {
	for _, engine := range []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_ORACLE,
		storepb.Engine_MSSQL,
		storepb.Engine_REDSHIFT,
	} {
		require.True(t, maskingBlockedByUnresolvedColumns(unresolvedSpan(), instanceOn(engine)),
			"%s masks, so it must act on the signal once its extractor sets one", engine)
	}
}

func TestColumnsMisalignedWithSpan(t *testing.T) {
	spanOf := func(n int) *omnianalysis.ResolvedSpan {
		return &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: make([]omnianalysis.QuerySpanResult, n)}
	}
	resultOf := func(columns, rows int) *v1pb.QueryResult {
		r := &v1pb.QueryResult{ColumnNames: make([]string, columns)}
		for range rows {
			r.Rows = append(r.Rows, &v1pb.QueryRow{Values: make([]*v1pb.RowValue, columns)})
		}
		return r
	}
	testCases := []struct {
		name   string
		span   *omnianalysis.ResolvedSpan
		result *v1pb.QueryResult
		want   bool
	}{
		{name: "same column count", span: spanOf(3), result: resultOf(3, 2), want: false},
		{name: "more columns than the span resolved", span: spanOf(4), result: resultOf(5, 2), want: true},
		{name: "fewer columns than the span resolved", span: spanOf(3), result: resultOf(2, 2), want: true},
		{name: "no rows", span: spanOf(3), result: resultOf(0, 0), want: false},
		{name: "DML affected rows", span: &omnianalysis.ResolvedSpan{Type: omnianalysis.DML}, result: resultOf(1, 1), want: false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, columnsMisalignedWithSpan(tc.span, tc.result))
		})
	}
}

func TestReturnsPlan(t *testing.T) {
	testCases := []struct {
		engine    storepb.Engine
		statement string
		want      bool
	}{
		{storepb.Engine_MYSQL, "SELECT ssn FROM t", false},
		{storepb.Engine_MYSQL, "EXPLAIN SELECT ssn FROM t", true},
		{storepb.Engine_MYSQL, "# plan it\nEXPLAIN SELECT ssn FROM t", true},
		// MySQL runs the body of an executable comment, and its string holds the
		// comment's first "*/".
		{storepb.Engine_MYSQL, "/*! SELECT ssn, '*/ EXPLAIN' FROM t */", false},
		{storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
		{storepb.Engine_POSTGRES, "/* /* */ EXPLAIN */ SELECT ssn FROM t", false},
		{storepb.Engine_TRINO, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
	}
	for _, tc := range testCases {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			gCtx := omnianalysis.QuerySpanRequest{Catalog: omnianalysis.Catalog{
				GetDatabase: func(_ context.Context, database string) (*omnianalysis.Database, error) {
					table := &metadatapb.TableMetadata{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ssn", Type: "text"}}}
					schema := &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{table}}
					if tc.engine == storepb.Engine_MYSQL {
						schema.Name = ""
					}
					meta := &metadatapb.DatabaseSchemaMetadata{Name: database, Schemas: []*metadatapb.SchemaMetadata{schema}}
					return &omnianalysis.Database{Name: database, Metadata: meta, ObjectCaseSensitive: true}, nil
				},
				ListDatabaseNames: func(context.Context) ([]string, error) { return []string{"db"}, nil },
			}}
			statements, err := parserbase.SplitMultiSQL(tc.engine, tc.statement)
			require.NoError(t, err)
			gCtx.DefaultDatabase, gCtx.DefaultSchema = "db", "public"
			spans, err := parserbase.GetQuerySpan(context.Background(), tc.engine, gCtx, statements)
			require.NoError(t, err)
			require.Len(t, spans, 1)
			require.Equal(t, tc.want, returnsPlan(spans[0]))
		})
	}
}

func TestHasColumnNilAndUnsyncedSchemaSafety(t *testing.T) {
	t.Parallel()
	var nilProvider *maskingDataProvider
	col := &omnianalysis.ColumnResource{Database: "unsynced", Schema: "public", Table: "users", Column: "email"}
	require.False(t, nilProvider.hasColumn(col))

	empty := newEmptyMaskingDataProvider()
	require.False(t, empty.hasColumn(col))
	require.False(t, empty.hasColumn(nil))
}

func TestIsSensitiveColumnChecksResolvedMasker(t *testing.T) {
	t.Parallel()
	envDev := "dev"
	db := &store.DatabaseMessage{
		EffectiveEnvironmentID: &envDev,
		ProjectID:              "proj-1",
		InstanceID:             "inst-1",
		DatabaseName:           "app",
	}
	stSetting := &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)}
	// Rule only masks in prod.
	policy := &storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
			Id:        "r-prod",
			Condition: &expr.Expr{Expression: `resource.environment_id == "prod" && resource.semantic_type == "bb.email"`},
			Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
		}},
	}
	eval := newEmptyMaskingLevelEvaluator().withMaskingRulePolicy(policy).withSemanticTypeSetting(stSetting)
	col := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "email"}

	// In dev, bb.email has no embedded algorithm and no matching rule -> NOT sensitive in WHERE.
	sensitive, err := eval.isSensitiveColumn(db, col, "", &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
	require.NoError(t, err)
	require.False(t, sensitive)

	// In prod, rule matches -> sensitive in WHERE.
	envProd := "prod"
	db.EffectiveEnvironmentID = &envProd
	sensitive, err = eval.isSensitiveColumn(db, col, "", &storepb.ColumnCatalog{SemanticType: masker.EmailSemanticTypeID}, nil)
	require.NoError(t, err)
	require.True(t, sensitive)
}

func TestColumnOnlyClassificationMaskingAndPredicateCheck(t *testing.T) {
	t.Parallel()
	envProd := "prod"
	const classCfgID = "cfg-1"
	db := &store.DatabaseMessage{
		EffectiveEnvironmentID: &envProd,
		ProjectID:              "proj-1",
		InstanceID:             "inst-1",
		DatabaseName:           "app",
	}
	project := &store.ProjectMessage{
		ResourceID: "proj-1",
		Setting:    &storepb.Project{DataClassificationConfigId: classCfgID},
	}
	classSetting := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
			Id: classCfgID,
			Levels: []*storepb.DataClassificationSetting_DataClassificationConfig_Level{
				{Level: 3, Title: "L3"},
			},
			Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{
				"1-2": {Id: "1-2", Title: "Confidential", Level: new(int32(3))},
			},
		}},
	}
	policy := &storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
			Id:        "r-l3",
			Condition: &expr.Expr{Expression: `resource.classification_level >= 3`},
			Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
		}},
	}
	dbMeta := model.NewDatabaseMetadata(
		&metadatapb.DatabaseSchemaMetadata{
			Name: "app",
			Schemas: []*metadatapb.SchemaMetadata{{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "users",
					Columns: []*metadatapb.ColumnMetadata{{Name: "bio"}, {Name: "secret"}},
				}},
			}},
		},
		nil,
		&storepb.DatabaseConfig{
			Schemas: []*storepb.SchemaCatalog{{
				Name: "public",
				Tables: []*storepb.TableCatalog{{
					Name: "users",
					Columns: []*storepb.ColumnCatalog{
						{Name: "secret", Classification: "1-2"},
					},
				}},
			}},
		},
		parserbase.OmniKind(storepb.Engine_POSTGRES),
		true,
	)
	provider := &maskingDataProvider{
		databases: map[string]*store.DatabaseMessage{"app": db},
		schemas:   map[string]*model.DatabaseMetadata{"app": dbMeta},
		projects:  map[string]*store.ProjectMessage{"proj-1": project},
		policies:  map[string]*storepb.MaskingExemptionPolicy{},
	}
	eval := newEmptyMaskingLevelEvaluator().
		withMaskingRulePolicy(policy).
		withDataClassificationSetting(classSetting)
	qrm := &QueryResultMasker{}
	inst := instanceOn(storepb.Engine_POSTGRES)
	ctx := context.Background()

	bioCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "bio"}
	secretCol := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "secret"}

	// Untagged column stays unmasked and allowed in WHERE.
	bioMasker, bioEval, err := qrm.getMaskerForColumnResource(ctx, eval, inst, bioCol, provider, nil)
	require.NoError(t, err)
	require.False(t, masker.MasksValues(bioMasker))
	require.Nil(t, bioEval)

	// Column tagged via ColumnCatalog.classification masks and is refused in WHERE.
	secretMasker, secretEval, err := qrm.getMaskerForColumnResource(ctx, eval, inst, secretCol, provider, nil)
	require.NoError(t, err)
	require.True(t, masker.MasksValues(secretMasker))
	require.NotNil(t, secretEval)
	require.Equal(t, int32(3), secretEval.ClassificationLevel)

	sensitiveCols, err := qrm.getSensitiveColumnsForPredicate(ctx, eval, inst, omnianalysis.ColumnSet{bioCol: true, secretCol: true}, provider, nil)
	require.NoError(t, err)
	require.NotContains(t, sensitiveCols, bioCol)
	require.Contains(t, sensitiveCols, secretCol)
}

func TestValidateMaskingRulePolicyPayload(t *testing.T) {
	t.Parallel()
	makePolicy := func(rules ...*v1pb.MaskingRulePolicy_MaskingRule) *v1pb.Policy {
		return &v1pb.Policy{
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules},
			},
		}
	}

	// Valid v1.1 algorithm rule using resource.semantic_type and resource.schema_name.
	err := validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r1",
		Condition: &expr.Expr{Expression: `resource.schema_name == "pii" && resource.semantic_type == "bb.email"`},
		Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	}))
	require.NoError(t, err)

	// Valid legacy semantic_type rule.
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:           "r2",
		Condition:    &expr.Expr{Expression: `resource.environment_id == "prod"`},
		SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests legacy semantic_type rules
	}))
	require.NoError(t, err)

	// Valid legacy empty-both rule (falls through to column-level evaluation).
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:        "r3",
		Condition: &expr.Expr{Expression: `resource.environment_id == "dev"`},
	}))
	require.NoError(t, err)

	// Reject setting both algorithm and semantic_type on the same rule.
	err = validatePolicyPayload(storepb.Policy_MASKING_RULE, makePolicy(&v1pb.MaskingRulePolicy_MaskingRule{
		Id:           "r4",
		Condition:    &expr.Expr{Expression: `true`},
		SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests rejecting both fields
		Algorithm:    &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{}}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Exact round-trip: converter preserves semantic_type vs algorithm verbatim without rewriting.
	v1Pol := &v1pb.MaskingRulePolicy{
		Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
			{
				Id:           "legacy",
				Condition:    &expr.Expr{Title: "Legacy", Expression: `resource.environment_id == "prod"`},
				SemanticType: masker.DefaultSemanticTypeID, //nolint:staticcheck // tests verbatim legacy round-trip
			},
			{
				Id:        "modern",
				Condition: &expr.Expr{Title: "Modern", Expression: `resource.semantic_type == "bb.email"`},
				Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
			},
		},
	}
	roundTripped := convertToV1PBMaskingRulePolicy(convertToStorePBMskingRulePolicy(v1Pol))
	require.Len(t, roundTripped.Rules, 2)
	require.Equal(t, masker.DefaultSemanticTypeID, roundTripped.Rules[0].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.Nil(t, roundTripped.Rules[0].GetAlgorithm())
	require.Empty(t, roundTripped.Rules[1].GetSemanticType()) //nolint:staticcheck // tests verbatim legacy round-trip
	require.NotNil(t, roundTripped.Rules[1].GetAlgorithm().GetSha256Mask())
}

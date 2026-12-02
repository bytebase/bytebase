package v1

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// TestMaskersAreDisjoint holds the two masking registries apart across every
// engine the build knows.
//
// The query path checks the document masker first and reaches the column masker
// only in the else arm of queryRetry's masking block (sql_service.go), so an
// engine in both sets would take the document path and never be column-masked
// there. Nothing else asserts this; the branch order alone decides it.
func TestMaskersAreDisjoint(t *testing.T) {
	t.Parallel()
	values := storepb.Engine(0).Descriptor().Values()
	document := 0
	for i := range values.Len() {
		engine := storepb.Engine(values.Get(i).Number())
		if getDocumentMasker(engine) == nil {
			continue
		}
		document++
		require.False(t, common.EngineSupportMasking(engine),
			"%v routes to the document masker, so the column masker is never reached", engine)
	}
	require.Equal(t, 3, document, "cosmosdb, mongodb, elasticsearch")
}

func documentMaskingRule(expression string, algorithm *storepb.MaskingAlgorithm) *storepb.MaskingRulePolicy_MaskingRule {
	return &storepb.MaskingRulePolicy_MaskingRule{Id: expression, Condition: &expr.Expr{Expression: expression}, Algorithm: algorithm}
}

// hashMask is a full mask whose output tells it from the default one.
func hashMask() *storepb.MaskingAlgorithm {
	return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_FullMask_{FullMask: &storepb.MaskingAlgorithm_FullMask{Substitution: "#"}}}
}

func documentExemption(expression string) *storepb.MaskingExemptionPolicy_Exemption {
	return &storepb.MaskingExemptionPolicy_Exemption{Members: []string{common.FormatUserEmail("dev@example.com")}, Condition: &expr.Expr{Expression: expression}}
}

// testDocumentMaskingPolicy is the policy of rules for a user who holds
// exemptions in every project.
func testDocumentMaskingPolicy(t *testing.T, rules []*storepb.MaskingRulePolicy_MaskingRule, exemptions ...*storepb.MaskingExemptionPolicy_Exemption) *documentMaskingPolicy {
	t.Helper()
	evaluator, err := newMaskingEvaluator(&storepb.MaskingRulePolicy{Rules: rules}, &storepb.CatalogTagSetting{})
	require.NoError(t, err)
	return &documentMaskingPolicy{
		evaluator: evaluator,
		exemptions: func(string) ([]*storepb.MaskingExemptionPolicy_Exemption, error) {
			return exemptions, nil
		},
	}
}

// testDefaultDocumentMaskingPolicy masks a semantic type in prod with the
// default rules and leaves every other environment unmasked.
func testDefaultDocumentMaskingPolicy(t *testing.T, exemptions ...*storepb.MaskingExemptionPolicy_Exemption) *documentMaskingPolicy {
	t.Helper()
	rules := append([]*storepb.MaskingRulePolicy_MaskingRule{
		documentMaskingRule(`resource.environment_id != "prod"`, masker.RevealAlgorithm()),
	}, masker.DefaultMaskingRules()...)
	return testDocumentMaskingPolicy(t, rules, exemptions...)
}

func documentDatabase(environment string) *store.DatabaseMessage {
	return &store.DatabaseMessage{
		EffectiveEnvironmentID: &environment,
		ProjectID:              "example-project",
		InstanceID:             "example-instance",
		DatabaseName:           "mydb",
	}
}

func documentObjectSchema(properties map[string]*storepb.ObjectSchema) *storepb.ObjectSchema {
	return &storepb.ObjectSchema{
		Type: storepb.ObjectSchema_OBJECT,
		Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: properties}},
	}
}

func TestDocumentMaskingPolicyMaskedSchema(t *testing.T) {
	t.Parallel()
	objectSchema := documentObjectSchema(map[string]*storepb.ObjectSchema{
		"name":  {Type: storepb.ObjectSchema_STRING},
		"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
		"profile": {
			Type:         storepb.ObjectSchema_OBJECT,
			SemanticType: masker.AddressSemanticTypeID,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"ssn": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SSNSemanticTypeID},
			}}},
		},
	})
	tests := []struct {
		description string
		policy      *documentMaskingPolicy
		environment string
		table       string
		// want maps the field paths that keep their semantic type to it.
		want map[string]string
	}{
		{
			description: "default rules in prod",
			policy:      testDefaultDocumentMaskingPolicy(t),
			environment: "prod",
			table:       "users",
			want:        map[string]string{"email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "a Reveal rule for other environments",
			policy:      testDefaultDocumentMaskingPolicy(t),
			environment: "test",
			table:       "users",
		},
		{
			description: "an exemption on the collection",
			policy:      testDefaultDocumentMaskingPolicy(t, documentExemption(`resource.table_name == "users"`)),
			environment: "prod",
			table:       "users",
		},
		{
			description: "an exemption on another collection",
			policy:      testDefaultDocumentMaskingPolicy(t, documentExemption(`resource.table_name == "orders"`)),
			environment: "prod",
			table:       "users",
			want:        map[string]string{"email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "an exemption on a semantic type",
			policy:      testDefaultDocumentMaskingPolicy(t, documentExemption(`resource.tags.bb.semantic_type == "bb.email"`)),
			environment: "prod",
			table:       "users",
			want:        map[string]string{"profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "a rule by collection name masks the collection",
			policy:      testDocumentMaskingPolicy(t, []*storepb.MaskingRulePolicy_MaskingRule{documentMaskingRule(`resource.table_name == "users"`, masker.FullMaskAlgorithm())}),
			environment: "test",
			table:       "users",
			want:        map[string]string{"email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "a rule by collection name leaves other collections",
			policy:      testDocumentMaskingPolicy(t, []*storepb.MaskingRulePolicy_MaskingRule{documentMaskingRule(`resource.table_name == "users"`, masker.FullMaskAlgorithm())}),
			environment: "test",
			table:       "orders",
		},
		{
			description: "a node whose semantic type is unmasked leaves its children to their own",
			policy: testDocumentMaskingPolicy(t, []*storepb.MaskingRulePolicy_MaskingRule{
				documentMaskingRule(`resource.tags.bb.semantic_type == "bb.ssn"`, masker.FullMaskAlgorithm()),
			}),
			environment: "prod",
			table:       "users",
			want:        map[string]string{"profile.ssn": masker.SSNSemanticTypeID},
		},
	}
	for _, tc := range tests {
		t.Run(tc.description, func(t *testing.T) {
			t.Parallel()
			masked, maskers, err := tc.policy.maskedSchema(documentDatabase(tc.environment), tc.table, 0, objectSchema)
			require.NoError(t, err)
			if len(tc.want) == 0 {
				require.Nil(t, masked)
				require.Empty(t, maskers)
				return
			}
			got := map[string]string{}
			var walk func(path string, node *storepb.ObjectSchema)
			walk = func(path string, node *storepb.ObjectSchema) {
				if node.GetSemanticType() != "" {
					got[path] = node.GetSemanticType()
				}
				for name, child := range node.GetStructKind().GetProperties() {
					walk(strings.TrimPrefix(path+"."+name, "."), child)
				}
			}
			walk("", masked)
			require.Equal(t, tc.want, got)
			require.Len(t, maskers, len(tc.want))
			for _, semanticType := range tc.want {
				require.True(t, masker.MasksValues(maskers[semanticType]), semanticType)
			}
			// The schema read from the catalog keeps its tags.
			require.Equal(t, masker.EmailSemanticTypeID, objectSchema.GetStructKind().GetProperties()["email"].GetSemanticType())
		})
	}
}

func TestDocumentMaskerSetRenamesATypeMaskedDifferently(t *testing.T) {
	t.Parallel()
	schema := func() *storepb.ObjectSchema {
		return documentObjectSchema(map[string]*storepb.ObjectSchema{"email": {SemanticType: masker.EmailSemanticTypeID}})
	}
	users, logs, orders := schema(), schema(), schema()
	set := newDocumentMaskerSet()
	set.add("users", users, map[string]masker.Masker{masker.EmailSemanticTypeID: masker.NewFullMasker("xxxx")})
	set.add("logs", logs, map[string]masker.Masker{masker.EmailSemanticTypeID: masker.NewFullMasker("xxxx")})
	set.add("orders", orders, map[string]masker.Masker{masker.EmailSemanticTypeID: masker.NewDefaultFullMasker()})

	semanticType := func(schema *storepb.ObjectSchema) string {
		return schema.GetStructKind().GetProperties()["email"].GetSemanticType()
	}
	require.Equal(t, masker.EmailSemanticTypeID, semanticType(users))
	require.Equal(t, masker.EmailSemanticTypeID, semanticType(logs))
	require.Equal(t, "bb.email (orders)", semanticType(orders))
	require.Equal(t, map[string]masker.Masker{
		masker.EmailSemanticTypeID: masker.NewFullMasker("xxxx"),
		"bb.email (orders)":        masker.NewDefaultFullMasker(),
	}, set.maskers)
}

func TestDocumentMaskerSetRenamesATypeMaskedWithAnotherSubstitution(t *testing.T) {
	t.Parallel()
	innerMasker := func(substitution string) masker.Masker {
		m, err := masker.NewInnerOuterMasker(storepb.MaskingAlgorithm_InnerOuterMask_INNER, 1, 1, substitution)
		require.NoError(t, err)
		return m
	}
	users := documentObjectSchema(map[string]*storepb.ObjectSchema{"email": {SemanticType: masker.EmailSemanticTypeID}})
	orders := documentObjectSchema(map[string]*storepb.ObjectSchema{"email": {SemanticType: masker.EmailSemanticTypeID}})
	set := newDocumentMaskerSet()
	set.add("users", users, map[string]masker.Masker{masker.EmailSemanticTypeID: innerMasker("*")})
	set.add("orders", orders, map[string]masker.Masker{masker.EmailSemanticTypeID: innerMasker("#")})

	require.Equal(t, "bb.email (orders)", orders.GetStructKind().GetProperties()["email"].GetSemanticType())
	require.Len(t, set.maskers, 2)
}

func TestDocumentMaskingPolicyMaskedSchemaByLevel(t *testing.T) {
	t.Parallel()
	objectSchema := documentObjectSchema(map[string]*storepb.ObjectSchema{
		"name":  {Type: storepb.ObjectSchema_STRING},
		"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.EmailSemanticTypeID},
		"profile": {
			Type:         storepb.ObjectSchema_OBJECT,
			SemanticType: masker.AddressSemanticTypeID,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"city": {Type: storepb.ObjectSchema_STRING},
				"ssn":  {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SSNSemanticTypeID},
			}}},
		},
	})
	const document = `{"_id": 1, "name": "n", "email": "e@x", "profile": {"city": "c", "ssn": "s", "zip": "z"}, "unsampled": {"a": ["b", true]}}`
	level3 := levelSemanticType(3)
	levelRule := documentMaskingRule(`resource.tags.bb.level >= 3`, hashMask())
	nameRule := documentMaskingRule(`resource.table_name == "users"`, masker.FullMaskAlgorithm())
	rules := func(rules ...*storepb.MaskingRulePolicy_MaskingRule) []*storepb.MaskingRulePolicy_MaskingRule {
		return rules
	}
	tests := []struct {
		description string
		policy      *documentMaskingPolicy
		level       int32
		// want maps the paths of the masked schema's tagged nodes, "" for the
		// root, to their semantic types.
		want         map[string]string
		wantDocument string
	}{
		{
			description:  "a level rule at its level",
			policy:       testDocumentMaskingPolicy(t, rules(levelRule)),
			level:        3,
			want:         map[string]string{"": level3, "name": level3, "email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
			wantDocument: `{"_id": "#", "name": "#", "email": "#", "profile": "#", "unsampled": {"a": ["#", "#"]}}`,
		},
		{description: "a level rule above the level", policy: testDocumentMaskingPolicy(t, rules(levelRule)), level: 2},
		{description: "a level rule without a level", policy: testDocumentMaskingPolicy(t, rules(levelRule))},
		{description: "an exemption on the level", policy: testDocumentMaskingPolicy(t, rules(levelRule), documentExemption(`resource.tags.bb.level <= 3`)), level: 3},
		{
			description:  "an exemption on a leaf's semantic type",
			policy:       testDocumentMaskingPolicy(t, rules(levelRule), documentExemption(`resource.tags.bb.semantic_type == "bb.email"`)),
			level:        3,
			want:         map[string]string{"": level3, "name": level3, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
			wantDocument: `{"_id": "#", "name": "#", "email": "e@x", "profile": "#", "unsampled": {"a": ["#", "#"]}}`,
		},
		{
			description:  "an exemption on an object's semantic type",
			policy:       testDocumentMaskingPolicy(t, rules(levelRule), documentExemption(`resource.tags.bb.semantic_type == "bb.address"`)),
			level:        3,
			want:         map[string]string{"": level3, "name": level3, "email": masker.EmailSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
			wantDocument: `{"_id": "#", "name": "#", "email": "#", "profile": {"city": "c", "ssn": "#", "zip": "z"}, "unsampled": {"a": ["#", "#"]}}`,
		},
		{
			description: "a semantic type rule before the level rule",
			policy: testDocumentMaskingPolicy(t, rules(
				documentMaskingRule(`resource.tags.bb.semantic_type == "bb.email"`, masker.FullMaskAlgorithm()),
				levelRule,
			)),
			level:        3,
			want:         map[string]string{"": level3, "name": level3, "email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
			wantDocument: `{"_id": "#", "name": "#", "email": "******", "profile": "#", "unsampled": {"a": ["#", "#"]}}`,
		},
		{
			description: "a rule untagged values match without a level masks tagged nodes",
			policy:      testDocumentMaskingPolicy(t, rules(nameRule, levelRule)),
			level:       3,
			want:        map[string]string{"email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "a level rule before it",
			policy:      testDocumentMaskingPolicy(t, rules(levelRule, nameRule)),
			level:       3,
			want:        map[string]string{"": level3, "name": level3, "email": masker.EmailSemanticTypeID, "profile": masker.AddressSemanticTypeID, "profile.ssn": masker.SSNSemanticTypeID},
		},
		{
			description: "a semantic type rule at the level",
			policy: testDocumentMaskingPolicy(t, rules(
				documentMaskingRule(`resource.tags.bb.semantic_type == "bb.email" && resource.tags.bb.level >= 3`, hashMask()),
			)),
			level: 3,
			want:  map[string]string{"email": masker.EmailSemanticTypeID},
		},
	}
	for _, tc := range tests {
		t.Run(tc.description, func(t *testing.T) {
			t.Parallel()
			masked, maskers, err := tc.policy.maskedSchema(documentDatabase("prod"), "users", tc.level, objectSchema)
			require.NoError(t, err)
			if len(tc.want) == 0 {
				require.Nil(t, masked)
				require.Empty(t, maskers)
				return
			}
			got := map[string]string{}
			var walk func(path string, node *storepb.ObjectSchema)
			walk = func(path string, node *storepb.ObjectSchema) {
				if node.GetSemanticType() != "" {
					got[path] = node.GetSemanticType()
				}
				for name, child := range node.GetStructKind().GetProperties() {
					walk(strings.TrimPrefix(path+"."+name, "."), child)
				}
			}
			walk("", masked)
			require.Equal(t, tc.want, got)
			for _, semanticType := range tc.want {
				require.True(t, masker.MasksValues(maskers[semanticType]), semanticType)
			}
			if tc.wantDocument != "" {
				got, err := maskDocumentString(document, masked, maskers)
				require.NoError(t, err)
				requireJSONEqual(t, tc.wantDocument, got)
			}
		})
	}
}

func TestDocumentTableCatalogTakesTheHighestLevel(t *testing.T) {
	t.Parallel()
	level := func(level int32) map[string]*storepb.TagValue {
		return map[string]*storepb.TagValue{masker.LevelTagKey: {Value: &storepb.TagValue_IntValue{IntValue: level}}}
	}
	users := documentObjectSchema(nil)
	config := &storepb.DatabaseConfig{
		Tags: level(1),
		Schemas: []*storepb.SchemaCatalog{{
			Tags: level(2),
			Tables: []*storepb.TableCatalog{
				{Name: "users", ObjectSchema: users, Tags: level(4)},
				{Name: "orders"},
			},
		}},
	}
	objectSchema, got := documentTableCatalog(config, "users")
	require.Same(t, users, objectSchema)
	require.Equal(t, int32(4), got)
	_, got = documentTableCatalog(config, "orders")
	require.Equal(t, int32(2), got)
	objectSchema, got = documentTableCatalog(config, "unlisted")
	require.Nil(t, objectSchema)
	require.Equal(t, int32(2), got)
	_, got = documentTableCatalog(nil, "users")
	require.Zero(t, got)
}

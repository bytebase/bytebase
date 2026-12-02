package v1

import (
	"context"
	"io"
	"os"
	"testing"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	mongodbparser "github.com/bytebase/bytebase/backend/plugin/parser/mongodb"
	"github.com/bytebase/bytebase/backend/store"
)

type mongodbMaskingTestData struct {
	MaskDocument []mongodbMaskDocumentCase `yaml:"maskDocument"`
	CheckBlocked []mongodbCheckBlockedCase `yaml:"checkBlocked"`
}

type mongodbMaskDocumentCase struct {
	Description string `yaml:"description"`
	Schema      string `yaml:"schema"`
	Input       string `yaml:"input"`
	Want        string `yaml:"want"`
}

type mongodbCheckBlockedCase struct {
	Description       string `yaml:"description"`
	AnalysisNil       bool   `yaml:"analysisNil"`
	API               string `yaml:"api"`
	Operation         string `yaml:"operation"`
	Collection        string `yaml:"collection"`
	UnsupportedStage  string `yaml:"unsupportedStage"`
	WantError         bool   `yaml:"wantError"`
	WantErrorContains string `yaml:"wantErrorContains"`
}

func loadMongoDBMaskingTestData(t *testing.T) *mongodbMaskingTestData {
	t.Helper()
	f, err := os.Open("test-data/mongodb_masking.yaml")
	require.NoError(t, err)
	raw, err := io.ReadAll(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	var data mongodbMaskingTestData
	require.NoError(t, yaml.Unmarshal(raw, &data))
	return &data
}

func mustMongoSchema(t *testing.T, schemaName string) *storepb.ObjectSchema {
	t.Helper()
	switch schemaName {
	case "nested":
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"name": {Type: storepb.ObjectSchema_STRING},
						"contact": {
							Type: storepb.ObjectSchema_OBJECT,
							Kind: &storepb.ObjectSchema_StructKind_{
								StructKind: &storepb.ObjectSchema_StructKind{
									Properties: map[string]*storepb.ObjectSchema{
										"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
										"city":  {Type: storepb.ObjectSchema_STRING},
									},
								},
							},
						},
					},
				},
			},
		}
	case "array":
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"tags": {
							Type: storepb.ObjectSchema_ARRAY,
							Kind: &storepb.ObjectSchema_ArrayKind_{
								ArrayKind: &storepb.ObjectSchema_ArrayKind{
									Kind: &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
								},
							},
						},
						"count": {Type: storepb.ObjectSchema_NUMBER},
					},
				},
			},
		}
	case "tagged-node":
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"profile": {
							Type:         storepb.ObjectSchema_OBJECT,
							SemanticType: masker.SensitiveSemanticTypeID,
							Kind: &storepb.ObjectSchema_StructKind_{
								StructKind: &storepb.ObjectSchema_StructKind{
									Properties: map[string]*storepb.ObjectSchema{
										"ssn":     {Type: storepb.ObjectSchema_STRING},
										"address": {Type: storepb.ObjectSchema_STRING},
									},
								},
							},
						},
						"name": {Type: storepb.ObjectSchema_STRING},
					},
				},
			},
		}
	case "extended-json":
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"_id": {
							Type: storepb.ObjectSchema_OBJECT,
							Kind: &storepb.ObjectSchema_StructKind_{
								StructKind: &storepb.ObjectSchema_StructKind{
									Properties: map[string]*storepb.ObjectSchema{
										"$oid": {Type: storepb.ObjectSchema_STRING},
									},
								},
							},
						},
						"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
						"createdAt": {
							Type: storepb.ObjectSchema_OBJECT,
							Kind: &storepb.ObjectSchema_StructKind_{
								StructKind: &storepb.ObjectSchema_StructKind{
									Properties: map[string]*storepb.ObjectSchema{
										"$date": {Type: storepb.ObjectSchema_STRING},
									},
								},
							},
						},
					},
				},
			},
		}
	case "array-level-masked":
		// tags array is masked at the array level (the whole array, or unwound scalar, is masked).
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"tags": {
							Type:         storepb.ObjectSchema_ARRAY,
							SemanticType: masker.SensitiveSemanticTypeID,
							Kind: &storepb.ObjectSchema_ArrayKind_{
								ArrayKind: &storepb.ObjectSchema_ArrayKind{
									Kind: &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING},
								},
							},
						},
						"count": {Type: storepb.ObjectSchema_NUMBER},
					},
				},
			},
		}
	case "array-of-objects":
		// friends is an array of objects where phone is sensitive.
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"friends": {
							Type: storepb.ObjectSchema_ARRAY,
							Kind: &storepb.ObjectSchema_ArrayKind_{
								ArrayKind: &storepb.ObjectSchema_ArrayKind{
									Kind: &storepb.ObjectSchema{
										Type: storepb.ObjectSchema_OBJECT,
										Kind: &storepb.ObjectSchema_StructKind_{
											StructKind: &storepb.ObjectSchema_StructKind{
												Properties: map[string]*storepb.ObjectSchema{
													"name":  {Type: storepb.ObjectSchema_STRING},
													"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}
	case "lookup-joined":
		// users collection with an injected "orders" field (array of objects where total is sensitive).
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{
					Properties: map[string]*storepb.ObjectSchema{
						"name": {Type: storepb.ObjectSchema_STRING},
						"orders": {
							Type: storepb.ObjectSchema_ARRAY,
							Kind: &storepb.ObjectSchema_ArrayKind_{
								ArrayKind: &storepb.ObjectSchema_ArrayKind{
									Kind: &storepb.ObjectSchema{
										Type: storepb.ObjectSchema_OBJECT,
										Kind: &storepb.ObjectSchema_StructKind_{
											StructKind: &storepb.ObjectSchema_StructKind{
												Properties: map[string]*storepb.ObjectSchema{
													"total":  {Type: storepb.ObjectSchema_NUMBER, SemanticType: masker.SensitiveSemanticTypeID},
													"status": {Type: storepb.ObjectSchema_STRING},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}
	case "non-object":
		return &storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{
				StructKind: &storepb.ObjectSchema_StructKind{},
			},
		}
	default:
		require.Failf(t, "unknown schema", "schema %q not found", schemaName)
		return nil
	}
}

func mustMaskableAPI(t *testing.T, api string) parserbase.MongoDBMaskableAPI {
	t.Helper()
	switch api {
	case "unsupported":
		return parserbase.MongoDBMaskableAPIUnsupported
	case "find":
		return parserbase.MongoDBMaskableAPIFind
	case "findOne":
		return parserbase.MongoDBMaskableAPIFindOne
	case "unsupportedRead":
		return parserbase.MongoDBMaskableAPIUnsupportedRead
	case "aggregate":
		return parserbase.MongoDBMaskableAPIAggregate
	default:
		require.Failf(t, "unknown api", "api %q not found", api)
		return parserbase.MongoDBMaskableAPIUnsupported
	}
}

func TestMaskMongoDBDocumentString(t *testing.T) {
	t.Parallel()
	td := loadMongoDBMaskingTestData(t)
	maskers := map[string]masker.Masker{
		masker.SensitiveSemanticTypeID: masker.NewDefaultFullMasker(),
	}

	for _, tc := range td.MaskDocument {
		t.Run(tc.Description, func(t *testing.T) {
			t.Parallel()
			schema := mustMongoSchema(t, tc.Schema)
			got, err := maskDocumentString(tc.Input, schema, maskers)
			require.NoError(t, err)
			requireJSONEqual(t, tc.Want, got)
		})
	}
}

func TestCheckMongoDBRequestBlocked(t *testing.T) {
	t.Parallel()
	td := loadMongoDBMaskingTestData(t)

	for _, tc := range td.CheckBlocked {
		t.Run(tc.Description, func(t *testing.T) {
			t.Parallel()
			var analysis *parserbase.MongoDBAnalysis
			if !tc.AnalysisNil {
				analysis = &parserbase.MongoDBAnalysis{
					API:              mustMaskableAPI(t, tc.API),
					Operation:        tc.Operation,
					Collection:       tc.Collection,
					UnsupportedStage: tc.UnsupportedStage,
				}
			}
			err := checkMongoDBRequestBlocked(analysis)
			if tc.WantError {
				require.Error(t, err)
				if tc.WantErrorContains != "" {
					require.Contains(t, err.Error(), tc.WantErrorContains)
				}
				return
			}
			require.NoError(t, err)
		})
	}
}

// testMongoDBDatabases is an instance where mydb holds users (tagged), orders
// (no schema) and the view usersView on users, and other holds users (tagged),
// read in prod under the default rules.
func testMongoDBDatabases(t *testing.T) *mongoDBDatabases {
	t.Helper()
	return testMongoDBDatabasesOf(testDefaultDocumentMaskingPolicy(t), "prod")
}

func testMongoDBDatabasesOf(policy *documentMaskingPolicy, environment string) *mongoDBDatabases {
	masked := &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{
		Tables: []*storepb.TableCatalog{{Name: "users", ObjectSchema: testMongoDBUsersSchema()}},
	}}}
	databases := map[string]*metadatapb.DatabaseSchemaMetadata{
		"mydb": {Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "orders"}, {Name: "users"}},
			Views:  []*metadatapb.ViewMetadata{{Name: "usersView", Definition: `{"viewOn": "users", "pipeline": []}`}},
		}}},
		"other": {Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{Name: "users"}}}}},
	}
	return &mongoDBDatabases{
		current: "mydb",
		policy:  policy,
		load: func(name string) (*store.DatabaseMessage, *metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error) {
			if databases[name] == nil {
				return nil, nil, nil, nil
			}
			database := documentDatabase(environment)
			database.DatabaseName = name
			return database, databases[name], masked, nil
		},
		loaded: map[string]*mongoDBDatabase{},
	}
}

func testMongoDBUsersSchema() *storepb.ObjectSchema {
	return &storepb.ObjectSchema{
		Type: storepb.ObjectSchema_OBJECT,
		Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{
			Properties: map[string]*storepb.ObjectSchema{
				"name":  {Type: storepb.ObjectSchema_STRING},
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
			},
		}},
	}
}

func TestMongoDBCheckReads(t *testing.T) {
	t.Parallel()
	tests := []struct {
		statement string
		wantError string
	}{
		{statement: `db.users.find()`},
		{statement: `db.orders.find()`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}])`},
		{statement: `db.orders.aggregate([{$graphLookup: {from: "users", startWith: "$u", connectFromField: "u", connectToField: "_id", as: "u"}}])`},
		{statement: `db.orders.aggregate([{$unionWith: "orders"}])`},
		{statement: `db.orders.aggregate([{$unionWith: "users"}])`, wantError: `collection "users" of database "mydb"`},
		{statement: `db.orders.aggregate([{$unionWith: {coll: "users", pipeline: [{$match: {}}]}}])`, wantError: `collection "users"`},
		{statement: `db.orders.aggregate([{$facet: {a: [{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}]}}])`, wantError: `collection "users"`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", pipeline: [{$match: {}}], as: "u"}}])`, wantError: `collection "users"`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "a.b"}}])`, wantError: `collection "users"`},
		{statement: `db.orders.aggregate([{$lookup: {from: {db: "mydb", coll: "users"}, localField: "u", foreignField: "_id", as: "u"}}])`, wantError: `collection "users" of database "mydb"`},
		{statement: `db.orders.aggregate([{$lookup: {from: {db: "other", coll: "users"}, localField: "u", foreignField: "_id", as: "u"}}])`, wantError: `collection "users" of database "other"`},
		{
			statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$lookup: {from: {db: "mydb", coll: "users"}, localField: "v", foreignField: "_id", as: "v"}}])`,
			wantError: `collection "users"`,
		},
		{statement: `db.usersView.find()`, wantError: `collection "users"`},
		{statement: `db.orders.aggregate([{$lookup: {from: "usersView", localField: "u", foreignField: "_id", as: "u"}}])`, wantError: `collection "users"`},
		{statement: `db.users.aggregate([{$lookup: {from: "usersView", localField: "u", foreignField: "_id", as: "u"}}])`, wantError: `collection "users"`},
		{statement: `db.runCommand({aggregate: "orders", pipeline: [{$unionWith: "users"}], cursor: {}})`, wantError: `collection "users"`},
		{statement: `db.users.distinct("email")`, wantError: `collection "users"`},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: tc.statement}, "mydb", "", false)
			require.NoError(t, err)
			require.NotNil(t, span.MongoDBAnalysis)
			err = testMongoDBDatabases(t).checkReads(span.MongoDBAnalysis)
			if tc.wantError == "" {
				require.NoError(t, err)
				return
			}
			var refusal *errMongoDBUncoveredRead
			require.ErrorAs(t, err, &refusal)
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestMongoDBJoinMaskedWithoutSourceSchema(t *testing.T) {
	t.Parallel()
	maskers := map[string]masker.Masker{masker.SensitiveSemanticTypeID: masker.NewDefaultFullMasker()}
	for _, source := range []*storepb.ObjectSchema{nil, {Type: storepb.ObjectSchema_OBJECT}} {
		schema := injectJoinedSchemas(source, []joinedSchema{{asField: "u", schema: testMongoDBUsersSchema()}})
		got, err := maskDocumentString(`{"item": "x", "u": [{"name": "n", "email": "e@x"}]}`, schema, maskers)
		require.NoError(t, err)
		requireJSONEqual(t, `{"item": "x", "u": [{"name": "n", "email": "******"}]}`, got)
	}
}

func TestMongoDBPredicateRefusal(t *testing.T) {
	t.Parallel()
	orders := &storepb.ObjectSchema{Type: storepb.ObjectSchema_OBJECT}
	joinedOverEmail := injectJoinedSchemas(testMongoDBUsersSchema(), []joinedSchema{{asField: "email", schema: orders}})
	joinedUsers := injectJoinedSchemas(nil, []joinedSchema{{asField: "u", schema: testMongoDBUsersSchema()}})
	tests := []struct {
		statement string
		source    *storepb.ObjectSchema
		result    *storepb.ObjectSchema
		want      string
	}{
		{
			// The join overwrites email, but the $match before it reads the source field.
			statement: `db.users.aggregate([{$match: {email: "guess@example.com"}}, {$lookup: {from: "orders", localField: "_id", foreignField: "userId", as: "email"}}])`,
			source:    testMongoDBUsersSchema(),
			result:    joinedOverEmail,
			want:      `using field "email"`,
		},
		{
			statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$match: {"u.email": "guess@example.com"}}])`,
			result:    joinedUsers,
			want:      `using field "u.email"`,
		},
		{
			statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$match: {u: {$elemMatch: {name: "n"}}}}])`,
			result:    injectJoinedSchemas(nil, []joinedSchema{{asField: "u", schema: &storepb.ObjectSchema{Type: storepb.ObjectSchema_OBJECT, SemanticType: masker.SensitiveSemanticTypeID}}}),
			want:      `using field "u"`,
		},
		{
			statement: `db.users.find({name: "n"})`,
			source:    testMongoDBUsersSchema(),
			result:    testMongoDBUsersSchema(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: tc.statement}, "mydb", "", false)
			require.NoError(t, err)
			got := mongoDBPredicateRefusal(span, tc.source, tc.result)
			if tc.want == "" {
				require.Empty(t, got)
				return
			}
			require.Contains(t, got, tc.want)
		})
	}
}

func testMongoDBSpan(t *testing.T, statement string) *parserbase.QuerySpan {
	t.Helper()
	span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: statement}, "mydb", "", false)
	require.NoError(t, err)
	require.NotNil(t, span.MongoDBAnalysis)
	return span
}

func TestMongoDBGuardsFollowRules(t *testing.T) {
	t.Parallel()
	statements := []string{
		`db.users.distinct("email")`,
		`db.users.aggregate([{$group: {_id: "$email"}}])`,
		`db.orders.aggregate([{$unionWith: "users"}])`,
		`db.usersView.find()`,
	}
	tests := []struct {
		description string
		policy      *documentMaskingPolicy
		environment string
		wantRefusal bool
	}{
		{description: "prod", policy: testDefaultDocumentMaskingPolicy(t), environment: "prod", wantRefusal: true},
		{description: "a Reveal rule for other environments", policy: testDefaultDocumentMaskingPolicy(t), environment: "test"},
		{description: "an exemption on the collection", policy: testDefaultDocumentMaskingPolicy(t, documentExemption(`resource.table_name == "users"`)), environment: "prod"},
		{
			description: "a rule on another collection",
			policy:      testDocumentMaskingPolicy(t, []*storepb.MaskingRulePolicy_MaskingRule{documentMaskingRule(`resource.table_name == "orders"`, masker.FullMaskAlgorithm())}),
			environment: "prod",
		},
		{
			description: "a rule on the collection",
			policy:      testDocumentMaskingPolicy(t, []*storepb.MaskingRulePolicy_MaskingRule{documentMaskingRule(`resource.table_name == "users"`, masker.FullMaskAlgorithm())}),
			environment: "test",
			wantRefusal: true,
		},
	}
	for _, tc := range tests {
		for _, statement := range statements {
			t.Run(tc.description+"/"+statement, func(t *testing.T) {
				t.Parallel()
				databases := testMongoDBDatabasesOf(tc.policy, tc.environment)
				analysis := testMongoDBSpan(t, statement).MongoDBAnalysis
				err := databases.checkReads(analysis)
				if err == nil {
					err = databases.checkBlocked(analysis)
				}
				if !tc.wantRefusal {
					require.NoError(t, err)
					return
				}
				var uncovered *errMongoDBUncoveredRead
				var blocked *errMongoDBBlocked
				require.True(t, errors.As(err, &uncovered) || errors.As(err, &blocked), "%v", err)
			})
		}
	}
}

func TestMongoDBPredicateRefusalFollowsRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		description string
		policy      *documentMaskingPolicy
		environment string
		want        string
	}{
		{description: "prod", policy: testDefaultDocumentMaskingPolicy(t), environment: "prod", want: `using field "email" tagged by semantic type "bb.sensitive"`},
		{description: "a Reveal rule for other environments", policy: testDefaultDocumentMaskingPolicy(t), environment: "test"},
		{description: "an exemption on the field", policy: testDefaultDocumentMaskingPolicy(t, documentExemption(`resource.tags.bb.semantic_type == "bb.sensitive"`)), environment: "prod"},
	}
	span := testMongoDBSpan(t, `db.users.find({email: "guess@example.com"})`)
	for _, tc := range tests {
		t.Run(tc.description, func(t *testing.T) {
			t.Parallel()
			source, _, err := tc.policy.maskedSchema(documentDatabase(tc.environment), "users", testMongoDBUsersSchema())
			require.NoError(t, err)
			got := mongoDBPredicateRefusal(span, source, source)
			if tc.want == "" {
				require.Empty(t, got)
				return
			}
			require.Contains(t, got, tc.want)
		})
	}
}

// TestMongoDBMaskingFromStore reads the rules, the exemptions and the catalog
// from the store: a $lookup's joined documents are masked by their own
// collection's rule, and a user's exemption unmasks only the collection it names.
func TestMongoDBMaskingFromStore(t *testing.T) {
	t.Parallel()
	sqlDB, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	_, err := sqlDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
		INSERT INTO instance (resource_id, workspace, environment) VALUES ('mongo', 'default', 'prod');
		INSERT INTO db (instance, name, project) VALUES ('mongo', 'mydb', 'project-a');
	`)
	require.NoError(t, err)
	require.NoError(t, stores.UpdateDBSchema(ctx, "mongo", "mydb", &store.UpdateDBSchemaMessage{Config: &storepb.DatabaseConfig{
		Schemas: []*storepb.SchemaCatalog{{Tables: []*storepb.TableCatalog{
			{Name: "users", ObjectSchema: testMongoDBUsersSchema()},
			{Name: "orders", ObjectSchema: documentObjectSchema(map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.SensitiveSemanticTypeID},
			})},
		}}},
	}}))
	createPolicy := func(resourceType storepb.Policy_Resource, resource string, policyType storepb.Policy_Type, payload proto.Message) {
		bytes, err := protojson.Marshal(payload)
		require.NoError(t, err)
		_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
			Workspace: "default", ResourceType: resourceType, Resource: resource, Type: policyType, Payload: string(bytes), Enforce: true,
		})
		require.NoError(t, err)
	}
	createPolicy(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), storepb.Policy_MASKING_RULE, &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		documentMaskingRule(`resource.table_name == "orders"`, hashMask()),
		documentMaskingRule(`resource.environment_id == "prod" && resource.tags.bb.semantic_type != ""`, masker.FullMaskAlgorithm()),
	}})
	createPolicy(storepb.Policy_PROJECT, common.FormatProject("project-a"), storepb.Policy_MASKING_EXEMPTION, &storepb.MaskingExemptionPolicy{Exemptions: []*storepb.MaskingExemptionPolicy_Exemption{
		documentExemption(`resource.table_name == "users"`),
	}})
	database, err := stores.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: "default", InstanceID: new("mongo"), DatabaseName: new("mydb")})
	require.NoError(t, err)
	require.NotNil(t, database)

	exempted := &store.UserMessage{Email: "dev@example.com"}
	other := &store.UserMessage{Email: "other@example.com"}
	query := func(user *store.UserMessage, statement, document string) *v1pb.QueryResult {
		t.Helper()
		result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: document}}}}}, RowsCount: 1}
		spans := []*parserbase.QuerySpan{testMongoDBSpan(t, statement)}
		require.NoError(t, (&mongoDBMasker{}).maskResults(ctx, stores, database, user, spans, []*v1pb.QueryResult{result}, db.QueryContext{}))
		return result
	}

	lookup := `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}])`
	document := `{"email": "o@x", "u": [{"name": "n", "email": "u@x"}]}`
	requireJSONEqual(t, `{"email": "#", "u": [{"name": "n", "email": "******"}]}`, query(other, lookup, document).Rows[0].Values[0].GetStringValue())
	requireJSONEqual(t, `{"email": "#", "u": [{"name": "n", "email": "u@x"}]}`, query(exempted, lookup, document).Rows[0].Values[0].GetStringValue())

	find := `db.users.find({email: "u@x"})`
	require.Contains(t, query(other, find, `{"email": "u@x"}`).Error, `using field "email"`)
	refused := query(exempted, find, `{"email": "u@x"}`)
	require.Empty(t, refused.Error)
	requireJSONEqual(t, `{"email": "u@x"}`, refused.Rows[0].Values[0].GetStringValue())

	distinct := []*parserbase.QuerySpan{testMongoDBSpan(t, `db.users.distinct("email")`)}
	err = preExecuteMaskingCheck(ctx, stores, storepb.Engine_MONGODB, database, other, distinct)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%v", err)
	require.NoError(t, preExecuteMaskingCheck(ctx, stores, storepb.Engine_MONGODB, database, exempted, distinct))
}

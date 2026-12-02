package v1

import (
	"context"
	"io"
	"os"
	"testing"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	mongodbparser "github.com/bytebase/bytebase/backend/plugin/parser/mongodb"
)

type mongodbMaskingTestData struct {
	MaskDocument []mongodbMaskDocumentCase `yaml:"maskDocument"`
}

type mongodbMaskDocumentCase struct {
	Description string `yaml:"description"`
	Schema      string `yaml:"schema"`
	Input       string `yaml:"input"`
	Want        string `yaml:"want"`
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
										"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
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
									Kind: &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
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
							SemanticType: masker.DefaultSemanticTypeID,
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
						"email": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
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
							SemanticType: masker.DefaultSemanticTypeID,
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
													"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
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
													"total":  {Type: storepb.ObjectSchema_NUMBER, SemanticType: masker.DefaultSemanticTypeID},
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

func TestMaskMongoDBDocumentString(t *testing.T) {
	t.Parallel()
	td := loadMongoDBMaskingTestData(t)
	maskers := map[string]masker.Masker{
		masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker(),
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

func TestMongoDBCheckSpans(t *testing.T) {
	t.Parallel()
	tests := []struct {
		statement string
		wantError string
	}{
		{statement: `db.users.find({name: "a"}, {name: 1})`},
		{statement: `db.users.aggregate([{$match: {name: "a"}}, {$set: {tier: 1}}])`},
		{statement: `db.users.aggregate([{$group: {_id: "$email"}}])`, wantError: `MongoDB aggregate() with stage "$group" on collection "users" is not supported`},
		{statement: `db.users.aggregate([{$set: {leak: "$email"}}])`, wantError: `MongoDB aggregate() with stage "$set" on collection "users" is not supported`},
		{statement: `db.users.find({}, {leak: "$email"})`, wantError: `MongoDB find() with a projection that computes a field on collection "users" is not supported`},
		{statement: `db.users.countDocuments({})`, wantError: `MongoDB operation "countDocuments()" on collection "users" is not supported`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$set: {leak: "$u.email"}}])`, wantError: `the query reads collection "users" of database "mydb"`},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: tc.statement}, "mydb", "", false)
			require.NoError(t, err)
			err = testMongoDBDatabases().checkSpans([]*parserbase.QuerySpan{span})
			if tc.wantError == "" {
				require.NoError(t, err)
				return
			}
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

// testMongoDBDatabases is an instance where mydb holds users (masked), orders
// (no schema) and the view usersView on users, and other holds users (masked).
func testMongoDBDatabases() *mongoDBDatabases {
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
		load: func(name string) (*metadatapb.DatabaseSchemaMetadata, *storepb.DatabaseConfig, error) {
			if databases[name] == nil {
				return nil, nil, nil
			}
			return databases[name], masked, nil
		},
		loaded: map[string]*mongoDBDatabase{},
	}
}

func testMongoDBUsersSchema() *storepb.ObjectSchema {
	object := func(properties map[string]*storepb.ObjectSchema) *storepb.ObjectSchema {
		return &storepb.ObjectSchema{Type: storepb.ObjectSchema_OBJECT, Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: properties}}}
	}
	contact := func() *storepb.ObjectSchema {
		return object(map[string]*storepb.ObjectSchema{
			"phone": {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
			"city":  {Type: storepb.ObjectSchema_STRING},
		})
	}
	return object(map[string]*storepb.ObjectSchema{
		"name":     {Type: storepb.ObjectSchema_STRING},
		"email":    {Type: storepb.ObjectSchema_STRING, SemanticType: masker.DefaultSemanticTypeID},
		"contact":  contact(),
		"contacts": {Type: storepb.ObjectSchema_ARRAY, Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{Kind: contact()}}},
	})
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
			err = testMongoDBDatabases().checkReads(span.MongoDBAnalysis)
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
	maskers := map[string]masker.Masker{masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker()}
	for _, source := range []*storepb.ObjectSchema{nil, {Type: storepb.ObjectSchema_OBJECT}} {
		schema := injectJoinedSchemas(source, []joinedSchema{{asField: "u", schema: testMongoDBUsersSchema()}})
		got, err := maskDocumentString(`{"item": "x", "u": [{"name": "n", "email": "e@x"}]}`, schema, maskers)
		require.NoError(t, err)
		requireJSONEqual(t, `{"item": "x", "u": [{"name": "n", "email": "******"}]}`, got)
	}
}

func TestMongoDBPredicateRefusal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		statement string
		want      string
	}{
		// The join overwrites email, but the $match before it reads the source field.
		{statement: `db.users.aggregate([{$match: {email: "guess@example.com"}}, {$lookup: {from: "orders", localField: "_id", foreignField: "userId", as: "email"}}])`, want: `using field "email"`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$match: {"u.email": "guess@example.com"}}])`, want: `using field "u.email"`},
		{statement: `db.users.find({$expr: {$eq: ["$email", "guess@example.com"]}})`, want: `using field "email"`},
		{statement: `db.users.aggregate([{$match: {$expr: {$eq: ["$email", "guess@example.com"]}}}])`, want: `using field "email"`},
		{statement: `db.users.find({$expr: {$in: ["guess@example.com", {$map: {input: {$objectToArray: "$$ROOT"}, in: "$$this.v"}}]}})`, want: `using "$$ROOT" in query predicate`},
		{statement: `db.users.find({$where: "this.email == 'guess@example.com'"})`, want: `using "$where" in query predicate`},
		{statement: `db.users.find({$expr: {$function: {body: "function(e) { return e == 'g' }", args: ["$email"], lang: "js"}}})`, want: `using "$function" in query predicate`},
		{statement: `db.users.find({$jsonSchema: {properties: {email: {enum: ["guess@example.com"]}}}})`, want: `using "$jsonSchema" in query predicate`},
		{statement: `db.users.find({contact: {$in: [{phone: "555", city: "c"}]}})`, want: `using field "contact", which holds field "contact.phone"`},
		{statement: `db.users.find({contacts: {$elemMatch: {phone: "555"}}})`, want: `using field "contacts", which holds field "contacts.phone"`},
		{statement: `db.users.find({"contacts.0.phone": "555"})`, want: `using field "contacts.0.phone"`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}, {$match: {u: {$elemMatch: {name: "n"}}}}])`, want: `using field "u", which holds field "u.contact.phone"`},
		{statement: `db.users.aggregate([{$redact: {$cond: [{$eq: ["$email", "g"]}, "$$KEEP", "$$PRUNE"]}}])`, want: `using "$redact" in query predicate`},
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "guess", foreignField: "email", as: "u"}}])`, want: `using field "u.email"`},
		{statement: `db.users.aggregate([{$lookup: {from: "orders", localField: "email", foreignField: "guess", as: "o"}}])`, want: `using field "email"`},
		{statement: `db.orders.aggregate([{$graphLookup: {from: "users", startWith: "$guess", connectFromField: "email", connectToField: "email", as: "u"}}])`, want: `using field "u.email"`},
		{statement: `db.users.aggregate([{$setWindowFields: {partitionBy: {$eq: ["$email", "g"]}, output: {n: {$count: {}}}}}])`, want: `using field "email"`},
		{statement: `db.users.find().min({email: "b"}).hint({email: 1})`, want: `using field "email"`},
		{statement: `db.users.find({name: "n", "contact.city": "c", "contacts.city": "c"})`},
		{statement: `db.users.find({$expr: {$eq: ["$name", "n"]}})`},
		{statement: `db.users.aggregate([{$match: {name: "n"}}, {$lookup: {from: "orders", localField: "_id", foreignField: "u", as: "o"}}, {$match: {"o.guess": "g"}}])`},
		{statement: `db.orders.find({$where: "this.guess == 'g'"})`},
		// The join's "as" overwrites localField after the join matched on it.
		{statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}])`},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: tc.statement}, "mydb", "", false)
			require.NoError(t, err)
			err = testMongoDBDatabases().checkSpans([]*parserbase.QuerySpan{span})
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			var refusal *errPredicateRefusal
			require.ErrorAs(t, err, &refusal)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestMaskMongoDBResult(t *testing.T) {
	t.Parallel()
	maskers := map[string]masker.Masker{masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker()}
	schemaOf := func(collection string) (*storepb.ObjectSchema, error) {
		if collection == "users" {
			return testMongoDBUsersSchema(), nil
		}
		return nil, nil
	}
	tests := []struct {
		statement string
		document  string
		want      string
	}{
		{statement: `db.users.find()`, document: `{"name":"n","email":"e@x"}`, want: `{"email":"******","name":"n"}`},
		{
			statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}])`,
			document:  `{"item":"x","u":[{"email":"e@x"}]}`,
			want:      `{"item":"x","u":[{"email":"******"}]}`,
		},
		{statement: `db.orders.find()`, document: `{"email":"e@x"}`, want: `{"email":"e@x"}`},
		// A join of a collection with no schema leaves the document as the driver wrote it.
		{statement: `db.orders.aggregate([{$lookup: {from: "items", localField: "i", foreignField: "_id", as: "i"}}])`, document: `{"z":1,"i":[]}`, want: `{"z":1,"i":[]}`},
		{statement: `db.users.countDocuments({})`, document: `{"email":"e@x"}`, want: `{"email":"e@x"}`},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			span, err := mongodbparser.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, parserbase.Statement{Text: tc.statement}, "mydb", "", false)
			require.NoError(t, err)
			result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: tc.document}}}}}}
			require.NoError(t, maskMongoDBResult(span.MongoDBAnalysis, result, schemaOf, maskers))
			require.Equal(t, tc.want, result.Rows[0].Values[0].GetStringValue())
		})
	}
}

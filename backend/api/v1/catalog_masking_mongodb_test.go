package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/bytebase/omni/document"
	metadatapb "github.com/bytebase/omni/metadata"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// testMongoDBMasking is a database mydb of users, whose email and
// contact.phone are masked, orders, which has no schema, and the view
// usersView on users.
func testMongoDBMasking() *mongoanalysis.Masking {
	users := &document.Schema{Type: document.Object, Properties: map[string]*document.Schema{
		"email":   {Tag: masker.DefaultSemanticTypeID},
		"contact": {Type: document.Object, Properties: map[string]*document.Schema{"phone": {Tag: masker.DefaultSemanticTypeID}}},
	}}
	return mongoanalysis.NewMasking("mydb", func(string) (*document.Database, error) {
		return &document.Database{
			Metadata: &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
				Views: []*metadatapb.ViewMetadata{{Name: "usersView", Definition: `{"viewOn": "users", "pipeline": []}`}},
			}}},
			Tables: []document.Table{{Name: "users", Schema: users}},
		}, nil
	})
}

func testMongoDBSpans(t *testing.T, statement string) []*parserbase.QuerySpan {
	t.Helper()
	spans, err := parserbase.GetQuerySpan(context.Background(), parserbase.GetQuerySpanContext{}, storepb.Engine_MONGODB, []parserbase.Statement{{Text: statement}}, "mydb", "", false)
	require.NoError(t, err)
	return spans
}

func TestCheckMongoDB(t *testing.T) {
	t.Parallel()
	tests := []struct {
		statement string
		want      string
		predicate bool
	}{
		{statement: `db.users.find({name: "a"}, {name: 1})`},
		{statement: `db.users.insertOne({email: "e@x"})`},
		{statement: `db.users.aggregate([{$group: {_id: "$email"}}])`, want: `invalid_argument: MongoDB aggregate() with stage "$group" on collection "users" is not supported for dynamic masking. Supported operations are find(), findOne(), and aggregate() with shape-preserving stages only`},
		{statement: `db.users.find({}, {leak: "$email"})`, want: `invalid_argument: MongoDB find() with a projection that computes a field on collection "users" is not supported for dynamic masking. A projection may only include or exclude fields`},
		{statement: `db.users.countDocuments({})`, want: `invalid_argument: MongoDB operation "countDocuments()" on collection "users" is not supported for dynamic masking in this release. Supported operations are find() and findOne()`},
		{statement: `db.usersView.find()`, want: `invalid_argument: the query reads collection "users" of database "mydb", which has data masking, through a view, another database, $unionWith, $facet, a $lookup pipeline or a $lookup whose "as" is a dotted path; MongoDB dynamic masking supports reading it directly or joining it by localField and foreignField`},
		{statement: `db.users.find({email: "g"})`, want: `using field "email" tagged by semantic type "bb.default" in query predicate is not allowed`, predicate: true},
		{statement: `db.users.find({contact: {phone: "5"}})`, want: `using field "contact", which holds field "contact.phone" tagged by semantic type "bb.default", in query predicate is not allowed`, predicate: true},
		{statement: `db.users.find({$where: "this.email == 'g'"})`, want: `using "$where" in query predicate is not allowed on a collection with fields tagged by a semantic type`, predicate: true},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			err := checkMongoDB(testMongoDBMasking(), testMongoDBSpans(t, tc.statement))
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
			var refusal *errPredicateRefusal
			require.Equal(t, tc.predicate, errors.As(err, &refusal))
			require.Equal(t, !tc.predicate, connect.CodeOf(err) == connect.CodeInvalidArgument)
		})
	}
}

func TestMaskMongoDBResults(t *testing.T) {
	t.Parallel()
	maskers := map[string]masker.Masker{masker.DefaultSemanticTypeID: masker.NewDefaultFullMasker()}
	tests := []struct {
		statement string
		value     string
		want      string
	}{
		{statement: `db.users.find()`, value: `{"name":"n","email":"e@x"}`, want: `{"email":"******","name":"n"}`},
		{
			statement: `db.orders.aggregate([{$lookup: {from: "users", localField: "u", foreignField: "_id", as: "u"}}])`,
			value:     `{"item":"x","u":[{"email":"e@x"}]}`,
			want:      `{"item":"x","u":[{"email":"******"}]}`,
		},
		// A document nothing masks stays as the driver wrote it.
		{statement: `db.orders.find()`, value: `{"z":1,"email":"e@x"}`, want: `{"z":1,"email":"e@x"}`},
		{statement: `db.users.insertOne({})`, value: `{"z":1,"email":"e@x"}`, want: `{"z":1,"email":"e@x"}`},
	}
	for _, tc := range tests {
		t.Run(tc.statement, func(t *testing.T) {
			t.Parallel()
			result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: tc.value}}}}}}
			require.NoError(t, maskMongoDBResults(testMongoDBMasking(), testMongoDBSpans(t, tc.statement), []*v1pb.QueryResult{result}, maskers))
			require.Equal(t, tc.want, result.Rows[0].Values[0].GetStringValue())
		})
	}
}

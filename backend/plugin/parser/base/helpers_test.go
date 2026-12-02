package base

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestOmniResolvedSpan(t *testing.T) {
	require.Nil(t, omniResolvedSpan(nil))
	col := ColumnResource{Instance: "inst", Server: "srv", Database: "db", Schema: "public", Table: "users", Column: "id"}
	dbName, tblName := "db", "missing"
	resolved := omniResolvedSpan(&omnianalysis.ResolvedSpan{
		Type:             omnianalysis.Select,
		ExplainAnalyze:   true,
		SourceColumns:    omnianalysis.ColumnSet{{Database: "db", Table: "users"}: true},
		Results:          []omnianalysis.QuerySpanResult{{Name: "id", SourceColumns: omnianalysis.ColumnSet{col: true}, IsPlainField: true, SelectAsterisk: true, Invisible: true}},
		PredicateColumns: omnianalysis.ColumnSet{col: true},
		NotFoundError:    &omnianalysis.ResourceNotFoundError{Database: &dbName, Table: &tblName},
	})
	require.Equal(t, &QuerySpan{
		Type:             Select,
		ExplainAnalyze:   true,
		SourceColumns:    SourceColumnSet{{Database: "db", Table: "users"}: true},
		Results:          []QuerySpanResult{{Name: "id", SourceColumns: SourceColumnSet{col: true}, IsPlainField: true, SelectAsterisk: true, Invisible: true}},
		PredicateColumns: SourceColumnSet{col: true},
		NotFoundError:    &ResourceNotFoundError{Database: &dbName, Table: &tblName},
	}, resolved)

	// Absent errors stay untyped nils, and empty results stay non-nil.
	noErrSpan := omniResolvedSpan(&omnianalysis.ResolvedSpan{Type: omnianalysis.DML, Results: []omnianalysis.QuerySpanResult{}})
	require.NoError(t, noErrSpan.NotFoundError)
	require.NoError(t, noErrSpan.FunctionNotSupportedError)
	require.NotNil(t, noErrSpan.Results)

	// A lookup error stands in for the span's not-found error.
	lookupErr := errors.New(`ERROR: column "nope" does not exist (SQLSTATE 42703)`)
	require.Equal(t, lookupErr, omniResolvedSpan(&omnianalysis.ResolvedSpan{LookupError: lookupErr}).NotFoundError)
}

func TestOmniSpanError(t *testing.T) {
	notFound := &ResourceNotFoundError{Database: new("app")}
	require.Equal(t, notFound, omniSpanError(errors.Wrap(notFound, "lookup failed")))
	typeErr := &TypeNotSupportedError{Type: "PIVOT"}
	require.Equal(t, typeErr, omniSpanError(errors.Wrap(typeErr, "in cte")))
	wrappedMix := errors.Wrap(MixUserSystemTablesError, "in cte")
	require.Equal(t, wrappedMix, omniSpanError(wrappedMix))
	var syntaxErr *SyntaxError
	require.ErrorAs(t, omniSpanError(&omnianalysis.SyntaxError{Message: "bad"}), &syntaxErr)
	other := errors.New("other")
	require.Equal(t, other, omniSpanError(other))
}

type dummyAST struct{}

func (dummyAST) ASTStartPosition() *storepb.Position { return nil }

// changeExtractorFunc is an omni ChangeExtractor in a function.
type changeExtractorFunc func(omnianalysis.ChangeRequest, []omnianalysis.ParsedStatement) (*omnianalysis.Changes, error)

func (f changeExtractorFunc) ExtractChanges(request omnianalysis.ChangeRequest, statements []omnianalysis.ParsedStatement) (*omnianalysis.Changes, error) {
	return f(request, statements)
}

func TestOmniChanges(t *testing.T) {
	dbMetadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "db1"}, nil, nil, storepb.Engine_POSTGRES, true)
	var nilAST *NodeAST
	asts := []AST{&NodeAST{Node: "node", Text: "DELETE FROM t1"}, nilAST, dummyAST{}}
	var gotRequest omnianalysis.ChangeRequest
	var gotStatements []omnianalysis.ParsedStatement
	extract := changeExtractorFunc(func(request omnianalysis.ChangeRequest, statements []omnianalysis.ParsedStatement) (*omnianalysis.Changes, error) {
		gotRequest, gotStatements = request, statements
		return &omnianalysis.Changes{
			Resources: []omnianalysis.ChangedResource{
				{Database: "db1", Schema: "public", Table: "t1", AffectsData: true},
				{Database: "db2", DatabaseOnly: true},
			},
			DMLStatements: []omnianalysis.DMLStatement{{Text: "DELETE FROM t1;", Shape: "DELETE FROM t1 ;"}, {Text: "UPDATE t2 SET a = 1;", Shape: "UPDATE t2 SET a = ? ;"}},
			DMLCount:      2,
			InsertCount:   3,
		}, nil
	})
	summary, err := omniChanges(extract, "db1", "public", dbMetadata, asts, "the script")
	require.NoError(t, err)

	require.Equal(t, omnianalysis.ChangeRequest{
		DefaultDatabase: "db1",
		DefaultSchema:   "public",
		Database:        &omnianalysis.Database{Name: "db1", Metadata: dbMetadata.GetProto(), ObjectCaseSensitive: true},
		Script:          "the script",
	}, gotRequest)
	// A nil wrapper reaches the engine as a nil node, and a foreign AST as itself.
	require.Equal(t, []omnianalysis.ParsedStatement{
		{Statement: omnianalysis.Statement{Text: "DELETE FROM t1"}, Node: "node"},
		{Node: nil},
		{Node: dummyAST{}},
	}, gotStatements)

	want := model.NewChangedResources(dbMetadata)
	want.AddTable("db1", "public", &storepb.ChangedResourceTable{Name: "t1"}, true)
	want.AddDatabase("db2")
	require.Equal(t, want, summary.ChangedResources)
	require.Equal(t, []string{"DELETE FROM t1;", "UPDATE t2 SET a = 1;"}, summary.DMLStatements)
	require.Equal(t, []string{"DELETE FROM t1 ;", "UPDATE t2 SET a = ? ;"}, summary.DMLShapes)
	require.Equal(t, 2, summary.DMLCount)
	require.Equal(t, 3, summary.InsertCount)

	_, err = omniChanges(changeExtractorFunc(func(request omnianalysis.ChangeRequest, _ []omnianalysis.ParsedStatement) (*omnianalysis.Changes, error) {
		require.Nil(t, request.Database)
		return nil, errors.New("boom")
	}), "db1", "", nil, nil, "")
	require.EqualError(t, err, "boom")
}

func TestOmniCandidates(t *testing.T) {
	for _, tc := range []struct {
		in   omnianalysis.CandidateType
		want CandidateType
	}{
		{omnianalysis.CandidateTypeNone, CandidateTypeNone},
		{omnianalysis.CandidateKeyword, CandidateTypeKeyword},
		{omnianalysis.CandidateType_, CandidateTypeKeyword},
		{omnianalysis.CandidateShowTarget, CandidateTypeKeyword},
		{omnianalysis.CandidateCatalog, CandidateTypeDatabase},
		{omnianalysis.CandidateDatabase, CandidateTypeDatabase},
		{omnianalysis.CandidateSchema, CandidateTypeSchema},
		{omnianalysis.CandidateTable, CandidateTypeTable},
		{omnianalysis.CandidateSynonym, CandidateTypeTable},
		{omnianalysis.CandidateCollection, CandidateTypeTable},
		{omnianalysis.CandidateView, CandidateTypeView},
		{omnianalysis.CandidateMaterializedView, CandidateTypeMaterializedView},
		{omnianalysis.CandidateColumn, CandidateTypeColumn},
		{omnianalysis.CandidateFunction, CandidateTypeFunction},
		{omnianalysis.CandidateMethod, CandidateTypeFunction},
		{omnianalysis.CandidateCursorMethod, CandidateTypeFunction},
		{omnianalysis.CandidateAggStage, CandidateTypeFunction},
		{omnianalysis.CandidateQueryOperator, CandidateTypeFunction},
		{omnianalysis.CandidateBSONHelper, CandidateTypeFunction},
		{omnianalysis.CandidateDbMethod, CandidateTypeFunction},
		{omnianalysis.CandidateRsMethod, CandidateTypeFunction},
		{omnianalysis.CandidateShMethod, CandidateTypeFunction},
		{omnianalysis.CandidateProcedure, CandidateTypeRoutine},
		{omnianalysis.CandidatePackage, CandidateTypeNone},
		{omnianalysis.CandidateSequence, CandidateTypeSequence},
		{omnianalysis.CandidateIndex, CandidateTypeIndex},
		{omnianalysis.CandidateTrigger, CandidateTypeTrigger},
		{omnianalysis.CandidateEvent, CandidateTypeEvent},
		{omnianalysis.CandidateVariable, CandidateTypeSystemVar},
		{omnianalysis.CandidateCharset, CandidateTypeCharset},
		{omnianalysis.CandidateEngine, CandidateTypeEngine},
		{omnianalysis.CandidatePolicy, CandidateTypeNone},
		{omnianalysis.CandidateExtension, CandidateTypeNone},
		{omnianalysis.CandidateLogin, CandidateTypeNone},
		{omnianalysis.CandidateUser, CandidateTypeNone},
		{omnianalysis.CandidateRole, CandidateTypeNone},
		{omnianalysis.CandidateDatabaseLink, CandidateTypeNone},
		{omnianalysis.CandidateConstraint, CandidateTypeNone},
		{omnianalysis.CandidateType(999), CandidateTypeNone},
	} {
		require.Equal(t, tc.want, omniCandidateType(tc.in), "type=%s", tc.in)
	}

	completer := completerFunc(func(omnianalysis.CompletionRequest) []omnianalysis.Candidate {
		return []omnianalysis.Candidate{
			{Text: "ignored", Type: omnianalysis.CandidatePolicy},
			{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t2.id | int"},
			{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t1.id | int", Comment: "pk"},
			{Text: "INT", Type: omnianalysis.CandidateType_},
			{Text: "INT", Type: omnianalysis.CandidateKeyword},
		}
	})
	require.Equal(t, []Candidate{
		{Type: CandidateTypeColumn, Text: "id", Definition: "t1.id | int", Comment: "pk"},
		{Type: CandidateTypeColumn, Text: "id", Definition: "t2.id | int"},
		{Type: CandidateTypeKeyword, Text: "INT"},
	}, omniComplete(context.Background(), completer, CompletionContext{}, "", 0, 0))
}

// completerFunc is an omni Completer in a function.
type completerFunc func(omnianalysis.CompletionRequest) []omnianalysis.Candidate

func (f completerFunc) Complete(_ context.Context, request omnianalysis.CompletionRequest, _ string, _, _ int) []omnianalysis.Candidate {
	return f(request)
}

func TestNodeASTAndExtractNode(t *testing.T) {
	pos := &storepb.Position{Line: 3, Column: 2}
	wrapped := &NodeAST{
		Node:          "select-node",
		Text:          "SELECT 1;",
		StartPosition: pos,
	}
	var a AST = wrapped
	require.Equal(t, pos, a.ASTStartPosition())
	require.Equal(t, "SELECT 1;", wrapped.ASTSource())

	node, ok := ExtractNode[string](a)
	require.True(t, ok)
	require.Equal(t, "select-node", node)

	// Nil interface, typed nil pointer, and wrong AST type all return (zero, false).
	_, ok = ExtractNode[string](nil)
	require.False(t, ok)

	var typedNil *NodeAST
	_, ok = ExtractNode[string](typedNil)
	require.False(t, ok)

	_, ok = ExtractNode[int](a)
	require.False(t, ok)

	_, ok = ExtractNode[string](dummyAST{})
	require.False(t, ok)
}

package base

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestCompletion(t *testing.T) {
	ctx := context.Background()
	request := omnianalysis.CompletionRequest{
		DefaultDatabase: "appdb",
		Catalog:         testCatalog(storepb.Engine_MYSQL, testDatabase("appdb", "", testTable("users", "id")), testDatabase("otherdb", "")),
	}
	got, err := Completion(ctx, storepb.Engine_MYSQL, request, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, Candidate{Type: CandidateTypeTable, Text: "users"})
	require.Contains(t, got, Candidate{Type: CandidateTypeDatabase, Text: "otherdb"})

	// A read-only editor completes only statements that read.
	insert := Candidate{Type: CandidateTypeKeyword, Text: "INSERT"}
	got, err = Completion(ctx, storepb.Engine_MYSQL, request, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.Contains(t, got, insert)
	request.ReadOnly = true
	got, err = Completion(ctx, storepb.Engine_MYSQL, request, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.NotContains(t, got, insert)

	_, err = Completion(ctx, storepb.Engine_REDIS, request, "GET ", 1, 4)
	require.EqualError(t, err, "engine REDIS is not supported")
}

func TestEditorCandidates(t *testing.T) {
	require.Equal(t, []Candidate{
		{Type: CandidateTypeColumn, Text: "id", Definition: "t1.id | int", Comment: "pk"},
		{Type: CandidateTypeColumn, Text: "id", Definition: "t2.id | int"},
		{Type: CandidateTypeKeyword, Text: "INT"},
	}, editorCandidates([]omnianalysis.Candidate{
		{Text: "ignored", Type: omnianalysis.CandidatePolicy},
		{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t2.id | int"},
		{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t1.id | int", Comment: "pk"},
		{Text: "INT", Type: omnianalysis.CandidateType_},
		{Text: "INT", Type: omnianalysis.CandidateKeyword},
	}))

	// The editor shows every omni candidate type but these.
	hidden := map[omnianalysis.CandidateType]bool{
		omnianalysis.CandidateTypeNone: true, omnianalysis.CandidatePackage: true, omnianalysis.CandidatePolicy: true, omnianalysis.CandidateExtension: true, omnianalysis.CandidateLogin: true,
		omnianalysis.CandidateUser: true, omnianalysis.CandidateRole: true, omnianalysis.CandidateDatabaseLink: true, omnianalysis.CandidateConstraint: true,
	}
	for c := omnianalysis.CandidateTypeNone; c <= omnianalysis.CandidateUserVariable; c++ {
		require.Equal(t, hidden[c], candidateTypes[c] == "", c)
	}
}

package lsp

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"
)

func TestEditorCandidates(t *testing.T) {
	require.Equal(t, []editorCandidate{
		{Candidate: omnianalysis.Candidate{Type: omnianalysis.CandidateColumn, Text: "id", Definition: "t1.id | int", Comment: "pk"}, editorType: "COLUMN"},
		{Candidate: omnianalysis.Candidate{Type: omnianalysis.CandidateColumn, Text: "id", Definition: "t2.id | int"}, editorType: "COLUMN"},
		{Candidate: omnianalysis.Candidate{Type: omnianalysis.CandidateType_, Text: "INT"}, editorType: "KEYWORD"},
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

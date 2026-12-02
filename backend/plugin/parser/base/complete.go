package base

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// CandidateType is the type of candidate.
type CandidateType string

const (
	CandidateTypeKeyword          CandidateType = "KEYWORD"
	CandidateTypeDatabase         CandidateType = "DATABASE"
	CandidateTypeSchema           CandidateType = "SCHEMA"
	CandidateTypeTable            CandidateType = "TABLE"
	CandidateTypeFunction         CandidateType = "FUNCTION"
	CandidateTypeView             CandidateType = "VIEW"
	CandidateTypeMaterializedView CandidateType = "MATERIALIZEDVIEW"
	CandidateTypeColumn           CandidateType = "COLUMN"
	CandidateTypeSequence         CandidateType = "SEQUENCE"
)

// candidateTypes maps omni's candidate types to the ones the editor shows; it
// shows no candidate of any other type.
var candidateTypes = map[omnianalysis.CandidateType]CandidateType{
	omnianalysis.CandidateKeyword:          CandidateTypeKeyword,
	omnianalysis.CandidateType_:            CandidateTypeKeyword,
	omnianalysis.CandidateShowTarget:       CandidateTypeKeyword,
	omnianalysis.CandidateCatalog:          CandidateTypeDatabase,
	omnianalysis.CandidateDatabase:         CandidateTypeDatabase,
	omnianalysis.CandidateSchema:           CandidateTypeSchema,
	omnianalysis.CandidateTable:            CandidateTypeTable,
	omnianalysis.CandidateSynonym:          CandidateTypeTable,
	omnianalysis.CandidateCollection:       CandidateTypeTable,
	omnianalysis.CandidateView:             CandidateTypeView,
	omnianalysis.CandidateMaterializedView: CandidateTypeMaterializedView,
	omnianalysis.CandidateColumn:           CandidateTypeColumn,
	omnianalysis.CandidateFunction:         CandidateTypeFunction,
	omnianalysis.CandidateMethod:           CandidateTypeFunction,
	omnianalysis.CandidateCursorMethod:     CandidateTypeFunction,
	omnianalysis.CandidateAggStage:         CandidateTypeFunction,
	omnianalysis.CandidateQueryOperator:    CandidateTypeFunction,
	omnianalysis.CandidateBSONHelper:       CandidateTypeFunction,
	omnianalysis.CandidateDbMethod:         CandidateTypeFunction,
	omnianalysis.CandidateRsMethod:         CandidateTypeFunction,
	omnianalysis.CandidateShMethod:         CandidateTypeFunction,
	omnianalysis.CandidateSequence:         CandidateTypeSequence,
	omnianalysis.CandidateProcedure:        "ROUTINE",
	omnianalysis.CandidateIndex:            "INDEX",
	omnianalysis.CandidateTrigger:          "TRIGGER",
	omnianalysis.CandidateEvent:            "EVENT",
	omnianalysis.CandidateVariable:         "SYSTEMVAR",
	omnianalysis.CandidateUserVariable:     "USERVAR",
	omnianalysis.CandidateCharset:          "CHARSET",
	omnianalysis.CandidateEngine:           "ENGINE",
}

// Candidate is the candidate for auto-completion.
type Candidate struct {
	Text       string
	Type       CandidateType
	Definition string
	Comment    string
}

func (c Candidate) String() string {
	return fmt.Sprintf("%s (%s) %s", c.Text, c.Type, c.Definition)
}

type CompletionContext struct {
	// ReadOnly completes only statements that read.
	ReadOnly          bool
	InstanceID        string
	DefaultDatabase   string
	DefaultSchema     string
	Metadata          GetDatabaseMetadataFunc
	ListDatabaseNames ListDatabaseNamesFunc
}

// HasCompleter reports whether engine completes statements.
func HasCompleter(engine storepb.Engine) bool {
	return has[omnianalysis.Completer](engine)
}

// Completion returns the completion candidates for the statement.
func Completion(ctx context.Context, engine storepb.Engine, cCtx CompletionContext, statement string, caretLine int, caretOffset int) ([]Candidate, error) {
	completer, ok := capability[omnianalysis.Completer](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	return editorCandidates(completer.Complete(ctx, omnianalysis.CompletionRequest{
		ReadOnly:        cCtx.ReadOnly,
		DefaultDatabase: cCtx.DefaultDatabase,
		DefaultSchema:   cCtx.DefaultSchema,
		Catalog:         omniCatalog(cCtx.InstanceID, cCtx.Metadata, cCtx.ListDatabaseNames),
	}, statement, caretLine, caretOffset)), nil
}

// editorCandidates sorts the candidates of a type the editor shows. Of
// duplicates, the first stays.
func editorCandidates(candidates []omnianalysis.Candidate) []Candidate {
	result := make([]Candidate, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		candidate := Candidate{Text: c.Text, Type: candidateTypes[c.Type], Definition: c.Definition, Comment: c.Comment}
		if candidate.Type == "" || seen[candidate.String()] {
			continue
		}
		seen[candidate.String()] = true
		result = append(result, candidate)
	}
	slices.SortFunc(result, func(a, b Candidate) int {
		return cmp.Or(
			cmp.Compare(a.Type, b.Type),
			cmp.Compare(a.Text, b.Text),
			cmp.Compare(a.Definition, b.Definition),
			cmp.Compare(a.Comment, b.Comment),
		)
	})
	return result
}

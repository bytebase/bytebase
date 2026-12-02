package base

import (
	"fmt"

	omnianalysis "github.com/bytebase/omni/analysis"
)

// CandidateType is the type of candidate.
type CandidateType string

const (
	CandidateTypeNone             CandidateType = "NONE"
	CandidateTypeKeyword          CandidateType = "KEYWORD"
	CandidateTypeDatabase         CandidateType = "DATABASE"
	CandidateTypeSchema           CandidateType = "SCHEMA"
	CandidateTypeTable            CandidateType = "TABLE"
	CandidateTypeForeignTable     CandidateType = "FOREIGNTABLE"
	CandidateTypeRoutine          CandidateType = "ROUTINE"
	CandidateTypeFunction         CandidateType = "FUNCTION"
	CandidateTypeView             CandidateType = "VIEW"
	CandidateTypeMaterializedView CandidateType = "MATERIALIZEDVIEW"
	CandidateTypeColumn           CandidateType = "COLUMN"
	CandidateTypeEngine           CandidateType = "ENGINE"
	CandidateTypeTrigger          CandidateType = "TRIGGER"
	CandidateTypeUserVar          CandidateType = "USERVAR"
	CandidateTypeSystemVar        CandidateType = "SYSTEMVAR"
	CandidateTypeEvent            CandidateType = "EVENT"
	CandidateTypeIndex            CandidateType = "INDEX"
	CandidateTypeCharset          CandidateType = "CHARSET"
	CandidateTypeSequence         CandidateType = "SEQUENCE"
)

// Candidate is the candidate for auto-completion.
type Candidate struct {
	Text       string
	Type       CandidateType
	Definition string
	Comment    string
	// The smaller the number, the higher the priority.
	Priority int
}

func (c Candidate) TextWithPriority() string {
	return fmt.Sprintf("%d.%s", c.Priority, c.Text)
}

func (c Candidate) String() string {
	return fmt.Sprintf("%s (%s) %s", c.Text, c.Type, c.Definition)
}

type SceneType string

const (
	SceneTypeAll   SceneType = "ALL"
	SceneTypeQuery SceneType = "QUERY"
)

type CompletionContext struct {
	Scene             SceneType
	InstanceID        string
	DefaultDatabase   string
	DefaultSchema     string
	Metadata          GetDatabaseMetadataFunc
	ListDatabaseNames ListDatabaseNamesFunc
}

// omniCandidateType maps an omni analysis.CandidateType to a Bytebase CandidateType.
// Unmapped types (including CandidateTypeNone) return CandidateTypeNone.
func omniCandidateType(t omnianalysis.CandidateType) CandidateType {
	switch t {
	case omnianalysis.CandidateKeyword, omnianalysis.CandidateType_, omnianalysis.CandidateShowTarget:
		return CandidateTypeKeyword
	case omnianalysis.CandidateCatalog, omnianalysis.CandidateDatabase:
		return CandidateTypeDatabase
	case omnianalysis.CandidateSchema:
		return CandidateTypeSchema
	case omnianalysis.CandidateTable, omnianalysis.CandidateSynonym, omnianalysis.CandidateCollection:
		return CandidateTypeTable
	case omnianalysis.CandidateView:
		return CandidateTypeView
	case omnianalysis.CandidateMaterializedView:
		return CandidateTypeMaterializedView
	case omnianalysis.CandidateColumn:
		return CandidateTypeColumn
	case omnianalysis.CandidateFunction,
		omnianalysis.CandidateMethod,
		omnianalysis.CandidateCursorMethod,
		omnianalysis.CandidateAggStage,
		omnianalysis.CandidateQueryOperator,
		omnianalysis.CandidateBSONHelper,
		omnianalysis.CandidateDbMethod,
		omnianalysis.CandidateRsMethod,
		omnianalysis.CandidateShMethod:
		return CandidateTypeFunction
	case omnianalysis.CandidateProcedure:
		return CandidateTypeRoutine
	case omnianalysis.CandidateSequence:
		return CandidateTypeSequence
	case omnianalysis.CandidateIndex:
		return CandidateTypeIndex
	case omnianalysis.CandidateTrigger:
		return CandidateTypeTrigger
	case omnianalysis.CandidateEvent:
		return CandidateTypeEvent
	case omnianalysis.CandidateVariable:
		return CandidateTypeSystemVar
	case omnianalysis.CandidateUserVariable:
		return CandidateTypeUserVar
	case omnianalysis.CandidateCharset:
		return CandidateTypeCharset
	case omnianalysis.CandidateEngine:
		return CandidateTypeEngine
	default:
		return CandidateTypeNone
	}
}

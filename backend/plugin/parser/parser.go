package parser

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	lru "github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// SplitMultiSQL returns the script's non-empty statements and where each
// starts. A script that is not blank but holds no statement, such as one of
// only comments, is one statement with a zero Start, so it still runs.
func SplitMultiSQL(engine storepb.Engine, script string) ([]omnianalysis.QuerySpanStatement, error) {
	var statements []omnianalysis.Statement
	if splitter, ok := Capability[omnianalysis.StrictSplitter](engine); ok {
		var err error
		if statements, err = splitter.SplitStrict(script); err != nil {
			return nil, err
		}
		if len(statements) == 0 && strings.TrimSpace(script) != "" {
			return []omnianalysis.QuerySpanStatement{{Text: script}}, nil
		}
	} else if splitter, ok := Capability[omnianalysis.Splitter](engine); ok {
		statements = splitter.Split(script)
	} else {
		return nil, unsupported(engine)
	}
	positions := omnianalysis.NewPositions(script)
	var result []omnianalysis.QuerySpanStatement
	for _, s := range statements {
		if !s.Empty {
			result = append(result, omnianalysis.QuerySpanStatement{Text: script[s.Start:s.End], Start: positions.At(s.Start)})
		}
	}
	return result, nil
}

// ParseStatements parses the script and returns its non-empty statements.
func ParseStatements(engine storepb.Engine, script string) ([]omnianalysis.ParsedStatement, error) {
	parser, ok := Capability[omnianalysis.Parser](engine)
	if !ok {
		return nil, errors.Errorf("engine %s is not supported for ParseStatements", engine)
	}
	parsed, err := parser.Parse(script)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(parsed, func(p omnianalysis.ParsedStatement) bool { return p.Empty }), nil
}

// StorePosition is an omni position as Bytebase stores and reports it.
func StorePosition(p omnianalysis.Position) *storepb.Position {
	return &storepb.Position{Line: int32(p.Line), Column: int32(p.Column)}
}

// GetStatementTypes returns each type of the statements once, in the order it
// first appears. A statement the engine does not name is
// STATEMENT_TYPE_UNSPECIFIED, so it fails closed.
func GetStatementTypes(engine storepb.Engine, statements []omnianalysis.ParsedStatement) ([]storepb.StatementType, error) {
	classifier, ok := Capability[omnianalysis.StatementClassifier](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	var types []storepb.StatementType
	for _, statement := range statements {
		for _, t := range classifier.StatementTypes(statement) {
			// omni names its statement types after storepb's.
			statementType := storepb.StatementType(storepb.StatementType_value[t.String()])
			if !slices.Contains(types, statementType) {
				types = append(types, statementType)
			}
		}
	}
	return types, nil
}

// GetQuerySpan resolves one span for each statement, in order. A statement
// with no position starts the script.
func GetQuerySpan(ctx context.Context, engine storepb.Engine, request omnianalysis.QuerySpanRequest, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
	resolver, ok := Capability[omnianalysis.QuerySpanResolver](engine)
	if !ok || len(statements) == 0 {
		return nil, nil
	}
	positioned := make([]omnianalysis.QuerySpanStatement, 0, len(statements))
	for _, s := range statements {
		positioned = append(positioned, omnianalysis.QuerySpanStatement{Text: s.Text, Start: cmp.Or(s.Start, omnianalysis.Position{Line: 1, Column: 1})})
	}
	if get := request.Catalog.GetDatabase; get != nil {
		// Each database is read once per script.
		databases := map[string]*omnianalysis.Database{}
		request.Catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
			if database, ok := databases[name]; ok {
				return database, nil
			}
			database, err := get(ctx, name)
			if err != nil {
				return nil, err
			}
			databases[name] = database
			return database, nil
		}
	}
	spans, err := resolver.QuerySpans(ctx, request, positioned)
	if err != nil {
		return nil, querySpanError(err)
	}
	return spans, nil
}

// querySpanError returns the not-found or unsupported-type error inside err,
// which carries less noise, or err.
// TODO(d): remove resource not found error checks.
func querySpanError(err error) error {
	var resourceNotFound *omnianalysis.ResourceNotFoundError
	if errors.As(err, &resourceNotFound) {
		return resourceNotFound
	}
	var typeNotSupported *omnianalysis.TypeNotSupportedError
	if errors.As(err, &typeNotSupported) {
		return typeNotSupported
	}
	return err
}

// ValidateSQLForEditor reports whether the script can run in read-only mode
// and whether every statement returns data.
//
// An engine with no validator answers "read-only, all queries return data".
// That default suits the callers who only route or format with it; a caller
// that must REFUSE a write has to ask HasQueryValidator first, because here the
// answer for such an engine is a default rather than a verdict.
func ValidateSQLForEditor(engine storepb.Engine, statement string) (bool, bool, error) {
	validator, ok := Capability[omnianalysis.QueryValidator](engine)
	if !ok {
		return true, true, nil
	}
	return validator.ValidateQuery(statement)
}

// HasQueryValidator reports whether engine has a read-only query validator, so
// a caller can tell ValidateSQLForEditor's verdict apart from its no-validator
// default.
func HasQueryValidator(engine storepb.Engine) bool {
	return has[omnianalysis.QueryValidator](engine)
}

// Execution returns how engine runs what a caller sends it.
func Execution(engine storepb.Engine) omnianalysis.Execution {
	if describer, ok := Capability[omnianalysis.ExecutionDescriber](engine); ok {
		return describer.Execution()
	}
	return omnianalysis.Execution{}
}

// ChangeSummary is what a script changes.
type ChangeSummary struct {
	omnianalysis.Changes
	ChangedResources *model.ChangedResources
}

// ExtractChangedResources extracts the changed resources from the SQL.
func ExtractChangedResources(engine storepb.Engine, currentDatabase string, currentSchema string, dbMetadata *model.DatabaseMetadata, statements []omnianalysis.ParsedStatement, script string) (*ChangeSummary, error) {
	extractor, ok := Capability[omnianalysis.ChangeExtractor](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	changes, err := extractor.ExtractChanges(omnianalysis.ChangeRequest{
		DefaultDatabase: currentDatabase,
		DefaultSchema:   currentSchema,
		Database:        dbMetadata.Omni(),
		Script:          script,
	}, statements)
	if err != nil {
		return nil, err
	}
	return &ChangeSummary{Changes: *changes, ChangedResources: model.NewChangedResources(dbMetadata, changes.Resources...)}, nil
}

const (
	// SyntaxErrorTitle is the error title for syntax error.
	SyntaxErrorTitle         string = "Syntax error"
	StatementSyntaxErrorCode int32  = 201
	InternalErrorCode        int32  = 1
)

type checksKey struct {
	engine    storepb.Engine
	statement string
}

type checksResult struct {
	once       sync.Once
	statements []omnianalysis.ParsedStatement
	advices    []*storepb.Advice
}

// checksCache holds recent StatementsForChecks results, because a plan check's
// review and report, and a release check, parse the same script moments apart.
var (
	checksMu    sync.Mutex
	checksCache = lru.NewLRU[checksKey, *checksResult](8, nil, 3*time.Minute)
)

// StatementsForChecks parses statement for SQL review, or returns the advice
// its parse error becomes. Callers share the result and must not modify it.
func StatementsForChecks(engine storepb.Engine, statement string) ([]omnianalysis.ParsedStatement, []*storepb.Advice) {
	key := checksKey{engine: engine, statement: statement}
	checksMu.Lock()
	result, ok := checksCache.Get(key)
	if !ok {
		result = &checksResult{}
		checksCache.Add(key, result)
	}
	checksMu.Unlock()
	result.once.Do(func() {
		statements, err := ParseStatements(engine, statement)
		if err != nil {
			result.advices = convertErrorToAdvice(err)
			return
		}
		result.statements = statements
	})
	return result.statements, result.advices
}

func convertErrorToAdvice(err error) []*storepb.Advice {
	if syntaxErr, ok := err.(*omnianalysis.SyntaxError); ok {
		return []*storepb.Advice{
			{
				Status:        storepb.Advice_ERROR,
				Code:          StatementSyntaxErrorCode,
				Title:         SyntaxErrorTitle,
				Content:       syntaxErr.Message,
				StartPosition: StorePosition(syntaxErr.Position),
			},
		}
	}
	return []*storepb.Advice{
		{
			Status:        storepb.Advice_ERROR,
			Code:          InternalErrorCode,
			Title:         SyntaxErrorTitle,
			Content:       err.Error(),
			StartPosition: nil,
		},
	}
}

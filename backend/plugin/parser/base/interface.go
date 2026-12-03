package base

import (
	"sync"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/pkg/errors"
	"github.com/zeebo/xxh3"

	lsp "github.com/bytebase/lsp-protocol"
	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

type isAllDMLCacheKey struct {
	engine storepb.Engine
	hash   uint64
}

var (
	isAllDMLCacheMu sync.Mutex
	isAllDMLCache   = func() *lru.Cache[isAllDMLCacheKey, func() bool] {
		cache, err := lru.New[isAllDMLCacheKey, func() bool](1024)
		if err != nil {
			panic(err)
		}
		return cache
	}()
)

// ValidateSQLForEditor validates the SQL statement for editor.
// We support the following SQLs:
// 1. EXPLAIN statement, except EXPLAIN ANALYZE
// 2. SELECT statement
// We also support CTE with SELECT statements, but not with DML statements.
// The first bool indicates whether the query can run in read-only mode, and the second bool determines whether all queries return data.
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

// GetLiteralWriter returns the writer of engine's SQL literals, or nil.
func GetLiteralWriter(engine storepb.Engine) omnianalysis.LiteralWriter {
	writer, _ := Capability[omnianalysis.LiteralWriter](engine)
	return writer
}

// CreateDatabaseRequest is a database to create and the options it is created with.
type CreateDatabaseRequest = omnianalysis.CreateDatabaseRequest

// CheckCreateDatabase returns an error for a database engine refuses to create
// for request. An engine with no creator requires a character set and a
// collation.
func CheckCreateDatabase(engine storepb.Engine, request CreateDatabaseRequest) error {
	creator, ok := Capability[omnianalysis.DatabaseCreator](engine)
	if !ok {
		return omnianalysis.RequireCharacterSetAndCollation(engine.String(), request)
	}
	return creator.CheckCreateDatabase(request)
}

// CreateDatabaseStatement returns the name of the database engine creates for
// request and the script that creates it.
func CreateDatabaseStatement(engine storepb.Engine, request CreateDatabaseRequest) (string, string, error) {
	creator, ok := Capability[omnianalysis.DatabaseCreator](engine)
	if !ok {
		return "", "", errors.Errorf("unsupported database type %s", engine)
	}
	return omnianalysis.CreatedDatabaseName(creator, request), creator.CreateDatabase(request), nil
}

// BackupCommentRequest is a backup table and the source its comment records.
type BackupCommentRequest = omnianalysis.BackupCommentRequest

// BackupCommentStatement returns the statement that records a backup table's
// source in its comment, or "" for an engine that records none.
func BackupCommentStatement(engine storepb.Engine, request BackupCommentRequest) (string, error) {
	commenter, ok := Capability[omnianalysis.BackupCommenter](engine)
	if !ok {
		return "", nil
	}
	return commenter.BackupComment(request)
}

// ExtractChangedResources extracts the changed resources from the SQL.
func ExtractChangedResources(engine storepb.Engine, currentDatabase string, currentSchema string, dbMetadata *model.DatabaseMetadata, statements []ParsedStatement, script string) (*ChangeSummary, error) {
	extractor, ok := Capability[omnianalysis.ChangeExtractor](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	changes, err := extractor.ExtractChanges(omnianalysis.ChangeRequest{
		DefaultDatabase: currentDatabase,
		DefaultSchema:   currentSchema,
		Database:        dbMetadata.Omni(),
		Script:          script,
	}, OmniParsedStatements(statements))
	if err != nil {
		return nil, err
	}
	return &ChangeSummary{Changes: *changes, ChangedResources: model.NewChangedResources(dbMetadata, changes.Resources...)}, nil
}

// Diagnose returns the script's diagnostics, never nil: publishing them as JSON
// null instead of an empty array does not clear the LSP client's earlier ones.
func Diagnose(engine storepb.Engine, script string) []lsp.Diagnostic {
	result := []lsp.Diagnostic{}
	if diagnoser, ok := Capability[omnianalysis.Diagnoser](engine); ok {
		for _, d := range diagnoser.Diagnose(script) {
			result = append(result, lsp.Diagnostic{
				Range:    lspRange(d.LSPRange(script)),
				Severity: lsp.DiagnosticSeverity(d.Severity),
				Source:   "Syntax check",
				Message:  d.Message,
			})
		}
	}
	return result
}

// GetStatementRanges returns the ranges of the statements an editor highlights.
// Start is inclusive and end is exclusive. Character is 0-based UTF-16 code unit offset, Line is 0-based line number.
func GetStatementRanges(engine storepb.Engine, script string) []lsp.Range {
	var result []lsp.Range
	if ranger, ok := Capability[omnianalysis.StatementRanger](engine); ok {
		for _, r := range ranger.StatementRanges(script) {
			result = append(result, lspRange(r))
		}
	}
	return result
}

func lspRange(r omnianalysis.LSPRange) lsp.Range {
	return lsp.Range{Start: lsp.Position(r.Start), End: lsp.Position(r.End)}
}

// IsAllDML checks if all statements are DML (INSERT, UPDATE, DELETE, MERGE).
// Returns false for unsupported engines or parse errors (conservative approach).
// Results are cached to avoid repeated parsing of the same statement.
// Safe for concurrent calls with the same statement.
func IsAllDML(engine storepb.Engine, statement string) bool {
	key := isAllDMLCacheKey{engine: engine, hash: xxh3.HashString(statement)}

	isAllDMLCacheMu.Lock()
	isAllDML, ok := isAllDMLCache.Get(key)
	if !ok {
		isAllDML = sync.OnceValue(func() bool { return isAllDMLImpl(engine, statement) })
		isAllDMLCache.Add(key, isAllDML)
	}
	isAllDMLCacheMu.Unlock()
	return isAllDML()
}

func isAllDMLImpl(engine storepb.Engine, statement string) bool {
	stmts, err := ParseStatements(engine, statement)
	if err != nil {
		return false
	}
	types, err := GetStatementTypes(engine, stmts)
	if err != nil || len(types) == 0 {
		return false
	}
	for _, t := range types {
		switch t {
		case storepb.StatementType_INSERT, storepb.StatementType_UPDATE, storepb.StatementType_DELETE, storepb.StatementType_MERGE:
			// DML statement, continue
		default:
			return false
		}
	}
	return true
}

// ChangeSummary is what a script changes.
type ChangeSummary struct {
	omnianalysis.Changes
	ChangedResources *model.ChangedResources
}

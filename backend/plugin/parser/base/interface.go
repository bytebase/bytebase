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
	validator, ok := capability[omnianalysis.QueryValidator](engine)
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
	writer, _ := capability[omnianalysis.LiteralWriter](engine)
	return writer
}

// CreateDatabaseRequest is a database to create and the options it is created with.
type CreateDatabaseRequest = omnianalysis.CreateDatabaseRequest

// CheckCreateDatabase returns an error for a database engine refuses to create
// for request. An engine with no creator requires a character set and a
// collation.
func CheckCreateDatabase(engine storepb.Engine, request CreateDatabaseRequest) error {
	creator, ok := capability[omnianalysis.DatabaseCreator](engine)
	if !ok {
		return omnianalysis.RequireCharacterSetAndCollation(engine.String(), request)
	}
	return creator.CheckCreateDatabase(request)
}

// CreateDatabaseStatement returns the name of the database engine creates for
// request and the script that creates it.
func CreateDatabaseStatement(engine storepb.Engine, request CreateDatabaseRequest) (string, string, error) {
	creator, ok := capability[omnianalysis.DatabaseCreator](engine)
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
	commenter, ok := capability[omnianalysis.BackupCommenter](engine)
	if !ok {
		return "", nil
	}
	return commenter.BackupComment(request)
}

// ExtractChangedResources extracts the changed resources from the SQL.
func ExtractChangedResources(engine storepb.Engine, currentDatabase string, currentSchema string, dbMetadata *model.DatabaseMetadata, asts []AST, statement string) (*ChangeSummary, error) {
	extractor, ok := capability[omnianalysis.ChangeExtractor](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	return omniChanges(extractor, currentDatabase, currentSchema, dbMetadata, asts, statement)
}

func omniChanges(extractor omnianalysis.ChangeExtractor, database, schema string, dbMetadata *model.DatabaseMetadata, asts []AST, script string) (*ChangeSummary, error) {
	request := omnianalysis.ChangeRequest{DefaultDatabase: database, DefaultSchema: schema, Script: script}
	if dbMetadata != nil {
		request.Database = omniDatabase(dbMetadata.DatabaseName(), dbMetadata)
	}
	changes, err := extractor.ExtractChanges(request, OmniParsedStatements(asts))
	if err != nil {
		return nil, err
	}
	summary := &ChangeSummary{
		ChangedResources: model.NewChangedResources(dbMetadata),
		DMLCount:         changes.DMLCount,
		InsertCount:      changes.InsertCount,
	}
	for _, resource := range changes.Resources {
		if resource.DatabaseOnly {
			summary.ChangedResources.AddDatabase(resource.Database)
			continue
		}
		summary.ChangedResources.AddTable(resource.Database, resource.Schema, &storepb.ChangedResourceTable{Name: resource.Table}, resource.AffectsData)
	}
	for _, dml := range changes.DMLStatements {
		summary.DMLStatements = append(summary.DMLStatements, dml.Text)
		summary.DMLShapes = append(summary.DMLShapes, dml.Shape)
	}
	return summary, nil
}

// Diagnose returns the script's diagnostics, never nil: publishing them as JSON
// null instead of an empty array does not clear the LSP client's earlier ones.
func Diagnose(engine storepb.Engine, script string) []lsp.Diagnostic {
	result := []lsp.Diagnostic{}
	if diagnoser, ok := capability[omnianalysis.Diagnoser](engine); ok {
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
	if ranger, ok := capability[omnianalysis.StatementRanger](engine); ok {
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
	types, err := GetStatementTypes(engine, ExtractASTs(stmts))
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

type ChangeSummary struct {
	ChangedResources *model.ChangedResources
	// DMLStatements holds the text of every DML statement whose rows can be estimated, in order.
	// A statement that runs after the sheet changes the search path starts with the statement
	// that restores it, which the driver splits off and runs before the EXPLAIN.
	DMLStatements []string
	// DMLShapes holds the shape of each DMLStatements entry: statements of one
	// shape differ only in literals, spacing, and comments.
	DMLShapes []string
	// DMLCount counts the DML statements, including those DMLStatements omits.
	DMLCount int
	// InsertCount counts the rows of INSERT ... VALUES statements.
	InsertCount int
	// SkippedStatements counts the statements the extractor could not read, whose
	// changes ChangedResources misses.
	SkippedStatements int
}

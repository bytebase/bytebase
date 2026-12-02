package base

import (
	"context"
	"fmt"
	"reflect"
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

type isAllDMLResult struct {
	sync.Mutex
	computed bool
	value    bool
}

var (
	isAllDMLCacheMu sync.Mutex
	isAllDMLCache   = func() *lru.Cache[isAllDMLCacheKey, *isAllDMLResult] {
		cache, err := lru.New[isAllDMLCacheKey, *isAllDMLResult](1024)
		if err != nil {
			panic(err)
		}
		return cache
	}()
)

var (
	registryMu sync.Mutex
	engines    = make(map[storepb.Engine]Engine)
)

// Engine defines the parser capabilities an engine plugin registers.
// Any nil field is omitted.
type Engine struct {
	Split          func(statement string) ([]Statement, error)
	Parse          func(statement string) ([]ParsedStatement, error)
	StatementTypes func(asts []AST) ([]StatementTypeWithPosition, error)
	// StatementRanges returns the ranges of the statements an editor highlights.
	StatementRanges func(ctx context.Context, sCtx StatementRangeContext, statement string) ([]Range, error)
	Diagnose        func(ctx context.Context, dCtx DiagnoseContext, statement string) ([]Diagnostic, error)
	Complete        func(ctx context.Context, cCtx CompletionContext, statement string, caretLine int, caretOffset int) ([]Candidate, error)
	ValidateQuery   func(statement string) (bool, bool, error)
	// QuerySpan resolves a single pre-split statement's span.
	QuerySpan func(ctx context.Context, gCtx GetQuerySpanContext, stmt Statement, database, schema string, ignoreCaseSensitive bool) (*QuerySpan, error)
	// QuerySpans resolves a whole script's non-empty statements in one call and
	// takes precedence over QuerySpan.
	QuerySpans func(ctx context.Context, gCtx GetQuerySpanContext, statements []Statement, database, schema string, ignoreCaseSensitive bool) ([]*QuerySpan, error)
	// Explain returns the statement that plans a single statement; see ExplainStatement.
	Explain              func(statement string, format ExplainFormat) (string, error)
	ExtractChanged       func(database, schema string, dbMetadata *model.DatabaseMetadata, asts []AST, statement string) (*ChangeSummary, error)
	TransformDMLToSelect func(ctx context.Context, tCtx TransformContext, statement string, sourceDatabase string, targetDatabase string, tablePrefix string) ([]BackupStatement, error)
	GenerateRestoreSQL   func(ctx context.Context, rCtx RestoreContext, statement string, backupItem *storepb.PriorBackupDetail_Item) (string, error)
	DatabaseCreator      omnianalysis.DatabaseCreator
	BackupCommenter      omnianalysis.BackupCommenter
	LiteralWriter        omnianalysis.LiteralWriter
}

// Register registers every non-nil capability in spec for each target engine.
// It panics if any capability is already registered for a target engine.
func Register(spec Engine, targetEngines ...storepb.Engine) {
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, engine := range targetEngines {
		cur := engines[engine]
		mergeEngine(&cur, spec, engine)
		engines[engine] = cur
	}
}

// mergeEngine copies spec's non-nil capabilities onto cur. Every Engine field is
// a func or an interface, so reflect's IsNil applies to each.
func mergeEngine(cur *Engine, spec Engine, engine storepb.Engine) {
	target, source := reflect.ValueOf(cur).Elem(), reflect.ValueOf(spec)
	for i := range source.NumField() {
		if source.Field(i).IsNil() {
			continue
		}
		if !target.Field(i).IsNil() {
			panic(fmt.Sprintf("parser/base: %s registered twice for %s", source.Type().Field(i).Name, engine))
		}
		target.Field(i).Set(source.Field(i))
	}
}

// ValidateSQLForEditor validates the SQL statement for editor.
// We support the following SQLs:
// 1. EXPLAIN statement, except EXPLAIN ANALYZE
// 2. SELECT statement
// We also support CTE with SELECT statements, but not with DML statements.
// The first bool indicates whether the query can run in read-only mode, and the second bool determines whether all queries return data.
//
// An engine with no registered validator answers "read-only, all queries
// return data". That default suits the callers who only route or format with
// it; a caller that must REFUSE a write has to ask HasQueryValidator first,
// because here the answer for such an engine is a default rather than a
// verdict.
func ValidateSQLForEditor(engine storepb.Engine, statement string) (bool, bool, error) {
	f := engines[engine].ValidateQuery
	if f == nil {
		return true, true, nil
	}
	return f(statement)
}

// HasQueryValidator reports whether a read-only query validator is registered
// for engine, so a caller can tell ValidateSQLForEditor's verdict apart from
// its no-validator default.
//
// Lock-free like every other lookup here: capabilities are registered from
// package init functions before any request runs.
func HasQueryValidator(engine storepb.Engine) bool {
	return engines[engine].ValidateQuery != nil
}

// HasCompleter reports whether a completer is registered for engine.
func HasCompleter(engine storepb.Engine) bool {
	return engines[engine].Complete != nil
}

// HasBackupGenerator reports whether the prior-backup statement generator is
// registered for engine.
func HasBackupGenerator(engine storepb.Engine) bool {
	return engines[engine].TransformDMLToSelect != nil
}

// GetLiteralWriter returns the writer of engine's SQL literals, or nil.
func GetLiteralWriter(engine storepb.Engine) omnianalysis.LiteralWriter {
	return engines[engine].LiteralWriter
}

// CreateDatabaseRequest is a database to create and the options it is created with.
type CreateDatabaseRequest = omnianalysis.CreateDatabaseRequest

// CheckCreateDatabase returns an error for a database engine refuses to create
// for request. An engine with no creator requires a character set and a
// collation.
func CheckCreateDatabase(engine storepb.Engine, request CreateDatabaseRequest) error {
	creator := engines[engine].DatabaseCreator
	if creator == nil {
		return omnianalysis.RequireCharacterSetAndCollation(engine.String(), request)
	}
	return creator.CheckCreateDatabase(request)
}

// CreateDatabaseStatement returns the name of the database engine creates for
// request and the script that creates it.
func CreateDatabaseStatement(engine storepb.Engine, request CreateDatabaseRequest) (string, string, error) {
	creator := engines[engine].DatabaseCreator
	if creator == nil {
		return "", "", errors.Errorf("unsupported database type %s", engine)
	}
	return omnianalysis.CreatedDatabaseName(creator, request), creator.CreateDatabase(request), nil
}

// BackupCommentRequest is a backup table and the source its comment records.
type BackupCommentRequest = omnianalysis.BackupCommentRequest

// BackupCommentStatement returns the statement that records a backup table's
// source in its comment, or "" for an engine that records none.
func BackupCommentStatement(engine storepb.Engine, request BackupCommentRequest) (string, error) {
	commenter := engines[engine].BackupCommenter
	if commenter == nil {
		return "", nil
	}
	return commenter.BackupComment(request)
}

// ExtractChangedResources extracts the changed resources from the SQL.
func ExtractChangedResources(engine storepb.Engine, currentDatabase string, currentSchema string, dbMetadata *model.DatabaseMetadata, asts []AST, statement string) (*ChangeSummary, error) {
	f := engines[engine].ExtractChanged
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported", engine)
	}
	return f(currentDatabase, currentSchema, dbMetadata, asts, statement)
}

// SplitMultiSQL splits statement into a slice of the single SQL.
func SplitMultiSQL(engine storepb.Engine, statement string) ([]Statement, error) {
	f := engines[engine].Split
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported", engine)
	}
	return f(statement)
}

// Completion returns the completion candidates for the statement.
func Completion(ctx context.Context, engine storepb.Engine, cCtx CompletionContext, statement string, caretLine int, caretOffset int) ([]Candidate, error) {
	f := engines[engine].Complete
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported", engine)
	}
	return f(ctx, cCtx, statement, caretLine, caretOffset)
}

// Diagnose returns the diagnostics for the statement. The diagnostics never be nil, and may not be empty although the error is not nil.
// A non-nil result matters: publishing diagnostics as JSON null instead of an empty array
// does not clear previously published diagnostics on the LSP client.
func Diagnose(ctx context.Context, dCtx DiagnoseContext, engine storepb.Engine, statement string) ([]Diagnostic, error) {
	f := engines[engine].Diagnose
	if f == nil {
		return []Diagnostic{}, nil
	}
	diagnostics, err := f(ctx, dCtx, statement)
	if diagnostics == nil {
		diagnostics = []Diagnostic{}
	}
	return diagnostics, err
}

// GetStatementRanges returns a list of ranges for the statement.
// Start is inclusive and end is exclusive. Character is 0-based UTF-16 code unit offset, Line is 0-based line number.
func GetStatementRanges(ctx context.Context, sCtx StatementRangeContext, engine storepb.Engine, statement string) ([]Range, error) {
	f := engines[engine].StatementRanges
	if f == nil {
		return []lsp.Range{}, nil
	}
	return f(ctx, sCtx, statement)
}

// GetQuerySpan gets the span of a query from pre-split statements.
// The interface will return the query spans with non-critical errors, or return an error if the query is invalid.
// Callers should split the SQL first using SplitMultiSQL and pass the resulting []Statement.
func GetQuerySpan(ctx context.Context, gCtx GetQuerySpanContext, engine storepb.Engine, statements []Statement, database, schema string, ignoreCaseSensitive bool) ([]*QuerySpan, error) {
	var nonEmpty []Statement
	for _, stmt := range statements {
		if !stmt.Empty {
			nonEmpty = append(nonEmpty, stmt)
		}
	}
	if spans := engines[engine].QuerySpans; spans != nil {
		results, err := spans(ctx, gCtx, nonEmpty, database, schema, ignoreCaseSensitive)
		if err != nil {
			return nil, querySpanError(err)
		}
		return results, nil
	}
	f := engines[engine].QuerySpan
	if f == nil {
		return nil, nil
	}
	var results []*QuerySpan
	for _, stmt := range nonEmpty {
		result, err := f(ctx, gCtx, stmt, database, schema, ignoreCaseSensitive)
		if err != nil {
			return nil, querySpanError(err)
		}
		results = append(results, result)
	}
	return results, nil
}

// querySpanError returns the not-found or unsupported-type error inside err,
// which carries less noise, or err.
// TODO(d): remove resource not found error checks.
func querySpanError(err error) error {
	var resourceNotFound *ResourceNotFoundError
	if errors.As(err, &resourceNotFound) {
		return resourceNotFound
	}
	var typeNotSupported *TypeNotSupportedError
	if errors.As(err, &typeNotSupported) {
		return typeNotSupported
	}
	return err
}

// TransformDMLToSelect transforms the DML statement to SELECT statement.
func TransformDMLToSelect(ctx context.Context, engine storepb.Engine, tCtx TransformContext, statement string, sourceDatabase string, targetDatabase string, tablePrefix string) ([]BackupStatement, error) {
	f := engines[engine].TransformDMLToSelect
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported", engine)
	}
	return f(ctx, tCtx, statement, sourceDatabase, targetDatabase, tablePrefix)
}

func GenerateRestoreSQL(ctx context.Context, engine storepb.Engine, rCtx RestoreContext, statement string, backupItem *storepb.PriorBackupDetail_Item) (string, error) {
	f := engines[engine].GenerateRestoreSQL
	if f == nil {
		return "", errors.Errorf("engine %s is not supported", engine)
	}
	return f(ctx, rCtx, statement, backupItem)
}

// ParseStatements parses the SQL statement and returns ParsedStatement objects with both text and AST.
func ParseStatements(engine storepb.Engine, statement string) ([]ParsedStatement, error) {
	f := engines[engine].Parse
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported for ParseStatements", engine)
	}
	return f(statement)
}

// GetStatementTypes returns each type of the statements in the ASTs once, in
// the order it first appears.
func GetStatementTypes(engine storepb.Engine, asts []AST) ([]storepb.StatementType, error) {
	typed, err := GetStatementTypesWithPosition(engine, asts)
	if err != nil {
		return nil, err
	}
	return uniqueStatementTypes(typed), nil
}

// GetStatementTypesWithPosition returns the type of each statement in the
// ASTs, in order, with its one-based end line and its text. A statement the
// engine does not name is STATEMENT_TYPE_UNSPECIFIED.
func GetStatementTypesWithPosition(engine storepb.Engine, asts []AST) ([]StatementTypeWithPosition, error) {
	f := engines[engine].StatementTypes
	if f == nil {
		return nil, errors.Errorf("engine %s is not supported", engine)
	}
	return f(asts)
}

// IsAllDML checks if all statements are DML (INSERT, UPDATE, DELETE, MERGE).
// Returns false for unsupported engines or parse errors (conservative approach).
// Results are cached to avoid repeated parsing of the same statement.
// Safe for concurrent calls with the same statement.
func IsAllDML(engine storepb.Engine, statement string) bool {
	key := isAllDMLCacheKey{engine: engine, hash: xxh3.HashString(statement)}

	isAllDMLCacheMu.Lock()
	result, ok := isAllDMLCache.Get(key)
	if !ok {
		result = &isAllDMLResult{}
		isAllDMLCache.Add(key, result)
	}
	isAllDMLCacheMu.Unlock()

	result.Lock()
	defer result.Unlock()
	if result.computed {
		return result.value
	}
	result.value = isAllDMLImpl(engine, statement)
	result.computed = true
	return result.value
}

func isAllDMLImpl(engine storepb.Engine, statement string) bool {
	stmts, err := ParseStatements(engine, statement)
	if err != nil {
		return false
	}
	asts := ExtractASTs(stmts)
	if len(asts) == 0 {
		return false
	}
	types, err := GetStatementTypes(engine, asts)
	if err != nil {
		return false
	}
	if len(types) == 0 {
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

type StatementRangeContext struct{}

type Range = lsp.Range

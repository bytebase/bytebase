package query

import (
	"context"
	"log/slog"
	"sort"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

// StatementAccess is what one statement accesses.
type StatementAccess struct {
	omnianalysis.StatementAccess
	// Span is the span the access is read from, on an engine that states a
	// statement's access on its span alone. It is nil on any other engine.
	Span *omnianalysis.ResolvedSpan
}

// SpanAccesses returns what statements access, as their spans state it.
func SpanAccesses(spans []*omnianalysis.ResolvedSpan) []StatementAccess {
	accesses := make([]StatementAccess, 0, len(spans))
	for _, span := range spans {
		access := StatementAccess{Span: span}
		if span != nil {
			access.StatementAccess = omnianalysis.StatementAccess{
				Type:              span.Type,
				Database:          span.Database,
				ExplainAnalyze:    span.ExplainAnalyze,
				Tables:            span.SourceColumns,
				TablesBehindViews: span.TablesBehindViews,
			}
		}
		accesses = append(accesses, access)
	}
	return accesses
}

// statementResolver resolves the statements one execution runs. fresh asks for
// them again after a metadata sync. With an error it returns those before the
// first statement that cannot be resolved.
type statementResolver[T any] func(ctx context.Context, fresh bool) ([]T, error)

// execution resolves what the statements of one execution access and where
// their result columns come from.
type execution struct {
	statements []omnianalysis.QuerySpanStatement
	// multiStatement marks statements of a script of several. One can change the
	// session schema for those after it (e.g. SET search_path), which the access
	// check cannot track, so it checks DML and DDL at the database level. SUP-222.
	multiStatement bool
	// accesses is nil on an engine that states a statement's access on its
	// span alone.
	accesses statementResolver[StatementAccess]
	spans    statementResolver[*omnianalysis.ResolvedSpan]
}

// script resolves a script's statements together, whether they run as one
// execution or as several.
type script struct {
	accesses *scriptResolver[StatementAccess]
	spans    *scriptResolver[*omnianalysis.ResolvedSpan]
}

func (e Env) newScript(instance *store.InstanceMessage, database *store.DatabaseMessage, statements []omnianalysis.QuerySpanStatement, schema string) script {
	s := script{spans: &scriptResolver[*omnianalysis.ResolvedSpan]{
		resolve: func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			return BuildSpans(ctx, e.Store, e.schemas.get, instance, database, statements, schema)
		},
		statements: statements,
	}}
	if parser.ResolvesAccess(instance.Metadata.GetEngine()) {
		s.accesses = &scriptResolver[StatementAccess]{
			resolve: func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]StatementAccess, error) {
				return BuildAccesses(ctx, e.Store, e.schemas.get, instance, database, statements, schema)
			},
			statements: statements,
		}
	}
	return s
}

// execution is the execution that runs the statements from i up to j.
func (s script) execution(i, j int) execution {
	statements := s.spans.statements
	run := execution{statements: statements[i:j], multiStatement: len(statements) > 1, spans: s.spans.between(i, j)}
	if s.accesses != nil {
		run.accesses = s.accesses.between(i, j)
	}
	return run
}

// scriptResolver resolves a script's statements together although each may run
// as an execution of its own, since they run on one session: a statement that
// switches the session's database or schema (USE, SET search_path) switches it
// for the statements after it.
type scriptResolver[T any] struct {
	resolve    func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]T, error)
	statements []omnianalysis.QuerySpanStatement
	loaded     bool
	// resolved are the statements before the first one that cannot be
	// resolved, whose error is err.
	resolved []T
	err      error
}

// between resolves the script's statements from i up to j.
func (s *scriptResolver[T]) between(i, j int) statementResolver[T] {
	return func(ctx context.Context, fresh bool) ([]T, error) {
		if !s.loaded || fresh {
			s.load(ctx)
		}
		switch {
		case j <= len(s.resolved):
			return s.resolved[i:j], nil
		case s.err != nil:
			return s.resolved[min(i, len(s.resolved)):], s.err
		default:
			// An engine without a resolver.
			return nil, nil
		}
	}
}

// load resolves the script. Resolution stops at the first statement that
// cannot be resolved, so a script that fails is resolved again up to that
// statement, found by bisection: the statements before it still run, as they
// did one by one.
func (s *scriptResolver[T]) load(ctx context.Context) {
	s.loaded = true
	if s.resolved, s.err = s.resolve(ctx, s.statements); s.err == nil {
		return
	}
	if len(s.statements) == 1 {
		s.resolved = nil
		return
	}
	failing := sort.Search(len(s.statements), func(n int) bool {
		_, err := s.resolve(ctx, s.statements[:n+1])
		return err != nil
	})
	if failing == len(s.statements) {
		// The script failed and none of its prefixes did: a lookup error that
		// did not repeat. Report it for every statement.
		s.resolved = nil
		return
	}
	var err error
	if s.resolved, err = s.resolve(ctx, s.statements[:failing]); err != nil {
		s.resolved, s.err = nil, err
		return
	}
	_, s.err = s.resolve(ctx, s.statements[:failing+1])
}

// catalogError is a failure to read the synced schemas, as against a statement
// they do not explain.
type catalogError struct {
	err error
}

func (e *catalogError) Error() string { return e.err.Error() }
func (e *catalogError) Unwrap() error { return e.err }

// spanRequest is the request that resolves statements on database, and a
// function that returns the catalogError the resolution met, if any.
func spanRequest(stores *store.Store, getSchema parser.GetDBSchemaFunc, instance *store.InstanceMessage, database *store.DatabaseMessage, schema string) (omnianalysis.QuerySpanRequest, func() error) {
	request := parser.SpanRequest(stores, getSchema, instance, database.DatabaseName, schema)
	return request, watchCatalog(&request.Catalog)
}

// watchCatalog returns a function that returns the catalogError catalog's
// lookups met from here on, if any. An engine may report one as an object it
// did not find.
func watchCatalog(catalog *omnianalysis.Catalog) func() error {
	var failed error
	note := func(err error) {
		if err != nil {
			failed = &catalogError{err: err}
		}
	}
	list, get := catalog.ListDatabaseNames, catalog.GetDatabase
	catalog.ListDatabaseNames = func(ctx context.Context) ([]string, error) {
		names, err := list(ctx)
		note(err)
		return names, err
	}
	catalog.GetDatabase = func(ctx context.Context, name string) (*omnianalysis.Database, error) {
		found, err := get(ctx, name)
		note(err)
		return found, err
	}
	// Only an engine with database links has these two.
	if get := catalog.GetInstanceDatabase; get != nil {
		catalog.GetInstanceDatabase = func(ctx context.Context, instanceID, name string) (*omnianalysis.Database, error) {
			found, err := get(ctx, instanceID, name)
			note(err)
			return found, err
		}
	}
	if get := catalog.GetLinkedDatabase; get != nil {
		catalog.GetLinkedDatabase = func(ctx context.Context, instanceID, link, schema string) (*omnianalysis.Database, error) {
			found, err := get(ctx, instanceID, link, schema)
			note(err)
			return found, err
		}
	}
	return func() error { return failed }
}

// BuildAccesses resolves what statements access, on any engine.
func BuildAccesses(
	ctx context.Context,
	stores *store.Store,
	getSchema parser.GetDBSchemaFunc,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	statements []omnianalysis.QuerySpanStatement,
	schema string,
) ([]StatementAccess, error) {
	engine := instance.Metadata.GetEngine()
	if !parser.ResolvesAccess(engine) {
		spans, err := BuildSpans(ctx, stores, getSchema, instance, database, statements, schema)
		if err != nil {
			return nil, err
		}
		return SpanAccesses(spans), nil
	}
	request, catalogFailure := spanRequest(stores, getSchema, instance, database, schema)
	resolved, err := parser.GetStatementAccesses(ctx, engine, request, statements)
	if failure := catalogFailure(); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, explainUnsynced(ctx, stores, database, err)
	}
	backups, err := backupSchema(ctx, getSchema, instance, database)
	if err != nil {
		slog.Debug("failed to replace backup table with source", log.BBError(err))
	}
	accesses := make([]StatementAccess, 0, len(resolved))
	for _, access := range resolved {
		if backups != nil {
			access.Tables = generateNewSourceColumnSet(engine, access.Tables, backups)
		}
		accesses = append(accesses, StatementAccess{StatementAccess: *access})
	}
	return accesses, nil
}

// BuildSpans resolves the spans of statements for access checks and masking.
func BuildSpans(
	ctx context.Context,
	stores *store.Store,
	getSchema parser.GetDBSchemaFunc,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	statements []omnianalysis.QuerySpanStatement,
	schema string,
) ([]*omnianalysis.ResolvedSpan, error) {
	engine := instance.Metadata.GetEngine()
	request, catalogFailure := spanRequest(stores, getSchema, instance, database, schema)
	spans, err := parser.GetQuerySpan(ctx, engine, request, statements)
	if failure := catalogFailure(); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, explainUnsynced(ctx, stores, database, err)
	}
	// With a backup table replaced by its source, the source's grants and
	// masking policies apply to it. On an error the spans keep the backup.
	backups, err := backupSchema(ctx, getSchema, instance, database)
	if err != nil {
		slog.Debug("failed to replace backup table with source", log.BBError(err))
	}
	if backups != nil {
		for _, span := range spans {
			remapBackupTableColumns(engine, span, backups)
		}
	}
	return spans, nil
}

// backupSchema returns the schema of database that holds backup tables, whose
// comments name their source tables, or nil when it has none.
func backupSchema(ctx context.Context, getSchema parser.GetDBSchemaFunc, instance *store.InstanceMessage, database *store.DatabaseMessage) (*omnianalysis.SchemaLookup, error) {
	engine := instance.Metadata.GetEngine()
	if !holdsBackupTables(engine, database.DatabaseName) {
		return nil, nil
	}
	dbMetadata, err := getSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, err
	}
	return getSchemaMetadata(engine, dbMetadata), nil
}

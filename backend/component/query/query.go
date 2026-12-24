// Package query runs SQL Editor queries and exports: it resolves the spans of
// the statements, checks access through the caller's AccessCheck, refuses reads
// of sensitive columns, executes, and masks the results.
package query

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	omnidriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

// Env holds the services a query reads besides its request.
type Env struct {
	Store   *store.Store
	License *enterprise.LicenseService
	Syncer  *schemasync.Syncer

	schemas *requestSchemas
	// maskingLicensed is whether the license covers masking, by instance.
	maskingLicensed map[string]bool
}

// NewEnv returns the Env of one request, which loads each database's schema and
// checks the masking license once. A new request needs its own to read the
// current ones.
func NewEnv(stores *store.Store, license *enterprise.LicenseService, syncer *schemasync.Syncer) Env {
	return Env{Store: stores, License: license, Syncer: syncer, schemas: newRequestSchemas(stores.GetDBSchema), maskingLicensed: make(map[string]bool)}
}

// requestSchemas loads each database's schema once for the steps of a request.
type requestSchemas struct {
	load   parser.GetDBSchemaFunc
	loaded map[store.FindDBSchemaMessage]*store.DatabaseMetadata
}

func newRequestSchemas(load parser.GetDBSchemaFunc) *requestSchemas {
	return &requestSchemas{load: load, loaded: make(map[store.FindDBSchemaMessage]*store.DatabaseMetadata)}
}

func (s *requestSchemas) get(ctx context.Context, find *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) {
	if schema, ok := s.loaded[*find]; ok {
		return schema, nil
	}
	schema, err := s.load(ctx, find)
	if err != nil {
		return nil, err
	}
	s.loaded[*find] = schema
	return schema, nil
}

// AccessCheck refuses spans the user may not read. isExplain marks an explain
// request, and multiStatement a statement of a batch that can change the
// session schema mid-batch.
type AccessCheck func(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, user *store.UserMessage, spans []*omnianalysis.ResolvedSpan, isExplain bool, statements []omnianalysis.QuerySpanStatement, requestSchema string, multiStatement bool) error

// Run runs statement and stops at the first statement that fails. The error is
// in both the returned results and the error, and the caller decides which to
// report.
func (e Env) Run(
	ctx context.Context,
	user *store.UserMessage,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	driver db.Driver,
	statement string,
	queryContext db.QueryContext,
	optionalAccessCheck AccessCheck,
) ([]*v1pb.QueryResult, []*omnianalysis.ResolvedSpan, time.Duration, error) {
	statements, err := splitScript(instance, statement)
	// A script-scoped engine's statements share state, as a SQL Server variable lives as long
	// as its batch ("DECLARE @meta int = 1; SELECT @meta"), so the script is split for its
	// spans and executed whole.
	var qm *queryMasker
	if err != nil || parser.Execution(instance.Metadata.GetEngine()).ScriptScoped {
		results, spans, duration, err := e.executeStatements(ctx, user, instance, database, driver, statements, e.executionSpans(instance, database, statements, queryContext.Schema), statement, queryContext, optionalAccessCheck, len(statements) > 1, &qm)
		if len(results) == 0 {
			results = resultForTimeout(statement, err)
		}
		return results, spans, duration, err
	}

	// A multi-statement batch can change the session schema mid-batch (e.g. SET search_path),
	// which the per-statement access check below cannot track; flag it so DML/DDL falls back
	// to the database-level check. SUP-222.
	multiStatement := len(statements) > 1

	var allResults []*v1pb.QueryResult
	var allSpans []*omnianalysis.ResolvedSpan
	var totalDuration time.Duration

	script := &scriptSpans{
		resolve: func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			return BuildSpans(ctx, e.Store, e.schemas.get, instance, database, statements, queryContext.Schema)
		},
		statements: statements,
	}
	for i, stmt := range statements {
		results, spans, duration, err := e.executeStatements(ctx, user, instance, database, driver, []omnianalysis.QuerySpanStatement{stmt}, script.statement(i), stmt.Text, queryContext, optionalAccessCheck, multiStatement, &qm)
		totalDuration += duration

		if err != nil {
			allResults = append(allResults, &v1pb.QueryResult{
				Error:     err.Error(),
				Statement: stmt.Text,
			})
			allSpans = append(allSpans, nil)
			return allResults, allSpans, totalDuration, err
		}

		allResults = append(allResults, results...)
		allSpans = append(allSpans, spans...)

		// results may have swollen error.
		for _, result := range results {
			if result.Error != "" {
				return allResults, allSpans, totalDuration, nil
			}
		}
	}

	return allResults, allSpans, totalDuration, nil
}

// splitScript splits script into its statements. With an error it returns the
// whole script as one: engines without splitter support (e.g. Redis) and
// scripts that fail to split (e.g. MongoDB parse errors) are one unit. Where
// GetQuerySpan is supported (e.g. MongoDB), it re-parses the raw text and
// surfaces the parse error; otherwise there are no spans.
func splitScript(instance *store.InstanceMessage, script string) ([]omnianalysis.QuerySpanStatement, error) {
	statements, err := parser.SplitMultiSQL(instance.Metadata.GetEngine(), script)
	if err != nil {
		return []omnianalysis.QuerySpanStatement{{Text: script}}, err
	}
	return statements, nil
}

// ScriptSpans resolves the spans of a script without running it.
func (e Env) ScriptSpans(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, script, schema string) ([]*omnianalysis.ResolvedSpan, error) {
	statements, _ := splitScript(instance, script)
	return BuildSpans(ctx, e.Store, e.schemas.get, instance, database, statements, schema)
}

// RunStatements runs statements as one execution of originalStatement: it
// checks access, refuses reads of sensitive columns, executes, and masks the
// results. It syncs a database whose metadata a span misses and resolves the
// spans again.
func (e Env) RunStatements(
	ctx context.Context,
	user *store.UserMessage,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	driver db.Driver,
	statements []omnianalysis.QuerySpanStatement,
	originalStatement string,
	queryContext db.QueryContext,
	optionalAccessCheck AccessCheck,
	multiStatement bool,
) ([]*v1pb.QueryResult, []*omnianalysis.ResolvedSpan, time.Duration, error) {
	var qm *queryMasker
	return e.executeStatements(ctx, user, instance, database, driver, statements, e.executionSpans(instance, database, statements, queryContext.Schema), originalStatement, queryContext, optionalAccessCheck, multiStatement, &qm)
}

// spanResolver resolves the spans of the statements one execution runs. fresh
// asks for them again after a metadata sync.
type spanResolver func(ctx context.Context, fresh bool) ([]*omnianalysis.ResolvedSpan, error)

// executionSpans resolves statements that run as one execution.
func (e Env) executionSpans(instance *store.InstanceMessage, database *store.DatabaseMessage, statements []omnianalysis.QuerySpanStatement, schema string) spanResolver {
	return func(ctx context.Context, _ bool) ([]*omnianalysis.ResolvedSpan, error) {
		return BuildSpans(ctx, e.Store, e.schemas.get, instance, database, statements, schema)
	}
}

// scriptSpans resolves a script's statements together although each runs as an
// execution of its own, since they run on one session: a statement that
// switches the session's database or schema (USE, SET search_path) switches it
// for the statements after it.
type scriptSpans struct {
	resolve    func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error)
	statements []omnianalysis.QuerySpanStatement
	loaded     bool
	// spans are the spans of the statements before the first one that cannot
	// be resolved, whose error is err.
	spans []*omnianalysis.ResolvedSpan
	err   error
}

// statement resolves the script's i-th statement.
func (s *scriptSpans) statement(i int) spanResolver {
	return func(ctx context.Context, fresh bool) ([]*omnianalysis.ResolvedSpan, error) {
		if !s.loaded || fresh {
			s.load(ctx)
		}
		switch {
		case i < len(s.spans):
			return s.spans[i : i+1], nil
		case s.err != nil:
			return nil, s.err
		default:
			// An engine without a span resolver.
			return nil, nil
		}
	}
}

// load resolves the script. Resolution stops at the first statement that
// cannot be resolved, so a script that fails is resolved again up to that
// statement, found by bisection: the statements before it still run, as they
// did one by one.
func (s *scriptSpans) load(ctx context.Context) {
	s.loaded = true
	if s.spans, s.err = s.resolve(ctx, s.statements); s.err == nil {
		return
	}
	failing := sort.Search(len(s.statements), func(n int) bool {
		_, err := s.resolve(ctx, s.statements[:n+1])
		return err != nil
	})
	if failing == len(s.statements) {
		// The script failed and none of its prefixes did: a lookup error that
		// did not repeat. Report it for every statement.
		s.spans = nil
		return
	}
	var err error
	if s.spans, err = s.resolve(ctx, s.statements[:failing]); err != nil {
		s.spans, s.err = nil, err
		return
	}
	_, s.err = s.resolve(ctx, s.statements[:failing+1])
}

func (e Env) maskingModes(ctx context.Context, instance *store.InstanceMessage, queryContext db.QueryContext) (columns, documents bool, err error) {
	engine := instance.Metadata.GetEngine()
	columns = engines.Supports(engine, engines.ColumnMasking)
	documents = engines.Supports(engine, engines.DocumentMasking)
	if (!columns && !documents) || queryContext.Explain || queryContext.SkipMasking {
		return false, false, nil
	}
	licensed, ok := e.maskingLicensed[instance.ResourceID]
	if !ok {
		err := e.License.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING, instance)
		if errors.Is(err, enterprise.ErrPolicyUnavailable) {
			return false, false, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
		}
		licensed = err == nil
		e.maskingLicensed[instance.ResourceID] = licensed
	}
	return columns && licensed, documents && licensed, nil
}

func (e Env) executeStatements(ctx context.Context, user *store.UserMessage, instance *store.InstanceMessage, database *store.DatabaseMessage, driver db.Driver, statements []omnianalysis.QuerySpanStatement, resolveSpans spanResolver, originalStatement string, queryContext db.QueryContext, optionalAccessCheck AccessCheck, multiStatement bool, qm **queryMasker) ([]*v1pb.QueryResult, []*omnianalysis.ResolvedSpan, time.Duration, error) {
	// An explain request carries the bare statements the driver will wrap, so
	// their spans name the databases the plan describes.
	spans, err := resolveSpans(ctx, false)
	if err != nil {
		return nil, nil, time.Duration(0), err
	}
	if optionalAccessCheck != nil {
		// A smuggled write (EXPLAIN ANALYZE of a write) is refused earlier, in
		// the Query handler, before it reaches execution.
		if err := optionalAccessCheck(ctx, instance, database, user, spans, queryContext.Explain, statements, queryContext.Schema, multiStatement); err != nil {
			return nil, nil, time.Duration(0), err
		}
		slog.Debug("optional access check", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName))
	}
	columnMasking, documentMasking, err := e.maskingModes(ctx, instance, queryContext)
	if err != nil {
		return nil, nil, 0, err
	}
	maskingEnabled := columnMasking || documentMasking
	queryContext.MaskingEnabled = columnMasking

	var docPlan *documentMaskingPlan
	if maskingEnabled {
		if *qm == nil {
			if *qm, err = newQueryMasker(ctx, e.Store, e.schemas.get); err != nil {
				return nil, nil, time.Duration(0), connect.NewError(connect.CodeInternal, err.Error())
			}
		}
		if columnMasking {
			// Columns a stale snapshot lacks can hide a condition from the predicate
			// check, so sync before execution. MaskResults refuses the result if the
			// columns stay unresolved. Permanently empty tables re-sync on every query
			// until BYT-10074 adds throttling.
			if unresolved := unresolvedColumnDatabases(spans, instance); len(unresolved) > 0 {
				if err := e.syncDatabaseMetadata(ctx, instance, unresolved); err != nil {
					return nil, nil, time.Duration(0), err
				}
				(*qm).invalidateSchemas(unresolved)
				if spans, err = resolveSpans(ctx, true); err != nil {
					return nil, nil, time.Duration(0), err
				}
			}
		}
		var refusal string
		if docPlan, refusal, err = (*qm).check(ctx, instance, database, user, driver, spans, queryContext.Container, columnMasking, documentMasking); err != nil {
			return nil, nil, time.Duration(0), err
		}
		if refusal != "" {
			return refusedQueryResults(refusal, originalStatement), nil, time.Duration(0), nil
		}
	}
	if err := refuseLinkedReadsShadowedByPrivateLinks(ctx, driver, instance, queryContext, spans); err != nil {
		return nil, nil, time.Duration(0), err
	}

	slog.Debug("start execute with timeout", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName), slog.String("statement", originalStatement))
	results, duration, queryErr := ExecuteWithTimeout(
		ctx,
		driver,
		originalStatement,
		queryContext,
	)
	if queryErr != nil {
		return nil, nil, duration, queryErr
	}
	slog.Debug("execute success", slog.String("instance", instance.ResourceID), slog.String("statement", originalStatement), slog.Duration("duration", duration))
	if queryContext.Explain {
		return results, nil, duration, nil
	}

	// Each round reaches one more level of views over views, so resolve again
	// until no span misses metadata or a round finds no database left to sync.
	synced := make(map[string]bool)
	for {
		pending := notFoundSyncDatabases(spans, results, synced)
		if columnMasking {
			stale, err := (*qm).staleColumnSyncDatabases(ctx, instance, user, spans, results, synced)
			if err != nil {
				return nil, nil, duration, err
			}
			maps.Copy(pending, stale)
		}
		if len(pending) == 0 {
			break
		}
		if err := e.syncDatabaseMetadata(ctx, instance, pending); err != nil {
			return nil, nil, duration, err
		}
		for name := range pending {
			synced[name] = true
		}
		(*qm).invalidateSchemas(pending)
		slog.Debug("retry query after sync metadata", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName))
		spans, err = resolveSpans(ctx, true)
		if err != nil {
			return nil, nil, time.Duration(0), err
		}
	}
	// A table the first span did not find may surface a condition the
	// pre-execution check could not see, or a field its document plan did not mask.
	if len(synced) > 0 && maskingEnabled {
		var refusal string
		if docPlan, refusal, err = (*qm).check(ctx, instance, database, user, driver, spans, queryContext.Container, columnMasking, documentMasking); err != nil {
			return nil, nil, duration, err
		}
		if refusal != "" {
			return refusedQueryResults(refusal, originalStatement), nil, duration, nil
		}
	}

	if maskingEnabled {
		slog.Debug("mask query results", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName))
		if documentMasking {
			if err := docPlan.maskResults(results); err != nil {
				return nil, nil, duration, err
			}
		}
		if columnMasking {
			if err := (*qm).MaskResults(ctx, spans, results, instance, user); err != nil {
				return nil, nil, duration, connect.NewError(connect.CodeInternal, err.Error())
			}
		}
	}
	return results, spans, duration, nil
}

// refusedQueryResults reports a refusal as the statement's error rather than
// the request's, so every engine shows the message without an RPC code prefix.
func refusedQueryResults(refusal, statement string) []*v1pb.QueryResult {
	return []*v1pb.QueryResult{{Error: refusal, Statement: statement}}
}

func getSchemaMetadata(engine storepb.Engine, dbMetadata *store.DatabaseMetadata) *omnianalysis.SchemaLookup {
	_, schema := engines.PriorBackup(engine)
	return dbMetadata.Schema(schema)
}

func replaceBackupTableWithSource(ctx context.Context, getSchema parser.GetDBSchemaFunc, instance *store.InstanceMessage, database *store.DatabaseMessage, spans []*omnianalysis.ResolvedSpan) error {
	engine := instance.Metadata.GetEngine()
	if location, _ := engines.PriorBackup(engine); location == engines.BackupInDatabase && database.DatabaseName != engines.BackupDatabaseName(engine) {
		return nil
	}
	dbMetadata, err := getSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return err
	}
	schema := getSchemaMetadata(engine, dbMetadata)
	if schema == nil {
		return nil
	}

	for _, span := range spans {
		remapBackupTableColumns(engine, span, schema)
	}
	return nil
}

// remapBackupTableColumns points the columns span reads from backup tables at
// the source columns, whose masking policies apply to the backups too.
func remapBackupTableColumns(engine storepb.Engine, span *omnianalysis.ResolvedSpan, schema *omnianalysis.SchemaLookup) {
	span.SourceColumns = generateNewSourceColumnSet(engine, span.SourceColumns, schema)
	span.PredicateColumns = generateNewSourceColumnSet(engine, span.PredicateColumns, schema)
	for i := range span.Results {
		span.Results[i].SourceColumns = generateNewSourceColumnSet(engine, span.Results[i].SourceColumns, schema)
	}
}

func generateNewSourceColumnSet(engine storepb.Engine, origin omnianalysis.ColumnSet, schema *omnianalysis.SchemaLookup) omnianalysis.ColumnSet {
	result := make(omnianalysis.ColumnSet)
	for column := range origin {
		if isBackupTable(engine, column) {
			column = backupSourceColumn(engine, column, schema)
		}
		result[column] = true
	}
	return result
}

// backupSourceColumn returns the source column of a backup table's column, or
// the column itself when the table's comment names no source.
func backupSourceColumn(engine storepb.Engine, column omnianalysis.ColumnResource, schema *omnianalysis.SchemaLookup) omnianalysis.ColumnResource {
	table := schema.Table(column.Table)
	if table == nil {
		return column
	}
	names := omnianalysis.BackupCommentNames(table.GetComment())
	if names == nil {
		slog.Debug("failed to extract source table", slog.String("comment", table.GetComment()))
		return column
	}
	// A comment names the source schema and table of a backup in a schema, and
	// the database, its schema if it has any, and the table of a backup in a
	// database.
	if location, _ := engines.PriorBackup(engine); location == engines.BackupInSchema {
		column.Schema = names[0]
	} else {
		column.Database, column.Schema = names[0], ""
		if len(names) == 3 {
			column.Schema = names[1]
		}
	}
	column.Table = names[len(names)-1]
	return column
}

// refuseLinkedReadsShadowedByPrivateLinks refuses a linked read when the executing account
// owns any private database link. Oracle resolves @name to the executing account's private
// link before a public one, and the sync recorded the admin account's links only, so a
// private link on another account can shadow the synced definition. No link name is
// compared: Oracle expands a bare name with the database domain and accepts connection
// qualifiers, and the synced list cannot settle either. The admin data source is the synced
// account and is exempt. Runs right before execution, so a link created by an earlier
// statement of the same request is seen. A failed check refuses.
// BYT-10239 replaces this with resolution from the executing session's own links.
func refuseLinkedReadsShadowedByPrivateLinks(ctx context.Context, driver db.Driver, instance *store.InstanceMessage, queryContext db.QueryContext, spans []*omnianalysis.ResolvedSpan) error {
	if _, ok := parser.Capability[omnianalysis.DatabaseLinker](instance.Metadata.GetEngine()); !ok || queryContext.DataSourceType == storepb.DataSourceType_ADMIN {
		return nil
	}
	linked := LinkedColumns(spans)
	if len(linked) == 0 {
		return nil
	}
	owner, ok := db.As[omnidriver.PrivateDatabaseLinkOwner](driver)
	if !ok {
		return privateLinkRefusal(ctx, linked, false, errors.New("the driver cannot report the executing account's private database links"))
	}
	owns, err := owner.OwnsPrivateDatabaseLink(ctx)
	return privateLinkRefusal(ctx, linked, owns, err)
}

// LinkReads returns the tables span reads, named or behind a view. A refusal
// that keeps masking on the instance a link reaches holds wherever the link is
// read, as a view over a link still returns the rows the link reaches.
func LinkReads(span *omnianalysis.ResolvedSpan) omnianalysis.ColumnSet {
	reads := make(omnianalysis.ColumnSet, len(span.SourceColumns)+len(span.TablesBehindViews))
	for _, tables := range []omnianalysis.ColumnSet{span.SourceColumns, span.TablesBehindViews} {
		for column := range tables {
			reads[column] = true
		}
	}
	return reads
}

// LinkedColumns lists the columns reached through a resolved database link, in a stable order.
func LinkedColumns(spans []*omnianalysis.ResolvedSpan) []omnianalysis.ColumnResource {
	var linked []omnianalysis.ColumnResource
	for _, span := range spans {
		if span == nil {
			continue
		}
		for column := range LinkReads(span) {
			if column.Instance != "" {
				linked = append(linked, column)
			}
		}
	}
	slices.SortFunc(linked, func(a, b omnianalysis.ColumnResource) int { return strings.Compare(a.String(), b.String()) })
	return linked
}

// privateLinkRefusal is the verdict of refuseLinkedReadsShadowedByPrivateLinks: nil only when
// the check ran and found no private link.
func privateLinkRefusal(ctx context.Context, linked []omnianalysis.ColumnResource, owns bool, err error) error {
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check the executing account's private database links; %s: %v", LinkedTableRefusal(linked[0], "is not executed"), err).WithCause(err)
	}
	if owns {
		common.SetPermissionDenied(ctx)
		return connect.NewError(connect.CodePermissionDenied, LinkedTableRefusal(linked[0], "cannot be authorized: the executing account owns private database links, which Oracle resolves before the public links Bytebase synced. Run the query under the admin data source, or remove the private links from the account behind the read-only data source (BYT-10239)"))
	}
	return nil
}

// LinkedTableRefusal names the linked table as written (an unqualified unresolved reference
// has no database) followed by the reason.
func LinkedTableRefusal(column omnianalysis.ColumnResource, reason string) string {
	table := column.Table
	if column.Database != "" {
		table = column.Database + "." + table
	}
	return fmt.Sprintf("table %s reached through database link %q %s", table, column.Server, reason)
}

func isBackupTable(engine storepb.Engine, column omnianalysis.ColumnResource) bool {
	location, schema := engines.PriorBackup(engine)
	if location == engines.BackupInSchema {
		return column.Schema == schema
	}
	// getSchemaMetadata reads backup comments from the backup database's
	// schema only.
	return column.Database == engines.BackupDatabaseName(engine) && (schema == "" || column.Schema == "" || strings.EqualFold(column.Schema, schema))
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
	spans, err := parser.GetQuerySpan(ctx, instance.Metadata.GetEngine(), parser.SpanRequest(stores, getSchema, instance, database.DatabaseName, schema), statements)
	if err != nil {
		return nil, explainUnsynced(ctx, stores, database, err)
	}
	// After replacing backup table with source, we can apply the original access check and mask sensitive data for backup table.
	// If err != nil, this function will return the original spans.
	if err := replaceBackupTableWithSource(ctx, getSchema, instance, database, spans); err != nil {
		slog.Debug("failed to replace backup table with source", log.BBError(err))
	}
	return spans, nil
}

// notFoundSyncDatabases returns the databases not in synced that a span missing
// metadata reads: those the statement names, those behind the views it reads,
// and the one the missing resource is in. A statement whose result failed is
// skipped, since its rows need no masking.
func notFoundSyncDatabases(spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, synced map[string]bool) map[string]bool {
	databases := make(map[string]bool)
	for i, result := range results {
		if i >= len(spans) || result.Error != "" || spans[i].LookupFailure() == nil {
			continue
		}
		addReadDatabases(databases, spans[i], synced)
		if notFound := spans[i].NotFoundError; notFound != nil && notFound.Database != nil && *notFound.Database != "" && !synced[*notFound.Database] {
			databases[*notFound.Database] = true
		}
	}
	return databases
}

// staleColumnSyncDatabases returns the unsynced databases a span reads when
// masking would refuse its misaligned result and the result names a column the
// span lacks, which proves the synced schema stale. A mismatch of known names,
// such as hidden columns the span expands, is refused without a sync, since a
// sync there could repeat on every query.
func (m *queryMasker) staleColumnSyncDatabases(ctx context.Context, instance *store.InstanceMessage, user *store.UserMessage, spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, synced map[string]bool) (map[string]bool, error) {
	databases := make(map[string]bool)
	for i, result := range results {
		if i >= len(spans) || !returnsUnresolvedColumn(spans[i], result) {
			continue
		}
		reads := make(map[string]bool)
		addReadDatabases(reads, spans[i], synced)
		if len(reads) == 0 {
			continue
		}
		touches, err := m.spanTouchesMaskedColumns(ctx, instance, user, spans[i])
		if err != nil {
			return nil, err
		}
		if touches {
			maps.Copy(databases, reads)
		}
	}
	return databases, nil
}

// returnsUnresolvedColumn reports whether a result that does not align with its
// span has a column name that none of the span's results carries.
func returnsUnresolvedColumn(span *omnianalysis.ResolvedSpan, result *v1pb.QueryResult) bool {
	if span == nil || returnsPlan(span) || result.Error != "" || !columnsMisalignedWithSpan(span, result) {
		return false
	}
	resolved := make(map[string]bool, len(span.Results))
	for _, r := range span.Results {
		resolved[strings.ToLower(r.Name)] = true
	}
	for _, name := range result.ColumnNames {
		if !resolved[strings.ToLower(name)] {
			return true
		}
	}
	return false
}

// addReadDatabases adds to databases those not in synced that span reads,
// directly or through views.
func addReadDatabases(databases map[string]bool, span *omnianalysis.ResolvedSpan, synced map[string]bool) {
	for _, tables := range []omnianalysis.ColumnSet{span.SourceColumns, span.TablesBehindViews} {
		for table := range tables {
			if table.Database != "" && !synced[table.Database] {
				databases[table.Database] = true
			}
		}
	}
}

// unresolvedColumnDatabases returns the databases whose stale metadata keeps
// masking from resolving a span's columns.
func unresolvedColumnDatabases(spans []*omnianalysis.ResolvedSpan, instance *store.InstanceMessage) map[string]bool {
	databases := make(map[string]bool)
	for _, span := range spans {
		if !maskingBlockedByUnresolvedColumns(span, instance) {
			continue
		}
		for _, name := range span.UnresolvedColumnsError.Databases() {
			slog.Debug("database metadata need to sync: unresolved columns",
				slog.String("instance", instance.ResourceID),
				slog.String("database", name),
				slog.String("detail", span.UnresolvedColumnsError.Error()))
			databases[name] = true
		}
	}
	return databases
}

// syncDatabaseMetadata syncs the databases and drops the request's loaded
// schemas, so the steps after it read the synced ones.
func (e Env) syncDatabaseMetadata(ctx context.Context, instance *store.InstanceMessage, databaseNames map[string]bool) error {
	defer clear(e.schemas.loaded)
	for name := range databaseNames {
		slog.Debug("sync database metadata", slog.String("instance", instance.ResourceID), slog.String("database", name))
		d, err := e.Store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: &instance.ResourceID, DatabaseName: &name})
		if err != nil {
			return err
		}
		if d == nil {
			// Leave the span error in place so masking can reject an untracked database.
			slog.Debug("skip metadata sync: database not tracked",
				slog.String("instance", instance.ResourceID),
				slog.String("database", name))
			continue
		}
		if err := e.Syncer.SyncDatabaseSchema(ctx, d); err != nil {
			return errors.Wrapf(err, "failed to sync database schema for database %q", name)
		}
	}
	return nil
}

// queryTimeoutError marks a run the server cut off at its deadline, apart from
// an error the engine reported, so a caller can answer it with the statement
// that was running.
type queryTimeoutError struct {
	timeout time.Duration
}

func (e *queryTimeoutError) Error() string {
	return fmt.Sprintf("timeout reached: %v", e.timeout)
}

// interruptedQueryError reports why a run stopped when its context ended. A
// canceled request is the caller giving up, so it is not reported as a
// timeout; any deadline, the query policy's or the caller's, is.
func interruptedQueryError(ctxErr error, timeout time.Duration) error {
	if errors.Is(ctxErr, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, "the request was canceled before the query finished")
	}
	return &queryTimeoutError{timeout: timeout}
}

// resultForTimeout names the statement a timed-out run was cut off in. No
// driver returns a result for a statement it never finished, so without this
// the editor has an error and nothing to point at.
func resultForTimeout(statement string, err error) []*v1pb.QueryResult {
	var timedOut *queryTimeoutError
	if !errors.As(err, &timedOut) {
		return nil
	}
	return []*v1pb.QueryResult{{Error: err.Error(), Statement: statement}}
}

// ExecuteWithTimeout runs statement on driver within the query context's
// timeout, if it has one.
func ExecuteWithTimeout(
	ctx context.Context,
	driver db.Driver,
	statement string,
	queryContext db.QueryContext,
) ([]*v1pb.QueryResult, time.Duration, error) {
	queryCtx := ctx
	var timeout time.Duration
	// For access control feature, we will use the timeout from request and query data policy.
	// Otherwise, no timeout will be applied.
	if queryContext.Timeout != nil {
		timeout = queryContext.Timeout.AsDuration()
		slog.Debug("create query context with timeout", slog.Duration("timeout", timeout))
		newCtx, cancelCtx := context.WithTimeout(ctx, timeout)
		defer cancelCtx()
		queryCtx = newCtx
	}

	start := time.Now()
	result, err := driver.QueryConn(queryCtx, statement, queryContext)
	if ctxErr := queryCtx.Err(); ctxErr != nil {
		return nil, time.Since(start), interruptedQueryError(ctxErr, timeout)
	}
	sanitizeResults(result)
	return result, time.Since(start), err
}

// sanitizeResults sanitizes the strings in the results by replacing all the invalid UTF-8 characters with its hexadecimal representation.
func sanitizeResults(results []*v1pb.QueryResult) {
	for _, result := range results {
		for _, row := range result.GetRows() {
			for _, value := range row.GetValues() {
				if value != nil {
					if value, ok := value.Kind.(*v1pb.RowValue_StringValue); ok {
						value.StringValue = common.SanitizeUTF8String(value.StringValue)
					}
				}
			}
		}
	}
}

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

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	omnidriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"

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
	"github.com/bytebase/bytebase/backend/store/model"
)

// Env holds the services a query reads besides its request.
type Env struct {
	Store   *store.Store
	License *enterprise.LicenseService
	Syncer  *schemasync.Syncer
}

// Request is one SQL Editor request against a database.
type Request struct {
	User     *store.UserMessage
	Instance *store.InstanceMessage
	Database *store.DatabaseMessage
	Driver   db.Driver
	Context  db.QueryContext
	// AccessCheck, when set, refuses statements the user may not run.
	AccessCheck AccessCheck
}

// AccessCheck refuses spans the user may not read. multiStatement marks a
// statement of a batch that can change the session schema mid-batch.
type AccessCheck func(ctx context.Context, spans []*omnianalysis.ResolvedSpan, statements []omnianalysis.QuerySpanStatement, multiStatement bool) error

// run is the state the statements of one request share.
type run struct {
	Env
	Request
	// masker is created by the first statement that masks.
	masker *queryMasker
}

// Run runs statement one statement at a time and stops at the first that
// fails. The error is in both the returned results and the error, and the
// caller decides which to report.
func (e Env) Run(ctx context.Context, request Request, statement string) ([]*v1pb.QueryResult, time.Duration, error) {
	engine := request.Instance.Metadata.GetEngine()
	statements, split := splitStatements(engine, statement)
	r := &run{Env: e, Request: request}
	// A script-scoped engine's statements share state, as a SQL Server variable lives as long
	// as its batch ("DECLARE @meta int = 1; SELECT @meta"), so the script is split for its
	// spans and executed whole.
	if !split || parser.Execution(engine).ScriptScoped {
		return r.script(ctx, statements, statement)
	}

	script := &scriptSpans{resolve: r.spans, statements: statements}
	var allResults []*v1pb.QueryResult
	var totalDuration time.Duration
	for i, stmt := range statements {
		// A batch can change the session schema mid-batch (e.g. SET search_path), which the
		// access check cannot track, so it checks DML/DDL at the database level. SUP-222.
		results, duration, err := r.execute(ctx, []omnianalysis.QuerySpanStatement{stmt}, script.statement(i), stmt.Text, len(statements) > 1)
		totalDuration += duration
		if err != nil {
			return append(allResults, &v1pb.QueryResult{Error: err.Error(), Statement: stmt.Text}), totalDuration, err
		}
		allResults = append(allResults, results...)
		if slices.ContainsFunc(results, func(result *v1pb.QueryResult) bool { return result.Error != "" }) {
			break
		}
	}
	return allResults, totalDuration, nil
}

// RunScript runs statement as one execution: it checks access, refuses reads of
// sensitive columns, executes, and masks the results.
func (e Env) RunScript(ctx context.Context, request Request, statement string) ([]*v1pb.QueryResult, time.Duration, error) {
	statements, _ := splitStatements(request.Instance.Metadata.GetEngine(), statement)
	return (&run{Env: e, Request: request}).script(ctx, statements, statement)
}

// splitStatements splits statement, or returns it whole and false for an engine
// with no splitter (e.g. Redis) or a text that fails to split (e.g. a MongoDB
// parse error), whose span reports the parse error where the engine resolves
// spans.
func splitStatements(engine storepb.Engine, statement string) ([]omnianalysis.QuerySpanStatement, bool) {
	statements, err := parser.SplitMultiSQL(engine, statement)
	if err != nil {
		return []omnianalysis.QuerySpanStatement{{Text: statement}}, false
	}
	return statements, true
}

func (r *run) script(ctx context.Context, statements []omnianalysis.QuerySpanStatement, text string) ([]*v1pb.QueryResult, time.Duration, error) {
	resolve := func(ctx context.Context, _ bool) ([]*omnianalysis.ResolvedSpan, error) {
		return r.spans(ctx, statements)
	}
	results, duration, err := r.execute(ctx, statements, resolve, text, len(statements) > 1)
	if len(results) == 0 {
		results = resultForTimeout(text, err)
	}
	return results, duration, err
}

// spanResolver resolves the spans of the statements one execution runs. fresh
// asks for them again after a metadata sync.
type spanResolver func(ctx context.Context, fresh bool) ([]*omnianalysis.ResolvedSpan, error)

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

// execute runs statements, the text of one execution. An explain request
// carries the bare statements the driver will wrap, so their spans name the
// databases the plan describes.
func (r *run) execute(ctx context.Context, statements []omnianalysis.QuerySpanStatement, resolveSpans spanResolver, text string, multiStatement bool) ([]*v1pb.QueryResult, time.Duration, error) {
	instance, queryContext := r.Instance, r.Context
	spans, err := resolveSpans(ctx, false)
	if err != nil {
		return nil, 0, err
	}
	if r.AccessCheck != nil {
		if err := r.AccessCheck(ctx, spans, statements, multiStatement); err != nil {
			return nil, 0, err
		}
	}
	maskingEnabled := !queryContext.Explain && !queryContext.SkipMasking &&
		r.License.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING, instance) == nil
	queryContext.MaskingEnabled = maskingEnabled
	// refused reports whether a masked column in a condition refuses the statement.
	refused := func() ([]*v1pb.QueryResult, error) {
		refusal, err := r.masker.checkPredicates(ctx, spans, instance, r.User)
		if err != nil || refusal == "" {
			return nil, err
		}
		return refusedQueryResults(refusal, text), nil
	}

	var docPlan *documentMaskingPlan
	if maskingEnabled {
		if r.masker == nil {
			if r.masker, err = newQueryMasker(ctx, r.Store); err != nil {
				return nil, 0, connect.NewError(connect.CodeInternal, errors.New(err.Error()))
			}
		}
		// Columns a stale snapshot lacks can hide a condition from the predicate
		// check, so sync before execution. MaskResults refuses the result if the
		// columns stay unresolved. Permanently empty tables re-sync on every query
		// until BYT-10074 adds throttling.
		if unresolved := unresolvedColumnDatabases(spans, instance); len(unresolved) > 0 {
			if err := r.syncDatabases(ctx, unresolved); err != nil {
				return nil, 0, err
			}
			if spans, err = resolveSpans(ctx, true); err != nil {
				return nil, 0, err
			}
		}
		if results, err := refused(); err != nil || results != nil {
			return results, 0, err
		}
		var refusal string
		if docPlan, refusal, err = prepareDocumentMasking(ctx, r.masker, instance.Metadata.GetEngine(), r.Database, r.User, r.Driver, spans, queryContext.Container); err != nil {
			return nil, 0, err
		}
		if refusal != "" {
			return refusedQueryResults(refusal, text), 0, nil
		}
	}
	if err := refuseLinkedReadsShadowedByPrivateLinks(ctx, r.Driver, instance, queryContext, spans); err != nil {
		return nil, 0, err
	}

	results, duration, err := ExecuteWithTimeout(ctx, r.Driver, text, queryContext)
	if err != nil {
		return nil, duration, err
	}
	if queryContext.Explain {
		return results, duration, nil
	}

	// Each round reaches one more level of views over views, so resolve again
	// until no span misses metadata or a round finds no database left to sync.
	synced := make(map[string]bool)
	for {
		pending := notFoundSyncDatabases(spans, results, synced)
		if len(pending) == 0 {
			break
		}
		if err := r.syncDatabases(ctx, pending); err != nil {
			return nil, duration, err
		}
		maps.Copy(synced, pending)
		if spans, err = resolveSpans(ctx, true); err != nil {
			return nil, 0, err
		}
	}
	if !maskingEnabled {
		return results, duration, nil
	}
	// A table the first span did not find may surface a condition the
	// pre-execution check could not see.
	if len(synced) > 0 {
		if refusedResults, err := refused(); err != nil || refusedResults != nil {
			return refusedResults, duration, err
		}
	}
	if docPlan != nil {
		if err := docPlan.maskResults(results); err != nil {
			return nil, duration, err
		}
	} else if err := r.masker.MaskResults(ctx, spans, results, instance, r.User); err != nil {
		return nil, duration, connect.NewError(connect.CodeInternal, errors.New(err.Error()))
	}
	return results, duration, nil
}

// refusedQueryResults reports a refusal as the statement's error rather than
// the request's, so every engine shows the message without an RPC code prefix.
func refusedQueryResults(refusal, statement string) []*v1pb.QueryResult {
	return []*v1pb.QueryResult{{Error: refusal, Statement: statement}}
}

func getSchemaMetadata(engine storepb.Engine, dbMetadata *model.DatabaseMetadata) *model.SchemaMetadata {
	_, schema := engines.PriorBackup(engine)
	return dbMetadata.GetSchemaMetadata(schema)
}

// replaceBackupTableWithSource points the spans' backup-table columns at their
// sources, so the access check and masking of the source apply to its backup.
func replaceBackupTableWithSource(ctx context.Context, stores *store.Store, instance *store.InstanceMessage, database *store.DatabaseMessage, spans []*omnianalysis.ResolvedSpan) error {
	engine := instance.Metadata.GetEngine()
	if location, _ := engines.PriorBackup(engine); location == engines.BackupInDatabase && database.DatabaseName != engines.BackupDatabaseName(engine) {
		return nil
	}
	// Loading the metadata reads the database's whole synced schema, so skip
	// it for the statements that read no backup table.
	readsBackup := func(columns omnianalysis.ColumnSet) bool {
		for column := range columns {
			if isBackupTable(engine, column) {
				return true
			}
		}
		return false
	}
	if !slices.ContainsFunc(spans, func(span *omnianalysis.ResolvedSpan) bool {
		return span != nil && (readsBackup(span.SourceColumns) || readsBackup(span.PredicateColumns) ||
			slices.ContainsFunc(span.Results, func(result omnianalysis.QuerySpanResult) bool { return readsBackup(result.SourceColumns) }))
	}) {
		return nil
	}
	dbMetadata, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return err
	}
	if schema := getSchemaMetadata(engine, dbMetadata); schema != nil {
		for _, span := range spans {
			remapBackupTableColumns(engine, span, schema)
		}
	}
	return nil
}

// remapBackupTableColumns points the columns span reads from backup tables at
// the source columns, whose masking policies apply to the backups too.
func remapBackupTableColumns(engine storepb.Engine, span *omnianalysis.ResolvedSpan, schema *model.SchemaMetadata) {
	span.SourceColumns = generateNewSourceColumnSet(engine, span.SourceColumns, schema)
	span.PredicateColumns = generateNewSourceColumnSet(engine, span.PredicateColumns, schema)
	for i := range span.Results {
		span.Results[i].SourceColumns = generateNewSourceColumnSet(engine, span.Results[i].SourceColumns, schema)
	}
}

func generateNewSourceColumnSet(engine storepb.Engine, origin omnianalysis.ColumnSet, schema *model.SchemaMetadata) omnianalysis.ColumnSet {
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
func backupSourceColumn(engine storepb.Engine, column omnianalysis.ColumnResource, schema *model.SchemaMetadata) omnianalysis.ColumnResource {
	table := schema.GetTable(column.Table)
	if table == nil {
		return column
	}
	names := omnianalysis.BackupCommentNames(table.GetProto().GetComment())
	if names == nil {
		slog.Debug("failed to extract source table", slog.String("comment", table.GetProto().GetComment()))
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
		return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to check the executing account's private database links; %s", LinkedTableRefusal(linked[0], "is not executed")))
	}
	if owns {
		common.SetPermissionDenied(ctx)
		return connect.NewError(connect.CodePermissionDenied, errors.New(LinkedTableRefusal(linked[0], "cannot be authorized: the executing account owns private database links, which Oracle resolves before the public links Bytebase synced. Run the query under the admin data source, or remove the private links from the account behind the read-only data source (BYT-10239)")))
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

func (r *run) spans(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
	return BuildSpans(ctx, r.Store, r.Instance, r.Database, statements, r.Context.Schema)
}

// BuildSpans resolves the spans of statements for access checks and masking.
func BuildSpans(ctx context.Context, stores *store.Store, instance *store.InstanceMessage, database *store.DatabaseMessage, statements []omnianalysis.QuerySpanStatement, schema string) ([]*omnianalysis.ResolvedSpan, error) {
	spans, err := parser.GetQuerySpan(ctx, instance.Metadata.GetEngine(), parser.SpanRequest(stores, instance, database.DatabaseName, schema), statements)
	if err != nil {
		return nil, err
	}
	// A failure leaves the spans on their backup tables.
	if err := replaceBackupTableWithSource(ctx, stores, instance, database, spans); err != nil {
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
	add := func(name string) {
		if name != "" && !synced[name] {
			databases[name] = true
		}
	}
	for i, result := range results {
		if i >= len(spans) || result.Error != "" || spans[i].LookupFailure() == nil {
			continue
		}
		for _, tables := range []omnianalysis.ColumnSet{spans[i].SourceColumns, spans[i].TablesBehindViews} {
			for table := range tables {
				add(table.Database)
			}
		}
		if notFound := spans[i].NotFoundError; notFound != nil && notFound.Database != nil {
			add(*notFound.Database)
		}
	}
	return databases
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

// syncDatabases syncs the metadata of the named databases and drops what the
// masker read from them.
func (r *run) syncDatabases(ctx context.Context, names map[string]bool) error {
	for name := range names {
		slog.Debug("sync database metadata", slog.String("instance", r.Instance.ResourceID), slog.String("database", name))
		d, err := r.Store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: &r.Instance.ResourceID, DatabaseName: &name})
		if err != nil {
			return err
		}
		// An untracked database keeps its span error, so masking rejects it.
		if d == nil {
			continue
		}
		if err := r.Syncer.SyncDatabaseSchema(ctx, d); err != nil {
			return errors.Wrapf(err, "failed to sync database schema for database %q", name)
		}
	}
	r.masker.invalidateSchemas(names)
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
		return connect.NewError(connect.CodeCanceled, errors.New("the request was canceled before the query finished"))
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

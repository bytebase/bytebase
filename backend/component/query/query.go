// Package query runs SQL Editor queries and exports: it resolves what the
// statements access and checks it through the caller's AccessCheck, resolves
// where their result columns come from, refuses conditions on sensitive
// columns, executes, and masks the results.
package query

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	omnidriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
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
}

// NewEnv returns the Env of one request, which loads each database's schema
// once. A new request needs its own to read the current ones.
func NewEnv(stores *store.Store, license *enterprise.LicenseService, syncer *schemasync.Syncer) Env {
	return Env{Store: stores, License: license, Syncer: syncer, schemas: newRequestSchemas(stores.GetDBSchema)}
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

// AccessCheck refuses statements of a request whose access its user may not
// have. multiStatement marks a statement of a batch that can change the session
// schema mid-batch.
type AccessCheck func(ctx context.Context, accesses []StatementAccess, statements []omnianalysis.QuerySpanStatement, multiStatement bool) error

// request is one run or export of a script.
type request struct {
	Env
	user         *store.UserMessage
	instance     *store.InstanceMessage
	database     *store.DatabaseMessage
	driver       db.Driver
	queryContext db.QueryContext
	// accessCheck is nil when access is not checked.
	accessCheck AccessCheck
	syncDBs     func(ctx context.Context, databaseNames map[string]bool) error

	// masker masks the results of every statement alike. It is loaded by the
	// first that needs masking, and stays nil when the license does not cover it.
	masker       *queryMasker
	maskerLoaded bool
}

func (e Env) newRequest(user *store.UserMessage, instance *store.InstanceMessage, database *store.DatabaseMessage, driver db.Driver, queryContext db.QueryContext, accessCheck AccessCheck) *request {
	return &request{
		Env: e, user: user, instance: instance, database: database, driver: driver, queryContext: queryContext, accessCheck: accessCheck,
		syncDBs: func(ctx context.Context, databaseNames map[string]bool) error {
			return e.syncDatabaseMetadata(ctx, instance, databaseNames)
		},
	}
}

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
) ([]*v1pb.QueryResult, time.Duration, error) {
	statements, err := splitScript(instance, statement)
	script := e.newScript(instance, database, statements, queryContext.Schema)
	r := e.newRequest(user, instance, database, driver, queryContext, optionalAccessCheck)
	// A script-scoped engine's statements share state, as a SQL Server variable lives as long
	// as its batch ("DECLARE @meta int = 1; SELECT @meta"), so the script is split to be
	// resolved and executed whole.
	if err != nil || parser.Execution(instance.Metadata.GetEngine()).ScriptScoped {
		results, duration, err := r.execute(ctx, script.execution(0, len(statements)), statement)
		if len(results) == 0 {
			results = resultForTimeout(statement, err)
		}
		return results, duration, err
	}

	var allResults []*v1pb.QueryResult
	var totalDuration time.Duration
	for i, stmt := range statements {
		results, duration, err := r.execute(ctx, script.execution(i, i+1), stmt.Text)
		totalDuration += duration

		if err != nil {
			allResults = append(allResults, &v1pb.QueryResult{
				Error:     err.Error(),
				Statement: stmt.Text,
			})
			return allResults, totalDuration, err
		}

		if len(results) == 1 && results[0].GetMaskingRefusal() != nil {
			if i > 0 {
				// By itself it may read something else than it did after a
				// statement that changes the session, as USE does.
				results[0].GetMaskingRefusal().Databases = nil
			} else if len(statements) == 1 {
				// A grant applies to the exact text of a request, and a split
				// may drop the end of it.
				results[0].Statement = statement
			}
		}
		allResults = append(allResults, results...)

		// results may have swollen error.
		for _, result := range results {
			if result.Error != "" {
				return allResults, totalDuration, nil
			}
		}
	}

	return allResults, totalDuration, nil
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

// ScriptAccesses resolves what the statements of a script access without
// running it.
func (e Env) ScriptAccesses(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, script, schema string) ([]StatementAccess, error) {
	statements, _ := splitScript(instance, script)
	return BuildAccesses(ctx, e.Store, e.schemas.get, instance, database, statements, schema)
}

// maskingModes reports whether masking applies to the columns or to the
// document fields of the request's results, and loads the masker if it does.
func (r *request) maskingModes(ctx context.Context) (columns, documents bool, err error) {
	engine := r.instance.Metadata.GetEngine()
	columns = engines.Supports(engine, engines.ColumnMasking)
	documents = engines.Supports(engine, engines.DocumentMasking)
	if (!columns && !documents) || r.queryContext.Explain || r.queryContext.SkipMasking {
		return false, false, nil
	}
	if !r.maskerLoaded {
		err := r.License.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING)
		if errors.Is(err, enterprise.ErrPolicyUnavailable) {
			return false, false, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
		}
		if err == nil {
			if r.masker, err = newQueryMasker(ctx, r.Store, r.schemas.get, r.instance, r.user); err != nil {
				return false, false, connect.NewError(connect.CodeInternal, err.Error())
			}
		}
		r.maskerLoaded = true
	}
	if r.masker == nil {
		return false, false, nil
	}
	return columns, documents, nil
}

// resultMasking is how the results of one execution are masked.
type resultMasking struct {
	columns, documents bool
	lineage            lineage
	// docPlan is set when documents is, once checkMasking lets the execution run.
	docPlan *documentMaskingPlan
}

// prepare checks the access of an execution's statements and readies the
// masking of their results before they run. With a refusal, masking does not let
// them run, and masking.lineage tells what they access.
func (r *request) prepare(ctx context.Context, run execution) (masking *resultMasking, refusal *maskingRefusal, err error) {
	// An explain request carries the bare statements the driver will wrap, so
	// their access names the databases the plan describes.
	masking = &resultMasking{lineage: lineage{run: run}}
	known := &masking.lineage
	if err := known.resolveAccess(ctx, false); err != nil {
		return nil, nil, err
	}
	if r.accessCheck != nil {
		// A smuggled write (EXPLAIN ANALYZE of a write) is refused earlier, in
		// the Query handler, before it reaches execution.
		if err := r.accessCheck(ctx, known.accesses, run.statements, run.multiStatement); err != nil {
			return nil, nil, err
		}
		slog.Debug("optional access check", slog.String("instance", r.instance.ResourceID), slog.String("database", r.database.DatabaseName))
	}
	if masking.columns, masking.documents, err = r.maskingModes(ctx); err != nil {
		return nil, nil, err
	}
	if masking.columns {
		known.database, known.before, known.afterUntraced = r.database.DatabaseName, r.masker.ran, r.masker.untraced
		defer func() { r.masker.ran = append(r.masker.ran, known.accesses...) }()
		if err := known.resolveSpans(ctx, false); err != nil {
			return nil, nil, err
		}
		// Columns a stale snapshot lacks can hide a condition from the predicate
		// check, so sync before execution. The result is withheld if the
		// columns stay unresolved. Permanently empty tables re-sync on every query
		// until BYT-10074 adds throttling.
		if unresolved := unresolvedColumnDatabases(known.spans, r.instance); len(unresolved) > 0 {
			if err := r.resync(ctx, known, unresolved); err != nil {
				return nil, nil, err
			}
		}
		if known.untraced {
			if masking.columns, refusal, err = r.masker.withholdUntraced(ctx, known); err != nil || refusal != nil {
				return masking, refusal, err
			}
		}
	}
	// An exemption is judged by what the statements name. A procedure call names
	// nothing that it reads, so the driver withholds its rows all the same.
	r.queryContext.MaskingEnabled = masking.columns || known.exempt
	if refusal, err = r.checkMasking(ctx, masking); err != nil || refusal != nil {
		return masking, refusal, err
	}
	if err := refuseLinkedReadsShadowedByPrivateLinks(ctx, r.driver, r.instance, r.queryContext, known.accesses); err != nil {
		return nil, nil, err
	}
	return masking, nil, nil
}

// checkMasking refuses an execution whose conditions read masked columns or
// fields, and plans the masking of its document results.
func (r *request) checkMasking(ctx context.Context, masking *resultMasking) (refusal *maskingRefusal, err error) {
	if masking.columns {
		if refusal, err = r.masker.checkPredicates(ctx, masking.lineage.spans); err != nil || refusal != nil {
			return refusal, err
		}
	}
	if masking.documents {
		masking.docPlan, refusal, err = r.planDocumentMasking(ctx, masking.lineage.spans)
	}
	return refusal, err
}

// resync syncs databases and resolves known again from the synced metadata.
func (r *request) resync(ctx context.Context, known *lineage, databases map[string]bool) error {
	if err := r.syncDBs(ctx, databases); err != nil {
		return err
	}
	r.masker.invalidateSchemas(databases)
	slog.Debug("resolve spans again after sync metadata", slog.String("instance", r.instance.ResourceID), slog.String("database", r.database.DatabaseName))
	return known.resolveSpans(ctx, true)
}

// execute runs text, whose statements run resolves, and masks its results.
func (r *request) execute(ctx context.Context, run execution, text string) ([]*v1pb.QueryResult, time.Duration, error) {
	masking, refusal, err := r.prepare(ctx, run)
	if err != nil {
		return nil, 0, err
	}
	if refusal != nil {
		results, err := r.refusedResults(ctx, masking.lineage.accesses, refusal, text)
		return results, 0, err
	}

	slog.Debug("start execute with timeout", slog.String("instance", r.instance.ResourceID), slog.String("database", r.database.DatabaseName), slog.String("statement", text))
	results, duration, err := ExecuteWithTimeout(ctx, r.driver, text, r.queryContext)
	if err != nil {
		if masking.columns {
			err = r.masker.maskExecutionError(ctx, &masking.lineage, err)
		}
		return nil, duration, err
	}
	slog.Debug("execute success", slog.String("instance", r.instance.ResourceID), slog.String("statement", text), slog.Duration("duration", duration))
	if r.queryContext.Explain {
		return results, duration, nil
	}

	synced, err := r.syncMissingMetadata(ctx, masking, results)
	if err != nil {
		return nil, duration, err
	}
	if masking.columns && masking.lineage.cutUntraced(r.instance.Metadata.GetEngine()) {
		if masking.columns, refusal, err = r.masker.withholdUntraced(ctx, &masking.lineage); err != nil {
			return nil, duration, err
		}
	}
	// A table the first span did not find may surface a condition the
	// pre-execution check could not see, or a field its document plan did not mask.
	if refusal == nil && synced {
		if refusal, err = r.checkMasking(ctx, masking); err != nil {
			return nil, duration, err
		}
	}
	if refusal != nil {
		results, err := r.refusedResults(ctx, masking.lineage.accesses, refusal, text)
		return results, duration, err
	}
	if err := r.maskResults(ctx, masking, results); err != nil {
		return nil, duration, err
	}
	return results, duration, nil
}

// syncMissingMetadata syncs the databases whose metadata the spans of results
// miss, and reports whether it synced any. Each round reaches one more level
// of views over views, so it resolves again until no span misses metadata or a
// round finds no database left to sync.
func (r *request) syncMissingMetadata(ctx context.Context, masking *resultMasking, results []*v1pb.QueryResult) (bool, error) {
	synced := make(map[string]bool)
	for {
		pending := notFoundSyncDatabases(masking.lineage.spans, results, synced)
		if masking.columns {
			stale, err := r.masker.staleColumnSyncDatabases(ctx, masking.lineage.spans, results, synced)
			if err != nil {
				return false, err
			}
			maps.Copy(pending, stale)
		}
		if len(pending) == 0 {
			return len(synced) > 0, nil
		}
		if err := r.resync(ctx, &masking.lineage, pending); err != nil {
			return false, err
		}
		maps.Copy(synced, pending)
	}
}

// maskResults masks the results of an execution in place.
func (r *request) maskResults(ctx context.Context, masking *resultMasking, results []*v1pb.QueryResult) error {
	if masking.docPlan != nil {
		return masking.docPlan.maskResults(results)
	}
	if !masking.columns {
		return nil
	}
	known, traced := &masking.lineage, results
	if known.untraced {
		r.masker.untraced = true
		traced = results[:min(len(known.spans), len(results))]
		known.maskUntraced(r.instance.Metadata.GetEngine(), results)
	}
	if err := r.masker.maskResults(ctx, known.spans, traced); err != nil {
		return connect.NewError(connect.CodeInternal, err.Error())
	}
	return nil
}

// maskingRefusal is why masking does not let statements run.
type maskingRefusal struct {
	message string
	reason  v1pb.QueryResult_MaskingRefusal_Reason
	objects []string
}

// refusedResults reports a refusal as the statement's error rather than
// the request's, so every engine shows the message without an RPC code prefix.
func (r *request) refusedResults(ctx context.Context, accesses []StatementAccess, refusal *maskingRefusal, statement string) ([]*v1pb.QueryResult, error) {
	databases, err := r.grantableDatabases(ctx, accesses)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return []*v1pb.QueryResult{{
		Error:     refusal.message,
		Statement: statement,
		DetailedError: &v1pb.QueryResult_MaskingRefusal_{MaskingRefusal: &v1pb.QueryResult_MaskingRefusal{
			Reason:    refusal.reason,
			Objects:   refusal.objects,
			Databases: databases,
		}},
	}}, nil
}

// grantableDatabases names the databases an access grant for the statements can
// target: the request's, which the grant must name to apply, then the others
// they name. A grant targets databases of one project only.
func (r *request) grantableDatabases(ctx context.Context, accesses []StatementAccess) ([]string, error) {
	var others []string
	for _, access := range accesses {
		for table := range access.Tables {
			if table.Server == "" && table.Database != "" && table.Database != r.database.DatabaseName {
				others = append(others, table.Database)
			}
		}
	}
	names := []string{r.database.DatabaseName}
	if len(others) > 0 {
		databases, err := r.Store.ListDatabases(ctx, &store.FindDatabaseMessage{
			Workspace:     common.GetWorkspaceIDFromContext(ctx),
			ProjectID:     &r.database.ProjectID,
			InstanceID:    &r.instance.ResourceID,
			DatabaseNames: others,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list the databases a refused statement reads")
		}
		slices.SortFunc(databases, func(a, b *store.DatabaseMessage) int { return strings.Compare(a.DatabaseName, b.DatabaseName) })
		for _, other := range databases {
			names = append(names, other.DatabaseName)
		}
	}
	for i, name := range names {
		if r.instance.ProjectID != nil {
			names[i] = common.FormatProjectDatabase(*r.instance.ProjectID, r.instance.ResourceID, name)
		} else {
			names[i] = common.FormatDatabase(r.instance.ResourceID, name)
		}
	}
	return names, nil
}

func getSchemaMetadata(engine storepb.Engine, dbMetadata *store.DatabaseMetadata) *omnianalysis.SchemaLookup {
	_, schema := engines.PriorBackup(engine)
	return dbMetadata.Schema(schema)
}

// holdsBackupTables reports whether databaseName can hold backup tables on
// engine.
func holdsBackupTables(engine storepb.Engine, databaseName string) bool {
	location, _ := engines.PriorBackup(engine)
	return location != engines.BackupInDatabase || databaseName == engines.BackupDatabaseName(engine)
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
func refuseLinkedReadsShadowedByPrivateLinks(ctx context.Context, driver db.Driver, instance *store.InstanceMessage, queryContext db.QueryContext, accesses []StatementAccess) error {
	if _, ok := parser.Capability[omnianalysis.DatabaseLinker](instance.Metadata.GetEngine()); !ok || queryContext.DataSourceType == storepb.DataSourceType_ADMIN {
		return nil
	}
	linked := LinkedColumns(accesses)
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

// LinkReads returns the tables a statement reads, named or behind a view. A refusal
// that keeps masking on the instance a link reaches holds wherever the link is
// read, as a view over a link still returns the rows the link reaches.
func LinkReads(access omnianalysis.StatementAccess) omnianalysis.ColumnSet {
	reads := make(omnianalysis.ColumnSet, len(access.Tables)+len(access.TablesBehindViews))
	for _, tables := range []omnianalysis.ColumnSet{access.Tables, access.TablesBehindViews} {
		for table := range tables {
			reads[table] = true
		}
	}
	return reads
}

// LinkedColumns lists the columns reached through a resolved database link, in a stable order.
func LinkedColumns(accesses []StatementAccess) []omnianalysis.ColumnResource {
	var linked []omnianalysis.ColumnResource
	for _, access := range accesses {
		for table := range LinkReads(access.StatementAccess) {
			if table.Instance != "" {
				linked = append(linked, table)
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

// notFoundSyncDatabases returns the databases not in synced that a span missing
// metadata reads: those the statement names, those behind the views it reads,
// and the one the missing resource is in. A statement whose result failed is
// skipped, since its rows need no masking.
func notFoundSyncDatabases(spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, synced map[string]bool) map[string]bool {
	databases := make(map[string]bool)
	for i, result := range results {
		if i < len(spans) && result.Error == "" {
			addMissingDatabases(databases, spans[i], synced)
		}
	}
	return databases
}

// addMissingDatabases adds to databases those not in synced that span reads or
// that hold the resource it misses, when it misses metadata.
func addMissingDatabases(databases map[string]bool, span *omnianalysis.ResolvedSpan, synced map[string]bool) {
	if span == nil || span.LookupFailure() == nil {
		return
	}
	addReadDatabases(databases, span, synced)
	if notFound := span.NotFoundError; notFound != nil && notFound.Database != nil && *notFound.Database != "" && !synced[*notFound.Database] {
		databases[*notFound.Database] = true
	}
}

// staleColumnSyncDatabases returns the unsynced databases a span reads when
// masking would refuse its misaligned result and the result names a column the
// span lacks, which proves the synced schema stale. A mismatch of known names,
// such as hidden columns the span expands, is refused without a sync, since a
// sync there could repeat on every query.
func (m *queryMasker) staleColumnSyncDatabases(ctx context.Context, spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, synced map[string]bool) (map[string]bool, error) {
	databases := make(map[string]bool)
	for i, result := range results {
		if i >= len(spans) || !returnsUnresolvedColumn(m.instance.Metadata.GetEngine(), spans[i], result) {
			continue
		}
		reads := make(map[string]bool)
		addReadDatabases(reads, spans[i], synced)
		if len(reads) == 0 {
			continue
		}
		touches, err := m.spanTouchesMaskedColumns(ctx, spans[i])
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
func returnsUnresolvedColumn(engine storepb.Engine, span *omnianalysis.ResolvedSpan, result *v1pb.QueryResult) bool {
	if span == nil || returnsPlan(engine, span.Type, span.ExplainAnalyze) || result.Error != "" || !columnsMisaligned(span, len(result.ColumnNames), len(result.Rows) > 0) {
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
		if span == nil || span.UnresolvedColumnsError == nil {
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

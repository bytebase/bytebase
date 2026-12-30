package query

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// lineage is what Bytebase knows of an execution's statements: what each
// accesses, and where the columns of its result come from.
type lineage struct {
	run execution
	// database is the one the session starts in.
	database string
	// before are the accesses of the script's statements that ran before this
	// execution.
	before []StatementAccess
	// afterUntraced is set when an untraced statement of the script ran before
	// this execution, which leaves these untraced too.
	afterUntraced bool
	accesses      []StatementAccess
	// spans holds the span of each statement or, when untraced is set, of each
	// before the first whose result columns Bytebase cannot trace. The rest
	// count as untraced too: they run on the same session, where that one may
	// have left what it read in a variable.
	spans    []*omnianalysis.ResolvedSpan
	untraced bool
	// unmasked is set when the untraced statements are not masked, though a
	// column of the instance may be, by what the script names: the user is
	// exempt in every database of it, or no table of it has a masked column.
	unmasked bool
}

// resolveAccess resolves what the statements access. An engine that states
// that on their spans alone has the spans resolved with it.
func (l *lineage) resolveAccess(ctx context.Context, fresh bool) error {
	if l.run.accesses != nil {
		accesses, err := l.run.accesses(ctx, fresh)
		if err != nil {
			return err
		}
		l.accesses = accesses
		return nil
	}
	spans, err := l.run.spans(ctx, fresh)
	if err != nil {
		return err
	}
	l.accesses, l.spans = SpanAccesses(spans), spans
	return nil
}

// resolveSpans resolves where the columns of the results come from, and the
// accesses again when fresh is set. On an engine that resolves access apart
// from lineage, a statement whose columns cannot be traced is no error.
func (l *lineage) resolveSpans(ctx context.Context, fresh bool) error {
	if fresh {
		if err := l.resolveAccess(ctx, true); err != nil {
			return err
		}
	}
	if l.run.accesses == nil {
		return nil
	}
	if l.afterUntraced {
		l.spans, l.untraced = nil, true
		return nil
	}
	spans, err := l.run.spans(ctx, fresh)
	if err != nil {
		var unsynced *unsyncedDatabaseError
		var catalog *catalogError
		if ctx.Err() != nil || errors.As(err, &unsynced) || errors.As(err, &catalog) {
			return err
		}
		slog.Warn("cannot trace the columns a statement reads", log.BBError(err))
	}
	l.spans, l.untraced = spans, err != nil
	return nil
}

// cutUntraced marks the lineage untraced from the first span that did not
// resolve, and reports whether any of it is untraced. Nothing is on an engine
// that states access on the span alone.
func (l *lineage) cutUntraced(engine storepb.Engine) bool {
	if l.run.accesses == nil {
		return false
	}
	if i := slices.IndexFunc(l.spans, func(span *omnianalysis.ResolvedSpan) bool { return unresolved(engine, span) }); i >= 0 {
		l.spans, l.untraced = l.spans[:i], true
	}
	return l.untraced
}

// unresolved reports a span that does not tell where the columns of its
// statement's result come from.
func unresolved(engine storepb.Engine, span *omnianalysis.ResolvedSpan) bool {
	return span != nil && !returnsPlan(engine, span.Type, span.ExplainAnalyze) &&
		(span.LookupFailure() != nil || span.UnresolvedColumnsError != nil || span.FunctionNotSupportedError != nil)
}

// untracedAccesses are the accesses of the untraced statements.
func (l *lineage) untracedAccesses() []StatementAccess {
	return l.accesses[min(len(l.spans), len(l.accesses)):]
}

// withholdUntraced decides what becomes of the untraced statements of known.
// Where a column they read may be masked, masks is true and their results are
// masked in full, unless one has conditions: the rows it returns would tell
// about the values the conditions use, so refusal says why it is not run.
// Where nothing can be masked for the user, masks is false and nothing is
// withheld.
func (m *queryMasker) withholdUntraced(ctx context.Context, known *lineage) (masks bool, refusal *maskingRefusal, err error) {
	untraced := known.untracedAccesses()
	if masks, err = m.masksUntraced(ctx, known); err != nil {
		return false, nil, err
	}
	if !masks {
		known.spans, known.untraced = nil, false
		return false, nil, nil
	}
	if !slices.ContainsFunc(untraced, func(access StatementAccess) bool { return access.HasConditions }) {
		return true, nil, nil
	}
	refusal = &maskingRefusal{reason: v1pb.QueryResult_MaskingRefusal_UNTRACED_COLUMNS}
	if known.afterUntraced {
		refusal.message = fmt.Sprintf("Bytebase cannot trace the columns that an earlier statement of this script reads, so it cannot check whether the conditions of this one use masked data. "+
			"Run this statement by itself, or request access to the unmasked data%s.", AccessPlace(ctx))
		return true, refusal, nil
	}
	refusal.objects = m.untracedObjects(untraced)
	refusal.message = fmt.Sprintf("Bytebase cannot trace the columns %s, so it cannot check whether the conditions use masked data. "+
		"Check the names and sync the database%s if its schema has changed, remove the conditions to see the result fully masked, or request access to the unmasked data%s.", m.untracedSource(untraced), SyncPlace(ctx), AccessPlace(ctx))
	return true, refusal, nil
}

// masksUntraced reports whether a column that the untraced statements of known
// read may be masked for the user, and sets known.unmasked when what the script
// names says that none is.
func (m *queryMasker) masksUntraced(ctx context.Context, known *lineage) (bool, error) {
	if slices.ContainsFunc(known.untracedAccesses(), readsAnotherServer) {
		return true, nil
	}
	if masks, err := m.masksOnInstance(ctx); err != nil || !masks {
		return false, err
	}
	var err error
	if known.unmasked, err = m.exemptsScript(ctx, known); err != nil {
		return false, err
	}
	known.unmasked = known.unmasked || !m.readsMaskable(ctx, known)
	return !known.unmasked, nil
}

// readsMaskable reports whether a column of a table that the script read up to
// the statements of known can be masked for the user. What a statement reads
// beside the tables it names, and an answer that cannot be told, count as one.
func (m *queryMasker) readsMaskable(ctx context.Context, known *lineage) bool {
	if known.afterUntraced {
		return true
	}
	tables := make(omnianalysis.ColumnSet)
	for _, access := range slices.Concat(known.before, known.accesses) {
		if !access.ReadsKnown || len(access.Tables) == 0 {
			return true
		}
		maps.Copy(tables, access.Tables)
		maps.Copy(tables, access.TablesBehindViews)
	}
	if err := m.preloadColumns(ctx, tables); err != nil {
		slog.Warn("cannot tell whether a statement reads a table with masked columns", log.BBError(err))
		return true
	}
	for table := range tables {
		if m.canMaskTable(table) {
			return true
		}
	}
	return false
}

// canMaskTable reports whether a column of table can be masked for the user.
func (m *queryMasker) canMaskTable(table omnianalysis.ColumnResource) bool {
	scope := m.dbs[table.Database]
	if table.Server != "" || table.Instance != "" || scope == nil || scope.db == nil || isBackupTable(m.instance.Metadata.GetEngine(), table) {
		return true
	}
	schemaName, tableName, tagged := scope.schema.TaggedColumns(table.Schema, table.Table)
	if tableName == "" {
		// A view returns columns of the tables it reads, which are checked too.
		schema := scope.schema.Schema(table.Schema)
		return schema.View(table.Table) == nil && schema.MaterializedView(table.Table) == nil
	}
	project := m.projectScope(scope.db)
	return !m.eval.exempts(scope.db, project.exemptions) &&
		m.eval.canMaskTable(maskTarget{db: scope.db, schema: schemaName, table: tableName, classificationID: project.classificationID}, tagged)
}

// exemptsScript reports whether the user's exemptions cover the whole of each
// database that the script read up to the statements of known, so that
// whichever columns their results come from, none is masked. The statements
// before count since an untraced one may return what they left in a variable or
// a temporary table. A view or function whose own reads are unknown counts as
// its own database.
func (m *queryMasker) exemptsScript(ctx context.Context, known *lineage) (bool, error) {
	if known.afterUntraced {
		return false, nil
	}
	databases := make(map[string]bool)
	for _, access := range slices.Concat(known.before, known.accesses) {
		names := len(access.Tables) + len(access.TablesBehindViews) + len(access.Unexpanded)
		if names == 0 {
			// What it reads, if anything, is in the session: a variable, or the
			// database a function it calls is in.
			databases[cmp.Or(access.Database, known.database)] = true
		}
		for _, objects := range []omnianalysis.ColumnSet{access.Tables, access.TablesBehindViews, access.Unexpanded} {
			for object := range objects {
				if object.Server != "" || object.Instance != "" {
					return false, nil
				}
				databases[object.Database] = true
			}
		}
	}
	if err := m.preload(ctx, slices.Collect(maps.Keys(databases))); err != nil {
		return false, err
	}
	for name := range databases {
		scope := m.dbs[name]
		if scope == nil || scope.db == nil || !m.eval.exempts(scope.db, m.projectScope(scope.db).exemptions) {
			return false, nil
		}
	}
	return true, nil
}

// readsAnotherServer reports a statement that reads a table of another server,
// whose masking policies are not this instance's.
func readsAnotherServer(access StatementAccess) bool {
	for table := range LinkReads(access.StatementAccess) {
		if table.Server != "" {
			return true
		}
	}
	return false
}

// untracedObjects are the tables and views whose columns are not traced, among
// those the statements themselves name: a name behind a view may not be the
// reader's to see.
func (m *queryMasker) untracedObjects(accesses []StatementAccess) []string {
	var names []string
	for _, access := range accesses {
		for object := range access.Tables {
			if access.Unexpanded[object] || m.isEncryptedView(object) {
				names = append(names, object.String())
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// isEncryptedView reports whether SQL Server withholds the definition of
// object, a view: only then does a sync name the tables it reads.
func (m *queryMasker) isEncryptedView(object omnianalysis.ColumnResource) bool {
	scope := m.dbs[object.Database]
	return m.instance.Metadata.GetEngine() == storepb.Engine_MSSQL && scope != nil &&
		len(scope.schema.Schema(object.Schema).View(object.Table).GetDependencyColumns()) > 0
}

// untracedSource says which columns are not traced.
func (m *queryMasker) untracedSource(accesses []StatementAccess) string {
	names := m.untracedObjects(accesses)
	if len(names) == 0 {
		return "this query reads"
	}
	return "of " + strings.Join(names, ", ")
}

// maskUntraced masks in full the results of the untraced statements, among the
// execution's results, and any result set beyond its statements.
func (m *queryMasker) maskUntraced(l *lineage, results []*v1pb.QueryResult) {
	engine := m.instance.Metadata.GetEngine()
	for i := len(l.spans); i < len(results); i++ {
		if i < len(l.accesses) && returnsPlan(engine, l.accesses[i].Type, l.accesses[i].ExplainAnalyze) {
			continue
		}
		result := results[i]
		if result.Error != "" {
			result.Error, result.DetailedError = m.untracedErrorMessage(l.untracedAccesses()), nil
		}
		// A message may quote a value, as PRINT does.
		result.Messages = nil
		full := masker.NewDefaultFullMasker()
		for _, row := range result.Rows {
			for j, value := range row.Values {
				if value != nil {
					row.Values[j] = full.Mask(value)
				}
			}
		}
		result.Masked = make([]*v1pb.MaskingReason, len(result.ColumnNames))
		for j := range result.Masked {
			result.Masked[j] = &v1pb.MaskingReason{Algorithm: "Full mask", Context: "Bytebase cannot tell which columns this result comes from"}
		}
	}
}

func (m *queryMasker) untracedErrorMessage(accesses []StatementAccess) string {
	return fmt.Sprintf("Query execution failed. Error details are hidden because Bytebase cannot trace the columns %s, which may be masked.", m.untracedSource(accesses))
}

// maskExecutionError returns err, the failure of a whole execution, or one that
// hides it when it may quote a masked value. A statement that runs alone
// reports its failure in its result, but SQL Server fails a batch of several as
// a whole and does not say which failed, so any of them may be quoted.
func (m *queryMasker) maskExecutionError(ctx context.Context, known *lineage, err error) error {
	var timedOut *queryTimeoutError
	if len(known.accesses) < 2 || errors.As(err, &timedOut) || connect.CodeOf(err) == connect.CodeCanceled {
		return err
	}
	engine := m.instance.Metadata.GetEngine()
	if known.cutUntraced(engine) {
		masks, checkErr := m.masksUntraced(ctx, known)
		if checkErr != nil {
			return connect.NewError(connect.CodeInternal, checkErr.Error())
		}
		if !masks {
			return err
		}
		return errors.New(m.untracedErrorMessage(known.untracedAccesses()))
	}
	for _, span := range known.spans {
		if span == nil {
			continue
		}
		touches, checkErr := m.spanTouchesMaskedColumns(ctx, span)
		if checkErr != nil {
			return connect.NewError(connect.CodeInternal, checkErr.Error())
		}
		if touches || unresolved(engine, span) {
			return errors.New(maskedQueryErrorMessage)
		}
	}
	return err
}

// masksOnInstance reports whether a column of any database on the instance can
// be masked. A statement that is untraced may read any of them.
func (m *queryMasker) masksOnInstance(ctx context.Context) (bool, error) {
	if m.masksInstance != nil {
		return *m.masksInstance, nil
	}
	workspace := common.GetWorkspaceIDFromContext(ctx)
	databases, err := m.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &m.instance.ResourceID})
	if err != nil {
		return false, errors.Wrap(err, "failed to list databases")
	}
	// Most rules reach a database whatever its tags.
	masks := slices.ContainsFunc(databases, func(database *store.DatabaseMessage) bool {
		return m.eval.canMask(database, store.CatalogTags{})
	})
	if !masks {
		tags, err := m.store.ListCatalogTags(ctx, workspace, m.instance.ResourceID)
		if err != nil {
			return false, errors.Wrap(err, "failed to list the databases with tagged columns")
		}
		masks = slices.ContainsFunc(databases, func(database *store.DatabaseMessage) bool {
			tag, tagged := tags[database.DatabaseName]
			return tagged && m.eval.canMask(database, tag)
		})
	}
	m.masksInstance = &masks
	return masks, nil
}

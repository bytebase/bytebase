package query

import (
	"context"
	"fmt"
	"log/slog"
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
	accesses []StatementAccess
	// spans holds the span of each statement or, when untraced is set, of each
	// before the first whose result columns Bytebase cannot trace. The rest
	// count as untraced too: they run on the same session, where that one may
	// have left what it read in a variable.
	spans    []*omnianalysis.ResolvedSpan
	untraced bool
}

// resolveLineage resolves known for the masking of run's results, and its
// accesses too when fresh is set. On an engine that resolves access apart from
// lineage, a statement whose columns cannot be traced is no error.
func (m *queryMasker) resolveLineage(ctx context.Context, run execution, fresh bool, known *lineage) error {
	if run.accesses == nil {
		spans, err := run.spans(ctx, fresh)
		if err != nil {
			return err
		}
		known.accesses, known.spans = SpanAccesses(spans), spans
		return nil
	}
	if fresh {
		accesses, err := run.accesses(ctx, true)
		if err != nil {
			return err
		}
		known.accesses = accesses
	}
	if m != nil && m.untraced {
		known.spans, known.untraced = nil, true
		return nil
	}
	spans, err := run.spans(ctx, fresh)
	if err != nil {
		var unsynced *unsyncedDatabaseError
		var catalog *catalogError
		if ctx.Err() != nil || errors.As(err, &unsynced) || errors.As(err, &catalog) {
			return err
		}
		slog.Warn("cannot trace the columns a statement reads", log.BBError(err))
	}
	known.spans, known.untraced = spans, err != nil
	return nil
}

// cutUntraced marks the lineage untraced from the first span that did not
// resolve, and reports whether any of it is untraced.
func (l *lineage) cutUntraced(engine storepb.Engine) bool {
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
// Where nothing can be masked, masks is false and nothing is withheld.
func (m *queryMasker) withholdUntraced(ctx context.Context, instance *store.InstanceMessage, known *lineage) (masks bool, refusal string, err error) {
	untraced := known.untracedAccesses()
	if !slices.ContainsFunc(untraced, readsAnotherServer) {
		if masks, err = m.masksOnInstance(ctx, instance); err != nil {
			return false, "", err
		}
		if !masks {
			known.spans, known.untraced = nil, false
			return false, "", nil
		}
	}
	if !slices.ContainsFunc(untraced, func(access StatementAccess) bool { return access.HasConditions }) {
		return true, "", nil
	}
	if m.untraced {
		return true, "Bytebase cannot trace the columns that an earlier statement of this script reads, so it cannot check whether the conditions of this one use masked data. " +
			"Run this statement by itself, or request access to the unmasked data.", nil
	}
	return true, fmt.Sprintf("Bytebase cannot trace the columns %s, so it cannot check whether the conditions use masked data. "+
		"Check the names and sync the database if its schema has changed, remove the conditions to see the result fully masked, or request access to the unmasked data.", untracedSource(untraced)), nil
}

// readsAnotherServer reports a statement that reads a table of another server,
// whose masking policies are not this instance's.
func readsAnotherServer(access StatementAccess) bool {
	for _, tables := range []omnianalysis.ColumnSet{access.Tables, access.TablesBehindViews} {
		for table := range tables {
			if table.Server != "" {
				return true
			}
		}
	}
	return false
}

// untracedSource says which columns are not traced, by the names the
// statements themselves use: a name behind a view may not be the reader's to
// see.
func untracedSource(accesses []StatementAccess) string {
	var names []string
	for _, access := range accesses {
		for object := range access.Unexpanded {
			if access.Tables[object] {
				names = append(names, object.String())
			}
		}
	}
	if len(names) == 0 {
		return "this query reads"
	}
	slices.Sort(names)
	return "of " + strings.Join(slices.Compact(names), ", ")
}

// maskUntraced masks in full the results of the untraced statements, among the
// execution's results, and any result set beyond its statements.
func (l *lineage) maskUntraced(engine storepb.Engine, results []*v1pb.QueryResult) {
	for i := len(l.spans); i < len(results); i++ {
		if i < len(l.accesses) && returnsPlan(engine, l.accesses[i].Type, l.accesses[i].ExplainAnalyze) {
			continue
		}
		result := results[i]
		if result.Error != "" {
			result.Error, result.DetailedError = untracedErrorMessage(l.untracedAccesses()), nil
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

func untracedErrorMessage(accesses []StatementAccess) string {
	return fmt.Sprintf("Query execution failed. Error details are hidden because Bytebase cannot trace the columns %s, which may be masked.", untracedSource(accesses))
}

// maskExecutionError returns err, the failure of a whole execution, or one that
// hides it when it may quote a masked value. A statement that runs alone
// reports its failure in its result, but SQL Server fails a batch of several as
// a whole and does not say which failed, so any of them may be quoted.
func (m *queryMasker) maskExecutionError(ctx context.Context, instance *store.InstanceMessage, user *store.UserMessage, run execution, known *lineage, err error) error {
	var timedOut *queryTimeoutError
	if len(known.accesses) < 2 || errors.As(err, &timedOut) || connect.CodeOf(err) == connect.CodeCanceled {
		return err
	}
	engine := instance.Metadata.GetEngine()
	if run.accesses != nil && known.cutUntraced(engine) {
		masks, _, checkErr := m.withholdUntraced(ctx, instance, known)
		if checkErr != nil {
			return connect.NewError(connect.CodeInternal, checkErr.Error())
		}
		if masks {
			return errors.New(untracedErrorMessage(known.untracedAccesses()))
		}
	}
	for _, span := range known.spans {
		if span == nil {
			continue
		}
		touches, checkErr := m.spanTouchesMaskedColumns(ctx, instance, user, span)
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
func (m *queryMasker) masksOnInstance(ctx context.Context, instance *store.InstanceMessage) (bool, error) {
	if masks, ok := m.maskedInstances[instance.ResourceID]; ok {
		return masks, nil
	}
	workspace := common.GetWorkspaceIDFromContext(ctx)
	databases, err := m.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &instance.ResourceID})
	if err != nil {
		return false, errors.Wrap(err, "failed to list databases")
	}
	// Most rules reach a database whatever its tags.
	masks := slices.ContainsFunc(databases, func(database *store.DatabaseMessage) bool {
		return m.eval.canMask(database, store.CatalogTags{})
	})
	if !masks {
		tags, err := m.store.ListCatalogTags(ctx, workspace, instance.ResourceID)
		if err != nil {
			return false, errors.Wrap(err, "failed to list the databases with tagged columns")
		}
		masks = slices.ContainsFunc(databases, func(database *store.DatabaseMessage) bool {
			return m.eval.canMask(database, tags[database.DatabaseName])
		})
	}
	m.maskedInstances[instance.ResourceID] = masks
	return masks, nil
}

package query

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"
	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/store"
)

// StatementSink receives each exported statement's SQL text and streams its
// masked result rows.
type StatementSink interface {
	BeginStatement(index int, statement string, columns []string) (RowConsumer, error)
}

// RowConsumer consumes one statement's masked rows in order.
type RowConsumer interface {
	ConsumeRow(values []*v1pb.RowValue) error
	Close() error
}

// StreamExport executes statements as one run of originalStatement and streams
// masked rows into sink without materializing result sets in memory. It enforces
// the same access checks, metadata sync, predicate refusals, masking rules, and
// error redaction as RunStatements.
func (e Env) StreamExport(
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
	sink StatementSink,
) (time.Duration, error) {
	resolveSpans := e.executionSpans(instance, database, statements, queryContext.Schema)
	return e.streamStatements(ctx, user, instance, database, driver, statements, resolveSpans, originalStatement, queryContext, optionalAccessCheck, multiStatement, sink)
}

func (e Env) streamStatements(
	ctx context.Context,
	user *store.UserMessage,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	driver db.Driver,
	statements []omnianalysis.QuerySpanStatement,
	resolveSpans spanResolver,
	originalStatement string,
	queryContext db.QueryContext,
	optionalAccessCheck AccessCheck,
	multiStatement bool,
	sink StatementSink,
) (time.Duration, error) {
	preExecErr := func(err error) error {
		if errors.Is(ctx.Err(), context.Canceled) {
			return interruptedQueryError(ctx.Err(), 0)
		}
		return err
	}

	spans, err := resolveSpans(ctx, false)
	if err != nil {
		return 0, preExecErr(err)
	}
	if optionalAccessCheck != nil {
		if err := optionalAccessCheck(ctx, instance, database, user, spans, queryContext.Explain, statements, queryContext.Schema, multiStatement); err != nil {
			return 0, preExecErr(err)
		}
		slog.Debug("optional access check", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName))
	}

	engine := instance.Metadata.GetEngine()
	supportsColumn := engines.Supports(engine, engines.ColumnMasking)
	supportsDocument := engines.Supports(engine, engines.DocumentMasking)
	var qm *queryMasker
	var docPlan *documentMaskingPlan
	maskingEnabled := (supportsColumn || supportsDocument) && !queryContext.Explain && !queryContext.SkipMasking &&
		e.License.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_DATA_MASKING, instance) == nil
	columnMasking := maskingEnabled && supportsColumn
	documentMasking := maskingEnabled && supportsDocument
	queryContext.MaskingEnabled = columnMasking

	if maskingEnabled {
		if qm, err = newQueryMasker(ctx, e.Store); err != nil {
			return 0, preExecErr(connect.NewError(connect.CodeInternal, errors.New(err.Error())))
		}
		if columnMasking {
			if unresolved := unresolvedColumnDatabases(spans, instance); len(unresolved) > 0 {
				if err := syncDatabaseMetadata(ctx, e.Store, e.Syncer, instance, unresolved); err != nil {
					return 0, preExecErr(err)
				}
				qm.invalidateSchemas(unresolved)
				if spans, err = resolveSpans(ctx, true); err != nil {
					return 0, preExecErr(err)
				}
			}
		}
		var refusal string
		if docPlan, refusal, err = qm.check(ctx, instance, database, user, driver, spans, queryContext.Container, columnMasking, documentMasking); err != nil {
			return 0, preExecErr(err)
		}
		if refusal != "" {
			return 0, errors.Errorf("failed to exec the SQL with error: %v", refusal)
		}
	}
	if err := refuseLinkedReadsShadowedByPrivateLinks(ctx, driver, instance, queryContext, spans); err != nil {
		return 0, preExecErr(err)
	}

	var queryCtx context.Context
	var cancelQuery context.CancelFunc
	var timeout time.Duration
	if queryContext.Timeout != nil {
		timeout = queryContext.Timeout.AsDuration()
		slog.Debug("create query context with timeout", slog.Duration("timeout", timeout))
		queryCtx, cancelQuery = context.WithTimeout(ctx, timeout)
	} else {
		queryCtx, cancelQuery = context.WithCancel(ctx)
	}
	defer cancelQuery()

	stream := &exportResultStream{
		ctx:             ctx,
		queryCtx:        queryCtx,
		cancelQuery:     cancelQuery,
		timeout:         timeout,
		env:             e,
		user:            user,
		instance:        instance,
		database:        database,
		driver:          driver,
		queryContext:    queryContext,
		resolveSpans:    resolveSpans,
		spans:           spans,
		qm:              qm,
		docPlan:         docPlan,
		maskingEnabled:  maskingEnabled,
		columnMasking:   columnMasking,
		documentMasking: documentMasking,
		sink:            sink,
	}

	slog.Debug("start streaming export with timeout", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName), slog.String("statement", originalStatement))
	start := time.Now()
	queryErr := driver.QueryStream(queryCtx, originalStatement, queryContext, stream)
	duration := time.Since(start)
	stream.closeConsumer()

	if err := stream.resolveError(queryErr); err != nil {
		return duration, err
	}
	slog.Debug("streaming export success", slog.String("instance", instance.ResourceID), slog.String("statement", originalStatement), slog.Duration("duration", duration))
	return duration, nil
}

type exportResultStream struct {
	ctx             context.Context
	queryCtx        context.Context
	cancelQuery     context.CancelFunc
	timeout         time.Duration
	env             Env
	user            *store.UserMessage
	instance        *store.InstanceMessage
	database        *store.DatabaseMessage
	driver          db.Driver
	queryContext    db.QueryContext
	resolveSpans    spanResolver
	spans           []*omnianalysis.ResolvedSpan
	qm              *queryMasker
	docPlan         *documentMaskingPlan
	maskingEnabled  bool
	columnMasking   bool
	documentMasking bool
	sink            StatementSink
	synced          map[string]bool
	// syncDBs overrides syncDatabaseMetadata in unit tests when non-nil.
	syncDBs func(ctx context.Context, databaseNames map[string]bool) error

	resultOrdinal int
	header        odriver.ResultHeader
	colNames      []string
	started       bool
	hasRows       bool
	consumer      RowConsumer
	maskers       []masker.Masker
	scratchValues []v1pb.RowValue
	scratchPtrs   []*v1pb.RowValue
	docRows       [][]string

	abortErr error
}

func (s *exportResultStream) abort(err error) error {
	if s.abortErr == nil {
		s.abortErr = err
	}
	if s.cancelQuery != nil {
		s.cancelQuery()
	}
	s.closeConsumer()
	return err
}

// resolveError orders parent cancellation and deadlines ahead of callback aborts,
// and keeps callback aborts ahead of queryCtx.Err() because abort cancels queryCtx.
func (s *exportResultStream) resolveError(queryErr error) error {
	if errors.Is(s.ctx.Err(), context.Canceled) {
		return interruptedQueryError(s.ctx.Err(), s.timeout)
	}
	if (s.queryCtx != nil && errors.Is(s.queryCtx.Err(), context.DeadlineExceeded)) ||
		errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		return interruptedQueryError(context.DeadlineExceeded, s.timeout)
	}
	if s.abortErr != nil {
		return s.abortErr
	}
	if queryErr != nil {
		if errors.Is(queryErr, context.DeadlineExceeded) {
			return interruptedQueryError(context.DeadlineExceeded, s.timeout)
		}
		if errors.Is(queryErr, context.Canceled) {
			return interruptedQueryError(context.Canceled, s.timeout)
		}
		return queryErr
	}
	return nil
}

func (s *exportResultStream) closeConsumer() {
	if s.consumer != nil {
		_ = s.consumer.Close()
		s.consumer = nil
	}
}

func (s *exportResultStream) currentSpan() (*omnianalysis.ResolvedSpan, bool) {
	idx := s.header.StatementIndex
	if idx < 0 || idx >= len(s.spans) {
		return nil, false
	}
	return s.spans[idx], true
}

func (s *exportResultStream) OnResultStart(header odriver.ResultHeader) error {
	s.closeConsumer()
	s.header = header
	s.started = false
	s.hasRows = false
	s.maskers = nil
	if cap(s.colNames) < len(header.Columns) {
		s.colNames = make([]string, len(header.Columns))
	} else {
		s.colNames = s.colNames[:len(header.Columns)]
	}
	for i, col := range header.Columns {
		s.colNames[i] = col.Name
	}
	return nil
}

func (s *exportResultStream) OnRows(batch [][]odriver.Value) error {
	if len(batch) == 0 {
		return nil
	}
	s.hasRows = true
	if !s.started {
		if err := s.ensureStarted(true, s.colNames); err != nil {
			return s.abort(err)
		}
	}

	var maskedDocRows [][]string
	if s.documentMasking && s.docPlan != nil {
		var err error
		maskedDocRows, err = s.maskDocumentBatch(batch)
		if err != nil {
			return s.abort(err)
		}
	}

	for r, row := range batch {
		cols := len(row)
		s.ensureScratch(cols)
		for j, val := range row {
			rv := &s.scratchValues[j]
			drivers.SetRowValue(rv, val)
			if sv, ok := rv.Kind.(*v1pb.RowValue_StringValue); ok {
				sv.StringValue = common.SanitizeUTF8String(sv.StringValue)
			}
			if maskedDocRows != nil && j < len(maskedDocRows[r]) && maskedDocRows[r][j] != rv.GetStringValue() {
				if sv, ok := rv.Kind.(*v1pb.RowValue_StringValue); ok {
					sv.StringValue = maskedDocRows[r][j]
				} else {
					rv.Kind = &v1pb.RowValue_StringValue{StringValue: maskedDocRows[r][j]}
				}
			}
			if j < len(s.maskers) && s.maskers[j] != nil {
				s.scratchPtrs[j] = s.maskers[j].Mask(rv)
			} else {
				s.scratchPtrs[j] = rv
			}
		}
		if err := s.consumer.ConsumeRow(s.scratchPtrs[:cols]); err != nil {
			return s.abort(err)
		}
	}
	return nil
}

func (s *exportResultStream) OnResultEnd(end odriver.ResultEnd) error {
	defer func() {
		s.resultOrdinal++
	}()
	if end.Truncated {
		return s.abort(errors.Errorf(
			"failed to exec the SQL with error: Output of query exceeds max allowed output size of %dMB",
			s.queryContext.MaximumSQLResultSize/1024/1024,
		))
	}
	if end.Err != nil {
		if s.queryCtx != nil {
			if ctxErr := s.queryCtx.Err(); ctxErr != nil {
				return s.abort(interruptedQueryError(ctxErr, s.timeout))
			}
		}
		errMsg, err := s.formatStatementError(end.Err)
		if err != nil {
			return s.abort(err)
		}
		return s.abort(errors.Errorf("failed to exec the SQL with error: %v", errMsg))
	}

	if !s.started {
		cols := s.colNames
		var affectedRow *int64
		if len(s.header.Columns) == 0 && end.AffectedRows != nil {
			cols = []string{"Affected Rows"}
			affectedRow = end.AffectedRows
		}
		if err := s.ensureStarted(false, cols); err != nil {
			return s.abort(err)
		}
		if s.documentMasking && s.docPlan != nil && affectedRow == nil {
			if err := s.checkEmptyDocumentResult(); err != nil {
				return s.abort(err)
			}
		}
		if affectedRow != nil {
			s.ensureScratch(1)
			rv := &s.scratchValues[0]
			drivers.SetRowValue(rv, odriver.Value{Kind: odriver.Int64, Int64: *affectedRow})
			s.scratchPtrs[0] = rv
			if err := s.consumer.ConsumeRow(s.scratchPtrs[:1]); err != nil {
				return s.abort(err)
			}
		}
	}

	consumer := s.consumer
	s.consumer = nil
	if consumer != nil {
		if err := consumer.Close(); err != nil {
			return s.abort(err)
		}
	}
	return nil
}

func (s *exportResultStream) ensureStarted(hasRows bool, columns []string) error {
	if err := s.syncSpanMetadataIfNeeded(); err != nil {
		return err
	}
	if err := s.prepareColumnMaskers(hasRows); err != nil {
		return err
	}
	consumer, err := s.sink.BeginStatement(s.resultOrdinal, s.header.Statement, columns)
	if err != nil {
		return err
	}
	s.consumer = consumer
	s.started = true
	return nil
}

func (s *exportResultStream) syncSpanMetadataIfNeeded() error {
	if s.queryContext.Explain {
		return nil
	}
	var newlySynced map[string]bool
	for {
		span, ok := s.currentSpan()
		if !ok || span == nil || span.LookupFailure() == nil {
			break
		}
		pending := make(map[string]bool)
		add := func(name string) {
			if name != "" && !s.synced[name] {
				pending[name] = true
			}
		}
		for _, tables := range []omnianalysis.ColumnSet{span.SourceColumns, span.TablesBehindViews} {
			for table := range tables {
				add(table.Database)
			}
		}
		if notFound := span.NotFoundError; notFound != nil && notFound.Database != nil {
			add(*notFound.Database)
		}
		if len(pending) == 0 {
			break
		}
		var syncErr error
		if s.syncDBs != nil {
			syncErr = s.syncDBs(s.ctx, pending)
		} else {
			syncErr = syncDatabaseMetadata(s.ctx, s.env.Store, s.env.Syncer, s.instance, pending)
		}
		if syncErr != nil {
			return syncErr
		}
		if s.synced == nil {
			s.synced = make(map[string]bool)
		}
		if newlySynced == nil {
			newlySynced = make(map[string]bool)
		}
		for name := range pending {
			s.synced[name] = true
			newlySynced[name] = true
		}
		slog.Debug("retry span resolution after sync metadata", slog.String("instance", s.instance.ResourceID), slog.String("database", s.database.DatabaseName))
		var err error
		s.spans, err = s.resolveSpans(s.ctx, true)
		if err != nil {
			return err
		}
	}
	if len(newlySynced) > 0 && s.maskingEnabled {
		s.qm.invalidateSchemas(newlySynced)
		docPlan, refusal, err := s.qm.check(s.ctx, s.instance, s.database, s.user, s.driver, s.spans, s.queryContext.Container, s.columnMasking, s.documentMasking)
		if err != nil {
			return err
		}
		if refusal != "" {
			return errors.Errorf("failed to exec the SQL with error: %v", refusal)
		}
		s.docPlan = docPlan
	}
	return nil
}

func (s *exportResultStream) prepareColumnMaskers(hasRows bool) error {
	if !s.columnMasking {
		return nil
	}
	span, ok := s.currentSpan()
	if !ok {
		if hasRows {
			return connect.NewError(connect.CodeInternal, errors.Errorf(
				"masking cannot be applied: the query returned extra result sets beyond the %d resolved statements, so the query was not returned",
				len(s.spans),
			))
		}
		return nil
	}
	if span == nil || returnsPlan(span) {
		return nil
	}
	if span.FunctionNotSupportedError != nil {
		return connect.NewError(connect.CodeInternal, errors.Errorf("masking error: %v", span.FunctionNotSupportedError))
	}
	if err := span.LookupFailure(); err != nil {
		return connect.NewError(connect.CodeInternal, errors.Errorf("masking error: %v", err))
	}
	if maskingBlockedByUnresolvedColumns(span, s.instance) {
		return connect.NewError(connect.CodeInternal, errors.Errorf("masking cannot be applied: %v, so the query was not returned", span.UnresolvedColumnsError))
	}
	if hasRows && span.Type != omnianalysis.DDL && len(s.colNames) != len(span.Results) {
		touches, err := s.qm.spanTouchesMaskedColumns(s.ctx, s.instance, s.user, span)
		if err != nil {
			return connect.NewError(connect.CodeInternal, errors.New(err.Error()))
		}
		if touches {
			return connect.NewError(connect.CodeInternal, errors.Errorf(
				"masking cannot be applied: the query returned %d columns but Bytebase resolved %d from the synced schema, so the query was not returned",
				len(s.colNames), len(span.Results),
			))
		}
	}
	maskers, _, err := s.qm.spanMaskers(s.ctx, s.instance, s.user, span)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get maskers for query span"))
	}
	s.maskers = maskers
	return nil
}

func (s *exportResultStream) formatStatementError(stmtErr error) (string, error) {
	errMsg := stmtErr.Error()
	if s.columnMasking {
		if span, ok := s.currentSpan(); ok && span != nil && !returnsPlan(span) {
			if maskingBlockedByUnresolvedColumns(span, s.instance) {
				return "", connect.NewError(connect.CodeInternal, errors.Errorf(
					"masking cannot be applied: %v, so the query was not returned",
					span.UnresolvedColumnsError,
				))
			}
			touches, err := s.qm.spanTouchesMaskedColumns(s.ctx, s.instance, s.user, span)
			if err != nil {
				return "", connect.NewError(connect.CodeInternal, errors.New(err.Error()))
			}
			if touches {
				errMsg = maskedQueryErrorMessage
			}
		}
	}
	if s.documentMasking && s.docPlan != nil && s.docPlan.maskers.masks() {
		errMsg = maskedQueryErrorMessage
	}
	return errMsg, nil
}

func (s *exportResultStream) maskDocumentBatch(batch [][]odriver.Value) ([][]string, error) {
	n := len(batch)
	if cap(s.docRows) < n {
		s.docRows = make([][]string, n)
	} else {
		s.docRows = s.docRows[:n]
	}
	for r, row := range batch {
		cols := len(row)
		if cap(s.docRows[r]) < cols {
			s.docRows[r] = make([]string, cols)
		} else {
			s.docRows[r] = s.docRows[r][:cols]
		}
		for j, val := range row {
			switch val.Kind {
			case odriver.String:
				s.docRows[r][j] = common.SanitizeUTF8String(val.String)
			case odriver.Structured:
				if _, err := structpb.NewValue(val.Structured); err != nil {
					s.docRows[r][j] = common.SanitizeUTF8String(fmt.Sprintf("%v", val.Structured))
				} else {
					s.docRows[r][j] = ""
				}
			default:
				s.docRows[r][j] = ""
			}
		}
	}
	stmtIdx := s.header.StatementIndex
	if stmtIdx < 0 {
		stmtIdx = s.resultOrdinal
	}
	err := s.docPlan.masking.MaskResult(stmtIdx, s.colNames, s.docRows, s.docPlan.maskers.maskFunc())
	var refusal *document.Refusal
	if errors.As(err, &refusal) {
		return nil, errors.Errorf("failed to exec the SQL with error: %v", refusal.Message)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return s.docRows, nil
}

func (s *exportResultStream) checkEmptyDocumentResult() error {
	stmtIdx := s.header.StatementIndex
	if stmtIdx < 0 {
		stmtIdx = s.resultOrdinal
	}
	err := s.docPlan.masking.MaskResult(stmtIdx, s.colNames, nil, s.docPlan.maskers.maskFunc())
	var refusal *document.Refusal
	if errors.As(err, &refusal) {
		return errors.Errorf("failed to exec the SQL with error: %v", refusal.Message)
	}
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (s *exportResultStream) ensureScratch(cols int) {
	if cap(s.scratchValues) < cols {
		s.scratchValues = make([]v1pb.RowValue, cols)
		s.scratchPtrs = make([]*v1pb.RowValue, cols)
	} else {
		s.scratchValues = s.scratchValues[:cols]
		s.scratchPtrs = s.scratchPtrs[:cols]
	}
}

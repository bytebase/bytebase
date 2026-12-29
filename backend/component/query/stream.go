package query

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/structpb"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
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
// error redaction as Run.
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
	sink StatementSink,
) (time.Duration, error) {
	run := e.newScript(instance, database, statements, queryContext.Schema).execution(0, len(statements))
	return e.newRequest(user, instance, database, driver, queryContext, optionalAccessCheck).stream(ctx, run, originalStatement, sink)
}

// stream runs text, whose statements run resolves, and streams its masked
// results into sink.
func (r *request) stream(ctx context.Context, run execution, text string, sink StatementSink) (time.Duration, error) {
	masking, refusal, err := r.prepare(ctx, run)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, interruptedQueryError(ctx.Err(), 0)
		}
		return 0, err
	}
	if refusal != "" {
		return 0, exportError(refusal)
	}

	stream := r.newExportStream(ctx, masking, sink)
	defer stream.cancelQuery()

	slog.Debug("start streaming export with timeout", slog.String("instance", r.instance.ResourceID), slog.String("database", r.database.DatabaseName), slog.String("statement", text))
	start := time.Now()
	queryErr := r.driver.QueryStream(stream.queryCtx, text, r.queryContext, stream)
	duration := time.Since(start)
	stream.closeConsumer()

	if err := stream.resolveError(queryErr); err != nil {
		return duration, err
	}
	slog.Debug("streaming export success", slog.String("instance", r.instance.ResourceID), slog.String("statement", text), slog.Duration("duration", duration))
	return duration, nil
}

// exportError reports why an export's SQL returned nothing.
func exportError(message string) error {
	return errors.Errorf("failed to exec the SQL with error: %v", message)
}

type exportResultStream struct {
	*request
	masking *resultMasking
	ctx     context.Context
	// queryCtx is the context the driver runs in, which ends at the timeout or
	// when a callback aborts.
	queryCtx    context.Context
	cancelQuery context.CancelFunc
	timeout     time.Duration
	sink        StatementSink
	synced      map[string]bool

	resultOrdinal int
	header        odriver.ResultHeader
	colNames      []string
	started       bool
	consumer      RowConsumer
	maskers       []masker.Masker
	scratchValues []v1pb.RowValue
	scratchPtrs   []*v1pb.RowValue
	docRows       [][]string

	abortErr error
}

// newExportStream returns a stream whose cancelQuery the caller must call.
func (r *request) newExportStream(ctx context.Context, masking *resultMasking, sink StatementSink) *exportResultStream {
	s := &exportResultStream{request: r, masking: masking, ctx: ctx, sink: sink, synced: make(map[string]bool)}
	if r.queryContext.Timeout != nil {
		s.timeout = r.queryContext.Timeout.AsDuration()
		s.queryCtx, s.cancelQuery = context.WithTimeout(ctx, s.timeout)
	} else {
		s.queryCtx, s.cancelQuery = context.WithCancel(ctx)
	}
	return s
}

func (s *exportResultStream) abort(err error) error {
	if s.abortErr == nil {
		s.abortErr = err
	}
	s.cancelQuery()
	s.closeConsumer()
	return err
}

// resolveError orders parent cancellation and deadlines ahead of callback aborts,
// and keeps callback aborts ahead of queryCtx.Err() because abort cancels queryCtx.
func (s *exportResultStream) resolveError(queryErr error) error {
	if errors.Is(s.ctx.Err(), context.Canceled) {
		return interruptedQueryError(s.ctx.Err(), s.timeout)
	}
	if errors.Is(s.queryCtx.Err(), context.DeadlineExceeded) || errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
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
		if s.masking.columns {
			return s.masker.maskExecutionError(s.ctx, s.instance, s.user, &s.masking.lineage, queryErr)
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
	if idx < 0 || idx >= len(s.masking.lineage.spans) {
		return nil, false
	}
	return s.masking.lineage.spans[idx], true
}

// currentUntraced reports whether the current result is masked in full: one of
// a statement that is untraced, or an extra one of such a script.
func (s *exportResultStream) currentUntraced() bool {
	_, traced := s.currentSpan()
	if !s.masking.columns || !s.masking.lineage.untraced || traced {
		return false
	}
	idx := s.header.StatementIndex
	if idx < 0 || idx >= len(s.masking.lineage.accesses) {
		return true
	}
	access := s.masking.lineage.accesses[idx]
	return !returnsPlan(s.instance.Metadata.GetEngine(), access.Type, access.ExplainAnalyze)
}

// withholdIfUntraced settles the masking of the current statement when its
// span did not resolve, for good after the metadata syncs.
func (s *exportResultStream) withholdIfUntraced() error {
	if !s.masking.columns {
		return nil
	}
	engine := s.instance.Metadata.GetEngine()
	span, traced := s.currentSpan()
	if traced && !unresolved(engine, span) {
		return nil
	}
	if !traced && !s.masking.lineage.untraced {
		return nil
	}
	if !s.masking.lineage.cutUntraced(engine) {
		return nil
	}
	masks, refusal, err := s.masker.withholdUntraced(s.ctx, s.instance, &s.masking.lineage)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error())
	}
	if refusal != "" {
		return exportError(refusal)
	}
	s.masking.columns = masks
	return nil
}

func (s *exportResultStream) OnResultStart(header odriver.ResultHeader) error {
	s.closeConsumer()
	s.header = header
	s.started = false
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
	if !s.started {
		if err := s.ensureStarted(true, s.colNames); err != nil {
			return s.abort(err)
		}
	}

	var maskedDocRows [][]string
	if s.masking.docPlan != nil {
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
		return s.abort(exportError(fmt.Sprintf("Output of query exceeds max allowed output size of %dMB", s.queryContext.MaximumSQLResultSize/1024/1024)))
	}
	if end.Err != nil {
		if ctxErr := s.queryCtx.Err(); ctxErr != nil {
			return s.abort(interruptedQueryError(ctxErr, s.timeout))
		}
		errMsg, err := s.formatStatementError(end.Err)
		if err != nil {
			return s.abort(err)
		}
		return s.abort(exportError(errMsg))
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
		if s.masking.docPlan != nil && affectedRow == nil {
			// The plan may refuse an empty result too.
			if err := s.maskDocumentRows(nil); err != nil {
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
	if err := s.syncMissingMetadata(); err != nil {
		return err
	}
	if err := s.withholdIfUntraced(); err != nil {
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

// syncMissingMetadata does for the current statement, before its first rows are
// masked, what request.syncMissingMetadata does for results already returned.
func (s *exportResultStream) syncMissingMetadata() error {
	if s.queryContext.Explain {
		return nil
	}
	resynced := false
	for {
		pending := make(map[string]bool)
		if span, ok := s.currentSpan(); ok {
			addMissingDatabases(pending, span, s.synced)
		}
		if len(pending) == 0 {
			break
		}
		if err := s.resync(s.ctx, &s.masking.lineage, pending); err != nil {
			return err
		}
		maps.Copy(s.synced, pending)
		resynced = true
	}
	if !resynced {
		return nil
	}
	refusal, err := s.checkMasking(s.ctx, s.masking)
	if err != nil {
		return err
	}
	if refusal != "" {
		return exportError(refusal)
	}
	return nil
}

func (s *exportResultStream) prepareColumnMaskers(hasRows bool) error {
	if !s.masking.columns {
		return nil
	}
	if s.currentUntraced() {
		s.maskers = make([]masker.Masker, len(s.colNames))
		for i := range s.maskers {
			s.maskers[i] = masker.NewDefaultFullMasker()
		}
		return nil
	}
	span, ok := s.currentSpan()
	if !ok {
		if hasRows && !s.masking.lineage.untraced {
			return connect.Errorf(connect.CodeInternal,
				"masking cannot be applied: the query returned extra result sets beyond the %d resolved statements, so the query was not returned",
				len(s.masking.lineage.spans),
			)
		}
		return nil
	}
	if span == nil || returnsPlan(s.instance.Metadata.GetEngine(), span.Type, span.ExplainAnalyze) {
		return nil
	}
	if span.FunctionNotSupportedError != nil {
		return connect.Errorf(connect.CodeInternal, "masking error: %v", span.FunctionNotSupportedError)
	}
	if err := span.LookupFailure(); err != nil {
		return connect.Errorf(connect.CodeInternal, "masking error: %v", err)
	}
	if err := unresolvedColumnsError(span); err != nil {
		return connect.NewError(connect.CodeInternal, err.Error())
	}
	if columnsMisaligned(span, len(s.colNames), hasRows) {
		touches, err := s.masker.spanTouchesMaskedColumns(s.ctx, s.instance, s.user, span)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err.Error())
		}
		if touches {
			return connect.NewError(connect.CodeInternal, misalignedColumnsError(span, len(s.colNames)).Error())
		}
	}
	maskers, _, err := s.masker.spanMaskers(s.ctx, s.instance, s.user, span)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get maskers for query span: %v", err).WithCause(err)
	}
	s.maskers = maskers
	return nil
}

func (s *exportResultStream) formatStatementError(stmtErr error) (string, error) {
	errMsg := stmtErr.Error()
	if err := s.withholdIfUntraced(); err != nil {
		return "", err
	}
	if s.currentUntraced() {
		errMsg = untracedErrorMessage(s.masking.lineage.untracedAccesses())
	} else if s.masking.columns {
		if span, ok := s.currentSpan(); ok && span != nil && !returnsPlan(s.instance.Metadata.GetEngine(), span.Type, span.ExplainAnalyze) {
			if err := unresolvedColumnsError(span); err != nil {
				return "", connect.NewError(connect.CodeInternal, err.Error())
			}
			touches, err := s.masker.spanTouchesMaskedColumns(s.ctx, s.instance, s.user, span)
			if err != nil {
				return "", connect.NewError(connect.CodeInternal, err.Error())
			}
			if touches {
				errMsg = maskedQueryErrorMessage
			}
		}
	}
	if s.masking.docPlan != nil && s.masking.docPlan.maskers.masks() {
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
	return s.docRows, s.maskDocumentRows(s.docRows)
}

// maskDocumentRows masks rows of the current result in place.
func (s *exportResultStream) maskDocumentRows(rows [][]string) error {
	stmtIdx := s.header.StatementIndex
	if stmtIdx < 0 {
		stmtIdx = s.resultOrdinal
	}
	plan := s.masking.docPlan
	err := plan.masking.MaskResult(stmtIdx, s.colNames, rows, plan.maskers.maskFunc())
	var refusal *document.Refusal
	if errors.As(err, &refusal) {
		return exportError(refusal.Message)
	}
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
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

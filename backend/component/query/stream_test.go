package query

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/document"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/component/export"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

type streamQueryDriver struct {
	db.Driver
	called     bool
	gotContext db.QueryContext
	streamFn   func(ctx context.Context, statement string, queryContext db.QueryContext, stream odriver.ResultStream) error
}

func (d *streamQueryDriver) QueryStream(ctx context.Context, statement string, queryContext db.QueryContext, stream odriver.ResultStream) error {
	d.called = true
	d.gotContext = queryContext
	if d.streamFn != nil {
		return d.streamFn(ctx, statement, queryContext, stream)
	}
	return nil
}

type capturedStatement struct {
	index     int
	statement string
	columns   []string
	rows      [][]*v1pb.RowValue
	closed    bool
}

type capturingSink struct {
	statements []*capturedStatement
	beginErr   error
	rowErr     error
	closeErr   error
}

func (s *capturingSink) BeginStatement(index int, statement string, columns []string) (RowConsumer, error) {
	if s.beginErr != nil {
		return nil, s.beginErr
	}
	cols := append([]string(nil), columns...)
	st := &capturedStatement{
		index:     index,
		statement: statement,
		columns:   cols,
	}
	s.statements = append(s.statements, st)
	return &capturingConsumer{sink: s, st: st}, nil
}

type capturingConsumer struct {
	sink *capturingSink
	st   *capturedStatement
}

func (c *capturingConsumer) ConsumeRow(values []*v1pb.RowValue) error {
	if c.sink.rowErr != nil {
		return c.sink.rowErr
	}
	// Clone RowValues to verify the stream does not corrupt already-consumed rows
	// when reusing its scratch buffer for subsequent rows.
	cloned := make([]*v1pb.RowValue, len(values))
	for i, v := range values {
		cloned[i] = proto.CloneOf(v)
	}
	c.st.rows = append(c.st.rows, cloned)
	return nil
}

func (c *capturingConsumer) Close() error {
	c.st.closed = true
	return c.sink.closeErr
}

func maskedUsersMasker() *queryMasker {
	fullAlg := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "REDACTED"}}}
	classSetting := &storepb.DataClassificationSetting{
		Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
			Id:             "cfg-1",
			Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{"1-1": {Id: "1-1", Level: new(int32(3))}},
		}},
	}
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		{Id: "r-ssn", Condition: &expr.Expr{Expression: `resource.classification_level >= 3`}, Algorithm: fullAlg},
	}}
	return newTestQueryMasker("prod", policy, classSetting, []*storepb.ColumnCatalog{
		{Name: "id"},
		{Name: "ssn", Classification: "1-1"},
		{Name: "note"},
	})
}

func runStreamWithMasker(
	t *testing.T,
	qm *queryMasker,
	docPlan *documentMaskingPlan,
	spans []*omnianalysis.ResolvedSpan,
	driver db.Driver,
	qc db.QueryContext,
	sink StatementSink,
) error {
	t.Helper()
	instance := instanceOn(storepb.Engine_POSTGRES)
	database := &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app", ProjectID: "proj-1"}
	ctx := context.Background()
	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()
	stream := &exportResultStream{
		ctx:             ctx,
		queryCtx:        queryCtx,
		cancelQuery:     cancelQuery,
		instance:        instance,
		database:        database,
		driver:          driver,
		queryContext:    qc,
		lineage:         lineage{accesses: SpanAccesses(spans), spans: spans},
		qm:              qm,
		docPlan:         docPlan,
		columnMasking:   qm != nil,
		documentMasking: docPlan != nil,
		sink:            sink,
	}
	err := driver.QueryStream(queryCtx, "SELECT id, ssn, note FROM users", qc, stream)
	stream.closeConsumer()
	return stream.resolveError(err)
}

func TestStreamExportColumnMaskingAndUTF8Sanitization(t *testing.T) {
	t.Parallel()
	qm := maskedUsersMasker()
	colID := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "id"}
	colSSN := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "ssn"}
	colNote := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "note"}
	spans := []*omnianalysis.ResolvedSpan{{
		Type:          omnianalysis.Select,
		SourceColumns: omnianalysis.ColumnSet{colID: true, colSSN: true, colNote: true},
		Results: []omnianalysis.QuerySpanResult{
			{Name: "id", SourceColumns: omnianalysis.ColumnSet{colID: true}, IsPlainField: true},
			{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true},
			{Name: "note", SourceColumns: omnianalysis.ColumnSet{colNote: true}, IsPlainField: true},
		},
	}}

	driver := &streamQueryDriver{
		streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
			require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
				StatementIndex: 0,
				Statement:      stmt,
				Columns:        []odriver.Column{{Name: "id"}, {Name: "ssn"}, {Name: "note"}},
			}))
			// Deliver two batches using a reused arena slice to verify zero aliasing bugs.
			arena := [][]odriver.Value{
				{{Kind: odriver.Int64, Int64: 1}, {Kind: odriver.String, String: "111-11-1111"}, {Kind: odriver.String, String: "ok-\xff"}},
				{{Kind: odriver.Int64, Int64: 2}, {Kind: odriver.String, String: "222-22-2222"}, {Kind: odriver.Null}},
			}
			require.NoError(t, stream.OnRows(arena))
			arena[0][0] = odriver.Value{Kind: odriver.Int64, Int64: 3}
			arena[0][1] = odriver.Value{Kind: odriver.String, String: "333-33-3333"}
			arena[0][2] = odriver.Value{Kind: odriver.String, String: "plain"}
			require.NoError(t, stream.OnRows(arena[:1]))
			return stream.OnResultEnd(odriver.ResultEnd{})
		},
	}

	sink := &capturingSink{}
	err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
	require.NoError(t, err)
	require.Len(t, sink.statements, 1)
	st := sink.statements[0]
	require.True(t, st.closed)
	require.Equal(t, []string{"id", "ssn", "note"}, st.columns)
	require.Len(t, st.rows, 3)

	require.Equal(t, int64(1), st.rows[0][0].GetInt64Value())
	require.Equal(t, "REDACTED", st.rows[0][1].GetStringValue())
	require.Equal(t, `ok-\xff`, st.rows[0][2].GetStringValue())

	require.Equal(t, int64(2), st.rows[1][0].GetInt64Value())
	require.Equal(t, "REDACTED", st.rows[1][1].GetStringValue())
	require.NotNil(t, st.rows[1][2].GetNullValue())

	require.Equal(t, int64(3), st.rows[2][0].GetInt64Value())
	require.Equal(t, "REDACTED", st.rows[2][1].GetStringValue())
	require.Equal(t, "plain", st.rows[2][2].GetStringValue())
}

func TestStreamExportErrorRedaction(t *testing.T) {
	t.Parallel()
	qm := maskedUsersMasker()
	colID := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "id"}
	colSSN := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "ssn"}

	t.Run("redacts error when span touches masked column", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{{
			Type:    omnianalysis.Select,
			Results: []omnianalysis.QuerySpanResult{{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true}},
		}}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}))
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New(`invalid input syntax: "111-11-1111"`)})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.EqualError(t, err, "failed to exec the SQL with error: "+maskedQueryErrorMessage)
		require.Empty(t, sink.statements, "failing statement must not open a sink file")
	})

	t.Run("preserves error when span touches only unmasked columns", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{{
			Type:    omnianalysis.Select,
			Results: []omnianalysis.QuerySpanResult{{Name: "id", SourceColumns: omnianalysis.ColumnSet{colID: true}, IsPlainField: true}},
		}}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}))
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New("division by zero")})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.EqualError(t, err, "failed to exec the SQL with error: division by zero")
		require.Empty(t, sink.statements)
	})
}

func TestStreamExportMaskingSafetyChecks(t *testing.T) {
	t.Parallel()
	qm := maskedUsersMasker()
	colSSN := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "ssn"}

	t.Run("rejects extra procedure result set with rows", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{{
			Type:    omnianalysis.Select,
			Results: []omnianalysis.QuerySpanResult{{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true}},
		}}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: odriver.ExtraResultStatement,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "secret"}},
				}))
				if err := stream.OnRows([][]odriver.Value{{{Kind: odriver.String, String: "leaked"}}}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		require.ErrorContains(t, err, "extra result sets")
		require.Empty(t, sink.statements)
	})

	t.Run("rejects misaligned columns when span touches masked columns", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{{
			Type:    omnianalysis.Select,
			Results: []omnianalysis.QuerySpanResult{{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true}},
		}}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}, {Name: "ssn"}},
				}))
				return stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}, {Kind: odriver.String, String: "123"}}})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		require.ErrorContains(t, err, "returned 2 columns but Bytebase resolved 1")
		require.Empty(t, sink.statements)
	})

	t.Run("rejects unresolved columns error", func(t *testing.T) {
		t.Parallel()
		spans := []*omnianalysis.ResolvedSpan{unresolvedSpan()}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt, Columns: []odriver.Column{{Name: "c"}}}))
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		require.ErrorContains(t, err, "masking cannot be applied")
		require.Empty(t, sink.statements)
	})
}

func TestStreamExportAffectedRowsZeroRowsAndTruncation(t *testing.T) {
	t.Parallel()

	t.Run("synthesizes Affected Rows when columns are empty", func(t *testing.T) {
		t.Parallel()
		affected := int64(7)
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}))
				return stream.OnResultEnd(odriver.ResultEnd{AffectedRows: &affected})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, nil, nil, driver, db.QueryContext{}, sink)
		require.NoError(t, err)
		require.Len(t, sink.statements, 1)
		require.Equal(t, []string{"Affected Rows"}, sink.statements[0].columns)
		require.Len(t, sink.statements[0].rows, 1)
		require.Equal(t, int64(7), sink.statements[0].rows[0][0].GetInt64Value())
		require.True(t, sink.statements[0].closed)
	})

	t.Run("handles zero-row result set", func(t *testing.T) {
		t.Parallel()
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}},
				}))
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, nil, nil, driver, db.QueryContext{}, sink)
		require.NoError(t, err)
		require.Len(t, sink.statements, 1)
		require.Equal(t, []string{"id"}, sink.statements[0].columns)
		require.Empty(t, sink.statements[0].rows)
		require.True(t, sink.statements[0].closed)
	})

	t.Run("reports truncation error and closes consumer", func(t *testing.T) {
		t.Parallel()
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}},
				}))
				require.NoError(t, stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}}))
				return stream.OnResultEnd(odriver.ResultEnd{Truncated: true})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, nil, nil, driver, db.QueryContext{MaximumSQLResultSize: 5 << 20}, sink)
		require.EqualError(t, err, "failed to exec the SQL with error: Output of query exceeds max allowed output size of 5MB")
		require.Len(t, sink.statements, 1)
		require.True(t, sink.statements[0].closed)
	})
}

type fakeDocumentMasking struct {
	maskFn func(stmtIdx int, columns []string, rows [][]string, mask document.MaskFunc) error
}

func (fakeDocumentMasking) Check(context.Context) error { return nil }
func (f fakeDocumentMasking) MaskResult(stmtIdx int, columns []string, rows [][]string, mask document.MaskFunc) error {
	return f.maskFn(stmtIdx, columns, rows, mask)
}

func TestStreamExportDocumentMasking(t *testing.T) {
	t.Parallel()

	t.Run("masks document rows and refuses on document.Refusal", func(t *testing.T) {
		t.Parallel()
		maskerSet := newDocumentMaskerSet()
		maskerSet.registerMasker("email", masker.NewDefaultFullMasker())
		plan := &documentMaskingPlan{
			maskers: maskerSet,
			masking: fakeDocumentMasking{
				maskFn: func(_ int, _ []string, rows [][]string, _ document.MaskFunc) error {
					for i := range rows {
						rows[i][0] = `{"email":"******"}`
					}
					return nil
				},
			},
		}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "doc"}},
				}))
				require.NoError(t, stream.OnRows([][]odriver.Value{{{Kind: odriver.String, String: `{"email":"a@example.com"}`}}}))
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, plan, nil, driver, db.QueryContext{}, sink)
		require.NoError(t, err)
		require.Len(t, sink.statements, 1)
		require.Equal(t, `{"email":"******"}`, sink.statements[0].rows[0][0].GetStringValue())
	})

	t.Run("aborts on document.Refusal", func(t *testing.T) {
		t.Parallel()
		maskerSet := newDocumentMaskerSet()
		maskerSet.registerMasker("email", masker.NewDefaultFullMasker())
		plan := &documentMaskingPlan{
			maskers: maskerSet,
			masking: fakeDocumentMasking{
				maskFn: func(int, []string, [][]string, document.MaskFunc) error {
					return &document.Refusal{Message: "cannot trace field lineage"}
				},
			},
		}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "doc"}},
				}))
				return stream.OnRows([][]odriver.Value{{{Kind: odriver.String, String: `{}`}}})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, plan, nil, driver, db.QueryContext{}, sink)
		require.EqualError(t, err, "failed to exec the SQL with error: cannot trace field lineage")
	})

	t.Run("redacts statement error when document masker masks fields", func(t *testing.T) {
		t.Parallel()
		maskerSet := newDocumentMaskerSet()
		maskerSet.registerMasker("email", masker.NewDefaultFullMasker())
		plan := &documentMaskingPlan{
			maskers: maskerSet,
			masking: fakeDocumentMasking{
				maskFn: func(int, []string, [][]string, document.MaskFunc) error { return nil },
			},
		}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}))
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New("raw mongo secret error")})
			},
		}
		sink := &capturingSink{}
		err := runStreamWithMasker(t, nil, plan, nil, driver, db.QueryContext{}, sink)
		require.EqualError(t, err, "failed to exec the SQL with error: "+maskedQueryErrorMessage)
	})
}

func TestStreamExportTimeoutAndCancellation(t *testing.T) {
	t.Parallel()
	run := execution{spans: func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) {
		return nil, nil
	}}
	instance := &store.InstanceMessage{ResourceID: "inst-1", Metadata: &storepb.Instance{Engine: storepb.Engine_COCKROACHDB}}
	database := &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app"}

	t.Run("query policy timeout returned directly", func(t *testing.T) {
		t.Parallel()
		_, err := (Env{}).streamStatements(
			context.Background(), nil, instance, database, blockingQueryDriver{},
			[]omnianalysis.QuerySpanStatement{{Text: "SELECT 1"}}, run,
			"SELECT 1", db.QueryContext{Timeout: durationpb.New(time.Millisecond)},
			nil, false, &capturingSink{},
		)
		var timedOut *queryTimeoutError
		require.ErrorAs(t, err, &timedOut)
		require.Equal(t, "timeout reached: 1ms", err.Error())
	})

	t.Run("caller cancels returned directly", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := (Env{}).streamStatements(
			ctx, nil, instance, database, blockingQueryDriver{started: cancel},
			[]omnianalysis.QuerySpanStatement{{Text: "SELECT 1"}}, run,
			"SELECT 1", db.QueryContext{Timeout: durationpb.New(time.Hour)},
			nil, false, &capturingSink{},
		)
		require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
	})

	t.Run("query policy timeout reported via OnResultEnd", func(t *testing.T) {
		t.Parallel()
		driver := &streamQueryDriver{
			streamFn: func(ctx context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				<-ctx.Done()
				if err := stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New("ERROR: canceling statement due to user request (SQLSTATE 57014)")})
			},
		}
		_, err := (Env{}).streamStatements(
			context.Background(), nil, instance, database, driver,
			[]omnianalysis.QuerySpanStatement{{Text: "SELECT pg_sleep(5)"}}, run,
			"SELECT pg_sleep(5)", db.QueryContext{Timeout: durationpb.New(time.Millisecond)},
			nil, false, &capturingSink{},
		)
		var timedOut *queryTimeoutError
		require.ErrorAs(t, err, &timedOut)
		require.Equal(t, "timeout reached: 1ms", err.Error())
	})

	t.Run("caller cancels reported via OnResultEnd", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		driver := &streamQueryDriver{
			streamFn: func(ctx context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				cancel()
				<-ctx.Done()
				if err := stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}); err != nil {
					return err
				}
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New("ERROR: canceling statement due to user request (SQLSTATE 57014)")})
			},
		}
		_, err := (Env{}).streamStatements(
			ctx, nil, instance, database, driver,
			[]omnianalysis.QuerySpanStatement{{Text: "SELECT pg_sleep(5)"}}, run,
			"SELECT pg_sleep(5)", db.QueryContext{Timeout: durationpb.New(time.Hour)},
			nil, false, &capturingSink{},
		)
		require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
		require.Equal(t, "canceled: the request was canceled before the query finished", err.Error())
	})
}

func TestStreamExportLazyMetadataSync(t *testing.T) {
	t.Parallel()
	colID := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "id"}
	colSSN := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "ssn"}

	t.Run("syncs unsynced view database on first batch and masks resolved columns", func(t *testing.T) {
		t.Parallel()
		qm := maskedUsersMasker()
		var syncedDBs []string
		resolve := func(_ context.Context, fresh bool) ([]*omnianalysis.ResolvedSpan, error) {
			if !fresh {
				return []*omnianalysis.ResolvedSpan{{
					Type:          omnianalysis.Select,
					SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Schema: "public", Table: "v_users"}: true},
					NotFoundError: &omnianalysis.ResourceNotFoundError{Database: new("reporting"), Table: new("v_users")},
				}}, nil
			}
			return []*omnianalysis.ResolvedSpan{{
				Type:          omnianalysis.Select,
				SourceColumns: omnianalysis.ColumnSet{colID: true, colSSN: true},
				Results: []omnianalysis.QuerySpanResult{
					{Name: "id", SourceColumns: omnianalysis.ColumnSet{colID: true}, IsPlainField: true},
					{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true},
				},
			}}, nil
		}

		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}, {Name: "ssn"}},
				}))
				require.NoError(t, stream.OnRows([][]odriver.Value{
					{{Kind: odriver.Int64, Int64: 1}, {Kind: odriver.String, String: "111-11-1111"}},
				}))
				return stream.OnResultEnd(odriver.ResultEnd{})
			},
		}

		sink := &capturingSink{}
		spans, err := resolve(context.Background(), false)
		require.NoError(t, err)
		stream := &exportResultStream{
			ctx:           context.Background(),
			instance:      instanceOn(storepb.Engine_POSTGRES),
			database:      &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "reporting", ProjectID: "proj-1"},
			driver:        driver,
			queryContext:  db.QueryContext{MaskingEnabled: true},
			run:           execution{spans: resolve},
			lineage:       lineage{accesses: SpanAccesses(spans), spans: spans},
			qm:            qm,
			columnMasking: true,
			sink:          sink,
			syncDBs: func(_ context.Context, names map[string]bool) error {
				for name := range names {
					syncedDBs = append(syncedDBs, name)
				}
				return nil
			},
		}

		err = driver.QueryStream(context.Background(), "SELECT id, ssn FROM reporting.v_users", db.QueryContext{MaskingEnabled: true}, stream)
		stream.closeConsumer()
		require.NoError(t, err)
		require.Equal(t, []string{"reporting"}, syncedDBs)
		require.Len(t, sink.statements, 1)
		require.Len(t, sink.statements[0].rows, 1)
		require.Equal(t, int64(1), sink.statements[0].rows[0][0].GetInt64Value())
		require.Equal(t, "REDACTED", sink.statements[0].rows[0][1].GetStringValue())
	})

	t.Run("refuses sensitive predicate discovered after lazy view sync before opening sink", func(t *testing.T) {
		t.Parallel()
		qm := maskedUsersMasker()
		var syncedDBs []string
		resolve := func(_ context.Context, fresh bool) ([]*omnianalysis.ResolvedSpan, error) {
			if !fresh {
				return []*omnianalysis.ResolvedSpan{{
					Type:          omnianalysis.Select,
					SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Schema: "public", Table: "v_filtered"}: true},
					NotFoundError: &omnianalysis.ResourceNotFoundError{Database: new("reporting"), Table: new("v_filtered")},
				}}, nil
			}
			return []*omnianalysis.ResolvedSpan{{
				Type:             omnianalysis.Select,
				SourceColumns:    omnianalysis.ColumnSet{colID: true},
				PredicateColumns: omnianalysis.ColumnSet{colSSN: true},
				Results:          []omnianalysis.QuerySpanResult{{Name: "id", SourceColumns: omnianalysis.ColumnSet{colID: true}, IsPlainField: true}},
			}}, nil
		}

		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}},
				}))
				return stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}})
			},
		}

		sink := &capturingSink{}
		spans, err := resolve(context.Background(), false)
		require.NoError(t, err)
		stream := &exportResultStream{
			ctx:           context.Background(),
			instance:      instanceOn(storepb.Engine_POSTGRES),
			database:      &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "reporting", ProjectID: "proj-1"},
			driver:        driver,
			queryContext:  db.QueryContext{MaskingEnabled: true},
			run:           execution{spans: resolve},
			lineage:       lineage{accesses: SpanAccesses(spans), spans: spans},
			qm:            qm,
			columnMasking: true,
			sink:          sink,
			syncDBs: func(_ context.Context, names map[string]bool) error {
				for name := range names {
					syncedDBs = append(syncedDBs, name)
				}
				return nil
			},
		}

		err = driver.QueryStream(context.Background(), "SELECT id FROM reporting.v_filtered", db.QueryContext{MaskingEnabled: true}, stream)
		stream.closeConsumer()
		require.ErrorContains(t, err, "Using sensitive columns in query conditions is not allowed")
		require.Equal(t, []string{"reporting"}, syncedDBs)
		require.Empty(t, sink.statements, "sink must not be opened when post-sync predicate check refuses")
	})

	t.Run("skips lazy metadata sync when statement fails", func(t *testing.T) {
		t.Parallel()
		qm := maskedUsersMasker()
		syncCalled := false
		spans := []*omnianalysis.ResolvedSpan{{
			Type:          omnianalysis.Select,
			NotFoundError: &omnianalysis.ResourceNotFoundError{Database: new("reporting"), Table: new("missing")},
		}}
		driver := &streamQueryDriver{
			streamFn: func(_ context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{StatementIndex: 0, Statement: stmt}))
				return stream.OnResultEnd(odriver.ResultEnd{Err: errors.New(`relation "missing" does not exist`)})
			},
		}
		sink := &capturingSink{}
		stream := &exportResultStream{
			ctx:           context.Background(),
			instance:      instanceOn(storepb.Engine_POSTGRES),
			database:      &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "reporting", ProjectID: "proj-1"},
			driver:        driver,
			queryContext:  db.QueryContext{MaskingEnabled: true},
			lineage:       lineage{accesses: SpanAccesses(spans), spans: spans},
			qm:            qm,
			columnMasking: true,
			sink:          sink,
			syncDBs: func(context.Context, map[string]bool) error {
				syncCalled = true
				return nil
			},
		}

		err := driver.QueryStream(context.Background(), "SELECT * FROM reporting.missing", db.QueryContext{MaskingEnabled: true}, stream)
		stream.closeConsumer()
		require.EqualError(t, err, `failed to exec the SQL with error: relation "missing" does not exist`)
		require.False(t, syncCalled)
		require.Empty(t, sink.statements)
	})
}

func TestStreamExportCancelsQueryContextOnCallbackAbort(t *testing.T) {
	t.Parallel()
	run := execution{spans: func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) {
		return nil, nil
	}}
	instance := &store.InstanceMessage{ResourceID: "inst-1", Metadata: &storepb.Instance{Engine: storepb.Engine_COCKROACHDB}}
	database := &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app"}

	cases := []struct {
		name      string
		timeout   *durationpb.Duration
		returnCtx bool
	}{
		{name: "without query timeout"},
		{name: "with query timeout", timeout: durationpb.New(time.Hour)},
		{name: "driver returns canceled queryCtx error after abort", timeout: durationpb.New(time.Hour), returnCtx: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ctxErrDuringCleanup error
			driver := &streamQueryDriver{
				streamFn: func(qCtx context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
					require.NoError(t, qCtx.Err())
					require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
						StatementIndex: 0,
						Statement:      stmt,
						Columns:        []odriver.Column{{Name: "id"}},
					}))
					rowErr := stream.OnRows([][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}})
					require.ErrorIs(t, rowErr, export.ErrExportLimitExceeded)
					// Inspect qCtx before returning so driver cleanup (e.g., rows.Close)
					// observes immediate cancellation instead of draining unread rows.
					ctxErrDuringCleanup = qCtx.Err()
					if tc.returnCtx {
						return qCtx.Err()
					}
					return rowErr
				},
			}
			sink := &capturingSink{rowErr: export.ErrExportLimitExceeded}
			_, err := (Env{}).streamStatements(
				context.Background(), nil, instance, database, driver,
				[]omnianalysis.QuerySpanStatement{{Text: "SELECT id FROM big_table"}}, run,
				"SELECT id FROM big_table", db.QueryContext{Timeout: tc.timeout},
				nil, false, sink,
			)
			require.ErrorIs(t, ctxErrDuringCleanup, context.Canceled)
			require.ErrorIs(t, err, export.ErrExportLimitExceeded)
			require.NotEqual(t, connect.CodeCanceled, connect.CodeOf(err))
			require.Len(t, sink.statements, 1)
			require.True(t, sink.statements[0].closed)
		})
	}
}

func TestStreamExportDiscardsPartialRowsOnMidStreamResultEndError(t *testing.T) {
	t.Parallel()

	const partialRows = 512
	makeRows := func() [][]odriver.Value {
		rows := make([][]odriver.Value, partialRows)
		for i := range partialRows {
			rows[i] = []odriver.Value{
				{Kind: odriver.Int64, Int64: int64(i + 1)},
				{Kind: odriver.String, String: "111-11-1111"},
			}
		}
		return rows
	}

	t.Run("redacts mid-stream DB error after partial rows and cancels queryCtx", func(t *testing.T) {
		t.Parallel()
		qm := maskedUsersMasker()
		colID := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "id"}
		colSSN := omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: "ssn"}
		spans := []*omnianalysis.ResolvedSpan{{
			Type:          omnianalysis.Select,
			SourceColumns: omnianalysis.ColumnSet{colID: true, colSSN: true},
			Results: []omnianalysis.QuerySpanResult{
				{Name: "id", SourceColumns: omnianalysis.ColumnSet{colID: true}, IsPlainField: true},
				{Name: "ssn", SourceColumns: omnianalysis.ColumnSet{colSSN: true}, IsPlainField: true},
			},
		}}

		var ctxErrDuringCleanup error
		driver := &streamQueryDriver{
			streamFn: func(qCtx context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}, {Name: "ssn"}},
				}))
				require.NoError(t, stream.OnRows(makeRows()))
				endErr := stream.OnResultEnd(odriver.ResultEnd{
					Err: errors.New(`invalid input syntax at row 600: "111-11-1111"`),
				})
				ctxErrDuringCleanup = qCtx.Err()
				return endErr
			},
		}

		sink := &capturingSink{}
		err := runStreamWithMasker(t, qm, nil, spans, driver, db.QueryContext{MaskingEnabled: true}, sink)
		require.ErrorIs(t, ctxErrDuringCleanup, context.Canceled)
		require.EqualError(t, err, "failed to exec the SQL with error: "+maskedQueryErrorMessage)
		require.NotEqual(t, connect.CodeCanceled, connect.CodeOf(err))
		require.Len(t, sink.statements, 1)
		require.Len(t, sink.statements[0].rows, partialRows)
		require.True(t, sink.statements[0].closed)
	})

	t.Run("streamStatements returns abort error rather than canceled after partial rows", func(t *testing.T) {
		t.Parallel()
		resolve := func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) {
			return nil, nil
		}
		instance := &store.InstanceMessage{ResourceID: "inst-1", Metadata: &storepb.Instance{Engine: storepb.Engine_COCKROACHDB}}
		database := &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app"}

		var ctxErrDuringCleanup error
		driver := &streamQueryDriver{
			streamFn: func(qCtx context.Context, stmt string, _ db.QueryContext, stream odriver.ResultStream) error {
				require.NoError(t, stream.OnResultStart(odriver.ResultHeader{
					StatementIndex: 0,
					Statement:      stmt,
					Columns:        []odriver.Column{{Name: "id"}, {Name: "ssn"}},
				}))
				require.NoError(t, stream.OnRows(makeRows()))
				_ = stream.OnResultEnd(odriver.ResultEnd{
					Err: errors.New("server closed the connection unexpectedly at row 600"),
				})
				ctxErrDuringCleanup = qCtx.Err()
				return qCtx.Err()
			},
		}

		sink := &capturingSink{}
		_, err := (Env{}).streamStatements(
			context.Background(), nil, instance, database, driver,
			[]omnianalysis.QuerySpanStatement{{Text: "SELECT id, ssn FROM users"}}, execution{spans: resolve},
			"SELECT id, ssn FROM users", db.QueryContext{Timeout: durationpb.New(time.Hour)},
			nil, false, sink,
		)
		require.ErrorIs(t, ctxErrDuringCleanup, context.Canceled)
		require.EqualError(t, err, "failed to exec the SQL with error: server closed the connection unexpectedly at row 600")
		require.NotEqual(t, connect.CodeCanceled, connect.CodeOf(err))
		require.Len(t, sink.statements, 1)
		require.Len(t, sink.statements[0].rows, partialRows)
		require.True(t, sink.statements[0].closed)
	})
}

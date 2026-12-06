package v1

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
)

func instanceOn(engine storepb.Engine) *store.InstanceMessage {
	return &store.InstanceMessage{
		ResourceID: "inst",
		Metadata:   &storepb.Instance{Engine: engine},
	}
}

func unresolvedSpan() *omnianalysis.ResolvedSpan {
	return &omnianalysis.ResolvedSpan{
		Type: omnianalysis.Select,
		UnresolvedColumnsError: &omnianalysis.UnresolvedColumnsError{
			Relations: []omnianalysis.ColumnResource{
				{Database: "db", Schema: "public", Table: "t"},
			},
		},
	}
}

func TestMaskingBlockedByUnresolvedColumns(t *testing.T) {
	testCases := []struct {
		name     string
		span     *omnianalysis.ResolvedSpan
		instance *store.InstanceMessage
		want     bool
	}{
		{
			name:     "unresolved columns on a masking engine blocks",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     true,
		},
		{
			// CockroachDB shares the PostgreSQL extractor but does not support masking.
			name:     "engine that never masks does not block",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_COCKROACHDB),
			want:     false,
		},
		{
			name:     "resolved span does not block",
			span:     &omnianalysis.ResolvedSpan{Type: omnianalysis.Select},
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil span does not block",
			span:     nil,
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil instance does not block",
			span:     unresolvedSpan(),
			instance: nil,
			want:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, maskingBlockedByUnresolvedColumns(tc.span, tc.instance))
		})
	}
}

// These engines must enforce the signal once their extractors produce it.
func TestMaskingEnginesAgreeWithSignalProducers(t *testing.T) {
	for _, engine := range []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_ORACLE,
		storepb.Engine_MSSQL,
		storepb.Engine_REDSHIFT,
	} {
		require.True(t, maskingBlockedByUnresolvedColumns(unresolvedSpan(), instanceOn(engine)),
			"%s masks, so it must act on the signal once its extractor sets one", engine)
	}
}

func TestColumnsMisalignedWithSpan(t *testing.T) {
	spanOf := func(n int) *omnianalysis.ResolvedSpan {
		return &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: make([]omnianalysis.QuerySpanResult, n)}
	}
	resultOf := func(columns, rows int) *v1pb.QueryResult {
		r := &v1pb.QueryResult{ColumnNames: make([]string, columns)}
		for range rows {
			r.Rows = append(r.Rows, &v1pb.QueryRow{Values: make([]*v1pb.RowValue, columns)})
		}
		return r
	}
	testCases := []struct {
		name   string
		span   *omnianalysis.ResolvedSpan
		result *v1pb.QueryResult
		want   bool
	}{
		{name: "same column count", span: spanOf(3), result: resultOf(3, 2), want: false},
		{name: "more columns than the span resolved", span: spanOf(4), result: resultOf(5, 2), want: true},
		{name: "fewer columns than the span resolved", span: spanOf(3), result: resultOf(2, 2), want: true},
		{name: "no rows", span: spanOf(3), result: resultOf(0, 0), want: false},
		{name: "DML affected rows", span: &omnianalysis.ResolvedSpan{Type: omnianalysis.DML}, result: resultOf(1, 1), want: false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, columnsMisalignedWithSpan(tc.span, tc.result))
		})
	}
}

func TestReturnsPlan(t *testing.T) {
	testCases := []struct {
		engine    storepb.Engine
		statement string
		want      bool
	}{
		{storepb.Engine_MYSQL, "SELECT ssn FROM t", false},
		{storepb.Engine_MYSQL, "EXPLAIN SELECT ssn FROM t", true},
		{storepb.Engine_MYSQL, "# plan it\nEXPLAIN SELECT ssn FROM t", true},
		// MySQL runs the body of an executable comment, and its string holds the
		// comment's first "*/".
		{storepb.Engine_MYSQL, "/*! SELECT ssn, '*/ EXPLAIN' FROM t */", false},
		{storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
		{storepb.Engine_POSTGRES, "/* /* */ EXPLAIN */ SELECT ssn FROM t", false},
		{storepb.Engine_TRINO, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
	}
	for _, tc := range testCases {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			gCtx := omnianalysis.QuerySpanRequest{Catalog: omnianalysis.Catalog{
				GetDatabase: func(_ context.Context, database string) (*omnianalysis.Database, error) {
					table := &metadatapb.TableMetadata{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ssn", Type: "text"}}}
					schema := &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{table}}
					if tc.engine == storepb.Engine_MYSQL {
						schema.Name = ""
					}
					meta := &metadatapb.DatabaseSchemaMetadata{Name: database, Schemas: []*metadatapb.SchemaMetadata{schema}}
					return &omnianalysis.Database{Name: database, Metadata: meta, ObjectCaseSensitive: true}, nil
				},
				ListDatabaseNames: func(context.Context) ([]string, error) { return []string{"db"}, nil },
			}}
			statements, err := parserbase.SplitMultiSQL(tc.engine, tc.statement)
			require.NoError(t, err)
			gCtx.DefaultDatabase, gCtx.DefaultSchema = "db", "public"
			spans, err := parserbase.GetQuerySpan(context.Background(), tc.engine, gCtx, statements)
			require.NoError(t, err)
			require.Len(t, spans, 1)
			require.Equal(t, tc.want, returnsPlan(spans[0]))
		})
	}
}

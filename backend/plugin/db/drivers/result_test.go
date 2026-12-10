package drivers

import (
	"context"
	"testing"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func stringValue(s string) *v1pb.RowValue {
	return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s}}
}

func TestInstanceMetadata(t *testing.T) {
	got := instanceMetadata(&odriver.Instance{Version: "8.0.46", LowerCaseTableNames: 1, ForeignKeyChecks: new(false)})
	require.Equal(t, "8.0.46", got.Version)
	require.Equal(t, int32(1), got.Metadata.GetMysqlLowerCaseTableNames())
	require.NotNil(t, got.Metadata.MysqlForeignKeyChecks)
	require.False(t, got.Metadata.GetMysqlForeignKeyChecks())
	require.Nil(t, instanceMetadata(&odriver.Instance{}).Metadata.MysqlForeignKeyChecks)
}

func TestQueryOptions(t *testing.T) {
	session := &fakeSession{}
	_, err := fakeOmni(specs[storepb.Engine_MYSQL], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "SELECT 1", db.QueryContext{
		Schema:               "app",
		Limit:                25,
		Explain:              true,
		MaximumSQLResultSize: 4096,
		MaskingEnabled:       true,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"SELECT 1"}, session.statements)
	require.Equal(t, odriver.QueryOptions{
		Schema:         "app",
		Limit:          25,
		Explain:        true,
		ExplainFormat:  omnianalysis.ExplainFormatJSON,
		MaxResultBytes: 4096,
		MaskingEnabled: true,
	}, session.opts)
	require.Equal(t, odriver.QueryOptions{}, queryOptions(db.QueryContext{}))
}

func TestQueryResult(t *testing.T) {
	affected := int64(3)
	affectedRows := func(n int64) []*v1pb.QueryRow {
		return []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: n}}}}}
	}
	for _, tc := range []struct {
		name   string
		spec   spec
		result *odriver.Result
		want   *v1pb.QueryResult
	}{
		{
			name: "rows, messages and a plan",
			result: &odriver.Result{
				Columns:  []odriver.Column{{Name: "n", TypeName: "INT"}},
				Rows:     [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}, {{Kind: odriver.Null}}},
				Messages: []odriver.Message{{Level: "INFO", Content: "done"}},
				Plan:     &odriver.Plan{Format: "json", Executed: true, Content: "{}"},
			},
			want: &v1pb.QueryResult{
				ColumnNames:     []string{"n"},
				ColumnTypeNames: []string{"INT"},
				Rows: []*v1pb.QueryRow{
					{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}}}},
					{Values: []*v1pb.RowValue{nullRowValue}},
				},
				RowsCount: 2,
				Messages:  []*v1pb.QueryResult_Message{{Level: v1pb.QueryResult_Message_INFO, Content: "done"}},
				QueryPlan: &v1pb.QueryResult_QueryPlan{Format: v1pb.QueryOption_JSON, Executed: true, Content: "{}"},
			},
		},
		{
			name:   "a plan format the enum does not name",
			result: &odriver.Result{Plan: &odriver.Plan{Format: "tree"}},
			want:   &v1pb.QueryResult{QueryPlan: &v1pb.QueryResult_QueryPlan{}},
		},
		{
			name:   "a failure has no plan",
			result: &odriver.Result{Plan: &odriver.Plan{Format: "text"}, Err: errors.New("failed")},
			want:   &v1pb.QueryResult{Error: "failed"},
		},
		{
			name:   "columns without types",
			result: &odriver.Result{Columns: []odriver.Column{{Name: "took"}}},
			want:   &v1pb.QueryResult{ColumnNames: []string{"took"}},
		},
		{
			name:   "a count",
			result: &odriver.Result{AffectedRows: &affected},
			want:   &v1pb.QueryResult{ColumnNames: []string{"Affected Rows"}, ColumnTypeNames: []string{"INT"}, Rows: affectedRows(3), RowsCount: 1},
		},
		{name: "no count", result: &odriver.Result{}, want: &v1pb.QueryResult{}},
		{
			name:   "no count shown as zero",
			spec:   specs[storepb.Engine_POSTGRES],
			result: &odriver.Result{},
			want:   &v1pb.QueryResult{ColumnNames: []string{"Affected Rows"}, ColumnTypeNames: []string{"INT"}, Rows: affectedRows(0), RowsCount: 1},
		},
		{name: "a failure has no count", spec: specs[storepb.Engine_POSTGRES], result: &odriver.Result{Err: errors.New("failed")}, want: &v1pb.QueryResult{Error: "failed"}},
		{
			name:   "a server error keeps its fields",
			result: &odriver.Result{Err: errors.Wrap(&pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: "missing", Position: 15}, "query")},
			want: &v1pb.QueryResult{
				Error:         "query: ERROR: missing (SQLSTATE 42P01)",
				DetailedError: &v1pb.QueryResult_PostgresError_{PostgresError: &v1pb.QueryResult_PostgresError{Severity: "ERROR", Code: "42P01", Message: "missing", Position: 15}},
			},
		},
		{
			name:   "truncation wins over the error",
			spec:   specs[storepb.Engine_POSTGRES],
			result: &odriver.Result{Truncated: true, Err: errors.New("failed")},
			want:   &v1pb.QueryResult{Error: "Output of query exceeds max allowed output size of 5MB"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.result.Statement, tc.result.Latency = "SELECT 1", time.Second
			tc.want.Statement, tc.want.Latency = "SELECT 1", durationpb.New(time.Second)
			got := tc.spec.queryResult(tc.result, 5<<20)
			require.True(t, proto.Equal(tc.want, got), "got %v, want %v", got, tc.want)
		})
	}

	for engine, s := range specs {
		switch engine {
		case storepb.Engine_POSTGRES, storepb.Engine_COCKROACHDB, storepb.Engine_SNOWFLAKE, storepb.Engine_TRINO:
			require.True(t, s.fillZeroAffectedRows, engine)
		default:
			require.False(t, s.fillZeroAffectedRows, engine)
		}
	}
}

func TestRowValue(t *testing.T) {
	at := time.Date(2026, 11, 18, 7, 30, 0, 0, time.FixedZone("PDT", -7*60*60))
	for _, tc := range []struct {
		value odriver.Value
		want  *v1pb.RowValue
	}{
		{odriver.Value{Kind: odriver.Null}, nullRowValue},
		{odriver.Value{Kind: odriver.Bool, Bool: true}, &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}}},
		{odriver.Value{Kind: odriver.Bytes, Bytes: []byte{}}, &v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{}}}},
		{odriver.Value{Kind: odriver.Float32, Float64: 1.5}, &v1pb.RowValue{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.5}}},
		{odriver.Value{Kind: odriver.Float64, Float64: 3.25}, &v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 3.25}}},
		{odriver.Value{Kind: odriver.Int32, Int64: 7}, &v1pb.RowValue{Kind: &v1pb.RowValue_Int32Value{Int32Value: 7}}},
		{odriver.Value{Kind: odriver.Int64, Int64: 1 << 40}, &v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1 << 40}}},
		{odriver.Value{Kind: odriver.Uint32, Uint64: 7}, &v1pb.RowValue{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: 7}}},
		{odriver.Value{Kind: odriver.Uint64, Uint64: 1 << 40}, &v1pb.RowValue{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: 1 << 40}}},
		{odriver.Value{Kind: odriver.String, String: "text"}, stringValue("text")},
		{odriver.Value{Kind: odriver.Structured, Structured: []any{"a"}}, &v1pb.RowValue{Kind: &v1pb.RowValue_ValueValue{ValueValue: structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{structpb.NewStringValue("a")}})}}},
		{odriver.Value{Kind: odriver.Timestamp, Time: at.UTC(), Precision: 3}, &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{GoogleTimestamp: timestamppb.New(at), Accuracy: 3}}}},
		{odriver.Value{Kind: odriver.TimestampTZ, Time: at, Precision: 7}, &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{GoogleTimestamp: timestamppb.New(at), Zone: "PDT", Offset: -7 * 60 * 60, Accuracy: 7}}}},
	} {
		for _, s := range []spec{{}, specs[storepb.Engine_POSTGRES], specs[storepb.Engine_SNOWFLAKE]} {
			require.Equal(t, tc.want, s.rowValue(tc.value), tc.value.Kind)
		}
	}

	// A timestamp outside google.protobuf.Timestamp's years is text.
	bc := odriver.Value{Kind: odriver.Timestamp, Time: time.Date(0, 1, 1, 0, 0, 0, 7000000, time.UTC)}
	far := odriver.Value{Kind: odriver.TimestampTZ, Time: time.Date(10000, 1, 2, 3, 4, 5, 0, time.UTC)}
	for _, s := range []spec{specs[storepb.Engine_POSTGRES], specs[storepb.Engine_COCKROACHDB], specs[storepb.Engine_REDSHIFT]} {
		require.Equal(t, stringValue("0001-01-01 00:00:00.007 BC"), s.rowValue(bc))
		require.Equal(t, stringValue("10000-01-02 03:04:05+00"), s.rowValue(far))
	}
	require.Equal(t, stringValue("0000-01-01 00:00:00.007"), specs[storepb.Engine_SNOWFLAKE].rowValue(bc))
	require.Equal(t, stringValue("10000-01-02T03:04:05Z"), specs[storepb.Engine_SNOWFLAKE].rowValue(far))
	require.NotNil(t, spec{}.rowValue(bc).GetTimestampValue())
}

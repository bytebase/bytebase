package drivers

import (
	"context"
	"errors"
	"testing"
	"time"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

func TestCassandraConvertValue(t *testing.T) {
	timestamp := time.Date(2026, 11, 18, 7, 30, 0, 0, time.UTC)
	zone := time.FixedZone("PDT", -7*60*60)
	for _, tc := range []struct {
		name  string
		value omnidriver.Value
		want  *v1pb.RowValue
	}{
		{
			name:  "null",
			value: omnidriver.Value{Kind: omnidriver.Null},
			want:  util.NullRowValue,
		},
		{
			name:  "bool",
			value: omnidriver.Value{Kind: omnidriver.Bool, Bool: true},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
		},
		{
			name:  "blob",
			value: omnidriver.Value{Kind: omnidriver.Bytes, Bytes: []byte("bytes")},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte("bytes")}},
		},
		{
			// A CQL float is 32-bit, and Bytebase showed it as a FloatValue.
			name:  "float",
			value: omnidriver.Value{Kind: omnidriver.Float32, Float64: 1.5},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.5}},
		},
		{
			name:  "double",
			value: omnidriver.Value{Kind: omnidriver.Float64, Float64: 3.25},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 3.25}},
		},
		{
			// smallint and tinyint widened to Int32Value, int and bigint to Int64Value.
			name:  "small int",
			value: omnidriver.Value{Kind: omnidriver.Int32, Int64: 7},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_Int32Value{Int32Value: 7}},
		},
		{
			name:  "big int",
			value: omnidriver.Value{Kind: omnidriver.Int64, Int64: 1 << 40},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1 << 40}},
		},
		{
			name:  "unsigned int",
			value: omnidriver.Value{Kind: omnidriver.Uint32, Uint64: 7},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: 7}},
		},
		{
			name:  "unsigned big int",
			value: omnidriver.Value{Kind: omnidriver.Uint64, Uint64: 1 << 40},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: 1 << 40}},
		},
		{
			// text, ascii, varchar, uuid, inet, decimal, varint, time and duration.
			name:  "string",
			value: omnidriver.Value{Kind: omnidriver.String, String: "text"},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: "text"}},
		},
		{
			name:  "structured",
			value: omnidriver.Value{Kind: omnidriver.Structured, Structured: []any{1.0, "a"}},
			want:  &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: `[1,"a"]`}},
		},
		{
			name:  "timestamp",
			value: omnidriver.Value{Kind: omnidriver.Timestamp, Time: timestamp, Precision: 3},
			want: &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{
				GoogleTimestamp: timestamppb.New(timestamp),
				Accuracy:        3,
			}}},
		},
		{
			name:  "timestamp with zone",
			value: omnidriver.Value{Kind: omnidriver.TimestampTZ, Time: timestamp.In(zone), Precision: 3},
			want: &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
				GoogleTimestamp: timestamppb.New(timestamp.In(zone)),
				Zone:            "PDT",
				Offset:          -7 * 60 * 60,
				Accuracy:        3,
			}}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, cassandraQueryResultOptions.ConvertValue(tc.value))
		})
	}
}

func TestCassandraAddress(t *testing.T) {
	require.Equal(t, "node1.example.com:9042", cassandraAddress("node1.example.com", "9042"))
	require.Equal(t, "node1.example.com", cassandraAddress("node1.example.com", ""))
	require.Equal(t, "[2001:db8::1]:9042", cassandraAddress("2001:db8::1", "9042"))
	require.Equal(t, "[2001:db8::1]:9042", cassandraAddress("[2001:db8::1]", "9042"))
}

func TestCassandraOpenWithUnreachableSSHHost(t *testing.T) {
	_, err := newDriver(cassandraSpec).Open(context.Background(), storepb.Engine_CASSANDRA, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:    "127.0.0.1",
			Port:    "9042",
			SshHost: "127.0.0.1",
			SshPort: "1",
		},
	})
	require.ErrorContains(t, err, "127.0.0.1:1")
}

// TestCassandraQueryConn pins the editor's script handling: split into
// statements, each answered alone, and the first statement the editor refuses,
// the server fails or the cap truncates ends the script.
func TestCassandraQueryConn(t *testing.T) {
	ctx := context.Background()
	query := func(script string) (*fakeSession, []*v1pb.QueryResult) {
		sess := &fakeSession{queryFn: func(_ context.Context, statement string) ([]*omnidriver.Result, error) {
			return []*omnidriver.Result{{
				Statement: statement,
				Err:       map[bool]error{true: errors.New("failed: refused")}[statement == "SELECT bad FROM t"],
				Truncated: statement == "SELECT big FROM t",
			}}, nil
		}}
		got, err := fakeOmni(cassandraSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(ctx, script, db.QueryContext{Limit: 5, MaximumSQLResultSize: 1024})
		require.NoError(t, err)
		require.True(t, sess.closed)
		return sess, got
	}

	sess, got := query("SELECT id FROM t; SELECT bad FROM t; SELECT never FROM t;")
	require.Equal(t, []string{"SELECT id FROM t", "SELECT bad FROM t"}, sess.statements)
	require.Equal(t, omnidriver.QueryOptions{Limit: 5, MaxResultBytes: 1024}, sess.opts)
	require.Len(t, got, 2)
	require.Equal(t, "failed: refused", got[1].Error)

	sess, got = query("SELECT big FROM t; SELECT never FROM t;")
	require.Equal(t, []string{"SELECT big FROM t"}, sess.statements)
	require.Equal(t, util.FormatMaximumSQLResultSizeMessage(1024), got[0].Error)

	sess, got = query("SELECT a FROM t; SELECT FROM WHERE; SELECT b FROM t;")
	require.Equal(t, []string{"SELECT a FROM t"}, sess.statements)
	require.Len(t, got, 2)
	require.Contains(t, got[1].Error, "support Cassandra SELECT statement only")
}

package export

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"testing"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestGetSQLStatementPrefix(t *testing.T) {
	tests := []struct {
		engine       storepb.Engine
		resourceList []omnianalysis.ColumnResource
		columnNames  []string
		want         string
	}{
		{
			engine:       storepb.Engine_MYSQL,
			resourceList: nil,
			columnNames:  []string{"a"},
			want:         "INSERT INTO `<table_name>` (`a`) VALUES (",
		},
		{
			engine:       storepb.Engine_MYSQL,
			resourceList: []omnianalysis.ColumnResource{{Database: "db1", Schema: "", Table: "table1"}},
			columnNames:  []string{"a", "b"},
			want:         "INSERT INTO `table1` (`a`,`b`) VALUES (",
		},
		{
			engine:       storepb.Engine_POSTGRES,
			resourceList: []omnianalysis.ColumnResource{{Database: "db1", Schema: "schema1", Table: "table1"}},
			columnNames:  []string{"a"},
			want:         "INSERT INTO \"schema1\".\"table1\" (\"a\") VALUES (",
		},
		{
			engine:       storepb.Engine_POSTGRES,
			resourceList: []omnianalysis.ColumnResource{{Database: "db1", Schema: "s\"x", Table: "t\"y"}},
			columnNames:  []string{"c\"z"},
			want:         "INSERT INTO \"s\"\"x\".\"t\"\"y\" (\"c\"\"z\") VALUES (",
		},
		{
			engine:       storepb.Engine_CLICKHOUSE,
			resourceList: []omnianalysis.ColumnResource{{Database: "db1"}},
			columnNames:  []string{"a"},
			want:         "INSERT INTO `<table_name>` (`a`) VALUES (",
		},
		{
			engine:       storepb.Engine_MYSQL,
			resourceList: []omnianalysis.ColumnResource{{Database: "db2", Table: "t"}},
			columnNames:  []string{"a"},
			want:         "INSERT INTO `db2`.`t` (`a`) VALUES (",
		},
	}
	a := assert.New(t)

	for _, test := range tests {
		got, err := SQLStatementPrefix(test.engine, "db1", test.resourceList, test.columnNames)
		a.NoError(err)
		a.Equal(test.want, got)
	}
}

func TestExportSQL(t *testing.T) {
	result := &v1pb.QueryResult{
		Rows: []*v1pb.QueryRow{
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "a'b\\c"}},
				{Kind: &v1pb.RowValue_NullValue{}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_Int32Value{Int32Value: 1}},
				{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0b101}}},
				nil,
			}},
		},
	}
	for engine, want := range map[storepb.Engine]string{
		storepb.Engine_MYSQL:    "INSERT (true,'a''b\\\\c',NULL);\nINSERT (1,X'05',);",
		storepb.Engine_POSTGRES: "INSERT (true,E'a''b\\\\c',NULL);\nINSERT (1,decode('05', 'hex'),);",
	} {
		var got bytes.Buffer
		require.NoError(t, SQLToWriter(&got, engine, "INSERT (", result))
		require.Equal(t, want, got.String())
	}
}

func TestExportSQLStringTheEngineCannotHold(t *testing.T) {
	result := &v1pb.QueryResult{Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_StringValue{StringValue: "a\x00b"}}}}}}
	assert.Error(t, SQLToWriter(io.Discard, storepb.Engine_POSTGRES, "INSERT INTO \"t\" (\"a\") VALUES (", result))
}

func TestExportJSON(t *testing.T) {
	tests := []struct {
		result *v1pb.QueryResult
		want   string
	}{
		{
			result: &v1pb.QueryResult{
				ColumnNames: []string{"a"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{
								Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0b101}},
							},
						},
					},
				},
			},
			want: `[
  {
    "a": "BQ=="
  }
]`,
		},
		{
			result: &v1pb.QueryResult{
				ColumnNames: []string{"id", "name", "email", "age"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{
								Kind: &v1pb.RowValue_Int32Value{Int32Value: 1},
							},
							{
								Kind: &v1pb.RowValue_StringValue{StringValue: "Alice"},
							},
							{
								Kind: &v1pb.RowValue_StringValue{StringValue: "a@bytebase.com"},
							},
							{
								Kind: &v1pb.RowValue_Int32Value{Int32Value: 20},
							},
						},
					},
				},
			},
			want: `[
  {
    "age": 20,
    "email": "a@bytebase.com",
    "id": 1,
    "name": "Alice"
  }
]`,
		},
	}

	a := assert.New(t)
	for _, test := range tests {
		got, err := JSON(test.result)
		a.NoError(err)
		a.Equal(test.want, string(got))
	}
}

func TestExportCSV(t *testing.T) {
	tests := []struct {
		result *v1pb.QueryResult
		want   string
	}{
		{
			// Byte values render as quoted hex. This was only ever asserted through a
			// MySQL BIT column in backend/tests; it belongs here, where the rendering
			// lives, and covers every engine that returns bytes.
			result: &v1pb.QueryResult{
				ColumnNames: []string{"gender", "height"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0x00}}},
							{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0x7f}}},
						},
					},
				},
			},
			want: "gender,height\n\"0x00\",\"0x7f\"",
		},
		{
			result: &v1pb.QueryResult{
				ColumnNames: []string{"a"},
				Rows: []*v1pb.QueryRow{
					{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}}}},
				},
			},
			want: "a\n1",
		},
	}
	a := assert.New(t)

	for _, test := range tests {
		got, err := CSV(test.result)
		a.NoError(err)
		a.Equal(test.want, string(got))
	}
}

func TestCSVHeaderQuoting(t *testing.T) {
	columns := []string{"id", "CONCAT(first_name, ' ', last_name)", `say "hi"`, "a,b", "two\nlines"}
	values := make([]*v1pb.RowValue, len(columns))
	for i := range values {
		values[i] = &v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: int64(i)}}
	}
	got, err := CSV(&v1pb.QueryResult{
		ColumnNames: columns,
		Rows:        []*v1pb.QueryRow{{Values: values}},
	})
	require.NoError(t, err)
	require.Equal(t,
		"id,\"CONCAT(first_name, ' ', last_name)\",\"say \"\"hi\"\"\",\"a,b\",\"two\nlines\"\n0,1,2,3,4",
		string(got))

	records, err := csv.NewReader(bytes.NewReader(got)).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, columns, records[0])
}

func referenceJSONExport(t *testing.T, result *v1pb.QueryResult) string {
	t.Helper()
	records := make([]map[string]any, 0, len(result.Rows))
	for _, row := range result.Rows {
		rec := make(map[string]any, len(result.ColumnNames))
		for i, value := range row.Values {
			var v any
			switch kind := value.GetKind().(type) {
			case *v1pb.RowValue_Int32Value:
				v = kind.Int32Value
			case *v1pb.RowValue_Int64Value:
				v = kind.Int64Value
			case *v1pb.RowValue_Uint32Value:
				v = kind.Uint32Value
			case *v1pb.RowValue_Uint64Value:
				v = kind.Uint64Value
			case *v1pb.RowValue_FloatValue:
				v = kind.FloatValue
			case *v1pb.RowValue_DoubleValue:
				v = kind.DoubleValue
			case *v1pb.RowValue_BoolValue:
				v = kind.BoolValue
			case *v1pb.RowValue_BytesValue:
				v = base64.StdEncoding.EncodeToString(kind.BytesValue)
			default:
				if text, _, ok := valueText(value); ok {
					v = text
				}
			}
			rec[result.ColumnNames[i]] = v
		}
		records = append(records, rec)
	}
	b, err := json.MarshalIndent(records, "", "  ")
	require.NoError(t, err)
	return string(b)
}

func TestStructuredValuesAreEscaped(t *testing.T) {
	value, err := structpb.NewValue(map[string]any{"tags": []any{`say "hi", it's <ok>`, 1.0, nil}, "id": 7.0})
	require.NoError(t, err)
	masked := structpb.NewStringValue("******")
	result := &v1pb.QueryResult{
		ColumnNames: []string{"doc", "masked", "n"},
		Rows: []*v1pb.QueryRow{{Values: []*v1pb.RowValue{
			{Kind: &v1pb.RowValue_ValueValue{ValueValue: value}},
			{Kind: &v1pb.RowValue_ValueValue{ValueValue: masked}},
			{Kind: &v1pb.RowValue_Int32Value{Int32Value: 1}},
		}}},
	}
	want := `{"id":7,"tags":["say \"hi\", it's <ok>",1,null]}`

	csvContent, err := CSV(result)
	require.NoError(t, err)
	records, err := csv.NewReader(bytes.NewReader(csvContent)).ReadAll()
	require.NoError(t, err)
	require.Equal(t, [][]string{{"doc", "masked", "n"}, {want, "******", "1"}}, records)

	jsonContent, err := JSON(result)
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(jsonContent, &rows))
	require.Equal(t, []map[string]any{{"doc": want, "masked": "******", "n": 1.0}}, rows)

	var sql bytes.Buffer
	require.NoError(t, SQLToWriter(&sql, storepb.Engine_POSTGRES, "INSERT INTO t VALUES (", result))
	require.Equal(t, `INSERT INTO t VALUES (E'{"id":7,"tags":["say \\"hi\\", it''s <ok>",1,null]}','******',1);`, sql.String())
}

func TestCSVEncoderParity(t *testing.T) {
	ts := time.Date(2025, 3, 14, 15, 9, 26, 500000000, time.UTC)
	val, err := structpb.NewValue(map[string]any{
		"b": []any{"x", 2.0, true},
		"a": "hi",
	})
	require.NoError(t, err)

	tests := []struct {
		name   string
		result *v1pb.QueryResult
		want   string
	}{
		{
			name:   "zero rows with header",
			result: &v1pb.QueryResult{ColumnNames: []string{"a", "b"}},
			want:   "a,b\n",
		},
		{
			name:   "zero columns zero rows",
			result: &v1pb.QueryResult{},
			want:   "\n",
		},
		{
			name: "multi-row all value kinds and quotes",
			result: &v1pb.QueryResult{
				ColumnNames: []string{"s", "i32", "i64", "u32", "u64", "f32", "f64", "b", "ts", "tstz", "bin", "val", "null", "nil"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_StringValue{StringValue: "a\"b,c\nd"}},
							{Kind: &v1pb.RowValue_Int32Value{Int32Value: -7}},
							{Kind: &v1pb.RowValue_Int64Value{Int64Value: 9007199254740993}},
							{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: 7}},
							{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: math.MaxUint64}},
							{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.25}},
							{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 2.5}},
							{Kind: &v1pb.RowValue_BoolValue{BoolValue: false}},
							{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{GoogleTimestamp: timestamppb.New(ts)}}},
							{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
								GoogleTimestamp: timestamppb.New(ts),
								Zone:            "UTC-5",
								Offset:          -5 * 3600,
							}}},
							{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0xde, 0xad, 0xbe, 0xef}}},
							{Kind: &v1pb.RowValue_ValueValue{ValueValue: val}},
							{Kind: &v1pb.RowValue_NullValue{}},
							nil,
						},
					},
					{
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_StringValue{StringValue: ""}},
							{Kind: &v1pb.RowValue_Int32Value{Int32Value: 0}},
						},
					},
				},
			},
			want: "s,i32,i64,u32,u64,f32,f64,b,ts,tstz,bin,val,null,nil\n" +
				"\"a\"\"b,c\nd\",-7,9007199254740993,7,18446744073709551615,1.25,2.5,false,\"2025-03-14 15:09:26.500000\",\"2025-03-14T10:09:26.5-05:00\",\"0xdeadbeef\",\"{\"\"a\"\":\"\"hi\"\",\"\"b\"\":[\"\"x\"\",2,true]}\",,\n" +
				"\"\",0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CSV(tc.result)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

func TestJSONEncoderParity(t *testing.T) {
	ts := time.Date(2025, 3, 14, 15, 9, 26, 123456000, time.UTC)
	val, err := structpb.NewValue(map[string]any{"k": "v"})
	require.NoError(t, err)

	tests := []struct {
		name   string
		result *v1pb.QueryResult
	}{
		{
			name:   "zero rows",
			result: &v1pb.QueryResult{ColumnNames: []string{"a", "b"}},
		},
		{
			name: "zero columns with rows",
			result: &v1pb.QueryResult{
				Rows: []*v1pb.QueryRow{{}, {}},
			},
		},
		{
			name: "duplicate columns last wins and sorted keys",
			result: &v1pb.QueryResult{
				ColumnNames: []string{"z", "dup", "a", "dup"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_Int32Value{Int32Value: 1}},
							{Kind: &v1pb.RowValue_StringValue{StringValue: "first"}},
							{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
							{Kind: &v1pb.RowValue_StringValue{StringValue: "second"}},
						},
					},
					{
						// Short row drops trailing duplicate so earlier duplicate wins.
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_Int32Value{Int32Value: 2}},
							{Kind: &v1pb.RowValue_StringValue{StringValue: "kept"}},
						},
					},
				},
			},
		},
		{
			name: "all value kinds and special chars",
			result: &v1pb.QueryResult{
				ColumnNames: []string{"<key>", "str", "i32", "i64", "u32", "u64", "f32", "f64", "b", "ts", "tstz", "bin", "val", "null", "nil"},
				Rows: []*v1pb.QueryRow{
					{
						Values: []*v1pb.RowValue{
							{Kind: &v1pb.RowValue_StringValue{StringValue: "<tag>&\"quote\"\\slash\n\t\x00\u2028\u2029"}},
							{Kind: &v1pb.RowValue_StringValue{StringValue: "plain ascii"}},
							{Kind: &v1pb.RowValue_Int32Value{Int32Value: -42}},
							{Kind: &v1pb.RowValue_Int64Value{Int64Value: 9007199254740993}},
							{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: 42}},
							{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: math.MaxUint64}},
							{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.5e-7}},
							{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 1.2345e25}},
							{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
							{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{GoogleTimestamp: timestamppb.New(ts)}}},
							{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
								GoogleTimestamp: timestamppb.New(ts),
								Zone:            "UTC+2",
								Offset:          2 * 3600,
							}}},
							{Kind: &v1pb.RowValue_BytesValue{BytesValue: bytes.Repeat([]byte{0xab, 0xcd, 0xef, 0x01}, 200)}},
							{Kind: &v1pb.RowValue_ValueValue{ValueValue: val}},
							{Kind: &v1pb.RowValue_NullValue{}},
							nil,
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := JSON(tc.result)
			require.NoError(t, err)
			require.Equal(t, referenceJSONExport(t, tc.result), string(got))
		})
	}

	t.Run("close without WriteHeader writes empty array", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewJSONEncoder(&buf)
		require.NoError(t, enc.Close())
		require.NoError(t, enc.Close())
		require.Equal(t, "[]", buf.String())
	})

	t.Run("idempotent Close on 0-row and multi-row", func(t *testing.T) {
		var zeroBuf bytes.Buffer
		zeroEnc := NewJSONEncoder(&zeroBuf)
		require.NoError(t, zeroEnc.WriteHeader([]string{"a"}))
		require.NoError(t, zeroEnc.Close())
		require.NoError(t, zeroEnc.Close())
		require.Equal(t, "[]", zeroBuf.String())

		var multiBuf bytes.Buffer
		multiEnc := NewJSONEncoder(&multiBuf)
		require.NoError(t, multiEnc.WriteHeader([]string{"a"}))
		require.NoError(t, multiEnc.WriteRow([]*v1pb.RowValue{{Kind: &v1pb.RowValue_Int32Value{Int32Value: 1}}}))
		require.NoError(t, multiEnc.WriteRow([]*v1pb.RowValue{{Kind: &v1pb.RowValue_Int32Value{Int32Value: 2}}}))
		require.NoError(t, multiEnc.Close())
		require.NoError(t, multiEnc.Close())
		require.Equal(t, "[\n  {\n    \"a\": 1\n  },\n  {\n    \"a\": 2\n  }\n]", multiBuf.String())
	})

	t.Run("NaN returns error", func(t *testing.T) {
		_, err := JSON(&v1pb.QueryResult{
			ColumnNames: []string{"x"},
			Rows: []*v1pb.QueryRow{
				{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: math.NaN()}}}},
			},
		})
		require.Error(t, err)
	})
}

func TestSQLEncoderStreaming(t *testing.T) {
	t.Run("zero rows produces empty output", func(t *testing.T) {
		var buf bytes.Buffer
		enc, err := NewSQLEncoder(&buf, storepb.Engine_POSTGRES, "db1", []omnianalysis.ColumnResource{
			{Database: "db1", Schema: "public", Table: "users"},
		})
		require.NoError(t, err)
		require.NoError(t, enc.WriteHeader([]string{"id", "name"}))
		require.NoError(t, enc.Close())
		require.Empty(t, buf.String())
	})

	t.Run("single and multi-row via WriteHeader", func(t *testing.T) {
		var buf bytes.Buffer
		enc, err := NewSQLEncoder(&buf, storepb.Engine_MYSQL, "db1", []omnianalysis.ColumnResource{
			{Database: "db1", Table: "users"},
		})
		require.NoError(t, err)
		require.NoError(t, enc.WriteHeader([]string{"id", "name"}))
		require.NoError(t, enc.WriteRow([]*v1pb.RowValue{
			{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}},
			{Kind: &v1pb.RowValue_StringValue{StringValue: "Alice"}},
		}))
		require.NoError(t, enc.WriteRow([]*v1pb.RowValue{
			{Kind: &v1pb.RowValue_Int64Value{Int64Value: 2}},
			{Kind: &v1pb.RowValue_NullValue{}},
		}))
		require.NoError(t, enc.Close())
		require.Equal(t,
			"INSERT INTO `users` (`id`,`name`) VALUES (1,'Alice');\nINSERT INTO `users` (`id`,`name`) VALUES (2,NULL);",
			buf.String(),
		)
	})

	t.Run("unsupported engine fails eagerly", func(t *testing.T) {
		_, err := NewSQLEncoder(io.Discard, storepb.Engine_ENGINE_UNSPECIFIED, "db1", nil)
		require.Error(t, err)
		_, err = NewSQLEncoderWithPrefix(io.Discard, storepb.Engine_ENGINE_UNSPECIFIED, "INSERT (")
		require.Error(t, err)
	})
}

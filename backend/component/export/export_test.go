package export

import (
	"bytes"
	"io"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestResolutionScope(t *testing.T) {
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB} {
		_, keepOtherDatabases, ok := resolutionScope(engine)
		require.True(t, ok && keepOtherDatabases, engine)
	}
	_, _, ok := resolutionScope(storepb.Engine_SPANNER)
	require.False(t, ok)
}

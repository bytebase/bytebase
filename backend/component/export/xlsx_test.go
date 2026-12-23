package export

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestXLSXColName(t *testing.T) {
	cases := []struct {
		col  int
		want string
	}{
		{1, "A"},
		{2, "B"},
		{26, "Z"},
		{27, "AA"},
		{52, "AZ"},
		{53, "BA"},
		{702, "ZZ"},
		{703, "AAA"},
		{16384, "XFD"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, string(appendXLSXColName(nil, tc.col)), "col=%d", tc.col)
	}
}

func TestXLSXEncoderBasicAndAllRowValueKinds(t *testing.T) {
	ts := time.Date(2025, 3, 14, 15, 9, 26, 123456000, time.UTC)
	structVal, err := structpb.NewValue(map[string]any{"k": "v"})
	require.NoError(t, err)

	result := &v1pb.QueryResult{
		ColumnNames: []string{
			"str", "i32", "i64_large", "u32", "u64_large",
			"f32", "f64", "nan", "pos_inf", "neg_inf",
			"bool", "ts", "tstz", "bytes", "val", "null_v", "nil_v",
		},
		Rows: []*v1pb.QueryRow{
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_StringValue{StringValue: "hello & <world>"}},
					{Kind: &v1pb.RowValue_Int32Value{Int32Value: -42}},
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 9007199254740993}}, // 2^53 + 1
					{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: 42}},
					{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: math.MaxUint64}},
					{Kind: &v1pb.RowValue_FloatValue{FloatValue: 1.5}},
					{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: 3.1415926535}},
					{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: math.NaN()}},
					{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: math.Inf(1)}},
					{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: math.Inf(-1)}},
					{Kind: &v1pb.RowValue_BoolValue{BoolValue: true}},
					{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{GoogleTimestamp: timestamppb.New(ts)}}},
					{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
						GoogleTimestamp: timestamppb.New(ts),
						Zone:            "UTC+8",
						Offset:          8 * 3600,
					}}},
					{Kind: &v1pb.RowValue_BytesValue{BytesValue: []byte{0x01, 0x02, 0x03}}},
					{Kind: &v1pb.RowValue_ValueValue{ValueValue: structVal}},
					{Kind: &v1pb.RowValue_NullValue{}},
					nil,
				},
			},
		},
	}

	raw, err := XLSX(result)
	require.NoError(t, err)

	f, err := excelize.OpenReader(bytes.NewReader(raw))
	require.NoError(t, err)
	defer f.Close()

	require.Equal(t, []string{"Sheet1"}, f.GetSheetList())
	rows, err := f.GetRows("Sheet1")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, result.ColumnNames, rows[0])

	// Trailing empty cells are omitted by inlineStr writer and trimmed by GetRows.
	wantRow := []string{
		"hello & <world>",
		"-42",
		"9007199254740993",
		"42",
		"18446744073709551615",
		"1.5",
		"3.1415926535",
		"NaN",
		"+Inf",
		"-Inf",
		"true",
		"2025-03-14 15:09:26.123456",
		"2025-03-14T23:09:26.123456+08:00",
		"AQID",
		structVal.String(),
	}
	require.Equal(t, wantRow, rows[1])
}

func TestXLSXEncoderEmptyShapes(t *testing.T) {
	t.Run("header only zero rows", func(t *testing.T) {
		raw, err := XLSX(&v1pb.QueryResult{ColumnNames: []string{"a", "b"}})
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(raw))
		require.NoError(t, err)
		defer f.Close()
		require.Equal(t, []string{"Sheet1"}, f.GetSheetList())
		rows, err := f.GetRows("Sheet1")
		require.NoError(t, err)
		require.Equal(t, [][]string{{"a", "b"}}, rows)
	})

	t.Run("zero columns zero rows", func(t *testing.T) {
		raw, err := XLSX(&v1pb.QueryResult{})
		require.NoError(t, err)
		f, err := excelize.OpenReader(bytes.NewReader(raw))
		require.NoError(t, err)
		defer f.Close()
		require.Equal(t, []string{"Sheet1"}, f.GetSheetList())
		rows, err := f.GetRows("Sheet1")
		require.NoError(t, err)
		require.Empty(t, rows)
	})

	t.Run("close without WriteHeader", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewXLSXEncoder(&buf)
		require.NoError(t, enc.Close())
		require.NoError(t, enc.Close())
		f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		defer f.Close()
		require.Equal(t, []string{"Sheet1"}, f.GetSheetList())
	})
}

func TestXLSXEncoderECMA376EdgeCases(t *testing.T) {
	// Boundary truncation cases around MaxXLSXCellChars (32767 UTF-16 code units).
	// Emoji U+1F600 occupies 2 UTF-16 code units (surrogate pair) and 4 UTF-8 bytes.
	overASCII := strings.Repeat("a", MaxXLSXCellChars+100)
	emojiSplitBoundary := strings.Repeat("a", MaxXLSXCellChars-1) + "😀" + "z"
	emojiFitBoundary := strings.Repeat("a", MaxXLSXCellChars-2) + "😀" + "z"

	result := &v1pb.QueryResult{
		ColumnNames: []string{"case", "value"},
		Rows: []*v1pb.QueryRow{
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "controls"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "a\x00b\x0bc\x0cd\x1fe\uFFFEf\uFFFFg"}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "literal_xstring"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "_x000D_ and _x005F_ and _x005F_x000D_ and _xAb12_"}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "whitespace"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "  leading and trailing\t\n "}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "cr_lf_tab"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "line1\r\nline2\tcol"}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "over_ascii"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: overASCII}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "emoji_split"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: emojiSplitBoundary}},
			}},
			{Values: []*v1pb.RowValue{
				{Kind: &v1pb.RowValue_StringValue{StringValue: "emoji_fit"}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: emojiFitBoundary}},
			}},
		},
	}

	raw, err := XLSX(result)
	require.NoError(t, err)

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	sheetXML := readZipFileString(t, zr, "xl/worksheets/sheet1.xml")
	require.Contains(t, sheetXML, "a_x0000_b_x000B_c_x000C_d_x001F_e_xFFFE_f_xFFFF_g")
	require.Contains(t, sheetXML, "_x005F_x000D_ and _x005F_x005F_ and _x005F_x005F_x005F_x000D_ and _x005F_xAb12_")
	require.Contains(t, sheetXML, `<t xml:space="preserve">  leading and trailing`+"\t\n "+`</t>`)
	require.Contains(t, sheetXML, "line1&#xD;\nline2\tcol")

	f, err := excelize.OpenReader(bytes.NewReader(raw))
	require.NoError(t, err)
	defer f.Close()

	rows, err := f.GetRows("Sheet1")
	require.NoError(t, err)
	require.Len(t, rows, 8)

	require.Equal(t, "  leading and trailing\t\n ", rows[3][1])
	require.Equal(t, "line1\r\nline2\tcol", rows[4][1])

	gotOverASCII := rows[5][1]
	require.True(t, utf8.ValidString(gotOverASCII))
	require.Equal(t, MaxXLSXCellChars, len(utf16.Encode([]rune(gotOverASCII))))

	gotEmojiSplit := rows[6][1]
	require.True(t, utf8.ValidString(gotEmojiSplit))
	require.Equal(t, strings.Repeat("a", MaxXLSXCellChars-1), gotEmojiSplit)
	require.Equal(t, MaxXLSXCellChars-1, len(utf16.Encode([]rune(gotEmojiSplit))))

	gotEmojiFit := rows[7][1]
	require.True(t, utf8.ValidString(gotEmojiFit))
	require.Equal(t, strings.Repeat("a", MaxXLSXCellChars-2)+"😀", gotEmojiFit)
	require.Equal(t, MaxXLSXCellChars, len(utf16.Encode([]rune(gotEmojiFit))))
}

func TestXLSXEncoderWideColumns(t *testing.T) {
	const numCols = 705 // covers A..Z, AA..AZ, BA..ZZ, AAA..AAC
	cols := make([]string, numCols)
	vals := make([]*v1pb.RowValue, numCols)
	for i := range numCols {
		cols[i] = string(appendXLSXColName(nil, i+1))
		vals[i] = &v1pb.RowValue{Kind: &v1pb.RowValue_Int32Value{Int32Value: int32(i + 1)}}
	}
	raw, err := XLSX(&v1pb.QueryResult{
		ColumnNames: cols,
		Rows:        []*v1pb.QueryRow{{Values: vals}},
	})
	require.NoError(t, err)

	f, err := excelize.OpenReader(bytes.NewReader(raw))
	require.NoError(t, err)
	defer f.Close()

	rows, err := f.GetRows("Sheet1")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "A", rows[0][0])
	require.Equal(t, "Z", rows[0][25])
	require.Equal(t, "AA", rows[0][26])
	require.Equal(t, "AZ", rows[0][51])
	require.Equal(t, "BA", rows[0][52])
	require.Equal(t, "ZZ", rows[0][701])
	require.Equal(t, "AAA", rows[0][702])
	require.Equal(t, "703", rows[1][702])
}

func TestXLSXEncoderMultiSheetRollover(t *testing.T) {
	t.Run("7 rows with max 3 per sheet", func(t *testing.T) {
		var buf bytes.Buffer
		enc := newXLSXEncoderWithLimits(&buf, 3, math.MaxUint32)
		require.NoError(t, enc.WriteHeader([]string{"id", "label"}))
		for i := 1; i <= 7; i++ {
			require.NoError(t, enc.WriteRow([]*v1pb.RowValue{
				{Kind: &v1pb.RowValue_Int32Value{Int32Value: int32(i)}},
				{Kind: &v1pb.RowValue_StringValue{StringValue: "r" + string(rune('0'+i))}},
			}))
		}
		require.NoError(t, enc.Close())

		f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		defer f.Close()

		require.Equal(t, []string{"Sheet1", "Sheet2", "Sheet3"}, f.GetSheetList())

		s1, err := f.GetRows("Sheet1")
		require.NoError(t, err)
		require.Equal(t, [][]string{{"id", "label"}, {"1", "r1"}, {"2", "r2"}, {"3", "r3"}}, s1)

		s2, err := f.GetRows("Sheet2")
		require.NoError(t, err)
		require.Equal(t, [][]string{{"id", "label"}, {"4", "r4"}, {"5", "r5"}, {"6", "r6"}}, s2)

		s3, err := f.GetRows("Sheet3")
		require.NoError(t, err)
		require.Equal(t, [][]string{{"id", "label"}, {"7", "r7"}}, s3)
	})

	t.Run("exact multiple creates no trailing empty sheet", func(t *testing.T) {
		var buf bytes.Buffer
		enc := newXLSXEncoderWithLimits(&buf, 3, math.MaxUint32)
		require.NoError(t, enc.WriteHeader([]string{"id"}))
		for i := 1; i <= 6; i++ {
			require.NoError(t, enc.WriteRow([]*v1pb.RowValue{
				{Kind: &v1pb.RowValue_Int32Value{Int32Value: int32(i)}},
			}))
		}
		require.NoError(t, enc.Close())

		f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		defer f.Close()

		require.Equal(t, []string{"Sheet1", "Sheet2"}, f.GetSheetList())
	})
}

func TestXLSXEncoderZIP64LFHPatching(t *testing.T) {
	spool := NewFramedSpool(SpoolOptions{
		TempDir:              t.TempDir(),
		DisableCompression:   true,
		FrameSize:            256,
		MaxMemoryBytes:       512,
		DiskBudget:           NewDiskBudget(1 << 20),
		FreeDiskReserveBytes: -1,
	})
	defer spool.Close()

	// Trigger rollover every 2 rows and ZIP64 LFH patching whenever a sheet's
	// uncompressed XML exceeds 100 bytes.
	enc := newXLSXEncoderWithLimits(spool, 2, 100)
	require.NoError(t, enc.WriteHeader([]string{"id", "payload"}))
	for i := 1; i <= 5; i++ {
		require.NoError(t, enc.WriteRow([]*v1pb.RowValue{
			{Kind: &v1pb.RowValue_Int32Value{Int32Value: int32(i)}},
			{Kind: &v1pb.RowValue_StringValue{StringValue: strings.Repeat("x", 120)}},
		}))
	}
	require.NoError(t, enc.Close())
	require.NoError(t, spool.Finish())

	require.Len(t, enc.zip64Patches, 3)

	archive := make([]byte, spool.Size())
	n, err := spool.ReadAt(archive, 0)
	require.NoError(t, err)
	require.Equal(t, len(archive), n)

	for i, off := range enc.zip64Patches {
		require.Equal(t, []byte{'P', 'K', 3, 4}, archive[off:off+4], "sheet %d signature", i+1)
		versionNeeded := binary.LittleEndian.Uint16(archive[off+4 : off+6])
		require.Equal(t, uint16(45), versionNeeded, "sheet %d version needed", i+1)
	}

	f, err := excelize.OpenReader(bytes.NewReader(archive))
	require.NoError(t, err)
	defer f.Close()
	require.Equal(t, []string{"Sheet1", "Sheet2", "Sheet3"}, f.GetSheetList())
	rows, err := f.GetRows("Sheet3")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "5", rows[1][0])
}

func readZipFileString(t *testing.T, zr *zip.Reader, name string) string {
	t.Helper()
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			require.NoError(t, err)
			b, readErr := io.ReadAll(rc)
			closeErr := rc.Close()
			require.NoError(t, readErr)
			require.NoError(t, closeErr)
			return string(b)
		}
	}
	t.Fatalf("zip entry %q not found", name)
	return ""
}

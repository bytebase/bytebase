package export

import (
	"bufio"
	"encoding/hex"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// CSV exports query results as CSV format (legacy wrapper).
func CSV(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, CSVToWriter)
}

// CSVToWriter streams query results as CSV directly to the writer.
func CSVToWriter(w io.Writer, result *v1pb.QueryResult) error {
	return encodeQueryResult(NewCSVEncoder(w), result)
}

type csvEncoder struct {
	bw       *bufio.Writer
	scratch  []byte
	rowCount int
}

// NewCSVEncoder returns a streaming RowEncoder that writes CSV rows to w.
func NewCSVEncoder(w io.Writer) RowEncoder {
	return &csvEncoder{
		bw: bufio.NewWriterSize(w, encoderBufSize),
	}
}

func (e *csvEncoder) WriteHeader(columns []string) error {
	for i, col := range columns {
		if i > 0 {
			if err := e.bw.WriteByte(','); err != nil {
				return err
			}
		}
		if err := writeCSVHeaderName(e.bw, col); err != nil {
			return err
		}
	}
	return e.bw.WriteByte('\n')
}

func (e *csvEncoder) WriteRow(values []*v1pb.RowValue) error {
	if e.rowCount > 0 {
		if err := e.bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	for i, value := range values {
		if i > 0 {
			if err := e.bw.WriteByte(','); err != nil {
				return err
			}
		}
		if err := e.writeCell(value); err != nil {
			return err
		}
	}
	e.rowCount++
	return nil
}

func (e *csvEncoder) Close() error {
	return e.bw.Flush()
}

func (e *csvEncoder) writeCell(value *v1pb.RowValue) error {
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_StringValue:
		return writeCSVQuoted(e.bw, kind.StringValue)
	case *v1pb.RowValue_Int32Value:
		e.scratch = strconv.AppendInt(e.scratch[:0], int64(kind.Int32Value), 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Int64Value:
		e.scratch = strconv.AppendInt(e.scratch[:0], kind.Int64Value, 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Uint32Value:
		e.scratch = strconv.AppendUint(e.scratch[:0], uint64(kind.Uint32Value), 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Uint64Value:
		e.scratch = strconv.AppendUint(e.scratch[:0], kind.Uint64Value, 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_FloatValue:
		e.scratch = strconv.AppendFloat(e.scratch[:0], float64(kind.FloatValue), 'f', -1, 32)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_DoubleValue:
		e.scratch = strconv.AppendFloat(e.scratch[:0], kind.DoubleValue, 'f', -1, 64)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_BoolValue:
		e.scratch = strconv.AppendBool(e.scratch[:0], kind.BoolValue)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_TimestampValue:
		e.scratch = append(e.scratch[:0], '"')
		e.scratch = kind.TimestampValue.GoogleTimestamp.AsTime().AppendFormat(e.scratch, timestampFormat)
		e.scratch = append(e.scratch, '"')
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_TimestampTzValue:
		ts := kind.TimestampTzValue
		zone := time.FixedZone(ts.GetZone(), int(ts.GetOffset()))
		e.scratch = append(e.scratch[:0], '"')
		e.scratch = ts.GoogleTimestamp.AsTime().In(zone).AppendFormat(e.scratch, timestampTzFormat)
		e.scratch = append(e.scratch, '"')
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_BytesValue:
		if _, err := e.bw.WriteString(`"0x`); err != nil {
			return err
		}
		var hexBuf [512]byte
		src := kind.BytesValue
		for len(src) > 0 {
			chunk := min(len(src), len(hexBuf)/2)
			n := hex.Encode(hexBuf[:], src[:chunk])
			if _, err := e.bw.Write(hexBuf[:n]); err != nil {
				return err
			}
			src = src[chunk:]
		}
		return e.bw.WriteByte('"')
	case *v1pb.RowValue_ValueValue:
		_, err := e.bw.WriteString(structText(kind.ValueValue))
		return err
	default:
		return nil
	}
}

// writeCSVHeaderName quotes a column name only when it contains a delimiter,
// quote or line break, such as MySQL's unaliased `CONCAT(a, b)`.
func writeCSVHeaderName(bw *bufio.Writer, name string) error {
	if !strings.ContainsAny(name, ",\"\r\n") {
		_, err := bw.WriteString(name)
		return err
	}
	return writeCSVQuoted(bw, name)
}

func writeCSVQuoted(bw *bufio.Writer, s string) error {
	if err := bw.WriteByte('"'); err != nil {
		return err
	}
	for {
		idx := strings.IndexByte(s, '"')
		if idx < 0 {
			if _, err := bw.WriteString(s); err != nil {
				return err
			}
			break
		}
		if _, err := bw.WriteString(s[:idx]); err != nil {
			return err
		}
		if _, err := bw.WriteString(`""`); err != nil {
			return err
		}
		s = s[idx+1:]
	}
	return bw.WriteByte('"')
}

func structText(value *structpb.Value) string {
	switch kind := value.GetKind().(type) {
	case *structpb.Value_StringValue:
		return `"` + kind.StringValue + `"`
	case *structpb.Value_NumberValue:
		return strconv.FormatFloat(kind.NumberValue, 'f', -1, 64)
	case *structpb.Value_BoolValue:
		return strconv.FormatBool(kind.BoolValue)
	case *structpb.Value_ListValue:
		var items []string
		for _, item := range kind.ListValue.GetValues() {
			items = append(items, structText(item))
		}
		return `"[` + strings.Join(items, ",") + `]"`
	case *structpb.Value_StructValue:
		fields := kind.StructValue.GetFields()
		var items []string
		for _, key := range slices.Sorted(maps.Keys(fields)) {
			items = append(items, key+":"+structText(fields[key]))
		}
		return `"` + strings.Join(items, ",") + `"`
	default:
		return ""
	}
}

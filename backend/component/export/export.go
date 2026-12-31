// Package export provides data export functionality for various formats (CSV, JSON, SQL, XLSX).
package export

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

const (
	timestampFormat   = "2006-01-02 15:04:05.000000"
	timestampTzFormat = time.RFC3339Nano
	encoderBufSize    = 64 * 1024
)

// RowEncoder streams one statement's exported result header and rows to an
// underlying writer in O(1) working memory.
type RowEncoder interface {
	WriteHeader(columns []string) error
	WriteRow(values []*v1pb.RowValue) error
	Close() error
}

func encodeQueryResult(enc RowEncoder, result *v1pb.QueryResult) error {
	if err := enc.WriteHeader(result.ColumnNames); err != nil {
		return err
	}
	for _, row := range result.Rows {
		if err := enc.WriteRow(row.Values); err != nil {
			return err
		}
	}
	return enc.Close()
}

// exportToBytes returns what writer writes for result.
func exportToBytes(result *v1pb.QueryResult, writer func(io.Writer, *v1pb.QueryResult) error) ([]byte, error) {
	var buf bytes.Buffer
	if err := writer(&buf, result); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// valueText returns the text of a value and whether a format may quote it, as
// it may anything but a number or a boolean. ok is false for bytes and NULL.
func valueText(value *v1pb.RowValue) (text string, quoted bool, ok bool) {
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_StringValue:
		return kind.StringValue, true, true
	case *v1pb.RowValue_Int32Value:
		return strconv.FormatInt(int64(kind.Int32Value), 10), false, true
	case *v1pb.RowValue_Int64Value:
		return strconv.FormatInt(kind.Int64Value, 10), false, true
	case *v1pb.RowValue_Uint32Value:
		return strconv.FormatUint(uint64(kind.Uint32Value), 10), false, true
	case *v1pb.RowValue_Uint64Value:
		return strconv.FormatUint(kind.Uint64Value, 10), false, true
	case *v1pb.RowValue_FloatValue:
		return strconv.FormatFloat(float64(kind.FloatValue), 'f', -1, 32), false, true
	case *v1pb.RowValue_DoubleValue:
		return strconv.FormatFloat(kind.DoubleValue, 'f', -1, 64), false, true
	case *v1pb.RowValue_BoolValue:
		return strconv.FormatBool(kind.BoolValue), false, true
	case *v1pb.RowValue_TimestampValue:
		return kind.TimestampValue.GoogleTimestamp.AsTime().Format(timestampFormat), true, true
	case *v1pb.RowValue_TimestampTzValue:
		ts := kind.TimestampTzValue
		zone := time.FixedZone(ts.GetZone(), int(ts.GetOffset()))
		return ts.GoogleTimestamp.AsTime().In(zone).Format(timestampTzFormat), true, true
	case *v1pb.RowValue_ValueValue:
		return structuredText(kind.ValueValue), true, true
	default:
		return "", false, false
	}
}

// structuredText returns a structured value as JSON, and a string on its own
// without the JSON quotes. The caller escapes it for its format.
func structuredText(value *structpb.Value) string {
	if s, ok := value.GetKind().(*structpb.Value_StringValue); ok {
		return s.StringValue
	}
	var sb strings.Builder
	encoder := json.NewEncoder(&sb)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value.AsInterface()); err != nil {
		return value.String()
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

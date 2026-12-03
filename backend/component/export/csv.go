package export

import (
	"encoding/hex"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// CSV exports query results as CSV format (legacy wrapper).
func CSV(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, CSVToWriter)
}

// CSVToWriter streams query results as CSV directly to the writer.
func CSVToWriter(w io.Writer, result *v1pb.QueryResult) error {
	if _, err := io.WriteString(w, strings.Join(result.ColumnNames, ",")+"\n"); err != nil {
		return err
	}
	for i, row := range result.Rows {
		values := make([]string, len(row.Values))
		for j, value := range row.Values {
			values[j] = csvText(value)
		}
		line := strings.Join(values, ",")
		if i != len(result.Rows)-1 {
			line += "\n"
		}
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
	}
	return nil
}

func csvText(value *v1pb.RowValue) string {
	if text, quoted, ok := scalarText(value); ok {
		if quoted {
			return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
		}
		return text
	}
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_BytesValue:
		return `"0x` + hex.EncodeToString(kind.BytesValue) + `"`
	case *v1pb.RowValue_ValueValue:
		return structText(kind.ValueValue)
	default:
		return ""
	}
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

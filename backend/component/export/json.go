package export

import (
	"encoding/base64"
	"encoding/json"
	"io"

	"github.com/pkg/errors"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// JSON exports query results as JSON format (legacy wrapper).
func JSON(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, JSONToWriter)
}

// JSONToWriter streams query results as pretty-printed JSON directly to the writer.
func JSONToWriter(w io.Writer, result *v1pb.QueryResult) error {
	records := make([]map[string]any, 0, len(result.Rows))
	for _, row := range result.Rows {
		record := make(map[string]any, len(result.ColumnNames))
		for i, value := range row.Values {
			record[result.ColumnNames[i]] = convertValueToJSONValue(value)
		}
		records = append(records, record)
	}

	jsonBytes, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return errors.Errorf("failed to encode JSON: %v", err)
	}
	_, err = w.Write(jsonBytes)
	return err
}

func convertValueToJSONValue(value *v1pb.RowValue) any {
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_Int32Value:
		return kind.Int32Value
	case *v1pb.RowValue_Int64Value:
		return kind.Int64Value
	case *v1pb.RowValue_Uint32Value:
		return kind.Uint32Value
	case *v1pb.RowValue_Uint64Value:
		return kind.Uint64Value
	case *v1pb.RowValue_FloatValue:
		return kind.FloatValue
	case *v1pb.RowValue_DoubleValue:
		return kind.DoubleValue
	case *v1pb.RowValue_BoolValue:
		return kind.BoolValue
	case *v1pb.RowValue_BytesValue:
		return base64.StdEncoding.EncodeToString(kind.BytesValue)
	case *v1pb.RowValue_ValueValue:
		return kind.ValueValue.String()
	default:
		if text, _, ok := scalarText(value); ok {
			return text
		}
		return nil
	}
}

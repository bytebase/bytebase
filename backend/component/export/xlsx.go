package export

import (
	"encoding/base64"
	"fmt"
	"io"

	"github.com/xuri/excelize/v2"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

const sheet1Name = "Sheet1"

// XLSX exports query results as XLSX format (legacy wrapper).
func XLSX(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, XLSXToWriter)
}

// XLSXToWriter exports XLSX format to a writer.
// Note: XLSX still materializes in memory due to excelize library limitations.
func XLSXToWriter(w io.Writer, result *v1pb.QueryResult) error {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetRow(sheet1Name, "A1", &result.ColumnNames); err != nil {
		return err
	}
	for i, row := range result.Rows {
		values := make([]string, len(row.Values))
		for j, value := range row.Values {
			values[j] = xlsxText(value)
		}
		if err := f.SetSheetRow(sheet1Name, fmt.Sprintf("A%d", i+2), &values); err != nil {
			return err
		}
	}
	_, err := f.WriteTo(w)
	return err
}

func xlsxText(value *v1pb.RowValue) string {
	if text, _, ok := scalarText(value); ok {
		return text
	}
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_BytesValue:
		return base64.StdEncoding.EncodeToString(kind.BytesValue)
	case *v1pb.RowValue_ValueValue:
		return kind.ValueValue.String()
	default:
		return ""
	}
}

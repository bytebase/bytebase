package export

import (
	"fmt"
	"io"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// SQLToWriter streams SQL INSERT statements directly to the writer.
func SQLToWriter(w io.Writer, engine storepb.Engine, statementPrefix string, result *v1pb.QueryResult) error {
	writer, err := literalWriter(engine)
	if err != nil {
		return err
	}
	for i, row := range result.Rows {
		literals := make([]string, len(row.Values))
		for j, value := range row.Values {
			if literals[j], err = sqlLiteral(writer, value); err != nil {
				return err
			}
		}
		statement := statementPrefix + strings.Join(literals, ",") + ");"
		if i != len(result.Rows)-1 {
			statement += "\n"
		}
		if _, err := io.WriteString(w, statement); err != nil {
			return err
		}
	}
	return nil
}

// SQLStatementPrefix generates the INSERT INTO statement prefix. A query whose
// table is not resolved to exactly one table writes a placeholder table name. A
// table with no schema is qualified with its database when that is not
// database, the one the query ran in.
func SQLStatementPrefix(engine storepb.Engine, database string, resourceList []omnianalysis.ColumnResource, columnNames []string) (string, error) {
	writer, err := literalWriter(engine)
	if err != nil {
		return "", err
	}
	table := writer.QuoteIdentifier("<table_name>")
	if len(resourceList) == 1 && resourceList[0].Table != "" {
		resource := resourceList[0]
		table = writer.QuoteIdentifier(resource.Table)
		switch {
		case resource.Schema != "":
			table = writer.QuoteIdentifier(resource.Schema) + "." + table
		case resource.Database != "" && resource.Database != database:
			table = writer.QuoteIdentifier(resource.Database) + "." + table
		default:
		}
	}
	var columnTokens []string
	for _, columnName := range columnNames {
		columnTokens = append(columnTokens, writer.QuoteIdentifier(columnName))
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (", table, strings.Join(columnTokens, ",")), nil
}

func literalWriter(engine storepb.Engine) (omnianalysis.LiteralWriter, error) {
	if writer, ok := base.Capability[omnianalysis.LiteralWriter](engine); ok {
		return writer, nil
	}
	return nil, errors.Errorf("unsupported engine %v for exporting as SQL", engine)
}

func sqlLiteral(writer omnianalysis.LiteralWriter, value *v1pb.RowValue) (string, error) {
	if text, quoted, ok := scalarText(value); ok {
		if quoted {
			return writer.StringLiteral(text)
		}
		return text, nil
	}
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_BytesValue:
		return writer.BytesLiteral(kind.BytesValue), nil
	case *v1pb.RowValue_NullValue:
		return "NULL", nil
	case *v1pb.RowValue_ValueValue:
		return structText(kind.ValueValue), nil
	default:
		return "", nil
	}
}

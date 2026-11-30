package export

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	clickhouseanalysis "github.com/bytebase/omni/clickhouse/analysis"
	mariadbanalysis "github.com/bytebase/omni/mariadb/analysis"
	mssqlanalysis "github.com/bytebase/omni/mssql/analysis"
	mysqlanalysis "github.com/bytebase/omni/mysql/analysis"
	oceanbaseanalysis "github.com/bytebase/omni/oceanbase/analysis"
	oracleanalysis "github.com/bytebase/omni/oracle/analysis"
	pganalysis "github.com/bytebase/omni/pg/analysis"
	redshiftanalysis "github.com/bytebase/omni/redshift/analysis"
	snowflakeanalysis "github.com/bytebase/omni/snowflake/analysis"
	spanneranalysis "github.com/bytebase/omni/spanner/analysis"
	tidbanalysis "github.com/bytebase/omni/tidb/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// SQL exports query results as SQL INSERT statements (legacy wrapper).
func SQL(engine storepb.Engine, statementPrefix string, result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, func(w io.Writer, r *v1pb.QueryResult) error {
		return SQLToWriter(w, engine, statementPrefix, r)
	})
}

// SQLToWriter streams SQL INSERT statements directly to the writer.
func SQLToWriter(w io.Writer, engine storepb.Engine, statementPrefix string, result *v1pb.QueryResult) error {
	writer, err := literalWriter(engine)
	if err != nil {
		return err
	}
	for i, row := range result.Rows {
		if _, err := w.Write([]byte(statementPrefix)); err != nil {
			return err
		}
		for j, value := range row.Values {
			if j != 0 {
				if _, err := w.Write([]byte{','}); err != nil {
					return err
				}
			}
			literal, err := convertValueToBytesInSQL(writer, value)
			if err != nil {
				return err
			}
			if _, err := w.Write(literal); err != nil {
				return err
			}
		}
		if i != len(result.Rows)-1 {
			if _, err := w.Write([]byte(");\n")); err != nil {
				return err
			}
		} else {
			if _, err := w.Write([]byte(");")); err != nil {
				return err
			}
		}
	}
	return nil
}

// SQLStatementPrefix generates the INSERT INTO statement prefix. A query whose
// table is not resolved to exactly one table writes a placeholder table name. A
// table with no schema is qualified with its database when that is not
// database, the one the query ran in.
func SQLStatementPrefix(engine storepb.Engine, database string, resourceList []base.SchemaResource, columnNames []string) (string, error) {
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
	switch engine {
	case storepb.Engine_MYSQL:
		return mysqlanalysis.Engine, nil
	case storepb.Engine_MARIADB:
		return mariadbanalysis.Engine, nil
	case storepb.Engine_TIDB:
		return tidbanalysis.Engine, nil
	case storepb.Engine_OCEANBASE:
		return oceanbaseanalysis.Engine, nil
	case storepb.Engine_SPANNER:
		return spanneranalysis.Engine, nil
	case storepb.Engine_CLICKHOUSE:
		return clickhouseanalysis.Engine, nil
	case storepb.Engine_MSSQL:
		return mssqlanalysis.Engine, nil
	case storepb.Engine_ORACLE:
		return oracleanalysis.Engine, nil
	case storepb.Engine_POSTGRES:
		return pganalysis.Engine, nil
	case storepb.Engine_REDSHIFT:
		return redshiftanalysis.Engine, nil
	case storepb.Engine_SNOWFLAKE:
		return snowflakeanalysis.Engine, nil
	default:
		return nil, errors.Errorf("unsupported engine %v for exporting as SQL", engine)
	}
}

func convertValueToBytesInSQL(writer omnianalysis.LiteralWriter, value *v1pb.RowValue) ([]byte, error) {
	if value == nil || value.Kind == nil {
		return []byte(""), nil
	}
	switch value.Kind.(type) {
	case *v1pb.RowValue_StringValue:
		return stringLiteral(writer, value.GetStringValue())
	case *v1pb.RowValue_Int32Value:
		return []byte(strconv.FormatInt(int64(value.GetInt32Value()), 10)), nil
	case *v1pb.RowValue_Int64Value:
		return []byte(strconv.FormatInt(value.GetInt64Value(), 10)), nil
	case *v1pb.RowValue_Uint32Value:
		return []byte(strconv.FormatUint(uint64(value.GetUint32Value()), 10)), nil
	case *v1pb.RowValue_Uint64Value:
		return []byte(strconv.FormatUint(value.GetUint64Value(), 10)), nil
	case *v1pb.RowValue_FloatValue:
		return []byte(strconv.FormatFloat(float64(value.GetFloatValue()), 'f', -1, 32)), nil
	case *v1pb.RowValue_DoubleValue:
		return []byte(strconv.FormatFloat(value.GetDoubleValue(), 'f', -1, 64)), nil
	case *v1pb.RowValue_BoolValue:
		return []byte(strconv.FormatBool(value.GetBoolValue())), nil
	case *v1pb.RowValue_BytesValue:
		return []byte(writer.BytesLiteral(value.GetBytesValue())), nil
	case *v1pb.RowValue_NullValue:
		return []byte("NULL"), nil
	case *v1pb.RowValue_TimestampValue:
		return stringLiteral(writer, formatTimestamp(value.GetTimestampValue()))
	case *v1pb.RowValue_TimestampTzValue:
		return stringLiteral(writer, formatTimestampTz(value.GetTimestampTzValue()))
	case *v1pb.RowValue_ValueValue:
		return convertValueValueToBytes(value.GetValueValue()), nil
	default:
		return []byte(""), nil
	}
}

func stringLiteral(writer omnianalysis.LiteralWriter, s string) ([]byte, error) {
	literal, err := writer.StringLiteral(s)
	if err != nil {
		return nil, err
	}
	return []byte(literal), nil
}

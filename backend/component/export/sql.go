package export

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
)

// SQLToWriter streams SQL INSERT statements directly to the writer.
func SQLToWriter(w io.Writer, engine storepb.Engine, statementPrefix string, result *v1pb.QueryResult) error {
	enc, err := NewSQLEncoderWithPrefix(w, engine, statementPrefix)
	if err != nil {
		return err
	}
	return encodeQueryResult(enc, result)
}

type sqlEncoder struct {
	bw              *bufio.Writer
	writer          omnianalysis.LiteralWriter
	database        string
	resourceList    []omnianalysis.ColumnResource
	statementPrefix string
	prefixFixed     bool
	rowCount        int
}

// NewSQLEncoder returns a streaming RowEncoder that formats SQL INSERT
// statements for engine using resourceList resolved for database. The INSERT
// prefix is computed from the columns passed to WriteHeader.
func NewSQLEncoder(w io.Writer, engine storepb.Engine, database string, resourceList []omnianalysis.ColumnResource) (RowEncoder, error) {
	writer, err := literalWriter(engine)
	if err != nil {
		return nil, err
	}
	return &sqlEncoder{
		bw:           bufio.NewWriterSize(w, encoderBufSize),
		writer:       writer,
		database:     database,
		resourceList: resourceList,
	}, nil
}

// NewSQLEncoderWithPrefix returns a streaming RowEncoder that uses a
// precomputed INSERT INTO ... VALUES ( prefix.
func NewSQLEncoderWithPrefix(w io.Writer, engine storepb.Engine, statementPrefix string) (RowEncoder, error) {
	writer, err := literalWriter(engine)
	if err != nil {
		return nil, err
	}
	return &sqlEncoder{
		bw:              bufio.NewWriterSize(w, encoderBufSize),
		writer:          writer,
		statementPrefix: statementPrefix,
		prefixFixed:     true,
	}, nil
}

func (e *sqlEncoder) WriteHeader(columns []string) error {
	if e.prefixFixed {
		return nil
	}
	e.statementPrefix = formatSQLStatementPrefix(e.writer, e.database, e.resourceList, columns)
	return nil
}

func (e *sqlEncoder) WriteRow(values []*v1pb.RowValue) error {
	if !e.prefixFixed && e.statementPrefix == "" {
		e.statementPrefix = formatSQLStatementPrefix(e.writer, e.database, e.resourceList, nil)
	}
	if e.rowCount > 0 {
		if err := e.bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	if _, err := e.bw.WriteString(e.statementPrefix); err != nil {
		return err
	}
	for i, value := range values {
		if i > 0 {
			if err := e.bw.WriteByte(','); err != nil {
				return err
			}
		}
		literal, err := sqlLiteral(e.writer, value)
		if err != nil {
			return err
		}
		if _, err := e.bw.WriteString(literal); err != nil {
			return err
		}
	}
	if _, err := e.bw.WriteString(");"); err != nil {
		return err
	}
	e.rowCount++
	return nil
}

func (e *sqlEncoder) Close() error {
	return e.bw.Flush()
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
	return formatSQLStatementPrefix(writer, database, resourceList, columnNames), nil
}

func formatSQLStatementPrefix(writer omnianalysis.LiteralWriter, database string, resourceList []omnianalysis.ColumnResource, columnNames []string) string {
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
	columnTokens := make([]string, len(columnNames))
	for i, columnName := range columnNames {
		columnTokens[i] = writer.QuoteIdentifier(columnName)
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (", table, strings.Join(columnTokens, ","))
}

func literalWriter(engine storepb.Engine) (omnianalysis.LiteralWriter, error) {
	if writer, ok := parser.Capability[omnianalysis.LiteralWriter](engine); ok {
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

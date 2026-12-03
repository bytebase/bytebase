package base

import (
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// OmniParsedStatements converts parsed statements into the ones an omni engine reads.
func OmniParsedStatements(parsed []ParsedStatement) []omnianalysis.ParsedStatement {
	statements := make([]omnianalysis.ParsedStatement, 0, len(parsed))
	for _, p := range parsed {
		statements = append(statements, omnianalysis.ParsedStatement{Statement: omnianalysis.Statement{Text: p.Text}, Node: p.Node})
	}
	return statements
}

// SyntaxError is a statement the engine rejects, positioned in the script.
type SyntaxError = omnianalysis.SyntaxError

// StorePosition is an omni position as Bytebase stores and reports it.
func StorePosition(p omnianalysis.Position) *storepb.Position {
	return &storepb.Position{Line: int32(p.Line), Column: int32(p.Column)}
}

// Statement is the result of splitting SQL (text + positions, no AST).
type Statement struct {
	// Text is the SQL text content.
	Text string
	// Empty indicates if the sql is empty, such as `/* comments */;` or just `;`.
	Empty bool

	// Start is the inclusive start position of the SQL in the original SQL (1-based).
	Start *storepb.Position
	// End is the exclusive end position of the SQL in the original SQL (1-based).
	// It points to the position AFTER the last character of the statement.
	End *storepb.Position

	// Range is the byte offset range of the SQL in the original SQL.
	// This field may not be present for every engine.
	// Range is intended for sql execution log display. It may not represent the actual sql that is sent to the database.
	Range *storepb.Range
}

// newStatement is the omni statement s of sql.
func newStatement(sql string, positions *omnianalysis.Positions, s omnianalysis.Statement) Statement {
	return Statement{
		Text:  sql[s.Start:s.End],
		Empty: s.Empty,
		Start: StorePosition(positions.At(s.Start)),
		End:   StorePosition(positions.At(s.End)),
		Range: &storepb.Range{Start: int32(s.Start), End: int32(s.End)},
	}
}

// ParsedStatement is a statement and its engine's AST node, which is nil for
// one the engine's parse tolerates without parsing.
type ParsedStatement struct {
	Statement
	Node any
}

// SplitMultiSQL splits statement into a slice of the single SQL.
func SplitMultiSQL(engine storepb.Engine, statement string) ([]Statement, error) {
	if splitter, ok := Capability[omnianalysis.StrictSplitter](engine); ok {
		statements, err := splitter.SplitStrict(statement)
		if err != nil {
			return nil, err
		}
		// A script that is not blank but holds no statement, such as one of only
		// comments, is one statement with no position, so it still runs.
		if len(statements) == 0 && strings.TrimSpace(statement) != "" {
			return []Statement{{Text: statement}}, nil
		}
		return omniStatements(statement, statements), nil
	}
	if splitter, ok := Capability[omnianalysis.Splitter](engine); ok {
		return omniStatements(statement, splitter.Split(statement)), nil
	}
	return nil, unsupported(engine)
}

func omniStatements(script string, statements []omnianalysis.Statement) []Statement {
	if len(statements) == 0 {
		return nil
	}
	positions := omnianalysis.NewPositions(script)
	result := make([]Statement, 0, len(statements))
	for _, s := range statements {
		result = append(result, newStatement(script, positions, s))
	}
	return result
}

// ParseStatements parses the script and returns its non-empty statements.
func ParseStatements(engine storepb.Engine, statement string) ([]ParsedStatement, error) {
	parser, ok := Capability[omnianalysis.Parser](engine)
	if !ok {
		return nil, errors.Errorf("engine %s is not supported for ParseStatements", engine)
	}
	parsed, err := parser.Parse(statement)
	if err != nil {
		return nil, err
	}
	positions := omnianalysis.NewPositions(statement)
	var result []ParsedStatement
	for _, p := range parsed {
		if !p.Empty {
			result = append(result, ParsedStatement{Statement: newStatement(statement, positions, p.Statement), Node: p.Node})
		}
	}
	return result, nil
}

// GetStatementTypes returns each type of the statements once, in the order it
// first appears. A statement the engine does not name is
// STATEMENT_TYPE_UNSPECIFIED, so it fails closed.
func GetStatementTypes(engine storepb.Engine, statements []ParsedStatement) ([]storepb.StatementType, error) {
	classifier, ok := Capability[omnianalysis.StatementClassifier](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	var types []storepb.StatementType
	for _, statement := range OmniParsedStatements(statements) {
		for _, t := range classifier.StatementTypes(statement) {
			// omni names its statement types after storepb's.
			statementType := storepb.StatementType(storepb.StatementType_value[t.String()])
			if !slices.Contains(types, statementType) {
				types = append(types, statementType)
			}
		}
	}
	return types, nil
}

package base

import (
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// NodeAST wraps an engine's AST node with its original SQL text and 1-based
// start position.
type NodeAST struct {
	Node          any
	Text          string
	StartPosition *storepb.Position
}

// AST is a parsed statement's wrapped node.
type AST = *NodeAST

// ExtractNode unwraps the engine's AST node. It reports false for the nil node
// of a statement an engine's parse tolerates without parsing.
func ExtractNode[N any](a AST) (N, bool) {
	if a == nil {
		var zero N
		return zero, false
	}
	node, ok := a.Node.(N)
	return node, ok
}

// OmniParsedStatements converts parsed ASTs into the statements an omni engine reads.
func OmniParsedStatements(asts []AST) []omnianalysis.ParsedStatement {
	statements := make([]omnianalysis.ParsedStatement, 0, len(asts))
	for _, a := range asts {
		statements = append(statements, omnianalysis.ParsedStatement{Statement: omnianalysis.Statement{Text: a.Text}, Node: a.Node})
	}
	return statements
}

// SyntaxError is a statement the engine rejects, positioned in the script.
type SyntaxError = omnianalysis.SyntaxError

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

// BaseLine returns the 0-based line number of the first line of the SQL.
// This is derived from Start.Line - 1 and is used for advisor code compatibility.
func (s *Statement) BaseLine() int {
	if s.Start == nil {
		return 0
	}
	return int(s.Start.Line) - 1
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

// ParsedStatement is the result of parsing SQL. An empty statement has no AST.
type ParsedStatement struct {
	Statement
	AST AST
}

// ExtractASTs returns the statements' non-nil ASTs, nil when there are none.
func ExtractASTs(stmts []ParsedStatement) []AST {
	var asts []AST
	for _, stmt := range stmts {
		if stmt.AST != nil {
			asts = append(asts, stmt.AST)
		}
	}
	return asts
}

// SplitMultiSQL splits statement into a slice of the single SQL.
func SplitMultiSQL(engine storepb.Engine, statement string) ([]Statement, error) {
	if splitter, ok := capability[omnianalysis.StrictSplitter](engine); ok {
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
	if splitter, ok := capability[omnianalysis.Splitter](engine); ok {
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

// ParseStatements parses the SQL statement and returns ParsedStatement objects with both text and AST.
func ParseStatements(engine storepb.Engine, statement string) ([]ParsedStatement, error) {
	parser, ok := capability[omnianalysis.Parser](engine)
	if !ok {
		return nil, errors.Errorf("engine %s is not supported for ParseStatements", engine)
	}
	parsed, err := parser.Parse(statement)
	if err != nil || parsed == nil {
		return nil, err
	}
	positions := omnianalysis.NewPositions(statement)
	result := make([]ParsedStatement, 0, len(parsed))
	for _, p := range parsed {
		ps := ParsedStatement{Statement: newStatement(statement, positions, p.Statement)}
		if !p.Empty {
			ps.AST = &NodeAST{Node: p.Node, Text: ps.Text, StartPosition: ps.Start}
		}
		result = append(result, ps)
	}
	return result, nil
}

// GetStatementTypes returns each type of the statements in the ASTs once, in
// the order it first appears. A statement the engine does not name is
// STATEMENT_TYPE_UNSPECIFIED, so it fails closed.
func GetStatementTypes(engine storepb.Engine, asts []AST) ([]storepb.StatementType, error) {
	classifier, ok := capability[omnianalysis.StatementClassifier](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	var types []storepb.StatementType
	for _, statement := range OmniParsedStatements(asts) {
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

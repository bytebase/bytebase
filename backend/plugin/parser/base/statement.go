package base

import (
	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// AST is the interface that all parser AST types must implement.
// Each parser package defines its own concrete AST type with parser-specific fields.
type AST interface {
	// ASTStartPosition returns the 1-based position where this SQL statement starts
	// in the original multi-statement input. Used for error position reporting.
	// Returns nil if position is unknown.
	// Named to avoid collision with protobuf-generated GetStartPosition methods.
	ASTStartPosition() *storepb.Position
}

// NodeAST wraps an engine's AST node with its original SQL text and 1-based
// start position.
type NodeAST struct {
	Node          any
	Text          string
	StartPosition *storepb.Position
}

// ASTStartPosition implements AST.
func (a *NodeAST) ASTStartPosition() *storepb.Position {
	return a.StartPosition
}

// ExtractNode unwraps the engine's AST node from a *NodeAST. A nil node
// unwraps to N's zero value.
func ExtractNode[N any](a AST) (N, bool) {
	var zero N
	wrapped, ok := a.(*NodeAST)
	if !ok || wrapped == nil {
		return zero, false
	}
	if wrapped.Node == nil {
		return zero, true
	}
	node, ok := wrapped.Node.(N)
	return node, ok
}

// omniNode returns the node and text a *NodeAST carries; a nil wrapper carries
// neither.
func omniNode(a AST) (any, string, bool) {
	wrapped, ok := a.(*NodeAST)
	if !ok || wrapped == nil {
		return nil, "", ok
	}
	return wrapped.Node, wrapped.Text, true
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

// BaseLine returns the 0-based line number of the first line of the SQL.
// This is derived from Start.Line - 1 and is used for advisor code compatibility.
func (s *Statement) BaseLine() int {
	if s.Start == nil {
		return 0
	}
	return int(s.Start.Line) - 1
}

// newStatement builds a Statement from the [byteStart, byteEnd) slice of sql.
func newStatement(sql string, positions *omnianalysis.Positions, byteStart, byteEnd int, empty bool) Statement {
	return Statement{
		Text:  sql[byteStart:byteEnd],
		Empty: empty,
		Start: StorePosition(positions.At(byteStart)),
		End:   StorePosition(positions.At(byteEnd)),
		Range: &storepb.Range{
			Start: int32(byteStart),
			End:   int32(byteEnd),
		},
	}
}

// ParsedStatement is the result of parsing SQL (Statement + AST).
// AST is guaranteed to be non-nil after successful parsing.
type ParsedStatement struct {
	Statement     // embedded - access fields directly like ps.Text, ps.Start
	AST       AST // always non-nil after parsing
}

// ExtractASTs extracts non-nil ASTs from a slice of ParsedStatements.
// Empty statements (with nil AST) are skipped.
// Returns nil if no ASTs are found (preserves nil-check compatibility).
// This is useful for backward compatibility when migrating from []AST to []ParsedStatement.
func ExtractASTs(stmts []ParsedStatement) []AST {
	var asts []AST
	for _, stmt := range stmts {
		if stmt.AST != nil {
			asts = append(asts, stmt.AST)
		}
	}
	return asts
}

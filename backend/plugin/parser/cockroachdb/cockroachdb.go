package cockroachdb

import (
	"github.com/bytebase/omni/cockroachdb/analysis"
	crdbcompletion "github.com/bytebase/omni/cockroachdb/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine, crdbcompletion.Engine)
	engine.Parse = parseCockroachDBStatements
	base.Register(engine, storepb.Engine_COCKROACHDB)
}

// AST is the AST implementation for CockroachDB parser.
// It implements the base.AST interface.
type AST struct {
	// StartPosition is the 1-based position where this statement starts.
	StartPosition *storepb.Position
	Stmt          analysis.ParsedStatement
}

// ASTStartPosition implements base.AST interface.
func (a *AST) ASTStartPosition() *storepb.Position {
	return a.StartPosition
}

// ASTNode returns the parsed statement, the node omni's CockroachDB engine reads.
func (a *AST) ASTNode() any {
	return a.Stmt
}

// parseCockroachDBStatements is the ParseStatementsFunc for CockroachDB.
// Returns []ParsedStatement with both text and AST populated.
func parseCockroachDBStatements(statement string) ([]base.ParsedStatement, error) {
	// First split to get Statement with text and positions (uses PostgreSQL splitter).
	stmts, err := base.SplitMultiSQL(storepb.Engine_COCKROACHDB, statement)
	if err != nil {
		return nil, err
	}

	parsedStmts, err := analysis.ParseScript(statement)
	if err != nil {
		return nil, err
	}

	var result []base.ParsedStatement
	astIndex := 0
	for _, stmt := range stmts {
		ps := base.ParsedStatement{
			Statement: stmt,
		}
		if !stmt.Empty && astIndex < len(parsedStmts) {
			ps.AST = &AST{
				StartPosition: &storepb.Position{Line: 1},
				Stmt:          parsedStmts[astIndex],
			}
			astIndex++
		}
		result = append(result, ps)
	}

	return result, nil
}

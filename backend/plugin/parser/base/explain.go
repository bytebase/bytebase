package base

import (
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// ExplainFormat is the plan output an explain request asks for. The API's own
// format enum maps onto it where the request enters, so the parsers stay free of
// the API protos.
type ExplainFormat int

const (
	// ExplainFormatDefault is whatever plan the engine returns when the caller
	// asks for no particular format.
	ExplainFormatDefault ExplainFormat = iota
	ExplainFormatText
	ExplainFormatJSON
	ExplainFormatXML
	ExplainFormatYAML
)

// ExplainStatementFunc returns the statement that plans the single statement
// statement. See ExplainStatement for the contract every engine implements.
type ExplainStatementFunc func(statement string, format ExplainFormat) (string, error)

// ExplainStatement returns the statement that produces a query plan for
// statement, which must be a single statement. It is the single source of that
// rewrite: a driver calls it to build the statement it runs, and the Query
// handler calls it to validate the exact statement that will run (an EXPLAIN
// ANALYZE of a write is not read-only and is refused before execution).
//
// The explain request owns the EXPLAIN clause. A statement that already asks for
// a plan is rebuilt around the statement it plans, so the request's format
// replaces the caller's own options and no request ever plans a plan. The one
// refusal is a caller's EXPLAIN ANALYZE: see ErrExplainAnalyzeExecutes. Where the
// engine's parser cannot say which statement is planned, the statement is
// returned unchanged rather than wrapped in a second EXPLAIN.
//
// It fails for an engine that does not plan by prefixing EXPLAIN, and so does not
// execute the statement it plans — Oracle (EXPLAIN PLAN FOR), SQL Server (SET
// SHOWPLAN), Spanner/BigQuery (plan APIs) — and for an engine with no EXPLAIN at
// all. Those drivers produce a plan on their own and never ask; a caller that
// cannot tell which kind of engine it holds asks HasExplainStatement first.
func ExplainStatement(engine storepb.Engine, statement string, format ExplainFormat) (string, error) {
	f := engines[engine].Explain
	if f == nil {
		return "", errors.Errorf("%s does not plan a statement by prefixing EXPLAIN", engine)
	}
	return f(statement, format)
}

// HasExplainStatement reports whether engine plans a statement by prefixing
// EXPLAIN to it, which is what makes the statement that runs something other than
// the one the caller holds.
func HasExplainStatement(engine storepb.Engine) bool {
	return engines[engine].Explain != nil
}

// ErrExplainAnalyzeExecutes is what an engine returns for a caller's own EXPLAIN
// ANALYZE. That statement plans by executing what it plans, which an explain
// request never does, and planning it without the ANALYZE would quietly answer a
// question the caller did not ask.
var ErrExplainAnalyzeExecutes = errors.New("EXPLAIN ANALYZE executes the statement it plans, which an explain request never does: run it as a query, or drop ANALYZE to plan the statement")

// ExplainStatementResult adapts an omni ExplainStatement (explain, err) pair,
// translating ErrExplainAnalyzeExecutes and passing other errors through
// convertErr when non-nil.
func ExplainStatementResult(explain string, err error, convertErr func(error) error) (string, error) {
	if err == nil {
		return explain, nil
	}
	if errors.Is(err, omnianalysis.ErrExplainAnalyzeExecutes) {
		return "", ErrExplainAnalyzeExecutes
	}
	if convertErr != nil {
		return "", convertErr(err)
	}
	return "", err
}

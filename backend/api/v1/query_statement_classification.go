package v1

import (
	"context"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
)

// readVerdict is whether a statement only reads.
type readVerdict int

const (
	// verdictUnknown means Bytebase cannot tell. No caller may treat it as a read.
	verdictUnknown readVerdict = iota
	verdictWrite
	verdictRead
)

// classifyRead is the one answer to "does this statement only read?", and for a
// read whether every statement returns data. An engine's read-only validator
// answers when it has one, and its query spans otherwise; an engine with
// neither answers verdictUnknown. On error the verdict is verdictUnknown.
func classifyRead(ctx context.Context, engine storepb.Engine, statement string) (verdict readVerdict, returnsData bool, err error) {
	if parser.HasQueryValidator(engine) {
		read, returnsData, err := parser.ValidateSQLForEditor(engine, statement)
		if err != nil {
			return verdictUnknown, false, err
		}
		if !read {
			return verdictWrite, false, nil
		}
		return verdictRead, returnsData, nil
	}
	if _, ok := parser.Capability[omnianalysis.QuerySpanResolver](engine); !ok {
		return verdictUnknown, false, nil
	}
	spans, err := getQuerySpansForStatement(ctx, engine, statement)
	if err != nil {
		return verdictUnknown, false, err
	}
	verdict = spansReadVerdict(spans)
	return verdict, verdict == verdictRead, nil
}

// spansReadVerdict is a read when every span is one, and a write when any span
// writes.
func spansReadVerdict(spans []*omnianalysis.ResolvedSpan) readVerdict {
	if len(spans) == 0 {
		return verdictUnknown
	}
	verdict := verdictRead
	for _, span := range spans {
		if span == nil {
			verdict = verdictUnknown
			continue
		}
		switch span.Type {
		case omnianalysis.Select, omnianalysis.SelectInfoSchema, omnianalysis.Explain:
		case omnianalysis.DDL, omnianalysis.DML:
			return verdictWrite
		default:
			verdict = verdictUnknown
		}
	}
	return verdict
}

// isReadOnlyStatementForAccessGrant reports whether an access grant may cover
// statement: only a statement shown to be a read.
func isReadOnlyStatementForAccessGrant(ctx context.Context, engine storepb.Engine, statement string) (bool, error) {
	verdict, _, err := classifyRead(ctx, engine, statement)
	return verdict == verdictRead, err
}

// clearUngrantableRefusals leaves no database to request on a masking refusal
// whose statement CreateAccessGrant would not take.
func clearUngrantableRefusals(ctx context.Context, engine storepb.Engine, results []*v1pb.QueryResult) {
	for _, result := range results {
		refusal := result.GetMaskingRefusal()
		if refusal == nil {
			continue
		}
		if readOnly, err := isReadOnlyStatementForAccessGrant(ctx, engine, result.Statement); err != nil || !readOnly {
			refusal.Databases = nil
		}
	}
}

func getQuerySpansForStatement(ctx context.Context, engine storepb.Engine, statement string) ([]*omnianalysis.ResolvedSpan, error) {
	return parser.GetQuerySpan(ctx, engine, omnianalysis.QuerySpanRequest{}, splitStatements(engine, statement))
}

// splitStatements returns the whole text as one statement for an engine with no
// splitter, or a text that fails to split.
func splitStatements(engine storepb.Engine, statement string) []omnianalysis.QuerySpanStatement {
	statements, err := parser.SplitMultiSQL(engine, statement)
	if err != nil {
		return []omnianalysis.QuerySpanStatement{{Text: statement}}
	}
	return statements
}

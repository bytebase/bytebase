package lsp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	lsp "github.com/bytebase/lsp-protocol"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/sourcegraph/jsonrpc2"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

const diagnosticsDelay = 500 * time.Millisecond

// diagnosticsDebouncer runs a document's diagnostics once its changes pause for
// diagnosticsDelay.
type diagnosticsDebouncer struct {
	mu     sync.Mutex
	timers map[lsp.DocumentURI]*time.Timer
}

// schedule replaces the document's pending run, if any, with run.
func (d *diagnosticsDebouncer) schedule(uri lsp.DocumentURI, run func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if pending := d.timers[uri]; pending != nil {
		pending.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(diagnosticsDelay, func() {
		d.mu.Lock()
		// Stop does not recall a timer that already fired.
		current := d.timers[uri] == timer
		if current {
			delete(d.timers, uri)
		}
		d.mu.Unlock()
		if current {
			run()
		}
	})
	d.timers[uri] = timer
}

// scheduleDiagnostics publishes the document's diagnostics and statement ranges
// after a delay, replacing a pending run for the same document.
func (h *Handler) scheduleDiagnostics(ctx context.Context, conn *jsonrpc2.Conn, uri lsp.DocumentURI, content string) {
	h.diagnosticsDebouncer.schedule(uri, func() {
		if ctx.Err() != nil {
			return
		}
		engine := h.getEngineType(ctx)
		diagnostics := diagnose(engine, content)
		if ctx.Err() != nil {
			return
		}
		if err := conn.Notify(ctx, string(LSPMethodPublishDiagnostics), &lsp.PublishDiagnosticsParams{
			URI:         uri,
			Diagnostics: diagnostics,
		}); err != nil {
			slog.Warn("failed to publish diagnostics", log.BBError(err))
		}

		if ranges := statementRanges(engine, content); len(ranges) != 0 {
			if err := conn.Notify(ctx, string(LSPCustomMethodSQLStatementRanges), &SQLStatementRangesParams{
				URI:    uri,
				Ranges: ranges,
			}); err != nil {
				slog.Warn("failed to publish statement ranges", log.BBError(err))
			}
		}
	})
}

// diagnose returns the script's diagnostics, never nil: publishing them as JSON
// null instead of an empty array does not clear the LSP client's earlier ones.
func diagnose(engine storepb.Engine, script string) []lsp.Diagnostic {
	result := []lsp.Diagnostic{}
	if diagnoser, ok := base.Capability[omnianalysis.Diagnoser](engine); ok {
		for _, d := range diagnoser.Diagnose(script) {
			result = append(result, lsp.Diagnostic{
				Range:    lspRange(d.LSPRange(script)),
				Severity: lsp.DiagnosticSeverity(d.Severity),
				Source:   "Syntax check",
				Message:  d.Message,
			})
		}
	}
	return result
}

// statementRanges returns the ranges of the statements an editor highlights.
func statementRanges(engine storepb.Engine, script string) []lsp.Range {
	var result []lsp.Range
	if ranger, ok := base.Capability[omnianalysis.StatementRanger](engine); ok {
		for _, r := range ranger.StatementRanges(script) {
			result = append(result, lspRange(r))
		}
	}
	return result
}

func lspRange(r omnianalysis.LSPRange) lsp.Range {
	return lsp.Range{Start: lsp.Position(r.Start), End: lsp.Position(r.End)}
}

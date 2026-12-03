package lsp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/sourcegraph/jsonrpc2"

	"github.com/bytebase/bytebase/backend/common/log"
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
		diagnostics := base.Diagnose(engine, content)
		if ctx.Err() != nil {
			return
		}
		if err := conn.Notify(ctx, string(LSPMethodPublishDiagnostics), &lsp.PublishDiagnosticsParams{
			URI:         uri,
			Diagnostics: diagnostics,
		}); err != nil {
			slog.Warn("failed to publish diagnostics", log.BBError(err))
		}

		if ranges := base.GetStatementRanges(engine, content); len(ranges) != 0 {
			if err := conn.Notify(ctx, string(LSPCustomMethodSQLStatementRanges), &SQLStatementRangesParams{
				URI:    uri,
				Ranges: ranges,
			}); err != nil {
				slog.Warn("failed to publish statement ranges", log.BBError(err))
			}
		}
	})
}

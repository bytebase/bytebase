package base

import (
	lsp "github.com/bytebase/lsp-protocol"
)

// DiagnosticContext is the context for diagnosing SQL statements.
type DiagnoseContext struct {
}

type Diagnostic = lsp.Diagnostic

package lsp

import (
	"context"
	"encoding/json"
	"os"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/pkg/errors"
	"github.com/sourcegraph/jsonrpc2"
)

// getFS returns the file system.
func (h *Handler) getFS() *MemFS {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fs
}

func checkURI(uri lsp.DocumentURI) error {
	if !IsURI(uri) {
		return &os.PathError{Op: "Open", Path: string(uri), Err: errors.New("unable to read out-of-workspace resource from virtual file system")}
	}
	return nil
}

// handleFileSystemRequest handles textDocument/did* requests.
func (h *Handler) handleFileSystemRequest(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) error {
	fs := h.getFS()

	switch Method(req.Method) {
	case LSPMethodTextDocumentDidOpen:
		var params lsp.DidOpenTextDocumentParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return err
		}
		if err := checkURI(params.TextDocument.URI); err != nil {
			return err
		}
		fs.DidOpen(&params)
		return nil
	case LSPMethodTextDocumentDidChange:
		var params lsp.DidChangeTextDocumentParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return err
		}
		uri := params.TextDocument.URI
		if err := checkURI(uri); err != nil {
			return err
		}
		content, err := fs.DidChange(&params)
		if err != nil {
			return err
		}
		h.scheduleDiagnostics(ctx, conn, uri, string(content))
		return nil
	case LSPMethodTextDocumentDidClose:
		var params lsp.DidCloseTextDocumentParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return err
		}
		if err := checkURI(params.TextDocument.URI); err != nil {
			return err
		}
		fs.DidClose(&params)
		return nil
	case LSPMethodTextDocumentDidSave:
		var params lsp.DidSaveTextDocumentParams
		return json.Unmarshal(*req.Params, &params)
	default:
		return errors.Errorf("unknown file system request method: %q", req.Method)
	}
}

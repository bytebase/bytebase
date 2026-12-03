package lsp

import (
	"net/url"
	"slices"
	"strings"
	"sync"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/pkg/errors"
)

// MemFS is an in-memory file system.
type MemFS struct {
	mu sync.Mutex
	m  map[string][]byte
}

// NewMemFS returns a new in-memory file system.
func NewMemFS() *MemFS {
	return &MemFS{
		m: make(map[string][]byte),
	}
}

// DidOpen notifies the file system that a file was opened.
func (fs *MemFS) DidOpen(params *lsp.DidOpenTextDocumentParams) {
	fs.set(params.TextDocument.URI, []byte(params.TextDocument.Text))
}

// DidChange notifies the file system that a file was changed, and returns its
// new content.
func (fs *MemFS) DidChange(params *lsp.DidChangeTextDocumentParams) ([]byte, error) {
	content, found := fs.get(params.TextDocument.URI)
	if !found {
		return nil, errors.Errorf("received textDocument/didChange for unknown file %q", params.TextDocument.URI)
	}

	content, err := applyContentChanges(params.TextDocument.URI, content, params.ContentChanges)
	if err != nil {
		return nil, err
	}

	fs.set(params.TextDocument.URI, content)
	return content, nil
}

func applyContentChanges(uri lsp.DocumentURI, content []byte, changes []lsp.TextDocumentContentChangeEvent) ([]byte, error) {
	for _, change := range changes {
		if change.Range == nil && change.RangeLength == 0 {
			content = []byte(change.Text) // new full content
			continue
		}
		start, err := offsetForPosition(content, change.Range.Start)
		if err != nil {
			return nil, errors.Wrapf(err, "received textDocument/didChange for invalid position %v on %q", change.Range.Start, uri)
		}

		end, err := offsetForPosition(content, change.Range.End)
		if err != nil {
			return nil, errors.Wrapf(err, "received textDocument/didChange for invalid position %v on %q", change.Range.End, uri)
		}
		if start < 0 || end > len(content) || start > end {
			return nil, errors.Errorf("received textDocument/didChange for out of range position %v on %q", change.Range, uri)
		}
		content = slices.Concat(content[:start], []byte(change.Text), content[end:])
	}
	return content, nil
}

// DidClose notifies the file system that a file was closed.
func (fs *MemFS) DidClose(params *lsp.DidCloseTextDocumentParams) {
	fs.del(params.TextDocument.URI)
}

func (fs *MemFS) set(uri lsp.DocumentURI, content []byte) {
	path := uriToMemFSPath(uri)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.m[path] = content
}

func (fs *MemFS) del(uri lsp.DocumentURI) {
	path := uriToMemFSPath(uri)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	delete(fs.m, path)
}

func (fs *MemFS) get(uri lsp.DocumentURI) ([]byte, bool) {
	path := uriToMemFSPath(uri)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	content, found := fs.m[path]
	return content, found
}

func uriToMemFSPath(uri lsp.DocumentURI) string {
	if !IsURI(uri) {
		return string(uri)
	}
	path := strings.TrimPrefix(string(uri), "file://")
	if u, err := url.Parse(string(uri)); err == nil {
		path = u.Path
	}
	return strings.TrimPrefix(path, "/")
}

// isFileSystemRequest returns if this is an LSP method whose sole
// purpose is modifying the contents of the overlay file system.
func isFileSystemRequest(method string) bool {
	switch Method(method) {
	case LSPMethodTextDocumentDidOpen, LSPMethodTextDocumentDidChange, LSPMethodTextDocumentDidClose, LSPMethodTextDocumentDidSave:
		return true
	default:
		return false
	}
}

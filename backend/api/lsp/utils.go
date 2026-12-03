package lsp

import (
	"bytes"
	"strings"
	"unicode/utf8"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/pkg/errors"
)

// IsURI returns true if the given URI is a file:// URI.
func IsURI(uri lsp.DocumentURI) bool {
	return strings.HasPrefix(string(uri), "file://")
}

// offsetForPosition converts a protocol (UTF-16) position to a byte offset. content is utf8 encoded sequence.
func offsetForPosition(content []byte, p lsp.Position) (int, error) {
	offset := 0
	for line := range p.Line {
		newline := bytes.IndexByte(content[offset:], '\n')
		if newline < 0 {
			return 0, errors.Errorf("line number %d out of range [0, %d)", p.Line, line+1)
		}
		offset += newline + 1
	}

	for col16 := 0; col16 < int(p.Character); col16++ {
		r, sz := utf8.DecodeRune(content[offset:])
		if sz == 0 {
			return 0, errors.Errorf("column is beyond end of file")
		}
		if r == '\n' {
			return 0, errors.Errorf("column is beyond end of line")
		}
		if sz == 1 && r == utf8.RuneError {
			return 0, errors.Errorf("mem buffer contains invalid UTF-8 text")
		}
		if r > 0xFFFF {
			// The rune is a pair of UTF-16 code units, and a position between
			// them stays before it.
			col16++
			if col16 == int(p.Character) {
				break
			}
		}
		offset += sz
	}
	return offset, nil
}

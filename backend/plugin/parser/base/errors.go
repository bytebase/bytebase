package base

import (
	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// SyntaxError is a syntax error.
type SyntaxError struct {
	Position   *storepb.Position
	Message    string
	RawMessage string
}

// Error returns the error message.
func (e *SyntaxError) Error() string {
	return e.Message
}

// ResourceNotFoundError reports a database object missing from the synced metadata.
type ResourceNotFoundError = omnianalysis.ResourceNotFoundError

// TypeNotSupportedError reports a SQL construct whose lineage is not modeled,
// such as a table-valued function used as a table source.
type TypeNotSupportedError = omnianalysis.TypeNotSupportedError

// FunctionNotSupportedError reports a user function whose body cannot be
// analyzed for column lineage.
type FunctionNotSupportedError = omnianalysis.FunctionNotSupportedError

package base

import (
	omnianalysis "github.com/bytebase/omni/analysis"
)

// SyntaxError is a statement the engine rejects, positioned in the script.
type SyntaxError = omnianalysis.SyntaxError

// ResourceNotFoundError reports a database object missing from the synced metadata.
type ResourceNotFoundError = omnianalysis.ResourceNotFoundError

// TypeNotSupportedError reports a SQL construct whose lineage is not modeled,
// such as a table-valued function used as a table source.
type TypeNotSupportedError = omnianalysis.TypeNotSupportedError

// FunctionNotSupportedError reports a user function whose body cannot be
// analyzed for column lineage.
type FunctionNotSupportedError = omnianalysis.FunctionNotSupportedError

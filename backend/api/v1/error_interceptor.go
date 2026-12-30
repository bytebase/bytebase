package v1

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/stacktrace"
)

// ErrorInterceptor decides what a failed call sends to its caller, and turns a
// panic into a failed call. It must be the outermost interceptor.
//
// Connect sends the response headers and trailers a handler set even when the call fails, so
// they are dropped here: a sign-in that fails after setting its session cookies
// must not deliver them.
func ErrorInterceptor(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = panicError(spec, p)
			}
			if err == nil {
				return
			}
			if info, ok := connect.CallInfoForServerContext(ctx); ok {
				for _, header := range []*connect.Header{info.ResponseHeader(), info.ResponseTrailer()} {
					for key := range header.All() {
						header.Delete(key)
					}
				}
				var failure *connectionFailure
				if errors.As(err, &failure) {
					info.ResponseHeader().Set(connectionCategoryHeader, failure.category)
				}
				var partly *partlyDoneError
				if errors.As(err, &partly) {
					info.ResponseHeader().Set(auth.MCPPartlyDoneHeader, partly.done)
				}
				var notRun *notRunError
				if errors.As(err, &notRun) {
					info.ResponseHeader().Set(auth.MCPNotRunHeader, "true")
				}
			}
			err = withWireMessage(err)
		}()
		return next(ctx, spec, stream)
	}
}

// panicError logs the panic p of a call and returns the error the caller gets.
func panicError(spec connect.Spec, p any) error {
	// net/http compares ErrAbortHandler with ==, so this does too.
	if p == http.ErrAbortHandler {
		panic(p)
	}
	stack := stacktrace.TakeStacktrace(20 /* n */, 3 /* skip */)
	// keep a multiline stack
	slog.Error("v1 server panic error", "method", spec.Procedure, log.BBError(errors.Errorf("error: %v\n%s", p, stack)))
	return connect.NewError(connect.CodeInternal, "internal error")
}

// withWireMessage gives an error with no Connect code one, because Connect
// sends no message for it otherwise.
func withWireMessage(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) && connectErr != nil {
		return err
	}
	code := connect.CodeUnknown
	switch {
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	default:
	}
	return connect.NewError(code, err.Error()).WithCause(err)
}

// currentProcedure returns the procedure of the call being served, or "" when
// ctx carries none.
func currentProcedure(ctx context.Context) string {
	return serverCallInfo(ctx).Spec.Procedure
}

// serverCallInfo returns the metadata of the call being served. It is empty,
// never nil, when ctx did not come through [connect.Server]: the header methods
// of a nil CallInfo return pointers that panic when read.
func serverCallInfo(ctx context.Context) *connect.CallInfo {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return &connect.CallInfo{}
	}
	return info
}

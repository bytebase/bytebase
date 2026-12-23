package v1

import (
	"context"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/stacktrace"
)

// ErrorInterceptor decides what a failed call sends to its caller, and turns a
// panic into a failed call. It must be the outermost interceptor.
//
// Connect sends the response headers a handler set even when the call fails, so
// they are dropped here: a sign-in that fails after setting its session cookies
// must not deliver them.
func ErrorInterceptor(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) (err error) {
		defer func() {
			if p := recover(); p != nil {
				// net/http compares ErrAbortHandler with ==, so this does too.
				if p == http.ErrAbortHandler {
					panic(p)
				}
				stack := stacktrace.TakeStacktrace(20 /* n */, 2 /* skip */)
				// keep a multiline stack
				slog.Error("v1 server panic error", "method", spec.Procedure, log.BBError(errors.Errorf("error: %v\n%s", p, stack)))
				err = connect.NewError(connect.CodeInternal, "internal error")
			}
			if err == nil {
				return
			}
			if info, ok := connect.CallInfoForServerContext(ctx); ok {
				header := info.ResponseHeader()
				for key := range header.All() {
					header.Delete(key)
				}
				var failure *connectionFailure
				if errors.As(err, &failure) {
					header.Set(connectionCategoryHeader, failure.category)
				}
			}
			err = withWireMessage(err)
		}()
		return next(ctx, spec, stream)
	}
}

// withWireMessage gives an error with no Connect code one, because Connect
// sends no message for it otherwise.
func withWireMessage(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return err
	}
	code := connect.CodeUnknown
	switch {
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	default:
	}
	return connect.NewError(code, err.Error()).WithCause(err)
}

// currentProcedure returns the procedure of the call being served, or "" when
// ctx carries none.
func currentProcedure(ctx context.Context) string {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return ""
	}
	return info.Spec.Procedure
}

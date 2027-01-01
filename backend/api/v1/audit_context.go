package v1

import (
	"context"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/bytebase/bytebase/backend/common"
)

type auditContextKey int

const (
	serviceDataKey auditContextKey = iota
	auditWorkspaceIDKey
	handlerReachedKey
)

func withSetServiceData(ctx context.Context, setServiceData func(a *anypb.Any)) context.Context {
	return context.WithValue(ctx, serviceDataKey, setServiceData)
}

func getSetServiceDataFromContext(ctx context.Context) (func(a *anypb.Any), bool) {
	setServiceData, ok := ctx.Value(serviceDataKey).(func(*anypb.Any))
	return setServiceData, ok
}

// withSetAuditWorkspaceID registers a callback handlers can use to tell the
// audit interceptor which workspace a request should be audited against. This
// is needed for methods that run with allow_without_credential=true (e.g.
// Login/Signup/ExchangeToken): the workspace is unknown when the interceptor
// chain starts, but the handler learns it before returning.
func withSetAuditWorkspaceID(ctx context.Context, setAuditWorkspaceID func(workspaceID string)) context.Context {
	return context.WithValue(ctx, auditWorkspaceIDKey, setAuditWorkspaceID)
}

// setAuditWorkspaceID records the workspace that the current request should be
// audited against, if the audit interceptor registered a setter on the context.
// Safe to call even when auditing is disabled for the current method.
func setAuditWorkspaceID(ctx context.Context, workspaceID string) {
	if workspaceID == "" {
		return
	}
	setter, ok := ctx.Value(auditWorkspaceIDKey).(func(string))
	if !ok {
		return
	}
	setter(workspaceID)
}

// permissionDeniedError is the refusal a handler answers with when its own
// permission check turns the caller away. It marks the request, so the audit
// interceptor streams the refusal and stamps it WARNING. A license gate, a
// workflow state or an ownership rule answers connect.NewError directly: none
// of them is a verdict about a permission the caller holds.
func permissionDeniedError(ctx context.Context, err error) *connect.Error {
	common.SetPermissionDenied(ctx)
	return connect.NewError(connect.CodePermissionDenied, err.Error()).WithCause(err)
}

// withSetHandlerReached registers a callback the ACL interceptor uses to report
// that it admitted the request to its handler. One registered before still gets
// the report too.
func withSetHandlerReached(ctx context.Context, setHandlerReached func(bool)) context.Context {
	outer, ok := ctx.Value(handlerReachedKey).(func(bool))
	if !ok {
		return context.WithValue(ctx, handlerReachedKey, setHandlerReached)
	}
	return context.WithValue(ctx, handlerReachedKey, func(reached bool) {
		outer(reached)
		setHandlerReached(reached)
	})
}

// setHandlerReached reports whether the current request passed every interceptor
// check and is about to run its handler. The audit interceptor stores a row
// only for such a call.
func setHandlerReached(ctx context.Context, reached bool) {
	if setter, ok := ctx.Value(handlerReachedKey).(func(bool)); ok {
		setter(reached)
	}
}

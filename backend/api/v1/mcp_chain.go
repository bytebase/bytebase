package v1

import (
	"context"

	"connectrpc.com/connect/v2"
	"connectrpc.com/validate"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/store"
)

// NewInternalMCPInterceptors returns every interceptor of the internal MCP chain,
// the first one outermost. The server and the tests of the MCP tools both take
// the chain from here, so a test sees what a tool is really answered.
//
// The order is the public chain's plus the MCP ceiling gate and the project
// limit, which sit inside audit, so their refusals are streamed like ACL's,
// and outside ACL, because they refuse whatever the caller's RBAC would have
// allowed. The limit reads the setting the gate stamps. The confirmation is
// innermost: its form shows stored values, so only a caller who may make the
// change gets one.
func NewInternalMCPInterceptors(stores *store.Store, secret string, licenseService *enterprise.LicenseService, iamManager *iam.Manager, profile *config.Profile, sampleManager sample.Manager) []connect.ServerInterceptor {
	return []connect.ServerInterceptor{
		ErrorInterceptor,
		markNotRun,
		auth.NewInternalMCPAuthInterceptor(stores, secret, profile).Intercept,
		NewAuditInterceptor(stores, secret, profile).Intercept,
		validate.NewServerInterceptor(),
		NewInternalMCPGateInterceptor(stores),
		newMCPProjectLimitInterceptor(stores),
		NewACLInterceptor(stores, secret, iamManager, profile).Intercept,
		newMCPConfirmInterceptor(stores, licenseService, iamManager, profile, sampleManager),
	}
}

// notRunError is an error that stopped a request before its handler, so nothing
// was saved. [ErrorInterceptor] sends that as a header.
type notRunError struct {
	error
}

func (e *notRunError) Unwrap() error {
	return e.error
}

// markNotRun marks every error of a request that did not reach its handler,
// whichever interceptor it came from.
func markNotRun(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) (err error) {
		reached := false
		defer func() {
			if reached {
				return
			}
			if p := recover(); p != nil {
				err = panicError(spec, p)
			}
			if err != nil {
				err = &notRunError{err}
			}
		}()
		return next(withSetHandlerReached(ctx, func(r bool) { reached = r }), spec, stream)
	}
}

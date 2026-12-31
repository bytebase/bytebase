//nolint:revive
package common

import (
	"context"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// ContextKey is the key type of context value.
type ContextKey int

const (
	// UserContextKey is the key name used to store user message in the context.
	UserContextKey ContextKey = iota
	AuthContextKey
	WorkspaceIDContextKey
	permissionDeniedContextKey
)

// WithSetPermissionDenied registers a callback that SetPermissionDenied calls.
// The audit interceptor registers it, because a value a check puts on the
// context cannot travel back out of the call that made it.
func WithSetPermissionDenied(ctx context.Context, setPermissionDenied func()) context.Context {
	return context.WithValue(ctx, permissionDeniedContextKey, setPermissionDenied)
}

// SetPermissionDenied reports that a permission check refused the current
// request, so the audit interceptor stamps it WARNING. Mark only a verdict about
// the caller's permission, not an outage, a license gate, a workflow state or an
// ownership rule.
func SetPermissionDenied(ctx context.Context) {
	if setter, ok := ctx.Value(permissionDeniedContextKey).(func()); ok {
		setter()
	}
}

// GetWorkspaceIDFromContext returns the workspace ID from the request context.
func GetWorkspaceIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(WorkspaceIDContextKey).(string); ok {
		return v
	}
	return ""
}

type AuthMethod int

const (
	AuthMethodUnspecified AuthMethod = iota
	AuthMethodIAM
	AuthMethodCustom
)

// ResourceType indicates whether a resource is workspace-scoped or project-scoped.
type ResourceType int

const (
	ResourceTypeWorkspace ResourceType = iota
	ResourceTypeProject
)

// Resource represents a resource extracted from an API request for authorization and audit.
type Resource struct {
	Type ResourceType
	// ID is the resource identifier:
	// - For workspace: the workspace resource ID
	// - For project: the project resource ID
	ID string
}

// DelegatedGrant is the OAuth2 grant state of the delegated MCP credential a
// request arrived with on the internal MCP transport. It is grant identity,
// not authorization state: roles and membership are re-resolved live per
// request. The MCP gate holds a request to the narrower of the workspace's mode
// and Scope (auth.RefuseMCPMethodByCeiling).
//
// Scope and Resource are the grant's STORED values, copied verbatim from the
// verified credential, and their empty states are load-bearing:
//
//   - Scope and Resource both empty: a genuinely pre-grant legacy session — a
//     plain web-session token at /mcp, or an OAuth2 token from before grants
//     recorded scope and resource.
//   - Scope empty, Resource present: a grant that recorded no scope. Two
//     indistinguishable origins: a client that omitted `scope` at consent — a
//     permanent, steady-state population — or, transiently, a token minted by
//     a PR-3-era replica during a rolling upgrade, whose grant DID record a
//     consented scope that the claim predates. Such a grant follows the
//     workspace's mode: resolving it most restrictively would turn every
//     existing connection read-only on upgrade.
//
// No store lookup recovers a missing scope, deliberately: the steady-state
// population has nothing to recover (the grant stored none), and the transient
// one self-drains within an access-token lifetime and its refresh-token row
// is keyed by a (client_id, token_hash) the credential does not carry.
type DelegatedGrant struct {
	// Scope is the consented permission-set name (e.g. "mcp:read-only");
	// empty in the two states above.
	Scope string
	// Resource is the grant's stored MCP resource URI.
	Resource string
	// Projects are the IDs of the projects picked at consent. Nil when the person
	// did not limit the connection, which then follows the workspace; empty
	// reaches no project.
	Projects []string
	// ClientID is the OAuth2 client the grant was consented to.
	ClientID string
	// CorrelationID identifies the delegation this request rode in on. It is
	// minted at the /mcp boundary and session-scoped in practice: tool
	// handlers run on their session's initialize-time identity.
	CorrelationID string
}

// FederatedIdentity is the issuer and subject of the verified OIDC token a
// workload identity token was exchanged for.
type FederatedIdentity struct {
	Issuer  string
	Subject string
}

type AuthContext struct {
	Audit                  bool
	AllowWithoutCredential bool
	CredentialType         v1pb.CredentialType
	Permission             string
	AuthMethod             AuthMethod
	// MCPMethodClass is the method's bytebase.v1.mcp_method_class annotation.
	// The effective authorization of an MCP session is this classification
	// intersected with the caller's own RBAC — it only ever narrows. The MCP
	// gate enforces every value: READ and WRITE are the serving classes the
	// workspace ceiling selects between, EXCLUDED and FORBIDDEN are served by
	// no ceiling, and UNSPECIFIED means "not yet classified" rather than
	// "safe", so it is refused too.
	MCPMethodClass v1pb.MCPMethodClass
	// MCPDenialReason is the method's bytebase.v1.mcp_denial_reason
	// annotation: which mechanism or scope decision refuses it, so the denial
	// can say why. Meaningful only when MCPMethodClass is FORBIDDEN or
	// EXCLUDED, and UNSPECIFIED costs wording rather than enforcement — the
	// class is what denies.
	MCPDenialReason v1pb.MCPDenialReason
	Resources       []*Resource
	// DelegatedGrant carries the grant state of the delegated MCP credential
	// on internal-chain requests; nil on the public chain. Presence, not any
	// field value, marks a request as MCP-originated.
	DelegatedGrant *DelegatedGrant
	// FederatedIdentity is the external workload behind a workload identity;
	// nil for every other caller. It is written to the audit row and never
	// read for authorization.
	FederatedIdentity *FederatedIdentity
}

func GetAuthContextFromContext(ctx context.Context) (*AuthContext, bool) {
	authCtx, ok := ctx.Value(AuthContextKey).(*AuthContext)
	return authCtx, ok
}

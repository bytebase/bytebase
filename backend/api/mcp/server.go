// Package mcp provides an MCP (Model Context Protocol) server for Bytebase.
package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/audit"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/review"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// Server is the MCP server for Bytebase.
type Server struct {
	mcpServer    *mcp.Server
	httpHandler  http.Handler
	store        serverStore
	profile      *config.Profile
	secret       string
	openAPIIndex *OpenAPIIndex

	// internalClient carries tool API calls to the internal handler chain over
	// the private in-memory transport, authenticated by the delegated
	// credential minted in authMiddleware.
	internalClient *http.Client

	revokedAccessTokens sync.Map // map[string]struct{}

	// findUnapprovableStep needs the concrete store, which serverStore hides,
	// so NewServer binds it and tests replace it.
	findUnapprovableStep func(ctx context.Context, workspace, issueName string) (*review.UnapprovableStep, error)

	// accessGrantedAtOnce says when an access request needs no approver, or is
	// empty when every one does.
	accessGrantedAtOnce func(ctx context.Context, workspace string) (string, error)

	// roleDataChanges is iam.Manager.DataChangeWarning for one role. It needs the
	// concrete store, so NewServer binds it and tests replace it.
	roleDataChanges func(ctx context.Context, workspace, role, condition string) (string, error)

	// maskingSkipsUnactivated reports whether the plan has masking but
	// LicenseService.IsFeatureEnabledForInstance would refuse it to an instance
	// that is not activated. It needs the license service, which
	// newServerWithStore does not take, so NewServer binds it and tests replace it.
	maskingSkipsUnactivated func(ctx context.Context, workspace string) bool

	// checkFeature is LicenseService.IsFeatureEnabled, the check the handlers
	// make, so a tool refuses an unlicensed write with the handler's sentence.
	// NewServer binds it and tests replace it.
	checkFeature func(ctx context.Context, workspace string, feature v1pb.PlanFeature) error

	// checkProjectLimit is the internal chain's check of a request against the
	// projects MCP may reach. It needs the concrete store, so NewServer takes
	// it and tests replace it.
	checkProjectLimit ProjectLimitCheck

	// planCheckPollBudgetOverride lets tests shorten the plan-check poll budget.
	// Zero means use the default (planCheckPollBudget).
	planCheckPollBudgetOverride time.Duration

	// internalAPITimeoutOverride lets tests shorten the bound on one internal
	// API call. Zero means use the default (internalAPITimeout).
	internalAPITimeoutOverride time.Duration

	// timeouts are what the /mcp handler and its form middleware were built
	// with, kept so a test can check the production values.
	timeouts sessionTimeouts
}

type serverStore interface {
	GetWorkspaceID(context.Context) (string, error)
	GetWorkspaceProfileSetting(context.Context, string) (*storepb.WorkspaceProfileSetting, error)
	GetMCPSettings(context.Context, string) (*storepb.MCPSetting, error)
	DeleteOAuth2RefreshTokensByUserAndClient(context.Context, string, string) error
	WebSessionActive(ctx context.Context, sessionID, workspaceID string) (bool, error)
	// CreateAuditLog records the connection denials this package emits itself.
	// They happen in echo middleware, outside both connect chains, so the audit
	// interceptor never sees them.
	CreateAuditLog(context.Context, string, *storepb.AuditLog) error
}

// ProjectLimitCheck refuses, with PermissionDenied, a request to procedure that
// reaches past the projects settings allow MCP, or past grantProjects when it is
// not nil.
type ProjectLimitCheck func(ctx context.Context, workspace string, settings *storepb.MCPSetting, grantProjects []string, procedure string, request proto.Message) error

// NewServer creates a new MCP server. internalAPI is the internal API handler
// chain tool calls dispatch to in memory; it is never bound to a listener.
// It takes the concrete store; tests reach newServerWithStore with a fake.
//
// The nil check is not redundant with the typed parameter. A nil *store.Store
// assigned to the serverStore interface field produces a NON-nil interface
// holding a nil pointer, which no later nil test catches, so without this the
// failure moves from a returned error here to a nil-receiver panic on the first
// ceiling read inside authMiddleware.
func NewServer(stores *store.Store, profile *config.Profile, secret string, internalAPI http.Handler, licenses *enterprise.LicenseService, checkProjectLimit ProjectLimitCheck) (*Server, error) {
	if stores == nil {
		return nil, errors.New("store is required")
	}
	s, err := newServerWithStore(stores, profile, secret, internalAPI)
	if err != nil {
		return nil, err
	}
	s.findUnapprovableStep = func(ctx context.Context, workspace, issueName string) (*review.UnapprovableStep, error) {
		return review.FindUnapprovableStep(ctx, stores, workspace, issueName)
	}
	s.accessGrantedAtOnce = func(ctx context.Context, workspace string) (string, error) {
		setting, err := stores.GetWorkspaceApprovalSetting(ctx, workspace)
		if err != nil {
			return "", err
		}
		return review.CoverageOf(setting.GetRules(), storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS).GrantedAtOnce("Access requests"), nil
	}
	roles := iam.NewManager(stores, profile.SaaS)
	s.roleDataChanges = func(ctx context.Context, workspace, role, condition string) (string, error) {
		return roles.DataChangeWarning(ctx, workspace, &iam.RoleGrant{Role: role, Condition: condition})
	}
	s.maskingSkipsUnactivated = maskingSkipsUnactivatedUnder(licenses)
	s.checkFeature = licenses.IsFeatureEnabled
	s.checkProjectLimit = checkProjectLimit
	return s, nil
}

// instanceLicense is what the instance entry reads of a workspace's license.
type instanceLicense interface {
	IsFeatureEnabled(ctx context.Context, workspaceID string, f v1pb.PlanFeature) error
	IsUnifiedInstanceLicense(ctx context.Context, workspaceID string) bool
}

func maskingSkipsUnactivatedUnder(licenses instanceLicense) func(ctx context.Context, workspace string) bool {
	return func(ctx context.Context, workspace string) bool {
		return licenses.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING) == nil &&
			!licenses.IsUnifiedInstanceLicense(ctx, workspace)
	}
}

// sessionTimeouts are how long a session may sit idle and how long a tool call
// waits for a form's answer.
type sessionTimeouts struct {
	idle       time.Duration
	formAnswer time.Duration
}

func newServerWithStore(stores serverStore, profile *config.Profile, secret string, internalAPI http.Handler) (*Server, error) {
	return newServerWithTimeouts(stores, profile, secret, internalAPI, sessionTimeouts{idle: mcpSessionIdleTimeout, formAnswer: formAnswerTimeout})
}

// newServerWithTimeouts builds the server with the given session timeouts, so
// tests can shorten them without leaving the production construction.
func newServerWithTimeouts(stores serverStore, profile *config.Profile, secret string, internalAPI http.Handler, timeouts sessionTimeouts) (*Server, error) {
	mcpServer := mcp.NewServer(&mcp.Implementation{
		Name:    "bytebase",
		Version: profile.Version,
	}, &mcp.ServerOptions{Instructions: serverInstructions})

	// Load OpenAPI index for API discovery and execution (embedded)
	openAPIIndex, err := NewOpenAPIIndex()
	if err != nil {
		return nil, errors.Wrap(err, "failed to load OpenAPI spec")
	}

	s := &Server{
		mcpServer:       mcpServer,
		store:           stores,
		profile:         profile,
		secret:          secret,
		openAPIIndex:    openAPIIndex,
		internalClient:  newInternalAPIClient(internalAPI),
		roleDataChanges: func(context.Context, string, string, string) (string, error) { return "", nil },
		// Until NewServer binds the license, the form warns whenever an
		// instance is not activated.
		maskingSkipsUnactivated: func(context.Context, string) bool { return true },
		// Until then the handlers alone check the license.
		checkFeature: func(context.Context, string, v1pb.PlanFeature) error { return nil },
		checkProjectLimit: func(context.Context, string, *storepb.MCPSetting, []string, string, proto.Message) error {
			return nil
		},
		timeouts: timeouts,
	}
	s.registerTools()

	// Create HTTP handler for streamable HTTP transport.
	//
	// DisableLocalhostProtection turns off the SDK's DNS-rebinding check
	// (auto-enabled since go-sdk v1.4.0). That check rejects requests that
	// arrive over a loopback connection while carrying a non-loopback Host
	// header. Behind a same-host reverse proxy (proxy_pass http://127.0.0.1),
	// Bytebase accepts a loopback connection while the proxy preserves the
	// public Host, so the check fires on legitimate traffic and returns
	// "403 Forbidden: invalid Host header" (BYT-9693). It is safe to disable:
	// /mcp is gated by mandatory OAuth bearer-token auth (authMiddleware), so
	// the token — not network position — is the security boundary, and the
	// rebinding threat targets unauthenticated, browser-reached localhost
	// servers, which Bytebase is not.
	//
	// maxMCPRequestBodyBytes bounds the JSON-RPC envelope, which makes it the
	// ceiling on a migration statement. It is written out rather than aliased to
	// the SDK's default so it survives a change to that default: past
	// common.MaxSheetCheckSize (2 MiB) SQL review and plan checks skip and prior
	// backup refuses, and base64 inflates that by 4/3, so 4 MiB clears the
	// largest statement worth admitting.
	//
	// Tripping it costs the session, not just the call: the transport answers a
	// bare 413, which the SDK client does not count as transient, so it fails the
	// connection and every later call on it.
	//
	// DEFER: no tool-level statement cap, so an oversized body is refused by the
	// transport with no code, size or remedy; upgrade when a caller reports it,
	// or when a multi-file CreateRelease needs more than the cap.
	//
	// SessionTimeout closes a session once it has gone that long with no POST
	// in flight. A GET, new or held open, does not reset the clock. The MCP spec
	// only says clients SHOULD send DELETE, so a client may leave without one.
	// Each session it leaves holds a goroutine and its state, and with a zero
	// timeout the SDK keeps them until the process exits (BYT-10375). The
	// abandoned sessions held at once are about the abandonment rate times this
	// timeout. A client that returns after expiry gets 404 and must initialize
	// again, as the spec requires.
	//
	// The session closes only once its in-flight calls return. Until then the
	// SDK keeps it, and a call that arrives gets 200 and an empty stream, not
	// the 404.
	streamable := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return s.mcpServer
	}, &mcp.StreamableHTTPOptions{
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        maxMCPRequestBodyBytes,
		SessionTimeout:             timeouts.idle,
	})

	// Refresh per-request metadata that would otherwise be frozen at session
	// start. The SDK runs tool handlers on the initialize request's context, but
	// hands each JSON-RPC request's own HTTP headers to receiving middleware, so
	// this is where a long-lived session picks up where its current request came
	// from. Identity stays pinned to the session (see below), which is what
	// makes trusting the live address safe: it cannot belong to another
	// principal.
	mcpServer.AddReceivingMiddleware(negotiateLegacyProtocol)
	mcpServer.AddReceivingMiddleware(liveRequestMetadata)
	mcpServer.AddReceivingMiddleware(nameSignedInAccount)
	mcpServer.AddReceivingMiddleware(askInChatWithoutForm)
	mcpServer.AddSendingMiddleware(expireUnansweredForms(timeouts.formAnswer))

	// Pin each session to the identity it was opened with. The SDK captures
	// TokenInfo.UserID when a session is created and rejects later requests
	// carrying a different one, but only when a TokenInfo reaches it — and the
	// context key is settable solely through this middleware. Without it the
	// check is inert, and since tool handlers run on the initialize request's
	// context, a substituted-but-valid bearer would be admitted while the tool
	// executed under the session's original identity.
	s.httpHandler = observeTransportErrors(
		mcpauth.RequireBearerToken(s.verifySessionBinding, nil)(refuseSessionlessProtocol(streamable)),
	)

	return s, nil
}

// sessionlessProtocolVersion is the first MCP revision the SDK serves only on a
// stateless transport. This one is stateful and cannot become stateless: a
// stateless transport gives every request its own session carrying no client
// capabilities, which breaks elicitation for every older client.
const (
	sessionlessProtocolVersion = "2026-07-28"

	// legacyProtocolCeiling is what the SDK answers an initialize handshake
	// with, whatever the client asks for: negotiatedVersion caps there because
	// the newer revision is negotiated through server/discover instead.
	legacyProtocolCeiling = "2025-11-25"

	// maxMCPRequestBodyBytes is documented at the handler that applies it.
	maxMCPRequestBodyBytes = 4 << 20

	// mcpSessionIdleTimeout is documented at the handler that applies it.
	mcpSessionIdleTimeout = time.Hour

	// formAnswerTimeout bounds the wait for a form's answer. It is longer than
	// confirmationLifetime, so a confirmation accepted after that still reaches
	// the tool, which reports it stale, instead of failing with the SDK's raw
	// error. It must stay below mcpSessionIdleTimeout, so that no wait for an
	// abandoned form is left to hold a closing session (see SessionTimeout at
	// the handler).
	formAnswerTimeout = confirmationLifetime + time.Minute

	sessionHashPrefixLen = 8
)

// statusRecorder records the HTTP status code written by a downstream handler
// while implementing Unwrap and Flush so SSE streaming and http.ResponseController
// keep working unchanged.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader && (code < 100 || code >= 200) {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.status = http.StatusOK
		r.wroteHeader = true
	}
	return r.ResponseWriter.Write(p)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) Flush() {
	if !r.wroteHeader {
		r.status = http.StatusOK
		r.wroteHeader = true
	}
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// hashPrefix returns up to the first 8 characters of the SHA-256 base64url hash
// of raw, or "" when raw is empty.
func hashPrefix(raw string) string {
	if raw == "" {
		return ""
	}
	hash := auth.HashToken(raw)
	if len(hash) <= sessionHashPrefixLen {
		return hash
	}
	return hash[:sessionHashPrefixLen]
}

// observeTransportErrors logs 4xx/5xx responses written directly by the MCP
// HTTP transport and bearer-binding wrapper (echo.WrapHandler returns nil, so
// Echo's request error logger does not see them).
func observeTransportErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		next.ServeHTTP(rec, r)

		if rec.status < http.StatusBadRequest {
			return
		}
		protocolVersion := r.Header.Get("MCP-Protocol-Version")
		// refuseSessionlessProtocol already logged this downgrade probe at debug level.
		if rec.status == http.StatusBadRequest && protocolVersion >= sessionlessProtocolVersion {
			return
		}

		ctx := r.Context()
		sessionID := r.Header.Get("Mcp-Session-Id")
		attrs := []slog.Attr{
			slog.String("method", r.Method),
			slog.Int("status", rec.status),
			slog.Bool("has_session_id", sessionID != ""),
		}
		if sessionID != "" {
			attrs = append(attrs, slog.String("session_hash", hashPrefix(sessionID)))
		}
		if clientID := getOAuth2ClientID(ctx); clientID != "" {
			attrs = append(attrs, slog.String("client_id", clientID))
		}
		if workspace := getWorkspaceID(ctx); workspace != "" {
			attrs = append(attrs, slog.String("workspace", workspace))
		}
		if principal := getUserEmail(ctx); principal != "" {
			attrs = append(attrs, slog.String("principal", principal))
		}
		if protocolVersion != "" {
			attrs = append(attrs, slog.String("protocol_version", protocolVersion))
		}
		if ua := r.UserAgent(); ua != "" {
			attrs = append(attrs, slog.String("user_agent", ua))
		}
		level := slog.LevelWarn
		if rec.status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		slog.LogAttrs(ctx, level, "MCP transport request failed", attrs...)
	})
}

// negotiateLegacyProtocol keeps a session's recorded revision equal to the one
// its handshake answered.
//
// The SDK records the revision the client ASKED for and answers with the one it
// negotiated, and for a client asking beyond legacyProtocolCeiling those differ.
// Everything downstream reads the record, so the SDK would treat such a client
// as multi round-trip capable and hand it an input-required result in place of
// the elicitation it agreed to, which it has no obligation to know how to
// retry. Rewriting the request to what was negotiated makes the two agree. The
// client sees the same initialize response either way.
//
// With refuseSessionlessProtocol covering the header, no session on this route
// records a revision this transport cannot serve.
func negotiateLegacyProtocol(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if params, ok := req.GetParams().(*mcp.InitializeParams); ok &&
			params.ProtocolVersion >= sessionlessProtocolVersion {
			params.ProtocolVersion = legacyProtocolCeiling
		}
		return next(ctx, method, req)
	}
}

// nameSignedInAccount opens the initialize instructions with the session's
// Bytebase account and workspace: clients also show the model other accounts,
// such as their own sign-in, and an agent that needs a workspace name should
// not have to guess one. It goes first, so a client that cuts long
// instructions keeps it.
func nameSignedInAccount(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		// The SDK refuses a second initialize on a session with a nil result,
		// and a panic here would end the process.
		if initialized, ok := result.(*mcp.InitializeResult); ok && initialized != nil {
			account := fmt.Sprintf(`In %s, this session acts as the Bytebase account %s, with its permissions. "You" in tool results means it, not another account such as the client's sign-in.`,
				common.FormatWorkspace(getWorkspaceID(ctx)), getUserEmail(ctx))
			initialized.Instructions = account + "\n\n" + initialized.Instructions
		}
		return result, err
	}
}

// askInChatWithoutForm ends the instructions of a session whose client declared
// no form with askInChatInstructions: query_database then runs a write, and a
// rollout its tasks, without asking the user (canShowConfirmation).
func askInChatWithoutForm(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		params, isInitialize := req.GetParams().(*mcp.InitializeParams)
		if initialized, ok := result.(*mcp.InitializeResult); ok && initialized != nil && isInitialize && !declaresFormElicitation(params) {
			initialized.Instructions += "\n\n" + askInChatInstructions
		}
		return result, err
	}
}

// expireUnansweredForms ends a tool call's wait for a form's answer after
// timeout. Both forms, a write confirmation and a database choice, reach the
// client as an elicitation the SDK sends through this middleware.
func expireUnansweredForms(timeout time.Duration) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if _, isElicitation := req.GetParams().(*mcp.ElicitParams); !isElicitation {
				return next(ctx, method, req)
			}
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			return next(ctx, method, req)
		}
	}
}

// refuseSessionlessProtocol rejects requests announcing that revision or newer.
//
// The SDK refuses it for every method but server/discover, and answers discover
// by opening a session: discover fills in InitializeParams, the field the
// cleanup checks before closing a session nobody adopted, while a session ID is
// returned only on an initialize response. The client never learns that ID and
// never deletes it, so each connect would strand one session until the idle
// timeout closes it. Clients fall back to the initialize handshake on any
// discover error, which is the path they take here anyway.
//
// DEFER: refuses the revision whole; upgrade when the transport can serve it.
func refuseSessionlessProtocol(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if version := r.Header.Get("MCP-Protocol-Version"); version >= sessionlessProtocolVersion {
			// Debug, not info: every go-sdk v1.7.0 client takes this branch once
			// per connect.
			slog.Debug("refused an MCP protocol revision this transport cannot serve",
				slog.String("version", version))
			http.Error(w, "Bad Request: unsupported protocol version", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// registerTools registers all MCP tools.
//
// The list is not filtered by the workspace's ceiling (BOT-89). It could be:
// the SDK re-reads its server-global tool registry on every tools/list, and
// receiving middleware can trim that result using the live request's headers,
// the way liveRequestMetadata already reads them. It is not, because a trimmed
// list enforces nothing the per-request ceiling check does not already enforce,
// and it would go stale in the client's hands the moment an admin changed the
// ceiling: the SDK can invalidate a tool list only server-wide, never for one
// session. Revisit if it grows per-session invalidation.
func (s *Server) registerTools() {
	s.registerSearchTool()
	s.registerCallTool()
	s.registerQueryTool()
	s.registerSchemaTool()
	s.registerGitOpsWorkflowTool()
	s.registerChangeTool()
	s.registerDecideIssueTool()
	s.registerSetJustInTimeAccessTool()
	s.registerAdministerWorkspaceTool()
	s.registerMaskingExemptionTools()
	s.registerRequestAccessGrantTool()
	s.registerReauthorizeTool()
}

// requiresUserInteraction marks a tool whose every call Claude Code shows its
// user in a permission prompt, even in auto and bypassPermissions modes and
// despite allow rules. In dontAsk mode, and through --permission-prompt-tool,
// Claude Code denies the call instead
// (https://code.claude.com/docs/en/mcp#require-approval-for-a-specific-tool).
// Other clients ignore the key.
func requiresUserInteraction() mcp.Meta {
	return mcp.Meta{"anthropic/requiresUserInteraction": true}
}

// serverInstructions route an agent to the right tool. A client may add them
// to the model's prompt for the whole session (MCP InitializeResult
// instructions). One server serves every workspace, and an admin can change a
// workspace's MCP access policy at any time, so they name no workspace and
// assume no mode, neither the workspace's nor the connection's.
const serverInstructions = `Bytebase governs access to databases and changes to them. Every call is also limited by the workspace's MCP access policy.

Choose the tool by task:
- Find a database: call_api(operationId="DatabaseService/SearchDatabases") lists the databases you can view.
- Read data: query_database. Before you write SQL for a database, read its schema with get_schema.
- Inspect a schema: get_schema.
- Change a database: propose_database_change, the easiest way into the governed workflow. It creates the plan and the issue and runs the plan checks; approval and rollout follow the project's policy. ` + singleDatabaseLimit + `
- Anything else: a tool whose description covers the task; failing that, search_api to find the operation and its request schema, then call_api.

When the MCP access policy and this connection both allow writes, query_database can also run DML and DDL, as far as the engine and the account's permissions allow; call_api refuses them. They take effect at once, without an issue or approval. Use propose_database_change for any change that should be reviewed, or when a write fails on a read-only data source.

When Bytebase refuses a call, the error states the reason and may name a next step, such as a tool to use.`

const askInChatInstructions = `This client cannot show Bytebase's confirmation form, so query_database writes and rollouts (createRollout, RolloutService/CreateRollout, RolloutService/BatchRunTasks) run without asking. First show the user the exact statement or plan and ask them to confirm.`

// authMiddleware validates OAuth2 bearer tokens for MCP requests.
//
// On 401, it emits an RFC 9728 / MCP-authorization-spec compliant
// WWW-Authenticate header pointing at the protected-resource-metadata URL.
// MCP clients (Claude Code, Cursor, etc.) use this header to bootstrap the
// OAuth flow without out-of-band configuration.
func (s *Server) authMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		// Extract Authorization header
		authHeader := c.Request().Header.Get("Authorization")
		if authHeader == "" {
			return s.unauthorized(c, slog.LevelDebug, "missing_authorization", "authorization required", mcpAuthIdentity{})
		}

		// Validate Bearer format
		parts := strings.Fields(authHeader)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			return s.unauthorized(c, slog.LevelWarn, "invalid_authorization_format", "authorization header format must be Bearer {token}", mcpAuthIdentity{})
		}
		tokenStr := parts[1]
		if _, revoked := s.revokedAccessTokens.Load(tokenStr); revoked {
			return s.unauthorized(c, slog.LevelWarn, "token_revoked", "token revoked", mcpAuthIdentity{})
		}

		// Parse and validate JWT
		claims := jwt.MapClaims{}
		token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Name {
				return nil, errors.New("invalid token signing method")
			}
			if kid, ok := t.Header["kid"].(string); ok && kid == "v1" {
				return []byte(s.secret), nil
			}
			return nil, errors.New("invalid token key id")
		})
		if err != nil {
			// Extract identity claims only after signature verification succeeded;
			// forged tokens must never populate log attribution fields.
			if errors.Is(err, jwt.ErrTokenExpired) && !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
				return s.unauthorized(c, slog.LevelInfo, "token_expired", "token expired", verifiedAuthIdentity(claims))
			}
			if strings.Contains(err.Error(), "expired") {
				return s.unauthorized(c, slog.LevelWarn, "invalid_token", "token expired", mcpAuthIdentity{})
			}
			return s.unauthorized(c, slog.LevelWarn, "invalid_token", "invalid token", mcpAuthIdentity{})
		}

		if !token.Valid {
			return s.unauthorized(c, slog.LevelWarn, "invalid_token", "invalid token", mcpAuthIdentity{})
		}

		identity, errMsg := extractTokenIdentity(claims)
		if errMsg != "" {
			return s.unauthorized(c, slog.LevelWarn, tokenIdentityRejectReason(errMsg), errMsg, verifiedAuthIdentity(claims))
		}
		sub, clientID, workspaceID, aud := identity.sub, identity.clientID, identity.workspaceID, identity.aud
		if audienceMatches(aud, auth.AccessTokenAudience) {
			if _, err := auth.AccessTokenExpiry(claims); err != nil {
				return s.unauthorized(c, slog.LevelInfo, "token_expired", "token expired", verifiedAuthIdentity(claims))
			}
			if sessionID, ok := claims["sid"].(string); ok && sessionID != "" {
				active, err := s.store.WebSessionActive(c.Request().Context(), sessionID, workspaceID)
				if err != nil {
					slog.Error("failed to check the browser session of a token at /mcp", log.BBError(err))
					return echo.NewHTTPError(http.StatusServiceUnavailable, "cannot verify session; retry shortly")
				}
				if !active {
					return s.unauthorized(c, slog.LevelInfo, "session_ended", "session has ended", verifiedAuthIdentity(claims))
				}
			}
		}
		allowed, err := s.audienceAllowed(c.Request().Context(), aud, workspaceID)
		if err != nil {
			// Infra failure reading the trusted config, not a verdict on the
			// token: a 401 here would tell a compliant client to discard a
			// perfectly good token mid-outage. 503 says retry instead.
			slog.Error("failed to resolve the MCP resource audience; cannot verify the token", log.BBError(err))
			return echo.NewHTTPError(http.StatusServiceUnavailable, "cannot verify token audience; retry shortly")
		}
		if !allowed {
			return s.unauthorized(c, slog.LevelWarn, "audience_mismatch", "invalid token: audience mismatch", mcpAuthIdentity{
				clientID:  clientID,
				workspace: workspaceID,
				principal: sub,
			})
		}

		// Establish the delegated identity that carries this request's principal
		// and grant state onto the private in-memory transport. The inbound
		// bearer stops at this boundary: internal API requests mint their own
		// credential from this identity and never see the bearer. Grant state is
		// copied verbatim from the inbound token — empty for legacy sessions
		// (common.DelegatedGrant documents the empty-state semantics). Identity only, no roles: downstream authorization
		// re-resolves live exactly as for a public request.
		//
		// Built before the ceiling is read so a refused request carries the same
		// provenance an admitted one does.
		delegated := auth.DelegatedMCPCredential{
			Principal:     sub,
			WorkspaceID:   workspaceID,
			ClientID:      clientID,
			CorrelationID: uuid.NewString(),
			Scope:         grantScope(claims),
			Resource:      grantResource(claims, aud),
			Projects:      auth.GrantProjectsFromClaims(claims),
		}

		// Enforce the workspace MCP capability ceiling before dispatching to any
		// tool. DISABLED rejects the connection outright; READ_ONLY admits it,
		// and what a read-only session may then do is decided per method by the
		// gate on the internal chain and per statement by the SQL clamp in
		// SQLService/Query. Read live so an admin change takes effect on the
		// next request without re-issuing tokens.
		if refusal := s.refuseByCeiling(c, delegated); refusal != nil {
			return refusal
		}

		// Store access token and workspace ID in request context for MCP tools.
		ctx := c.Request().Context()
		ctx = withAccessToken(ctx, tokenStr)
		ctx = withUserEmail(ctx, sub)
		ctx = withOAuth2ClientID(ctx, clientID)
		ctx = withWorkspaceID(ctx, workspaceID)
		ctx = withDelegatedIdentity(ctx, delegated)
		// Normalize the resolved address onto the request so the per-request
		// path sees it too: receiving middleware gets each request's headers,
		// but never its peer address.
		resolvedIP := audit.CallerIP(c.Request())
		c.Request().Header.Set(audit.HeaderRealIP, resolvedIP)
		ctx = withCallerIP(ctx, resolvedIP)
		ctx = withSessionBinding(ctx, sessionBinding{
			fingerprint: sessionFingerprint(delegated),
			expiry:      bearerExpiry(claims),
		})
		c.SetRequest(c.Request().WithContext(ctx))

		return next(c)
	}
}

// mcpResourcePath is the path of the MCP endpoint. Appended to the trusted
// external URL it forms the canonical MCP resource URI — the audience every
// OAuth2 access token is minted with since P1a PR 3 (mirrors the constant of
// the same name in the oauth2 package, which stores that URI on the grant).
const mcpResourcePath = "/mcp"

// RegisterRoutes registers the MCP server routes with Echo.
func (s *Server) RegisterRoutes(e *echo.Echo) {
	// MCP Streamable HTTP endpoint with authentication
	e.Any(mcpResourcePath, echo.WrapHandler(s.httpHandler), s.authMiddleware)
}

// audienceAllowed reports whether a bearer token's audience admits it to /mcp.
//
// The durable rule is a single audience: the canonical MCP resource URI derived
// from the trusted live config (never from request headers). Tokens are minted
// from the grant's stored resource, so rotating the external URL makes them
// mismatch here — a clean 401 at use time that drives the client to
// re-authorize, by design (grants must not silently rebind to a URL the user
// never consented to).
//
// Legacy bb.oauth2.access tokens are admitted while their own exp claim keeps
// them alive — deliberately with no clock gate. This release never mints that
// audience, but replicas running the previous release keep minting it until
// they leave service (the grant gates only constrain new-code replicas), so
// any process-local window races a rolling deploy: it can close before the
// last old-replica mint expires, 401-ing valid tokens depending on which
// replica serves the request. Keying on token expiry instead gives the exact
// bound: legacy acceptance drains no later than one access-token lifetime
// after the last legacy-capable replica leaves service. Remove the acceptance
// entirely in a later release, once no supported mixed-version deployment can
// still mint the audience.
//
// Plain bb.user.access session tokens pasted into MCP clients manually are
// admitted for now — see the acceptance branch in decideAudience for the
// retirement gating.
//
// If no trusted external URL is configured, there is no expected audience and
// resource-bound tokens fail closed; after the window such a deployment
// rejects everything at /mcp until the external URL is set, matching the PR 2
// rule that MCP OAuth requires a configured external URL. A transient failure
// reading the config is different: it returns an error rather than a false
// verdict, so the caller reports a server problem instead of blaming the token.
func (s *Server) audienceAllowed(ctx context.Context, aud any, workspaceID string) (bool, error) {
	expected, resolveErr := s.expectedMCPAudience(ctx, workspaceID)
	return decideAudience(aud, expected, resolveErr)
}

// decideAudience is the pure decision behind audienceAllowed, split out so the
// resolver-failure branches are unit-testable without a failing store.
func decideAudience(aud any, expected string, resolveErr error) (bool, error) {
	switch {
	case resolveErr == nil:
		if audienceMatches(aud, expected) {
			return true, nil
		}
	case connect.CodeOf(resolveErr) == connect.CodeFailedPrecondition:
		// Deliberately unconfigured (GetEffectiveExternalURL's "isn't setup
		// yet"): no expected audience exists, so fall through to the legacy
		// audiences rather than erroring.
		slog.Warn("no external URL is configured; only legacy-audience tokens can authenticate at /mcp",
			log.BBError(resolveErr))
	default:
		// Infra failure reading the trusted config: not a verdict on the token.
		return false, resolveErr
	}
	// Plain web-session tokens stay accepted at /mcp for now: bb.user.access is
	// minted by every web login, so no migration window can retire it, and the
	// spec gates the hard cut on a scoped service-account / workload-identity
	// flow existing first (spec §"Deferred product decisions"; proposal §6.5
	// names the service-account token proxy as the dependent). PR 5/6 replaces
	// this acceptance with a rejection once that credential ships, bringing its
	// own tests.
	if audienceMatches(aud, auth.AccessTokenAudience) {
		return true, nil
	}
	// Unexpired legacy tokens only: the JWT exp check upstream has already
	// rejected the rest, and this release mints none, so this branch drains on
	// its own (see audienceAllowed).
	return audienceMatches(aud, auth.OAuth2AccessTokenAudience), nil
}

// expectedMCPAudience resolves the audience /mcp accepts: the trusted external
// URL (flag or workspace setting, per utils.GetEffectiveExternalURL) plus the
// /mcp path. Request-derived values must never feed this — a Host header is
// attacker-controlled and would let anyone mint a matching binding.
func (s *Server) expectedMCPAudience(ctx context.Context, workspaceID string) (string, error) {
	externalURL, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, workspaceID)
	if err != nil {
		return "", err
	}
	return externalURL + mcpResourcePath, nil
}

// sessionFingerprint is the identity a /mcp session is pinned to for its whole
// life. Two bearers may drive the same session only if they agree on every
// field: principal, workspace, OAuth client, and the grant's stored resource,
// scope and projects.
//
// Substituting any of them is a different session: another user's token would
// otherwise execute as the session's principal, a token for another workspace
// would sidestep the kill switch on the session's own workspace, and a
// re-consented grant would keep riding the state consented earlier. The
// correlation ID is deliberately excluded — it is per request, not per session.
//
// The separator cannot appear in any component, so distinct identities cannot
// collide by concatenation.
func sessionFingerprint(identity auth.DelegatedMCPCredential) string {
	parts := []string{
		identity.Principal,
		identity.WorkspaceID,
		identity.ClientID,
		identity.Resource,
		identity.Scope,
	}
	if identity.Projects != nil {
		parts = append(parts, "projects")
		parts = append(parts, identity.Projects...)
	}
	return strings.Join(parts, "\x00")
}

// liveRequestMetadata overlays the current request's caller IP and bearer onto
// the context the tool handler runs with. Tool handlers otherwise see only what
// the session was opened with, which goes stale in two ways that matter:
//
//   - the caller IP, so a client that changed network mid-session would have
//     every later action audited against its first address; and
//   - the bearer, so reauthorize would revoke the token the caller already
//     replaced by refreshing, leaving the one in its hand working until expiry.
//
// The headers come from the live JSON-RPC request. authMiddleware has already
// normalized the peer address into X-Real-IP, so a direct connection resolves
// here too, and it has already validated the bearer, so this only carries a
// value that was accepted moments ago. If a request arrives without them, the
// session's values stand.
func liveRequestMetadata(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if extra := req.GetExtra(); extra != nil && extra.Header != nil {
			if ip := audit.CallerIPFromHeaders(extra.Header); ip != "" {
				ctx = withCallerIP(ctx, ip)
			}
			if token, err := auth.GetTokenFromHeaders(extra.Header); err == nil && token != "" {
				ctx = withAccessToken(ctx, token)
			}
		}
		return next(ctx, method, req)
	}
}

// bearerExpiry reads the inbound token's expiry. The JWT parse upstream has
// already rejected expired and malformed tokens, so this only re-surfaces the
// value for the SDK, which requires a non-zero future expiration.
func bearerExpiry(claims jwt.MapClaims) time.Time {
	exp, err := claims.GetExpirationTime()
	if err != nil || exp == nil {
		return time.Time{}
	}
	return exp.Time
}

// verifySessionBinding hands the SDK the identity behind the current request so
// it can enforce session ownership. The bearer itself was already validated by
// authMiddleware, which runs first and puts the resolved identity on the
// request context; this only translates that into the SDK's shape.
func (*Server) verifySessionBinding(_ context.Context, _ string, req *http.Request) (*mcpauth.TokenInfo, error) {
	binding, ok := getSessionBinding(req.Context())
	if !ok {
		// Unreachable through the registered route: authMiddleware establishes
		// the binding before this runs. Fail closed rather than leave a session
		// unpinned if that ever stops being true.
		return nil, mcpauth.ErrInvalidToken
	}
	return &mcpauth.TokenInfo{
		UserID:     binding.fingerprint,
		Expiration: binding.expiry,
	}, nil
}

// tokenIdentity is the identity material authMiddleware works with after a
// token verifies: subject, workspace, audience, and an optional client.
// The workspace is extracted before the audience check because resolving the
// expected audience needs it to look up the trusted external URL.
type tokenIdentity struct {
	sub         string
	clientID    string
	workspaceID string
	aud         any
}

// extractTokenIdentity pulls the identity claims out of a verified token. A
// missing subject or audience is a token defect (non-empty error message);
// client_id is optional; workspace_id is required for every access token.
func extractTokenIdentity(claims jwt.MapClaims) (*tokenIdentity, string) {
	sub, ok := claims["sub"].(string)
	if !ok || sub == "" {
		return nil, "invalid token: missing subject"
	}
	aud, ok := claims["aud"]
	if !ok {
		return nil, "invalid token: missing audience"
	}
	identity := &tokenIdentity{sub: sub, aud: aud}
	if clientID, ok := claims["client_id"].(string); ok {
		identity.clientID = clientID
	}
	workspaceID, ok := claims["workspace_id"].(string)
	if !ok || workspaceID == "" {
		return nil, "invalid token: missing workspace"
	}
	identity.workspaceID = workspaceID
	return identity, ""
}

// grantScope extracts the grant's stored scope from the inbound token's claims.
// The scope claim is minted onto OAuth2 access tokens verbatim from the grant;
// legacy tokens (plain sessions, pre-scope OAuth2) have none — empty grant
// state, by design.
func grantScope(claims jwt.MapClaims) string {
	if scope, ok := claims["scope"].(string); ok {
		return scope
	}
	return ""
}

// grantResource extracts the grant's stored resource from the inbound token.
// For MCP OAuth2 tokens the resource-bound audience IS the stored resource
// (PR 3 mints it from the grant verbatim). The legacy fixed audiences are not
// resources, so legacy tokens yield empty grant state.
//
// Resource is therefore what distinguishes a grant-backed session with an
// empty scope (a scope-less consent, or a PR-3-era token predating the scope
// claim) from a genuinely pre-grant one, which carries neither.
// common.DelegatedGrant — where PR 5 carries both values verbatim — documents
// why the two must never collapse.
func grantResource(claims jwt.MapClaims, aud any) string {
	tokenUse, ok := claims["token_use"].(string)
	if !ok || tokenUse != auth.TokenUseMCP {
		return ""
	}
	if audienceMatches(aud, auth.OAuth2AccessTokenAudience) || audienceMatches(aud, auth.AccessTokenAudience) {
		return ""
	}
	switch v := aud.(type) {
	case string:
		return v
	case []any:
		for _, a := range v {
			if str, ok := a.(string); ok {
				return str
			}
		}
	default:
	}
	return ""
}

// audienceMatches reports whether a JWT aud claim (string or array form)
// contains exactly want.
func audienceMatches(aud any, want string) bool {
	switch v := aud.(type) {
	case string:
		return v == want
	case []any:
		for _, a := range v {
			if str, ok := a.(string); ok && str == want {
				return true
			}
		}
	default:
	}
	return false
}

type mcpAuthIdentity struct {
	clientID  string
	workspace string
	principal string
}

func verifiedAuthIdentity(claims jwt.MapClaims) mcpAuthIdentity {
	var id mcpAuthIdentity
	if sub, ok := claims["sub"].(string); ok {
		id.principal = sub
	}
	if clientID, ok := claims["client_id"].(string); ok {
		id.clientID = clientID
	}
	if workspaceID, ok := claims["workspace_id"].(string); ok {
		id.workspace = workspaceID
	}
	return id
}

func tokenIdentityRejectReason(errMsg string) string {
	switch errMsg {
	case "invalid token: missing subject":
		return "missing_subject"
	case "invalid token: missing audience":
		return "missing_audience"
	case "invalid token: missing workspace":
		return "missing_workspace"
	default:
		return "invalid_token"
	}
}

func logMCPAuthRejected(r *http.Request, level slog.Level, reason string, id mcpAuthIdentity) {
	sessionID := r.Header.Get("Mcp-Session-Id")
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.Int("status", http.StatusUnauthorized),
		slog.String("reason", reason),
		slog.Bool("has_session_id", sessionID != ""),
	}
	if sessionID != "" {
		attrs = append(attrs, slog.String("session_hash", hashPrefix(sessionID)))
	}
	if id.clientID != "" {
		attrs = append(attrs, slog.String("client_id", id.clientID))
	}
	if id.workspace != "" {
		attrs = append(attrs, slog.String("workspace", id.workspace))
	}
	if id.principal != "" {
		attrs = append(attrs, slog.String("principal", id.principal))
	}
	if ua := r.UserAgent(); ua != "" {
		attrs = append(attrs, slog.String("user_agent", ua))
	}
	slog.LogAttrs(r.Context(), level, "MCP auth rejected", attrs...)
}

// unauthorized writes a 401 with an RFC 9728 / MCP-authorization-spec
// WWW-Authenticate header so compliant MCP clients can auto-discover the
// authorization server. The header references the host-global protected
// resource metadata endpoint (served by the oauth2 package).
func (s *Server) unauthorized(c *echo.Context, level slog.Level, reason, errDescription string, id mcpAuthIdentity) error {
	resourceMetadataURL, err := s.buildResourceMetadataURL(c)
	if err != nil {
		slog.Error("failed to resolve external URL for MCP discovery", log.BBError(err))
		return echo.NewHTTPError(http.StatusServiceUnavailable, "OAuth2 discovery is unavailable").Wrap(err)
	}
	logMCPAuthRejected(c.Request(), level, reason, id)
	c.Response().Header().Set(
		"WWW-Authenticate",
		fmt.Sprintf(
			`Bearer realm="OAuth", resource_metadata=%q, error="invalid_token", error_description=%q`,
			resourceMetadataURL, errDescription,
		),
	)
	return echo.NewHTTPError(http.StatusUnauthorized, errDescription)
}

// buildResourceMetadataURL returns the absolute URL of the protected resource
// metadata document for the /mcp endpoint. The `/mcp` path suffix matters:
// RFC 9728 §3.3 requires the document's `resource` field to match the resource
// the client is accessing, and the path-suffixed well-known URL is how the
// metadata handler in the oauth2 package knows to publish `resource=<host>/mcp`.
func (s *Server) buildResourceMetadataURL(c *echo.Context) (string, error) {
	const resourceMetadataPath = "/.well-known/oauth-protected-resource/mcp"
	externalURL, err := utils.GetDiscoveryExternalURL(c.Request().Context(), s.store, s.profile)
	if err != nil {
		return "", err
	}
	return externalURL + resourceMetadataPath, nil
}

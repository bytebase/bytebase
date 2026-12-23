package v1

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/pkg/errors"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/audit"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	// unencodablePayload stands in for a payload protojson refused, so the row
	// records that something was there and could not be written down.
	unencodablePayload = `{"_bytebase":"payload could not be encoded"}`
)

// AuditInterceptor is the v1 audit interceptor for gRPC server.
//
// It feeds two sinks from one built row. The database stores a call to an
// audited method that reached its handler. Stdout, when on, streams every
// stored row and every call a permission check refused, before the insert.
type AuditInterceptor struct {
	auditLogWriter audit.LogWriter
	secret         string
	profile        *config.Profile
}

// NewAuditInterceptor returns a new v1 API audit interceptor.
func NewAuditInterceptor(store *store.Store, secret string, profile *config.Profile) *AuditInterceptor {
	return &AuditInterceptor{
		auditLogWriter: store,
		secret:         secret,
		profile:        profile,
	}
}

// Intercept is the [connect.ServerInterceptor] that writes the audit rows. A
// unary call leaves its rows once, before its response is sent. A stream leaves
// them for each request and response pair.
func (in *AuditInterceptor) Intercept(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		if spec.StreamType != connect.StreamTypeUnary {
			if !needAudit(ctx) {
				return next(ctx, spec, stream)
			}
			return next(ctx, spec, &auditMessageStream{
				ServerStream: stream,
				interceptor:  in,
				ctx:          ctx,
				method:       spec.Procedure,
			})
		}

		call := &auditUnaryStream{ServerStream: stream, interceptor: in, spec: spec, startTime: time.Now()}
		ctx = withSetServiceData(ctx, func(a *anypb.Any) { call.serviceData = a })
		// Allow handlers to announce the workspace a request should be audited
		// against. Needed for allow_without_credential methods (Login/Signup/
		// ExchangeToken) where the workspace is resolved inside the handler.
		ctx = withSetAuditWorkspaceID(ctx, func(workspaceID string) { call.handlerAuditWorkspaceID = workspaceID })
		ctx = common.WithSetPermissionDenied(ctx, func() { call.permissionDenied = true })
		ctx = withSetHandlerReached(ctx, func() { call.handlerReached = true })
		call.ctx = ctx

		err := next(ctx, spec, call)
		if !call.recorded {
			call.record(nil, err)
		}
		return err
	}
}

// auditUnaryStream collects what one unary call leaves for its audit rows.
type auditUnaryStream struct {
	connect.ServerStream
	interceptor *AuditInterceptor
	ctx         context.Context
	spec        connect.Spec

	request                          any
	startTime                        time.Time
	serviceData                      *anypb.Any
	handlerAuditWorkspaceID          string
	permissionDenied, handlerReached bool
	recorded                         bool
}

func (s *auditUnaryStream) Receive(msg any) error {
	if err := s.ServerStream.Receive(msg); err != nil {
		return err
	}
	s.request = msg
	s.startTime = time.Now()
	return nil
}

// Send writes the rows before it delivers the response, so a client that sees a
// response can rely on its rows being stored.
func (s *auditUnaryStream) Send(resp any) error {
	s.record(resp, nil)
	return s.ServerStream.Send(resp)
}

func (s *auditUnaryStream) record(resp any, rerr error) {
	s.recorded = true
	latency := time.Since(s.startTime)
	stored := s.handlerReached && needAudit(s.ctx)
	streamed := (stored || s.permissionDenied) && s.interceptor.profile.RuntimeEnableAuditLogStdout.Load()
	if !stored && !streamed {
		return
	}
	if s.request == nil {
		s.request = s.receiveUnread()
	}
	entry := &auditEntry{
		request:                 s.request,
		response:                resp,
		method:                  s.spec.Procedure,
		serviceData:             s.serviceData,
		handlerAuditWorkspaceID: s.handlerAuditWorkspaceID,
		rerr:                    rerr,
		latency:                 latency,
		permissionDenied:        s.permissionDenied,
		store:                   stored,
	}
	if err := s.interceptor.createAuditLog(s.ctx, entry); err != nil {
		slog.Warn("audit interceptor: failed to create audit log", log.BBError(err), slog.String("method", s.spec.Procedure))
	}
}

// receiveUnread reads the request of a call that was refused before anything
// read it, as the MCP ceiling refuses a method. It returns nil for a request
// that cannot be decoded.
func (s *auditUnaryStream) receiveUnread() any {
	method, ok := s.spec.Schema.(protoreflect.MethodDescriptor)
	if !ok {
		return nil
	}
	messageType, err := protoregistry.GlobalTypes.FindMessageByName(method.Input().FullName())
	if err != nil {
		return nil
	}
	request := messageType.New().Interface()
	if err := s.ServerStream.Receive(request); err != nil {
		return nil
	}
	return request
}

type auditMessageStream struct {
	connect.ServerStream
	interceptor *AuditInterceptor
	ctx         context.Context
	method      string
	curRequest  any
	startTime   time.Time
}

func (s *auditMessageStream) Receive(msg any) error {
	if err := s.ServerStream.Receive(msg); err != nil {
		return err
	}
	// Store current request for audit log and start time
	s.curRequest = msg
	s.startTime = time.Now()
	return nil
}

func (s *auditMessageStream) Send(resp any) error {
	// Create the audit log for each message pair before delivering the
	// response, so a client that observes a successful response can rely on
	// the audit entry already being durably persisted.
	if s.curRequest != nil {
		entry := &auditEntry{
			request:  s.curRequest,
			response: resp,
			method:   s.method,
			latency:  time.Since(s.startTime),
			store:    true,
		}
		if auditErr := s.interceptor.createAuditLog(s.ctx, entry); auditErr != nil {
			return auditErr
		}
	}
	return s.ServerStream.Send(resp)
}

// auditEntry bundles the per-request data needed to write an audit log.
// Bundling here keeps AuditInterceptor.createAuditLog to a short signature
// (previously 13 positional args — easy to misorder).
type auditEntry struct {
	request  any
	response any
	method   string
	// serviceData is populated by handlers via withSetServiceData.
	serviceData *anypb.Any
	// handlerAuditWorkspaceID is populated by handlers via
	// setAuditWorkspaceID. Used as the validated audit parent for
	// allow_without_credential methods where authContext.Resources is empty
	// because no workspace is in the context.
	handlerAuditWorkspaceID string
	rerr                    error
	latency                 time.Duration
	permissionDenied        bool
	store                   bool
}

// auditRow is one row an audited call leaves: the payload, under the
// workspace it belongs to.
type auditRow struct {
	workspaceID string
	payload     *storepb.AuditLog
}

func (in *AuditInterceptor) createAuditLog(ctx context.Context, e *auditEntry) error {
	rows, err := in.buildAuditRows(ctx, e)
	if err != nil {
		return err
	}
	// Every line is written before any insert, so a failed insert loses no
	// line: the stream is the surface that still works when the metadata
	// database does not.
	if in.profile.RuntimeEnableAuditLogStdout.Load() {
		for _, row := range rows {
			audit.LogAuditToStdout(ctx, row.payload)
		}
	}
	if !e.store {
		return nil
	}
	createAuditLogCtx := context.WithoutCancel(ctx)
	for _, row := range rows {
		if err := in.auditLogWriter.CreateAuditLog(createAuditLogCtx, row.workspaceID, row.payload); err != nil {
			return err
		}
	}
	return nil
}

// buildAuditRows decides what an audited call leaves behind — which parents
// it is filed under, what each row carries, and whether it is recorded at
// all — without writing anything. createAuditLog writes what it returns.
func (in *AuditInterceptor) buildAuditRows(ctx context.Context, e *auditEntry) ([]auditRow, error) {
	// Skip audit logging for validate-only requests that SUCCEEDED. A dry run
	// that Bytebase accepted changed nothing, so recording it is noise — that
	// is the whole reason for the skip.
	//
	// The outcome is what decides, not the flag. A refused attempt is worth
	// exactly as much as any other refused attempt, and six request messages
	// carry validate_only — UpdateDataSource, AddDataSource, CreateInstance,
	// CreateIdentityProvider, UpdateSetting and CreateDatabaseGroup, every one
	// of them audited, three of them on methods MCP forbids. Skipping on the
	// flag alone made setting it a switch that turns off the record of being
	// caught.
	//
	// EVERY failure records, not only a permission refusal, and that is
	// deliberate rather than incidental. The instance form runs a validate-only
	// connection test before each save and on each Test Connection click, so
	// the rows this adds are mostly failed connection tests, not refusals —
	// a real volume change on a common flow. Keying on a denial code instead
	// would be the same shape of hole this closes: it would record the
	// refusals that happen to carry that code and silently drop every other
	// rejected attempt.
	if e.rerr == nil && isValidateOnlyRequest(e.request) {
		return nil, nil
	}

	requestString := marshalAuditPayload(e.request)
	responseString := marshalAuditPayload(e.response)

	var user string
	if u, ok := GetUserFromContext(ctx); ok {
		user = common.FormatPrincipalMember(u.Email, u.Type)
	} else {
		// Try to get user from successful login response.
		if loginResponse, ok := e.response.(*v1pb.LoginResponse); ok {
			user = loginResponse.GetUser().GetName()
		}
	}
	// A successful exchange signs in as the identity it named, whatever
	// credential the request also carried, so the actor matches the federated
	// identity the handler recorded.
	if exchangeRequest, ok := e.request.(*v1pb.ExchangeTokenRequest); ok && e.rerr == nil {
		user = common.FormatWorkloadIdentityEmail(strings.ToLower(exchangeRequest.GetEmail()))
	}

	authContextAny := ctx.Value(common.AuthContextKey)
	authContext, ok := authContextAny.(*common.AuthContext)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "auth context not found")
	}

	requestMetadata := getRequestMetadata(ctx)

	// Build the list of parents to audit under. Normally these come from the
	// ACL interceptor via authContext.Resources. For audited methods that run
	// without a workspace-bound caller, Resources is empty; fall back to the
	// workspace the handler announced, or any workspace embedded in the
	// response, so the audit entry is still written.
	type auditParent struct {
		parent           string
		auditWorkspaceID string
	}
	// One row per DISTINCT parent: batch requests repeat the same resource
	// once per item, and a refused call is streamed too, so an unprivileged
	// caller reaches this fan-out — duplicates would let one refused batch
	// call naming N items write N identical lines.
	var parents []auditParent
	seenParent := make(map[string]bool)
	appendParent := func(ap auditParent) {
		if seenParent[ap.parent] {
			return
		}
		seenParent[ap.parent] = true
		parents = append(parents, ap)
	}
	// The reset flow is allow_without_credential, so an unauthenticated caller
	// could name any workspace and write rows into it. Its audit parent
	// therefore comes only from the workspace the HANDLER validated, and never
	// from the request or the fallback below.
	//
	// A request carrying a delegated MCP grant is the one exception, because
	// its workspace was not named by the caller: the internal MCP interceptor
	// verified the credential and bound the workspace before the request
	// reached this chain. Without the exception the ceiling gate's refusal of
	// these three methods streams nothing — the gate refuses before dispatch,
	// so the handler never runs and never announces a workspace — and they are
	// the flow that mails or consumes the secret a login accepts. Presence of
	// the grant is the marker, never a field value.
	handlerValidatedWorkspaceMethod := (e.method == v1connect.AuthServiceRequestPasswordResetProcedure ||
		e.method == v1connect.AuthServiceResetPasswordProcedure ||
		e.method == v1connect.AuthServiceSendEmailLoginCodeProcedure) &&
		authContext.DelegatedGrant == nil
	if handlerValidatedWorkspaceMethod {
		if e.handlerAuditWorkspaceID != "" {
			appendParent(auditParent{
				parent:           common.FormatWorkspace(e.handlerAuditWorkspaceID),
				auditWorkspaceID: e.handlerAuditWorkspaceID,
			})
		}
	} else {
		for _, authResource := range authContext.Resources {
			switch authResource.Type {
			case common.ResourceTypeProject:
				appendParent(auditParent{
					parent: common.FormatProject(authResource.ID),
				})
			case common.ResourceTypeWorkspace:
				appendParent(auditParent{
					parent:           common.FormatWorkspace(authResource.ID),
					auditWorkspaceID: authResource.ID,
				})
			default:
			}
		}
	}
	if len(parents) == 0 && !handlerValidatedWorkspaceMethod {
		fallbackWS := e.handlerAuditWorkspaceID
		if fallbackWS == "" {
			if loginResp, ok := e.response.(*v1pb.LoginResponse); ok {
				if wsID, err := common.GetWorkspaceID(loginResp.GetUser().GetWorkspace()); err == nil && wsID != "" {
					fallbackWS = wsID
				}
			}
		}
		// Defensive: covers edge cases where populateRawResources produced no
		// resource despite the caller being authenticated (e.g. malformed
		// inputs like "instances/" that match the prefix but fail the regex).
		if fallbackWS == "" {
			fallbackWS = common.GetWorkspaceIDFromContext(ctx)
		}
		if fallbackWS != "" {
			parents = append(parents, auditParent{
				parent:           common.FormatWorkspace(fallbackWS),
				auditWorkspaceID: fallbackWS,
			})
		}
	}

	// service_data and status.details are the only fields on the row that need
	// redacting, and neither passes marshalAuditPayload. Both carry
	// google.protobuf.Any values whose packed type the descriptor cannot see:
	// service_data holds a before-image Setting or an IAM policy delta, and
	// status.details holds whatever a failing handler attached.
	//
	// The rest of the row is left alone deliberately. request_metadata,
	// mcp_delegation and federated_identity are ordinary store messages with
	// nothing annotated under them, and request and response are already
	// redacted strings.
	// TestAuditRowNeedsNoRedactionBeyondTheAnyPayloads fails if that stops
	// being true.
	//
	// Computed once: none of the three varies by parent.
	serviceData := redactAuditServiceData(e.serviceData)
	auditStatus := redactAuditStatus(convertErrToStatus(e.rerr))
	mcpDelegation := mcpDelegationFromAuthContext(authContext)
	// status.code carries every failure, so severity is what separates a
	// refused caller from other failed calls.
	severity := storepb.AuditLog_INFO
	if e.permissionDenied {
		severity = storepb.AuditLog_WARNING
	}

	var rows []auditRow
	for _, ap := range parents {
		resource := getRequestResource(e.request, e.method)
		// For login requests, if resource is empty, try to get email from user context or MFA temp token.
		// This handles MFA phase where request doesn't have email field.
		if resource == "" && e.method == v1connect.AuthServiceLoginProcedure {
			if u, ok := GetUserFromContext(ctx); ok {
				resource = u.Email
			} else if loginRequest, ok := e.request.(*v1pb.LoginRequest); ok && loginRequest.MfaTempToken != nil {
				// Extract user email from MFA temp token.
				if userEmail, err := auth.GetUserEmailFromMFATempToken(*loginRequest.MfaTempToken, in.secret); err == nil {
					resource = userEmail
				}
			}
		}

		// Resolve workspace for audit log.
		workspaceIDForAudit := ap.auditWorkspaceID
		if workspaceIDForAudit == "" {
			workspaceIDForAudit = common.GetWorkspaceIDFromContext(ctx)
		}
		if workspaceIDForAudit == "" {
			// Skip audit log if no workspace can be determined (e.g., unauthenticated request).
			continue
		}
		rows = append(rows, auditRow{
			workspaceID: workspaceIDForAudit,
			payload: &storepb.AuditLog{
				Parent:            ap.parent,
				Method:            e.method,
				Resource:          resource,
				Severity:          severity,
				User:              user,
				Request:           requestString,
				Response:          responseString,
				Status:            auditStatus,
				Latency:           durationpb.New(e.latency),
				ServiceData:       serviceData,
				RequestMetadata:   requestMetadata,
				McpDelegation:     mcpDelegation,
				FederatedIdentity: federatedIdentityFromAuthContext(authContext),
			},
		})
	}
	return rows, nil
}

// mcpDelegationFromAuthContext copies the delegated MCP grant state onto the
// audit row, verbatim: empty grant values (legacy sessions) are recorded
// empty, never resolved to a synthetic label. A nil return — every
// public-chain request — leaves the row without MCP fields; presence of the
// message is the MCP-origin marker.
func mcpDelegationFromAuthContext(authContext *common.AuthContext) *storepb.MCPDelegation {
	g := authContext.DelegatedGrant
	if g == nil {
		return nil
	}
	return &storepb.MCPDelegation{
		Scope:         g.Scope,
		Resource:      g.Resource,
		ClientId:      g.ClientID,
		CorrelationId: g.CorrelationID,
	}
}

func federatedIdentityFromAuthContext(authContext *common.AuthContext) *storepb.FederatedIdentity {
	f := authContext.FederatedIdentity
	if f == nil {
		return nil
	}
	return &storepb.FederatedIdentity{Issuer: f.Issuer, Subject: f.Subject}
}

func getRequestResource(request any, method string) string {
	if request == nil || reflect.ValueOf(request).IsNil() {
		return ""
	}
	switch r := request.(type) {
	case *v1pb.BatchUpdateDatabasesRequest:
		return r.GetParent()
	case *v1pb.UpdateDatabaseCatalogRequest:
		return r.GetCatalog().GetName()
	case *v1pb.CreateUserRequest:
		return r.GetUser().GetName()
	case *v1pb.LoginRequest:
		return common.NormalizeEmail(r.GetEmail())
	case *v1pb.SignupRequest:
		return r.GetEmail()
	case *v1pb.ExchangeTokenRequest:
		return r.GetEmail()
	case *v1pb.RequestPasswordResetRequest:
		return common.NormalizeEmail(r.GetEmail())
	case *v1pb.ResetPasswordRequest:
		return common.NormalizeEmail(r.GetEmail())
	case *v1pb.SendEmailLoginCodeRequest:
		return common.NormalizeEmail(r.GetEmail())
	case *v1pb.CreateInstanceRequest:
		if r.GetParent() == "" {
			return common.FormatInstance(r.GetInstanceId())
		}
		if projectID, err := common.GetProjectID(r.GetParent()); err == nil {
			return common.FormatProjectInstance(projectID, r.GetInstanceId())
		}
		return ""
	case *v1pb.DiscoverNeonBranchesRequest:
		return r.GetParent()
	case *v1pb.ImportInstancesRequest:
		return r.GetParent()
	case *v1pb.PrepareSampleProjectInstanceRequest:
		return r.GetParent()
	case *v1pb.CreateProjectRequest:
		return common.FormatProject(r.GetProjectId())
	case *v1pb.CreateReviewConfigRequest:
		return r.GetReviewConfig().GetName()
	}

	message, ok := request.(proto.Message)
	if !ok {
		return ""
	}
	shortMethod := method[strings.LastIndex(method, "/")+1:]
	return getResourceFromSingleRequest(message.ProtoReflect(), shortMethod)
}

// marshalAuditPayload renders one side of an audited call. Redaction is driven
// by the (bytebase.v1.audit_behavior) annotation on the message's own
// descriptor — see audit_redact.go — so nothing here switches on a type, and a
// field is protected on every RPC that carries it rather than on the ones
// someone wrote a redactor for.
//
// One function for both directions: the annotation says what to do with a
// field, and which side of the call it arrived on does not change that. It is
// called from createAuditLog, which unary calls and streams both go through.
func marshalAuditPayload(payload any) string {
	if payload == nil {
		return ""
	}
	// IsNil panics on a kind that cannot be nil, and Receive/Send stash
	// whatever the stream hands them, so the kind is checked first.
	if value := reflect.ValueOf(payload); value.Kind() == reflect.Pointer && value.IsNil() {
		return ""
	}
	message, ok := payload.(proto.Message)
	if !ok {
		return ""
	}
	b, err := protojson.Marshal(redactForAudit(message))
	if err != nil {
		// A payload that will not encode must not cost the record. protojson
		// rejects invalid UTF-8, and QueryResult.error and .statement are
		// filled straight from the driver — so one bad byte from an Oracle or
		// MySQL connection in a non-UTF-8 charset used to mean either no audit
		// row at all (unary, which only logs the failure) or a killed
		// AdminExecute stream. Degrade the payload instead; everything else on
		// the row, including the method and the outcome, still gets written.
		slog.Warn("audit: payload could not be encoded, recording a placeholder",
			log.BBError(err), slog.String("type", string(message.ProtoReflect().Descriptor().FullName())))
		return unencodablePayload
	}
	return string(b)
}

func needAudit(ctx context.Context) bool {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok {
		slog.Warn("audit interceptor: failed to get auth context")
		return false
	}
	return authCtx.Audit
}

// getRequestMetadata extracts the caller's address and user agent from the call
// being served.
func getRequestMetadata(ctx context.Context) *storepb.RequestMetadata {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return &storepb.RequestMetadata{}
	}
	// The forwarding headers first, then the peer address ConnectRPC reports
	// for a direct connection.
	callerIP := audit.CallerIPFromHeaders(info.RequestHeader())
	if callerIP == "" {
		callerIP = audit.StripPort(info.PeerAddr)
	}
	return &storepb.RequestMetadata{
		CallerIp:                callerIP,
		CallerSuppliedUserAgent: info.RequestHeader().Get("User-Agent"),
	}
}

// isValidateOnlyRequest checks if a request has validate_only field set to true
// using protoreflect to generically detect the field.
func isValidateOnlyRequest(request any) bool {
	if request == nil {
		return false
	}

	// Check if the value is nil (for pointer types).
	val := reflect.ValueOf(request)
	if val.Kind() == reflect.Pointer && val.IsNil() {
		return false
	}

	protoMsg, ok := request.(proto.Message)
	if !ok {
		return false
	}

	// Use protoreflect to check for validate_only field.
	msg := protoMsg.ProtoReflect()
	fields := msg.Descriptor().Fields()
	validateOnlyField := fields.ByName("validate_only")
	if validateOnlyField == nil {
		return false
	}

	// Check if the field is set and is true.
	return msg.Get(validateOnlyField).Bool()
}

// expect
// 1. connect.Error
// 2. other unknown errors
func convertErrToStatus(err error) *spb.Status {
	if err == nil {
		return nil
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return &spb.Status{
			Code:    int32(codes.Unknown),
			Message: err.Error(),
		}
	}

	st := &spb.Status{
		Code:    int32(connectErr.Code()),
		Message: connectErr.Message(),
	}
	for _, detail := range connectErr.Details() {
		st.Details = append(st.Details, &anypb.Any{
			TypeUrl: detail.Type,
			Value:   detail.Value,
		})
	}
	return st
}

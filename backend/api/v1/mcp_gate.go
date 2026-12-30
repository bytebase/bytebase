package v1

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpSettingsReader is the whole of what the gate needs from the store: one
// live read of the workspace's MCP settings. *store.Store satisfies it; a test
// supplies its own, which is what lets each ceiling be exercised without a
// database. Named for what it does rather than for what satisfies it, per the
// convention for a single-method interface.
type mcpSettingsReader interface {
	GetMCPSettings(ctx context.Context, workspace string) (*storepb.MCPSetting, error)
}

// mcpSettingsContextKey carries the MCP settings the gate already resolved, so
// every later enforcement point holds the request against that same read rather
// than a second one the gate could disagree with.
type mcpSettingsContextKey struct{}

func withMCPSettings(ctx context.Context, settings *storepb.MCPSetting) context.Context {
	ctx = context.WithValue(ctx, mcpSettingsContextKey{}, settings)
	_, maySync := mcpStepName(ctx, auth.MCPStepSyncDatabase)
	_, mayRequestAccess := mcpStepName(ctx, auth.MCPStepRequestAccess)
	return query.WithConsoleOnly(ctx, query.ConsoleOnly{Sync: !maySync, RequestAccess: !mayRequestAccess})
}

// mcpGrantIsReadOnly reports whether this request came over an MCP connection
// approved as Read only. The stamped setting is the workspace's alone, so a
// reader that needs the effective mode applies both.
func mcpGrantIsReadOnly(ctx context.Context) bool {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	return ok && authCtx.DelegatedGrant != nil && auth.MCPGrantIsReadOnly(authCtx.DelegatedGrant.Scope)
}

// mcpGrantScope returns the mode this request's MCP connection was approved with.
func mcpGrantScope(ctx context.Context) string {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return ""
	}
	return authCtx.DelegatedGrant.Scope
}

// mcpGrantProjects returns the projects this request's MCP connection was
// approved for, or nil for one that follows the workspace.
func mcpGrantProjects(ctx context.Context) []string {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return nil
	}
	return authCtx.DelegatedGrant.Projects
}

func mcpSettingsFromContext(ctx context.Context) (*storepb.MCPSetting, bool) {
	settings, ok := ctx.Value(mcpSettingsContextKey{}).(*storepb.MCPSetting)
	return settings, ok && settings != nil
}

// errMCPSettingsMissing refuses an MCP request the gate never resolved.
func errMCPSettingsMissing() error {
	return connect.NewError(connect.CodeInternal,
		"this MCP request cannot be checked against the workspace MCP capability ceiling, so it fails closed")
}

func mcpSettingsForCurrentWorkspace(ctx context.Context, reader mcpSettingsReader, workspaceID string) (*storepb.MCPSetting, error) {
	if settings, ok := mcpSettingsFromContext(ctx); ok {
		return settings, nil
	}
	return reader.GetMCPSettings(ctx, workspaceID)
}

// internalMCPGateInterceptor refuses, before dispatch, every request an MCP
// session may not make. The rule is one line — effective = ceiling ∩ RBAC — and
// this interceptor is the ceiling half: it never grants anything, and ACL runs
// after it exactly as before, so a caller still needs the permission for
// whatever the ceiling lets through.
//
// The ceiling admits READ under a read-only workspace ceiling and above,
// READ and WRITE under read-write and customized, and neither EXCLUDED nor
// FORBIDDEN under any ceiling. The rows a request uses then hold it to what the
// policy allows (refuseByRequestRow). A method carrying no classification is refused too: CI rejects an
// unannotated RPC, so reaching that arm means the build was never linted, and
// guessing on behalf of an unclassified method is how a new RPC ships
// reachable.
//
// It belongs to the internal MCP chain only — every request there originates at
// /mcp — and sits inside the audit interceptor, outside ACL: the ceiling
// refuses regardless of what RBAC would have said, and the refusal is streamed.
//
// The ceiling is read live, per request, with no caching anywhere in the path
// (store.GetMCPSettings). An admin tightening the ceiling binds the next
// request of a session already open; work already admitted finishes.
//
// A policy denial is marked (common.SetPermissionDenied), so the audit
// interceptor streams it whatever the method's audit annotation says. That is
// why redaction covers every refused request, not only the audited RPCs.
//
// A ceiling the gate cannot act on splits in two, and the split is the same one
// the /mcp connection gate makes. A stored value this build cannot interpret —
// a mistyped enum name, a wrong-typed row — is a policy refusal: it will never
// succeed on retry, so it answers CodePermissionDenied and is marked, and the
// connection gate answers 403 for it. A read that FAILED is an outage: it
// answers CodeUnavailable, is not marked as a policy denial, and the connection
// gate answers 503, the same way it already answers 503 rather than 401 when it
// cannot resolve the token audience. Both refuse — an unknown policy never
// permits — and neither is allowed to describe itself as the other.
//
// A refusal that turns on a fact the request does not carry, such as whether an
// issue exists, is taken in the handler that loads the fact and keyed on MCP
// origin; TestMCPRefusalsNameThemselvesToTheQueryTool checks each one.
type internalMCPGateInterceptor struct {
	store mcpSettingsReader
}

// NewInternalMCPGateInterceptor returns the MCP ceiling gate for the internal
// chain. See internalMCPGateInterceptor for what it enforces.
func NewInternalMCPGateInterceptor(stores mcpSettingsReader) connect.ServerInterceptor {
	return (&internalMCPGateInterceptor{store: stores}).intercept
}

// intercept refuses streams outright. The gate's classification vocabulary
// covers streaming RPCs too, but the one streaming v1 RPC,
// SQLService/AdminExecute, is EXCLUDED anyway (it opens an admin connection to
// the customer's database). Refusing every stream keeps "every class is enforced
// at the gate" true without depending on the auth interceptor, which also
// refuses streams on this chain, continuing to do so.
func (in *internalMCPGateInterceptor) intercept(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		if spec.StreamType != connect.StreamTypeUnary {
			return connect.Errorf(connect.CodePermissionDenied,
				"%s is not available to MCP sessions: no streaming RPC is served on the MCP transport",
				spec.Procedure)
		}
		ctx, policyDenial, err := in.refuse(ctx, spec.Procedure)
		if err != nil {
			if policyDenial {
				// The audit interceptor wraps this one and reads the mark when the
				// request comes back out. Only a verdict about the caller is marked —
				// an unreadable ceiling and a broken chain are not policy denials.
				common.SetPermissionDenied(ctx)
			}
			if info, ok := connect.CallInfoForServerContext(ctx); ok {
				info.ResponseHeader().Set(auth.MCPNotRunHeader, "true")
			}
			return err
		}
		var request any
		return next(ctx, spec, &common.HookedStream{ServerStream: stream, OnReceive: func(msg any) error {
			request = msg
			if err := refuseByRequestShape(ctx, spec.Procedure, msg); err != nil {
				common.SetPermissionDenied(ctx)
				return err
			}
			return nil
		}, OnSend: func(resp any) error {
			message, ok := resp.(proto.Message)
			if !ok {
				return nil
			}
			note := leaveOutUnreadable(ctx, spec.Procedure, request, message)
			if info, ok := connect.CallInfoForServerContext(ctx); ok && note != "" {
				info.ResponseHeader().Set(auth.MCPLeftOutNoteHeader, note)
			}
			return nil
		}})
	}
}

// mcpReadRows is the row that reading each resource uses, by the resource's type:
// the row of the method that gets one.
var mcpReadRows = func() map[protoreflect.FullName]mcpRow {
	rows := map[protoreflect.FullName]mcpRow{}
	for procedure, kindsOf := range mcpRequestKindTable {
		method, err := methodOf(procedure)
		if err != nil || method.Name() != "Get"+method.Output().Name() {
			continue
		}
		if kinds := kindsOf(nil); len(kinds.all) == 1 {
			rows[method.Output().FullName()] = kinds.all[0].row
		}
	}
	return rows
}()

func methodOf(procedure string) (protoreflect.MethodDescriptor, error) {
	name := strings.ReplaceAll(strings.TrimPrefix(procedure, "/"), "/", ".")
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil, err
	}
	method, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok {
		return nil, errors.Errorf("%s is not a method", procedure)
	}
	return method, nil
}

// leaveOutUnreadable keeps only the name of each stored resource in the reply to
// a write that this session may not read. A write replies with the whole
// resource, however little of it the request set. A create replies with what the
// request itself made, but for a new issue's copies of what is stored. It returns the
// note that tells the agent, if any.
func leaveOutUnreadable(ctx context.Context, procedure string, request any, reply proto.Message) string {
	if class, _, err := auth.MCPAnnotationsOfProcedure(procedure); err == nil && class == v1pb.MCPMethodClass_READ {
		return ""
	}
	if procedure == v1connect.IssueServiceCreateIssueProcedure {
		return leaveOutCopied(ctx, messageAs[*v1pb.CreateIssueRequest](request), messageAs[*v1pb.Issue](reply))
	}
	// A plan's rollout may be there already.
	if mcpCreates(procedure) && procedure != v1connect.RolloutServiceCreateRolloutProcedure {
		return ""
	}
	var hidden []string
	keepNames(reply.ProtoReflect(), func(message protoreflect.Message) bool {
		row, ok := mcpReadRows[message.Descriptor().FullName()]
		if !ok || mcpRowAllowed(ctx, row) {
			return false
		}
		if label := fmt.Sprintf("%q", auth.MCPRowLabel(row)); !slices.Contains(hidden, label) {
			hidden = append(hidden, label)
		}
		return true
	})
	if len(hidden) == 0 {
		return ""
	}
	return fmt.Sprintf("This reply shows only the name of what the request changes. Reading the rest uses %s, which this workspace's MCP access policy does not allow.", strings.Join(hidden, " and "))
}

// newIssueFields are what a new issue has of its own: what the request sent in
// another form, and the state of the issue itself. Anything else that the request
// did not send was copied from its plan or from an approval rule.
var newIssueFields = []protoreflect.Name{
	"name", "type", "status", "creator", "create_time", "update_time", "plan", "role_grant", "approval_status",
}

// leaveOutCopied clears what a new issue holds that its request did not send,
// where this session may not read issues.
func leaveOutCopied(ctx context.Context, request *v1pb.CreateIssueRequest, issue *v1pb.Issue) string {
	if issue == nil || mcpRowAllowed(ctx, mcpRowReadChanges) {
		return ""
	}
	stored := proto.CloneOf(request.GetIssue())
	if stored != nil {
		stored.Labels = store.CanonicalizeIssueLabels(stored.Labels)
	}
	sent, created, cleared := stored.ProtoReflect(), issue.ProtoReflect(), false
	created.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		same := value.Equal(sent.Get(field))
		if field.Kind() == protoreflect.StringKind && !field.IsList() {
			// The server may trim what it stores.
			same = strings.TrimSpace(value.String()) == strings.TrimSpace(sent.Get(field).String())
		}
		if !same && !slices.Contains(newIssueFields, field.Name()) {
			created.Clear(field)
			cleared = true
		}
		return true
	})
	if !cleared {
		return ""
	}
	return fmt.Sprintf("This reply leaves out what the request did not send, such as what comes from a plan or an approval rule. Reading it uses %q, which this workspace's MCP access policy does not allow.", auth.MCPRowLabel(mcpRowReadChanges))
}

func mcpCreates(procedure string) bool {
	_, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	return strings.HasPrefix(strings.TrimPrefix(method, "Batch"), "Create")
}

// keepNames clears every field but the name in each message that unreadable
// picks, in message or below it.
func keepNames(message protoreflect.Message, unreadable func(protoreflect.Message) bool) {
	if unreadable(message) {
		message.Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
			if field.Name() != "name" {
				message.Clear(field)
			}
			return true
		})
		return
	}
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsMap():
			if field.MapValue().Message() != nil {
				value.Map().Range(func(_ protoreflect.MapKey, item protoreflect.Value) bool {
					keepNames(item.Message(), unreadable)
					return true
				})
			}
		case field.Message() == nil:
		case field.IsList():
			for i := range value.List().Len() {
				keepNames(value.List().Get(i).Message(), unreadable)
			}
		default:
			keepNames(value.Message(), unreadable)
		}
		return true
	})
}

// refuse returns the error the gate refuses this method with, or nil to go on to
// the request message. The bool reports whether the refusal is a verdict about the
// caller, which is marked; an infrastructure failure is not.
//
// The context it returns carries the MCP settings this request was held
// against, for the enforcement points that read the request's argument rather
// than its method (see mcpSettingsFromContext).
func (in *internalMCPGateInterceptor) refuse(ctx context.Context, procedure string) (context.Context, bool, error) {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok {
		// The auth interceptor runs first and always sets this. Its absence
		// means the chain was reordered, and guessing which class a method is
		// in is exactly the wrong response.
		return ctx, false, connect.NewError(connect.CodeInternal,
			"MCP method classification unavailable: no auth context")
	}

	wayOut := cmp.Or(auth.MCPDenialWayOut(authCtx.MCPDenialReason), mcpConsoleWayOut)
	switch authCtx.MCPMethodClass {
	case v1pb.MCPMethodClass_FORBIDDEN:
		return ctx, true, connect.Errorf(connect.CodePermissionDenied,
			"%s is not available to MCP sessions because %s. %s",
			procedure, auth.MCPDenialSentence(authCtx.MCPMethodClass, authCtx.MCPDenialReason), wayOut)
	case v1pb.MCPMethodClass_EXCLUDED:
		return ctx, true, connect.Errorf(connect.CodePermissionDenied,
			"%s is served by no MCP capability ceiling because %s. %s",
			procedure, auth.MCPDenialSentence(authCtx.MCPMethodClass, authCtx.MCPDenialReason), wayOut)
	case v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE:
	default:
		return ctx, true, connect.Errorf(connect.CodePermissionDenied,
			"%s carries no MCP classification, so no MCP session may call it", procedure)
	}

	settings, policyDenial, err := in.refuseByCeiling(ctx, procedure, mcpGrantScope(ctx), authCtx.MCPMethodClass)
	if err != nil {
		return ctx, policyDenial, err
	}
	// The request-shape table runs under this context, so an entry that keys on
	// the workspace policy reads the resolution this request was admitted under.
	return withMCPSettings(ctx, settings), false, nil
}

// refuseByCeiling holds the method's class against the workspace's live
// ceiling and the grant's mode, and returns the workspace's settings it
// resolved so the request can be held against the same read further in.
func (in *internalMCPGateInterceptor) refuseByCeiling(ctx context.Context, procedure, grantScope string, class v1pb.MCPMethodClass) (*storepb.MCPSetting, bool, error) {
	// The internal auth interceptor puts the delegated credential's workspace
	// on every request it admits, so an empty one means the chain was
	// reordered — a bug in this process, not an outage, and not a verdict
	// about the caller.
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if workspaceID == "" {
		return nil, false, connect.Errorf(connect.CodeInternal,
			"%s cannot be checked against the MCP capability ceiling: no workspace on the request", procedure)
	}
	settings, err := in.store.GetMCPSettings(ctx, workspaceID)

	// The agent gets no storage detail either way: the shared sentence names
	// the state and the remedy, never the error. What it does get is the right
	// KIND of answer, because the two failures are opposites for a client. A
	// stored value this build cannot interpret never succeeds on retry — an
	// admin has to rewrite it — so it is a policy refusal and a marked one.
	// A read that failed is an outage: retryable, and not a verdict about the
	// caller.
	refusal := auth.RefuseMCPMethodByCeiling(settings, err, grantScope, procedure, class)
	if refusal == nil {
		return settings, false, nil
	}
	switch refusal.Verdict {
	case auth.MCPCeilingServes, auth.MCPCeilingDisabled:
	default:
		slog.Warn("the MCP capability ceiling could not be applied; refusing the request",
			slog.String("method", procedure), slog.String("workspace", workspaceID), log.BBError(err))
	}
	code := connect.CodePermissionDenied
	if !refusal.IsPolicy() {
		code = connect.CodeUnavailable
	}
	return nil, refusal.IsPolicy(), connect.NewError(code, refusal.Reason)
}

const mcpConsoleWayOut = "Perform this action signed in to the Bytebase console instead"

// mcpRequestShapeRefusals holds the refusals a per-method class cannot express,
// because the verdict depends on a request field. What asks the user first is
// mcpRequestKindTable's. Each entry returns the reason and the way
// out, or an empty reason to allow. It lives in the gate so a refusal is
// audited and worded like a class refusal, before the handler runs.
var mcpRequestShapeRefusals = map[string]func(ctx context.Context, msg any) (reason, wayOut string){
	v1connect.IssueServiceCreateIssueProcedure:       refuseGrantIssueCreation,
	v1connect.SheetServiceCreateSheetProcedure:       inTheConsole(refuseMaskedWriteSheet),
	v1connect.SheetServiceBatchCreateSheetsProcedure: inTheConsole(refuseMaskedWriteSheetBatch),
	v1connect.ReleaseServiceCreateReleaseProcedure:   inTheConsole(refuseMaskedWriteRelease),
	v1connect.SQLServiceQueryProcedure:               inTheConsole(refuseMaskedWriteQuery),
	v1connect.SQLServiceExportProcedure:              inTheConsole(refuseMaskedWriteExport),

	v1connect.SavedQueryServiceCreateSavedQueryProcedure: inTheConsole(refuseMaskedWriteSavedQuery),
	v1connect.SavedQueryServiceUpdateSavedQueryProcedure: inTheConsole(refuseMaskedWriteSavedQueryUpdate),

	v1connect.SettingServiceGetSettingProcedure: inTheConsole(refuseUnreadableSetting),
}

func inTheConsole(refuse func(context.Context, any) string) func(context.Context, any) (string, string) {
	return func(ctx context.Context, msg any) (string, string) {
		return refuse(ctx, msg), mcpConsoleWayOut
	}
}

// refuseByRequestShape applies the table above, then the one that says which rows
// a request uses and what asks the user first.
func refuseByRequestShape(ctx context.Context, procedure string, msg any) error {
	if refuse, ok := mcpRequestShapeRefusals[procedure]; ok {
		if reason, wayOut := refuse(ctx, msg); reason != "" {
			return requestRefused(procedure, reason, wayOut)
		}
	}
	if err := refuseByRequestRow(ctx, procedure, msg); err != nil {
		return err
	}
	return refuseByRequestKind(ctx, procedure, msg)
}

func requestRefused(procedure, reason, wayOut string) error {
	return connect.Errorf(connect.CodePermissionDenied,
		"%s is not available to MCP sessions for this request because %s. %s", procedure, reason, wayOut)
}

// refuseGrantIssueCreation applies grantIssueRefusal to CreateIssue. UpdateIssue's
// allow_missing creation is guarded in its handler (rejectMCPOriginatedGrantIssue).
func refuseGrantIssueCreation(ctx context.Context, msg any) (string, string) {
	request, ok := msg.(*v1pb.CreateIssueRequest)
	if !ok {
		// The table is keyed by procedure, so the request type is fixed. A
		// mismatch is a wiring bug, and a wiring bug on a refusal path fails
		// closed.
		return fmt.Sprintf("its request could not be read as an issue (%T)", msg), mcpConsoleWayOut
	}
	return grantIssueRefusal(ctx, request.GetIssue().GetType())
}

// grantIssueRefusal is the issue-type allow-list both MCP creation guards share,
// so a type added later is refused until someone decides otherwise. An unset
// type is left to buildIssueMessage, which rejects it as invalid.
func grantIssueRefusal(ctx context.Context, issueType v1pb.Issue_Type) (reason, wayOut string) {
	switch issueType {
	case v1pb.Issue_DATABASE_CHANGE, v1pb.Issue_ROLE_GRANT, v1pb.Issue_TYPE_UNSPECIFIED:
		return "", ""
	case v1pb.Issue_ACCESS_GRANT:
		if settings, ok := mcpSettingsFromContext(ctx); ok && auth.MCPRowAllowed(settings, "", mcpRowRequestAccess) && !mcpRowAllowed(ctx, mcpRowRequestAccess) {
			return "an ACCESS_GRANT issue is not created directly, and this MCP connection was approved as Read only",
				"To use request_access_grant instead, connect again and choose Read and write where the consent page offers it, or request the access signed in to the Bytebase console"
		}
		if !mcpRowAllowed(ctx, mcpRowRequestAccess) {
			return fmt.Sprintf("an ACCESS_GRANT issue uses %q, which this workspace's MCP access policy does not allow", auth.MCPRowLabel(mcpRowRequestAccess)),
				fmt.Sprintf("%s, or ask a workspace admin to turn it on under %s", mcpConsoleWayOut, auth.MCPCeilingLocation)
		}
		reason = fmt.Sprintf("an ACCESS_GRANT issue is filed by %s, not created directly",
			v1connect.AccessGrantServiceCreateAccessGrantProcedure)
		tool, _ := mcpStepName(ctx, auth.MCPStepRequestAccess)
		return reason, "Request the access with the " + tool + " tool instead"
	default:
		return fmt.Sprintf("MCP sessions create DATABASE_CHANGE and ROLE_GRANT issues only, not %v", issueType), mcpConsoleWayOut
	}
}

// refuseUnreadableSetting serves GetSetting for the settings
// auth.MCPCanReadSetting names. It parses the name as the handler does, and
// checks no permission: the handler checks the caller's own for each setting.
func refuseUnreadableSetting(_ context.Context, msg any) string {
	request, ok := msg.(*v1pb.GetSettingRequest)
	if !ok {
		return fmt.Sprintf("its request could not be read as a setting read (%T)", msg)
	}
	if name, err := common.GetSettingName(request.GetName()); err == nil {
		if value, ok := v1pb.Setting_SettingName_value[name]; ok && auth.MCPCanReadSetting(v1pb.Setting_SettingName(value)) {
			return ""
		}
	}
	return fmt.Sprintf("%q is not one of the settings an MCP session reads (%s)",
		request.GetName(), strings.Join(auth.MCPReadableSettingNames(), ", "))
}

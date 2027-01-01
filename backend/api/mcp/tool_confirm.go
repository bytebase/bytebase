package mcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/audit"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// confirmDecisionRequestID is the ID a confirmation is filed under, and
// confirmChoiceField the form field it asks for, with confirmChoiceApply and
// confirmChoiceChange its answers. The client echoes them back, so the two
// halves of one tool call must agree on them.
const (
	confirmDecisionRequestID = "confirm"
	confirmChoiceField       = "choice"
	confirmChoiceApply       = "apply"
	confirmChoiceChange      = "change"
)

// confirmationStatePurpose names this use of the server secret, so the key
// that signs a confirmation's request state signs nothing else.
const confirmationStatePurpose = "bb.mcp.confirmation.request_state"

// confirmationLifetime bounds how long after asking an answer is acted on. The
// signed state carries no nonce, and a write's digest repeats whenever the same
// write is asked again, so without it an accepted answer could be replayed
// once the write it confirmed became possible again.
const confirmationLifetime = 10 * time.Minute

// confirmableWrite is a write a tool asks the user to confirm before making it.
// The request state is signed for its procedure and resource, so an answer to
// one confirmation cannot be replayed for another.
type confirmableWrite interface {
	confirmedProcedure() string
	confirmedResource() string
}

// askedWrite is a confirmableWrite checked before the user is asked.
type askedWrite interface {
	confirmableWrite
	// confirmedRequest names every resource the confirmed request will, so the
	// project limit refuses the two alike. auth.MCPConfirmingStep tells from it what
	// the tool reads to ask.
	confirmedRequest() proto.Message
	// actions are what the user's yes covers. The form is not sent while the
	// row of one is off.
	actions() []auth.MCPAction
}

// eitherWrite is a write that the row of any one of its actions allows.
type eitherWrite interface{ anyActionAllows() }

// checkedWrite is a write whose whole request is known before the user is asked.
// The server checks it then, so the form never asks about a request that the
// save would refuse.
type checkedWrite interface {
	requestToCheck() any
}

// followedWrite is a checkedWrite that the tool completes with a second write,
// which its form promises too.
type followedWrite interface {
	checkedWrite
	checkSecondWrite(ctx context.Context, s *Server, unasked unaskedWrite) error
}

// auditedWrite is a write whose audit row names another resource than its
// confirmation does.
type auditedWrite interface {
	auditedResource() string
}

// licensedWrite is a write whose handler refuses it without a plan feature.
type licensedWrite interface {
	requiredFeature() v1pb.PlanFeature
}

// unaskedWrite is what a tool says when it does not ask the user about its
// write: the tool, what stays unchanged, and how to make the change in the
// console.
type unaskedWrite struct {
	tool      string
	notDone   string
	inConsole string
}

// refuseWithoutForm returns the refusal for a client that cannot show the
// confirmation form, or nil for one that can. While the license, the ceiling or
// the project limit refuses the write, another client would not help, so that is
// the answer then.
func (s *Server) refuseWithoutForm(ctx context.Context, req *mcp.CallToolRequest, w askedWrite, unasked unaskedWrite) *mcp.CallToolResult {
	if canShowConfirmation(req) {
		return nil
	}
	if err := s.checkBeforeAsking(ctx, w, unasked); err != nil {
		return formatToolError(err)
	}
	return formatToolError(&toolError{
		Code:       "CONFIRMATION_UNAVAILABLE",
		Message:    fmt.Sprintf("this MCP client cannot show the confirmation form %s needs, so %s", unasked.tool, unasked.notDone),
		Suggestion: unasked.inConsole,
	})
}

// checkBeforeAsking holds w against the license, then the ceiling and the
// project limit. It only spares the user a question, since the handler, the gate
// and the limit's interceptor decide the write. The license goes first because
// the console is subject to it too, so the advice of the other refusals would be
// wrong without it.
func (s *Server) checkBeforeAsking(ctx context.Context, w askedWrite, unasked unaskedWrite) error {
	workspace := getWorkspaceID(ctx)
	if workspace == "" {
		return errors.Errorf("cannot check %s against the license and the MCP capability ceiling, so %s: no workspace on the session", w.confirmedProcedure(), unasked.notDone)
	}
	if licensed, ok := w.(licensedWrite); ok {
		if err := s.checkFeature(ctx, workspace, licensed.requiredFeature()); err != nil {
			code := "LICENSE_REQUIRED"
			if errors.Is(err, enterprise.ErrPolicyUnavailable) {
				code = "LICENSE_UNAVAILABLE"
			}
			return &toolError{Code: code, Message: fmt.Sprintf("%s: %s", unasked.notDone, err)}
		}
	}
	return s.checkWriteCeiling(ctx, w, workspace, unasked)
}

// admitWrite is checkBeforeAsking before the tool reads what is stored. A missing
// license alone waits, since a write that changes nothing needs none.
func (s *Server) admitWrite(ctx context.Context, w askedWrite, unasked unaskedWrite) error {
	err := s.checkBeforeAsking(ctx, w, unasked)
	refused := (*toolError)(nil)
	if errors.As(err, &refused) && strings.HasPrefix(refused.Code, "LICENSE_") {
		if _, byPolicy := s.refuseWrite(ctx, w, getWorkspaceID(ctx), unasked); byPolicy == nil {
			return nil
		}
	}
	return err
}

// checkWithServer sends request to the server unconfirmed. One that the save
// would accept comes back as the server's own question to the user. covered are
// the actions the tool's form covers, when the request alone names others.
func (s *Server) checkWithServer(ctx context.Context, procedure string, request any, unasked unaskedWrite, covered ...auth.MCPAction) error {
	if message, ok := request.(proto.Message); ok {
		body, err := protojson.Marshal(message)
		if err != nil {
			return errors.Wrap(err, "failed to build the request")
		}
		request = json.RawMessage(body)
	}
	resp, err := s.apiRequest(auth.WithMCPFormPreview(ctx, covered...), procedure, request)
	why := refusal(resp, err)
	switch {
	case why == "":
		why = "this is already as the request asks"
	case err == nil && auth.MCPChangeFromErrorInfo(confirmationInfoIn(resp.Body)) != nil:
		return nil
	case err == nil:
		if stopped := neverReached(resp.refused(), fmt.Sprintf("%s: %s", unasked.notDone, why), unasked); stopped != nil {
			return stopped
		}
	default:
	}
	return &toolError{Code: "REQUEST_REFUSED", Message: fmt.Sprintf("%s: %s", unasked.notDone, why)}
}

// checkWriteCeiling holds w against the workspace's live ceiling and the
// projects it allows, in the words of the gate and the limit's interceptor. No
// interceptor sees a call refused here, so a policy refusal is streamed as the
// gate's is.
func (s *Server) checkWriteCeiling(ctx context.Context, w askedWrite, workspace string, unasked unaskedWrite) error {
	reason, err := s.refuseWrite(ctx, w, workspace, unasked)
	if reason != "" {
		s.streamRefusedWrite(ctx, w, reason)
	}
	return err
}

// refuseWrite is checkWriteCeiling without the audit line. A refusal by the policy
// comes with its reason.
func (s *Server) refuseWrite(ctx context.Context, w askedWrite, workspace string, unasked unaskedWrite) (string, error) {
	procedure := w.confirmedProcedure()
	class, _, err := auth.MCPAnnotationsOfProcedure(procedure)
	if err != nil {
		return "", errors.Wrapf(err, "cannot check %s against the MCP capability ceiling, so %s", procedure, unasked.notDone)
	}
	settings, readErr := s.store.GetMCPSettings(ctx, workspace)
	delegated, _ := getDelegatedIdentity(ctx)
	refusal := auth.RefuseMCPMethodByCeiling(settings, readErr, delegated.Scope, procedure, class)
	if refusal == nil {
		var rows []auth.MCPRow
		for _, action := range w.actions() {
			rows = append(rows, action.Row())
		}
		refuse := auth.RefuseMCPRows
		if _, ok := w.(eitherWrite); ok {
			refuse = auth.RefuseMCPRowChoice
		}
		refusal = refuse(settings, delegated.Scope, procedure, rows...)
	}
	if refusal == nil {
		step, _ := auth.MCPConfirmingStep(procedure, w.confirmedRequest())
		refusal = auth.RefuseMCPStep(settings, delegated.Scope, procedure, step)
	}
	if refusal == nil {
		return s.checkWriteProjects(ctx, w, workspace, settings, delegated.Projects, unasked)
	}
	if readErr != nil {
		slog.Warn("failed to read the MCP capability ceiling before asking the user to confirm",
			slog.String("method", procedure), slog.String("workspace", workspace), log.BBError(readErr))
	}
	message := fmt.Sprintf("%s: %s", unasked.notDone, refusal.Reason)
	if !refusal.IsPolicy() {
		return "", &toolError{Code: "CEILING_UNAVAILABLE", Message: message}
	}
	return refusal.Reason, &toolError{Code: "PERMISSION_DENIED", Message: message, Suggestion: unasked.inConsole}
}

// checkRows refuses a call of procedure that uses a row this session may not, for
// a tool about to ask the user something first.
func (s *Server) checkRows(ctx context.Context, procedure string, rows ...auth.MCPRow) error {
	return s.checkCall(ctx, procedure, func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal {
		return auth.RefuseMCPRows(settings, scope, procedure, rows...)
	})
}

// checkStep is checkRows for a call of procedure as step.
func (s *Server) checkStep(ctx context.Context, procedure string, step auth.MCPStep) error {
	return s.checkCall(ctx, procedure, func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal {
		return auth.RefuseMCPStep(settings, scope, procedure, step)
	})
}

// checkCall streams a refusal, since no interceptor sees the call.
func (s *Server) checkCall(ctx context.Context, procedure string, refuse func(settings *storepb.MCPSetting, scope string) *auth.MCPCeilingRefusal) error {
	class, _, err := auth.MCPAnnotationsOfProcedure(procedure)
	if err != nil {
		return errors.Wrapf(err, "cannot check %s against the MCP capability ceiling", procedure)
	}
	settings, readErr := s.store.GetMCPSettings(ctx, getWorkspaceID(ctx))
	delegated, _ := getDelegatedIdentity(ctx)
	refusal := auth.RefuseMCPMethodByCeiling(settings, readErr, delegated.Scope, procedure, class)
	if refusal == nil {
		refusal = refuse(settings, delegated.Scope)
	}
	switch {
	case refusal == nil:
		return nil
	case !refusal.IsPolicy():
		return &toolError{Code: "CEILING_UNAVAILABLE", Message: refusal.Reason}
	default:
		s.streamRefusedCall(ctx, s.refusedCallRow(ctx, procedure, "", refusal.Reason))
		return &toolError{Code: "PERMISSION_DENIED", Message: refusal.Reason}
	}
}

// rowAllowed reports whether this session may use row, for a tool that does
// without it. The gate still decides each request.
func (s *Server) rowAllowed(ctx context.Context, row auth.MCPRow) (bool, error) {
	settings, err := s.store.GetMCPSettings(ctx, getWorkspaceID(ctx))
	if err != nil {
		return false, &toolError{Code: "CEILING_UNAVAILABLE", Message: "failed to read the MCP access policy: " + err.Error()}
	}
	delegated, _ := getDelegatedIdentity(ctx)
	return auth.MCPRowAllowed(settings, delegated.Scope, row), nil
}

// whyRowOff returns why this session may not send procedure, which uses row, or
// "" when it may. A tool that can do without the answer asks this first, since
// sending a call the policy refuses writes an audit line.
func (s *Server) whyRowOff(ctx context.Context, procedure string, row auth.MCPRow) (string, error) {
	settings, err := s.store.GetMCPSettings(ctx, getWorkspaceID(ctx))
	if err != nil {
		return "", &toolError{Code: "CEILING_UNAVAILABLE", Message: "failed to read the MCP access policy: " + err.Error()}
	}
	delegated, _ := getDelegatedIdentity(ctx)
	if refusal := auth.RefuseMCPRows(settings, delegated.Scope, procedure, row); refusal != nil {
		return refusal.Reason, nil
	}
	return "", nil
}

// nextStep returns the name of the call to send the agent to, and whether this
// session may make it. It may not when the policy cannot be read.
func (s *Server) nextStep(ctx context.Context, step auth.MCPStep) (string, bool) {
	settings, err := s.store.GetMCPSettings(ctx, getWorkspaceID(ctx))
	if err != nil {
		return "", false
	}
	delegated, _ := getDelegatedIdentity(ctx)
	return auth.MCPStepName(settings, delegated.Scope, step)
}

func (s *Server) checkWriteProjects(ctx context.Context, w askedWrite, workspace string, settings *storepb.MCPSetting, grantProjects []string, unasked unaskedWrite) (string, error) {
	err := s.checkProjectLimit(ctx, workspace, settings, grantProjects, w.confirmedProcedure(), w.confirmedRequest())
	if err == nil {
		return "", nil
	}
	var refusal *connect.Error
	if !errors.As(err, &refusal) || refusal.Code() != connect.CodePermissionDenied {
		return "", errors.Wrapf(err, "cannot check %s against the projects MCP may reach, so %s", w.confirmedProcedure(), unasked.notDone)
	}
	return refusal.Message(), &toolError{Code: "PERMISSION_DENIED", Message: fmt.Sprintf("%s: %s", unasked.notDone, refusal.Message()), Suggestion: unasked.inConsole}
}

// streamRefusedWrite streams what the gate would for w: one line under the
// workspace, since the gate refuses before any resource is resolved.
func (s *Server) streamRefusedWrite(ctx context.Context, w confirmableWrite, reason string) {
	row := s.refusedWriteRow(ctx, w, reason)
	if audited, ok := w.(auditedWrite); ok {
		row.Resource = audited.auditedResource()
	}
	s.streamRefusedCall(ctx, row)
}

func (s *Server) streamRefusedCall(ctx context.Context, row *storepb.AuditLog) {
	row.Parent = common.FormatWorkspace(getWorkspaceID(ctx))
	row.RequestMetadata.CallerSuppliedUserAgent = internalAPIUserAgent
	audit.StreamRefusal(ctx, s.profile.RuntimeEnableAuditLogStdout.Load(), row)
}

// refusedWriteRow is refusedCallRow for a write.
func (s *Server) refusedWriteRow(ctx context.Context, w confirmableWrite, reason string) *storepb.AuditLog {
	return s.refusedCallRow(ctx, w.confirmedProcedure(), w.confirmedResource(), reason)
}

// refusedCallRow is the audit row, without its parent, for a call a tool refuses
// itself.
func (*Server) refusedCallRow(ctx context.Context, procedure, resource, reason string) *storepb.AuditLog {
	delegated, _ := getDelegatedIdentity(ctx)
	return &storepb.AuditLog{
		Method:          procedure,
		Resource:        resource,
		User:            principalMember(getUserEmail(ctx)),
		Status:          &spb.Status{Code: int32(codes.PermissionDenied), Message: reason},
		RequestMetadata: &storepb.RequestMetadata{CallerIp: getCallerIP(ctx)},
		McpDelegation: &storepb.MCPDelegation{
			Scope:         delegated.Scope,
			Resource:      delegated.Resource,
			ClientId:      delegated.ClientID,
			CorrelationId: delegated.CorrelationID,
		},
	}
}

// principalMember names a caller as the audit interceptor does. The session
// holds the caller's email alone, whose suffix tells its type.
func principalMember(email string) string {
	switch {
	case common.IsServiceAccountEmail(email):
		return common.FormatServiceAccountEmail(email)
	case common.IsWorkloadIdentityEmail(email):
		return common.FormatWorkloadIdentityEmail(email)
	default:
		return common.FormatUserEmail(email)
	}
}

// canShowConfirmation reports whether the client declared the form a
// confirmation needs. A tool checks it before reading any answer: a client that
// declared no form cannot have shown one, so an answer it sends is not a
// confirmation.
func canShowConfirmation(req *mcp.CallToolRequest) bool {
	return req != nil && req.Session != nil && clientSupportsElicitation(req.Session)
}

// confirmChoice is a confirmation form's one field, titled "Action": the
// action that makes the change, chosen when the form opens, and "Change it in
// chat". The message asks the question, and Claude Code draws the title before
// the chosen label. description holds what the message leaves out, and is sent
// only when set.
type confirmChoice struct {
	action      string
	description string
}

// confirmChoiceTitle titles the choice field of every confirmation form.
const confirmChoiceTitle = "Action"

func (c confirmChoice) schema() map[string]any {
	field := map[string]any{
		"type":  "string",
		"title": confirmChoiceTitle,
		"oneOf": []any{
			map[string]any{"const": confirmChoiceApply, "title": c.action},
			map[string]any{"const": confirmChoiceChange, "title": "Change it in chat"},
		},
		"default": confirmChoiceApply,
	}
	if c.description != "" {
		field["description"] = c.description
	}
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{confirmChoiceField: field},
		"required":   []string{confirmChoiceField},
	}
}

// askToConfirm returns the result that asks the user to confirm w. The SDK
// elicits within this tools/call and re-invokes the handler with the answer
// and the request state, the same multi round-trip shape as
// elicitDatabaseChoice. A client on the 2026-07-28 protocol answers and echoes
// the state itself.
//
// The policy is checked again here, since it may have changed while the tool read
// what the form shows.
func (s *Server) askToConfirm(ctx context.Context, w askedWrite, digest []byte, message string, choice confirmChoice, unasked unaskedWrite) *mcp.CallToolResult {
	if err := s.checkBeforeAsking(ctx, w, unasked); err != nil {
		return formatToolError(err)
	}
	if checked, ok := w.(checkedWrite); ok {
		if err := s.checkWithServer(ctx, w.confirmedProcedure(), checked.requestToCheck(), unasked); err != nil {
			return formatToolError(err)
		}
	}
	if followed, ok := w.(followedWrite); ok {
		if err := followed.checkSecondWrite(ctx, s, unasked); err != nil {
			return formatToolError(err)
		}
	}
	return s.askWithForm(ctx, w, digest, message, choice.schema())
}

// askWithForm is askToConfirm with a form the caller builds.
func (s *Server) askWithForm(ctx context.Context, w confirmableWrite, digest []byte, message string, schema map[string]any) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		RequestState: s.signConfirmationState(ctx, w, digest, time.Now()),
		InputRequests: mcp.InputRequestMap{
			confirmDecisionRequestID: &mcp.ElicitParams{
				Mode:            "form",
				Message:         message,
				RequestedSchema: schema,
			},
		},
	}
}

// confirmationAnswer returns the answer and request state a call carries, if
// it answers a confirmation.
func confirmationAnswer(req *mcp.CallToolRequest) (mcp.InputResponse, string, bool) {
	if req.Params == nil {
		return nil, "", false
	}
	response, answered := req.Params.InputResponses[confirmDecisionRequestID]
	return response, req.Params.RequestState, answered
}

// confirmationReply is a call's answer to a confirmation this server sent.
type confirmationReply struct {
	response mcp.InputResponse
	// asked is the digest of what the user was asked about.
	asked []byte
	// expired is whether the user was asked longer ago than confirmationLifetime.
	expired bool
}

// signedReply returns the call's answer to a confirmation this server signed
// for this caller and write, or nil when it carries none. An answer without such
// a state is no answer: a client can send one on a call that was never asked,
// so the call is asked like a first one.
func (s *Server) signedReply(ctx context.Context, req *mcp.CallToolRequest, w confirmableWrite) *confirmationReply {
	response, state, answered := confirmationAnswer(req)
	if !answered {
		return nil
	}
	asked, askedAt, signed := s.verifyConfirmationState(ctx, w, state)
	if !signed {
		return nil
	}
	return &confirmationReply{
		response: response,
		asked:    asked,
		expired:  time.Since(askedAt) > confirmationLifetime,
	}
}

// about reports whether the user was asked about what digest stands for.
func (r *confirmationReply) about(digest []byte) bool { return bytes.Equal(r.asked, digest) }

// staleReason says why a confirmed answer cannot be acted on, or "" when it
// can. mismatch is the tool's words for an answer about something other than
// digest. An expired answer is reported, not asked again: an older client gets
// one second round per call, so a form sent there would go unanswered.
func (r *confirmationReply) staleReason(digest []byte, mismatch string) string {
	switch {
	case r.expired:
		return tooLateReason()
	case !r.about(digest):
		return mismatch
	default:
		return ""
	}
}

func tooLateReason() string {
	return fmt.Sprintf("the user was asked more than %d minutes ago", int(confirmationLifetime.Minutes()))
}

// answerReader is how a tool reads the answer to its form.
type answerReader struct {
	unasked unaskedWrite
	// admit refuses a write that this session may not make, before anything is
	// read. It is nil where the tool reads nothing first but which database is meant.
	admit func() error
	// load reads what the form is about. Whatever a tool reads before it asks is
	// read here, so that readAnswer and admit run first.
	load func() error
	// check refuses a new call that would not get to ask.
	check func() error
	// declined, revise and stale are the tool's results for an answer that makes
	// no change, given why.
	declined, revise func(why string) *mcp.CallToolResult
	stale            func(why string) error
}

// readAnswer returns the user's accepted answer to the form for w, with r's load
// done, or nil for a call that carries no answer. Any other answer ends the call
// with a result or an error. What the user said is known before anything is read,
// so no failure to read replaces it, and what is stored never answers a write that
// this session may not make.
func (s *Server) readAnswer(ctx context.Context, req *mcp.CallToolRequest, w confirmableWrite, r answerReader) (*confirmationReply, *mcp.CallToolResult, error) {
	var reply *confirmationReply
	if canShowConfirmation(req) {
		reply = s.signedReply(ctx, req, w)
	}
	if reply == nil {
		return nil, nil, r.read()
	}
	choice, why := confirmationOutcome(reply.response)
	if choice == "" {
		return nil, r.declined(why), nil
	}
	err := r.read()
	if errors.Is(err, errGeneralForm) {
		return nil, nil, err // The general form reads the answer itself.
	}
	if err != nil {
		err = notSaved(err, r.unasked)
	}
	if choice == confirmChoiceApply && !reply.expired {
		return reply, nil, err
	}
	// The answer leads to a new call, which only a refusal rules out.
	if !isRefusal(err) {
		err = r.check()
	}
	switch {
	case err != nil && choice == confirmChoiceChange:
		return nil, nil, refusedRevision(err)
	case err != nil:
		return nil, nil, err
	case choice == confirmChoiceChange:
		return nil, r.revise(why), nil
	default:
		return nil, nil, r.stale(tooLateReason())
	}
}

func (r answerReader) read() error {
	if r.admit != nil {
		if err := r.admit(); err != nil {
			return err
		}
	}
	return r.load()
}

// checkStillAsked refuses an accepted answer about something other than digest,
// in the words of mismatch, and says to ask again only where a new call may.
func (r answerReader) checkStillAsked(reply *confirmationReply, digest []byte, mismatch string) error {
	why := reply.staleReason(digest, mismatch)
	if why == "" {
		return nil
	}
	if err := r.check(); err != nil {
		return err
	}
	return r.stale(why)
}

// notSaved says in err, a failure before the confirmed write was sent, that
// nothing changed, and where the user can still do what was refused.
func notSaved(err error, unasked unaskedWrite) error {
	if refused := (*apiRefusal)(nil); errors.As(err, &refused) {
		if stopped := neverReached(refused, err.Error(), unasked); stopped != nil {
			err = stopped
		}
	}
	refused := (*toolError)(nil)
	switch {
	case !errors.As(err, &refused):
		return errors.Wrap(err, unasked.notDone)
	case !strings.Contains(refused.Message, unasked.notDone):
		refused.Message = unasked.notDone + ": " + refused.Message
	default:
	}
	if refused.Code == "PERMISSION_DENIED" && refused.Suggestion == "" {
		refused.Suggestion = unasked.inConsole
	}
	return err
}

// isRefusal reports whether err refuses the caller, unlike a failure that a new
// call may not meet.
func isRefusal(err error) bool {
	refused := (*toolError)(nil)
	return errors.As(err, &refused) && refused.Code == "PERMISSION_DENIED"
}

// refusedRevision adds to a refusal that the user chose Change it in chat. An
// agent that reads the refusal alone looks for another way to make the change
// the user did not want.
func refusedRevision(err error) error {
	const revision = "the user wants to change this request, so do not make it another way as it is. It is also refused here: "
	if refused := (*toolError)(nil); errors.As(err, &refused) {
		refused.Message = revision + refused.Message
		return err
	}
	return errors.WithMessage(err, strings.TrimSuffix(revision, ": "))
}

// confirmationOutcome returns the choice the answer made, confirmChoiceApply or
// confirmChoiceChange, or "" when it made none, and why the change is not
// made, in words the result can carry.
func confirmationOutcome(response mcp.InputResponse) (choice, why string) {
	content, accepted, why := acceptedForm(response)
	if !accepted {
		return "", why
	}
	switch content[confirmChoiceField] {
	case confirmChoiceApply:
		return confirmChoiceApply, ""
	case confirmChoiceChange:
		return confirmChoiceChange, "the user wants to change this request"
	default:
		return "", "the answer chose none of the form's choices"
	}
}

// acceptedForm returns what an accepted form holds, or why the answer accepts
// nothing.
func acceptedForm(response mcp.InputResponse) (map[string]any, bool, string) {
	elicited, ok := response.(*mcp.ElicitResult)
	if !ok || elicited == nil {
		return nil, false, "the confirmation answer could not be read"
	}
	switch elicited.Action {
	case "accept":
		return elicited.Content, true, ""
	case "decline":
		return nil, false, "the user declined"
	case "cancel":
		return nil, false, "the user cancelled"
	default:
		return nil, false, fmt.Sprintf("the confirmation answer %q is not one Bytebase acts on", elicited.Action)
	}
}

// signConfirmationState returns the request state the form is sent with: a
// digest of what the user is asked about and when they were asked, signed
// together with who asks, through which client, and which write on which
// resource.
func (s *Server) signConfirmationState(ctx context.Context, w confirmableWrite, digest []byte, askedAt time.Time) string {
	askedAtUnix := strconv.FormatInt(askedAt.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString(digest) + "." + askedAtUnix + "." +
		base64.RawURLEncoding.EncodeToString(s.confirmationMAC(ctx, w, digest, askedAtUnix))
}

// verifyConfirmationState returns the digest a request state carries, when the
// user was asked, and whether this server signed it for this caller and this
// write.
func (s *Server) verifyConfirmationState(ctx context.Context, w confirmableWrite, state string) ([]byte, time.Time, bool) {
	parts := strings.Split(state, ".")
	if len(parts) != 3 {
		return nil, time.Time{}, false
	}
	digest, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, time.Time{}, false
	}
	askedAtUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, time.Time{}, false
	}
	mac, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, time.Time{}, false
	}
	if !hmac.Equal(mac, s.confirmationMAC(ctx, w, digest, parts[1])) {
		return nil, time.Time{}, false
	}
	return digest, time.Unix(askedAtUnix, 0), true
}

func (s *Server) confirmationMAC(ctx context.Context, w confirmableWrite, digest []byte, askedAtUnix string) []byte {
	key := hmac.New(sha256.New, []byte(s.secret))
	_, _ = key.Write([]byte(confirmationStatePurpose))
	signed := strings.Join([]string{getWorkspaceID(ctx), getUserEmail(ctx), getOAuth2ClientID(ctx), w.confirmedProcedure(), w.confirmedResource(), askedAtUnix, ""}, "\x00")
	mac := hmac.New(sha256.New, key.Sum(nil))
	_, _ = mac.Write(append([]byte(signed), digest...))
	return mac.Sum(nil)
}

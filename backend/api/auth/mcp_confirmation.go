package auth

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"
)

// MCPConfirmedDecision is the user's decision, confirmed in their MCP client, to
// make one write. The MCP gate serves the procedures that need one only to a
// request whose context carries one naming that procedure and the resource the
// request changes; SQLService/Query checks its own. query_database also
// attaches one, without asking, when the client cannot show the form.
type MCPConfirmedDecision struct {
	// Procedure is the connect procedure confirmed, such as
	// /bytebase.v1.IssueService/ApproveIssue.
	Procedure string
	// Resource is the name of the resource the write changes, such as
	// projects/{project}/issues/{issue}.
	Resource string
	// IssueUpdateTime is, for an issue decision, the issue's update time when the
	// user confirmed. The review workflow refuses the decision when it no longer
	// matches.
	IssueUpdateTime time.Time
	// Actions are the actions the form covered. The gate refuses a request that
	// needs another one.
	Actions []MCPAction
	// Request is MCPRequestDigest of the request the user confirmed, for a tool
	// that confirms a request the agent wrote. A tool that builds its own request
	// sets Resource instead.
	Request []byte
	// Digest is what the procedure's handler checks before it acts. For a SQL
	// request it is MCPStatementDigest of the request the user confirmed. For
	// a change that replaces a stored value it is MCPValueDigest of the value
	// the user saw, and the handler refuses the write when the value it reads
	// under the write's lock no longer matches.
	Digest []byte
	// Items are, for a batch of updates, the Digest of each one in the request's
	// order. An item the user saw created has none.
	Items [][]byte
	// Unasked is set when the client can show no form, so nobody confirmed and
	// the agent was told to ask in chat. Only a rollout accepts it.
	Unasked bool
	// ToolTest is set on a check the tool makes before it sends what the user
	// confirmed. The audit log records the change and not the check.
	ToolTest bool
}

// MCPConfirmationReason and MCPConfirmationDomain name the ErrorInfo
// SQLService/Query returns for an MCP request that may write and that the user
// has not confirmed. query_database asks the user when it receives one.
const (
	MCPConfirmationReason = "CONFIRMATION_REQUIRED"
	MCPConfirmationDomain = "bytebase.com"
)

// MCPStatementDigest identifies the SQL request a user confirms: the statement
// exactly as sent, the database, the default schema and the CosmosDB container.
// Each field is length prefixed, so no two requests share a digest by moving
// text between fields.
func MCPStatementDigest(statement, database, schema, container string) []byte {
	h := sha256.New()
	for _, field := range []string{statement, database, schema, container} {
		_, _ = h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(field))))
		_, _ = h.Write([]byte(field))
	}
	return h.Sum(nil)
}

// MCPValueDigest identifies a stored value as a confirmation shows it. The
// marshal is deterministic, so the MCP tool and the handler, in one process,
// get the same digest for equal messages.
func MCPValueDigest(value proto.Message) []byte {
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(value)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// MCPRequestDigest identifies a request the user confirms.
func MCPRequestDigest(request proto.Message) []byte {
	return MCPValueDigest(request)
}

// mcpConfirmedDecisionKey is unexported so that only code in this process can
// set the value; nothing a request carries can.
type mcpConfirmedDecisionKey struct{}

// WithMCPConfirmedDecision marks ctx as carrying decision.
func WithMCPConfirmedDecision(ctx context.Context, decision MCPConfirmedDecision) context.Context {
	return context.WithValue(ctx, mcpConfirmedDecisionKey{}, &decision)
}

// WithoutMCPConfirmedDecision returns ctx carrying no decision.
func WithoutMCPConfirmedDecision(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpConfirmedDecisionKey{}, (*MCPConfirmedDecision)(nil))
}

// MCPConfirmedDecisionFromContext returns the confirmed decision ctx carries.
func MCPConfirmedDecisionFromContext(ctx context.Context) (MCPConfirmedDecision, bool) {
	decision, ok := ctx.Value(mcpConfirmedDecisionKey{}).(*MCPConfirmedDecision)
	if !ok || decision == nil {
		return MCPConfirmedDecision{}, false
	}
	return *decision, true
}

// WithMCPDecisionToSettle returns ctx with its own copy of the decision it
// carries, and the function that replaces that copy. Settle it before anything
// that reads the decision runs, on the same goroutine.
func WithMCPDecisionToSettle(ctx context.Context) (context.Context, func(MCPConfirmedDecision)) {
	decision, ok := MCPConfirmedDecisionFromContext(ctx)
	if !ok {
		return ctx, func(MCPConfirmedDecision) {}
	}
	return context.WithValue(ctx, mcpConfirmedDecisionKey{}, &decision), func(settled MCPConfirmedDecision) { decision = settled }
}

// mcpRolloutMetadataKey is the ErrorInfo metadata key that holds an MCPRollout.
const mcpRolloutMetadataKey = "rollout"

// MCPRollout is what the form that asks before a rollout runs shows. The
// handler that refuses an unconfirmed rollout builds it.
type MCPRollout struct {
	Title        string   `json:"title"`
	Environments []string `json:"environments"`
	// Databases names the first databases, up to maxMCPRolloutDatabases.
	Databases     []string   `json:"databases"`
	DatabaseCount int        `json:"databaseCount"`
	RunTime       *time.Time `json:"runTime,omitempty"`
	// WithoutBackup counts the databases that change with no prior backup.
	WithoutBackup    int  `json:"withoutBackup"`
	ApprovedByPerson bool `json:"approvedByPerson"`
	ApprovalRequired bool `json:"approvalRequired"`
	// NoIssue is set when the plan has no issue that could be approved.
	NoIssue bool `json:"noIssue"`
	// StartsNow is false for a rollout that is created and starts no task.
	StartsNow bool `json:"startsNow"`
	// Digest covers the request, the plan, its tasks and its approval.
	Digest []byte `json:"digest"`
}

const maxMCPRolloutDatabases = 10

// AddDatabase counts a database and names it while there is room.
func (r *MCPRollout) AddDatabase(name string) {
	r.DatabaseCount++
	if len(r.Databases) < maxMCPRolloutDatabases {
		r.Databases = append(r.Databases, name)
	}
}

// MCPRolloutConfirmationRequired refuses a rollout the user has not confirmed.
func MCPRolloutConfirmationRequired(rollout *MCPRollout) error {
	return confirmationRequired(mcpRolloutMetadataKey, rollout,
		"this runs a rollout, and call_api cannot ask the user to confirm it: send the same operation and body with the administer_workspace tool")
}

// MCPRolloutToConfirm returns the rollout err asks the user to confirm, or nil
// when err is another error.
func MCPRolloutToConfirm(err error) *MCPRollout {
	var refusal *connect.Error
	if !errors.As(err, &refusal) {
		return nil
	}
	for _, detail := range refusal.Details() {
		if value, valueErr := connectproto.UnmarshalErrorDetail(detail); valueErr == nil {
			if info, ok := value.(*errdetails.ErrorInfo); ok {
				if rollout := MCPRolloutFromErrorInfo(info); rollout != nil {
					return rollout
				}
			}
		}
	}
	return nil
}

// MCPRolloutFromErrorInfo returns the rollout info describes, or nil.
func MCPRolloutFromErrorInfo(info *errdetails.ErrorInfo) *MCPRollout {
	return confirmationFrom[MCPRollout](info, mcpRolloutMetadataKey)
}

// mcpChangeMetadataKey is the ErrorInfo metadata key that holds an MCPChange.
const mcpChangeMetadataKey = "change"

// MCPChange is what the general confirmation form shows. The server builds it
// from the request and what is stored, and builds it again when the confirmed
// request arrives.
type MCPChange struct {
	// Title is the action and the one resource it is about, with no question
	// mark, such as Archive project "hr".
	Title string `json:"title"`
	// Verb labels the choice that makes the change.
	Verb    string      `json:"verb"`
	Facts   []MCPFact   `json:"facts"`
	Actions []MCPAction `json:"actions"`
	// Digest covers the request, everything the form shows, and the stored value
	// the request replaces.
	Digest []byte `json:"digest"`
}

// MCPFact is one line of the form. One that Leads stays in the message, because
// some clients cut the rows under the choice: what the change deletes, turns off
// or gives access to, and every warning.
type MCPFact struct {
	Text  string `json:"text"`
	Leads bool   `json:"leads,omitempty"`
	// Items are the names Text counts.
	Items []string `json:"items,omitempty"`
	// MayCut lets a form with no room for every item say how many more there are.
	MayCut bool `json:"mayCut,omitempty"`
	// Minor lets a form with no room for it in the message leave out that it is
	// under the choice: a label, or a limit on what the change gives.
	Minor bool `json:"minor,omitempty"`
}

// Line is the fact with every item.
func (f MCPFact) Line() string {
	if len(f.Items) == 0 {
		return f.Text
	}
	return f.Text + ": " + strings.Join(f.Items, ", ")
}

// MCPChangeConfirmationRequired refuses a change the user has not confirmed.
func MCPChangeConfirmationRequired(change *MCPChange) error {
	return confirmationRequired(mcpChangeMetadataKey, change,
		"the user confirms this change first, and call_api cannot ask them: send the same operation and body with the administer_workspace tool")
}

// MCPChangeFromErrorInfo returns the change info describes, or nil.
func MCPChangeFromErrorInfo(info *errdetails.ErrorInfo) *MCPChange {
	return confirmationFrom[MCPChange](info, mcpChangeMetadataKey)
}

// mcpFormPreviewKey is unexported for the reason mcpConfirmedDecisionKey is.
type mcpFormPreviewKey struct{}

// WithMCPFormPreview marks a request sent to learn what its form shows. The
// gate lets it through unconfirmed, and what asks then refuses it with the form.
// A tool whose own form covers the request names that form's actions, and their
// rows are checked in place of the ones the request alone would ask under.
func WithMCPFormPreview(ctx context.Context, covered ...MCPAction) context.Context {
	return context.WithValue(ctx, mcpFormPreviewKey{}, covered)
}

// IsMCPFormPreview reports whether ctx carries WithMCPFormPreview's mark.
func IsMCPFormPreview(ctx context.Context) bool {
	_, ok := ctx.Value(mcpFormPreviewKey{}).([]MCPAction)
	return ok
}

// MCPFormPreviewActions returns the actions the preview named, if any.
func MCPFormPreviewActions(ctx context.Context) []MCPAction {
	covered, ok := ctx.Value(mcpFormPreviewKey{}).([]MCPAction)
	if !ok {
		return nil
	}
	return covered
}

// mcpAnsweredKey is unexported for the reason mcpConfirmedDecisionKey is.
type mcpAnsweredKey struct{}

// WithMCPAnswered marks a request the user has answered a form about. One that
// no longer asks is refused, since it is not what they answered.
func WithMCPAnswered(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpAnsweredKey{}, true)
}

// IsMCPAnswered reports whether ctx carries WithMCPAnswered's mark.
func IsMCPAnswered(ctx context.Context) bool {
	answered, ok := ctx.Value(mcpAnsweredKey{}).(bool)
	return ok && answered
}

func confirmationRequired(key string, shown any, message string) error {
	encoded, err := json.Marshal(shown)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to describe the change: %v", err).WithCause(err)
	}
	detail, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{
		Reason:   MCPConfirmationReason,
		Domain:   MCPConfirmationDomain,
		Metadata: map[string]string{key: string(encoded)},
	})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to describe the change: %v", err).WithCause(err)
	}
	refusal := connect.NewError(connect.CodeFailedPrecondition, message)
	refusal = refusal.WithDetail(detail)
	return refusal
}

func confirmationFrom[T any](info *errdetails.ErrorInfo, key string) *T {
	encoded, ok := info.GetMetadata()[key]
	if !ok || info.GetDomain() != MCPConfirmationDomain || info.GetReason() != MCPConfirmationReason {
		return nil
	}
	shown := new(T)
	if json.Unmarshal([]byte(encoded), shown) != nil {
		return nil
	}
	return shown
}

package v1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpConfirmInterceptor asks before an MCP request that needs the user's
// confirmation and that no tool has a form of its own for. It refuses the
// request with what the form shows, and lets it through once a confirmation
// matches what the form would show now. It is innermost, so nobody is asked
// about a request that another check refuses.
type mcpConfirmInterceptor struct {
	forms *mcpForms
}

// newMCPConfirmInterceptor returns the confirmation check of the internal MCP
// chain. It must run after the gate, the project limit and the permission check.
func newMCPConfirmInterceptor(stores *store.Store, licenseService *enterprise.LicenseService, iamManager *iam.Manager, profile *config.Profile, sampleManager sample.Manager) connect.ServerInterceptor {
	return (&mcpConfirmInterceptor{forms: newMCPForms(stores, licenseService, iamManager, profile, sampleManager)}).intercept
}

func (in *mcpConfirmInterceptor) intercept(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		if !mcpSession(ctx) {
			return next(ctx, spec, stream)
		}
		// The handler's context is made before the request is read, and what the
		// user confirmed is known only after.
		ctx, settle := auth.WithMCPDecisionToSettle(ctx)
		return next(ctx, spec, &common.HookedStream{ServerStream: stream, OnReceive: func(msg any) error {
			request, ok := msg.(proto.Message)
			if !ok {
				return nil
			}
			// The permission check reported the handler reached. A question to the
			// user, a refusal or a panic here stops short of it.
			setHandlerReached(ctx, false)
			confirmed, err := in.confirm(ctx, spec.Procedure, request)
			if err != nil {
				return err
			}
			setHandlerReached(ctx, true)
			if decision, ok := auth.MCPConfirmedDecisionFromContext(confirmed); ok {
				settle(decision)
			}
			return nil
		}})
	}
}

// confirm returns the context request runs under, or why it does not run.
func (in *mcpConfirmInterceptor) confirm(ctx context.Context, procedure string, request proto.Message) (context.Context, error) {
	if err := in.forms.checkHandlerPermission(ctx, request); err != nil {
		return nil, err
	}
	if err := in.forms.refuseWhatTheConsoleDoesNotOffer(ctx, procedure, request); err != nil {
		return nil, err
	}
	change, stored, err := in.forms.describe(ctx, procedure, request)
	if err != nil {
		return nil, err
	}
	if change == nil {
		if auth.IsMCPAnswered(ctx) && !mcpHandlerAsks[procedure] {
			return nil, noLongerAsks()
		}
		// A tool's own form named the actions the gate could not settle.
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx); ok && confirmed.Procedure == procedure && !confirmed.Unasked {
			if err := refuseMCPActions(ctx, procedure, confirmed.Actions); err != nil {
				return nil, err
			}
		}
		return ctx, nil
	}
	return confirmMCPChange(ctx, procedure, request, change, stored)
}

// mcpHandlerAsks are the methods whose handler asks, since only it can tell
// whether anyone has to approve the request. Each calls refuseAnsweredRequest on
// every path that does not ask, before it writes.
var mcpHandlerAsks = map[string]bool{
	v1connect.AccessGrantServiceCreateAccessGrantProcedure: true,
	v1connect.IssueServiceCreateIssueProcedure:             true,
	v1connect.IssueServiceUpdateIssueProcedure:             true,
	v1connect.IssueServiceRetryIssueApprovalProcedure:      true,
}

// noLongerAsks asks about a change with no digest, which matches no answer.
func noLongerAsks() error {
	return auth.MCPChangeConfirmationRequired(&auth.MCPChange{})
}

// confirmMCPChange returns the context the write runs under, or the refusal that
// asks the user about change. stored is the value the request replaces, if any:
// the handler compares it again under its lock.
func confirmMCPChange(ctx context.Context, procedure string, request proto.Message, change *auth.MCPChange, stored proto.Message) (context.Context, error) {
	change.Digest = mcpChangeDigest(change, request, stored)
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok || confirmed.Procedure != procedure || confirmed.Unasked {
		return nil, auth.MCPChangeConfirmationRequired(change)
	}
	if confirmed.Request == nil {
		// A tool with its own form confirmed it, and the gate has checked which
		// resource and actions that form covered.
		return ctx, nil
	}
	for _, action := range change.Actions {
		if !slices.Contains(confirmed.Actions, action) {
			return nil, auth.MCPChangeConfirmationRequired(change)
		}
	}
	if !bytes.Equal(confirmed.Request, auth.MCPRequestDigest(request)) || !bytes.Equal(confirmed.Digest, change.Digest) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "this request, or what it changes, is no longer what the user was asked about, so nothing changed")
	}
	confirmed.Digest = nil
	if stored != nil {
		confirmed.Digest = auth.MCPValueDigest(stored)
	}
	switch batch := stored.(type) {
	case *v1pb.BatchUpdateInstancesResponse:
		confirmed.Items = itemDigests(batch.GetInstances())
	case *v1pb.BatchUpdateDatabasesResponse:
		confirmed.Items = itemDigests(batch.GetDatabases())
	default:
	}
	return auth.WithMCPConfirmedDecision(ctx, confirmed), nil
}

// partlyDoneError is an error that ended a batch, with what the batch had done.
// [ErrorInterceptor] sends it as a header.
type partlyDoneError struct {
	error
	done string
}

func (e *partlyDoneError) Unwrap() error {
	return e.error
}

// partlyDone marks err, which ended a batch, with what the batch had done.
func partlyDone(ctx context.Context, err error, done string) error {
	if !mcpSession(ctx) {
		return err
	}
	return &partlyDoneError{error: err, done: done}
}

// savedItems says how many items a batch that saves them in order had saved.
func savedItems(ctx context.Context, err error, saved, total int) error {
	if saved == 0 {
		return err
	}
	return partlyDone(ctx, err, fmt.Sprintf("it saved %d of its %d items, in order", saved, total))
}

// itemDigests digests what each item of a batch replaces. One with no name
// replaces nothing.
func itemDigests[M interface {
	proto.Message
	GetName() string
}](items []M) [][]byte {
	digests := make([][]byte, len(items))
	for i, item := range items {
		if item.GetName() != "" {
			digests[i] = auth.MCPValueDigest(item)
		}
	}
	return digests
}

func mcpChangeDigest(change *auth.MCPChange, request, stored proto.Message) []byte {
	h := sha256.New()
	shown := *change
	shown.Digest = nil
	// A struct of strings always encodes.
	encoded, _ := json.Marshal(shown)
	_, _ = h.Write(encoded)
	_, _ = h.Write(auth.MCPRequestDigest(request))
	if stored != nil {
		_, _ = h.Write(auth.MCPValueDigest(stored))
	}
	return h.Sum(nil)
}

// storedAsConfirmed reports whether stored, read under the write's lock, is the
// value the user was shown. It is true for a request nobody confirmed, and for
// one whose confirmation names no stored value.
func storedAsConfirmed(ctx context.Context, stored proto.Message) bool {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	return !ok || confirmed.Digest == nil || bytes.Equal(confirmed.Digest, auth.MCPValueDigest(stored))
}

// confirmedAsCreate reports whether the user confirmed a general form that
// replaced nothing stored.
func confirmedAsCreate(ctx context.Context) bool {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	return ok && confirmed.Request != nil && confirmed.Digest == nil
}

// updateAsConfirmed returns the check a store update makes under its lock: the
// fields paths name, in the API value convert makes, are those the user saw. A
// convert that finds nothing, or a write that would undo another, returns nil.
// The check is nil for a request no general form confirmed.
func updateAsConfirmed[M any](ctx context.Context, paths []string, convert func(previous M) proto.Message) func(previous M) error {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok || confirmed.Request == nil {
		return nil
	}
	return func(previous M) error {
		stored := convert(previous)
		if stored == nil || confirmedAsCreate(ctx) || !storedAsConfirmed(ctx, onlyFields(stored, paths)) {
			return errStoredChangedSinceAsked()
		}
		return nil
	}
}

// createAsConfirmed refuses the create an update becomes when nothing is stored,
// if the user confirmed an update or was not asked because the update needed no
// confirmation.
func createAsConfirmed(ctx context.Context) error {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok && mcpSession(ctx) && !checkingOnly(ctx) {
		return connect.NewError(connect.CodeFailedPrecondition, "what this updates was deleted meanwhile, and the user confirms creating it again first, so nothing changed: send the request again to ask them")
	}
	if ok && confirmed.Request != nil && confirmed.Digest != nil {
		return errStoredChangedSinceAsked()
	}
	return nil
}

// withConfirmedItem returns the context the i-th update of a batch runs under.
func withConfirmedItem(ctx context.Context, i int) context.Context {
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	if !ok || i >= len(confirmed.Items) {
		return ctx
	}
	confirmed.Digest, confirmed.Items = confirmed.Items[i], nil
	return auth.WithMCPConfirmedDecision(ctx, confirmed)
}

// storeUpdateError passes on the refusal a check under the write's lock made.
func storeUpdateError(err error, otherwise func(error) error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	return otherwise(err)
}

func errStoredChangedSinceAsked() error {
	return connect.NewError(connect.CodeFailedPrecondition, "what this replaces changed after the user was asked, so it was not replaced")
}

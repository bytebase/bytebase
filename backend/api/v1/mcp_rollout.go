package v1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// mcpRolloutRequest is a request to create a rollout or run its tasks, as its
// handler has loaded it.
type mcpRolloutRequest struct {
	procedure string
	request   proto.Message
	project   *store.ProjectMessage
	plan      *store.PlanMessage
	issue     *store.IssueMessage
	// tasks are the ones the request runs or creates, and starting those it
	// starts at once.
	tasks, starting []*store.TaskMessage
	skipBackup      bool
	// runTime is when the started tasks run, or nil for at once.
	runTime *time.Time
}

// skipsApproval reports whether the project requires approval and the plan has
// no issue to approve. IssueRequiredForRollout has refused every such plan but a
// release's.
func (r *mcpRolloutRequest) skipsApproval() bool {
	return r.issue == nil && r.project.Setting.GetRequireIssueApproval()
}

// refuseUnconfirmedMCPRollout refuses an MCP request that runs tasks and that
// the user has not confirmed as it now stands.
func (s *RolloutService) refuseUnconfirmedMCPRollout(ctx context.Context, r *mcpRolloutRequest) error {
	if !mcpSession(ctx) || (len(r.starting) == 0 && !r.skipsApproval()) {
		return nil
	}
	if err := refuseMCPConfirmation(ctx, r.procedure, r.request); err != nil {
		return err
	}
	confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx)
	ok = ok && confirmed.Procedure == r.procedure
	if ok && confirmed.Unasked {
		if r.skipsApproval() {
			wayOut := mcpConsoleWayOut
			if _, ok := mcpStepName(ctx, auth.MCPStepCreateIssue); ok {
				wayOut = "Create an issue for the plan and have it approved, or perform this action signed in to the Bytebase console instead"
			}
			return permissionDeniedError(ctx, errors.New(
				"an MCP session may not roll out a plan with no issue without asking the user: this project requires issue approval, and this client cannot show the confirmation form. "+wayOut))
		}
		return nil
	}
	rollout, err := s.describeMCPRollout(ctx, r)
	if err != nil {
		return err
	}
	if !ok {
		return auth.MCPRolloutConfirmationRequired(rollout)
	}
	if !bytes.Equal(confirmed.Digest, rollout.Digest) {
		return connect.NewError(connect.CodeFailedPrecondition,
			"the plan, its tasks, its approval or this request changed after the user was asked, so nothing ran")
	}
	return nil
}

func (s *RolloutService) describeMCPRollout(ctx context.Context, r *mcpRolloutRequest) (*auth.MCPRollout, error) {
	rollout := &auth.MCPRollout{
		Title:            r.plan.Name,
		ApprovalRequired: r.project.Setting.GetRequireIssueApproval(),
		NoIssue:          r.issue == nil,
		StartsNow:        len(r.starting) > 0,
		RunTime:          r.runTime,
	}
	approved, err := approvedByPerson(r.issue, r.plan)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check who approved the issue: %v", err).WithCause(err)
	}
	rollout.ApprovedByPerson = approved

	seen := map[string]bool{}
	unprotected := map[string]bool{}
	shown := r.starting
	if len(shown) == 0 {
		shown = r.tasks
	}
	for _, task := range shown {
		if !slices.Contains(rollout.Environments, task.Environment) {
			rollout.Environments = append(rollout.Environments, task.Environment)
		}
		database := common.FormatDatabase(task.InstanceID, task.GetDatabaseName())
		if !seen[database] {
			seen[database] = true
			rollout.AddDatabase(database)
		}
		if task.Type != storepb.Task_DATABASE_MIGRATE || unprotected[database] {
			continue
		}
		backedUp, err := s.hasPriorBackup(ctx, task, r.skipBackup)
		if err != nil {
			return nil, err
		}
		if !backedUp {
			unprotected[database] = true
			rollout.WithoutBackup++
		}
	}
	if rollout.Digest, err = r.digest(); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to identify the rollout: %v", err).WithCause(err)
	}
	return rollout, nil
}

// digest identifies everything the form shows: the request, the plan, its
// approval, and each task with the state of its last run, so an answer that
// already ran the tasks does not run them again.
func (r *mcpRolloutRequest) digest() ([]byte, error) {
	h := sha256.New()
	write := func(field []byte) {
		_, _ = h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(field))))
		_, _ = h.Write(field)
	}
	message := func(m proto.Message) error {
		encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			return err
		}
		write(encoded)
		return nil
	}
	if err := message(r.request); err != nil {
		return nil, err
	}
	write([]byte(r.plan.Name))
	if err := message(r.plan.Config); err != nil {
		return nil, err
	}
	write([]byte(strconv.FormatBool(r.project.Setting.GetRequireIssueApproval())))
	if r.issue != nil {
		write([]byte(strconv.FormatInt(r.issue.UID, 10)))
		if err := message(r.issue.Payload.GetApproval()); err != nil {
			return nil, err
		}
	}
	for _, task := range r.tasks {
		lastRun := ""
		if task.UpdatedAt != nil {
			// Tells a second failed run from the one the user saw.
			lastRun = task.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		write([]byte(strings.Join([]string{
			strconv.FormatInt(task.ID, 10), task.InstanceID, task.GetDatabaseName(), task.Environment, task.LatestTaskRunStatus.String(), lastRun,
			strconv.FormatBool(slices.Contains(r.starting, task)),
		}, "\x00")))
		if err := message(task.Payload); err != nil {
			return nil, err
		}
	}
	return h.Sum(nil), nil
}

// startsIn reports whether the rollout was checked to start tasks in environment.
func (r *mcpRolloutRequest) startsIn(environment string) bool {
	return slices.ContainsFunc(r.starting, func(task *store.TaskMessage) bool { return task.Environment == environment })
}

// approvedByPerson reports whether someone approved the issue for the plan as
// it now stands. An issue no rule needs approved counts as approved elsewhere,
// but nobody approved it.
func approvedByPerson(issue *store.IssueMessage, plan *store.PlanMessage) (bool, error) {
	if issue == nil || len(issue.Payload.GetApproval().GetApprovalTemplate().GetFlow().GetRoles()) == 0 {
		return false, nil
	}
	return utils.CheckIssueApprovedForPlan(issue, plan)
}

// hasPriorBackup reports whether running task first backs up the rows it
// changes, as the task run executor decides it.
func (s *RolloutService) hasPriorBackup(ctx context.Context, task *store.TaskMessage, skipBackup bool) (bool, error) {
	if skipBackup || !task.Payload.GetEnablePriorBackup() {
		return false, nil
	}
	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &task.InstanceID})
	if err != nil {
		return false, connect.Errorf(connect.CodeInternal, "failed to get instance %s: %v", task.InstanceID, err).WithCause(err)
	}
	if instance == nil {
		return false, nil
	}
	_, ok := parser.Capability[omnianalysis.BackupGenerator](instance.Metadata.GetEngine())
	return ok, nil
}

// refuseUnconfirmedMCPRolloutCreation is refuseUnconfirmedMCPRollout for the
// tasks a CreateRollout is about to create. An environment set to roll out on
// its own starts its tasks at once.
func (s *RolloutService) refuseUnconfirmedMCPRolloutCreation(ctx context.Context, r *mcpRolloutRequest) error {
	if !mcpSession(ctx) {
		return nil
	}
	existing, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: r.project.Workspace, ProjectID: r.project.ResourceID, PlanID: &r.plan.UID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the plan's tasks: %v", err).WithCause(err)
	}
	r.tasks = store.MissingTasks(existing, r.tasks)
	if len(r.tasks) == 0 && r.plan.Config.GetHasRollout() {
		return nil
	}
	automatic := map[string]bool{}
	for _, task := range r.tasks {
		if task.Environment == "" {
			continue
		}
		if _, ok := automatic[task.Environment]; !ok {
			policy, err := s.store.GetRolloutPolicy(ctx, r.project.Workspace, task.Environment)
			if err != nil {
				return connect.Errorf(connect.CodeInternal, "failed to get rollout policy for environment %s: %v", task.Environment, err).WithCause(err)
			}
			automatic[task.Environment] = policy.GetAutomatic()
		}
		if automatic[task.Environment] {
			r.starting = append(r.starting, task)
		}
	}
	return s.refuseUnconfirmedMCPRollout(ctx, r)
}

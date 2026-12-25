package v1

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/review"
	"github.com/bytebase/bytebase/backend/component/webhook"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// RolloutService represents a service for managing rollout.
type RolloutService struct {
	v1connect.UnimplementedRolloutServiceHandler
	store          *store.Store
	dbFactory      *dbfactory.DBFactory
	bus            *bus.Bus
	webhookManager *webhook.Manager
	iamManager     *iam.Manager
}

var (
	errStaleRolloutApproval   = errors.New("cannot create rollout because issue approval is stale")
	errDraftIssueNotSubmitted = errors.New("cannot create rollout for a draft issue; submit it first")
	errRolloutIssueRequired   = errors.New("cannot create rollout because the project requires issue approval and the plan has no issue; create an issue for the plan and have it approved")
)

// IsStaleRolloutApprovalError reports whether rollout creation lost the approval-version race.
func IsStaleRolloutApprovalError(err error) bool {
	return errors.Is(err, errStaleRolloutApproval)
}

// IsDraftIssueNotSubmittedError reports whether rollout creation was blocked by a draft issue.
func IsDraftIssueNotSubmittedError(err error) bool {
	return errors.Is(err, errDraftIssueNotSubmitted)
}

// IsRolloutIssueRequiredError reports whether rollout creation was refused for a plan with no issue.
func IsRolloutIssueRequiredError(err error) bool {
	return errors.Is(err, errRolloutIssueRequired)
}

// NewRolloutService returns a rollout service instance.
func NewRolloutService(store *store.Store, dbFactory *dbfactory.DBFactory, bus *bus.Bus, webhookManager *webhook.Manager, iamManager *iam.Manager) *RolloutService {
	return &RolloutService{
		store:          store,
		dbFactory:      dbFactory,
		bus:            bus,
		webhookManager: webhookManager,
		iamManager:     iamManager,
	}
}

// GetRollout gets a rollout.
func (s *RolloutService) GetRollout(ctx context.Context, req *v1pb.GetRolloutRequest) (*v1pb.Rollout, error) {
	request := req
	projectID, planID, err := common.GetProjectIDPlanIDFromRolloutName(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectID)
	}

	// getRolloutWithTasks inlined
	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get plan: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout %d not found in project %s", planID, projectID)
	}
	// Check if the plan has a rollout
	if plan.Config == nil || !plan.Config.HasRollout {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout %d not found in project %s", planID, projectID)
	}

	tasks, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get tasks: %v", err).WithCause(err)
	}

	// Get environment order.
	environments, err := s.store.GetEnvironment(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get environments: %v", err).WithCause(err)
	}
	environmentOrderMap := common.EnvironmentOrderMap(environments.GetEnvironments())

	rolloutV1, err := convertToRollout(project, plan, tasks, environmentOrderMap)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert to rollout: %v", err).WithCause(err)
	}
	return rolloutV1, nil
}

// ListRollouts lists rollouts.
func (s *RolloutService) ListRollouts(ctx context.Context, req *v1pb.ListRolloutsRequest) (*v1pb.ListRolloutsResponse, error) {
	request := req
	projectID, err := common.GetProjectID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectID)
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   request.PageToken,
		limit:   int(request.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	// Filter plans to only those with rollouts (tasks).
	hasRollout := true
	findPlan := &store.FindPlanMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ProjectID:  projectID,
		Limit:      &limitPlusOne,
		Offset:     &offset.offset,
		HasRollout: &hasRollout,
	}
	if err := buildRolloutFindWithFilter(findPlan, request.Filter); err != nil {
		return nil, err
	}
	plans, err := s.store.ListPlans(ctx, findPlan)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list plans: %v", err).WithCause(err)
	}

	var nextPageToken string
	if len(plans) == limitPlusOne {
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		plans = plans[:offset.limit]
	}

	// Batch load all tasks for all plans to avoid N+1 queries
	planIDs := make([]int64, len(plans))
	for i, plan := range plans {
		planIDs[i] = plan.UID
	}
	var allTasks []*store.TaskMessage
	if len(planIDs) > 0 {
		var err error
		allTasks, err = s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanIDs: &planIDs})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to list tasks: %v", err).WithCause(err)
		}
	}

	// Group tasks by plan ID
	tasksByPlanID := make(map[int64][]*store.TaskMessage)
	for _, task := range allTasks {
		tasksByPlanID[task.PlanID] = append(tasksByPlanID[task.PlanID], task)
	}

	// Get environment order once for all rollouts.
	environments, err := s.store.GetEnvironment(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get environments: %v", err).WithCause(err)
	}
	environmentOrderMap := common.EnvironmentOrderMap(environments.GetEnvironments())

	// Convert plans and their tasks to rollouts
	rollouts := []*v1pb.Rollout{}
	for _, plan := range plans {
		tasks := tasksByPlanID[plan.UID]
		rollout, err := convertToRollout(project, plan, tasks, environmentOrderMap)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to convert to rollout: %v", err).WithCause(err)
		}
		rollouts = append(rollouts, rollout)
	}

	return &v1pb.ListRolloutsResponse{
		Rollouts:      rollouts,
		NextPageToken: nextPageToken,
	}, nil
}

// buildRolloutFindWithFilter builds the filter for rollout find.
func buildRolloutFindWithFilter(planFind *store.FindPlanMessage, filter string) error {
	if filter == "" {
		return nil
	}

	filterQ, err := store.GetListRolloutFilter(filter)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	planFind.FilterQ = filterQ
	return nil
}

// CreateRollout creates a rollout from plan.
func (s *RolloutService) CreateRollout(ctx context.Context, req *v1pb.CreateRolloutRequest) (*v1pb.Rollout, error) {
	request := req
	projectID, planID, err := common.GetProjectIDPlanID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project not found for id: %v", projectID)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, UID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get plan: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "plan %d not found in project %s", planID, projectID)
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	// Fetch issue associated with this plan (if any)
	issue, err := s.store.GetIssue(ctx, &store.FindIssueMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ProjectIDs: []string{projectID},
		PlanUID:    &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find issue: %v", err).WithCause(err)
	}
	if issue != nil && issue.Payload.GetDraft() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errDraftIssueNotSubmitted.Error()).WithCause(errDraftIssueNotSubmitted)
	}

	// Check permission: allow if user has bb.rollouts.create permission
	hasPermission, err := s.iamManager.CheckPermission(ctx, permission.RolloutsCreate, user, common.GetWorkspaceIDFromContext(ctx), project.ResourceID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check permission: %v", err).WithCause(err)
	}

	if !hasPermission {
		return nil, permissionDeniedError(ctx, errors.New("permission denied to create rollout"))
	}

	if issue == nil && review.IssueRequiredForRollout(project, plan) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errRolloutIssueRequired.Error()).WithCause(errRolloutIssueRequired)
	}
	if project.Setting.RequireIssueApproval && issue != nil {
		approved, err := utils.CheckIssueApprovedForPlan(issue, plan)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to check if the issue is approved: %v", err).WithCause(err)
		}
		if !approved {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "cannot create rollout because issue approval is required but the issue is not approved")
		}
	}

	tasks, err := GetPipelineCreate(ctx, s.store, plan.Config.GetSpecs(), project.ResourceID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get pipeline create: %v", err).WithCause(err)
	}
	if isChangeDatabasePlan(plan.Config.GetSpecs()) {
		tasks, err = filterTasksByStage(tasks, request.Target)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to filter tasks with stage id: %v", err).WithCause(err)
		}
	}

	if err := refuseRolloutTasksOutsideMCPProjects(ctx, s.store, tasks); err != nil {
		return nil, err
	}

	rollout := &mcpRolloutRequest{
		procedure: v1connect.RolloutServiceCreateRolloutProcedure,
		request:   request,
		project:   project,
		plan:      plan,
		issue:     issue,
		tasks:     tasks,
	}
	if err := s.refuseUnconfirmedMCPRolloutCreation(ctx, rollout); err != nil {
		return nil, err
	}

	attachReleaseStates(ctx, s.store, s.store, tasks)

	mayStart := func(string) bool { return true }
	if mcpSession(ctx) {
		// The policies are read again below, and may start more than was checked.
		mayStart = rollout.startsIn
	}
	if err := createRolloutStarting(ctx, s.store, user.Email, plan, issue, project, tasks, mayStart); err != nil {
		if IsStaleRolloutApprovalError(err) || IsDraftIssueNotSubmittedError(err) || IsRolloutIssueRequiredError(err) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
		}
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	tasks, err = s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get tasks: %v", err).WithCause(err)
	}

	// Get environment order.
	environments, err := s.store.GetEnvironment(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get environments: %v", err).WithCause(err)
	}
	environmentOrderMap := common.EnvironmentOrderMap(environments.GetEnvironments())

	rolloutV1, err := convertToRollout(project, plan, tasks, environmentOrderMap)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert to rollout: %v", err).WithCause(err)
	}

	// Tickle the pending task run scheduler.
	bus.Tickle(s.bus.TaskRunPendingTickleChan)

	return rolloutV1, nil
}

// ListTaskRuns lists rollout task runs.
func (s *RolloutService) ListTaskRuns(ctx context.Context, req *v1pb.ListTaskRunsRequest) (*v1pb.ListTaskRunsResponse, error) {
	request := req
	projectID, planID, maybeStageID, maybeTaskID, err := common.GetProjectIDPlanIDMaybeStageIDMaybeTaskID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %v not found", projectID)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get rollout: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout %d not found in project %s", planID, projectID)
	}
	// An unspecified page_size means the maximum rather than the usual 10: the
	// wildcard parent reads a whole rollout, and bytebase-action binaries
	// inside their compatibility window read it in one unpaginated call.
	const maxPageSize = 1000
	requestedPageSize := int(request.PageSize)
	if requestedPageSize <= 0 {
		requestedPageSize = maxPageSize
	}
	offset, err := parseLimitAndOffset(&pageSize{
		token:   request.PageToken,
		limit:   requestedPageSize,
		maximum: maxPageSize,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1
	taskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ProjectID:   projectID,
		PlanUID:     &planID,
		Environment: maybeStageID,
		TaskUID:     maybeTaskID,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list task runs: %v", err).WithCause(err)
	}
	var nextPageToken string
	if len(taskRuns) == limitPlusOne {
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		taskRuns = taskRuns[:offset.limit]
	}

	return &v1pb.ListTaskRunsResponse{
		TaskRuns:      convertToTaskRuns(taskRuns),
		NextPageToken: nextPageToken,
	}, nil
}

// classifyRolloutError maps what the review workflow refused a rollout for
// onto the answers a caller acts on: the issue is still a draft, the plan
// needs an issue, or the approval the rollout was built on is no longer
// current. Anything else is passed through as it came.
func classifyRolloutError(err error) error {
	if errors.Is(err, errStaleRolloutApproval) {
		return errStaleRolloutApproval
	}
	var workflowErr *review.Error
	if errors.As(err, &workflowErr) {
		switch workflowErr.Reason {
		case review.ReasonDraftIssue:
			return errDraftIssueNotSubmitted
		case review.ReasonIssueRequired:
			return errRolloutIssueRequired
		case review.ReasonApprovalRequired, review.ReasonStaleInput:
			return errStaleRolloutApproval
		default:
		}
	}
	return err
}

// CreateRolloutAndPendingTasks creates rollout tasks and pending task runs.
func CreateRolloutAndPendingTasks(
	ctx context.Context,
	s *store.Store,
	userEmail string,
	plan *store.PlanMessage,
	issue *store.IssueMessage,
	project *store.ProjectMessage,
	tasks []*store.TaskMessage,
) error {
	return createRolloutStarting(ctx, s, userEmail, plan, issue, project, tasks, func(string) bool { return true })
}

// createRolloutStarting starts tasks only in the environments mayStart
// accepts, of those that roll out on their own.
func createRolloutStarting(
	ctx context.Context,
	s *store.Store,
	userEmail string,
	plan *store.PlanMessage,
	issue *store.IssueMessage,
	project *store.ProjectMessage,
	tasks []*store.TaskMessage,
	mayStart func(environment string) bool,
) error {
	if issue != nil && issue.Payload.GetDraft() {
		return errDraftIssueNotSubmitted
	}
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, project.Workspace)

	result, err := review.NewWorkflow(s).CreateRollout(ctx, review.CreateRolloutInput{
		Workspace: project.Workspace,
		ProjectID: project.ResourceID,
		PlanUID:   plan.UID,
		BuildTasks: func(ctx context.Context, currentPlan *store.PlanMessage, _ *store.ProjectMessage) ([]*store.TaskMessage, error) {
			if currentPlan.Config.GetApprovalInputVersion() != plan.Config.GetApprovalInputVersion() {
				return nil, errStaleRolloutApproval
			}
			if tasks != nil {
				return tasks, nil
			}
			created, err := GetPipelineCreate(ctx, s, currentPlan.Config.GetSpecs(), project.ResourceID)
			if err != nil {
				return nil, errors.Wrap(err, "failed to get pipeline create for rollout creation")
			}
			attachReleaseStates(ctx, s, s, created)
			return created, nil
		},
	})
	if err != nil {
		return classifyRolloutError(err)
	}
	tasks = result.Tasks
	issue = result.Issue

	// Update issue status to DONE when rollout is created
	completeIssue := false
	for _, event := range result.Events {
		if _, ok := event.(review.CompleteRolloutIssueEvent); ok {
			completeIssue = true
		}
	}
	if issue != nil && completeIssue {
		newStatus := storepb.Issue_DONE
		updatedIssue, err := s.UpdateIssue(ctx, issue.ProjectID, issue.UID, &store.UpdateIssueMessage{Status: &newStatus})
		if err != nil {
			return errors.Wrapf(err, "failed to update issue %q's status", issue.Title)
		}

		if _, err := s.CreateIssueComments(ctx, userEmail, &store.IssueCommentMessage{
			ProjectID: issue.ProjectID,
			IssueUID:  issue.UID,
			Payload: &storepb.IssueCommentPayload{
				Event: &storepb.IssueCommentPayload_IssueUpdate_{
					IssueUpdate: &storepb.IssueCommentPayload_IssueUpdate{
						FromStatus: &issue.Status,
						ToStatus:   &updatedIssue.Status,
					},
				},
			},
		}); err != nil {
			return errors.Wrapf(err, "failed to create issue comment after changing the issue status")
		}
	}

	// Check if we should auto-rollout
	envPolicies := make(map[string]*storepb.RolloutPolicy)
	var taskRuns []*store.TaskRunMessage
	for _, task := range tasks {
		// Skip if environment is empty (should not happen for rollout tasks usually)
		if task.Environment == "" {
			continue
		}

		policy, ok := envPolicies[task.Environment]
		if !ok {
			var err error
			policy, err = s.GetRolloutPolicy(ctx, project.Workspace, task.Environment)
			if err != nil {
				// Don't error out entirely just because policy fetch failed for one env, but logging/continuing is better.
				// However, here we don't have logger injected easily.
				// Since this is a shared util, returning error might abort the whole op.
				// The original code in rollout_creator.go logged error and continued.
				// We should probably log error and continue here too.
				// But we don't have a logger here.
				// Let's assume store failure is critical enough or rare enough.
				// Actually, `rollout_creator.go` imported `log`.
				// Here we can import `log/slog` or use `common/log`.
				// But `apiv1` usually returns error.
				// If we error here, we stop processing other tasks.
				// Let's try to fetch policy. If fails, we can't determine auto-rollout.
				// Returning error seems safer than silently ignoring?
				// But the original code `continue`d.
				// Let's return error for now to be safe, or maybe swallow if it's transient?
				// To match original behavior: log and continue. Use `slog`.
				return errors.Wrapf(err, "failed to get rollout policy for environment %s", task.Environment)
			}
			envPolicies[task.Environment] = policy
		}

		if policy.Automatic && mayStart(task.Environment) {
			taskRuns = append(taskRuns, &store.TaskRunMessage{
				TaskUID:   task.ID,
				ProjectID: task.ProjectID,
			})
		}
	}
	// System-generated task runs for auto-rollout.
	if err := s.CreatePendingTaskRuns(ctx, "", taskRuns...); err != nil {
		return errors.Wrap(err, "failed to create pending task runs")
	}
	return nil
}

// GetTaskRun gets a task run.
func (s *RolloutService) GetTaskRun(ctx context.Context, req *v1pb.GetTaskRunRequest) (*v1pb.TaskRun, error) {
	request := req
	projectID, planID, _, _, taskRunUID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get rollout: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout %d not found in project %s", planID, projectID)
	}

	taskRun, err := s.store.GetTaskRunV1(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &taskRunUID,
		PlanUID:   &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get task run: %v", err).WithCause(err)
	}
	if taskRun == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "task run %d not found in rollout %d", taskRunUID, planID)
	}

	return convertToTaskRun(taskRun), nil
}

func (s *RolloutService) GetTaskRunLog(ctx context.Context, req *v1pb.GetTaskRunLogRequest) (*v1pb.TaskRunLog, error) {
	request := req
	projectID, planID, _, _, taskRunUID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(request.Parent)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get task run uid: %v", err).WithCause(err)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get plan: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "plan %d not found in project %s", planID, projectID)
	}

	// The entries are read before the task run's purged mark. In the other order, a
	// purge in between would return a log without statements and without the mark.
	logs, err := s.store.ListTaskRunLogs(ctx, projectID, taskRunUID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to list task run logs: %v", err).WithCause(err)
	}

	taskRun, err := s.store.GetTaskRunV1(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &taskRunUID,
		PlanUID:   &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get task run: %v", err).WithCause(err)
	}
	if taskRun == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "task run %d not found in plan %d", taskRunUID, planID)
	}
	return convertToTaskRunLog(request.Parent, taskRun, logs), nil
}

func (s *RolloutService) GetTaskRunSession(ctx context.Context, req *v1pb.GetTaskRunSessionRequest) (*v1pb.TaskRunSession, error) {
	request := req
	projectID, planID, _, taskUID, taskRunUID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(request.Parent)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get task run uid: %v", err).WithCause(err)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get plan: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "plan %d not found in project %s", planID, projectID)
	}

	tasks, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, ID: &taskUID, PlanID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get task: %v", err).WithCause(err)
	}
	if len(tasks) == 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "task %d not found in plan %d", taskUID, planID)
	}
	task := tasks[0]

	taskRun, err := s.store.GetTaskRunV1(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &taskRunUID,
		TaskUID:   &taskUID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get task run: %v", err).WithCause(err)
	}
	if taskRun == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "task run %d not found in task %d", taskRunUID, taskUID)
	}

	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &task.InstanceID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get instance: %v", err).WithCause(err)
	}

	driver, err := s.dbFactory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get driver: %v", err).WithCause(err)
	}
	defer driver.Close(ctx)

	reader, ok := db.As[odriver.ActivityReader](driver)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "failed to get session: session monitoring is only supported for PostgreSQL and CockroachDB")
	}
	activity, err := reader.Activity(ctx, db.TaskRun{ProjectID: projectID, UID: taskRunUID}.ApplicationName())
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get session: %v", err).WithCause(err)
	}
	session := convertToTaskRunSession(activity)
	session.Name = request.Parent + "/session"

	return session, nil
}

// BatchRunTasks runs tasks in batch.
func (s *RolloutService) BatchRunTasks(ctx context.Context, req *v1pb.BatchRunTasksRequest) (*v1pb.BatchRunTasksResponse, error) {
	request := req
	if len(request.Tasks) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "The tasks in request cannot be empty")
	}
	projectID, planID, _, err := common.GetProjectIDPlanIDMaybeStageID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %v not found", projectID)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find plan for rollout: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout (plan) %v not found", planID)
	}

	issueN, err := s.store.GetIssue(ctx, &store.FindIssueMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ProjectIDs: []string{projectID},
		PlanUID:    &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find issue: %v", err).WithCause(err)
	}

	// Parse requested task IDs and group by their environment
	taskEnvironments := map[string][]int64{}
	taskIDsToRunMap := map[int64]bool{}
	for _, task := range request.Tasks {
		_, _, stageID, taskID, err := common.GetProjectIDPlanIDStageIDTaskID(task)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		environment := formatEnvironmentFromStageID(stageID)
		taskEnvironments[environment] = append(taskEnvironments[environment], taskID)
		taskIDsToRunMap[taskID] = true
	}
	if len(taskEnvironments) > 1 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "tasks should be in the same environment")
	}

	// Get the environment for the tasks to run
	var environmentToRun string
	for env := range taskEnvironments {
		environmentToRun = env
		break
	}

	// Get all tasks in the same environment
	stageToRunTasks, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanID: &planID, Environment: &environmentToRun})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list tasks: %v", err).WithCause(err)
	}
	if len(stageToRunTasks) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "No tasks to run in the stage")
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	ok, err = s.canUserRunEnvironmentTasks(ctx, user, project, issueN, environmentToRun, plan.Creator)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check if the user can run tasks: %v", err).WithCause(err)
	}
	if !ok {
		return nil, permissionDeniedError(ctx, errors.New("Not allowed to run tasks"))
	}

	if issueN == nil && review.IssueRequiredForRollout(project, plan) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "cannot run the tasks because the project requires issue approval and the plan has no issue")
	}
	// Check if issue approval is required according to the project settings
	if project.Setting.RequireIssueApproval && issueN != nil {
		approved, err := utils.CheckIssueApprovedForPlan(issueN, plan)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to check if the issue is approved: %v", err).WithCause(err)
		}
		if !approved {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "cannot run the tasks because issue approval is required but the issue is not approved")
		}
	}

	var taskRunCreates []*store.TaskRunMessage
	var tasksToRun []*store.TaskMessage
	var runTime *time.Time
	if request.GetRunTime() != nil {
		t := request.GetRunTime().AsTime()
		runTime = &t
	}
	for _, task := range stageToRunTasks {
		if !taskIDsToRunMap[task.ID] {
			continue
		}
		if task.Payload.GetSkipped() {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "task %d has been skipped and cannot be run", task.ID)
		}

		create := &store.TaskRunMessage{
			TaskUID:   task.ID,
			ProjectID: projectID,
			RunAt:     runTime,
		}
		if request.GetSkipPriorBackup() {
			create.PayloadProto = &storepb.TaskRunPayload{
				SkipPriorBackup: true,
			}
		}
		taskRunCreates = append(taskRunCreates, create)
		tasksToRun = append(tasksToRun, task)
	}
	if err := s.refuseUnconfirmedMCPRollout(ctx, &mcpRolloutRequest{
		procedure:  v1connect.RolloutServiceBatchRunTasksProcedure,
		request:    request,
		project:    project,
		plan:       plan,
		issue:      issueN,
		tasks:      tasksToRun,
		starting:   tasksToRun,
		skipBackup: request.GetSkipPriorBackup(),
		runTime:    runTime,
	}); err != nil {
		return nil, err
	}
	slices.SortFunc(taskRunCreates, func(a, b *store.TaskRunMessage) int {
		switch {
		case a.TaskUID < b.TaskUID:
			return -1
		case a.TaskUID > b.TaskUID:
			return 1
		default:
			return 0
		}
	})

	// Reset notification state so the user gets fresh feedback on this retry.
	// Placed AFTER all validation (auth, approval, task parse) so a rejected
	// request leaves the dedup ledger untouched, but BEFORE
	// CreatePendingTaskRuns so the pending-task scheduler — which polls
	// independently on its own ticker — cannot observe the new task_run rows
	// before the stale plan_webhook_delivery row is cleared. Without this
	// ordering, a fast-failing retry could be picked up, fail, and try to
	// claim PIPELINE_FAILED against the stale row (ON CONFLICT DO NOTHING),
	// and the API's later reset would clear the row with no pending event
	// left to re-fire. Errors are logged and swallowed so a transient DB
	// hiccup doesn't fail the user-facing run request.
	if err := s.store.ResetPlanWebhookDelivery(ctx, projectID, planID); err != nil {
		slog.Error("failed to reset plan webhook delivery", log.BBError(err))
	}

	if err := s.store.CreatePendingTaskRuns(ctx, user.Email, taskRunCreates...); err != nil {
		if common.ErrorCode(err) == common.Conflict {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to create pending task runs, error %v", err)
	}

	// Tickle the pending task run scheduler.
	bus.Tickle(s.bus.TaskRunPendingTickleChan)

	return &v1pb.BatchRunTasksResponse{}, nil
}

// BatchSkipTasks skips tasks in batch.
func (s *RolloutService) BatchSkipTasks(ctx context.Context, req *v1pb.BatchSkipTasksRequest) (*v1pb.BatchSkipTasksResponse, error) {
	request := req
	// Reject empty input early. Without this guard the request would skip the
	// task-parse loop, the environmentSet-based permission check, and arrive
	// at a no-op store.BatchSkipTasks — but still run ResetPlanWebhookDelivery
	// and signal the completion check, mutating dedup state for a request that
	// did nothing. Mirrors the BatchRunTasks pattern.
	if len(request.Tasks) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "The tasks in request cannot be empty")
	}
	projectID, planID, _, err := common.GetProjectIDPlanIDMaybeStageID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %v not found", projectID)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find plan for rollout: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout (plan) %v not found", planID)
	}

	issueN, err := s.store.GetIssue(ctx, &store.FindIssueMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ProjectIDs: []string{projectID},
		PlanUID:    &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find issue: %v", err).WithCause(err)
	}

	tasks, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list tasks: %v", err).WithCause(err)
	}

	taskByID := make(map[int64]*store.TaskMessage)
	for _, task := range tasks {
		taskByID[task.ID] = task
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	var requestedTasks []*store.TaskMessage
	environmentSet := map[string]struct{}{}
	for _, task := range request.Tasks {
		_, _, _, taskID, err := common.GetProjectIDPlanIDStageIDTaskID(task)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		taskMsg, ok := taskByID[taskID]
		if !ok {
			return nil, connect.Errorf(connect.CodeNotFound, "task %v not found in the rollout", taskID)
		}
		requestedTasks = append(requestedTasks, taskMsg)
		environmentSet[taskMsg.Environment] = struct{}{}
	}

	for environment := range environmentSet {
		ok, err = s.canUserRunEnvironmentTasks(ctx, user, project, issueN, environment, plan.Creator)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to check if the user can skip tasks: %v", err).WithCause(err)
		}
		if !ok {
			return nil, permissionDeniedError(ctx, errors.Errorf("not allowed to skip tasks in environment %q", environment))
		}
	}

	var taskUIDs []int64
	for _, task := range requestedTasks {
		if task.Payload.GetSkipped() {
			continue
		}
		switch task.LatestTaskRunStatus {
		case storepb.TaskRun_NOT_STARTED, storepb.TaskRun_FAILED, storepb.TaskRun_CANCELED:
			taskUIDs = append(taskUIDs, task.ID)
		default:
			status := convertToTaskStatus(task.LatestTaskRunStatus, false)
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "task %d cannot be skipped in status %s", task.ID, status.String())
		}
	}
	if len(taskUIDs) == 0 {
		return &v1pb.BatchSkipTasksResponse{}, nil
	}

	if err := s.store.BatchSkipTasks(ctx, projectID, taskUIDs, request.Reason, user.Email); err != nil {
		if common.ErrorCode(err) == common.Conflict {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to skip tasks: %v", err).WithCause(err)
	}

	// Reset notification state so PIPELINE_COMPLETED can fire after skipping a
	// failed task (the BYT-9398 fix). Placed after authorization + the
	// successful BatchSkipTasks so a rejected request (auth fail, unknown
	// task, etc.) leaves the dedup ledger untouched. Must run before the
	// completion-check signal below so the async claim sees the cleared row.
	// Errors are logged and swallowed so a DB hiccup doesn't fail the
	// user-facing skip request.
	if err := s.store.ResetPlanWebhookDelivery(ctx, projectID, planID); err != nil {
		slog.Error("failed to reset plan webhook delivery", log.BBError(err))
	}

	// Signal to check if plan is complete and successful (may send PIPELINE_COMPLETED)
	s.bus.PlanCompletionCheckChan <- bus.PlanRef{ProjectID: projectID, PlanID: planID}

	return &v1pb.BatchSkipTasksResponse{}, nil
}

// BatchCancelTaskRuns cancels a list of task runs.
func (s *RolloutService) BatchCancelTaskRuns(ctx context.Context, req *v1pb.BatchCancelTaskRunsRequest) (*v1pb.BatchCancelTaskRunsResponse, error) {
	request := req
	if len(request.TaskRuns) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "task runs cannot be empty")
	}

	projectID, planID, stageID, _, err := common.GetProjectIDPlanIDStageIDMaybeTaskID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %v not found", projectID)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find plan for rollout: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "rollout (plan) %v not found", planID)
	}

	issueN, err := s.store.GetIssue(ctx, &store.FindIssueMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ProjectIDs: []string{projectID},
		PlanUID:    &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find issue: %v", err).WithCause(err)
	}

	// Require every task run to name the parent's stage so the single permission
	// check below covers the whole batch.
	var taskRunIDs []int64
	for _, taskRun := range request.TaskRuns {
		_, _, taskRunStageID, _, taskRunID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(taskRun)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		if taskRunStageID != stageID {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "task run %v is not in the specified stage %v", taskRun, stageID)
		}
		taskRunIDs = append(taskRunIDs, taskRunID)
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	environment := formatEnvironmentFromStageID(stageID)
	ok, err = s.canUserCancelEnvironmentTaskRun(ctx, user, project, issueN, environment, plan.Creator)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check if the user can run tasks: %v", err).WithCause(err)
	}
	if !ok {
		return nil, permissionDeniedError(ctx, errors.New("Not allowed to cancel tasks"))
	}

	// Confine the lookup to the plan and environment just authorized: the stage in
	// the request names is caller-supplied, so without this an ID from another
	// environment or plan in the same project would resolve and be canceled on
	// permission granted elsewhere. Reject rather than drop an out-of-scope ID —
	// the cancel below is driven by the requested IDs.
	taskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Workspace:   common.GetWorkspaceIDFromContext(ctx),
		ProjectID:   projectID,
		PlanUID:     &planID,
		Environment: &environment,
		UIDs:        &taskRunIDs,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list task runs: %v", err).WithCause(err)
	}
	foundTaskRunIDs := make(map[int64]bool, len(taskRuns))
	for _, taskRun := range taskRuns {
		foundTaskRunIDs[taskRun.ID] = true
	}
	for _, taskRunID := range taskRunIDs {
		if !foundTaskRunIDs[taskRunID] {
			return nil, connect.Errorf(connect.CodeNotFound, "task run %v not found in stage %v", taskRunID, stageID)
		}
	}

	for _, taskRun := range taskRuns {
		switch taskRun.Status {
		case storepb.TaskRun_PENDING:
		case storepb.TaskRun_AVAILABLE:
		case storepb.TaskRun_RUNNING:
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "taskRun %v is not pending, available or running", taskRun.ID)
		}
	}

	if err := s.store.BatchCancelTaskRuns(ctx, projectID, taskRunIDs); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to batch patch task run status to canceled: %v", err).WithCause(err)
	}

	// List again after the update: whatever is still RUNNING has started, possibly
	// since the first listing, and only its replica can cancel it.
	startedTaskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UIDs:      &taskRunIDs,
		Status:    new([]storepb.TaskRun_Status{storepb.TaskRun_RUNNING}),
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list started task runs: %v", err).WithCause(err)
	}
	var signals []*storepb.Signal
	for _, taskRun := range startedTaskRuns {
		if cancelFunc, ok := s.bus.RunningTaskRunsCancelFunc.Load(bus.TaskRunRef{ProjectID: projectID, ID: taskRun.ID}); ok {
			cancelFunc.(context.CancelFunc)()
		}
		signals = append(signals, &storepb.Signal{Type: storepb.Signal_CANCEL_TASK_RUN, Project: projectID, Uid: taskRun.ID})
	}
	// Broadcast the cancellations to all replicas for HA.
	if err := s.store.SendSignals(ctx, signals...); err != nil {
		slog.Warn("failed to send cancel signals", log.BBError(err))
	}

	// Note: Don't signal plan completion - canceling is interrupting execution, not completing the plan

	return &v1pb.BatchCancelTaskRunsResponse{}, nil
}

func (s *RolloutService) PreviewTaskRunRollback(ctx context.Context, req *v1pb.PreviewTaskRunRollbackRequest) (*v1pb.PreviewTaskRunRollbackResponse, error) {
	request := req
	projectID, planID, _, taskUID, taskRunUID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(request.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get task run uid: %v", err).WithCause(err)
	}

	plan, err := s.store.GetPlan(ctx, &store.FindPlanMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get plan: %v", err).WithCause(err)
	}
	if plan == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "plan %d not found in project %s", planID, projectID)
	}

	taskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		UID:       &taskRunUID,
		PlanUID:   &planID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list task runs: %v", err).WithCause(err)
	}
	if len(taskRuns) == 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "task run %v not found", taskRunUID)
	}
	if len(taskRuns) > 1 {
		return nil, connect.Errorf(connect.CodeInternal, "found multiple task runs with the same uid %v", taskRunUID)
	}

	taskRun := taskRuns[0]

	if taskRun.Status != storepb.TaskRun_DONE {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "task run %v is not done", taskRun.ID)
	}

	if taskRun.ResultProto == nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "task run %v has no result", taskRun.ID)
	}

	if !taskRun.ResultProto.HasPriorBackup {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "task run %v has no rollback", taskRun.ID)
	}

	// Get backup detail from task run logs.
	logs, err := s.store.ListTaskRunLogs(ctx, projectID, taskRunUID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list task run logs: %v", err).WithCause(err)
	}
	var backupDetail *storepb.PriorBackupDetail
	for _, log := range logs {
		if log.Payload.Type == storepb.TaskRunLog_PRIOR_BACKUP_END && log.Payload.PriorBackupEnd != nil {
			backupDetail = log.Payload.PriorBackupEnd.PriorBackupDetail
			break
		}
	}
	if backupDetail == nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "task run %v has no backup detail in logs", taskRun.ID)
	}

	tasks, err := s.store.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, ID: &taskUID, PlanID: &planID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get task: %v", err).WithCause(err)
	}
	if len(tasks) == 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "task %d not found in plan %d", taskUID, planID)
	}
	task := tasks[0]

	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &task.InstanceID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get instance: %v", err).WithCause(err)
	}

	sheetSha256 := task.Payload.GetSheetSha256()
	if sheetSha256 == "" {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "task %v has no sheet", task.ID)
	}
	sheet, err := s.store.GetSheetForProject(ctx, projectID, sheetSha256, true)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get sheet statements: %v", err).WithCause(err)
	}
	if sheet == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "sheet not found for task %v", task.ID)
	}
	statements := sheet.Statement

	var results []string
	for _, item := range backupDetail.Items {
		restore, err := generateRestoreSQL(ctx, instance.Metadata.GetEngine(), parser.Catalog(s.store, instance), store.IsObjectCaseSensitive(instance), statements, item)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to generate restore sql: %v", err).WithCause(err)
		}
		results = append(results, restore)
	}

	return &v1pb.PreviewTaskRunRollbackResponse{
		Statement: strings.Join(results, "\n"),
	}, nil
}

// generateRestoreSQL returns the SQL that restores the rows of a prior backup of script.
func generateRestoreSQL(ctx context.Context, engine storepb.Engine, catalog omnianalysis.Catalog, caseSensitive bool, script string, backupItem *storepb.PriorBackupDetail_Item) (string, error) {
	generator, ok := parser.Capability[omnianalysis.BackupGenerator](engine)
	if !ok {
		return "", errors.Errorf("engine %s is not supported", engine)
	}
	sourceDatabase, backupDatabase, err := backupItemDatabases(backupItem)
	if err != nil {
		return "", err
	}
	return generator.RestoreSQL(ctx, omnianalysis.RestoreRequest{
		Script:         script,
		SourceDatabase: sourceDatabase,
		SourceSchema:   backupItem.SourceTable.Schema,
		SourceTable:    backupItem.SourceTable.Table,
		BackupDatabase: backupDatabase,
		BackupSchema:   backupItem.TargetTable.Schema,
		BackupTable:    backupItem.TargetTable.Table,
		Start:          omnianalysis.Position{Line: int(backupItem.StartPosition.GetLine()), Column: int(backupItem.StartPosition.GetColumn())},
		End:            omnianalysis.Position{Line: int(backupItem.EndPosition.GetLine()), Column: int(backupItem.EndPosition.GetColumn())},
		CaseSensitive:  caseSensitive,
		Catalog:        catalog,
	})
}

// backupItemDatabases returns the IDs of a backup item's source and backup databases.
func backupItemDatabases(backupItem *storepb.PriorBackupDetail_Item) (string, string, error) {
	if backupItem == nil {
		return "", "", errors.New("backup item is nil")
	}
	if backupItem.SourceTable == nil {
		return "", "", errors.New("backup item source table is nil")
	}
	if backupItem.TargetTable == nil {
		return "", "", errors.New("backup item target table is nil")
	}
	_, _, source, err := common.GetDatabaseResourceName(backupItem.SourceTable.Database)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get source database ID for %s", backupItem.SourceTable.Database)
	}
	_, _, backup, err := common.GetDatabaseResourceName(backupItem.TargetTable.Database)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get target database ID for %s", backupItem.TargetTable.Database)
	}
	return source, backup, nil
}

func isChangeDatabasePlan(specs []*storepb.PlanConfig_Spec) bool {
	for _, spec := range specs {
		if spec.GetChangeDatabaseConfig() != nil {
			return true
		}
	}
	return false
}

// GetPipelineCreate gets a pipeline create message from a plan.
func GetPipelineCreate(ctx context.Context, s *store.Store, specs []*storepb.PlanConfig_Spec, projectID string) ([]*store.TaskMessage, error) {
	// Step 1 - transform database group specs.
	// Re-evaluate database groups live to pick up newly created databases.
	transformedSpecs, err := applyDatabaseGroupSpecTransformations(ctx, s, specs, projectID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to apply database group spec transformations")
	}

	// Step 2 - convert all task creates.
	var taskCreates []*store.TaskMessage
	for _, spec := range transformedSpecs {
		tcs, err := getTaskCreatesFromSpec(ctx, s, spec, projectID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get task creates from spec")
		}
		taskCreates = append(taskCreates, tcs...)
	}

	return taskCreates, nil
}

// filter pipelineCreate.Tasks using targetEnvironmentID.
func filterTasksByStage(tasks []*store.TaskMessage, targetEnvironment *string) ([]*store.TaskMessage, error) {
	if targetEnvironment == nil {
		return tasks, nil
	}
	if *targetEnvironment == "" {
		return nil, nil
	}
	targetEnvironmentID, err := common.GetEnvironmentID(*targetEnvironment)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get environment id from %q", *targetEnvironment)
	}

	// Filter tasks to only include those in allowed environments
	filteredTasks := []*store.TaskMessage{}
	for _, task := range tasks {
		if task.Environment == targetEnvironmentID {
			filteredTasks = append(filteredTasks, task)
		}
	}
	return filteredTasks, nil
}

func GetValidRolloutPolicyForEnvironment(ctx context.Context, stores *store.Store, workspaceID string, environment string) (*storepb.RolloutPolicy, error) {
	policy, err := stores.GetRolloutPolicy(ctx, workspaceID, environment)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get rollout policy for environment %s", environment)
	}
	return policy, nil
}

// canUserRunEnvironmentTasks returns if a user can run the tasks in an environment.
func (s *RolloutService) canUserRunEnvironmentTasks(ctx context.Context, user *store.UserMessage, project *store.ProjectMessage, _ *store.IssueMessage, environment string, _ string) (bool, error) {
	// Users with bb.taskRuns.create can always create task runs.
	ok, err := s.iamManager.CheckPermission(ctx, permission.TaskRunsCreate, user, common.GetWorkspaceIDFromContext(ctx), project.ResourceID)
	if err != nil {
		return false, errors.Wrapf(err, "failed to check workspace role")
	}
	if ok {
		return true, nil
	}

	p, err := GetValidRolloutPolicyForEnvironment(ctx, s.store, common.GetWorkspaceIDFromContext(ctx), environment)
	if err != nil {
		return false, err
	}

	policy, err := s.store.GetProjectIamPolicy(ctx, common.GetWorkspaceIDFromContext(ctx), project.ResourceID)
	if err != nil {
		return false, common.Wrapf(err, common.Internal, "failed to get project %s IAM policy", project.ResourceID)
	}
	workspacePolicy, err := s.store.GetWorkspaceIamPolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return false, common.Wrapf(err, common.Internal, "failed to get workspace IAM policy")
	}
	roles := utils.GetUserFormattedRolesMap(ctx, s.store, common.GetWorkspaceIDFromContext(ctx), user, policy.Policy, workspacePolicy.Policy)

	for _, role := range p.Roles {
		if roles[role] {
			return true, nil
		}
	}

	return false, nil
}

func (s *RolloutService) canUserCancelEnvironmentTaskRun(ctx context.Context, user *store.UserMessage, project *store.ProjectMessage, issue *store.IssueMessage, environment string, creator string) (bool, error) {
	return s.canUserRunEnvironmentTasks(ctx, user, project, issue, environment, creator)
}

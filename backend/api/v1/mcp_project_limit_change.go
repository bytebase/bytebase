package v1

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// changeTargets returns the targets a change request acts on: database names,
// database group names and, for a database to create, instance names (R7).
type changeTargets func(ctx context.Context, s *store.Store, msg any) ([]string, error)

// checkChangeTargets refuses a change when a target is now owned by a project
// not allowed, or is on an instance that holds a database of one. A change runs
// with the instance's admin data source and nothing analyzes what its
// statement reads, so the instance must hold nothing MCP may not reach.
//
// A database of a project not allowed makes its own instance hold one, so
// every target is judged by its instance, all in one query.
func (in *mcpProjectLimitInterceptor) checkChangeTargets(ctx context.Context, limit *mcpProjectLimit, procedure string, targets []string) error {
	var instances []string
	for _, target := range targets {
		if _, instanceID, _, err := common.GetDatabaseResourceName(target); err == nil {
			instances = append(instances, instanceID)
			continue
		}
		if projectID, groupID, err := common.GetProjectIDDatabaseGroupID(target); err == nil {
			if !limit.allows(projectID) {
				return limit.refusal(procedure)
			}
			databases, err := in.databaseGroupDatabases(ctx, limit.workspace, projectID, groupID)
			if err != nil {
				return err
			}
			if databases == nil {
				return limit.refusal(procedure)
			}
			for _, database := range databases {
				instances = append(instances, database.InstanceID)
			}
			continue
		}
		if _, instanceID, err := common.GetProjectIDInstanceID(target); err == nil {
			instances = append(instances, instanceID)
			continue
		}
		if instanceID, err := common.GetInstanceID(target); err == nil {
			instances = append(instances, instanceID)
			continue
		}
		// The handler refuses a target it cannot parse; this never lets one by.
		return limit.refusal(procedure)
	}
	return in.refuseSharedInstances(ctx, limit, procedure, instances)
}

// refuseSharedInstances refuses when any of instances also holds a database
// of a project that is not allowed.
func (in *mcpProjectLimitInterceptor) refuseSharedInstances(ctx context.Context, limit *mcpProjectLimit, procedure string, instances []string) error {
	shared, err := in.store.InstancesHoldingDatabaseOutside(ctx, limit.workspace, slices.Compact(slices.Sorted(slices.Values(instances))), limit.projects)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if len(shared) > 0 {
		return limit.refusalBecause(procedure, "it acts on an instance that also holds databases of a project", limit.cause.WayOut())
	}
	return nil
}

func (in *mcpProjectLimitInterceptor) databaseGroupDatabases(ctx context.Context, workspace, projectID, groupID string) ([]*store.DatabaseMessage, error) {
	group, err := in.store.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{ProjectIDs: []string{projectID}, ResourceID: &groupID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if group == nil {
		return nil, nil
	}
	matched := []*store.DatabaseMessage{}
	databases, err := in.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: workspace, ProjectID: &projectID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	found, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, group, databases)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return append(matched, found...), nil
}

func v1SpecTargets(specs []*v1pb.Plan_Spec) []string {
	var targets []string
	for _, spec := range specs {
		if config := spec.GetCreateDatabaseConfig(); config != nil {
			targets = append(targets, config.GetTarget())
		}
		if config := spec.GetChangeDatabaseConfig(); config != nil {
			targets = append(targets, config.GetTargets()...)
		}
	}
	return targets
}

func storeSpecTargets(config *storepb.PlanConfig) []string {
	var targets []string
	for _, spec := range config.GetSpecs() {
		if c := spec.GetCreateDatabaseConfig(); c != nil {
			targets = append(targets, c.GetTarget())
		}
		if c := spec.GetChangeDatabaseConfig(); c != nil {
			targets = append(targets, c.GetTargets()...)
		}
	}
	return targets
}

// planOfName returns the plan a plan, rollout, stage or task name is under.
func planOfName(name string) (string, int64, bool) {
	parts := strings.Split(name, "/")
	if len(parts) < 4 || parts[0] != "projects" || parts[2] != "plans" {
		return "", 0, false
	}
	uid, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return parts[1], uid, true
}

func storedPlanTargets(ctx context.Context, s *store.Store, name string) ([]string, error) {
	targets, _, err := storedPlanTargetsIfFound(ctx, s, name)
	return targets, err
}

func storedPlanTargetsIfFound(ctx context.Context, s *store.Store, name string) ([]string, bool, error) {
	projectID, uid, ok := planOfName(name)
	if !ok {
		return nil, false, connect.Errorf(connect.CodeInvalidArgument, "invalid plan name %q", name)
	}
	plan, err := s.GetPlan(ctx, &store.FindPlanMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, UID: &uid})
	if err != nil {
		return nil, false, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if plan == nil {
		return nil, false, nil
	}
	return storeSpecTargets(plan.Config), true, nil
}

// issuePlanTargets returns every target of the issue's plan.
func issuePlanTargets(ctx context.Context, s *store.Store, name string) ([]string, error) {
	targets, _, err := issuePlanTargetsIfFound(ctx, s, name)
	return targets, err
}

func issuePlanTargetsIfFound(ctx context.Context, s *store.Store, name string) ([]string, bool, error) {
	projectID, uid, err := common.GetProjectIDIssueUID(name)
	if err != nil {
		return nil, false, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	issue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectIDs: []string{projectID}, UID: &uid})
	if err != nil {
		return nil, false, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if issue == nil {
		return nil, false, nil
	}
	if issue.PlanUID == nil {
		return nil, true, nil
	}
	targets, err := storedPlanTargets(ctx, s, common.FormatPlan(projectID, *issue.PlanUID))
	return targets, true, err
}

// newIssuePlanTargets returns the targets of the plan a new issue in projectID
// is created for. The handler reads the plan's ID in projectID and ignores the
// project the plan name carries.
func newIssuePlanTargets(ctx context.Context, s *store.Store, projectID, plan string) ([]string, error) {
	if plan == "" {
		return nil, nil
	}
	_, planID, err := common.GetProjectIDPlanID(plan)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return storedPlanTargets(ctx, s, common.FormatPlan(projectID, planID))
}

func requestAs[T any](msg any) (T, error) {
	r, ok := msg.(T)
	if !ok {
		return r, connect.Errorf(connect.CodeInternal, "unexpected request %T", msg)
	}
	return r, nil
}

func createPlanTargets(_ context.Context, _ *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.CreatePlanRequest](msg)
	if err != nil {
		return nil, err
	}
	return v1SpecTargets(r.GetPlan().GetSpecs()), nil
}

func updatePlanTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.UpdatePlanRequest](msg)
	if err != nil {
		return nil, err
	}
	if hasPath(r.GetUpdateMask(), "specs") {
		return v1SpecTargets(r.GetPlan().GetSpecs()), nil
	}
	targets, found, err := storedPlanTargetsIfFound(ctx, s, r.GetPlan().GetName())
	if err != nil || found {
		return targets, err
	}
	// allow_missing creates the plan from every field sent.
	return v1SpecTargets(r.GetPlan().GetSpecs()), nil
}

func runPlanChecksTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.RunPlanChecksRequest](msg)
	if err != nil {
		return nil, err
	}
	return storedPlanTargets(ctx, s, r.GetName())
}

func createRolloutTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.CreateRolloutRequest](msg)
	if err != nil {
		return nil, err
	}
	return storedPlanTargets(ctx, s, r.GetParent())
}

// refuseRolloutTasksOutsideMCPProjects judges the tasks CreateRollout is about
// to create (R7). It expands the plan's database groups anew, so a database a
// group gained since the interceptor's check is judged here.
func refuseRolloutTasksOutsideMCPProjects(ctx context.Context, s *store.Store, tasks []*store.TaskMessage) error {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return nil
	}
	limit, err := mcpProjectLimitFromContext(ctx)
	if err != nil || limit == nil {
		return err
	}
	targets := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if task.DatabaseName != nil {
			targets = append(targets, common.FormatDatabase(task.InstanceID, *task.DatabaseName))
		} else {
			targets = append(targets, common.FormatInstance(task.InstanceID))
		}
	}
	in := &mcpProjectLimitInterceptor{store: s}
	err = in.checkChangeTargets(ctx, limit, v1connect.RolloutServiceCreateRolloutProcedure, targets)
	if connect.CodeOf(err) == connect.CodePermissionDenied {
		// The interceptor marks only its own refusals, and it already passed.
		common.SetPermissionDenied(ctx)
	}
	return err
}

// batchRunTasksTargets judges a run by the targets its tasks hold, which can
// differ from the plan's when a database group's members changed since. The
// handler runs each named task ID from the parent's plan, so that is where
// the task is read; a task not there is returned as its name, which no target
// form matches, so it is refused.
func batchRunTasksTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.BatchRunTasksRequest](msg)
	if err != nil {
		return nil, err
	}
	projectID, planID, _, err := common.GetProjectIDPlanIDMaybeStageID(r.GetParent())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	names := map[int64]string{}
	var ids []int64
	for _, name := range r.GetTasks() {
		_, _, _, taskID, err := common.GetProjectIDPlanIDStageIDTaskID(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		if _, ok := names[taskID]; !ok {
			names[taskID] = name
			ids = append(ids, taskID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	tasks, err := s.ListTasks(ctx, &store.TaskFind{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: projectID, PlanID: &planID, IDs: &ids})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	var targets []string
	for _, task := range tasks {
		delete(names, task.ID)
		if task.DatabaseName != nil {
			targets = append(targets, common.FormatDatabase(task.InstanceID, *task.DatabaseName))
		} else {
			targets = append(targets, common.FormatInstance(task.InstanceID))
		}
	}
	for _, name := range names {
		targets = append(targets, name)
	}
	return targets, nil
}

// batchUpdateIssuesStatusTargets judges reopening: an open issue is back
// before the approval runner, which can approve and roll it out.
func batchUpdateIssuesStatusTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.BatchUpdateIssuesStatusRequest](msg)
	if err != nil {
		return nil, err
	}
	if r.GetStatus() != v1pb.IssueStatus_OPEN {
		return nil, nil
	}
	var targets []string
	for _, name := range r.GetIssues() {
		issueTargets, err := issuePlanTargets(ctx, s, name)
		if err != nil {
			return nil, err
		}
		targets = append(targets, issueTargets...)
	}
	return targets, nil
}

func approveIssueTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.ApproveIssueRequest](msg)
	if err != nil {
		return nil, err
	}
	return issuePlanTargets(ctx, s, r.GetName())
}

func retryIssueApprovalTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.RetryIssueApprovalRequest](msg)
	if err != nil {
		return nil, err
	}
	return issuePlanTargets(ctx, s, r.GetName())
}

// waitingTaskRunTargets returns the targets of the task runs that start again
// once the archived project is restored.
func waitingTaskRunTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.UndeleteProjectRequest](msg)
	if err != nil {
		return nil, err
	}
	projectID, err := common.GetProjectID(r.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: projectID,
		Status:    &[]storepb.TaskRun_Status{storepb.TaskRun_PENDING, storepb.TaskRun_AVAILABLE},
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	var targets []string
	for _, taskRun := range taskRuns {
		if taskRun.DatabaseName != nil {
			targets = append(targets, common.FormatDatabase(taskRun.InstanceID, *taskRun.DatabaseName))
		} else {
			targets = append(targets, common.FormatInstance(taskRun.InstanceID))
		}
	}
	return targets, nil
}

func createIssueTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.CreateIssueRequest](msg)
	if err != nil {
		return nil, err
	}
	projectID, err := common.GetProjectID(r.GetParent())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return newIssuePlanTargets(ctx, s, projectID, r.GetIssue().GetPlan())
}

// updateIssueTargets judges the stored issue's plan, or, when allow_missing
// creates the issue, the plan it is created for.
func updateIssueTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.UpdateIssueRequest](msg)
	if err != nil {
		return nil, err
	}
	targets, found, err := issuePlanTargetsIfFound(ctx, s, r.GetIssue().GetName())
	if err != nil || found || !r.GetAllowMissing() {
		return targets, err
	}
	projectID, _, err := common.GetProjectIDIssueUID(r.GetIssue().GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return newIssuePlanTargets(ctx, s, projectID, r.GetIssue().GetPlan())
}

func runReviewTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.RunReviewRequest](msg)
	if err != nil {
		return nil, err
	}
	issueName, ok := strings.CutSuffix(r.GetName(), common.ReviewRunSuffix)
	if !ok {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid review run name %q", r.GetName())
	}
	return issuePlanTargets(ctx, s, issueName)
}

// updateIssueCommentTargets judges resolving a review thread, which can
// release the issue's rollout.
func updateIssueCommentTargets(ctx context.Context, s *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.UpdateIssueCommentRequest](msg)
	if err != nil {
		return nil, err
	}
	if !hasPath(r.GetUpdateMask(), "thread_state") || r.GetIssueComment().GetThreadState() != v1pb.IssueComment_RESOLVED {
		return nil, nil
	}
	return issuePlanTargets(ctx, s, r.GetParent())
}

func checkReleaseTargets(_ context.Context, _ *store.Store, msg any) ([]string, error) {
	r, err := requestAs[*v1pb.CheckReleaseRequest](msg)
	if err != nil {
		return nil, err
	}
	return r.GetTargets(), nil
}

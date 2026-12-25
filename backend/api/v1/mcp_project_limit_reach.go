package v1

import (
	"context"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpReach is what a request reaches according to stored data.
type mcpReach struct {
	// instances are instance names, each held to the rule a sync has.
	instances []string
	// projects are project IDs that must be allowed.
	projects []string
	// refused is why the request is refused under selected projects, in the form
	// mcpProjectLimitEntry.refused has.
	refused string
}

type storedReach func(ctx context.Context, s *store.Store, msg any) (*mcpReach, error)

// checkReach refuses an instance that holds a database of a project not
// allowed, and an instance no project owns when the default project, where a
// sync files the databases it discovers, is not allowed.
func (in *mcpProjectLimitInterceptor) checkReach(ctx context.Context, limit *mcpProjectLimit, procedure string, reach *mcpReach) error {
	if reach.refused != "" {
		return limit.refusalBecause(procedure, reach.refused, limit.cause.WayOutOfAnyLimit())
	}
	for _, projectID := range reach.projects {
		if !limit.allows(projectID) {
			return limit.refusal(procedure)
		}
	}
	var instances []string
	allowsDefaultProject := false
	for _, name := range reach.instances {
		instanceID, inProject, err := instanceIDOfName(name)
		if err != nil {
			return err
		}
		if !inProject && !allowsDefaultProject {
			defaultProjectID, err := in.store.GetDefaultProjectID(ctx, limit.workspace)
			if err != nil {
				return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
			}
			if !limit.allows(defaultProjectID) {
				return limit.refusal(procedure)
			}
			allowsDefaultProject = true
		}
		instances = append(instances, instanceID)
	}
	return in.refuseSharedInstances(ctx, limit, procedure, instances)
}

func instanceIDOfName(name string) (instanceID string, inProject bool, err error) {
	if _, id, err := common.GetProjectIDInstanceID(name); err == nil {
		return id, true, nil
	}
	id, err := common.GetInstanceID(name)
	if err != nil {
		return "", false, connect.Errorf(connect.CodeInvalidArgument, "invalid instance name %q", name)
	}
	return id, false, nil
}

func namedInstanceReach(_ context.Context, _ *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[interface{ GetName() string }](msg)
	if err != nil {
		return nil, err
	}
	return &mcpReach{instances: []string{r.GetName()}}, nil
}

func batchSyncReach(_ context.Context, _ *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[*v1pb.BatchSyncInstancesRequest](msg)
	if err != nil {
		return nil, err
	}
	reach := &mcpReach{}
	for _, request := range r.GetRequests() {
		reach.instances = append(reach.instances, request.GetName())
	}
	return reach, nil
}

// updateInstanceReach judges an update that creates an instance as the create.
func updateInstanceReach(ctx context.Context, s *store.Store, msg any) (*mcpReach, error) {
	var updates []*v1pb.UpdateInstanceRequest
	switch r := msg.(type) {
	case *v1pb.UpdateInstanceRequest:
		updates = append(updates, r)
	case *v1pb.BatchUpdateInstancesRequest:
		updates = r.GetRequests()
	default:
		return nil, connect.Errorf(connect.CodeInternal, "unexpected request %T", msg)
	}
	reach := &mcpReach{}
	var instanceIDs []string
	for _, update := range updates {
		name := update.GetInstance().GetName()
		if update.GetAllowMissing() {
			instanceID, _, err := instanceIDOfName(name)
			if err != nil {
				return nil, err
			}
			instanceIDs = append(instanceIDs, instanceID)
		}
		reach.instances = append(reach.instances, name)
	}
	if len(instanceIDs) == 0 {
		return reach, nil
	}
	instanceIDs = common.Uniq(instanceIDs)
	instances, err := s.ListInstances(ctx, &store.FindInstanceMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceIDs: &instanceIDs, ShowDeleted: true})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if len(instances) < len(instanceIDs) {
		return &mcpReach{refused: mcpNewInstanceReason}, nil
	}
	return reach, nil
}

func deleteInstanceReach(ctx context.Context, s *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[*v1pb.DeleteInstanceRequest](msg)
	if err != nil {
		return nil, err
	}
	reach := &mcpReach{instances: []string{r.GetName()}}
	if !r.GetPurge() {
		return reach, nil
	}
	instanceID, _, err := instanceIDOfName(r.GetName())
	if err != nil {
		return nil, err
	}
	reach.projects, err = s.ProjectsWithHistoryOnInstance(ctx, common.GetWorkspaceIDFromContext(ctx), instanceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return reach, nil
}

func listInstanceDatabaseReach(_ context.Context, _ *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[*v1pb.ListInstanceDatabaseRequest](msg)
	if err != nil {
		return nil, err
	}
	if r.GetInstance() != nil {
		return &mcpReach{refused: mcpNewConnectionReason}, nil
	}
	return &mcpReach{instances: []string{r.GetName()}}, nil
}

func deleteProjectsReach(ctx context.Context, s *store.Store, msg any) (*mcpReach, error) {
	var names []string
	var purge bool
	switch r := msg.(type) {
	case *v1pb.DeleteProjectRequest:
		names, purge = []string{r.GetName()}, r.GetPurge()
	case *v1pb.BatchDeleteProjectsRequest:
		names, purge = r.GetNames(), r.GetPurge()
	default:
		return nil, connect.Errorf(connect.CodeInternal, "unexpected request %T", msg)
	}
	if !purge {
		return &mcpReach{}, nil
	}
	var projects []string
	for _, name := range names {
		projectID, err := common.GetProjectID(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		projects = append(projects, projectID)
	}
	changed, err := s.ProjectsChangedByPurge(ctx, common.GetWorkspaceIDFromContext(ctx), projects)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &mcpReach{projects: changed}, nil
}

// removedEnvironmentReach returns what an environment setting takes out of an
// environment it no longer lists: every instance and database in it.
func removedEnvironmentReach(ctx context.Context, s *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[*v1pb.UpdateSettingRequest](msg)
	if err != nil {
		return nil, err
	}
	reach := &mcpReach{}
	if r.GetSetting().GetName() != common.SettingNamePrefix+storepb.SettingName_ENVIRONMENT.String() {
		return reach, nil
	}
	workspace := common.GetWorkspaceIDFromContext(ctx)
	removed, err := removedEnvironments(ctx, s, workspace, r.GetSetting().GetValue().GetEnvironment())
	if err != nil || len(removed) == 0 {
		return reach, err
	}
	reach.projects, reach.instances, err = s.ProjectsAndInstancesInEnvironments(ctx, workspace, removed)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return reach, nil
}

// removedEnvironments returns the stored environments that value leaves out.
func removedEnvironments(ctx context.Context, s *store.Store, workspace string, value *v1pb.EnvironmentSetting) ([]string, error) {
	stored, err := s.GetEnvironment(ctx, workspace)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	kept := map[string]bool{}
	for _, environment := range value.GetEnvironments() {
		kept[environment.GetId()] = true
	}
	var removed []string
	for _, environment := range stored.GetEnvironments() {
		if !kept[environment.GetId()] {
			removed = append(removed, environment.GetId())
		}
	}
	return removed, nil
}

// taskRunSessionReach returns the instance of the task: the activity it reads
// covers the whole server.
func taskRunSessionReach(ctx context.Context, s *store.Store, msg any) (*mcpReach, error) {
	r, err := requestAs[*v1pb.GetTaskRunSessionRequest](msg)
	if err != nil {
		return nil, err
	}
	workspace := common.GetWorkspaceIDFromContext(ctx)
	projectID, planID, _, taskID, _, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(r.GetParent())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	tasks, err := s.ListTasks(ctx, &store.TaskFind{Workspace: workspace, ProjectID: projectID, PlanID: &planID, ID: &taskID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if len(tasks) == 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "task run %q not found", r.GetParent())
	}
	instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspace, ResourceID: &tasks[0].InstanceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if instance == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", tasks[0].InstanceID)
	}
	name := common.FormatInstance(instance.ResourceID)
	if instance.ProjectID != nil {
		name = common.FormatProjectInstance(*instance.ProjectID, instance.ResourceID)
	}
	return &mcpReach{instances: []string{name}}, nil
}

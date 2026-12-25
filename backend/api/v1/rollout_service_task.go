package v1

import (
	"context"
	"log/slog"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/ghost"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

func applyDatabaseGroupSpecTransformations(ctx context.Context, s *store.Store, specs []*storepb.PlanConfig_Spec, projectID string) ([]*storepb.PlanConfig_Spec, error) {
	var result []*storepb.PlanConfig_Spec
	groupTargets := newGroupDatabaseLookup(s, projectID)
	for _, spec := range specs {
		// Clone the spec to avoid modifying the original
		clonedSpec := proto.CloneOf(spec)

		if config := clonedSpec.GetChangeDatabaseConfig(); config != nil {
			// transform database group.
			if len(config.Targets) == 1 {
				if _, databaseGroupID, err := common.GetProjectIDDatabaseGroupID(config.Targets[0]); err == nil {
					// Re-evaluate database group matches live instead of using deployment snapshot
					found, matchedDatabases, err := groupTargets.find(ctx, databaseGroupID)
					if err != nil {
						return nil, err
					}
					if !found {
						return nil, errors.Errorf("database group %q not found", config.Targets[0])
					}

					var databases []string
					for _, db := range matchedDatabases {
						databases = append(databases, db.ResourceName())
					}
					config.Targets = databases
				}
			}
		}
		result = append(result, clonedSpec)
	}
	return result, nil
}

// groupDatabaseLookup finds the databases of one project's database groups. It
// reads the project's groups and databases once, when the first is asked for.
type groupDatabaseLookup struct {
	store     *store.Store
	projectID string
	groups    map[string]*store.DatabaseGroupMessage
	databases []*store.DatabaseMessage
}

func newGroupDatabaseLookup(s *store.Store, projectID string) *groupDatabaseLookup {
	return &groupDatabaseLookup{store: s, projectID: projectID}
}

// find returns the databases the group matches, and whether the group exists.
func (l *groupDatabaseLookup) find(ctx context.Context, groupID string) (bool, []*store.DatabaseMessage, error) {
	if l.groups == nil {
		groups, err := l.store.ListDatabaseGroups(ctx, &store.FindDatabaseGroupMessage{ProjectIDs: []string{l.projectID}})
		if err != nil {
			return false, nil, errors.Wrap(err, "failed to list database groups")
		}
		if l.databases, err = l.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: &l.projectID}); err != nil {
			return false, nil, errors.Wrapf(err, "failed to list databases for project %q", l.projectID)
		}
		l.groups = make(map[string]*store.DatabaseGroupMessage, len(groups))
		for _, group := range groups {
			l.groups[group.ResourceID] = group
		}
	}
	group := l.groups[groupID]
	if group == nil {
		return false, nil, nil
	}
	databases, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, group, l.databases)
	return true, databases, errors.Wrapf(err, "failed to get matched databases in database group %q", groupID)
}

func getTaskCreatesFromSpec(ctx context.Context, s *store.Store, spec *storepb.PlanConfig_Spec, projectID string) ([]*store.TaskMessage, error) {
	switch config := spec.Config.(type) {
	case *storepb.PlanConfig_Spec_CreateDatabaseConfig:
		return getTaskCreatesFromCreateDatabaseConfig(ctx, s, spec, config.CreateDatabaseConfig, projectID)
	case *storepb.PlanConfig_Spec_ChangeDatabaseConfig:
		return getTaskCreatesFromChangeDatabaseConfig(ctx, s, spec, config.ChangeDatabaseConfig, projectID)
	}

	return nil, errors.Errorf("invalid spec config type %T", spec.Config)
}

func getTaskCreatesFromCreateDatabaseConfig(ctx context.Context, s *store.Store, spec *storepb.PlanConfig_Spec, c *storepb.PlanConfig_CreateDatabaseConfig, projectID string) ([]*store.TaskMessage, error) {
	if c.Database == "" {
		return nil, errors.Errorf("database name is required")
	}

	instance, err := getInstanceMessage(ctx, s, c.Target)
	if err != nil {
		return nil, err
	}
	engine := instance.Metadata.GetEngine()
	if !engines.Supports(engine, engines.CreateDatabase) {
		return nil, errors.Errorf("creating database is not supported for engine %v", engine.String())
	}
	request := omnianalysis.CreateDatabaseRequest{
		Name:                c.Database,
		CharacterSet:        c.CharacterSet,
		Collation:           c.Collation,
		Owner:               c.Owner,
		Cluster:             c.Cluster,
		Collection:          c.Table,
		LowerCaseTableNames: int(instance.Metadata.GetMysqlLowerCaseTableNames()),
	}
	creator, ok := parser.Capability[omnianalysis.DatabaseCreator](engine)
	if !ok {
		return nil, errors.Errorf("unsupported database type %s", engine)
	}

	dbEnvironmentID := ""
	if c.Environment != "" {
		dbEnvironmentID = strings.TrimPrefix(c.Environment, common.EnvironmentNamePrefix)
	}
	// Fallback to instance.EnvironmentID if user-set environment is not present.
	var effectiveEnvironmentID string
	if dbEnvironmentID != "" {
		effectiveEnvironmentID = dbEnvironmentID
	} else if instance.EnvironmentID != nil && *instance.EnvironmentID != "" {
		effectiveEnvironmentID = *instance.EnvironmentID
	}

	adminDataSource := utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_ADMIN)
	if adminDataSource == nil {
		return nil, common.Errorf(common.Internal, "admin data source not found for instance %q", instance.ResourceID)
	}
	request.ConnectedUser = adminDataSource.GetUsername()

	databaseName, statement, err := creator.CreateDatabase(request)
	if err != nil {
		return nil, err
	}
	sheets, err := s.CreateSheets(ctx, projectID, &store.SheetMessage{
		Statement: statement,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to create database creation sheet")
	}
	sheet := sheets[0]

	return []*store.TaskMessage{
		{
			InstanceID:   instance.ResourceID,
			DatabaseName: &databaseName,
			Environment:  effectiveEnvironmentID,
			Type:         storepb.Task_DATABASE_CREATE,
			Payload: &storepb.Task{
				SpecId: spec.Id,
				Source: &storepb.Task_SheetSha256{
					SheetSha256: sheet.Sha256,
				},
			},
		},
	}, nil
}

func getTaskCreatesFromChangeDatabaseConfig(
	ctx context.Context,
	s *store.Store,
	spec *storepb.PlanConfig_Spec,
	c *storepb.PlanConfig_ChangeDatabaseConfig,
	projectID string,
) ([]*store.TaskMessage, error) {
	databases, err := getDatabaseMessagesByTargets(ctx, s, projectID, c.Targets)
	if err != nil {
		return nil, err
	}

	// Validate ghost directive at task creation time (parsed at execution
	// time). c.SheetSha256 is loop-invariant: fetch it once, not once per
	// target database.
	if c.SheetSha256 != "" {
		sheetContent, err := getSheetContentBySha256(ctx, s, projectID, c.SheetSha256)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get sheet content")
		}

		if ghost.IsGhostEnabled(sheetContent) {
			ghostFlags, err := ghost.ParseGhostDirective(sheetContent)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to parse ghost directive")
			}
			if err := ghost.ValidateFlags(ghostFlags); err != nil {
				return nil, errors.Wrapf(err, "invalid ghost flags %q", ghostFlags)
			}
		}
	}

	var tasks []*store.TaskMessage
	for _, database := range databases {
		if database.EffectiveEnvironmentID == nil {
			continue
		}
		env := *database.EffectiveEnvironmentID

		// All change database tasks use DATABASE_MIGRATE type
		taskType := storepb.Task_DATABASE_MIGRATE

		// Build task payload
		payload := &storepb.Task{
			SpecId:            spec.Id,
			EnablePriorBackup: c.EnablePriorBackup,
		}

		// Set source: either release or sheet
		if c.Release != "" {
			payload.Source = &storepb.Task_Release{
				Release: c.Release,
			}
		} else {
			payload.Source = &storepb.Task_SheetSha256{
				SheetSha256: c.SheetSha256,
			}
		}

		taskCreate := &store.TaskMessage{
			InstanceID:   database.InstanceID,
			DatabaseName: &database.DatabaseName,
			Environment:  env,
			Type:         taskType,
			Payload:      payload,
		}
		tasks = append(tasks, taskCreate)
	}

	if len(tasks) == 0 {
		return nil, errors.Errorf("cannot create tasks for spec %s: all target databases are missing an environment", spec.Id)
	}

	return tasks, nil
}

// releaseGetter is the store read that resolves a task's release.
type releaseGetter interface {
	GetRelease(ctx context.Context, find *store.FindReleaseMessage) (*store.ReleaseMessage, error)
}

// attachReleaseStates fills the stored release state (D4) of the
// release-backed tasks about to be created, after the stage filter, so a
// promotion reads only its stage's targets. A failed read is logged and leaves
// those tasks without a state: the state is a preview, and rollout creation
// does not fail for it.
func attachReleaseStates(ctx context.Context, releases releaseGetter, lister pendingVersionLister, tasks []*store.TaskMessage) {
	var names []string
	tasksOf := map[string][]*store.TaskMessage{}
	for _, task := range tasks {
		name := task.Payload.GetRelease()
		if name == "" || task.DatabaseName == nil {
			continue
		}
		if _, ok := tasksOf[name]; !ok {
			names = append(names, name)
		}
		tasksOf[name] = append(tasksOf[name], task)
	}
	for _, name := range names {
		if err := attachReleaseState(ctx, releases, lister, name, tasksOf[name]); err != nil {
			slog.WarnContext(ctx, "failed to compute the release state; creating the tasks without it",
				slog.String("release", name), log.BBError(err))
		}
	}
}

func attachReleaseState(ctx context.Context, releases releaseGetter, lister pendingVersionLister, releaseName string, tasks []*store.TaskMessage) error {
	release, err := getVersionedRelease(ctx, releases, releaseName)
	if err != nil || release == nil {
		return err
	}
	databases := make([]*store.DatabaseMessage, 0, len(tasks))
	for _, task := range tasks {
		databases = append(databases, &store.DatabaseMessage{InstanceID: task.InstanceID, DatabaseName: *task.DatabaseName})
	}
	states, err := computeReleaseStates(ctx, lister, release, databases)
	if err != nil {
		return err
	}
	for i, task := range tasks {
		task.Payload.ReleaseState = states[releaseStateKey(databases[i])]
	}
	return nil
}

// getVersionedRelease returns the release, or nil when it has no state to
// store: a declarative run computes its diff when it runs, and a deleted
// release fails its run.
func getVersionedRelease(ctx context.Context, s releaseGetter, releaseName string) (*store.ReleaseMessage, error) {
	projectID, releaseID, err := common.GetProjectReleaseID(releaseName)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to parse release name %q", releaseName)
	}
	release, err := s.GetRelease(ctx, &store.FindReleaseMessage{ProjectID: &projectID, ReleaseID: &releaseID})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get release %q", releaseName)
	}
	if release == nil {
		// Deleted: the task is still created and its run reports the release
		// as missing.
		return nil, nil
	}
	if release.Payload.GetType() != storepb.SchemaChangeType_VERSIONED {
		return nil, nil
	}
	return release, nil
}

// pendingVersionLister is the one store read the release state needs.
type pendingVersionLister interface {
	ListPendingReleaseVersions(ctx context.Context, instanceID string, databaseNames, versions []string) ([]*store.PendingReleaseVersion, error)
}

func releaseStateKey(database *store.DatabaseMessage) string {
	return database.InstanceID + "/" + database.DatabaseName
}

// computeReleaseStates applies the executor's rule (runVersionedRelease) to
// every target: a version is applied when the database has a live VERSIONED
// revision with it. One query per instance returns only the pending pairs, so
// a large database group costs one round trip per instance and rows for what
// each database lacks. The states are keyed by releaseStateKey.
func computeReleaseStates(ctx context.Context, lister pendingVersionLister, release *store.ReleaseMessage, databases []*store.DatabaseMessage) (map[string]*storepb.Task_ReleaseState, error) {
	versions := make([]string, 0, len(release.Payload.GetFiles()))
	for _, file := range release.Payload.GetFiles() {
		versions = append(versions, file.Version)
	}

	var instances []string
	namesOf := map[string][]string{}
	seen := map[string]bool{}
	for _, database := range databases {
		key := releaseStateKey(database)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := namesOf[database.InstanceID]; !ok {
			instances = append(instances, database.InstanceID)
		}
		namesOf[database.InstanceID] = append(namesOf[database.InstanceID], database.DatabaseName)
	}

	pendingOf := map[string]map[string]*store.PendingReleaseVersion{}
	for _, instanceID := range instances {
		pending, err := lister.ListPendingReleaseVersions(ctx, instanceID, namesOf[instanceID], versions)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to list pending release versions on instance %q", instanceID)
		}
		for _, p := range pending {
			key := instanceID + "/" + p.DatabaseName
			if pendingOf[key] == nil {
				pendingOf[key] = map[string]*store.PendingReleaseVersion{}
			}
			pendingOf[key][p.Version] = p
		}
	}

	computeTime := timestamppb.Now()
	states := map[string]*storepb.Task_ReleaseState{}
	for key := range seen {
		states[key] = releaseStateOf(versions, pendingOf[key], computeTime)
	}
	return states, nil
}

// releaseStateOf builds a task's state from the versions its database lacks,
// keyed by version.
func releaseStateOf(versions []string, pending map[string]*store.PendingReleaseVersion, computeTime *timestamppb.Timestamp) *storepb.Task_ReleaseState {
	state := &storepb.Task_ReleaseState{ComputeTime: computeTime}
	var open *storepb.Task_ReleaseState_Range
	for i, version := range versions {
		p, ok := pending[version]
		if !ok {
			state.AppliedCount++
			open = nil
			continue
		}
		if open == nil {
			open = &storepb.Task_ReleaseState_Range{Start: int32(i)}
			state.PendingRanges = append(state.PendingRanges, open)
		}
		open.End = int32(i + 1)
		if p.DeletedAt != nil {
			state.DeletedRevisions = append(state.DeletedRevisions, &storepb.Task_ReleaseState_DeletedRevision{
				Version:    version,
				DeleteTime: timestamppb.New(*p.DeletedAt),
				Deleter:    p.Deleter,
			})
		}
	}
	return state
}

// getDatabaseMessagesByTargets returns the databases targets name in the plan's
// project. One that has left the project is not found, as a deleted one is.
func getDatabaseMessagesByTargets(ctx context.Context, s *store.Store, planProjectID string, targets []string) ([]*store.DatabaseMessage, error) {
	var names []string
	for _, target := range targets {
		if _, _, err := common.GetProjectIDDatabaseGroupID(target); err != nil {
			names = append(names, target)
			continue
		}
		databaseGroup, err := getDatabaseGroupByName(ctx, s, target, v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get database group %q", target)
		}
		for _, matched := range databaseGroup.MatchedDatabases {
			names = append(names, matched.Name)
		}
	}

	found, err := listDatabasesByName(ctx, s, names, false)
	if err != nil {
		return nil, err
	}
	databases := []*store.DatabaseMessage{}
	for _, name := range names {
		projectID, instanceID, databaseName, err := common.GetDatabaseResourceName(name)
		if err != nil {
			return nil, errors.Errorf("invalid target %q", name)
		}
		database := found[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName}]
		if database == nil || database.ProjectID != planProjectID {
			return nil, errors.Errorf("database %q not found in project %q", name, planProjectID)
		}
		if projectID != nil && database.ProjectID != *projectID {
			return nil, errors.Errorf("database %q does not belong to project %q", name, *projectID)
		}
		if database.ResourceName() != name {
			return nil, errors.Errorf("database target %q is not canonical for its instance", name)
		}
		databases = append(databases, database)
	}

	instances, err := listDatabaseInstances(ctx, s, databases)
	if err != nil {
		return nil, err
	}
	for _, database := range databases {
		if instances[database.InstanceID].Deleted {
			return nil, errors.Errorf("instance %q has been deleted", database.InstanceID)
		}
	}
	return databases, nil
}

func getSheetContentBySha256(ctx context.Context, s *store.Store, projectID, sha256 string) (string, error) {
	sheet, err := s.GetSheetForProject(ctx, projectID, sha256, true)
	if err != nil {
		return "", err
	}
	if sheet == nil {
		return "", errors.Errorf("sheet not found for sha256: %s", sha256)
	}
	return sheet.Statement, nil
}

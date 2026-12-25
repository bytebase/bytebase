package v1

import (
	"context"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/qb"
	"github.com/bytebase/bytebase/backend/utils"
)

const (
	mcpNotMaskedWarning = "Data on an instance that is not activated is not masked."
	mcpStaysInProject   = "Its databases can never move to another project."
)

// activationDecides reports whether the license has a feature for activated
// instances alone.
func (b *mcpFormBuilder) activationDecides(ctx context.Context, feature v1pb.PlanFeature) bool {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	return b.licenseService.IsFeatureEnabled(ctx, workspaceID, feature) == nil &&
		b.licenseService.IsFeatureEnabledForInstance(ctx, workspaceID, feature, &store.InstanceMessage{Metadata: &storepb.Instance{}}) != nil
}

func (b *mcpFormBuilder) warnNotMasked(ctx context.Context, activated bool) {
	if !activated && b.activationDecides(ctx, v1pb.PlanFeature_FEATURE_DATA_MASKING) {
		b.lead(mcpNotMaskedWarning)
	}
}

func warnNewInstance(ctx context.Context, b *mcpFormBuilder, r *v1pb.CreateInstanceRequest) error {
	if r.GetParent() != "" {
		b.lead(mcpStaysInProject)
	}
	b.warnNotMasked(ctx, r.GetInstance().GetActivation())
	return nil
}

func warnImportedInstances(ctx context.Context, b *mcpFormBuilder, r *v1pb.ImportInstancesRequest) error {
	if r.GetParent() != "" {
		b.lead("Their databases can never move to another project.")
	}
	policy, err := b.licenseService.FeaturePolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
	}
	b.warnNotMasked(ctx, importActivation(policy.Unified(), policy.ActivatedInstanceLimit))
	return nil
}

func warnSampleInstance(_ context.Context, b *mcpFormBuilder, _ *v1pb.PrepareSampleProjectInstanceRequest) error {
	if b.profile.SaaS {
		b.lead("A workspace gets one sample instance. It is deleted after seven days.")
		return nil
	}
	b.lead("A workspace gets one sample instance.")
	return nil
}

func warnInstanceUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateInstanceRequest) error {
	return b.warnInstanceUpdates(ctx, []*v1pb.UpdateInstanceRequest{r})
}

func warnInstanceBatchUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.BatchUpdateInstancesRequest) error {
	return b.warnInstanceUpdates(ctx, r.GetRequests())
}

// updatesDatabasesOf tells whether the update can change what databases the
// instance has, or the environment they inherit.
func updatesDatabasesOf(r *v1pb.UpdateInstanceRequest) bool {
	paths := r.GetUpdateMask().GetPaths()
	return slices.Contains(paths, "sync_databases") && r.GetInstance().GetSyncDatabases() != nil || slices.Contains(paths, "environment")
}

// warnInstanceUpdates says each effect once for all the instances.
func (b *mcpFormBuilder) warnInstanceUpdates(ctx context.Context, requests []*v1pb.UpdateInstanceRequest) error {
	var moves []databaseMove
	created, deactivated, readOnlyFails, secretsStop, leaving := false, false, false, false, 0
	var names, listed []string
	for _, r := range requests {
		names = append(names, r.GetInstance().GetName())
		if _, instanceID, err := common.GetInstanceResourceName(r.GetInstance().GetName()); err == nil && updatesDatabasesOf(r) {
			listed = append(listed, instanceID)
		}
	}
	getInstance, err := newInstanceLookup(ctx, b.store, names)
	if err != nil {
		return err
	}
	databasesOf := map[string][]*store.DatabaseMessage{}
	if len(listed) > 0 {
		databases, err := b.store.ListDatabases(ctx, &store.FindDatabaseMessage{
			Workspace: common.GetWorkspaceIDFromContext(ctx),
			FilterQ:   qb.Q().Space("db.instance = ANY(?)", listed),
		})
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to list the databases of the instances: %v", err).WithCause(err)
		}
		for _, database := range databases {
			databasesOf[database.InstanceID] = append(databasesOf[database.InstanceID], database)
		}
	}
	for _, r := range requests {
		instance, err := getInstance(r.GetInstance().GetName())
		if connect.CodeOf(err) == connect.CodeNotFound {
			projectID, _, err := common.GetInstanceResourceName(r.GetInstance().GetName())
			if err != nil {
				return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			created = created || projectID != nil
			deactivated = deactivated || !r.GetInstance().GetActivation()
			continue
		}
		if err != nil {
			return err
		}
		paths := r.GetUpdateMask().GetPaths()
		if slices.Contains(paths, "activation") && !r.GetInstance().GetActivation() && instance.Metadata.GetActivation() {
			deactivated = true
			for _, ds := range instance.Metadata.GetDataSources() {
				readOnlyFails = readOnlyFails || ds.GetType() == storepb.DataSourceType_READ_ONLY
				secretsStop = secretsStop || ds.GetExternalSecret() != nil
			}
		}
		if !updatesDatabasesOf(r) {
			continue
		}
		syncs, moved := slices.Contains(paths, "sync_databases") && r.GetInstance().GetSyncDatabases() != nil, slices.Contains(paths, "environment")
		environment := environmentIDOf(r.GetInstance().GetEnvironment())
		for _, database := range databasesOf[instance.ResourceID] {
			if syncs && !slices.Contains(r.GetInstance().GetSyncDatabases().GetDatabases(), database.DatabaseName) {
				leaving++
			}
			if moved && database.EnvironmentID == nil && !sameEnvironment(database.EffectiveEnvironmentID, environment) {
				after := *database
				after.EffectiveEnvironmentID = environment
				moves = append(moves, databaseMove{before: database, after: &after})
			}
		}
	}
	if created {
		b.lead(mcpStaysInProject)
	}
	b.warnNotMasked(ctx, !deactivated)
	readOnlyFails = readOnlyFails && b.activationDecides(ctx, v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION)
	secretsStop = secretsStop && b.activationDecides(ctx, v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER)
	switch {
	case readOnlyFails && secretsStop:
		b.lead("Read-only data sources and the secret manager stop working.")
	case readOnlyFails:
		b.lead("Queries through a read-only data source fail without activation.")
	case secretsStop:
		b.lead("Connections stop using the secret manager without activation.")
	default:
	}
	if leaving > 0 {
		b.lead("Removes %s from Bytebase at the next sync.", countOf(leaving, "database"))
	}
	if len(moves) > 0 {
		b.lead("Also changes the environment of %s.", countOf(len(moves), "database"))
	}
	return b.warnMoves(ctx, moves)
}

func hasReadOnly(dataSources []*storepb.DataSource) bool {
	return slices.ContainsFunc(dataSources, func(ds *storepb.DataSource) bool { return ds.GetType() == storepb.DataSourceType_READ_ONLY })
}

// environmentIDOf returns the ID in an environment's name, or nil for none.
func environmentIDOf(name string) *string {
	id := strings.TrimPrefix(name, common.EnvironmentNamePrefix)
	if id == "" {
		return nil
	}
	return &id
}

func sameEnvironment(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func warnInstanceDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteInstanceRequest) error {
	instance, err := getInstanceMessageForLifecycle(ctx, b.store, r.GetName())
	if err != nil {
		return err
	}
	if r.GetPurge() {
		losing, err := b.store.ProjectsWithHistoryOnInstance(ctx, instance.Workspace, instance.ResourceID)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		noun := "project"
		if instance.ProjectID != nil {
			noun = "other project"
			losing = slices.DeleteFunc(losing, func(project string) bool { return project == *instance.ProjectID })
		}
		if len(losing) > 0 {
			b.lead("Deletes its tasks and query history in %s.", countOf(len(losing), noun))
		}
		return nil
	}
	if !r.GetForce() || instance.Deleted || instance.ProjectID != nil {
		return nil
	}
	databases, err := b.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: instance.Workspace, InstanceID: &instance.ResourceID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the databases of instance %q: %v", instance.ResourceID, err).WithCause(err)
	}
	databases = slices.DeleteFunc(databases, func(database *store.DatabaseMessage) bool {
		return common.IsDefaultProject(instance.Workspace, database.ProjectID)
	})
	if len(databases) > 0 {
		b.lead("Moves %s to the default project. Restoring won't undo that.", countOf(len(databases), "database"))
	}
	return nil
}

func warnRestoredInstance(ctx context.Context, b *mcpFormBuilder, r *v1pb.UndeleteInstanceRequest) error {
	instance, err := getInstanceMessageForLifecycle(ctx, b.store, r.GetName())
	if err != nil {
		return err
	}
	b.warnNotMasked(ctx, instance.Metadata.GetActivation())
	return nil
}

func warnRemovedDataSource(ctx context.Context, b *mcpFormBuilder, r *v1pb.RemoveDataSourceRequest) error {
	instance, err := getInstanceMessage(ctx, b.store, r.GetName())
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(instance.Metadata.GetDataSources()), func(ds *storepb.DataSource) bool {
		return ds.GetId() == r.GetDataSource().GetId()
	})
	if hasReadOnly(instance.Metadata.GetDataSources()) && !hasReadOnly(kept) {
		b.lead("Queries then connect with the admin data source.")
	}
	return nil
}

// warnDataSourceUpdate says where a stored password goes when the update moves
// the data source and does not replace it. A private key stays on the server.
func warnDataSourceUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateDataSourceRequest) error {
	instance, err := getInstanceMessage(ctx, b.store, r.GetName())
	if err != nil {
		return err
	}
	i := slices.IndexFunc(instance.Metadata.GetDataSources(), func(ds *storepb.DataSource) bool { return ds.GetId() == r.GetDataSource().GetId() })
	if i < 0 {
		return nil
	}
	stored, paths := instance.Metadata.GetDataSources()[i], r.GetUpdateMask().GetPaths()
	updated := proto.CloneOf(stored)
	if err := applyDataSourceUpdateMask(updated, r.GetDataSource(), paths); err != nil {
		return err
	}
	if proto.Equal(dataSourceDestination(updated), dataSourceDestination(stored)) {
		return nil
	}
	kept := func(path, secret string) bool { return secret != "" && !slices.Contains(paths, path) }
	database := kept("password", updated.GetPassword()) || kept("master_password", updated.GetMasterPassword()) ||
		(updated.GetExternalSecret() != nil && !slices.Contains(paths, "external_secret"))
	tunnel := kept("ssh_password", updated.GetSshPassword())
	var to []string
	was := dataSourceAddresses(stored)
	for _, address := range dataSourceAddresses(updated) {
		if database && !slices.Contains(was, address) {
			to = append(to, strconv.Quote(address))
		}
	}
	if ssh := net.JoinHostPort(updated.GetSshHost(), updated.GetSshPort()); updated.GetSshHost() != "" && (database || tunnel) && ssh != net.JoinHostPort(stored.GetSshHost(), stored.GetSshPort()) {
		to = append(to, strconv.Quote(ssh))
	}
	if len(to) == 0 && database && !maps.Equal(updated.GetExtraConnectionParameters(), stored.GetExtraConnectionParameters()) {
		to = append(to, strconv.Quote(dataSourceAddresses(updated)[0]))
	}
	if len(to) > 0 {
		b.lead("The stored secret goes to %s.", strings.Join(to, ", "))
	}
	return nil
}

func dataSourceAddresses(ds *storepb.DataSource) []string {
	addresses := []string{net.JoinHostPort(ds.GetHost(), ds.GetPort())}
	for _, address := range ds.GetAdditionalAddresses() {
		addresses = append(addresses, net.JoinHostPort(address.GetHost(), address.GetPort()))
	}
	return addresses
}

func warnProjectDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteProjectRequest) error {
	return b.warnPurgedProjects(ctx, []string{r.GetName()}, r.GetPurge())
}

func warnProjectBatchDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.BatchDeleteProjectsRequest) error {
	return b.warnPurgedProjects(ctx, r.GetNames(), r.GetPurge())
}

func (b *mcpFormBuilder) warnPurgedProjects(ctx context.Context, names []string, purge bool) error {
	if !purge {
		return nil
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		ids = append(ids, projectOf(name))
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	databases, losing, err := b.store.CountChangedByPurge(ctx, workspaceID, ids)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if databases > 0 {
		defaultProjectID, err := b.store.GetDefaultProjectID(ctx, workspaceID)
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to find the default project: %v", err).WithCause(err)
		}
		moving, err := b.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: workspaceID, ProjectIDs: &ids})
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to list the databases that move: %v", err).WithCause(err)
		}
		var moves []databaseMove
		for _, database := range moving {
			if database.InstanceProjectID != nil {
				continue
			}
			after := *database
			after.ProjectID = defaultProjectID
			moves = append(moves, databaseMove{before: database, after: &after})
		}
		lost, err := b.unmaskedByMoves(ctx, moves)
		if err != nil {
			return err
		}
		// One sentence, so that the form has a line for what else is lost.
		effect := ""
		switch {
		case lost.columns > 0:
			effect = ", unmasking " + countOf(lost.columns, "column")
		case lost.uncounted > 0:
			effect = ", which may unmask columns"
		default:
		}
		b.lead("Moves %s to the default project%s.", countOf(databases, "database"), effect)
	}
	if losing > 0 {
		b.lead("Deletes saved queries in %s.", countOf(losing, "other project"))
	}
	return nil
}

func warnRestoredProject(ctx context.Context, b *mcpFormBuilder, r *v1pb.UndeleteProjectRequest) error {
	waiting, err := b.store.CountWaitingTaskRuns(ctx, projectOf(r.GetName()))
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if waiting > 0 {
		b.lead("Starts %s again.", countOf(waiting, "waiting task run"))
	}
	return nil
}

func warnDatabaseUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateDatabaseRequest) error {
	return b.warnDatabaseUpdates(ctx, []*v1pb.UpdateDatabaseRequest{r})
}

func warnDatabaseBatchUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.BatchUpdateDatabasesRequest) error {
	return b.warnDatabaseUpdates(ctx, r.GetRequests())
}

func (b *mcpFormBuilder) warnDatabaseUpdates(ctx context.Context, requests []*v1pb.UpdateDatabaseRequest) error {
	var moves []databaseMove
	var left, inherited, names []string
	for _, r := range requests {
		names = append(names, r.GetDatabase().GetName())
	}
	databases, err := listDatabasesByName(ctx, b.store, names, false)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	instances, err := listDatabaseInstances(ctx, b.store, slices.Collect(maps.Values(databases)))
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	for _, r := range requests {
		_, instanceID, name, err := common.GetDatabaseResourceName(r.GetDatabase().GetName())
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		before := databases[store.DatabaseKey{InstanceID: instanceID, DatabaseName: name}]
		if before == nil {
			continue
		}
		paths, after := r.GetUpdateMask().GetPaths(), *before
		if to := projectOf(r.GetDatabase().GetProject()); slices.Contains(paths, "project") && to != before.ProjectID {
			after.ProjectID = to
			if from := strconv.Quote(before.ProjectID); !slices.Contains(left, from) {
				left = append(left, from)
			}
		}
		if slices.Contains(paths, "labels") {
			after.Metadata = proto.CloneOf(before.Metadata)
			after.Metadata.Labels = r.GetDatabase().GetLabels()
		}
		if slices.Contains(paths, "environment") {
			after.EnvironmentID = environmentIDOf(r.GetDatabase().GetEnvironment())
			after.EffectiveEnvironmentID = after.EnvironmentID
			if after.EnvironmentID == nil {
				if instance := instances[instanceID]; instance.EnvironmentID != nil && *instance.EnvironmentID != "" {
					after.EffectiveEnvironmentID = instance.EnvironmentID
					if to := strconv.Quote(*instance.EnvironmentID); !slices.Contains(inherited, to) {
						inherited = append(inherited, to)
					}
				}
			}
		}
		moves = append(moves, databaseMove{before: before, after: &after})
	}
	if len(left) > 0 {
		noun := "project"
		if len(left) > 1 {
			noun = "projects"
		}
		b.lead("The roles and policies of %s %s stop applying.", noun, strings.Join(left, ", "))
	}
	if len(inherited) > 0 {
		b.lead("Takes the environment of its instance, %s.", strings.Join(inherited, ", "))
	}
	return b.warnMoves(ctx, moves)
}

// databaseMove is a database before and after a change to its project,
// environment or labels.
type databaseMove struct {
	before, after *store.DatabaseMessage
}

func (b *mcpFormBuilder) warnMoves(ctx context.Context, moves []databaseMove) error {
	if len(moves) == 0 {
		return nil
	}
	if err := b.warnGroupsOf(ctx, moves); err != nil {
		return err
	}
	return b.warnUnmaskedByMoves(ctx, moves)
}

// warnGroupsOf names the groups that databases join, and those they leave while
// staying in the project.
func (b *mcpFormBuilder) warnGroupsOf(ctx context.Context, moves []databaseMove) error {
	before, after := map[string][]*store.DatabaseMessage{}, map[string][]*store.DatabaseMessage{}
	for _, move := range moves {
		if move.before.ProjectID == move.after.ProjectID {
			before[move.before.ProjectID] = append(before[move.before.ProjectID], move.before)
		}
		after[move.after.ProjectID] = append(after[move.after.ProjectID], move.after)
	}
	groups, err := b.store.ListDatabaseGroups(ctx, &store.FindDatabaseGroupMessage{ProjectIDs: slices.Sorted(maps.Keys(after))})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list database groups: %v", err).WithCause(err)
	}
	var joined, left []string
	for _, group := range groups {
		was := databasesMatching(ctx, group, before[group.ProjectID])
		is := databasesMatching(ctx, group, after[group.ProjectID])
		gained, lost := databasesGained(was, is)
		if gained > 0 {
			joined = append(joined, strconv.Quote(group.ResourceID))
		}
		if lost > 0 {
			left = append(left, strconv.Quote(group.ResourceID))
		}
	}
	if len(joined) > 0 {
		b.lead("Joins %s.", namesOrCount(joined, "database group"))
	}
	if len(left) > 0 {
		b.lead("Leaves %s.", namesOrCount(left, "database group"))
	}
	return nil
}

// databasesMatching returns the databases a group's condition matches. A
// condition fails on a database without a label it reads, and that database is
// not in the group.
func databasesMatching(ctx context.Context, group *store.DatabaseGroupMessage, databases []*store.DatabaseMessage) []*store.DatabaseMessage {
	if matched, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, group, databases); err == nil {
		return matched
	}
	return slices.DeleteFunc(slices.Clone(databases), func(database *store.DatabaseMessage) bool {
		matched, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, group, []*store.DatabaseMessage{database})
		return err != nil || len(matched) == 0
	})
}

// namesOrCount names up to two of a kind, and counts more.
func namesOrCount(quoted []string, noun string) string {
	switch len(quoted) {
	case 1:
		return noun + " " + quoted[0]
	case 2:
		return noun + "s " + quoted[0] + " and " + quoted[1]
	default:
		return countOf(len(quoted), noun)
	}
}

func databasesGained(before, after []*store.DatabaseMessage) (gained, lost int) {
	was := map[store.DatabaseKey]bool{}
	for _, database := range before {
		was[store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = true
	}
	for _, database := range after {
		key := store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}
		if !was[key] {
			gained++
		}
		delete(was, key)
	}
	return gained, len(was)
}

func warnDatabaseGroupUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateDatabaseGroupRequest) error {
	if !slices.Contains(r.GetUpdateMask().GetPaths(), "database_expr") {
		return nil
	}
	projectID, groupID, err := common.GetProjectIDDatabaseGroupID(r.GetDatabaseGroup().GetName())
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	group, err := b.store.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{ProjectIDs: []string{projectID}, ResourceID: &groupID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get %s: %v", r.GetDatabaseGroup().GetName(), err).WithCause(err)
	}
	if group == nil {
		return nil
	}
	databases, err := b.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ProjectID: &projectID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the databases of project %q: %v", projectID, err).WithCause(err)
	}
	changed := *group
	changed.Expression = &expr.Expr{Expression: r.GetDatabaseGroup().GetDatabaseExpr().GetExpression()}
	if _, err := common.ValidateGroupCELExpr(changed.Expression.GetExpression()); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	was, is := databasesMatching(ctx, group, databases), databasesMatching(ctx, &changed, databases)
	switch gained, lost := databasesGained(was, is); {
	case gained > 0 && lost > 0:
		b.lead("The group gains %s and loses %d.", countOf(gained, "database"), lost)
	case gained > 0:
		b.lead("The group gains %s.", countOf(gained, "database"))
	case lost > 0:
		b.lead("The group loses %s.", countOf(lost, "database"))
	default:
	}
	return nil
}

func warnDatabaseGroupDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteDatabaseGroupRequest) error {
	open, err := b.store.CountOpenPlansTargeting(ctx, projectOfName(r.GetName()), r.GetName())
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if open > 0 {
		b.lead("%s targeting it can no longer roll out.", countOf(open, "open plan"))
	}
	return nil
}

func warnReviewConfigDeletion(ctx context.Context, b *mcpFormBuilder, r *v1pb.DeleteReviewConfigRequest) error {
	stored, err := storedReviewConfig(ctx, b.mcpForms, r.GetName())
	if err != nil {
		return err
	}
	environments, projects := 0, 0
	for _, resource := range messageAs[*v1pb.ReviewConfig](stored).GetResources() {
		if strings.HasPrefix(resource, common.EnvironmentNamePrefix) {
			environments++
		} else {
			projects++
		}
	}
	var from []string
	if environments > 0 {
		from = append(from, countOf(environments, "environment"))
	}
	if projects > 0 {
		from = append(from, countOf(projects, "project"))
	}
	if len(from) > 0 {
		b.lead("Stops reviewing SQL with it in %s.", joinAnd(from))
	}
	return nil
}

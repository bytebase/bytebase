package store_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestBatchCreateDatabaseDefault(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-b', 'default', 'Project B'),
			('project-c', 'default', 'Project C');
		INSERT INTO instance (resource_id, workspace, project, deleted) VALUES
			('workspace-instance', 'default', NULL, FALSE),
			('project-instance', 'default', 'project-b', FALSE),
			('archived-instance', 'default', NULL, TRUE);
		INSERT INTO db (instance, project, name, deleted) VALUES
			('workspace-instance', 'project-c', 'returned', TRUE),
			('project-instance', 'project-c', 'misplaced', FALSE);
	`)
	ctx, s := fixture.ctx, fixture.store

	created, err := s.BatchCreateDatabaseDefault(ctx, "workspace-instance", "default", []string{"returned", "app", "app"})
	require.NoError(t, err)
	projects := map[string]string{}
	for _, database := range created {
		require.False(t, database.Deleted)
		projects[database.DatabaseName] = database.ProjectID
	}
	require.Equal(t, map[string]string{"app": "default", "returned": "project-c"}, projects)

	_, err = s.BatchCreateDatabaseDefault(ctx, "project-instance", "default", []string{"app", "misplaced"})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	databases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{InstanceID: new("project-instance")})
	require.NoError(t, err)
	require.Len(t, databases, 1)

	_, err = s.BatchCreateDatabaseDefault(ctx, "workspace-instance", "", []string{"other"})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	for _, instanceID := range []string{"archived-instance", "missing"} {
		_, err = s.BatchCreateDatabaseDefault(ctx, instanceID, "default", []string{"app"})
		require.Equal(t, common.NotFound, common.ErrorCode(err))
	}
}

func TestBatchUpdateDatabasesMarksDeleted(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default'), ('instance-b', 'default');
		INSERT INTO db (instance, project, name) VALUES
			('instance-a', 'default', 'app'),
			('instance-a', 'default', 'kept'),
			('instance-b', 'default', 'app');
	`)
	err := fixture.store.BatchUpdateDatabases(fixture.ctx,
		[]*store.DatabaseMessage{{InstanceID: "instance-a", DatabaseName: "app"}},
		&store.BatchUpdateDatabases{Deleted: new(true)})
	require.NoError(t, err)
	databases, err := fixture.store.ListDatabases(fixture.ctx, &store.FindDatabaseMessage{})
	require.NoError(t, err)
	var names []string
	for _, database := range databases {
		names = append(names, database.String())
	}
	require.Equal(t, []string{"instances/instance-a/databases/kept", "instances/instance-b/databases/app"}, names)
}

func TestCreateRevisions(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO db (instance, project, name) VALUES ('instance-a', 'default', 'app');
	`)
	ctx, s := fixture.ctx, fixture.store
	revision := func(version string) *store.RevisionMessage {
		return &store.RevisionMessage{
			InstanceID: "instance-a", DatabaseName: "app", Version: version,
			Payload: &storepb.RevisionPayload{Type: storepb.SchemaChangeType_VERSIONED},
		}
	}
	list := func() []*store.RevisionMessage {
		revisions, err := s.ListRevisions(ctx, &store.FindRevisionMessage{InstanceID: "instance-a"})
		require.NoError(t, err)
		return revisions
	}

	first, second := revision("1"), revision("2")
	require.NoError(t, s.CreateRevisions(ctx, "instance-a", "app", first, second))
	stored := list()
	require.Len(t, stored, 2)
	require.Equal(t, second.ResourceID, stored[0].ResourceID)
	require.Equal(t, first.ResourceID, stored[1].ResourceID)
	require.True(t, first.CreatedAt.Equal(stored[1].CreatedAt))

	// A version the database already has saves none of the batch.
	require.Error(t, s.CreateRevisions(ctx, "instance-a", "app", revision("3"), revision("1")))
	require.Len(t, list(), 2)
}

func TestFailWaitingTaskRunsCollision(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description) VALUES
			(101, 'creator@example.com', 'project-a', 'Plan A', ''),
			(101, 'creator@example.com', 'project-b', 'Plan B', '');
		INSERT INTO task (id, project, plan_id, instance, environment, type) VALUES
			(101, 'project-a', 101, 'instance-a', 'test', 'DATABASE_MIGRATE'),
			(102, 'project-a', 101, 'instance-a', 'test', 'DATABASE_MIGRATE'),
			(103, 'project-a', 101, 'instance-a', 'test', 'DATABASE_MIGRATE'),
			(101, 'project-b', 101, 'instance-a', 'test', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status) VALUES
			(101, 'project-a', 101, 0, 'PENDING'),
			(102, 'project-a', 102, 0, 'AVAILABLE'),
			(103, 'project-a', 103, 0, 'RUNNING'),
			(101, 'project-b', 101, 0, 'PENDING');
	`)
	ctx, s := fixture.ctx, fixture.store

	failed, err := s.FailWaitingTaskRuns(ctx, []*store.TaskRunMessage{
		{ProjectID: "project-a", ID: 101},
		{ProjectID: "project-a", ID: 102},
		{ProjectID: "project-a", ID: 103},
	}, &storepb.TaskRunResult{Detail: "no license"})
	require.NoError(t, err)
	require.Len(t, failed, 2)
	require.Equal(t, int64(101), failed[0].ID)
	require.Equal(t, int64(102), failed[1].ID)

	for projectID, want := range map[string]map[int64]storepb.TaskRun_Status{
		"project-a": {101: storepb.TaskRun_FAILED, 102: storepb.TaskRun_FAILED, 103: storepb.TaskRun_RUNNING},
		"project-b": {101: storepb.TaskRun_PENDING},
	} {
		taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: projectID})
		require.NoError(t, err)
		got := map[int64]storepb.TaskRun_Status{}
		for _, taskRun := range taskRuns {
			got[taskRun.ID] = taskRun.Status
			if taskRun.Status == storepb.TaskRun_FAILED {
				require.Equal(t, "no license", taskRun.ResultProto.GetDetail())
			}
		}
		require.Equal(t, want, got)
	}
}

func TestCreatePendingTaskRunsRejectsArchivedInstance(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace, deleted) VALUES ('instance-a', 'default', FALSE), ('instance-b', 'default', TRUE);
		INSERT INTO plan (id, creator, project, name, description) VALUES (101, 'creator@example.com', 'project-b', 'Plan', '');
		INSERT INTO task (id, project, plan_id, instance, type) VALUES
			(101, 'project-b', 101, 'instance-a', 'DATABASE_MIGRATE'),
			(102, 'project-b', 101, 'instance-b', 'DATABASE_MIGRATE');
	`)
	err := fixture.store.CreatePendingTaskRuns(fixture.ctx, "",
		&store.TaskRunMessage{ProjectID: "project-b", TaskUID: 101},
		&store.TaskRunMessage{ProjectID: "project-b", TaskUID: 102})
	require.Equal(t, common.Conflict, common.ErrorCode(err))
	require.ErrorContains(t, err, "instance instance-b is archived")
}

func TestArchiveInstanceMovesDatabasesOfManyProjects(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-b', 'default', 'Project B'),
			('project-c', 'default', 'Project C');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO db (instance, project, name) VALUES
			('instance-a', 'project-b', 'app1'),
			('instance-a', 'project-c', 'app2');
	`)
	ctx, s := fixture.ctx, fixture.store
	archive := func(destination string) error {
		_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
			ResourceID: new("instance-a"), Workspace: "default", Deleted: new(true), MoveDatabasesToProjectID: &destination,
		})
		return err
	}
	err := archive("missing")
	require.Equal(t, common.NotFound, common.ErrorCode(err))
	require.ErrorContains(t, err, "project missing not found")

	require.NoError(t, archive("default"))
	for _, name := range []string{"app1", "app2"} {
		require.Equal(t, "default", getDatabaseProject(ctx, t, s, "instance-a", name))
	}
}

func TestSendSignals(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, cancel := context.WithTimeout(fixture.ctx, 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, fixture.pgURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, "LISTEN "+store.SignalChannel)
	require.NoError(t, err)

	require.NoError(t, fixture.store.SendSignals(ctx,
		&storepb.Signal{Type: storepb.Signal_CANCEL_TASK_RUN, Project: "project-a", Uid: 101},
		&storepb.Signal{Type: storepb.Signal_CANCEL_TASK_RUN, Project: "project-a", Uid: 102},
	))
	var uids []int64
	for range 2 {
		notification, err := conn.WaitForNotification(ctx)
		require.NoError(t, err)
		signal := &storepb.Signal{}
		require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(notification.Payload), signal))
		require.Equal(t, storepb.Signal_CANCEL_TASK_RUN, signal.Type)
		require.Equal(t, "project-a", signal.Project)
		uids = append(uids, signal.Uid)
	}
	slices.Sort(uids)
	require.Equal(t, []int64{101, 102}, uids)
}

func TestListActiveProjectIDs(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO workspace (resource_id) VALUES ('other');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'other', 'Project B');
	`)
	ids := []string{"default", "project-a", "project-b", "missing"}
	active, err := fixture.store.ListActiveProjectIDs(fixture.ctx, "", ids)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"default": true, "project-b": true}, active)
	active, err = fixture.store.ListActiveProjectIDs(fixture.ctx, "default", ids)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"default": true}, active)
}

func TestUpdateDatabases(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO instance (resource_id, workspace, environment, deleted) VALUES
			('instance-a', 'default', 'prod', FALSE),
			('instance-b', 'default', NULL, FALSE),
			('archived', 'default', NULL, TRUE);
		INSERT INTO db (instance, project, name, environment, metadata) VALUES
			('instance-a', 'default', 'app', 'test', '{"labels": {"region": "asia"}}'),
			('instance-b', 'default', 'app', NULL, '{"release": "r1"}'),
			('archived', 'default', 'app', NULL, '{}');
	`)
	ctx, s := fixture.ctx, fixture.store
	label := func(value string) func(*storepb.DatabaseMetadata) {
		return func(metadata *storepb.DatabaseMetadata) { metadata.Labels = map[string]string{"region": value} }
	}
	patch := func(instanceID string, updates ...func(*storepb.DatabaseMetadata)) *store.UpdateDatabaseMessage {
		return &store.UpdateDatabaseMessage{InstanceID: instanceID, DatabaseName: "app", MetadataUpdates: updates}
	}

	move := patch("instance-b", label("first"))
	move.ProjectID = new("project-a")
	clearEnvironment := patch("instance-a")
	clearEnvironment.EnvironmentID = new("")
	// The second patch of a database applies on top of its first.
	again := patch("instance-b", label("second"))
	var seen string
	again.ValidateReplaced = func(previous *store.DatabaseMessage) error {
		seen = previous.ProjectID + " " + previous.Metadata.GetLabels()["region"]
		return nil
	}
	updated, err := s.UpdateDatabases(ctx, move, clearEnvironment, again)
	require.NoError(t, err)
	require.Equal(t, "project-a first", seen)
	require.Len(t, updated, 3)
	require.Equal(t, updated[0], updated[2])
	require.Equal(t, "project-a", updated[0].ProjectID)
	require.Equal(t, "second", updated[0].Metadata.GetLabels()["region"])
	require.Equal(t, "r1", updated[0].Metadata.GetRelease())
	require.Nil(t, updated[1].EnvironmentID)
	require.Equal(t, "default", updated[1].ProjectID)
	require.Equal(t, "asia", updated[1].Metadata.GetLabels()["region"])

	missing := patch("instance-a", label("lost"))
	missing.DatabaseName = "missing"
	for _, refused := range []*store.UpdateDatabaseMessage{missing, patch("archived", label("lost")), patch("nowhere", label("lost"))} {
		_, err := s.UpdateDatabases(ctx, patch("instance-a", label("lost")), refused)
		require.Equal(t, common.NotFound, common.ErrorCode(err))
	}
	database, err := s.GetDatabase(ctx, &store.FindDatabaseMessage{InstanceID: new("instance-a"), DatabaseName: new("app")})
	require.NoError(t, err)
	require.Equal(t, "asia", database.Metadata.GetLabels()["region"], "a refused batch writes nothing")
}

// Two batches that name the same databases in opposite orders both finish.
func TestUpdateDatabasesOppositeOrders(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO db (instance, project, name) SELECT 'instance-a', 'default', 'db' || i FROM generate_series(1, 50) AS i;
	`)
	ctx, s := fixture.ctx, fixture.store
	var forward []*store.UpdateDatabaseMessage
	for i := range 50 {
		forward = append(forward, &store.UpdateDatabaseMessage{InstanceID: "instance-a", DatabaseName: "db" + strconv.Itoa(i+1), ProjectID: new("project-a")})
	}
	backward := slices.Clone(forward)
	slices.Reverse(backward)
	group, ctx := errgroup.WithContext(ctx)
	for range 10 {
		for _, patches := range [][]*store.UpdateDatabaseMessage{forward, backward} {
			group.Go(func() error {
				_, err := s.UpdateDatabases(ctx, patches...)
				return err
			})
		}
	}
	require.NoError(t, group.Wait())
}

func TestListReleasesByIDsCollision(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO release (project, creator, release_id, train, iteration) VALUES
			('project-a', 'creator@example.com', 'release-1', 'train', 0),
			('project-a', 'creator@example.com', 'release-2', 'train', 1),
			('project-a', 'creator@example.com', 'release-3', 'train', 2),
			('project-b', 'creator@example.com', 'release-1', 'train', 0);
	`)
	for projectID, want := range map[string]int{"project-a": 2, "project-b": 1} {
		releases, err := fixture.store.ListReleases(fixture.ctx, &store.FindReleaseMessage{ProjectID: &projectID, ReleaseIDs: []string{"release-1", "release-2"}})
		require.NoError(t, err)
		require.Len(t, releases, want)
		for _, release := range releases {
			require.Equal(t, projectID, release.ProjectID)
		}
	}
}

func TestRemovePolicyTag(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO policy (workspace, resource_type, resource, type, enforce, payload) VALUES
			('default', 'PROJECT', 'projects/a', 'TAG', TRUE, '{"tags": {"review": "one", "other": "kept"}}'),
			('default', 'PROJECT', 'projects/b', 'TAG', TRUE, '{"tags": {"review": "two"}}'),
			('default', 'PROJECT', 'projects/c', 'TAG', FALSE, '{"tags": {"review": "one"}}'),
			('default', 'PROJECT', 'projects/d', 'TAG', TRUE, '{}');
	`)
	ctx, s := fixture.ctx, fixture.store
	require.NoError(t, s.RemovePolicyTag(ctx, "another", "review", "two"))
	require.NoError(t, s.RemovePolicyTag(ctx, "default", "review", "one"))
	policies, err := s.ListPolicies(ctx, &store.FindPolicyMessage{Workspace: "default", Type: new(storepb.Policy_TAG), ShowAll: true})
	require.NoError(t, err)
	tags := map[string]map[string]string{}
	for _, policy := range policies {
		payload := &storepb.TagPolicy{}
		require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(policy.Payload), payload))
		tags[policy.Resource] = payload.Tags
	}
	require.Equal(t, map[string]map[string]string{
		"projects/a": {"other": "kept"},
		"projects/b": {"review": "two"},
		"projects/c": {"review": "one"},
		"projects/d": nil,
	}, tags)
}

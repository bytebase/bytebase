package v1

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/review"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/store"
)

// TestClassifyRolloutError pins the two answers a rollout caller acts on. The
// races that produce them — an approval reset while the rollout was being
// built, a draft that was never submitted — are pinned against the database
// in component/review.
func TestClassifyRolloutError(t *testing.T) {
	t.Parallel()
	workflowErr := func(reason review.ErrorReason) error {
		return &review.Error{Code: review.ErrorFailedPrecondition, Reason: reason, Err: errors.New("refused")}
	}
	require.ErrorIs(t, classifyRolloutError(workflowErr(review.ReasonDraftIssue)), errDraftIssueNotSubmitted)
	require.True(t, IsRolloutIssueRequiredError(classifyRolloutError(workflowErr(review.ReasonIssueRequired))))
	require.True(t, IsStaleRolloutApprovalError(classifyRolloutError(workflowErr(review.ReasonApprovalRequired))))
	require.True(t, IsStaleRolloutApprovalError(classifyRolloutError(workflowErr(review.ReasonStaleInput))))
	require.True(t, IsStaleRolloutApprovalError(classifyRolloutError(errors.Wrap(errStaleRolloutApproval, "building tasks"))))

	other := errors.New("failed to get pipeline create")
	require.Equal(t, other, classifyRolloutError(other), "anything else passes through as it came")
}

func TestConvertToTaskReturnsSkipperAndTime(t *testing.T) {
	skipTime := time.Date(2026, 10, 5, 7, 14, 0, 0, time.UTC)
	databaseName := "db1"
	task := &store.TaskMessage{
		ProjectID: "project-a", PlanID: 101, ID: 101, Environment: "test",
		InstanceID: "instance-a", DatabaseName: &databaseName, Type: storepb.Task_DATABASE_MIGRATE,
		Payload: &storepb.Task{
			Skipped: true, SkippedReason: "fixed in git",
			Skipper: "alex@example.com", SkipTime: timestamppb.New(skipTime),
		},
	}
	v1Task, err := convertToTask(&store.ProjectMessage{ResourceID: "project-a"}, task)
	require.NoError(t, err)
	require.Equal(t, "users/alex@example.com", v1Task.Skipper)
	require.True(t, v1Task.SkipTime.AsTime().Equal(skipTime))

	// A task skipped before the skipper was recorded has neither.
	task.Payload.Skipper, task.Payload.SkipTime = "", nil
	v1Task, err = convertToTask(&store.ProjectMessage{ResourceID: "project-a"}, task)
	require.NoError(t, err)
	require.Empty(t, v1Task.Skipper)
	require.Nil(t, v1Task.SkipTime)
}

// countingPendingLister records each query and reports every version
// pending, as for new databases.
type countingPendingLister struct {
	namesOf map[string][]string
	calls   int
}

func (c *countingPendingLister) ListPendingReleaseVersions(_ context.Context, instanceID string, databaseNames, versions []string) ([]*store.PendingReleaseVersion, error) {
	c.calls++
	c.namesOf[instanceID] = databaseNames
	var pending []*store.PendingReleaseVersion
	for _, name := range databaseNames {
		for _, version := range versions {
			pending = append(pending, &store.PendingReleaseVersion{DatabaseName: name, Version: version})
		}
	}
	return pending, nil
}

func TestReleaseStatesReadOnePendingQueryPerInstance(t *testing.T) {
	release := &store.ReleaseMessage{Payload: &storepb.ReleasePayload{
		Type:  storepb.SchemaChangeType_VERSIONED,
		Files: []*storepb.ReleasePayload_File{{Version: "001"}, {Version: "002"}},
	}}
	databases := []*store.DatabaseMessage{
		{InstanceID: "instance-a", DatabaseName: "db1"},
		{InstanceID: "instance-a", DatabaseName: "db2"},
		{InstanceID: "instance-b", DatabaseName: "db1"},
		{InstanceID: "instance-a", DatabaseName: "db3"},
	}
	lister := &countingPendingLister{namesOf: map[string][]string{}}
	states, err := computeReleaseStates(context.Background(), lister, release, databases)
	require.NoError(t, err)

	require.Equal(t, 2, lister.calls)
	require.Equal(t, map[string][]string{
		"instance-a": {"db1", "db2", "db3"},
		"instance-b": {"db1"},
	}, lister.namesOf)
	// Every version pending: one range per target.
	require.Len(t, states, 4)
	for _, database := range databases {
		state := states[releaseStateKey(database)]
		require.Len(t, state.GetPendingRanges(), 1)
		require.Equal(t, int32(0), state.PendingRanges[0].Start)
		require.Equal(t, int32(2), state.PendingRanges[0].End)
	}
}

func TestReleaseStateStoresPendingFilesAsRanges(t *testing.T) {
	deletedAt := time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC)
	deleter := "alex@example.com"
	versions := []string{"001", "002", "003", "004", "005", "006"}
	pending := map[string]*store.PendingReleaseVersion{
		"001": {Version: "001"},
		"004": {Version: "004"},
		"005": {Version: "005", DeletedAt: &deletedAt, Deleter: deleter},
		"006": {Version: "006"},
	}
	state := releaseStateOf(versions, pending, timestamppb.Now())

	type span struct{ start, end int32 }
	var spans []span
	for _, r := range state.GetPendingRanges() {
		spans = append(spans, span{r.Start, r.End})
	}
	require.Equal(t, []span{{0, 1}, {3, 6}}, spans)
	require.Equal(t, int32(2), state.AppliedCount)
	require.Len(t, state.DeletedRevisions, 1)
	require.Equal(t, "005", state.DeletedRevisions[0].Version)
	require.Equal(t, deleter, state.DeletedRevisions[0].Deleter)
	require.True(t, state.DeletedRevisions[0].DeleteTime.AsTime().Equal(deletedAt))

	// A large release on a new database is still one range.
	many := make([]string, 500)
	all := map[string]*store.PendingReleaseVersion{}
	for i := range many {
		many[i] = fmt.Sprintf("%04d", i)
		all[many[i]] = &store.PendingReleaseVersion{Version: many[i]}
	}
	fresh := releaseStateOf(many, all, timestamppb.Now())
	require.Len(t, fresh.PendingRanges, 1)
	require.Equal(t, int32(500), fresh.PendingRanges[0].End)
}

// db1 has 001 and 002 live and 003 deleted; its sibling db2 on the same
// instance has 003 live; db3 is new apart from a declarative revision of 001.
// instance-b also has a db1, with 003 live, read in the same batch.
const releaseStateFixtureSQL = `
	INSERT INTO workspace (resource_id) VALUES ('default');
	INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	INSERT INTO instance (resource_id, workspace, environment, metadata)
		VALUES ('instance-a', 'default', 'test', '{"engine":"POSTGRES"}'),
		       ('instance-b', 'default', 'test', '{"engine":"POSTGRES"}');
	INSERT INTO db (instance, name, project, environment) VALUES
		('instance-a', 'db1', 'project-a', 'test'),
		('instance-a', 'db2', 'project-a', 'test'),
		('instance-a', 'db3', 'project-a', 'test'),
		('instance-b', 'db1', 'project-a', 'test');
	INSERT INTO revision (instance, db_name, version, payload, deleter, deleted_at) VALUES
		('instance-a', 'db1', '001', '{"type":"VERSIONED"}', NULL, NULL),
		('instance-a', 'db1', '002', '{"type":"VERSIONED"}', NULL, NULL),
		('instance-a', 'db1', '003', '{"type":"VERSIONED"}', 'old@example.com', '2026-10-01T08:00:00Z'),
		('instance-a', 'db1', '003', '{"type":"VERSIONED"}', 'alex@example.com', '2026-10-05T09:30:00Z'),
		('instance-a', 'db2', '003', '{"type":"VERSIONED"}', NULL, NULL),
		('instance-a', 'db3', '001', '{"type":"DECLARATIVE"}', NULL, NULL),
		('instance-b', 'db1', '003', '{"type":"VERSIONED"}', NULL, NULL);
	INSERT INTO release (project, iteration, release_id, creator, payload) VALUES
		('project-a', 1, 'r1', 'ci@example.com',
		 '{"type":"VERSIONED","files":[{"path":"001_init.sql","version":"001"},{"path":"002_orders.sql","version":"002"},{"path":"003_index.sql","version":"003"}]}'),
		('project-a', 2, 'r2', 'ci@example.com',
		 '{"type":"DECLARATIVE","files":[{"path":"schema.sql","version":"001"}]}');
	INSERT INTO release (project, iteration, release_id, creator, payload, deleted) VALUES
		('project-a', 3, 'r3', 'ci@example.com',
		 '{"type":"VERSIONED","files":[{"path":"001_init.sql","version":"001"}]}', TRUE);
`

type versionedReleaseGetter struct{}

func (versionedReleaseGetter) GetRelease(context.Context, *store.FindReleaseMessage) (*store.ReleaseMessage, error) {
	return &store.ReleaseMessage{Payload: &storepb.ReleasePayload{
		Type:  storepb.SchemaChangeType_VERSIONED,
		Files: []*storepb.ReleasePayload_File{{Version: "001"}},
	}}, nil
}

// failingPendingLister fails on instance-b and finds everything applied
// elsewhere.
type failingPendingLister struct{}

func (failingPendingLister) ListPendingReleaseVersions(_ context.Context, instanceID string, _, _ []string) ([]*store.PendingReleaseVersion, error) {
	if instanceID == "instance-b" {
		return nil, errors.New("connection reset")
	}
	return nil, nil
}

// The state is a preview: a failed read leaves that release's tasks without
// one, and the other release's tasks keep theirs.
func TestReleaseStateReadFailureLeavesOnlyThatReleaseWithoutState(t *testing.T) {
	taskOf := func(instanceID, release string) *store.TaskMessage {
		db := "db1"
		return &store.TaskMessage{
			InstanceID:   instanceID,
			DatabaseName: &db,
			Payload:      &storepb.Task{Source: &storepb.Task_Release{Release: release}},
		}
	}
	ok := taskOf("instance-a", "projects/project-a/releases/r1")
	failed := taskOf("instance-b", "projects/project-a/releases/r2")
	attachReleaseStates(context.Background(), versionedReleaseGetter{}, failingPendingLister{}, []*store.TaskMessage{failed, ok})
	require.Equal(t, int32(1), ok.Payload.GetReleaseState().GetAppliedCount())
	require.Nil(t, failed.Payload.GetReleaseState())
}

func TestRolloutCreationStoresReleaseState(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, releaseStateFixtureSQL)
	require.NoError(t, err)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "default")

	before := time.Now()
	tasks, err := getTaskCreatesFromChangeDatabaseConfig(ctx, s,
		&storepb.PlanConfig_Spec{Id: "spec-1"},
		&storepb.PlanConfig_ChangeDatabaseConfig{
			Targets: []string{
				"instances/instance-a/databases/db1",
				"instances/instance-a/databases/db2",
				"instances/instance-a/databases/db3",
				"instances/instance-b/databases/db1",
			},
			Release: "projects/project-a/releases/r1",
		}, "project-a")
	require.NoError(t, err)
	require.Len(t, tasks, 4)
	// The builder runs for every stage; only the tasks being created are read.
	for _, task := range tasks {
		require.Nil(t, task.Payload.GetReleaseState())
	}
	attachReleaseStates(ctx, s, s, tasks)

	stateOf := map[string]*storepb.Task_ReleaseState{}
	for _, task := range tasks {
		if task.InstanceID == "instance-a" {
			stateOf[*task.DatabaseName] = task.Payload.GetReleaseState()
		}
	}
	files := []string{"001", "002", "003"}
	pendingOf := func(state *storepb.Task_ReleaseState) []string {
		var versions []string
		for _, r := range state.GetPendingRanges() {
			versions = append(versions, files[r.Start:r.End]...)
		}
		return versions
	}

	// Two of three applied; the target's own deleted revision does not count,
	// and the sibling's live 003 does not either. The newest deletion is kept.
	db1 := stateOf["db1"]
	require.NotNil(t, db1)
	require.Equal(t, []string{"003"}, pendingOf(db1))
	require.Equal(t, int32(2), db1.AppliedCount)
	require.Len(t, db1.DeletedRevisions, 1)
	require.Equal(t, "003", db1.DeletedRevisions[0].Version)
	require.Equal(t, "alex@example.com", db1.DeletedRevisions[0].Deleter)
	require.Equal(t, time.Date(2026, 10, 5, 9, 30, 0, 0, time.UTC), db1.DeletedRevisions[0].DeleteTime.AsTime())
	require.WithinDuration(t, before, db1.ComputeTime.AsTime(), time.Minute)

	var db1Task *store.TaskMessage
	for _, task := range tasks {
		if task.InstanceID == "instance-a" && *task.DatabaseName == "db1" {
			db1Task = task
		}
	}
	db1Task.ProjectID, db1Task.PlanID, db1Task.ID = "project-a", 101, 101
	v1Task, err := convertToTask(&store.ProjectMessage{ResourceID: "project-a"}, db1Task)
	require.NoError(t, err)
	v1State := v1Task.GetDatabaseUpdate().GetReleaseState()
	require.NotNil(t, v1State)
	require.Equal(t, int32(2), v1State.AppliedCount)
	require.Equal(t, int32(1), v1State.PendingCount)
	require.Len(t, v1State.PendingRanges, 1)
	require.Equal(t, int32(2), v1State.PendingRanges[0].Start)
	require.Equal(t, int32(3), v1State.PendingRanges[0].End)
	require.Len(t, v1State.DeletedRevisions, 1)
	require.Equal(t, "003", v1State.DeletedRevisions[0].Version)
	require.Equal(t, "users/alex@example.com", v1State.DeletedRevisions[0].Deleter)
	require.True(t, v1State.DeletedRevisions[0].DeleteTime.AsTime().Equal(db1.DeletedRevisions[0].DeleteTime.AsTime()))
	require.True(t, v1State.ComputeTime.AsTime().Equal(db1.ComputeTime.AsTime()))

	// The sibling's state is its own.
	db2 := stateOf["db2"]
	require.Equal(t, []string{"001", "002"}, pendingOf(db2))
	require.Equal(t, int32(1), db2.AppliedCount)
	require.Empty(t, db2.DeletedRevisions)

	// A new database applies everything; a declarative revision is not a version.
	db3 := stateOf["db3"]
	require.Equal(t, []string{"001", "002", "003"}, pendingOf(db3))
	require.Equal(t, int32(0), db3.AppliedCount)

	// The other instance's db1 shares the name and the batch, not the state.
	var otherDB1 *storepb.Task_ReleaseState
	for _, task := range tasks {
		if task.InstanceID == "instance-b" && *task.DatabaseName == "db1" {
			otherDB1 = task.Payload.GetReleaseState()
		}
	}
	require.Equal(t, []string{"001", "002"}, pendingOf(otherDB1))
	require.Equal(t, int32(1), otherDB1.AppliedCount)

	// A declarative release computes its diff when it runs: no stored state.
	declarative, err := getTaskCreatesFromChangeDatabaseConfig(ctx, s,
		&storepb.PlanConfig_Spec{Id: "spec-2"},
		&storepb.PlanConfig_ChangeDatabaseConfig{
			Targets: []string{"instances/instance-a/databases/db3"},
			Release: "projects/project-a/releases/r2",
		}, "project-a")
	require.NoError(t, err)
	require.Len(t, declarative, 1)
	attachReleaseStates(ctx, s, s, declarative)
	require.Nil(t, declarative[0].Payload.GetReleaseState())
	declarative[0].ProjectID, declarative[0].PlanID, declarative[0].ID = "project-a", 102, 103
	v1Declarative, err := convertToTask(&store.ProjectMessage{ResourceID: "project-a"}, declarative[0])
	require.NoError(t, err)
	require.Nil(t, v1Declarative.GetDatabaseUpdate().GetReleaseState())

	// A deleted release still gets its task, with no stored state, so the run
	// reports the missing release where users see it.
	missing, err := getTaskCreatesFromChangeDatabaseConfig(ctx, s,
		&storepb.PlanConfig_Spec{Id: "spec-3"},
		&storepb.PlanConfig_ChangeDatabaseConfig{
			Targets: []string{"instances/instance-a/databases/db3"},
			Release: "projects/project-a/releases/r3",
		}, "project-a")
	require.NoError(t, err)
	require.Len(t, missing, 1)
	attachReleaseStates(ctx, s, s, missing)
	require.Nil(t, missing[0].Payload.GetReleaseState())
}

func TestGenerateRestoreSQL(t *testing.T) {
	database := &metadatapb.DatabaseSchemaMetadata{Name: "db", Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{{
		Name:    "t",
		Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}, {Name: "a", Type: "int"}},
		Indexes: []*metadatapb.IndexMetadata{{Name: "pk", Primary: true, Unique: true, Expressions: []string{"id"}}},
	}}}}}
	catalog := omnianalysis.Catalog{GetDatabase: func(context.Context, string) (*omnianalysis.Database, error) {
		return store.NewDatabaseMetadata(database, nil, nil, storepb.Engine_POSTGRES, false).Omni(), nil
	}}
	item := &storepb.PriorBackupDetail_Item{
		SourceTable:   &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/db", Table: "t"},
		TargetTable:   &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/bb", Schema: "bb", Table: "b_t"},
		StartPosition: &storepb.Position{Line: 3, Column: 0},
		EndPosition:   &storepb.Position{Line: 3, Column: math.MaxInt32},
	}
	sql, err := generateRestoreSQL(context.Background(), storepb.Engine_POSTGRES, catalog, false, "SET ROLE admin;\nDELETE FROM t WHERE id = 1;\nUPDATE t SET a = 2 WHERE id = 2;", item)
	require.NoError(t, err)
	require.Equal(t, "SET ROLE admin;\n/*\nOriginal SQL:\nUPDATE t SET a = 2 WHERE id = 2\n*/\n"+
		`INSERT INTO "public"."t" ("id", "a") SELECT "id", "a" FROM "bb"."b_t" ON CONFLICT ON CONSTRAINT "pk" DO UPDATE SET "a" = EXCLUDED."a";`, sql)

	_, err = generateRestoreSQL(context.Background(), storepb.Engine_OCEANBASE, catalog, false, "DELETE FROM t", item)
	require.EqualError(t, err, "engine OCEANBASE is not supported")
}

func TestBackupItemDatabases(t *testing.T) {
	for _, tc := range []struct {
		item *storepb.PriorBackupDetail_Item
		err  string
	}{
		{nil, "backup item is nil"},
		{&storepb.PriorBackupDetail_Item{}, "backup item source table is nil"},
		{&storepb.PriorBackupDetail_Item{SourceTable: &storepb.PriorBackupDetail_Item_Table{}}, "backup item target table is nil"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{},
		}, "failed to get source database ID for bad"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
		}, "failed to get target database ID for bad"},
	} {
		_, _, err := backupItemDatabases(tc.item)
		require.ErrorContains(t, err, tc.err)
	}

	source, backup, err := backupItemDatabases(&storepb.PriorBackupDetail_Item{
		SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
		TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/bak"},
	})
	require.NoError(t, err)
	require.Equal(t, "src", source)
	require.Equal(t, "bak", backup)
}

// Task run 101 is claimed but not started. Task run 102 starts while the cancel
// waits for its row, after the request already listed it as AVAILABLE.
func TestBatchCancelTaskRunsDuringStart(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-a', 'default', 'Project A'),
			('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			SELECT 101, 'creator@example.com', project, 'Plan', ''
			FROM unnest(ARRAY['project-a', 'project-b']) AS project;
		INSERT INTO task (id, project, plan_id, instance, environment, type)
			SELECT id, project, 101, 'instance-a', 'prod', 'DATABASE_MIGRATE'
			FROM unnest(ARRAY['project-a', 'project-b']) AS project, generate_series(101, 102) AS id;
		INSERT INTO task_run (id, project, task_id, attempt, status)
			SELECT run.id, project, run.id, 0, run.status
			FROM unnest(ARRAY['project-a', 'project-b']) AS project,
				(VALUES (101, 'RUNNING'), (102, 'AVAILABLE')) AS run(id, status);
	`)
	require.NoError(t, err)
	_, err = s.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/workspaceAdmin", Members: []string{common.FormatUserEmail("admin@example.com")}})
		return nil
	})
	require.NoError(t, err)
	iamManager := iam.NewManager(s, false)
	b, err := bus.New()
	require.NoError(t, err)
	service := NewRolloutService(s, nil, b, nil, iamManager)

	startedCtx, cancelStarted := context.WithCancel(ctx)
	defer cancelStarted()
	b.RunningTaskRunsCancelFunc.Store(bus.TaskRunRef{ProjectID: "project-a", ID: 102}, cancelStarted)
	otherCtx, cancelOther := context.WithCancel(ctx)
	defer cancelOther()
	b.RunningTaskRunsCancelFunc.Store(bus.TaskRunRef{ProjectID: "project-b", ID: 102}, cancelOther)

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	var blockerPID int
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&blockerPID))
	_, err = tx.ExecContext(ctx, `
		UPDATE task_run SET status = 'RUNNING', started_at = now() WHERE project = 'project-a' AND id = 102
	`)
	require.NoError(t, err)

	callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
	callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: "admin@example.com"})
	result := make(chan error, 1)
	go func() {
		_, err := service.BatchCancelTaskRuns(callerCtx, &v1pb.BatchCancelTaskRunsRequest{
			Parent: "projects/project-a/plans/101/rollout/stages/prod/tasks/-",
			TaskRuns: []string{
				common.FormatTaskRun("project-a", 101, "prod", 101, 101),
				common.FormatTaskRun("project-a", 101, "prod", 102, 102),
			},
		})
		result <- err
	}()
	require.Eventually(t, func() bool {
		var blocked bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
		)`, blockerPID).Scan(&blocked)
		return err == nil && blocked
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-result)

	statuses := func(projectID string) []storepb.TaskRun_Status {
		taskRuns, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{ProjectID: projectID})
		require.NoError(t, err)
		var got []storepb.TaskRun_Status
		for _, taskRun := range taskRuns {
			got = append(got, taskRun.Status)
		}
		return got
	}
	require.Equal(t, []storepb.TaskRun_Status{storepb.TaskRun_CANCELED, storepb.TaskRun_RUNNING}, statuses("project-a"))
	require.ErrorIs(t, startedCtx.Err(), context.Canceled, "a started task run must be signaled")
	require.Equal(t, []storepb.TaskRun_Status{storepb.TaskRun_RUNNING, storepb.TaskRun_AVAILABLE}, statuses("project-b"))
	require.NoError(t, otherCtx.Err())
}

// newRolloutConfirmationFixture returns a service over two projects that hold
// the same plan, two tasks in prod, and a caller who may run them.
func newRolloutConfirmationFixture(t *testing.T) (context.Context, *RolloutService, *store.Store) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-a', 'default', 'Project A'),
			('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('instance-a', 'default', '{"engine": "POSTGRES"}');
		INSERT INTO plan (id, creator, project, name, description)
			SELECT 101, 'creator@example.com', project, 'Add a column', ''
			FROM unnest(ARRAY['project-a', 'project-b']) AS project;
		INSERT INTO task (id, project, plan_id, instance, db_name, environment, type, payload)
			SELECT task.id, project, 101, 'instance-a', task.db_name, 'prod', 'DATABASE_MIGRATE', task.payload::jsonb
			FROM unnest(ARRAY['project-a', 'project-b']) AS project,
				(VALUES (101, 'orders', '{"enablePriorBackup": true}'), (102, 'users', '{}')) AS task(id, db_name, payload);
	`)
	require.NoError(t, err)
	_, err = s.PatchIamPolicy(ctx, "default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/workspaceAdmin", Members: []string{common.FormatUserEmail("admin@example.com")}})
		return nil
	})
	require.NoError(t, err)
	b, err := bus.New()
	require.NoError(t, err)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "admin@example.com"})
	return ctx, NewRolloutService(s, nil, b, nil, iam.NewManager(s, false)), s
}

// mcpRolloutSession is a session the gate has admitted under Read-write.
func mcpRolloutSession(ctx context.Context) context.Context {
	ctx = withMCPSettings(ctx, store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, nil, false))
	return context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
}

func runBothTasks() *v1pb.BatchRunTasksRequest {
	return &v1pb.BatchRunTasksRequest{
		Parent: "projects/project-a/plans/101/rollout/stages/prod",
		Tasks: []string{
			common.FormatTask("project-a", 101, "prod", 101),
			common.FormatTask("project-a", 101, "prod", 102),
		},
	}
}

func countTaskRuns(ctx context.Context, t *testing.T, s *store.Store, project string) int {
	t.Helper()
	runs, err := s.ListTaskRuns(ctx, &store.FindTaskRunMessage{Workspace: "default", ProjectID: project})
	require.NoError(t, err)
	return len(runs)
}

func TestMCPRunsTasksOnlyWithTheUsersConfirmation(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)

	_, err := service.BatchRunTasks(mcpRolloutSession(ctx), runBothTasks())
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "the refusal carries what the form shows")
	require.Equal(t, "Add a column", asked.Title)
	require.Equal(t, []string{"prod"}, asked.Environments)
	require.Equal(t, 2, asked.DatabaseCount)
	require.Equal(t, 1, asked.WithoutBackup, "users has prior backup off")
	require.False(t, asked.ApprovedByPerson)
	require.False(t, asked.ApprovalRequired)
	require.Zero(t, countTaskRuns(ctx, t, s, "project-a"))
}

// confirmedRollout is a session whose user confirmed asked for procedure.
func confirmedRollout(ctx context.Context, procedure string, asked *auth.MCPRollout) context.Context {
	return auth.WithMCPConfirmedDecision(mcpRolloutSession(ctx), auth.MCPConfirmedDecision{
		Procedure: procedure,
		Resource:  "projects/project-a/plans/101",
		Digest:    asked.Digest,
	})
}

func TestMCPRunsTheConfirmedTasksAlone(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)
	ask := func(request *v1pb.BatchRunTasksRequest) *auth.MCPRollout {
		_, err := service.BatchRunTasks(mcpRolloutSession(ctx), request)
		asked := auth.MCPRolloutToConfirm(err)
		require.NotNil(t, asked, "%v", err)
		return asked
	}
	asked := ask(runBothTasks())
	confirmed := confirmedRollout(ctx, v1connect.RolloutServiceBatchRunTasksProcedure, asked)

	noBackup := runBothTasks()
	noBackup.SkipPriorBackup = true
	require.Equal(t, 2, ask(noBackup).WithoutBackup)
	_, err := service.BatchRunTasks(confirmed, noBackup)
	require.ErrorContains(t, err, "changed after the user was asked")
	_, err = service.BatchRunTasks(confirmedRollout(ctx, v1connect.RolloutServiceCreateRolloutProcedure, asked), runBothTasks())
	require.NotNil(t, auth.MCPRolloutToConfirm(err), "a confirmation of another procedure is none")

	_, err = s.GetDB().ExecContext(ctx, `UPDATE task SET payload = '{}' WHERE project = 'project-a' AND id = 101`)
	require.NoError(t, err)
	_, err = service.BatchRunTasks(confirmed, runBothTasks())
	require.ErrorContains(t, err, "changed after the user was asked")
	require.Zero(t, countTaskRuns(ctx, t, s, "project-a"))

	_, err = service.BatchRunTasks(confirmedRollout(ctx, v1connect.RolloutServiceBatchRunTasksProcedure, ask(runBothTasks())), runBothTasks())
	require.NoError(t, err)
	require.Equal(t, 2, countTaskRuns(ctx, t, s, "project-a"))
	require.Zero(t, countTaskRuns(ctx, t, s, "project-b"))
}

func TestMCPAsksAgainAboutARunThatFailedAgain(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)
	exec := func(statement string) {
		_, err := s.GetDB().ExecContext(ctx, statement)
		require.NoError(t, err)
	}
	exec(`INSERT INTO task_run (id, project, task_id, attempt, status, updated_at) VALUES (201, 'project-a', 101, 0, 'FAILED', '2026-01-01T00:00:00Z')`)
	_, err := service.BatchRunTasks(mcpRolloutSession(ctx), runBothTasks())
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "%v", err)

	exec(`INSERT INTO task_run (id, project, task_id, attempt, status, updated_at) VALUES (202, 'project-a', 101, 1, 'FAILED', '2026-01-02T00:00:00Z')`)
	_, err = service.BatchRunTasks(confirmedRollout(ctx, v1connect.RolloutServiceBatchRunTasksProcedure, asked), runBothTasks())
	require.ErrorContains(t, err, "changed after the user was asked")
	require.Equal(t, 2, countTaskRuns(ctx, t, s, "project-a"))
}

func TestMCPRolloutConfirmationNamesTheScheduledTime(t *testing.T) {
	t.Parallel()
	ctx, service, _ := newRolloutConfirmationFixture(t)
	at := time.Date(2099, 12, 24, 10, 30, 0, 0, time.UTC)
	later := runBothTasks()
	later.RunTime = timestamppb.New(at)
	_, err := service.BatchRunTasks(mcpRolloutSession(ctx), later)
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "%v", err)
	require.NotNil(t, asked.RunTime)
	require.True(t, at.Equal(*asked.RunTime))
}

func TestMCPRolloutConfirmationSaysWhetherAPersonApproved(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)
	ask := func() *auth.MCPRollout {
		_, err := service.BatchRunTasks(mcpRolloutSession(ctx), runBothTasks())
		asked := auth.MCPRolloutToConfirm(err)
		require.NotNil(t, asked, "%v", err)
		return asked
	}
	before := ask()
	require.True(t, before.NoIssue)

	_, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO issue (id, creator, project, plan_id, name, status, type, description, payload)
		VALUES (301, 'creator@example.com', 'project-a', 101, 'Add a column', 'OPEN', 'DATABASE_CHANGE', '',
			'{"approval": {"approvalFindingDone": true}}')`)
	require.NoError(t, err)
	noRule := ask()
	require.False(t, noRule.NoIssue)
	require.False(t, noRule.ApprovedByPerson, "an issue no rule matches was approved by nobody")
	_, err = service.BatchRunTasks(confirmedRollout(ctx, v1connect.RolloutServiceBatchRunTasksProcedure, before), runBothTasks())
	require.ErrorContains(t, err, "changed after the user was asked")

	_, err = s.GetDB().ExecContext(ctx, `UPDATE issue SET payload =
		'{"approval": {"approvalFindingDone": true, "approvalTemplate": {"flow": {"roles": ["roles/projectOwner"]}}, "approvers": [{"status": "APPROVED", "principal": "users/dba@example.com"}]}}'
		WHERE project = 'project-a' AND id = 301`)
	require.NoError(t, err)
	require.True(t, ask().ApprovedByPerson)
}

func TestRunningTasksInTheConsoleNeedsNoConfirmation(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)
	_, err := service.BatchRunTasks(ctx, runBothTasks())
	require.NoError(t, err)
	require.Equal(t, 2, countTaskRuns(ctx, t, s, "project-a"))
}

// newCreateRolloutFixture adds a plan with no tasks yet, 201, that changes
// orders with a sheet, and one that deploys a release, 202.
func newCreateRolloutFixture(t *testing.T) (context.Context, *RolloutService, *store.Store) {
	t.Helper()
	ctx, service, s := newRolloutConfirmationFixture(t)
	_, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO db (instance, name, project, environment) VALUES ('instance-a', 'orders', 'project-a', 'prod');
		INSERT INTO plan (id, creator, project, name, description, config) VALUES
			(201, 'creator@example.com', 'project-a', 'Sheet plan', '',
				'{"specs": [{"id": "spec-1", "changeDatabaseConfig": {"targets": ["instances/instance-a/databases/orders"], "sheetSha256": ""}}]}'),
			(202, 'creator@example.com', 'project-a', 'Release plan', '',
				'{"specs": [{"id": "spec-1", "changeDatabaseConfig": {"targets": ["instances/instance-a/databases/orders"], "release": "projects/project-a/releases/r1"}}]}');
	`)
	require.NoError(t, err)
	return ctx, service, s
}

func rollOutOnItsOwn(ctx context.Context, t *testing.T, s *store.Store, environment string) {
	t.Helper()
	payload, err := protojson.Marshal(&storepb.RolloutPolicy{Automatic: true})
	require.NoError(t, err)
	_, err = s.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace: "default", ResourceType: storepb.Policy_ENVIRONMENT, Resource: common.FormatEnvironment(environment),
		Type: storepb.Policy_ROLLOUT, Payload: string(payload), Enforce: true,
	})
	require.NoError(t, err)
}

func requireIssueApproval(ctx context.Context, t *testing.T, s *store.Store) {
	t.Helper()
	_, err := s.GetDB().ExecContext(ctx, `UPDATE project SET setting = '{"requireIssueApproval": true}' WHERE resource_id = 'project-a'`)
	require.NoError(t, err)
}

func createRollout(plan int64) *v1pb.CreateRolloutRequest {
	return &v1pb.CreateRolloutRequest{Parent: common.FormatPlan("project-a", plan)}
}

func TestMCPCreatesARolloutThatStartsNothing(t *testing.T) {
	t.Parallel()
	ctx, service, s := newCreateRolloutFixture(t)
	_, err := service.CreateRollout(mcpRolloutSession(ctx), createRollout(201))
	require.NoError(t, err)
	require.Zero(t, countTaskRuns(ctx, t, s, "project-a"))
}

func TestMCPStartsNothingItDidNotCheckWhenThePolicyChangesMeanwhile(t *testing.T) {
	t.Parallel()
	for _, session := range []bool{true, false} {
		ctx, service, s := newCreateRolloutFixture(t)
		// The policy turns on after the check, as the tasks are created.
		_, err := s.GetDB().ExecContext(ctx, `
			CREATE FUNCTION roll_out_on_its_own() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
				INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES ('default', 'ENVIRONMENT', 'environments/prod', 'ROLLOUT', '{"automatic": true}', true);
				RETURN NEW;
			END $$;
			CREATE TRIGGER roll_out_on_its_own AFTER INSERT ON task FOR EACH ROW EXECUTE FUNCTION roll_out_on_its_own();`)
		require.NoError(t, err)
		want := 1
		if session {
			ctx, want = mcpRolloutSession(ctx), 0
		}
		_, err = service.CreateRollout(ctx, createRollout(201))
		require.NoError(t, err)
		require.Equal(t, want, countTaskRuns(ctx, t, s, "project-a"), "MCP session: %v", session)
	}
}

func TestMCPAsksBeforeARolloutThatStartsAtOnce(t *testing.T) {
	t.Parallel()
	ctx, service, s := newCreateRolloutFixture(t)
	rollOutOnItsOwn(ctx, t, s, "prod")

	_, err := service.CreateRollout(mcpRolloutSession(ctx), createRollout(201))
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "%v", err)
	require.True(t, asked.StartsNow)
	require.Equal(t, []string{"prod"}, asked.Environments)
	require.Equal(t, 1, asked.DatabaseCount)
	require.Equal(t, 1, asked.WithoutBackup)

	confirmed := confirmedRollout(ctx, v1connect.RolloutServiceCreateRolloutProcedure, asked)
	_, err = service.CreateRollout(confirmed, createRollout(201))
	require.NoError(t, err)
	require.Equal(t, 1, countTaskRuns(ctx, t, s, "project-a"))

	_, err = service.CreateRollout(mcpRolloutSession(ctx), createRollout(201))
	require.NoError(t, err, "every task exists, so a second call starts none")
}

func TestMCPAsksBeforeAReleaseRolloutWithNoIssue(t *testing.T) {
	t.Parallel()
	ctx, service, s := newCreateRolloutFixture(t)
	requireIssueApproval(ctx, t, s)

	_, err := service.CreateRollout(mcpRolloutSession(ctx), createRollout(201))
	require.ErrorContains(t, err, "issue", "only a release deploys with no issue, for every caller")
	require.Nil(t, auth.MCPRolloutToConfirm(err))

	_, err = service.CreateRollout(mcpRolloutSession(ctx), createRollout(202))
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "%v", err)
	require.False(t, asked.StartsNow)
	require.True(t, asked.ApprovalRequired)
	require.False(t, asked.ApprovedByPerson)

	unasked := auth.WithMCPConfirmedDecision(mcpRolloutSession(ctx), auth.MCPConfirmedDecision{
		Procedure: v1connect.RolloutServiceCreateRolloutProcedure, Unasked: true,
	})
	_, err = service.CreateRollout(unasked, createRollout(202))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.ErrorContains(t, err, "plan with no issue")
	require.ErrorContains(t, err, "Create an issue for the plan and have it approved, or perform this action signed in to the Bytebase console instead")
	policy := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, nil, false)
	policy.Customized = &storepb.MCPSetting_Customized{AllowedRows: mcpRowsWithout(mcpRowPropose)}
	_, err = service.CreateRollout(withMCPSettings(unasked, policy), createRollout(202))
	require.ErrorContains(t, err, mcpConsoleWayOut)
	require.NotContains(t, err.Error(), "Create an issue")

	_, err = service.CreateRollout(confirmedRollout(ctx, v1connect.RolloutServiceCreateRolloutProcedure, asked), createRollout(202))
	require.NoError(t, err)

	_, err = service.CreateRollout(unasked, createRollout(202))
	require.NoError(t, err, "a rollout that already lists every task changes nothing")
}

// TestMCPRunsTasksWhereTheClientHasNoForm covers a client that cannot ask,
// whose agent asks in chat instead.
func TestMCPRunsTasksWhereTheClientHasNoForm(t *testing.T) {
	t.Parallel()
	ctx, service, s := newRolloutConfirmationFixture(t)
	unasked := auth.WithMCPConfirmedDecision(mcpRolloutSession(ctx), auth.MCPConfirmedDecision{
		Procedure: v1connect.RolloutServiceBatchRunTasksProcedure, Unasked: true,
	})
	_, err := service.BatchRunTasks(unasked, runBothTasks())
	require.NoError(t, err)
	require.Equal(t, 2, countTaskRuns(ctx, t, s, "project-a"))
}

// A rollout that starts nothing needs no row for reading plans, so an error worked
// out from the plan's contents leaves them out where they may not be read.
func TestMCPQuotesNothingOfAPlanItMayNotRead(t *testing.T) {
	t.Parallel()
	ctx, service, s := newCreateRolloutFixture(t)
	sheets, err := s.CreateSheets(ctx, "project-a", &store.SheetMessage{Statement: "-- gh-ost = {\"typo-flag\":\"payroll-secret\"}\nALTER TABLE t ADD COLUMN a int;"})
	require.NoError(t, err)
	_, err = s.GetDB().ExecContext(ctx, `
		UPDATE plan SET config = jsonb_set(config, '{specs,0,changeDatabaseConfig,sheetSha256}', to_jsonb($1::text)) WHERE project = 'project-a' AND id = 201`, sheets[0].Sha256)
	require.NoError(t, err)
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO plan (id, creator, project, name, description, config) VALUES
			(203, 'creator@example.com', 'project-a', 'Group plan', '',
				'{"specs": [{"id": "spec-1", "changeDatabaseConfig": {"targets": ["projects/project-a/databaseGroups/payroll-secret"]}}]}')`)
	require.NoError(t, err)
	issueUID := int64(303)
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO issue (id, creator, project, plan_id, name, status, type, description, payload)
		VALUES (303, 'admin@example.com', 'project-a', 203, 'Group change', 'OPEN', 'DATABASE_CHANGE', '', '{"approval": {"approvalFindingDone": false}}')`)
	require.NoError(t, err)
	plans := &PlanService{store: s, iamManager: service.iamManager}
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, true, "")
	require.NoError(t, err)
	_, err = s.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
		Source: storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, Condition: &expr.Expr{Expression: "true"}, Template: &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
	}}}})
	require.NoError(t, err)
	issues := &IssueService{store: s, iamManager: service.iamManager, licenseService: licenses, bus: service.bus}
	calls := map[string]func(ctx context.Context) error{
		"a rollout with a broken gh-ost setting": func(ctx context.Context) error {
			_, err := service.CreateRollout(ctx, createRollout(201))
			return err
		},
		"a rollout on a group that is gone": func(ctx context.Context) error {
			_, err := service.CreateRollout(ctx, createRollout(203))
			return err
		},
		"checks on a group that is gone": func(ctx context.Context) error {
			_, err := plans.RunPlanChecks(ctx, &v1pb.RunPlanChecksRequest{Name: common.FormatPlan("project-a", 203)})
			return err
		},
		"a review of a group that is gone": func(ctx context.Context) error {
			issue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "default", ProjectIDs: []string{"project-a"}, UID: &issueUID})
			require.NoError(t, err)
			return checkReviewable(ctx, s, issue)
		},
		"an approval retried on a group that is gone": func(ctx context.Context) error {
			_, err := issues.RetryIssueApproval(ctx, &v1pb.RetryIssueApprovalRequest{Name: common.FormatIssue("project-a", issueUID)})
			return err
		},
	}
	policy := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, nil, false)
	policy.Customized = &storepb.MCPSetting_Customized{AllowedRows: mcpRowsWithout(mcpRowReadChanges)}
	for name, call := range calls {
		require.ErrorContains(t, call(ctx), "payroll-secret", "%s, in the console", name)
		require.ErrorContains(t, call(mcpRolloutSession(ctx)), "payroll-secret", "%s, where plans may be read", name)
		err := call(withMCPSettings(mcpRolloutSession(ctx), policy))
		require.ErrorContains(t, err, auth.MCPRowLabel(mcpRowReadChanges), name)
		require.NotContains(t, err.Error(), "payroll-secret", name)
	}
}

// A rollout's question shows the plan and its state, so it needs the row that
// reads them, whether the client has a form or not.
func TestMCPRollsNothingOutWhereThePlanMayNotBeRead(t *testing.T) {
	t.Parallel()
	policy := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, nil, false)
	policy.Customized = &storepb.MCPSetting_Customized{AllowedRows: mcpRowsWithout(mcpRowReadChanges)}

	ctx, service, s := newRolloutConfirmationFixture(t)
	_, err := service.BatchRunTasks(mcpRolloutSession(ctx), runBothTasks())
	asked := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, asked, "%v", err)
	run := func(ctx context.Context) error {
		_, err := service.BatchRunTasks(ctx, runBothTasks())
		return err
	}

	createCtx, creating, created := newCreateRolloutFixture(t)
	rollOutOnItsOwn(createCtx, t, created, "prod")
	_, err = creating.CreateRollout(mcpRolloutSession(createCtx), createRollout(201))
	askedToCreate := auth.MCPRolloutToConfirm(err)
	require.NotNil(t, askedToCreate, "%v", err)
	create := func(ctx context.Context) error {
		_, err := creating.CreateRollout(ctx, createRollout(201))
		return err
	}

	withoutForm := func(ctx context.Context, procedure string) context.Context {
		return auth.WithMCPConfirmedDecision(mcpRolloutSession(ctx), auth.MCPConfirmedDecision{Procedure: procedure, Unasked: true})
	}
	for name, call := range map[string]struct {
		send func(context.Context) error
		ctx  context.Context
	}{
		"run tasks":                      {run, mcpRolloutSession(ctx)},
		"run tasks, confirmed":           {run, confirmedRollout(ctx, v1connect.RolloutServiceBatchRunTasksProcedure, asked)},
		"run tasks, with no form":        {run, withoutForm(ctx, v1connect.RolloutServiceBatchRunTasksProcedure)},
		"create a rollout":               {create, mcpRolloutSession(createCtx)},
		"create a rollout, confirmed":    {create, confirmedRollout(createCtx, v1connect.RolloutServiceCreateRolloutProcedure, askedToCreate)},
		"create a rollout, with no form": {create, withoutForm(createCtx, v1connect.RolloutServiceCreateRolloutProcedure)},
	} {
		err := call.send(withMCPSettings(call.ctx, policy))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), name)
		require.ErrorContains(t, err, auth.MCPRowLabel(mcpRowReadChanges), name)
		require.Nil(t, auth.MCPRolloutToConfirm(err), name)
	}
	require.Zero(t, countTaskRuns(ctx, t, s, "project-a"))
	require.Zero(t, countTaskRuns(createCtx, t, created, "project-a"))
}

func TestGetTaskRunSessionRefusesARunOfAnotherTask(t *testing.T) {
	t.Parallel()
	metadata, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	_, err := metadata.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A'), ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			SELECT 101, 'creator@example.com', project, 'Plan', '' FROM unnest(ARRAY['project-a', 'project-b']) AS project;
		INSERT INTO task (id, project, plan_id, instance, environment, type) VALUES
			(101, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_MIGRATE'), (102, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_MIGRATE'),
			(101, 'project-b', 101, 'instance-a', 'prod', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status) VALUES
			(201, 'project-a', 101, 0, 'RUNNING'), (202, 'project-a', 102, 0, 'RUNNING'), (203, 'project-b', 101, 0, 'RUNNING');`)
	require.NoError(t, err)
	service := NewRolloutService(stores, dbfactory.New(stores, nil), nil, nil, nil)

	session := func(taskRun string) error {
		_, err := service.GetTaskRunSession(ctx, &v1pb.GetTaskRunSessionRequest{
			Parent: "projects/project-a/plans/101/rollout/stages/prod/tasks/101/taskRuns/" + taskRun,
		})
		return err
	}
	for name, taskRun := range map[string]string{"another task's": "202", "another project's": "203", "no such run": "999"} {
		err := session(taskRun)
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), name)
		require.ErrorContains(t, err, "task run "+taskRun+" not found in task 101", name)
	}
	require.ErrorContains(t, session("201"), "failed to get driver", "its own run goes on to the instance")
}

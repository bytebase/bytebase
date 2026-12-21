package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

func TestClaimAvailableTaskRunsSkipsDeletedProjects(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO task (id, project, plan_id, instance, type)
			VALUES (101, 'project-a', 101, 'instance-a', 'DATABASE_SCHEMA_UPDATE');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			VALUES (101, 'project-a', 101, 0, 'AVAILABLE');
	`)

	claimed, err := fixture.store.ClaimAvailableTaskRuns(fixture.ctx, "replica-a", 100)
	require.Empty(t, claimed)
	require.NoError(t, err)

	var status string
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
		"SELECT status FROM task_run WHERE project = 'project-a' AND id = 101",
	).Scan(&status))
	require.Equal(t, "AVAILABLE", status)

	var replicaID sql.NullString
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
		"SELECT replica_id FROM task_run WHERE project = 'project-a' AND id = 101",
	).Scan(&replicaID))
	require.False(t, replicaID.Valid)
}

func TestClaimAvailableTaskRunsSkipsArchivedInstances(t *testing.T) {
	t.Parallel()
	fixture := newTaskRunClaimFixture(t, `
		INSERT INTO instance (resource_id, workspace, deleted) VALUES ('instance-a', 'default', TRUE);
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO task (id, project, plan_id, instance, type)
			VALUES (101, 'project-a', 101, 'instance-a', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			VALUES (101, 'project-a', 101, 0, 'AVAILABLE');
	`)

	claimed, err := fixture.store.ClaimAvailableTaskRuns(fixture.ctx, "replica-a", 100)
	require.Empty(t, claimed)
	require.NoError(t, err)

	var status string
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
		"SELECT status FROM task_run WHERE project = 'project-a' AND id = 101",
	).Scan(&status))
	require.Equal(t, "AVAILABLE", status)

	var replicaID sql.NullString
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
		"SELECT replica_id FROM task_run WHERE project = 'project-a' AND id = 101",
	).Scan(&replicaID))
	require.False(t, replicaID.Valid)
}

func TestClaimAvailableTaskRunsClaimsLiveInstanceSpecialTaskTypes(t *testing.T) {
	t.Parallel()
	fixture := newTaskRunClaimFixture(t, `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO task (id, project, plan_id, instance, type)
			VALUES (101, 'project-a', 101, 'instance-a', 'DATABASE_MIGRATE');
		INSERT INTO task (id, project, plan_id, instance, type)
			VALUES (102, 'project-a', 101, 'instance-a', 'DATABASE_CREATE');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			VALUES (101, 'project-a', 101, 0, 'AVAILABLE');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			VALUES (102, 'project-a', 102, 0, 'AVAILABLE');
	`)

	claimed, err := fixture.store.ClaimAvailableTaskRuns(fixture.ctx, "replica-a", 100)
	require.NoError(t, err)
	require.Len(t, claimed, 2, "live-instance task runs of any task type should be claimable")

	var status string
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx,
		"SELECT status FROM task_run WHERE project = 'project-a' AND id = 101",
	).Scan(&status))
	require.Equal(t, "RUNNING", status)
}

func TestClaimAvailableTaskRunsSplitsBetweenReplicas(t *testing.T) {
	t.Parallel()
	// The projects share task run IDs. The newest task run is project-a's 101.
	fixture := newTaskRunClaimFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			SELECT 101, 'creator@example.com', project, 'Plan', '' FROM unnest(ARRAY['project-a', 'project-b']) project;
		INSERT INTO task (id, project, plan_id, instance, type)
			SELECT id, project, 101, 'instance-a', 'DATABASE_MIGRATE'
			FROM unnest(ARRAY['project-a', 'project-b']) project, generate_series(101, 104) id;
		INSERT INTO task_run (id, project, task_id, attempt, status, created_at)
			SELECT id, project, id, 0, 'AVAILABLE', now() - INTERVAL '1 hour' FROM task;
		UPDATE task_run SET created_at = now() WHERE project = 'project-a' AND id = 101;
		DELETE FROM task_run WHERE project = 'project-b' AND id = 104;
		INSERT INTO replica_heartbeat (replica_id, last_heartbeat) VALUES ('replica-b', now());
	`)

	replicas := []string{"replica-a", "replica-b"}
	claims := make([][]*store.ClaimedTaskRun, len(replicas))
	var g errgroup.Group
	for i, replica := range replicas {
		g.Go(func() (err error) {
			claims[i], err = fixture.store.ClaimAvailableTaskRuns(fixture.ctx, replica, 3)
			return err
		})
	}
	require.NoError(t, g.Wait())

	countByState := func() map[string]int {
		rows, err := fixture.db.QueryContext(fixture.ctx,
			"SELECT status || ' ' || COALESCE(replica_id, 'unclaimed'), count(*) FROM task_run GROUP BY 1")
		require.NoError(t, err)
		defer rows.Close()
		counts := map[string]int{}
		for rows.Next() {
			var state string
			var count int
			require.NoError(t, rows.Scan(&state, &count))
			counts[state] = count
		}
		require.NoError(t, rows.Err())
		return counts
	}
	require.Len(t, claims[0], 3)
	require.Len(t, claims[1], 3)
	require.Equal(t, map[string]int{"RUNNING replica-a": 3, "RUNNING replica-b": 3, "AVAILABLE unclaimed": 1}, countByState())

	// replica-a has no heartbeat, so its claims fail even though none started.
	failed, err := fixture.store.FailStaleTaskRuns(fixture.ctx, time.Minute)
	require.NoError(t, err)
	require.Equal(t, int64(3), failed)
	require.Equal(t, map[string]int{"FAILED replica-a": 3, "RUNNING replica-b": 3, "AVAILABLE unclaimed": 1}, countByState())

	rest, err := fixture.store.ClaimAvailableTaskRuns(fixture.ctx, "replica-b", 3)
	require.NoError(t, err)
	require.Equal(t, []*store.ClaimedTaskRun{{ProjectID: "project-a", TaskRunUID: 101, TaskUID: 101}}, rest)
}

func newTaskRunClaimFixture(t *testing.T, seedSQL string) *storePostgresFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	db, s, _ := testcontainer.NewMetadataDB(t)

	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('default', 'default', 'Default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	`+seedSQL)
	require.NoError(t, err)

	return &storePostgresFixture{ctx: ctx, db: db, store: s}
}

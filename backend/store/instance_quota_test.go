package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/store"
)

func TestInstanceQuotaConcurrentWrites(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"create", "activate", "restore"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			ctx, db, s, dsn := newInstanceProjectFixtureWithDSN(t)
			other, err := store.New(ctx, dsn)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, other.Close()) })
			const workers = 4
			one := 1
			resource := store.CapacityInstances
			limits := store.InstanceLimits{Count: &one}
			if operation == "activate" {
				resource = store.CapacityActivatedInstances
				limits = store.InstanceLimits{Activated: &one}
			}
			instance := func(i int) *store.InstanceMessage {
				msg := &store.InstanceMessage{ResourceID: fmt.Sprintf("instance-%d", i), Workspace: "default", Metadata: testInstanceMetadata()}
				if i%2 == 0 {
					msg.ProjectID = new("project-a")
				}
				return msg
			}
			for i := range workers {
				if operation == "create" {
					break
				}
				created, err := s.CreateInstance(ctx, instance(i))
				require.NoError(t, err)
				if operation == "restore" {
					deleted := true
					_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{ResourceID: &created.ResourceID, Workspace: "default", Deleted: &deleted})
					require.NoError(t, err)
				}
			}
			var resolutions atomic.Int32
			resolve := func(_ context.Context, _ *sql.Tx, workspace string, requested store.CapacityResource) (store.CapacityLimits, error) {
				if workspace != "default" || requested != store.CapacityInstances {
					return store.CapacityLimits{}, errors.New("incorrect instance policy scope")
				}
				resolutions.Add(1)
				return store.CapacityLimits{Instances: limits}, nil
			}
			s.SetCapacityResolver(true, resolve)
			other.SetCapacityResolver(true, resolve)
			blocker, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer blocker.Rollback()
			require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeyInstanceQuota, "default"))
			outcomes := make(chan error, workers)
			for i := range workers {
				writer := s
				if i >= workers/2 {
					writer = other
				}
				go func() {
					msg := instance(i)
					var err error
					switch operation {
					case "create":
						_, err = writer.CreateInstance(ctx, msg)
					case "activate":
						msg.Metadata.Activation = true
						_, err = writer.UpdateInstance(ctx, &store.UpdateInstanceMessage{ResourceID: &msg.ResourceID, Workspace: "default", Metadata: msg.Metadata})
					case "restore":
						deleted := false
						_, err = writer.UpdateInstance(ctx, &store.UpdateInstanceMessage{ResourceID: &msg.ResourceID, Workspace: "default", Deleted: &deleted})
					default:
						err = errors.Errorf("unsupported operation %q", operation)
					}
					outcomes <- err
				}()
			}
			waitForInstanceQuotaLock(ctx, t, db, workers)
			require.Zero(t, resolutions.Load())
			require.NoError(t, blocker.Commit())
			successes := 0
			for range workers {
				err := <-outcomes
				if err == nil {
					successes++
					continue
				}
				var quota *store.CapacityError
				require.ErrorAs(t, err, &quota)
				require.Equal(t, resource, quota.Resource)
				require.Equal(t, 1, quota.Count)
				require.Equal(t, 1, quota.Limit)
				require.Equal(t, 1, quota.Increase)
			}
			require.Equal(t, 1, successes)
			if operation == "activate" {
				count, err := s.GetActivatedInstanceCount(ctx, "default")
				require.NoError(t, err)
				require.Equal(t, 1, count)
			} else {
				count, err := s.CountActiveInstances(ctx, "default")
				require.NoError(t, err)
				require.Equal(t, 1, count)
			}
		})
	}
}

func waitForInstanceQuotaLock(ctx context.Context, t *testing.T, db *sql.DB, workers int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks
			WHERE locktype = 'advisory' AND classid = $1 AND objid = hashtext('default')::oid
			AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
			int64(store.AdvisoryLockKeyInstanceQuota)).Scan(&waiting)
		return err == nil && waiting == workers
	}, 10*time.Second, 10*time.Millisecond)
}

func TestInstanceQuotaBatchExcludesUnlockedWorkspace(t *testing.T) {
	t.Parallel()
	ctx, db, s := newInstanceProjectFixture(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('other')`)
	require.NoError(t, err)
	create := func(workspace string) {
		t.Helper()
		_, err := s.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: workspace + "-instance", Workspace: workspace, EnvironmentID: new("prod"), Metadata: testInstanceMetadata(),
		})
		require.NoError(t, err)
	}
	create("default")
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Instances: store.InstanceLimits{Activated: new(1)}}, nil
	})
	blocker, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer blocker.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeyInstanceQuota, "default"))
	result := make(chan error, 1)
	go func() {
		metadata := testInstanceMetadata()
		metadata.Activation = true
		_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
			FindByEnvironmentID: new("prod"), Metadata: metadata,
		})
		result <- err
	}()
	waitForInstanceQuotaLock(ctx, t, db, 1)
	create("other")
	require.NoError(t, blocker.Commit())
	require.NoError(t, <-result)
	for workspace, want := range map[string]int{"default": 1, "other": 0} {
		count, err := s.GetActivatedInstanceCount(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, want, count, workspace)
	}
}

func TestInstanceQuotaWorkspaceIsolation(t *testing.T) {
	t.Parallel()
	ctx, db, s := newInstanceProjectFixture(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('other')`)
	require.NoError(t, err)
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Instances: store.InstanceLimits{Count: new(1), Activated: new(1)}}, nil
	})
	for _, workspace := range []string{"default", "other"} {
		metadata := testInstanceMetadata()
		metadata.Activation = true
		_, err := s.CreateInstance(ctx, &store.InstanceMessage{ResourceID: workspace + "-instance", Workspace: workspace, Metadata: metadata})
		require.NoError(t, err)
	}
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{ResourceID: "excess", Workspace: "default", Metadata: testInstanceMetadata()})
	var quota *store.CapacityError
	require.ErrorAs(t, err, &quota)
	require.Equal(t, store.CapacityInstances, quota.Resource)
	for _, workspace := range []string{"default", "other"} {
		count, err := s.CountActiveInstances(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	}
}

func TestInstanceQuotaUnavailable(t *testing.T) {
	t.Parallel()
	ctx, _, s := newInstanceProjectFixture(t)
	unavailable := errors.New("missing quota")
	instance := &store.InstanceMessage{ResourceID: "test", Workspace: "default", Metadata: testInstanceMetadata()}
	instance.Metadata.Activation = true
	_, err := s.CreateInstance(ctx, instance)
	require.NoError(t, err)
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{}, unavailable
	})
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{ResourceID: "another", Workspace: instance.Workspace, Metadata: testInstanceMetadata()})
	require.ErrorIs(t, err, unavailable)
	patch := &store.UpdateInstanceMessage{ResourceID: &instance.ResourceID, Workspace: instance.Workspace, Metadata: instance.Metadata}
	patch.Metadata.Title = "Renamed"
	_, err = s.UpdateInstance(ctx, patch)
	require.NoError(t, err)
	patch.Metadata.Activation = false
	_, err = s.UpdateInstance(ctx, patch)
	require.NoError(t, err)
	patch.Metadata.Activation = true
	_, err = s.UpdateInstance(ctx, patch)
	require.ErrorIs(t, err, unavailable)
	count, err := s.GetActivatedInstanceCount(ctx, instance.Workspace)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestCheckInstanceGrowthFollowsTheWritesInOrder(t *testing.T) {
	t.Parallel()
	ctx, _, s := newInstanceProjectFixture(t)
	for i := range 3 {
		metadata := testInstanceMetadata()
		metadata.Activation = true
		_, err := s.CreateInstance(ctx, &store.InstanceMessage{ResourceID: fmt.Sprintf("active-%d", i), Workspace: "default", Metadata: metadata})
		require.NoError(t, err)
	}
	add, activate, free := store.InstanceGrowth{Count: 1}, store.InstanceGrowth{Activated: 1}, store.InstanceGrowth{Activated: -1}
	for name, tc := range map[string]struct {
		count, activated int
		writes           []store.InstanceGrowth
		refused          store.CapacityResource
		resolved         int
	}{
		"one is freed before it is used": {9, 3, []store.InstanceGrowth{free, activate}, "", 1},
		"one is used before it is freed": {9, 3, []store.InstanceGrowth{activate, free}, store.CapacityActivatedInstances, 1},
		"over the limit, one freed":      {9, 2, []store.InstanceGrowth{free, activate}, store.CapacityActivatedInstances, 1},
		"over the limit, two freed":      {9, 2, []store.InstanceGrowth{free, free, activate}, "", 1},
		"only freed":                     {1, 1, []store.InstanceGrowth{free, free}, "", 0},
		"several within the limits":      {5, 9, []store.InstanceGrowth{add, activate, add}, "", 1},
		"the last one is over the count": {5, 9, []store.InstanceGrowth{add, add, add}, store.CapacityInstances, 1},
	} {
		resolved := 0
		s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
			resolved++
			return store.CapacityLimits{Instances: store.InstanceLimits{Count: &tc.count, Activated: &tc.activated}}, nil
		})
		err := s.CheckInstanceGrowth(ctx, "default", tc.writes...)
		var limit *store.CapacityError
		if tc.refused == "" {
			require.NoError(t, err, name)
		} else {
			require.ErrorAs(t, err, &limit, name)
			require.Equal(t, tc.refused, limit.Resource, name)
		}
		require.Equal(t, tc.resolved, resolved, "%s: the limits are read once", name)
	}
}

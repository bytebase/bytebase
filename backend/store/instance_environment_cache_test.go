package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// seedEnvironmentCacheFixture creates two instances in environment test, each
// with a database that uses the instance's environment; env-instance also has
// one with its own. It caches every database under each key a read can use.
func seedEnvironmentCacheFixture(ctx context.Context, t *testing.T, db *sql.DB, s *store.Store) {
	t.Helper()
	_, err := db.ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace, project, environment) VALUES
			('env-instance', 'default', 'project-b', 'test'),
			('env-instance-2', 'default', 'project-b', 'test');
		INSERT INTO db (instance, name, project) VALUES
			('env-instance', 'inherits', 'project-b'),
			('env-instance-2', 'inherits', 'project-b');
		INSERT INTO db (instance, name, project, environment)
			VALUES ('env-instance', 'own', 'project-b', 'test');
	`)
	require.NoError(t, err)
	for _, database := range [][2]string{{"env-instance", "inherits"}, {"env-instance", "own"}, {"env-instance-2", "inherits"}} {
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, "default", database[0], database[1]))
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, "", database[0], database[1]))
	}
}

func effectiveEnvironment(ctx context.Context, t *testing.T, s *store.Store, workspace, instanceID, name string) string {
	t.Helper()
	database, err := s.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &instanceID, DatabaseName: &name})
	require.NoError(t, err)
	require.NotNil(t, database)
	if database.EffectiveEnvironmentID == nil {
		return ""
	}
	return *database.EffectiveEnvironmentID
}

func TestUpdateInstanceEnvironmentInvalidatesCachedDatabases(t *testing.T) {
	t.Parallel()
	ctx, db, s := newProjectPurgeCacheFixture(t)
	seedEnvironmentCacheFixture(ctx, t, db, s)

	instanceID, prod := "env-instance", "prod"
	_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "default", ResourceID: &instanceID, EnvironmentID: &prod})
	require.NoError(t, err)

	for _, workspace := range []string{"default", ""} {
		require.Equal(t, "prod", effectiveEnvironment(ctx, t, s, workspace, "env-instance", "inherits"), "a database with no environment of its own uses the instance's")
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, workspace, "env-instance", "own"))
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, workspace, "env-instance-2", "inherits"), "another instance keeps its environment")
	}
}

func TestUpdateInstanceThatFailsToCommitKeepsCachedDatabases(t *testing.T) {
	t.Parallel()
	instanceID, prod, none, test := "env-instance", "prod", "", "test"
	activated := &storepb.Instance{Activation: true}
	for name, patch := range map[string]*store.UpdateInstanceMessage{
		"one instance":           {Workspace: "default", ResourceID: &instanceID, EnvironmentID: &prod, Metadata: activated},
		"an environment removed": {Workspace: "default", FindByEnvironmentID: &test, EnvironmentID: &none, Metadata: activated},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, db, s := newProjectPurgeCacheFixture(t)
			seedEnvironmentCacheFixture(ctx, t, db, s)
			// Activating an instance past a limit of zero fails the update at commit.
			s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
				return store.CapacityLimits{Instances: store.InstanceLimits{Activated: new(0)}}, nil
			})
			find := &store.FindInstanceMessage{Workspace: "default", ResourceID: &instanceID}
			_, err := s.GetInstance(ctx, find)
			require.NoError(t, err)
			_, err = s.UpdateInstance(ctx, patch)
			var capacity *store.CapacityError
			require.ErrorAs(t, err, &capacity)

			// A cache dropped before the failed commit would now read this row.
			_, err = db.ExecContext(ctx, `UPDATE instance SET environment = 'staging' WHERE resource_id = 'env-instance'`)
			require.NoError(t, err)
			instance, err := s.GetInstance(ctx, find)
			require.NoError(t, err)
			require.Equal(t, "test", *instance.EnvironmentID)
			for _, workspace := range []string{"default", ""} {
				require.Equal(t, "test", effectiveEnvironment(ctx, t, s, workspace, "env-instance", "inherits"))
			}
		})
	}
}

func TestRemovingAnEnvironmentInvalidatesCachedInstancesAndDatabases(t *testing.T) {
	t.Parallel()
	ctx, db, s := newProjectPurgeCacheFixture(t)
	seedEnvironmentCacheFixture(ctx, t, db, s)
	for _, id := range []string{"env-instance", "env-instance-2"} {
		instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: "default", ResourceID: &id})
		require.NoError(t, err)
		require.Equal(t, "test", *instance.EnvironmentID)
	}

	// What SettingService does to the instances in an environment it removes.
	none, test := "", "test"
	_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "default", FindByEnvironmentID: &test, EnvironmentID: &none})
	require.NoError(t, err)

	for _, id := range []string{"env-instance", "env-instance-2"} {
		instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: "default", ResourceID: &id})
		require.NoError(t, err)
		require.Nil(t, instance.EnvironmentID, id)
		for _, workspace := range []string{"default", ""} {
			require.Empty(t, effectiveEnvironment(ctx, t, s, workspace, id, "inherits"), id)
		}
	}
}

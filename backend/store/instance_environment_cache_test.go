package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/store"
)

// seedEnvironmentCacheFixture creates an instance in environment test with one
// database that uses the instance's environment and one with its own, and
// caches both databases under each key a read can use.
func seedEnvironmentCacheFixture(ctx context.Context, t *testing.T, db *sql.DB, s *store.Store) {
	t.Helper()
	_, err := db.ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace, project, environment)
			VALUES ('env-instance', 'default', 'project-b', 'test');
		INSERT INTO db (instance, name, project)
			VALUES ('env-instance', 'inherits', 'project-b');
		INSERT INTO db (instance, name, project, environment)
			VALUES ('env-instance', 'own', 'project-b', 'test');
	`)
	require.NoError(t, err)
	for _, name := range []string{"inherits", "own"} {
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, "default", name))
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, "", name))
	}
}

func effectiveEnvironment(ctx context.Context, t *testing.T, s *store.Store, workspace, name string) string {
	t.Helper()
	instanceID := "env-instance"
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
		require.Equal(t, "prod", effectiveEnvironment(ctx, t, s, workspace, "inherits"), "a database with no environment of its own uses the instance's")
		require.Equal(t, "test", effectiveEnvironment(ctx, t, s, workspace, "own"))
	}
}

func TestRemovingAnEnvironmentInvalidatesCachedInstancesAndDatabases(t *testing.T) {
	t.Parallel()
	ctx, db, s := newProjectPurgeCacheFixture(t)
	seedEnvironmentCacheFixture(ctx, t, db, s)
	instanceID := "env-instance"
	instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: "default", ResourceID: &instanceID})
	require.NoError(t, err)
	require.Equal(t, "test", *instance.EnvironmentID)

	// What SettingService does to the instances in an environment it removes.
	none, test := "", "test"
	_, err = s.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "default", FindByEnvironmentID: &test, EnvironmentID: &none})
	require.NoError(t, err)

	instance, err = s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: "default", ResourceID: &instanceID})
	require.NoError(t, err)
	require.Nil(t, instance.EnvironmentID)
	for _, workspace := range []string{"default", ""} {
		require.Empty(t, effectiveEnvironment(ctx, t, s, workspace, "inherits"))
	}
}

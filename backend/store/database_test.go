package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

const inheritedEnvironmentSeed = `
	INSERT INTO workspace (resource_id) VALUES ('default');
	INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	INSERT INTO instance (resource_id, workspace, environment) VALUES ('instance-a', 'default', 'prod');
	INSERT INTO db (instance, name, project) VALUES ('instance-a', 'db', 'project-a');
`

func TestGetDatabaseInheritsInstanceEnvironment(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, inheritedEnvironmentSeed)
	require.NoError(t, err)
	requireEnvironment := func(environment string) {
		t.Helper()
		for _, workspace := range []string{"default", ""} {
			database, err := s.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: new("instance-a"), DatabaseName: new("db")})
			require.NoError(t, err)
			require.NotNil(t, database, "workspace %q", workspace)
			require.Nil(t, database.EnvironmentID, "workspace %q", workspace)
			require.Equal(t, environment, *database.EffectiveEnvironmentID, "workspace %q", workspace)
		}
	}

	requireEnvironment("prod")
	_, err = s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		Workspace:     "default",
		ResourceID:    new("instance-a"),
		EnvironmentID: new("test"),
	})
	require.NoError(t, err)
	requireEnvironment("test")
}

func TestGetDatabaseOfArchivedInstance(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, inheritedEnvironmentSeed)
	require.NoError(t, err)
	requireFound := func(found, showDeleted bool) {
		t.Helper()
		for _, workspace := range []string{"default", ""} {
			database, err := s.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: new("instance-a"), DatabaseName: new("db"), ShowDeleted: showDeleted})
			require.NoError(t, err)
			require.Equal(t, found, database != nil, "workspace %q", workspace)
		}
	}

	requireFound(true, false)
	_, err = s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		Workspace:  "default",
		ResourceID: new("instance-a"),
		Deleted:    new(true),
	})
	require.NoError(t, err)
	requireFound(false, false)
	requireFound(true, true)
	// The lookup that shows deleted rows must not affect one that hides them.
	requireFound(false, false)
}

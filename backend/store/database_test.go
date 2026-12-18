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

func TestListDatabasesByKeys(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO workspace (resource_id) VALUES ('other');
		INSERT INTO instance (resource_id, workspace, deleted) VALUES
			('instance-a', 'default', FALSE),
			('instance-b', 'default', FALSE),
			('instance-archived', 'default', TRUE),
			('instance-other', 'other', FALSE);
		INSERT INTO db (instance, name, project, deleted) VALUES
			('instance-a', 'app', 'default', FALSE),
			('instance-a', 'orders', 'default', FALSE),
			('instance-a', 'dropped', 'default', TRUE),
			('instance-b', 'app', 'default', FALSE),
			('instance-b', 'orders', 'default', FALSE),
			('instance-archived', 'app', 'default', FALSE),
			('instance-other', 'app', 'default', FALSE);
	`)
	key := func(instanceID, databaseName string) store.DatabaseKey {
		return store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName}
	}
	everyKey := []store.DatabaseKey{
		key("instance-a", "app"), key("instance-a", "dropped"), key("instance-archived", "app"), key("instance-other", "app"),
	}

	for _, tc := range []struct {
		name string
		find *store.FindDatabaseMessage
		want []store.DatabaseKey
	}{
		{
			name: "pairs do not cross: a/orders and b/app share an instance or a name with a requested pair",
			find: &store.FindDatabaseMessage{Workspace: "default", Keys: &[]store.DatabaseKey{key("instance-b", "orders"), key("instance-a", "app")}},
			want: []store.DatabaseKey{key("instance-a", "app"), key("instance-b", "orders")},
		},
		{
			name: "same name on two instances, with a repeated and a missing key",
			find: &store.FindDatabaseMessage{Workspace: "default", Keys: &[]store.DatabaseKey{
				key("instance-a", "app"), key("instance-b", "app"), key("instance-a", "app"), key("instance-a", "missing"),
			}},
			want: []store.DatabaseKey{key("instance-a", "app"), key("instance-b", "app")},
		},
		{
			name: "deleted databases, archived instances and other workspaces are left out",
			find: &store.FindDatabaseMessage{Workspace: "default", Keys: &everyKey},
			want: []store.DatabaseKey{key("instance-a", "app")},
		},
		{
			name: "show deleted stays in the workspace",
			find: &store.FindDatabaseMessage{Workspace: "default", Keys: &everyKey, ShowDeleted: true},
			want: []store.DatabaseKey{key("instance-a", "app"), key("instance-a", "dropped"), key("instance-archived", "app")},
		},
		{
			name: "the other workspace finds its own database",
			find: &store.FindDatabaseMessage{Workspace: "other", Keys: &everyKey},
			want: []store.DatabaseKey{key("instance-other", "app")},
		},
		{
			name: "an empty set matches no database",
			find: &store.FindDatabaseMessage{Workspace: "default", Keys: &[]store.DatabaseKey{}},
		},
	} {
		databases, err := fixture.store.ListDatabases(fixture.ctx, tc.find)
		require.NoError(t, err, tc.name)
		var got []store.DatabaseKey
		for _, database := range databases {
			got = append(got, key(database.InstanceID, database.DatabaseName))
		}
		require.Equal(t, tc.want, got, tc.name)
	}
}

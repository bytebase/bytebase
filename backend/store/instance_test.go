package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestIsDatabaseNameCaseSensitive(t *testing.T) {
	for _, c := range []struct {
		metadata *storepb.Instance
		want     bool
	}{
		{&storepb.Instance{Engine: storepb.Engine_MSSQL}, false},
		{&storepb.Instance{Engine: storepb.Engine_MSSQL, CaseSensitiveDatabaseNames: true}, true},
		{&storepb.Instance{Engine: storepb.Engine_MYSQL}, true},
		{&storepb.Instance{Engine: storepb.Engine_MYSQL, MysqlLowerCaseTableNames: 1}, false},
		{&storepb.Instance{Engine: storepb.Engine_POSTGRES}, true},
	} {
		require.Equal(t, c.want, store.IsDatabaseNameCaseSensitive(&store.InstanceMessage{Metadata: c.metadata}), "%v", c.metadata)
	}
}

func TestUpdateInstanceClearsEnvironmentInBulk(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO instance (resource_id, workspace, environment) VALUES ('instance-a', 'default', 'prod');
	`)
	require.NoError(t, err)

	find := &store.FindInstanceMessage{Workspace: "default", ResourceID: new("instance-a")}
	instance, err := s.GetInstance(ctx, find)
	require.NoError(t, err)
	require.Equal(t, new("prod"), instance.EnvironmentID)
	_, err = s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		Workspace:           "default",
		FindByEnvironmentID: new("prod"),
		EnvironmentID:       new(""),
	})
	require.NoError(t, err)
	instance, err = s.GetInstance(ctx, find)
	require.NoError(t, err)
	require.Nil(t, instance.EnvironmentID)
}

func TestDeleteInstanceEvictsCachedSchemas(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
		INSERT INTO instance (resource_id, workspace, deleted) VALUES ('instance-a', 'default', TRUE);
		INSERT INTO db (instance, name, project) VALUES ('instance-a', 'db', 'project-a');
		INSERT INTO db_schema (instance, db_name) VALUES ('instance-a', 'db');
	`)
	require.NoError(t, err)

	schema, err := s.GetDBSchemaSnapshot(ctx, "default", "instance-a", "db")
	require.NoError(t, err)
	require.NotNil(t, schema)
	require.NoError(t, s.DeleteInstance(ctx, "default", "instance-a"))
	schema, err = s.GetDBSchemaSnapshot(ctx, "default", "instance-a", "db")
	require.NoError(t, err)
	require.Nil(t, schema)
}

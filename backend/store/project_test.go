package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
)

func TestDeleteProjectsEvictsCachedSchemas(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('default', 'default', 'Default', FALSE),
			('project-a', 'default', 'Project A', TRUE);
		INSERT INTO instance (resource_id, workspace, project) VALUES ('project-instance', 'default', 'project-a');
		INSERT INTO db (instance, name, project) VALUES ('project-instance', 'db', 'project-a');
		INSERT INTO db_schema (instance, db_name) VALUES ('project-instance', 'db');
	`)
	require.NoError(t, err)

	schema, err := s.GetDBSchemaSnapshot(ctx, "default", "project-instance", "db")
	require.NoError(t, err)
	require.NotNil(t, schema)
	require.NoError(t, s.DeleteProjects(ctx, "default", "project-a"))
	schema, err = s.GetDBSchemaSnapshot(ctx, "default", "project-instance", "db")
	require.NoError(t, err)
	require.Nil(t, schema)
}

package store_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCachedLookupsHonorWorkspace(t *testing.T) {
	t.Parallel()
	for _, enableCache := range []bool{true, false} {
		t.Run(fmt.Sprintf("cache=%t", enableCache), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, s, _ := testcontainer.NewMetadataDBWithCache(t, enableCache)
			_, err := db.ExecContext(ctx, `
				INSERT INTO workspace (resource_id) VALUES ('ws-a'), ('ws-b');
				INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'ws-a', 'Project A');
				INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'ws-a');
				INSERT INTO db (instance, name, project) VALUES ('instance-a', 'db', 'project-a');
				INSERT INTO db_schema (instance, db_name) VALUES ('instance-a', 'db');
			`)
			require.NoError(t, err)

			// The owner's reads fill the caches, and its second round shows that
			// the other workspace's misses leave them usable.
			for _, tc := range []struct {
				workspace string
				found     bool
			}{{"ws-a", true}, {"ws-b", false}, {"ws-a", true}} {
				project, err := s.GetProject(ctx, &store.FindProjectMessage{Workspace: tc.workspace, ResourceID: new("project-a")})
				require.NoError(t, err)
				require.Equal(t, tc.found, project != nil, "project from %s", tc.workspace)

				instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: tc.workspace, ResourceID: new("instance-a")})
				require.NoError(t, err)
				require.Equal(t, tc.found, instance != nil, "instance from %s", tc.workspace)

				schema, err := s.GetDBSchemaSnapshot(ctx, tc.workspace, "instance-a", "db")
				require.NoError(t, err)
				require.Equal(t, tc.found, schema != nil, "schema from %s", tc.workspace)
			}
		})
	}
}

package migrator_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/migrator"
)

// TestMigration3_21_1_ProjectKeyLockHolder runs the backfill while another
// transaction holds the project's foreign-key key lock, as a writer inserting a
// row of the project does before it reaches the Plan. The backfill must not wait
// on that lock: the writer's next step waits on the Plan the backfill locked.
func TestMigration3_21_1_ProjectKeyLockHolder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, _, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
		INSERT INTO plan (id, creator, project, name, description, config)
		VALUES (101, 'change@example.com', 'project-a', 'change', '', '{"specs":[{"changeDatabaseConfig":{}}]}');
	`)
	require.NoError(t, err)

	writer, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer writer.Rollback()
	_, err = writer.ExecContext(ctx, `SELECT 1 FROM project WHERE resource_id = 'project-a' FOR KEY SHARE`)
	require.NoError(t, err)

	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.ExecContext(ctx, `SET lock_timeout = '2s'`)
	require.NoError(t, err)
	var migrationTime time.Time
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT CURRENT_TIMESTAMP`).Scan(&migrationTime))
	require.NoError(t, migrator.Migrate3_21_1At(ctx, conn, migrationTime))

	_, err = writer.ExecContext(ctx, `SELECT 1 FROM plan WHERE project = 'project-a' AND id = 101 FOR KEY SHARE`)
	require.NoError(t, err)
	require.NoError(t, writer.Commit())

	var drafts int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT count(*) FROM issue
		WHERE project = 'project-a' AND plan_id = 101 AND (payload->>'draft')::boolean
	`).Scan(&drafts))
	require.Equal(t, 1, drafts)
}

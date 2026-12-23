package taskrun

import (
	"context"
	"testing"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

func TestValidateGhostEngine(t *testing.T) {
	tests := []struct {
		name    string
		engine  storepb.Engine
		wantErr string
	}{
		{
			name:   "mysql",
			engine: storepb.Engine_MYSQL,
		},
		{
			name:   "mariadb",
			engine: storepb.Engine_MARIADB,
		},
		{
			name:    "engine gh-ost does not drive",
			engine:  storepb.Engine_SPANNER,
			wantErr: "gh-ost requires MySQL or MariaDB",
		},
		{
			name:    "tidb",
			engine:  storepb.Engine_TIDB,
			wantErr: "gh-ost requires MySQL or MariaDB",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: tt.engine}}
			err := validateGhostEngine(instance)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestExecuteGhostMigrationUsesContextLogger(t *testing.T) {
	requireExecuteGhostMigrationContextSignature(t, (&DatabaseMigrateExecutor{}).executeGhostMigration)
}

func TestRunExecutorOnceUsesContextLogger(t *testing.T) {
	requireRunExecutorOnceContextSignature(t, RunExecutorOnce)
}

func requireExecuteGhostMigrationContextSignature(_ *testing.T, _ func(context.Context, context.Context, *store.TaskMessage, *store.SheetMessage, *store.InstanceMessage, *store.DatabaseMessage, db.Driver, *db.ExecuteOptions) error) {
}

func requireRunExecutorOnceContextSignature(_ *testing.T, _ func(context.Context, context.Context, Executor, *store.TaskMessage, int64) (*storepb.TaskRunResult, error)) {
}

func TestWrappedContextCanceledMatchesErrorsIs(t *testing.T) {
	driverCtx, cancel := context.WithCancel(context.Background())
	cancel()

	err := errors.Wrap(driverCtx.Err(), "task canceled")
	require.Error(t, err)
	require.ErrorIs(t, err, context.Canceled)
	require.Contains(t, err.Error(), "task canceled")
}

// computeNeedDump skips the schema dump of an all-DML sheet.
func TestIsAllDML(t *testing.T) {
	require.True(t, isAllDML(storepb.Engine_BIGQUERY, "MERGE INTO users t USING staging s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.name = s.name;"))
	// The unparsed statement classifies as UNSPECIFIED rather than vanishing, so
	// a sheet whose DDL omni cannot parse still dumps.
	for range 2 {
		require.False(t, isAllDML(storepb.Engine_BIGQUERY, "THIS IS NOT SQL;\nINSERT INTO users (id) VALUES (1);"))
	}
	require.False(t, isAllDML(storepb.Engine_POSTGRES, "-- nothing"))
	require.False(t, isAllDML(storepb.Engine_REDIS, "SET a b"))
}

func TestBackupPosition(t *testing.T) {
	// The start column is 0-based to match the restore convention.
	require.Equal(t, &storepb.Position{Line: 1, Column: 0}, backupPosition(omnianalysis.Position{Line: 1}))
	require.Nil(t, backupPosition(omnianalysis.Position{}))
}

func TestTaskRunLogIsWrittenDuringShutdown(t *testing.T) {
	s := setupRolloutCreatorStore(t.Context(), t)
	_, err := s.GetDB().ExecContext(t.Context(), `
		INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
		INSERT INTO plan (id, creator, project, name, description)
			VALUES (101, 'creator@example.com', 'project-a', 'Plan A', '');
		INSERT INTO task (id, project, plan_id, instance, environment, type)
			VALUES (101, 'project-a', 101, 'instance-a', 'prod', 'DATABASE_MIGRATE');
		INSERT INTO task_run (id, project, task_id, attempt, status)
			VALUES (101, 'project-a', 101, 0, 'RUNNING');
	`)
	require.NoError(t, err)
	exec := &DatabaseMigrateExecutor{store: s, profile: &config.Profile{ReplicaID: "replica-a"}}

	ctx, cancel := context.WithCancel(t.Context())
	opts := exec.executeOptions(ctx, &store.DatabaseMessage{ProjectID: "project-a"}, &store.ProjectMessage{Setting: &storepb.Project{}}, 101)
	cancel()
	require.NoError(t, opts.CreateTaskRunLog(time.Now(), &storepb.TaskRunLog{Type: storepb.TaskRunLog_COMMAND_EXECUTE}))

	logs, err := s.ListTaskRunLogs(t.Context(), "project-a", 101)
	require.NoError(t, err)
	require.Len(t, logs, 1)
}

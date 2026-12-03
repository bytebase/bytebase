package tests

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestPgSDLRollout tests PostgreSQL SDL rollout workflow end-to-end.
// This test focuses on verifying the overall SDL rollout workflow works correctly.
// Detailed SDL operation tests belong in omni's pg/catalog.
func TestPgSDLRollout(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)

	// Step 1: Create initial schema with basic objects
	initialSDL := `CREATE TABLE "public"."users" (
    "id" serial NOT NULL,
    "name" varchar(255) NOT NULL,
    "email" varchar(255),
    CONSTRAINT "pk_users" PRIMARY KEY ("id")
);

CREATE TABLE "public"."posts" (
    "id" serial NOT NULL,
    "user_id" integer NOT NULL,
    "title" varchar(500) NOT NULL,
    "content" text,
    CONSTRAINT "pk_posts" PRIMARY KEY ("id"),
    CONSTRAINT "fk_posts_user" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id")
);

CREATE INDEX "idx_posts_user_id" ON "public"."posts"("user_id");`

	statements, err := executeSDLRollout(ctx, ctl, database, initialSDL)
	a.NoError(err)
	a.NotEmpty(statements, "Expected SQL statements to be executed")

	// Sync database metadata after rollout so the next step sees the latest state
	syncDatabaseMetadata(ctx, a, ctl, database)

	// Verify initial schema was created
	a.True(verifyTableExists(ctx, ctl, database, "users"))
	a.True(verifyTableExists(ctx, ctl, database, "posts"))
	a.Equal(3, getTableColumnCount(ctx, ctl, database, "users"))
	a.Equal(4, getTableColumnCount(ctx, ctl, database, "posts"))

	// Step 2: Update schema - add column and new table
	updatedSDL := `CREATE TABLE "public"."users" (
    "id" serial NOT NULL,
    "name" varchar(255) NOT NULL,
    "email" varchar(255),
    "created_at" timestamp DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "pk_users" PRIMARY KEY ("id")
);

CREATE TABLE "public"."posts" (
    "id" serial NOT NULL,
    "user_id" integer NOT NULL,
    "title" varchar(500) NOT NULL,
    "content" text,
    CONSTRAINT "pk_posts" PRIMARY KEY ("id"),
    CONSTRAINT "fk_posts_user" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id")
);

CREATE INDEX "idx_posts_user_id" ON "public"."posts"("user_id");

CREATE TABLE "public"."comments" (
    "id" serial NOT NULL,
    "post_id" integer NOT NULL,
    "content" text NOT NULL,
    CONSTRAINT "pk_comments" PRIMARY KEY ("id"),
    CONSTRAINT "fk_comments_post" FOREIGN KEY ("post_id") REFERENCES "public"."posts"("id")
);`

	statements, err = executeSDLRollout(ctx, ctl, database, updatedSDL)
	a.NoError(err)
	a.NotEmpty(statements, "Expected ALTER/CREATE statements to be executed")

	// Sync database metadata after rollout
	syncDatabaseMetadata(ctx, a, ctl, database)

	// Verify schema was updated
	a.True(verifyTableExists(ctx, ctl, database, "users"))
	a.True(verifyTableExists(ctx, ctl, database, "posts"))
	a.True(verifyTableExists(ctx, ctl, database, "comments"))
	a.Equal(4, getTableColumnCount(ctx, ctl, database, "users"))
	a.True(verifyColumnExists(ctx, ctl, database, "users", "created_at"))

	// Step 3: Remove objects - drop comments table and posts index
	finalSDL := `CREATE TABLE "public"."users" (
    "id" serial NOT NULL,
    "name" varchar(255) NOT NULL,
    "email" varchar(255),
    "created_at" timestamp DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "pk_users" PRIMARY KEY ("id")
);

CREATE TABLE "public"."posts" (
    "id" serial NOT NULL,
    "user_id" integer NOT NULL,
    "title" varchar(500) NOT NULL,
    "content" text,
    CONSTRAINT "pk_posts" PRIMARY KEY ("id"),
    CONSTRAINT "fk_posts_user" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id")
);`

	statements, err = executeSDLRollout(ctx, ctl, database, finalSDL)
	a.NoError(err)
	a.NotEmpty(statements, "Expected DROP statements to be executed")

	// Verify objects were removed
	a.True(verifyTableExists(ctx, ctl, database, "users"))
	a.True(verifyTableExists(ctx, ctl, database, "posts"))
	a.False(verifyTableExists(ctx, ctl, database, "comments"))

	// Step 4: an empty SDL drops everything.
	syncDatabaseMetadata(ctx, a, ctl, database)
	statements, err = executeSDLRollout(ctx, ctl, database, "")
	a.NoError(err)
	a.NotEmpty(statements, "Expected DROP statements for empty SDL")
	a.False(verifyTableExists(ctx, ctl, database, "users"))
	a.False(verifyTableExists(ctx, ctl, database, "posts"))
}

// syncDatabaseMetadata forces a metadata sync so the next SDL rollout sees the latest schema state.
func syncDatabaseMetadata(ctx context.Context, a *require.Assertions, ctl *controller, database *v1pb.Database) {
	_, err := ctl.databaseServiceClient.SyncDatabase(ctx, connect.NewRequest(&v1pb.SyncDatabaseRequest{
		Name: database.Name,
	}))
	a.NoError(err, "Failed to sync database metadata")
}

// executeSDLRollout performs a complete SDL rollout and returns the SQL it executed.
func executeSDLRollout(ctx context.Context, ctl *controller, database *v1pb.Database, sdlContent string) ([]string, error) {
	// Create a DECLARATIVE release with SDL content
	// Empty SDL content is allowed for DECLARATIVE releases (represents dropping all objects)
	releaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent: ctl.project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_DECLARATIVE,
			Files: []*v1pb.Release_File{
				{
					Path:      "schema.sql",
					Version:   fmt.Sprintf("%d", time.Now().Unix()),
					Statement: []byte(sdlContent),
				},
			},
		},
	}))
	if err != nil {
		return nil, err
	}
	release := releaseResp.Msg

	// Create plan with the release
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan: &v1pb.Plan{
			Title: "SDL Rollout Plan",
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Release: release.Name,
							Targets: []string{database.Name},
						},
					},
				},
			},
		},
	}))
	if err != nil {
		return nil, err
	}
	plan := planResp.Msg

	// Create rollout (no issue needed)
	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	if err != nil {
		return nil, err
	}
	rollout := rolloutResp.Msg

	// Wait for rollout to complete (without issue approval flow)
	err = ctl.waitRolloutWithoutApproval(ctx, rollout.Name)
	if err != nil {
		return nil, err
	}

	return getExecutedStatements(ctx, ctl, rollout.Name)
}

// getExecutedStatements retrieves the SQL statements that were actually executed during the rollout.
func getExecutedStatements(ctx context.Context, ctl *controller, rolloutName string) ([]string, error) {
	var statements []string

	// Get the rollout to find all tasks
	rolloutResp, err := ctl.rolloutServiceClient.GetRollout(ctx, connect.NewRequest(&v1pb.GetRolloutRequest{
		Name: rolloutName,
	}))
	if err != nil {
		return nil, err
	}

	// Iterate through all stages and tasks to get task run logs
	for _, stage := range rolloutResp.Msg.Stages {
		for _, task := range stage.Tasks {
			// Get task runs for this task
			taskRunsResp, err := ctl.rolloutServiceClient.ListTaskRuns(ctx, connect.NewRequest(&v1pb.ListTaskRunsRequest{
				Parent: task.Name,
			}))
			if err != nil {
				return nil, err
			}

			// Get logs for each task run
			for _, taskRun := range taskRunsResp.Msg.TaskRuns {
				logResp, err := ctl.rolloutServiceClient.GetTaskRunLog(ctx, connect.NewRequest(&v1pb.GetTaskRunLogRequest{
					Parent: taskRun.Name,
				}))
				if err != nil {
					return nil, err
				}

				// Extract executed statements from log entries
				for _, entry := range logResp.Msg.Entries {
					if entry.Type == v1pb.TaskRunLogEntry_COMMAND_EXECUTE && entry.CommandExecute != nil {
						stmt := entry.CommandExecute.Statement
						if stmt != "" {
							statements = append(statements, stmt)
						}
					}
				}
			}
		}
	}

	return statements, nil
}

// getTable returns the synced table in the public schema, or nil.
func getTable(ctx context.Context, ctl *controller, database *v1pb.Database, tableName string) *v1pb.TableMetadata {
	metadata, err := ctl.databaseServiceClient.GetDatabaseMetadata(ctx, connect.NewRequest(&v1pb.GetDatabaseMetadataRequest{
		Name: database.Name + "/metadata",
	}))
	if err != nil {
		panic(err)
	}
	for _, schema := range metadata.Msg.Schemas {
		if schema.Name == "public" {
			for _, table := range schema.Tables {
				if table.Name == tableName {
					return table
				}
			}
		}
	}
	return nil
}

func verifyTableExists(ctx context.Context, ctl *controller, database *v1pb.Database, tableName string) bool {
	return getTable(ctx, ctl, database, tableName) != nil
}

func verifyColumnExists(ctx context.Context, ctl *controller, database *v1pb.Database, tableName, columnName string) bool {
	return slices.ContainsFunc(getTable(ctx, ctl, database, tableName).GetColumns(), func(column *v1pb.ColumnMetadata) bool {
		return column.Name == columnName
	})
}

func getTableColumnCount(ctx context.Context, ctl *controller, database *v1pb.Database, tableName string) int {
	return len(getTable(ctx, ctl, database, tableName).GetColumns())
}

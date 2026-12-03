package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/action/command"
	"github.com/bytebase/bytebase/action/result"
	"github.com/bytebase/bytebase/action/world"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

const createUsersMigration = `CREATE TABLE users (
    id SERIAL PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);`

func TestActionCheckCommand_ValidMigrationsForDatabaseGroup(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	group := ctl.createAllDatabasesGroup(ctx, t)
	dir := writeMigrations(t, map[string]string{"00001_create_users.sql": createUsersMigration})

	_, err := ctl.runAction(ctx, "check",
		"--targets", group.Name,
		"--file-pattern", filepath.Join(dir, "*.sql"),
		"--check-release", "FAIL_ON_ERROR",
	)
	a.NoError(err)
	a.False(verifyTableExists(ctx, ctl, database, "users"), "a check must not create tables")
}

func TestActionCheckCommand_SyntaxErrors(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	dir := writeMigrations(t, map[string]string{"00001_syntax_error.sql": `INVALID SQL SYNTAX THIS IS NOT VALID SQL AT ALL!!!`})

	_, err := ctl.runAction(ctx, "check",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(dir, "00001_syntax_error.sql"),
		"--check-release", "FAIL_ON_ERROR",
	)
	// Postgres parses the statement, so the release check reports the syntax
	// error and FAIL_ON_ERROR makes the command exit with an error.
	a.ErrorContains(err, "error(s) in release check")
}

func TestActionCheckCommand_MultipleTargets(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database1 := ctl.createTestDatabase(ctx, t)
	database2 := ctl.createTestDatabase(ctx, t)
	dir := writeMigrations(t, map[string]string{"00001_create_users.sql": createUsersMigration})

	result, err := ctl.runAction(ctx, "check",
		"--targets", fmt.Sprintf("%s,%s", database1.Name, database2.Name),
		"--file-pattern", filepath.Join(dir, "00001_create_users.sql"),
		"--check-release", "FAIL_ON_ERROR",
	)
	a.NoError(err)
	a.NotContains(result.Stderr, "error")
	for _, database := range []*v1pb.Database{database1, database2} {
		a.False(verifyTableExists(ctx, ctl, database, "users"), "a check must not create tables")
	}
}

func TestActionCheckCommand_DeclarativeCheckMultipleFiles(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	dir := writeMigrations(t, map[string]string{
		"users.sql": `CREATE TABLE public.users (
    id SERIAL NOT NULL,
    username VARCHAR(255) NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT pk_users PRIMARY KEY (id),
    CONSTRAINT uk_users_username UNIQUE (username)
);`,
		"products.sql": `CREATE TABLE public.products (
    id SERIAL NOT NULL,
    name VARCHAR(255) NOT NULL,
    price DECIMAL(10,2),
    CONSTRAINT pk_products PRIMARY KEY (id)
);`,
	})

	_, err := ctl.runAction(ctx, "check",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(dir, "*.sql"),
		"--check-release", "FAIL_ON_ERROR",
		"--declarative",
	)
	a.NoError(err)
}

func TestActionCheckCommand_DeclarativeCheckSyntaxErrors(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	dir := writeMigrations(t, map[string]string{"schema.sql": `CREATE TABLE users (
    id SERIAL PRIMARY KEY,
    username VARCHAR(255) NOT NULL UNIQUE
    email VARCHAR(255)  -- Missing comma after previous column
);`})

	_, err := ctl.runAction(ctx, "check",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(dir, "schema.sql"),
		"--check-release", "FAIL_ON_ERROR",
		"--declarative",
	)
	a.ErrorContains(err, "found 1 error(s) in release check. view on Bytebase")
}

// ActionResult holds the result of executing an action command
type ActionResult struct {
	Stdout     string
	Stderr     string
	OutputJSON map[string]any // Parsed from --output file
}

// executeActionCommand executes the bytebase-action cobra command with given arguments
func executeActionCommand(ctx context.Context, args ...string) (*ActionResult, error) {
	// Create new world instance for test isolation
	w := world.NewWorld()
	w.Platform = world.LocalPlatform
	// The release default of 5 s between rollout status polls was most of
	// these tests' time; a rollout here finishes in well under a second.
	w.RolloutPollInterval = 300 * time.Millisecond

	// Create new command instance using the factory function
	cmd := command.NewRootCommand(w)

	// Set up output buffers
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)

	// Set arguments
	cmd.SetArgs(args)

	// Execute command
	err := cmd.ExecuteContext(ctx)

	// Get output from world.OutputMap
	outputJSON := make(map[string]any)
	if j, err := json.Marshal(w.OutputMap); err == nil {
		if err := json.Unmarshal(j, &outputJSON); err != nil {
			return nil, err
		}
	}

	// Also parse output file if specified
	if w.Output != "" {
		if data, readErr := os.ReadFile(w.Output); readErr == nil {
			var fileOutput map[string]any
			if json.Unmarshal(data, &fileOutput) == nil {
				for k, v := range fileOutput {
					outputJSON[k] = v
				}
			}
		}
	}

	return &ActionResult{
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		OutputJSON: outputJSON,
	}, err
}

// runAction runs a bytebase-action command against the test server and project.
func (ctl *controller) runAction(ctx context.Context, command string, args ...string) (*ActionResult, error) {
	return executeActionCommand(ctx, append([]string{
		command,
		"--url", ctl.rootURL,
		"--service-account", "demo@example.com",
		"--service-account-secret", "1024bytebase",
		"--project", ctl.project.Name,
	}, args...)...)
}

// writeMigrations writes the named files to a directory of the test's own.
func writeMigrations(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0644))
	}
	return dir
}

// createAllDatabasesGroup creates a database group matching every database of
// the project.
func (ctl *controller) createAllDatabasesGroup(ctx context.Context, t *testing.T) *v1pb.DatabaseGroup {
	t.Helper()
	group, err := ctl.databaseGroupServiceClient.CreateDatabaseGroup(ctx, connect.NewRequest(&v1pb.CreateDatabaseGroupRequest{
		Parent:          ctl.project.Name,
		DatabaseGroupId: "all-databases",
		DatabaseGroup: &v1pb.DatabaseGroup{
			Title:        "All databases",
			DatabaseExpr: &expr.Expr{Expression: "true"},
		},
	}))
	require.NoError(t, err)
	return group.Msg
}

// createTestMySQLDatabase creates a test MySQL database instance and database
func (ctl *controller) createTestMySQLDatabase(ctx context.Context, t *testing.T) (*v1pb.Database, *Container) {
	a := require.New(t)

	// Get MySQL container
	mysqlContainer := provisionMySQLInstance(t)

	// Create MySQL instance
	instanceResp, err := ctl.instanceServiceClient.CreateInstance(ctx, connect.NewRequest(&v1pb.CreateInstanceRequest{
		InstanceId: shortInstanceID(),
		Instance: &v1pb.Instance{
			Title:       "Test MySQL Instance",
			Engine:      v1pb.Engine_MYSQL,
			Environment: new("environments/prod"),
			Activation:  true,
			DataSources: []*v1pb.DataSource{{
				Type:     v1pb.DataSourceType_ADMIN,
				Host:     mysqlContainer.GetHost(),
				Port:     mysqlContainer.GetPort(),
				Username: "root",
				Password: "root-password",
				Id:       "admin",
			}},
		},
	}))
	a.NoError(err)

	// Create database
	dbName := generateRandomString("db")[:8]
	err = ctl.createDatabaseByRollout(ctx, ctl.project, instanceResp.Msg, nil, dbName)
	a.NoError(err)

	// Get database
	databaseResp, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{
		Name: fmt.Sprintf("%s/databases/%s", instanceResp.Msg.Name, dbName),
	}))
	a.NoError(err)

	return databaseResp.Msg, mysqlContainer
}

func TestActionRolloutCommand_MultipleFiles(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	// The names sort as v1, v10, v2, and v10 needs the column v2 adds.
	contents := map[string]string{
		"1":  createUsersMigration,
		"2":  `ALTER TABLE users ADD COLUMN email TEXT;`,
		"10": `CREATE INDEX idx_users_email ON users(email);`,
	}
	paths := map[string]string{"1": "v1_create_users.sql", "2": "v2_add_email.sql", "10": "v10_create_index.sql"}
	files := map[string]string{}
	for version, path := range paths {
		files[path] = contents[version]
	}
	outputFile := filepath.Join(t.TempDir(), "rollout-output.json")

	result, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(writeMigrations(t, files), "v*.sql"),
		"--target-stage", "environments/prod",
		"--output", outputFile,
	)
	a.NoError(err)
	a.NotContains(result.Stderr, "error")

	plans, err := ctl.planServiceClient.ListPlans(ctx, connect.NewRequest(&v1pb.ListPlansRequest{
		Parent: ctl.project.Name,
	}))
	a.NoError(err)
	a.NotEmpty(plans.Msg.Plans)

	// The release holds each file under its version, with the file's content.
	releases, err := ctl.releaseServiceClient.ListReleases(ctx, connect.NewRequest(&v1pb.ListReleasesRequest{
		Parent: ctl.project.Name,
	}))
	a.NoError(err)
	a.Len(releases.Msg.Releases, 1)
	release := releases.Msg.Releases[0]
	a.Len(release.Files, 3)
	for _, f := range release.Files {
		a.Contains(paths, f.Version)
		a.Contains(f.Path, paths[f.Version])
		sheet, err := ctl.sheetServiceClient.GetSheet(ctx, connect.NewRequest(&v1pb.GetSheetRequest{
			Name: f.Sheet,
			Raw:  true,
		}))
		a.NoError(err)
		a.Equal(contents[f.Version], string(sheet.Msg.Content), f.Path)
	}

	rollouts, err := ctl.rolloutServiceClient.ListRollouts(ctx, connect.NewRequest(&v1pb.ListRolloutsRequest{
		Parent: ctl.project.Name,
	}))
	a.NoError(err)
	a.NotEmpty(rollouts.Msg.Rollouts)
	rollout := rollouts.Msg.Rollouts[0]
	for _, stage := range rollout.Stages {
		for _, task := range stage.Tasks {
			a.Contains([]v1pb.Task_Status{v1pb.Task_DONE, v1pb.Task_SKIPPED}, task.Status, task.Name)
		}
	}

	a.True(verifyColumnExists(ctx, ctl, database, "users", "email"))
	a.Contains(getTable(ctx, ctl, database, "users").String(), "idx_users_email")

	updatedDatabase, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{
		Name: database.Name,
	}))
	a.NoError(err)
	a.Equal(release.Name, updatedDatabase.Msg.Release)
	changelogs, err := ctl.changelogServiceClient.ListChangelogs(ctx, connect.NewRequest(&v1pb.ListChangelogsRequest{
		Parent: database.Name,
	}))
	a.NoError(err)
	a.NotEmpty(changelogs.Msg.Changelogs)
	revisions, err := ctl.revisionServiceClient.ListRevisions(ctx, connect.NewRequest(&v1pb.ListRevisionsRequest{
		Parent: database.Name,
	}))
	a.NoError(err)
	var versions []string
	for _, revision := range revisions.Msg.Revisions {
		versions = append(versions, revision.Version)
	}
	a.Equal([]string{"2", "10", "1"}, versions, "revisions list versions in descending text order")

	// The output names the server's resources.
	var output map[string]any
	data, err := os.ReadFile(outputFile)
	a.NoError(err)
	a.NoError(json.Unmarshal(data, &output))
	a.Equal(release.Name, output["release"])
	a.Equal(plans.Msg.Plans[0].Name, output["plan"])
	a.Equal(rollout.Name, output["rollout"])
	a.Equal(rollout.Name, result.OutputJSON["rollout"])
}

const usersSDL = `CREATE TABLE users (
    id SERIAL,
    username VARCHAR(255) NOT NULL UNIQUE,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);`

func TestActionRolloutDeclarativeMode_DeclarativeIdempotency(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	schemaFile := filepath.Join(writeMigrations(t, map[string]string{"schema.sql": usersSDL}), "schema.sql")

	var outputs []map[string]any
	for _, unchanged := range []bool{false, true} {
		outputFile := filepath.Join(t.TempDir(), "rollout-output.json")
		result, err := ctl.runAction(ctx, "rollout",
			"--targets", database.Name,
			"--file-pattern", schemaFile,
			"--target-stage", "environments/prod",
			"--output", outputFile,
			"--declarative",
		)
		a.NoError(err)
		a.NotContains(result.Stderr, "error")
		_, tasks := readRolloutResult(t, outputFile)
		a.Len(tasks, 1)
		a.Equal("DONE", tasks[0].Status)
		a.Equal(unchanged, tasks[0].Unchanged, "only the first run has something to apply")

		// The server materializes the second rollout's task too; the empty diff
		// is found when it runs.
		rollout, err := ctl.rolloutServiceClient.GetRollout(ctx, connect.NewRequest(&v1pb.GetRolloutRequest{
			Name: fmt.Sprint(result.OutputJSON["rollout"]),
		}))
		a.NoError(err)
		a.Len(rollout.Msg.Stages, 1)
		a.Len(rollout.Msg.Stages[0].Tasks, 1)
		outputs = append(outputs, result.OutputJSON)
	}

	a.NotEqual(outputs[0]["release"], outputs[1]["release"], "each run creates its own release")
	releases, err := ctl.releaseServiceClient.ListReleases(ctx, connect.NewRequest(&v1pb.ListReleasesRequest{
		Parent: ctl.project.Name,
	}))
	a.NoError(err)
	a.Len(releases.Msg.Releases, 2)
	a.Equal(3, getTableColumnCount(ctx, ctl, database, "users"))
}

func TestActionRolloutDeclarativeMode_DeclarativeWithDatabaseGroup(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	group := ctl.createAllDatabasesGroup(ctx, t)
	dir := writeMigrations(t, map[string]string{"schema.sql": usersSDL})

	result, err := ctl.runAction(ctx, "rollout",
		"--targets", group.Name,
		"--file-pattern", filepath.Join(dir, "schema.sql"),
		"--target-stage", "environments/prod",
		"--declarative",
	)
	a.NoError(err)
	a.NotContains(result.Stderr, "error")
	a.Equal(3, getTableColumnCount(ctx, ctl, database, "users"))
}

func TestActionRolloutDeclarativeMode_DeclarativeMultipleFilesMerged(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	dir := writeMigrations(t, map[string]string{
		"users.sql": createUsersMigration,
		"names.sql": `CREATE TABLE names (
    id SERIAL PRIMARY KEY,
    first_name VARCHAR(100) NOT NULL,
    last_name VARCHAR(100) NOT NULL
);`,
	})

	result, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(dir, "*.sql"),
		"--target-stage", "environments/prod",
		"--declarative",
	)
	a.NoError(err)
	a.NotContains(result.Stderr, "error")

	// The action merges the files into one.
	releases, err := ctl.releaseServiceClient.ListReleases(ctx, connect.NewRequest(&v1pb.ListReleasesRequest{
		Parent: ctl.project.Name,
	}))
	a.NoError(err)
	a.Len(releases.Msg.Releases, 1)
	a.Len(releases.Msg.Releases[0].Files, 1)
	sheet, err := ctl.sheetServiceClient.GetSheet(ctx, connect.NewRequest(&v1pb.GetSheetRequest{
		Name: releases.Msg.Releases[0].Files[0].Sheet,
		Raw:  true,
	}))
	a.NoError(err)
	a.Contains(string(sheet.Msg.Content), "CREATE TABLE users")
	a.Contains(string(sheet.Msg.Content), "CREATE TABLE names")
	a.Equal(3, getTableColumnCount(ctx, ctl, database, "users"))
	a.Equal(3, getTableColumnCount(ctx, ctl, database, "names"))
}

// readRolloutResult returns the one detailed stage of the result in the
// action's output file.
func readRolloutResult(t *testing.T, outputFile string) (*result.Result, []*result.Task) {
	t.Helper()
	a := require.New(t)
	data, err := os.ReadFile(outputFile)
	a.NoError(err)
	var output struct {
		Rollout string         `json:"rollout"`
		Result  *result.Result `json:"result"`
	}
	a.NoError(json.Unmarshal(data, &output))
	a.NotNil(output.Result, "the output file should carry the rollout result")
	a.Equal(output.Rollout, output.Result.URL[len(output.Result.URL)-len(output.Rollout):])
	var tasks []*result.Task
	for _, stage := range output.Result.Stages {
		tasks = append(tasks, stage.Tasks...)
	}
	return output.Result, tasks
}

func TestActionRolloutCommand_ReportsAffectedRows(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)

	testDataDir := writeMigrations(t, map[string]string{
		"00001_create_account.sql": "CREATE TABLE account (id INT PRIMARY KEY, tier TEXT);",
		"00002_seed_account.sql":   "INSERT INTO account VALUES (1, NULL), (2, NULL), (3, 'pro');\nUPDATE account SET tier = 'basic' WHERE tier IS NULL;",
		// The server logs ranges in the stored file, past where the text without
		// its directive line ends, so the action can tell which text they cut.
		"00003_promote_account.sql": "-- txn-mode = off\nUPDATE account SET tier = 'pro' WHERE id = 1;\n",
	})
	outputFile := filepath.Join(t.TempDir(), "rollout-output.json")

	actionResult, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
		"--target-stage", "environments/prod",
		"--output", outputFile,
	)
	a.NoError(err)

	rolloutResult, tasks := readRolloutResult(t, outputFile)
	a.Equal(result.Done, rolloutResult.Outcome)
	a.Len(tasks, 1)
	task := tasks[0]
	a.Equal(database.Name, task.Target)
	a.Equal("DONE", task.Status)
	a.Equal(1, task.Attempt)
	a.False(task.Unchanged)
	a.NotNil(task.AffectedRows)
	a.Equal(int64(6), *task.AffectedRows)

	a.Len(task.Files, 3)
	a.Equal("00001", task.Files[0].Version)
	a.Equal(int64(0), *task.Files[0].AffectedRows)
	seed := task.Files[1]
	a.Equal("DONE", seed.Status)
	a.False(seed.RolledBack)
	a.Equal(int64(5), *seed.AffectedRows)
	a.Len(seed.Commands, 2)
	a.Equal(2, seed.CommandCount)
	a.Contains(seed.Commands[0].Statement, "INSERT INTO account")
	a.Equal(int64(3), *seed.Commands[0].AffectedRows)
	a.Contains(seed.Commands[1].Statement, "UPDATE account")
	a.Equal(int64(2), *seed.Commands[1].AffectedRows)
	promote := task.Files[2]
	a.Len(promote.Commands, 1)
	a.Equal("UPDATE account SET tier = 'pro' WHERE id = 1;", promote.Commands[0].Statement)
	a.Equal(1, promote.Commands[0].Index)
	a.Equal(int64(1), *promote.Commands[0].AffectedRows)

	a.Contains(actionResult.Stdout, "Deployed to prod")
	a.Contains(actionResult.Stdout, "1 changed")
	a.Contains(actionResult.Stdout, "Script A · 1 database")
	a.Contains(actionResult.Stdout, "  -- 3 rows\n")
	a.Contains(actionResult.Stdout, "INSERT INTO account")
}

func TestActionRolloutCommand_ReportsFailedStatement(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)

	testDataDir := writeMigrations(t, map[string]string{
		"00001_create_account.sql": "CREATE TABLE account (id INT PRIMARY KEY, tier TEXT);",
		"00002_seed_account.sql":   "INSERT INTO account VALUES (1, 'basic');\nINSERT INTO account VALUES (1, 'pro');",
		"00003_never_reached.sql":  "INSERT INTO account VALUES (2, 'basic');",
	})
	outputFile := filepath.Join(t.TempDir(), "rollout-output.json")

	actionResult, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
		"--target-stage", "environments/prod",
		"--output", outputFile,
	)
	a.Error(err, "a failed task still fails the command")
	var rolloutErr *command.RolloutError
	a.ErrorAs(err, &rolloutErr)
	a.Contains(err.Error(), "rollout stopped: "+database.Name+" failed at ")
	a.Contains(err.Error(), "00002_seed_account.sql")
	a.Contains(err.Error(), "duplicate key")

	rolloutResult, tasks := readRolloutResult(t, outputFile)
	a.Equal(result.Failed, rolloutResult.Outcome)
	a.Len(tasks, 1)
	task := tasks[0]
	a.Equal("FAILED", task.Status)
	a.NotEmpty(task.Detail)
	a.Equal(int64(0), *task.AffectedRows, "the row inserted before the failure was rolled back")
	a.Equal(1, task.FilesNotRun, "the file after the failure was never reached")

	a.Len(task.Files, 2)
	a.Equal("DONE", task.Files[0].Status)
	failed := task.Files[1]
	a.Equal("FAILED", failed.Status)
	a.True(failed.RolledBack)
	a.Len(failed.Commands, 2)
	a.Equal(int64(1), *failed.Commands[0].AffectedRows)
	a.True(failed.Commands[0].RolledBack)
	a.Nil(failed.Commands[1].AffectedRows)
	a.Contains(failed.Commands[1].Statement, "INSERT INTO account VALUES (1, 'pro')")
	a.Contains(failed.Commands[1].Error, "duplicate key")

	a.Contains(actionResult.Stdout, "Deploy to prod failed on 1 of 1 database")
	a.Contains(actionResult.Stdout, "INSERT INTO account VALUES (1, 'pro')")
	a.Contains(actionResult.Stdout, "duplicate key")
}

func TestActionRolloutCommand_PassesWithoutAStageForTheTarget(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)

	testDataDir := writeMigrations(t, map[string]string{
		"00001_create_account.sql": "CREATE TABLE account (id INT PRIMARY KEY);",
	})
	outputFile := filepath.Join(t.TempDir(), "rollout-output.json")

	// The database is in prod, so the rollout has no test stage.
	actionResult, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
		"--target-stage", "environments/test",
		"--output", outputFile,
	)
	a.NoError(err, "the jobs for later environments must still run")

	rolloutResult, tasks := readRolloutResult(t, outputFile)
	a.Equal(result.StageNotFound, rolloutResult.Outcome)
	a.Equal([]string{"the rollout has no stage for environments/test, so this job deployed nothing; its stages are environments/prod"}, rolloutResult.Warnings())
	a.Empty(tasks)
	a.Len(rolloutResult.Stages, 1)
	a.Equal(map[string]int{"NOT_STARTED": 1}, rolloutResult.Stages[0].TaskCounts, "no task was run")

	a.Contains(actionResult.Stdout, "This job deployed nothing: the rollout has no stage for environments/test.")
}

func TestActionRolloutCommand_ReportsRejectedCommit(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)

	testDataDir := writeMigrations(t, map[string]string{
		"00001_create_account.sql": "CREATE TABLE account (id INT, CONSTRAINT account_id_key UNIQUE (id) DEFERRABLE INITIALLY DEFERRED);",
		"00002_seed_account.sql":   "INSERT INTO account VALUES (1);\nINSERT INTO account VALUES (1);",
	})
	outputFile := filepath.Join(t.TempDir(), "rollout-output.json")

	actionResult, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
		"--target-stage", "environments/prod",
		"--output", outputFile,
	)
	a.Error(err)

	rolloutResult, tasks := readRolloutResult(t, outputFile)
	a.Equal(result.Failed, rolloutResult.Outcome)
	a.Len(tasks, 1)
	task := tasks[0]
	a.Equal(int64(0), *task.AffectedRows)
	a.Len(task.Files, 2)
	failed := task.Files[1]
	a.Equal("FAILED", failed.Status)
	a.Contains(failed.Error, "SQLSTATE 23505")
	a.True(failed.RolledBack)
	a.Equal(int64(0), *failed.AffectedRows)
	a.Len(failed.Commands, 2)
	for _, command := range failed.Commands {
		a.Empty(command.Error)
		a.Equal(int64(1), *command.AffectedRows)
		a.True(command.RolledBack)
		a.False(command.CommitUnknown)
	}
	a.Contains(actionResult.Stdout, "commit: ERROR: duplicate key")
}

func TestActionErrorScenarios_InvalidServiceAccountSecret(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)

	// Create test database
	database := ctl.createTestDatabase(ctx, t)

	testDataDir := writeMigrations(t, map[string]string{"00001_create_users.sql": createUsersMigration})

	// Execute command with invalid credentials
	result, err := executeActionCommand(ctx,
		"check",
		"--url", ctl.rootURL,
		"--service-account", "demo@example.com",
		"--service-account-secret", "invalid-secret",
		"--project", ctl.project.Name,
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
	)

	a.Error(err, "Command should fail with invalid service account secret")
	a.Contains(result.Stderr, "Error: sign in as demo@example.com: ", "Expected authentication error in stderr")
	a.NotContains(result.Stderr, "Unable to get server version", "A refused sign-in should end the run before the version check")
}

// A successful exchange needs an HTTPS issuer on a public host, so this covers
// the request reaching the real ExchangeToken and its refusal reaching the job.
// Not parallel: the action reads the job's ID token from the process
// environment.
func TestActionErrorScenarios_RefusedWorkloadIdentity(t *testing.T) {
	t.Setenv("BYTEBASE_ID_TOKEN", "not-a-token")
	t.Setenv("BYTEBASE_ACCESS_TOKEN", "")
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)

	identity, err := ctl.workloadIdentityServiceClient.CreateWorkloadIdentity(ctx, connect.NewRequest(&v1pb.CreateWorkloadIdentityRequest{
		Parent:             getCurrentWorkspace(ctx, t, ctl),
		WorkloadIdentityId: generateRandomString("wi"),
		WorkloadIdentity: &v1pb.WorkloadIdentity{
			Title: "Action sign-in identity",
			WorkloadIdentityConfig: &v1pb.WorkloadIdentityConfig{
				ProviderType:     v1pb.WorkloadIdentityConfig_GITHUB,
				IssuerUrl:        "https://token.actions.githubusercontent.com",
				AllowedAudiences: []string{"bytebase"},
				SubjectPattern:   "repo:my-org/*",
			},
		},
	}))
	a.NoError(err)

	result, err := executeActionCommand(ctx,
		"check",
		"--url", ctl.rootURL,
		"--workload-identity", identity.Msg.Email,
		"--project", ctl.project.Name,
		"--targets", "instances/example/databases/example",
	)

	a.Error(err, "Command should fail when the exchange is refused")
	a.Contains(result.Stderr, "Error: sign in as "+identity.Msg.Email+": unauthenticated: token validation failed")
	a.NotContains(result.Stderr, "not-a-token", "The ID token should not be printed")
	a.NotContains(result.Stderr, "Usage:", "A runtime failure should not print the flag list")
}

func TestActionErrorScenarios_NonExistentDatabase(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)

	testDataDir := writeMigrations(t, map[string]string{"00001_create_users.sql": createUsersMigration})

	// Try to target a database that doesn't exist
	result, err := ctl.runAction(ctx, "check",
		"--targets", "instances/fake/databases/nonexistent",
		"--file-pattern", filepath.Join(testDataDir, "*.sql"),
	)

	a.Error(err, "Command should fail with non-existent database")
	a.Contains(result.Stderr, "database instances/fake/databases/nonexistent not found", "Expected not found error in stderr")
}

func TestActionErrorScenarios_EmptyFilePattern(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)

	database := ctl.createTestDatabase(ctx, t)

	// Create test data directory (but don't create any files)
	testDataDir := t.TempDir()

	// Use a pattern that matches no files
	_, err := ctl.runAction(ctx, "rollout",
		"--targets", database.Name,
		"--file-pattern", filepath.Join(testDataDir, "*.nonexistent"),
		"--target-stage", "environments/prod",
	)

	a.Error(err, "Command should fail with empty file pattern")
	a.ErrorContains(err, "no files found for pattern")
}

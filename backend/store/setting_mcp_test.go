package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// TestMCPSettingsWithNoRowAreReadWrite pins the default every new WRITE method
// relies on: a workspace from before the MCP setting has no row and keeps
// Read-write, so the method reaches it with no migration.
func TestMCPSettingsWithNoRowAreReadWrite(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store

	settings, err := s.GetMCPSettings(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_WRITE, settings.GetCapability())

	_, err = s.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_MCP,
		Workspace: "default",
		Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY},
	})
	require.NoError(t, err)
	settings, err = s.GetMCPSettings(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, settings.GetCapability(), "a saved row is read as saved")
}

func TestMCPMode(t *testing.T) {
	t.Parallel()
	limit := func(mode storepb.MCPSetting_Capability) *storepb.MCPSetting_ProjectLimit {
		return &storepb.MCPSetting_ProjectLimit{Capability: mode, Projects: []string{"a"}}
	}
	rows := func(allowed ...storepb.MCPSetting_Customized_Row) *storepb.MCPSetting_Customized {
		return &storepb.MCPSetting_Customized{AllowedRows: allowed}
	}
	cases := []struct {
		name    string
		setting *storepb.MCPSetting
		mode    storepb.MCPSetting_Capability
		limited bool
	}{
		{"no row reads as stored", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, storepb.MCPSetting_READ_WRITE, false},
		{"a limit holds the mode", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED, ProjectLimit: limit(storepb.MCPSetting_READ_ONLY)}, storepb.MCPSetting_READ_ONLY, true},
		{"a limit without its marker is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE, ProjectLimit: limit(storepb.MCPSetting_READ_ONLY)}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, false},
		{"a marker without a limit is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, true},
		{"a limit without a mode is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED, ProjectLimit: limit(storepb.MCPSetting_CAPABILITY_UNSPECIFIED)}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, true},
		{"customized with a list", &storepb.MCPSetting{Capability: storepb.MCPSetting_CUSTOMIZED, Customized: rows(storepb.MCPSetting_Customized_READ_WORKSPACE)}, storepb.MCPSetting_CUSTOMIZED, false},
		{"customized under a limit", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED, ProjectLimit: limit(storepb.MCPSetting_CUSTOMIZED), Customized: rows(storepb.MCPSetting_Customized_READ_WORKSPACE)}, storepb.MCPSetting_CUSTOMIZED, true},
		{"customized without a list is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_CUSTOMIZED}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, false},
		{"customized with an empty list is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_CUSTOMIZED, Customized: rows()}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, false},
		{"customized under a limit without a list is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED, ProjectLimit: limit(storepb.MCPSetting_CUSTOMIZED)}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, true},
		{"a list kept under another mode changes nothing", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY, Customized: rows(storepb.MCPSetting_Customized_RUN_DML_DDL)}, storepb.MCPSetting_READ_ONLY, false},
		{"a nested marker is not served", &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED, ProjectLimit: limit(storepb.MCPSetting_PROJECT_LIMITED)}, storepb.MCPSetting_CAPABILITY_UNSPECIFIED, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.mode, store.MCPMode(tc.setting))
			_, limited := store.MCPAllowedProjects(tc.setting)
			require.Equal(t, tc.limited, limited)
		})
	}
}

// TestMCPCustomizedRowsFromStorage reads rows as the database holds them, since a
// newer release may have written a mode or a row this one does not know.
func TestMCPCustomizedRowsFromStorage(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store
	for _, tc := range []struct {
		name, value string
		mode        storepb.MCPSetting_Capability
		rows        []storepb.MCPSetting_Customized_Row
	}{
		{"known rows", `{"capability":"CUSTOMIZED","customized":{"allowedRows":["READ_WORKSPACE","PROPOSE_CHANGES"]}}`,
			storepb.MCPSetting_CUSTOMIZED, []storepb.MCPSetting_Customized_Row{storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_PROPOSE_CHANGES}},
		{"a row from a newer release", `{"capability":"CUSTOMIZED","customized":{"allowedRows":["READ_WORKSPACE","ADDED_LATER",999,"ROW_UNSPECIFIED"]}}`,
			storepb.MCPSetting_CUSTOMIZED, []storepb.MCPSetting_Customized_Row{storepb.MCPSetting_Customized_READ_WORKSPACE}},
		{"only rows from a newer release", `{"capability":"CUSTOMIZED","customized":{"allowedRows":["ADDED_LATER",999]}}`,
			storepb.MCPSetting_CAPABILITY_UNSPECIFIED, nil},
		{"a mode from a newer release", `{"capability":"ADDED_LATER","customized":{"allowedRows":["READ_WORKSPACE"]}}`,
			storepb.MCPSetting_CAPABILITY_UNSPECIFIED, []storepb.MCPSetting_Customized_Row{storepb.MCPSetting_Customized_READ_WORKSPACE}},
		{"a mode from a newer release under a limit", `{"capability":"PROJECT_LIMITED","projectLimit":{"capability":"ADDED_LATER","projects":["a"]}}`,
			storepb.MCPSetting_CAPABILITY_UNSPECIFIED, nil},
	} {
		_, err := s.GetDB().ExecContext(ctx, `
			INSERT INTO setting (workspace, name, value) VALUES ('default', 'MCP', $1)
			ON CONFLICT (workspace, name) DO UPDATE SET value = EXCLUDED.value`, tc.value)
		require.NoError(t, err, tc.name)
		settings, err := s.GetMCPSettings(ctx, "default")
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.mode, store.MCPMode(settings), tc.name)
		require.Equal(t, tc.rows, store.MCPCustomizedRows(settings), tc.name)
	}
}

func TestSaveMCPSettingReadsProjectsUnderTheLock(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('active', 'default', 'Active');
		INSERT INTO workspace (resource_id) VALUES ('other');
	`)
	ctx, s := fixture.ctx, fixture.store
	_, err := s.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_MCP, Workspace: "other",
		Value: &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED},
	})
	require.NoError(t, err)

	var gotCurrent *storepb.MCPSetting
	var gotActive map[string]bool
	_, err = s.SaveMCPSetting(ctx, "default", []string{"active", "project-a", "missing"}, func(current *storepb.MCPSetting, _ bool, active map[string]bool) (*storepb.MCPSetting, error) {
		gotCurrent, gotActive = current, active
		return store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, []string{"active"}, true), nil
	})
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_WRITE, gotCurrent.GetCapability(), "no row starts from Read-write with all projects")
	require.Equal(t, map[string]bool{"active": true}, gotActive, "archived and missing projects are not active")

	settings, err := s.GetMCPSettings(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, store.MCPMode(settings))
	projects, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, []string{"active"}, projects)

	other, err := s.GetMCPSettings(ctx, "other")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_DISABLED, store.MCPMode(other), "another workspace's row is not written")
}

func TestPurgingAProjectRemovesItFromTheMCPList(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `INSERT INTO workspace (resource_id) VALUES ('other');`)
	ctx, s := fixture.ctx, fixture.store
	rows := []storepb.MCPSetting_Customized_Row{storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_PROPOSE_CHANGES}
	// Both workspaces' rows have the key name MCP and list the same ID.
	for _, workspace := range []string{"default", "other"} {
		value := store.NewMCPSetting(storepb.MCPSetting_CUSTOMIZED, []string{workspace, "project-a"}, true)
		value.Customized = &storepb.MCPSetting_Customized{AllowedRows: rows}
		_, err := s.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_MCP, Workspace: workspace, Value: value})
		require.NoError(t, err)
	}

	require.NoError(t, s.DeleteProjects(ctx, "default", "project-a"))
	other, err := s.GetMCPSettings(ctx, "other")
	require.NoError(t, err)
	otherProjects, _ := store.MCPAllowedProjects(other)
	require.Equal(t, []string{"other", "project-a"}, otherProjects, "another workspace's list is not pruned")
	settings, err := s.GetMCPSettings(ctx, "default")
	require.NoError(t, err)
	projects, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, []string{"default"}, projects, "a project that reuses the purged ID starts excluded")
	require.Equal(t, storepb.MCPSetting_CUSTOMIZED, store.MCPMode(settings))
	require.Equal(t, rows, store.MCPCustomizedRows(settings))
}

func TestInstancesHoldingDatabaseOutside(t *testing.T) {
	t.Parallel()
	// Both instances hold a database named "orders", in different projects:
	// db's key is (instance, name), so the query must not match across them.
	fixture := newStorePostgresFixture(t, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('allowed', 'default', 'Allowed'), ('excluded', 'default', 'Excluded');
		INSERT INTO instance (resource_id, workspace) VALUES ('one', 'default'), ('two', 'default'), ('three', 'default');
		INSERT INTO db (instance, name, project) VALUES
			('one', 'orders', 'allowed'),
			('two', 'orders', 'excluded'),
			('three', 'orders', 'allowed'),
			('three', 'payroll', 'excluded');
		UPDATE db SET deleted = TRUE WHERE instance = 'three' AND name = 'payroll';
	`)
	ctx, s := fixture.ctx, fixture.store
	allowed := []string{"allowed"}

	shared, err := s.InstancesHoldingDatabaseOutside(ctx, "default", []string{"one", "two", "three", "gone"}, allowed)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"two": true, "three": true}, shared,
		"the same database name on another instance does not count; a deleted database may still exist on the server")

	shared, err = s.InstancesHoldingDatabaseOutside(ctx, "default", []string{"one"}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"one": true}, shared, "with no project allowed, every database is outside")

	shared, err = s.InstancesHoldingDatabaseOutside(ctx, "other", []string{"two"}, allowed)
	require.NoError(t, err)
	require.Empty(t, shared, "another workspace's instance is not read")

	shared, err = s.InstancesHoldingDatabaseOutside(ctx, "default", nil, allowed)
	require.NoError(t, err)
	require.Empty(t, shared)
}

// limitedMCPSetting seeds a Read-write setting that lists default and project-a.
func limitedMCPSetting(t *testing.T, fixture *storePostgresFixture) {
	t.Helper()
	_, err := fixture.store.UpsertSetting(fixture.ctx, &store.SettingMessage{
		Name: storepb.SettingName_MCP, Workspace: "default",
		Value: store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"default", "project-a"}, true),
	})
	require.NoError(t, err)
}

// saveMCPMode saves mode and keeps whatever list it finds under the lock.
func saveMCPMode(fixture *storePostgresFixture, mode storepb.MCPSetting_Capability, holding func()) error {
	_, err := fixture.store.SaveMCPSetting(fixture.ctx, "default", nil, func(current *storepb.MCPSetting, _ bool, _ map[string]bool) (*storepb.MCPSetting, error) {
		holding()
		projects, limited := store.MCPAllowedProjects(current)
		return store.NewMCPSetting(mode, projects, limited), nil
	})
	return err
}

func waitForBlockedBackends(t *testing.T, fixture *storePostgresFixture, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var blocked int
		err := fixture.db.QueryRowContext(fixture.ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&blocked)
		return err == nil && blocked >= n
	}, maintenanceLockWait, 10*time.Millisecond)
}

func requireMCPSetting(t *testing.T, fixture *storePostgresFixture, mode storepb.MCPSetting_Capability, projects []string) {
	t.Helper()
	settings, err := fixture.store.GetMCPSettings(fixture.ctx, "default")
	require.NoError(t, err)
	require.Equal(t, mode, store.MCPMode(settings))
	got, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, projects, got)
}

func TestPurgeWaitingBehindAnMCPSaveStillPrunes(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	limitedMCPSetting(t, fixture)

	holding, release := make(chan struct{}), make(chan struct{})
	saved := make(chan error, 1)
	go func() {
		saved <- saveMCPMode(fixture, storepb.MCPSetting_READ_ONLY, func() { close(holding); <-release })
	}()
	<-holding
	purged := make(chan error, 1)
	go func() { purged <- fixture.store.DeleteProjects(fixture.ctx, "default", "project-a") }()
	waitForBlockedBackends(t, fixture, 1)
	close(release)
	require.NoError(t, <-saved)
	require.NoError(t, <-purged)

	requireMCPSetting(t, fixture, storepb.MCPSetting_READ_ONLY, []string{"default"})
}

func TestMCPSaveWaitingBehindAPurgeReadsThePrunedList(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	limitedMCPSetting(t, fixture)

	// A row lock queues its waiters in order, so the purge takes the row first.
	conn, err := fixture.db.Conn(fixture.ctx)
	require.NoError(t, err)
	defer conn.Close()
	tx, err := conn.BeginTx(fixture.ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(fixture.ctx, `SELECT 1 FROM setting WHERE workspace = 'default' AND name = 'MCP' FOR UPDATE`)
	require.NoError(t, err)
	purged := make(chan error, 1)
	go func() { purged <- fixture.store.DeleteProjects(fixture.ctx, "default", "project-a") }()
	waitForBlockedBackends(t, fixture, 1)
	saved := make(chan error, 1)
	go func() { saved <- saveMCPMode(fixture, storepb.MCPSetting_READ_ONLY, func() {}) }()
	waitForBlockedBackends(t, fixture, 2)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-purged)
	require.NoError(t, <-saved)

	requireMCPSetting(t, fixture, storepb.MCPSetting_READ_ONLY, []string{"default"})
}

func TestMCPSavesOfDifferentFieldsBothLand(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `INSERT INTO project (resource_id, workspace, name) VALUES ('beta', 'default', 'Beta');`)
	limitedMCPSetting(t, fixture)

	holding, release := make(chan struct{}), make(chan struct{})
	modeSaved := make(chan error, 1)
	go func() {
		modeSaved <- saveMCPMode(fixture, storepb.MCPSetting_DISABLED, func() { close(holding); <-release })
	}()
	<-holding
	listSaved := make(chan error, 1)
	go func() {
		_, err := fixture.store.SaveMCPSetting(fixture.ctx, "default", []string{"beta"}, func(current *storepb.MCPSetting, _ bool, _ map[string]bool) (*storepb.MCPSetting, error) {
			return store.NewMCPSetting(store.MCPMode(current), []string{"default", "beta"}, true), nil
		})
		listSaved <- err
	}()
	waitForBlockedBackends(t, fixture, 1)
	close(release)
	require.NoError(t, <-modeSaved)
	require.NoError(t, <-listSaved)

	requireMCPSetting(t, fixture, storepb.MCPSetting_DISABLED, []string{"default", "beta"})
}

// TestMCPEffectCounts holds two projects with the same plan, issue and task IDs
// in one workspace, and a second workspace with the same environment.
func TestMCPEffectCounts(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store
	_, err := fixture.db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id, payload) VALUES ('mine', '{}'), ('theirs', '{}');
		INSERT INTO principal (name, email, password_hash) VALUES ('Alice', 'alice@example.com', 'x'), ('Bob', 'bob@example.com', 'x');
		INSERT INTO project (resource_id, workspace, name) VALUES ('a', 'mine', 'A'), ('b', 'mine', 'B'), ('c', 'theirs', 'C');
		INSERT INTO instance (resource_id, workspace, project, environment, deleted, metadata) VALUES
			('i', 'mine', NULL, 'prod', false, '{"engine": "POSTGRES"}'), ('own', 'mine', 'a', 'test', false, '{"engine": "POSTGRES"}'),
			('dead', 'mine', NULL, 'prod', true, '{"engine": "POSTGRES"}'), ('t', 'theirs', NULL, 'prod', false, '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project, environment, deleted) VALUES
			('i', 'd1', 'a', NULL, false), ('i', 'd2', 'b', 'test', false), ('i', 'd3', 'a', NULL, true),
			('own', 'd1', 'a', NULL, false), ('dead', 'd1', 'a', NULL, false), ('t', 'd1', 'c', 'test', false);
		INSERT INTO db_schema (instance, db_name, config) VALUES
			('i', 'd1', '{"schemas": [{"name": "s", "tables": [{"name": "t", "columns": [{"name": "c", "semanticType": "x"}]}]}]}'),
			('i', 'd2', '{}'), ('own', 'd1', '{"schemas": [{"name": "s", "tables": [{"name": "t", "columns": [{"name": "c", "classification": "1"}]}]}]}'),
			('t', 'd1', '{"schemas": [{"name": "s", "tables": [{"name": "t", "columns": [{"name": "c", "semanticType": "x"}]}]}]}');
		INSERT INTO oauth2_client (client_id, client_secret_hash, config) VALUES ('c1', 'x', '{}'), ('c2', 'x', '{}');
		INSERT INTO oauth2_refresh_token (token_hash, client_id, user_email, workspace, expires_at) VALUES
			('1', 'c1', 'alice@example.com', 'mine', now() + interval '1 day'), ('2', 'c1', 'alice@example.com', 'mine', now() + interval '1 day'),
			('3', 'c1', 'bob@example.com', 'mine', now() + interval '1 day'), ('4', 'c2', 'bob@example.com', 'mine', now() - interval '1 day'),
			('5', 'c2', 'alice@example.com', 'theirs', now() + interval '1 day');
		INSERT INTO access_grant (id, project, creator, status, expire_time) VALUES
			('1', 'a', 'alice@example.com', 'ACTIVE', now() + interval '1 day'), ('2', 'a', 'alice@example.com', 'ACTIVE', now() - interval '1 day'),
			('3', 'a', 'alice@example.com', 'PENDING', now() + interval '1 day'), ('4', 'b', 'alice@example.com', 'ACTIVE', now() + interval '1 day');
		INSERT INTO service_account (email, name, workspace, project, service_key_hash) VALUES ('bot@a', 'Bot', 'mine', 'a', 'x');
		INSERT INTO saved_query (resource_id, creator, project, name, statement) VALUES
			('q1', 'bot@a', 'a', 'q', ''), ('q2', 'bot@a', 'b', 'q', ''), ('q3', 'alice@example.com', 'c', 'q', '');`)
	require.NoError(t, err)
	for _, project := range []string{"a", "b"} {
		_, err := fixture.db.ExecContext(ctx, `
			INSERT INTO plan (project, id, creator, name, description, config)
				SELECT $1, n, 'alice@example.com', 'p', '', '{"specs": [{"changeDatabaseConfig": {"targets": ["projects/a/databaseGroups/g"]}}]}' FROM generate_series(1, 2) n`, project)
		require.NoError(t, err)
		_, err = fixture.db.ExecContext(ctx, `INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES (1, $1, 1, 'i', 'd1', 'DATABASE_MIGRATE'), (2, $1, 1, 'dead', 'd1', 'DATABASE_MIGRATE')`, project)
		require.NoError(t, err)
		_, err = fixture.db.ExecContext(ctx, `INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (1, $1, 1, 0, 'FAILED'), (2, $1, 1, 1, 'PENDING'), (3, $1, 2, 0, 'PENDING')`, project)
		require.NoError(t, err)
	}
	_, err = fixture.db.ExecContext(ctx, `
		INSERT INTO issue (id, creator, project, plan_id, name, status, type) VALUES (1, 'alice@example.com', 'a', 2, 'i', 'DONE', 'DATABASE_CHANGE'), (1, 'alice@example.com', 'b', 2, 'i', 'OPEN', 'DATABASE_CHANGE')`)
	require.NoError(t, err)

	for _, tc := range []struct {
		environments         []string
		databases, instances int
	}{{[]string{"prod"}, 1, 1}, {[]string{"prod", "test"}, 3, 2}} {
		databases, err := s.ListDatabasesInEnvironments(ctx, "mine", tc.environments)
		require.NoError(t, err)
		require.Len(t, databases, tc.databases, "%v", tc.environments)
		instances, err := s.CountInstancesInEnvironments(ctx, "mine", tc.environments)
		require.NoError(t, err)
		require.Equal(t, tc.instances, instances, "%v", tc.environments)
	}

	for _, tc := range []struct {
		name  string
		count func() (int, error)
		want  int
	}{
		{"connections", func() (int, error) { return s.CountMCPConnections(ctx, "mine") }, 2},
		{"another workspace's connections", func() (int, error) { return s.CountMCPConnections(ctx, "theirs") }, 1},
		{"active grants", func() (int, error) { return s.CountActiveAccessGrants(ctx, "a") }, 1},
		{"waiting task runs", func() (int, error) { return s.CountWaitingTaskRuns(ctx, "a") }, 1},
		{"waiting task runs of a project without any", func() (int, error) { return s.CountWaitingTaskRuns(ctx, "c") }, 0},
		{"open plans", func() (int, error) { return s.CountOpenPlansTargeting(ctx, "a", "projects/a/databaseGroups/g") }, 1},
		{"another project's open plans", func() (int, error) { return s.CountOpenPlansTargeting(ctx, "b", "projects/a/databaseGroups/g") }, 2},
		{"open plans for another target", func() (int, error) { return s.CountOpenPlansTargeting(ctx, "a", "projects/a/databaseGroups/h") }, 0},
	} {
		got, err := tc.count()
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, got, tc.name)
	}

	projects, reached, err := s.ProjectsAndInstancesInEnvironments(ctx, "mine", []string{"prod", "test"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"b"}, projects)
	require.ElementsMatch(t, []string{"instances/i", "instances/dead", "projects/a/instances/own"}, reached)
	projects, reached, err = s.ProjectsAndInstancesInEnvironments(ctx, "theirs", []string{"prod", "test"})
	require.NoError(t, err)
	require.Equal(t, []string{"c"}, projects)
	require.Equal(t, []string{"instances/t"}, reached)

	projects, err = s.ProjectsWithHistoryOnInstance(ctx, "mine", "i")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a", "b"}, projects)
	projects, err = s.ProjectsWithHistoryOnInstance(ctx, "theirs", "i")
	require.NoError(t, err)
	require.Empty(t, projects)

	projects, err = s.ProjectsChangedByPurge(ctx, "mine", []string{"a"})
	require.NoError(t, err)
	require.Contains(t, projects, "b", "it owns a saved query made by an account of the purged project")
	require.NotContains(t, projects, "c")

	databases, losing, err := s.CountChangedByPurge(ctx, "mine", []string{"a"})
	require.NoError(t, err)
	require.Equal(t, [2]int{2, 1}, [2]int{databases, losing}, "an owned instance goes with its project, one of the workspace stays")
	databases, losing, err = s.CountChangedByPurge(ctx, "mine", []string{"a", "b"})
	require.NoError(t, err)
	require.Equal(t, [2]int{3, 0}, [2]int{databases, losing})

	cataloged, err := s.ListCatalogedDatabases(ctx, "mine")
	require.NoError(t, err)
	var names []string
	for _, database := range cataloged {
		names = append(names, database.InstanceID+"/"+database.DatabaseName)
	}
	require.ElementsMatch(t, []string{"i/d1", "own/d1"}, names)
}

func TestListDBSchemas(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store
	_, err := fixture.db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id, payload) VALUES ('mine', '{}'), ('theirs', '{}');
		INSERT INTO project (resource_id, workspace, name) VALUES ('a', 'mine', 'A'), ('c', 'theirs', 'C');
		INSERT INTO instance (resource_id, workspace, metadata) VALUES
			('i', 'mine', '{"engine": "POSTGRES"}'), ('j', 'mine', '{"engine": "POSTGRES"}'), ('t', 'theirs', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project) VALUES ('i', 'same', 'a'), ('i', 'only', 'a'), ('i', 'unsynced', 'a'), ('j', 'same', 'a'), ('j', 'only', 'a'), ('t', 'same', 'c');
		INSERT INTO db_schema (instance, db_name, metadata) SELECT instance, name, jsonb_build_object('name', instance || '.' || name) FROM db WHERE name != 'unsynced'`)
	require.NoError(t, err)
	// Each database shares its name with one on another instance.
	i, j, theirs := store.DatabaseKey{InstanceID: "i", DatabaseName: "only"}, store.DatabaseKey{InstanceID: "j", DatabaseName: "same"}, store.DatabaseKey{InstanceID: "t", DatabaseName: "same"}
	schemas, err := s.ListDBSchemas(ctx, "mine", []store.DatabaseKey{i, j, theirs, {InstanceID: "i", DatabaseName: "unsynced"}})
	require.NoError(t, err)
	require.Len(t, schemas, 2)
	require.Equal(t, "i.only", schemas[i].GetProto().GetName())
	require.Equal(t, "j.same", schemas[j].GetProto().GetName())
}

// Each check must see what a writer it waited for saved, in its own scope, and
// abort the write.
func TestValidateReplacedSeesTheLockedRow(t *testing.T) {
	fixture := newStorePostgresFixture(t, `
		INSERT INTO server_config (payload) VALUES ('{"authSecret": "secret"}');
		INSERT INTO workspace (resource_id) VALUES ('other');
		INSERT INTO project (resource_id, workspace, name) VALUES ('p', 'default', 'before'), ('q', 'default', 'elsewhere');
		INSERT INTO role (workspace, resource_id, name, description, permissions) VALUES ('default', 'r', 'before', '', '{}'), ('other', 'r2', 'elsewhere', '', '{}');
		INSERT INTO user_group (workspace, id, name) VALUES ('default', 'g', 'before'), ('other', 'g2', 'elsewhere');
		INSERT INTO idp (workspace, resource_id, name, domain, type, config) VALUES ('default', 's', 'before', '', 'OIDC', '{}');
		INSERT INTO review_config (id, workspace, name) VALUES ('c', 'default', 'before'), ('c2', 'other', 'elsewhere');
		INSERT INTO service_account (email, name, workspace, service_key_hash) VALUES ('a@service.bytebase.com', 'before', 'default', 'x'), ('b@service.bytebase.com', 'elsewhere', 'other', 'x');
		INSERT INTO workload_identity (email, name, workspace) VALUES ('a@workload.bytebase.com', 'before', 'default'), ('b@workload.bytebase.com', 'elsewhere', 'other');
		INSERT INTO db_group (project, resource_id, name) VALUES ('p', 'dg', 'before'), ('q', 'dg', 'elsewhere');
		INSERT INTO project_webhook (resource_id, project, payload) VALUES ('w', 'p', '{"title": "before"}'), ('w2', 'q', '{"title": "elsewhere"}');
		INSERT INTO instance (workspace, resource_id, metadata) VALUES ('default', 'i', '{"title": "before"}'), ('other', 'j', '{"title": "elsewhere"}');
		INSERT INTO db (instance, name, project, metadata) VALUES ('i', 'd', 'p', '{"release": "before"}'), ('j', 'd', 'q', '{"release": "elsewhere"}');`)
	ctx, s := fixture.ctx, fixture.store
	refused, title := errors.New("refused"), "mine"
	for _, tc := range []struct {
		table, column, scope string
		update               func(saw func(string) error) error
	}{
		{"role", "name", "workspace = 'default' AND resource_id = 'r'", func(saw func(string) error) error {
			_, err := s.UpdateRole(ctx, &store.UpdateRoleMessage{Workspace: "default", ResourceID: "r", Name: &title, ValidateReplaced: func(previous *store.RoleMessage) error { return saw(previous.Name) }})
			return err
		}},
		{"user_group", "name", "workspace = 'default' AND id = 'g'", func(saw func(string) error) error {
			_, err := s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "default", ID: "g", Title: &title, ValidateReplaced: func(previous *store.GroupMessage) error { return saw(previous.Title) }})
			return err
		}},
		{"idp", "name", "resource_id = 's'", func(saw func(string) error) error {
			_, err := s.UpdateIdentityProvider(ctx, &store.UpdateIdentityProviderMessage{ResourceID: "s", Title: &title, ValidateReplaced: func(previous *store.IdentityProviderMessage) error { return saw(previous.Title) }})
			return err
		}},
		{"review_config", "name", "id = 'c'", func(saw func(string) error) error {
			_, err := s.UpdateReviewConfig(ctx, &store.PatchReviewConfigMessage{Workspace: "default", ID: "c", Name: &title, ValidateReplaced: func(previous *store.ReviewConfigMessage) error { return saw(previous.Name) }})
			return err
		}},
		{"service_account", "name", "email = 'a@service.bytebase.com'", func(saw func(string) error) error {
			_, err := s.UpdateServiceAccount(ctx, &store.ServiceAccountMessage{Workspace: "default", Email: "a@service.bytebase.com"}, &store.UpdateServiceAccountMessage{Name: &title, ValidateReplaced: func(previous *store.ServiceAccountMessage) error { return saw(previous.Name) }})
			return err
		}},
		{"workload_identity", "name", "email = 'a@workload.bytebase.com'", func(saw func(string) error) error {
			_, err := s.UpdateWorkloadIdentity(ctx, &store.WorkloadIdentityMessage{Workspace: "default", Email: "a@workload.bytebase.com"}, &store.UpdateWorkloadIdentityMessage{Name: &title, ValidateReplaced: func(previous *store.WorkloadIdentityMessage) error { return saw(previous.Name) }})
			return err
		}},
		{"db_group", "name", "project = 'p' AND resource_id = 'dg'", func(saw func(string) error) error {
			_, err := s.UpdateDatabaseGroup(ctx, "p", "dg", &store.UpdateDatabaseGroupMessage{Title: &title, ValidateReplaced: func(previous *store.DatabaseGroupMessage) error { return saw(previous.Title) }})
			return err
		}},
		{"project", "name", "resource_id = 'p'", func(saw func(string) error) error {
			return s.UpdateProjects(ctx, &store.UpdateProjectMessage{Workspace: "default", ResourceID: "p", Title: &title, ValidateReplaced: func(previous *store.ProjectMessage) error { return saw(previous.Title) }})
		}},
		{"project_webhook", "payload.title", "resource_id = 'w'", func(saw func(string) error) error {
			_, err := s.UpdateProjectWebhook(ctx, "w", &store.UpdateProjectWebhookMessage{Payload: &storepb.ProjectWebhook{Title: title}, ValidateReplaced: func(previous *store.ProjectWebhookMessage) error { return saw(previous.Payload.GetTitle()) }})
			return err
		}},
		{"instance", "metadata.title", "resource_id = 'i'", func(saw func(string) error) error {
			id := "i"
			_, err := s.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "default", ResourceID: &id, Metadata: &storepb.Instance{Title: title}, ValidateReplaced: func(previous *store.InstanceMessage) error { return saw(previous.Metadata.GetTitle()) }})
			return err
		}},
		{"db", "metadata.release", "instance = 'i' AND name = 'd'", func(saw func(string) error) error {
			_, err := s.UpdateDatabase(ctx, &store.UpdateDatabaseMessage{InstanceID: "i", DatabaseName: "d",
				MetadataUpdates:  []func(*storepb.DatabaseMetadata){func(metadata *storepb.DatabaseMetadata) { metadata.Release = title }},
				ValidateReplaced: func(previous *store.DatabaseMessage) error { return saw(previous.Metadata.GetRelease()) },
			})
			return err
		}},
	} {
		t.Run(tc.table, func(t *testing.T) {
			column, field, isJSON := strings.Cut(tc.column, ".")
			value, set := column, column+" = 'theirs'"
			if isJSON {
				value, set = column+"->>'"+field+"'", column+` = '{"`+field+`": "theirs"}'`
			}
			theirs, err := fixture.db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer theirs.Rollback()
			_, err = theirs.ExecContext(ctx, "UPDATE "+tc.table+" SET "+set+" WHERE "+tc.scope)
			require.NoError(t, err)
			var seen string
			done := make(chan error, 1)
			answer := refused
			update := func() error {
				return tc.update(func(previous string) error {
					seen = previous
					if tc.table == "instance" || tc.table == "project" {
						// What a new row that references this one takes.
						if _, err := fixture.db.ExecContext(ctx, "SELECT 1 FROM "+tc.table+" WHERE "+tc.scope+" FOR KEY SHARE NOWAIT"); err != nil {
							return err
						}
					}
					return answer
				})
			}
			go func() { done <- update() }()
			waitForLocked(t, fixture.db, 1)
			require.NoError(t, theirs.Commit())
			require.ErrorIs(t, <-done, refused)
			require.Equal(t, "theirs", seen)
			stored := func(scope string) string {
				var stored string
				require.NoError(t, fixture.db.QueryRowContext(ctx, "SELECT string_agg("+value+", ',') FROM "+tc.table+" WHERE "+scope).Scan(&stored))
				return stored
			}
			require.Equal(t, "theirs", stored(tc.scope))

			answer = nil
			require.NoError(t, update())
			require.Equal(t, title, stored(tc.scope))
			if tc.table != "idp" {
				require.Contains(t, stored("NOT ("+tc.scope+")"), "elsewhere")
				require.NotContains(t, stored("NOT ("+tc.scope+")"), title)
			}
		})
	}
}

package store_test

import (
	"testing"
	"time"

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

	settings, err := s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_WRITE, settings.GetCapability())

	_, err = s.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_MCP,
		Workspace: "default",
		Value:     &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY},
	})
	require.NoError(t, err)
	settings, err = s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, settings.GetCapability(), "a saved row is read as saved")
}

func TestMCPMode(t *testing.T) {
	t.Parallel()
	limit := func(mode storepb.MCPSetting_Capability) *storepb.MCPSetting_ProjectLimit {
		return &storepb.MCPSetting_ProjectLimit{Capability: mode, Projects: []string{"a"}}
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

	settings, err := s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, store.MCPMode(settings))
	projects, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, []string{"active"}, projects)

	other, err := s.GetMCPSettingsUncached(ctx, "other")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_DISABLED, store.MCPMode(other), "another workspace's row is not written")
}

func TestPurgingAProjectRemovesItFromTheMCPList(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `INSERT INTO workspace (resource_id) VALUES ('other');`)
	ctx, s := fixture.ctx, fixture.store
	// Both workspaces' rows have the key name MCP and list the same ID.
	for _, workspace := range []string{"default", "other"} {
		_, err := s.UpsertSetting(ctx, &store.SettingMessage{
			Name: storepb.SettingName_MCP, Workspace: workspace,
			Value: store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{workspace, "project-a"}, true),
		})
		require.NoError(t, err)
	}

	require.NoError(t, s.DeleteProjects(ctx, "default", "project-a"))
	other, err := s.GetMCPSettingsUncached(ctx, "other")
	require.NoError(t, err)
	otherProjects, _ := store.MCPAllowedProjects(other)
	require.Equal(t, []string{"other", "project-a"}, otherProjects, "another workspace's list is not pruned")
	settings, err := s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	projects, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, []string{"default"}, projects, "a project that reuses the purged ID starts excluded")
	require.Equal(t, storepb.MCPSetting_READ_WRITE, store.MCPMode(settings))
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
	settings, err := fixture.store.GetMCPSettingsUncached(fixture.ctx, "default")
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

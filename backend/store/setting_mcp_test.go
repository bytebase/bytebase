package store_test

import (
	"testing"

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
	`)
	ctx, s := fixture.ctx, fixture.store

	var gotCurrent *storepb.MCPSetting
	var gotActive map[string]bool
	_, err := s.SaveMCPSetting(ctx, "default", []string{"active", "project-a", "missing"}, func(current *storepb.MCPSetting, active map[string]bool) (*storepb.MCPSetting, error) {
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
}

func TestPurgingAProjectRemovesItFromTheMCPList(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store
	_, err := s.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_MCP, Workspace: "default",
		Value: store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"default", "project-a"}, true),
	})
	require.NoError(t, err)

	require.NoError(t, s.DeleteProjects(ctx, "default", "project-a"))
	settings, err := s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	projects, limited := store.MCPAllowedProjects(settings)
	require.True(t, limited)
	require.Equal(t, []string{"default"}, projects, "a project that reuses the purged ID starts excluded")
	require.Equal(t, storepb.MCPSetting_READ_WRITE, store.MCPMode(settings))
}

func TestInstanceHoldsDatabaseOutside(t *testing.T) {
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

	shared, err := s.InstanceHoldsDatabaseOutside(ctx, "default", "one", allowed)
	require.NoError(t, err)
	require.False(t, shared, "the same database name on another instance does not count")

	shared, err = s.InstanceHoldsDatabaseOutside(ctx, "default", "two", allowed)
	require.NoError(t, err)
	require.True(t, shared)

	shared, err = s.InstanceHoldsDatabaseOutside(ctx, "default", "three", allowed)
	require.NoError(t, err)
	require.True(t, shared, "a deleted database may still exist on the server")

	shared, err = s.InstanceHoldsDatabaseOutside(ctx, "other", "two", allowed)
	require.NoError(t, err)
	require.False(t, shared, "another workspace's instance is not read")
}

// A purge and a save that keeps the list race for the setting row. Whichever
// commits first, the purged project ends up out of the list.
func TestPurgeAndMCPSaveRaceKeepsThePurgedProjectOut(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, s := fixture.ctx, fixture.store
	_, err := s.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_MCP, Workspace: "default",
		Value: store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"default", "project-a"}, true),
	})
	require.NoError(t, err)

	errs := make(chan error, 2)
	go func() { errs <- s.DeleteProjects(ctx, "default", "project-a") }()
	go func() {
		_, err := s.SaveMCPSetting(ctx, "default", nil, func(current *storepb.MCPSetting, _ map[string]bool) (*storepb.MCPSetting, error) {
			projects, limited := store.MCPAllowedProjects(current)
			return store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, projects, limited), nil
		})
		errs <- err
	}()
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)

	settings, err := s.GetMCPSettingsUncached(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, storepb.MCPSetting_READ_ONLY, store.MCPMode(settings))
	projects, _ := store.MCPAllowedProjects(settings)
	require.Equal(t, []string{"default"}, projects)
}

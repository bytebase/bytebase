package dbfactory

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

func TestMain(m *testing.M) { testcontainer.Main(m) }

func TestStoredExternalSecret(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	factory := New(stores, licenses)
	for _, id := range []string{"cloud", "legacy"} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: id}, "admin@example.com")
		require.NoError(t, err)
	}
	_, err = stores.UpsertSubscription(ctx, "legacy", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_ENTERPRISE, Status: storepb.SubscriptionPayload_ACTIVE,
	})
	require.NoError(t, err)
	// An unsupported provider makes any attempt at external resolution observable without network access.
	source := &storepb.DataSource{
		Type:           storepb.DataSourceType_ADMIN,
		Password:       "local",
		ExternalSecret: &storepb.DataSourceExternalSecret{},
	}
	instance := &store.InstanceMessage{
		Workspace: "cloud",
		Metadata:  &storepb.Instance{DataSources: []*storepb.DataSource{source}},
	}
	var opened []string
	factory.OpenDriver = func(_ context.Context, _ storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
		opened = append(opened, config.Password)
		return nil, nil
	}
	_, err = factory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.ErrorContains(t, err, "external secrets are unavailable")
	_, err = factory.GetGhostAdminDataSource(ctx, instance)
	require.ErrorContains(t, err, "external secrets are unavailable")
	require.NotNil(t, source.ExternalSecret)
	require.Equal(t, "local", source.Password)

	instance.Workspace = "missing"
	_, err = factory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.Equal(t, enterprise.ErrPolicyUnavailable, err)
	_, err = factory.GetGhostAdminDataSource(ctx, instance)
	require.Equal(t, enterprise.ErrPolicyUnavailable, err)
	require.Empty(t, opened)

	instance.Workspace = "legacy"
	_, err = factory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.ErrorContains(t, err, "external secrets are unavailable")
	_, err = factory.GetGhostAdminDataSource(ctx, instance)
	require.ErrorContains(t, err, "external secrets are unavailable")
	require.Empty(t, opened)

	_, localStore, _ := testcontainer.NewMetadataDB(t)
	selfHosted, err := enterprise.NewLicenseService(common.ReleaseModeProd, localStore, false, "")
	require.NoError(t, err)
	_, err = localStore.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: instance.Workspace}, "admin@example.com")
	require.NoError(t, err)
	local := New(localStore, selfHosted)
	local.OpenDriver = factory.OpenDriver
	_, err = local.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.NoError(t, err)
	require.Equal(t, []string{"local"}, opened)
	_, err = local.GetGhostAdminDataSource(ctx, instance)
	require.ErrorContains(t, err, "unsupported secret type")

	instance.Workspace = "cloud"
	source.ExternalSecret = nil
	_, err = factory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.NoError(t, err)
	require.Equal(t, []string{"local", "local"}, opened)
	resolved, err := factory.GetGhostAdminDataSource(ctx, instance)
	require.NoError(t, err)
	require.Equal(t, "local", resolved.Password)
}

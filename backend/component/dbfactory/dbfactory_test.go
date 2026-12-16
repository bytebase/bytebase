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
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	factory := New(stores, licenses)
	for id, version := range map[string]storepb.WorkspacePayload_PricingVersion{
		"cloud":  storepb.WorkspacePayload_CLOUD,
		"legacy": storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
	} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
			ResourceID: id,
			Payload:    &storepb.WorkspacePayload{PricingVersion: version},
		}, "admin@example.com")
		require.NoError(t, err)
	}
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
	require.ErrorIs(t, err, enterprise.ErrPolicyUnavailable)
	_, err = factory.GetGhostAdminDataSource(ctx, instance)
	require.ErrorIs(t, err, enterprise.ErrPolicyUnavailable)
	require.Empty(t, opened)

	instance.Workspace = "legacy"
	_, err = factory.GetAdminDatabaseDriver(ctx, instance, nil, db.ConnectionContext{})
	require.NoError(t, err)
	require.Equal(t, []string{"local"}, opened)
	_, err = factory.GetGhostAdminDataSource(ctx, instance)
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

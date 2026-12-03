package drivers

import (
	"context"
	"testing"

	"cloud.google.com/go/cloudsqlconn"
	odriver "github.com/bytebase/omni/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestCloudSQLDialOptions(t *testing.T) {
	tests := []struct {
		name    string
		ipType  storepb.DataSource_CloudSQLIPType
		wantLen int
	}{
		{"unspecified defaults to public", storepb.DataSource_CLOUD_SQL_IP_TYPE_UNSPECIFIED, 0},
		{"public", storepb.DataSource_PUBLIC, 0},
		{"private", storepb.DataSource_PRIVATE, 1},
		{"psc", storepb.DataSource_PSC, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cloudSQLDialOptions(&storepb.DataSource{CloudSqlIpType: tc.ipType}); len(got) != tc.wantLen {
				t.Errorf("cloudSQLDialOptions(%v) = %d options, want %d", tc.ipType, len(got), tc.wantLen)
			}
		})
	}
}

const pgCloudSQLTestInstance = "example-project:us-central1:example-instance"

// pgCloudSQLIAMConnectionConfig returns a Google Cloud SQL IAM data source that
// cloudsqlconn accepts offline. The credential is an authorized_user document so
// that building the connector needs neither a key nor a network round trip; it
// is never good enough to dial with.
func pgCloudSQLIAMConnectionConfig(instance string) db.ConnectionConfig {
	return db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Type:               storepb.DataSourceType_ADMIN,
			Host:               instance,
			Username:           "bytebase@example-project.iam",
			AuthenticationType: storepb.DataSource_GOOGLE_CLOUD_SQL_IAM,
			IamExtension: &storepb.DataSource_GcpCredential{
				GcpCredential: &storepb.DataSource_GCPCredential{
					Content: `{"type":"authorized_user","client_id":"not-a-real-client","client_secret":"not-a-real-secret","refresh_token":"not-a-real-token"}`,
				},
			},
		},
		ConnectionContext: db.ConnectionContext{DatabaseName: "postgres"},
	}
}

// The dialer is held only by the adapter's closers and by the pg driver's
// Config.Dial, so a closed dialer shows as the pg driver's dial failing with
// cloudsqlconn.ErrDialerClosed while its own pool is still open.
func TestPGCloudSQLIAMDialerClosesWithDriver(t *testing.T) {
	ctx := context.Background()
	config := pgCloudSQLIAMConnectionConfig(pgCloudSQLTestInstance)

	opened, err := newDriver(specs[storepb.Engine_POSTGRES]).Open(ctx, storepb.Engine_POSTGRES, config)
	require.NoError(t, err)
	require.NoError(t, opened.Close(ctx))

	d := newDriver(specs[storepb.Engine_POSTGRES])
	impl := openPG(t, d, config)
	t.Cleanup(func() { _ = impl.Close() })
	require.NoError(t, d.Close(ctx))

	// The connector keeps refreshing its ephemeral certificate until it is
	// closed, so a driver that leaves it open leaks it for the life of the
	// process, once per connection opened.
	require.ErrorIs(t, impl.Ping(ctx), cloudsqlconn.ErrDialerClosed)
}

func TestPGCloudSQLIAMDialerClosesWhenOpenFails(t *testing.T) {
	ctx := context.Background()

	config := pgCloudSQLIAMConnectionConfig(pgCloudSQLTestInstance)
	// pgx refuses a port it cannot parse, so this fails Open after the connector
	// has been built.
	config.DataSource.ExtraConnectionParameters = map[string]string{"port": "not-a-port"}
	_, err := newDriver(specs[storepb.Engine_POSTGRES]).Open(ctx, storepb.Engine_POSTGRES, config)
	require.Error(t, err)

	// A driver whose Open fails is discarded without a Close, so Open has to
	// close the connector itself. A failure after the spec built the connector
	// is forced here, keeping the pg driver to observe the dialer through.
	var impl odriver.Driver
	failing := specs[storepb.Engine_POSTGRES]
	failing.config = []step{func(o *opening) error {
		impl = openPG(t, o.d, o.config)
		return errors.New("open failed after the connector was built")
	}}
	_, err = newDriver(failing).Open(ctx, storepb.Engine_POSTGRES, pgCloudSQLIAMConnectionConfig(pgCloudSQLTestInstance))
	require.Error(t, err)
	t.Cleanup(func() { _ = impl.Close() })
	require.ErrorIs(t, impl.Ping(ctx), cloudsqlconn.ErrDialerClosed)
}

func openPG(t *testing.T, d *Driver, config db.ConnectionConfig) odriver.Driver {
	t.Helper()
	cfg, err := specs[storepb.Engine_POSTGRES].mapConfig(context.Background(), d, config)
	require.NoError(t, err)
	require.Empty(t, cfg.Host+cfg.Port, "the connector names the instance")
	require.Nil(t, cfg.TLS, "the connector provides the TLS")
	impl, err := pgdriver.Engine.Open(context.Background(), cfg)
	require.NoError(t, err)
	return impl
}

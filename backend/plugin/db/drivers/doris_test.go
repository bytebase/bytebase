package drivers

import (
	"context"
	"testing"

	dorisdriver "github.com/bytebase/omni/doris/driver"
	omnidriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	starrocksdriver "github.com/bytebase/omni/starrocks/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// TestMySQLForkOpen pins the analytical forks' connection mapping: each engine's
// own driver, none of the data source's extra parameters (the driver would
// refuse this one), and the resolved TLS material handed to every dial as one
// config.
func TestMySQLForkOpen(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		spec spec
		want omnidriver.Driver
	}{
		{dorisSpec, (*dorisdriver.Driver)(nil)},
		{starrocksSpec, (*starrocksdriver.Driver)(nil)},
	} {
		opened, err := newDriver(tc.spec).Open(ctx, storepb.Engine_DORIS, db.ConnectionConfig{
			DataSource: &storepb.DataSource{
				Host:                      "doris.example.com",
				Port:                      "9030",
				Username:                  "bytebase",
				ExtraConnectionParameters: map[string]string{"allowAllFiles": "true"},
			},
		})
		require.NoError(t, err)
		require.IsType(t, tc.want, opened.(*Driver).Driver)
		require.NoError(t, opened.Close(ctx))
	}

	cfg, err := util.MySQLFamilyDriverConfig(db.ConnectionConfig{DataSource: &storepb.DataSource{
		Host:                 "doris.example.com",
		UseSsl:               true,
		VerifyTlsCertificate: true,
		SslCa:                testDorisCACertificate,
	}}, &util.OmniAdapter{})
	require.NoError(t, err)
	fromFirst, err := cfg.TLS("doris.example.com")
	require.NoError(t, err)
	fromSecond, err := cfg.TLS("another.example.com")
	require.NoError(t, err)
	require.Same(t, fromFirst, fromSecond)
	require.NotNil(t, fromFirst.VerifyPeerCertificate)
}

type notFoundSyncDriver struct{ fakeDriver }

func (*notFoundSyncDriver) SyncInstance(context.Context) (*omnidriver.Instance, error) {
	return &omnidriver.Instance{}, nil
}

func (*notFoundSyncDriver) SyncDatabase(context.Context) (*metadatapb.DatabaseSchemaMetadata, error) {
	return nil, omnidriver.ErrNotFound
}

func TestMySQLForkAdapter(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSession{results: []*omnidriver.Result{{Statement: "SELECT 1", Plan: &omnidriver.Plan{Format: "TEXT"}}}}
	fake := &notFoundSyncDriver{fakeDriver{sessions: []*fakeSession{sess}}}
	d := &Driver{spec: dorisSpec, OmniAdapter: util.OmniAdapter{Driver: fake, NotFoundResource: dorisSpec.adapter.NotFoundResource, DatabaseName: "analytics"}}

	// Only an explain request's results carry the driver's plan.
	res, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{Limit: 5, MaskingEnabled: true, MaximumSQLResultSize: 1024})
	require.NoError(t, err)
	require.Equal(t, omnidriver.QueryOptions{Limit: 5, MaxResultBytes: 1024, MaskingEnabled: true}, sess.opts)
	require.Nil(t, res[0].QueryPlan)
	res, err = d.QueryConn(ctx, "SELECT 1", db.QueryContext{Explain: true, MaximumSQLResultSize: 1024})
	require.NoError(t, err)
	require.Equal(t, v1pb.QueryOption_TEXT, res[0].GetQueryPlan().GetFormat())

	// The isolation directive is read and its level ignored.
	_, err = d.Execute(ctx, "-- txn-mode=off\n-- txn-isolation=serializable\nINSERT INTO t VALUES (1)", db.ExecuteOptions{CreateDatabase: true, MaximumRetries: 2})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1)", fake.execScript)
	require.Equal(t, omnidriver.AutoCommit, fake.execOpts.Transaction)
	require.Empty(t, fake.execOpts.Isolation)
	require.True(t, fake.execOpts.CreateDatabase)
	require.Equal(t, 2, fake.execOpts.MaxRetries)

	_, err = d.SyncDBSchema(ctx)
	require.Equal(t, common.NotFound, common.ErrorCode(err))
	require.ErrorContains(t, err, `database "analytics" not found`)
}

// testDorisCACertificate is a self-signed certificate's PEM, used only to build a
// verifying TLS config.
const testDorisCACertificate = `-----BEGIN CERTIFICATE-----
MIIBpzCCAUygAwIBAgIUfJ2rDKzqCP9t+bWDuGZj04cN/5QwCgYIKoZIzj0EAwIw
FDESMBAGA1UEAwwJbG9jYWxob3N0MB4XDTI2MTExODA0MDczMFoXDTM2MTExNTA0
MDczMFowFDESMBAGA1UEAwwJbG9jYWxob3N0MFkwEwYHKoZIzj0CAQYIKoZIzj0D
AQcDQgAERLQGtvJGM2Mto0fIgDaQwQFlOSksNdpx0c1H9Y+bY/qf6LanLrjFZt9f
e+51wPk+WP29FWBmI8wd2SOUUQ0gVqN8MHowHQYDVR0OBBYEFG8EK3nhHsi9TYt9
aYus2uKvYPzWMB8GA1UdIwQYMBaAFG8EK3nhHsi9TYt9aYus2uKvYPzWMA8GA1Ud
EwEB/wQFMAMBAf8wJwYDVR0RBCAwHoIJbG9jYWxob3N0ghFkb3Jpcy5leGFtcGxl
LmNvbTAKBggqhkjOPQQDAgNJADBGAiEAw0gLqM7TOqf0j0p7tjhsH1UKCceIVCQY
/BQBsf/k7fgCIQDKZ/on64l/759Dj5nDzziQ2LjnT/6ScLS7W65WXAUv5Q==
-----END CERTIFICATE-----`

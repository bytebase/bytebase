package drivers

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"testing"
	"time"

	"cloud.google.com/go/cloudsqlconn"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// setHermeticAWSEnv pins credentials and points STS at an unroutable local
// endpoint, so that no AWS file or endpoint is read and an attempted AssumeRole
// fails fast.
func setHermeticAWSEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not-a-real-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_ENDPOINT_URL_STS", "http://127.0.0.1:1")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	// A set AWS_PROFILE makes the SDK load that profile strictly, and the files
	// below have none.
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/credentials")
}

// TestRDSIAM pins the RDS IAM login: a token in place of the password, pgx's
// own TLS negotiation for PostgreSQL, and TLS always on for MySQL, verified
// against the operator's CA.
func TestRDSIAM(t *testing.T) {
	setHermeticAWSEnv(t)
	pki := newTestPKI(t, "db.example.com")
	config := testConnection()
	ds := config.DataSource
	ds.Region, ds.AuthenticationType, ds.SslCa = "us-east-1", storepb.DataSource_AWS_RDS_IAM, pki.ca

	cfg, err := mapConfig(t, storepb.Engine_POSTGRES, config)
	require.NoError(t, err)
	require.Contains(t, cfg.Password, "X-Amz-Signature")
	require.Nil(t, cfg.TLS)

	cfg, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.NoError(t, err)
	require.Contains(t, cfg.Password, "X-Amz-Signature")
	require.Equal(t, map[string]string{"k": "v", "allowCleartextPasswords": "true"}, cfg.Params)
	tlsConfig, err := cfg.TLS("db.example.com")
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify)
	require.Nil(t, tlsConfig.VerifyPeerCertificate)

	ds.VerifyTlsCertificate = true
	cfg, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.NoError(t, err)
	tlsConfig, err = cfg.TLS("db.example.com")
	require.NoError(t, err)
	require.NoError(t, tlsConfig.VerifyPeerCertificate([][]byte{pki.server["db.example.com"].Certificate[0]}, nil))

	// A CA that does not parse is an error rather than a silent fallback to the
	// downloaded bundle.
	ds.SslCa = "not a certificate"
	_, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.ErrorContains(t, err, "failed to parse ssl_ca certificates")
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

	opened, err := newDriver(pgSpec).Open(ctx, storepb.Engine_POSTGRES, config)
	require.NoError(t, err)
	require.NoError(t, opened.Close(ctx))

	d := newDriver(pgSpec)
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
	_, err := newDriver(pgSpec).Open(ctx, storepb.Engine_POSTGRES, config)
	require.Error(t, err)

	// A driver whose Open fails is discarded without a Close, so Open has to
	// close the connector itself. A failure after the spec built the connector
	// is forced here, keeping the pg driver to observe the dialer through.
	var impl odriver.Driver
	failing := pgSpec
	failing.config = func(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
		impl = openPG(t, d, config)
		return odriver.Config{}, errors.New("open failed after the connector was built")
	}
	_, err = newDriver(failing).Open(ctx, storepb.Engine_POSTGRES, pgCloudSQLIAMConnectionConfig(pgCloudSQLTestInstance))
	require.Error(t, err)
	t.Cleanup(func() { _ = impl.Close() })
	require.ErrorIs(t, impl.Ping(ctx), cloudsqlconn.ErrDialerClosed)
}

func openPG(t *testing.T, d *Driver, config db.ConnectionConfig) odriver.Driver {
	t.Helper()
	cfg, err := pgConfig(context.Background(), d, config)
	require.NoError(t, err)
	require.Empty(t, cfg.Host+cfg.Port, "the connector names the instance")
	require.Nil(t, cfg.TLS, "the connector provides the TLS")
	impl, err := pgSpec.open(context.Background(), cfg, config)
	require.NoError(t, err)
	return impl
}

func TestPGQueryAttachesTheServersErrorFields(t *testing.T) {
	session := &fakeSession{results: []*odriver.Result{
		{Err: &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: `relation "missing" does not exist`, Position: 15}},
		{Err: errors.New("connection lost")},
	}}
	results, err := fakeOmni(pgSpec, &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "SELECT * FROM missing", db.QueryContext{})
	require.NoError(t, err)
	require.Equal(t, "42P01", results[0].GetPostgresError().GetCode())
	require.Equal(t, int32(15), results[0].GetPostgresError().GetPosition())
	require.Nil(t, results[1].DetailedError)
}

func TestPGSyncInstanceSkipsNeonPostgresDatabase(t *testing.T) {
	t.Parallel()
	pgContainer := testcontainer.SharedPgContainer(t)
	dbName, _ := testcontainer.NewPgDatabase(t)
	ctx := context.Background()
	databases := func(vendor storepb.Vendor) []string {
		driver, err := newDriver(pgSpec).Open(ctx, storepb.Engine_POSTGRES, db.ConnectionConfig{
			DataSource:        &storepb.DataSource{Host: pgContainer.GetHost(), Port: pgContainer.GetPort(), Username: "postgres"},
			Password:          "root-password",
			ConnectionContext: db.ConnectionContext{DatabaseName: dbName, Vendor: vendor},
		})
		require.NoError(t, err)
		defer func() { _ = driver.Close(ctx) }()
		meta, err := driver.SyncInstance(ctx)
		require.NoError(t, err)
		var names []string
		for _, database := range meta.Databases {
			names = append(names, database.Name)
		}
		return names
	}

	require.Contains(t, databases(storepb.Vendor_VENDOR_UNSPECIFIED), "postgres")
	neon := databases(storepb.Vendor_NEON)
	require.NotContains(t, neon, "postgres")
	require.Contains(t, neon, dbName)
}

type dumpingPGDriver struct {
	fakeDriver
	dumpedMeta *metadatapb.DatabaseSchemaMetadata
}

func (d *dumpingPGDriver) Dump(_ context.Context, w io.Writer, meta *metadatapb.DatabaseSchemaMetadata) error {
	d.dumpedMeta = meta
	_, err := io.WriteString(w, "dumped")
	return err
}

func TestPGDumpOmitsBackupSchema(t *testing.T) {
	backupSchema := common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)
	stub := &dumpingPGDriver{}
	driver := fakeOmni(pgSpec, stub)

	input := &metadatapb.DatabaseSchemaMetadata{
		Name: "appdb",
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "public"},
			{Name: backupSchema},
		},
	}
	var buf bytes.Buffer
	require.NoError(t, driver.Dump(context.Background(), &buf, input))
	require.Len(t, stub.dumpedMeta.Schemas, 1)
	require.Equal(t, "public", stub.dumpedMeta.Schemas[0].Name)
	require.Len(t, input.Schemas, 2, "Dump does not mutate the caller's metadata")
}

func TestPGQueryConnStopsServerQueryWhenContextEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sshTunnel bool
		tls       bool
		// timeout is the context deadline; zero cancels the context instead.
		timeout time.Duration
		wantErr string
	}{
		{name: "direct, canceled", wantErr: "context canceled"},
		{name: "direct, deadline exceeded", timeout: 2 * time.Second, wantErr: "context deadline exceeded"},
		{name: "ssh tunnel, canceled", sshTunnel: true, wantErr: "context canceled"},
		{name: "ssh tunnel, deadline exceeded", sshTunnel: true, timeout: 2 * time.Second, wantErr: "context deadline exceeded"},
		{name: "ssh tunnel with TLS, canceled", sshTunnel: true, tls: true, wantErr: "context canceled"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var pgContainer *testcontainer.Container
			var dbName string
			var rawDB *sql.DB
			if tc.tls {
				pgContainer = testcontainer.SharedTLSPgContainer(t)
				dbName, rawDB = testcontainer.NewTLSPgDatabase(t)
			} else {
				pgContainer = testcontainer.SharedPgContainer(t)
				dbName, rawDB = testcontainer.NewPgDatabase(t)
			}
			dataSource := &storepb.DataSource{
				Host:     pgContainer.GetHost(),
				Port:     pgContainer.GetPort(),
				Username: "postgres",
				UseSsl:   tc.tls,
			}
			if tc.sshTunnel {
				sshServer := testcontainer.NewSSHServer(t)
				dataSource.SshHost = sshServer.GetHost()
				dataSource.SshPort = sshServer.GetPort()
				dataSource.SshUser = sshServer.GetUser()
				dataSource.SshPrivateKey = sshServer.GetPrivateKey()
			}

			background := context.Background()
			driver, err := newDriver(pgSpec).Open(background, storepb.Engine_POSTGRES, db.ConnectionConfig{
				DataSource:        dataSource,
				Password:          "root-password",
				ConnectionContext: db.ConnectionContext{DatabaseName: dbName},
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = driver.Close(background) })

			// Runs first, so a query that outlived its context cannot hold up the
			// cleanup below.
			t.Cleanup(func() {
				_, err := rawDB.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName)
				require.NoError(t, err)
			})

			ctx, cancel := context.WithCancel(background)
			if tc.timeout > 0 {
				ctx, cancel = context.WithTimeout(background, tc.timeout)
			}
			defer cancel()

			done := make(chan []*v1pb.QueryResult, 1)
			go func() {
				results, err := driver.QueryConn(ctx, "SELECT pg_sleep(30);", db.QueryContext{MaximumSQLResultSize: 1 << 30})
				if err != nil {
					results = []*v1pb.QueryResult{{Error: err.Error()}}
				}
				done <- results
			}()

			const runningQueries = `state = 'active' AND query LIKE '%pg_sleep%'`
			require.Eventually(t, func() bool { return countPGSessions(t, rawDB, dbName, runningQueries) == 1 }, 10*time.Second, 20*time.Millisecond,
				"the query never started on the server")
			if tc.timeout == 0 {
				cancel()
			}

			select {
			case results := <-done:
				require.Len(t, results, 1)
				require.Contains(t, results[0].GetError(), tc.wantErr)
			case <-time.After(10 * time.Second):
				require.FailNow(t, "QueryConn was still blocked 10s after the query started")
			}
			require.Eventually(t, func() bool { return countPGSessions(t, rawDB, dbName, runningQueries) == 0 }, 10*time.Second, 20*time.Millisecond,
				"the query kept running on the server after its context ended")
			require.Eventually(t, func() bool { return countPGSessions(t, rawDB, dbName, `application_name = 'bytebase'`) == 0 }, 10*time.Second, 20*time.Millisecond,
				"the canceled connection stayed open on the server")

			require.NoError(t, driver.Ping(background), "the driver must reconnect once the canceled connection is discarded")
		})
	}
}

// countPGSessions counts the sessions in the database, other than the one asking, that match the pg_stat_activity condition.
func countPGSessions(t *testing.T, rawDB *sql.DB, dbName, condition string) int {
	t.Helper()
	var count int
	err := rawDB.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid() AND `+condition, dbName).Scan(&count)
	require.NoError(t, err)
	return count
}

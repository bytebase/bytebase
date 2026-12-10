package drivers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// TestConfigTLS pins what each engine verifies a server's certificate against
// when the data source asks for verification.
func TestConfigTLS(t *testing.T) {
	const none, source, dialed = "none", "the data source's host", "the dialed host"
	pki := newTestPKI(t, "db.example.com", "other.example.com")
	for engine, want := range map[storepb.Engine]string{
		storepb.Engine_BIGQUERY:      none,
		storepb.Engine_CASSANDRA:     dialed,
		storepb.Engine_CLICKHOUSE:    source,
		storepb.Engine_COCKROACHDB:   dialed,
		storepb.Engine_COSMOSDB:      none,
		storepb.Engine_DATABRICKS:    none,
		storepb.Engine_DORIS:         source,
		storepb.Engine_ELASTICSEARCH: dialed,
		storepb.Engine_HIVE:          source,
		storepb.Engine_MARIADB:       source,
		storepb.Engine_MONGODB:       dialed,
		// SQL Server's TLS settings reach omni as options.
		storepb.Engine_MSSQL:     none,
		storepb.Engine_MYSQL:     source,
		storepb.Engine_OCEANBASE: source,
		storepb.Engine_POSTGRES:  dialed,
		storepb.Engine_REDIS:     source,
		storepb.Engine_REDSHIFT:  source,
		storepb.Engine_SNOWFLAKE: none,
		storepb.Engine_SPANNER:   source,
		storepb.Engine_STARROCKS: source,
		storepb.Engine_TIDB:      source,
		storepb.Engine_TRINO:     source,
		storepb.Engine_ORACLE:    "go-ora's own check",
	} {
		t.Run(engine.String(), func(t *testing.T) {
			config := testConnection()
			ds := config.DataSource
			ds.SslCert, ds.SslKey = pki.clientCert, pki.clientKey
			if engine != storepb.Engine_REDSHIFT {
				got, err := mapConfig(t, engine, config)
				require.NoError(t, err)
				require.Nil(t, got.TLS, "SSL is off")
			}
			ds.UseSsl, ds.SslCa = true, pki.ca
			got, err := mapConfig(t, engine, config)
			require.NoError(t, err)
			if want == none {
				require.Nil(t, got.TLS)
				return
			}
			unverified, err := got.TLS("other.example.com")
			require.NoError(t, err)
			require.True(t, unverified.InsecureSkipVerify)
			require.Nil(t, unverified.VerifyPeerCertificate)
			require.Len(t, unverified.Certificates, 1)

			ds.VerifyTlsCertificate = true
			got, err = mapConfig(t, engine, config)
			require.NoError(t, err)
			verified, err := got.TLS("other.example.com")
			require.NoError(t, err)
			if engine == storepb.Engine_ORACLE {
				// go-ora sets ServerName to each server it dials.
				require.False(t, verified.InsecureSkipVerify)
				require.Empty(t, verified.ServerName)
				require.Nil(t, verified.VerifyPeerCertificate)
				require.NotNil(t, verified.RootCAs)
				return
			}
			accepted, refused := "db.example.com", "other.example.com"
			if want == dialed {
				accepted, refused = refused, accepted
				require.Equal(t, "other.example.com", verified.ServerName)
			}
			require.NoError(t, verified.VerifyPeerCertificate([][]byte{pki.server[accepted].Certificate[0]}, nil))
			require.Error(t, verified.VerifyPeerCertificate([][]byte{pki.server[refused].Certificate[0]}, nil))
			require.Error(t, verified.VerifyPeerCertificate([][]byte{newTestPKI(t, accepted).server[accepted].Certificate[0]}, nil), "an unrelated CA")
		})
	}
}

// testPKI is a CA with the server certificates and the client certificate it
// signs.
type testPKI struct {
	ca                    string
	pool                  *x509.CertPool
	server                map[string]tls.Certificate
	clientCert, clientKey string
}

func newTestPKI(t *testing.T, hosts ...string) *testPKI {
	t.Helper()
	issue := func(template, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey, []byte, []byte) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		template.SerialNumber, err = rand.Int(rand.Reader, big.NewInt(1<<62))
		require.NoError(t, err)
		template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		if parent == nil {
			parent, parentKey = template, key
		}
		der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
		require.NoError(t, err)
		certificate, err := x509.ParseCertificate(der)
		require.NoError(t, err)
		keyDER, err := x509.MarshalPKCS8PrivateKey(key)
		require.NoError(t, err)
		return certificate, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	}
	ca, caKey, caPEM, _ := issue(&x509.Certificate{
		Subject:               pkix.Name{CommonName: "Bytebase Test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}, nil, nil)
	pki := &testPKI{ca: string(caPEM), pool: x509.NewCertPool(), server: map[string]tls.Certificate{}}
	pki.pool.AddCert(ca)
	for _, host := range hosts {
		_, _, certPEM, keyPEM := issue(&x509.Certificate{DNSNames: []string{host}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, ca, caKey)
		certificate, err := tls.X509KeyPair(certPEM, keyPEM)
		require.NoError(t, err)
		pki.server[host] = certificate
	}
	_, _, certPEM, keyPEM := issue(&x509.Certificate{Subject: pkix.Name{CommonName: "bytebase"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}, ca, caKey)
	pki.clientCert, pki.clientKey = string(certPEM), string(keyPEM)
	return pki
}

// TestPingThroughSSHTunnelReturnsWhenContextEnds holds a tunnel to honoring the
// deadlines a client interrupts a blocked read with.
func TestPingThroughSSHTunnelReturnsWhenContextEnds(t *testing.T) {
	t.Parallel()
	ping := func(t *testing.T, engine storepb.Engine) {
		sshServer := testcontainer.NewSSHServer(t)
		// The server accepts the connection and never answers the startup message.
		host, port := testcontainer.NewTCPServer(t, func(net.Conn) {})

		background := context.Background()
		driver, err := Open(background, engine, db.ConnectionConfig{
			DataSource: &storepb.DataSource{
				Host:          host,
				Port:          port,
				Username:      "bytebase",
				SshHost:       sshServer.GetHost(),
				SshPort:       sshServer.GetPort(),
				SshUser:       sshServer.GetUser(),
				SshPrivateKey: sshServer.GetPrivateKey(),
			},
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = driver.Close(background) })

		ctx, cancel := context.WithTimeout(background, 500*time.Millisecond)
		defer cancel()
		pinged := make(chan error, 1)
		go func() { pinged <- driver.Ping(ctx) }()

		select {
		case err := <-pinged:
			require.ErrorIs(t, err, context.DeadlineExceeded)
		case <-time.After(10 * time.Second):
			require.FailNow(t, "Ping was still blocked long after its context ended")
		}
	}
	for _, engine := range []storepb.Engine{storepb.Engine_COCKROACHDB, storepb.Engine_REDIS, storepb.Engine_REDSHIFT} {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			ping(t, engine)
		})
	}
}

// TestTunnelHonorsDeadlines holds every engine that dials through an SSH
// tunnel to connections whose read deadline interrupts a blocked read.
func TestTunnelHonorsDeadlines(t *testing.T) {
	t.Parallel()
	sshServer := testcontainer.NewSSHServer(t)
	echo := net.JoinHostPort(testcontainer.NewTCPServer(t, func(conn net.Conn) { _, _ = io.Copy(conn, conn) }))
	for _, engine := range []storepb.Engine{
		storepb.Engine_CASSANDRA,
		storepb.Engine_CLICKHOUSE,
		storepb.Engine_COCKROACHDB,
		storepb.Engine_DORIS,
		storepb.Engine_ELASTICSEARCH,
		storepb.Engine_MARIADB,
		storepb.Engine_MONGODB,
		storepb.Engine_MYSQL,
		storepb.Engine_OCEANBASE,
		storepb.Engine_ORACLE,
		storepb.Engine_POSTGRES,
		storepb.Engine_REDIS,
		storepb.Engine_REDSHIFT,
		storepb.Engine_STARROCKS,
		storepb.Engine_TIDB,
	} {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			config := testConnection()
			ds := config.DataSource
			ds.SshHost, ds.SshPort, ds.SshUser, ds.SshPrivateKey = sshServer.GetHost(), sshServer.GetPort(), sshServer.GetUser(), sshServer.GetPrivateKey()
			cfg, err := mapConfig(t, engine, config)
			require.NoError(t, err)
			require.NotNil(t, cfg.Dial)
			conn, err := cfg.Dial(context.Background(), "tcp", echo)
			require.NoError(t, err)
			defer conn.Close()

			_, err = conn.Write([]byte("ping"))
			require.NoError(t, err)
			_, err = io.ReadFull(conn, make([]byte, 4))
			require.NoError(t, err)

			require.NoError(t, conn.SetReadDeadline(time.Now().Add(100*time.Millisecond)))
			read := make(chan error, 1)
			go func() {
				_, err := conn.Read(make([]byte, 1))
				read <- err
			}()
			select {
			case err := <-read:
				require.ErrorIs(t, err, os.ErrDeadlineExceeded)
			case <-time.After(10 * time.Second):
				require.FailNow(t, "the read was still blocked long after its deadline")
			}
		})
	}
}

func TestElasticsearchSecure(t *testing.T) {
	require.True(t, elasticsearchSecure(&storepb.DataSource{UseSsl: true}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{Host: "https://search.example.com"}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}))
	require.False(t, elasticsearchSecure(&storepb.DataSource{Host: "search.example.com", Port: "9200"}))
}

func TestElasticsearchTLSConfig(t *testing.T) {
	// A managed domain with no TLS settings encrypts without verifying.
	tlsConfig, err := elasticsearchTLSConfig(&storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}, "search.example.com")
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify)
	require.Nil(t, tlsConfig.VerifyPeerCertificate)

	// A CA that is not a certificate is an error, verified against or not.
	_, err = elasticsearchTLSConfig(&storepb.DataSource{UseSsl: true, SslCa: "not a certificate"}, "search.example.com")
	require.ErrorContains(t, err, "failed to add CA certificate")
}

func TestPGQueryThroughSSHTunnelStopsServerQueryWhenContextEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tls  bool
		// timeout is the context deadline; zero cancels the context instead.
		timeout time.Duration
		wantErr string
	}{
		{name: "canceled", wantErr: "context canceled"},
		{name: "deadline exceeded", timeout: 2 * time.Second, wantErr: "context deadline exceeded"},
		{name: "TLS, canceled", tls: true, wantErr: "context canceled"},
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
			sshServer := testcontainer.NewSSHServer(t)
			dataSource := &storepb.DataSource{
				Host:          pgContainer.GetHost(),
				Port:          pgContainer.GetPort(),
				Username:      "postgres",
				UseSsl:        tc.tls,
				SshHost:       sshServer.GetHost(),
				SshPort:       sshServer.GetPort(),
				SshUser:       sshServer.GetUser(),
				SshPrivateKey: sshServer.GetPrivateKey(),
			}

			background := context.Background()
			driver, err := Open(background, storepb.Engine_POSTGRES, db.ConnectionConfig{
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

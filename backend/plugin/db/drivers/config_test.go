package drivers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"maps"
	"math/big"
	"net"
	"slices"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// testConnection is a connection with a value in every field the engines share.
func testConnection() db.ConnectionConfig {
	return db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                      "db.example.com",
			Port:                      "1234",
			Username:                  "dba",
			Database:                  "from-data-source",
			ExtraConnectionParameters: map[string]string{"k": "v"},
		},
		Password:          "secret",
		ConnectionContext: db.ConnectionContext{DatabaseName: "app", EngineVersion: "1.0", ReadOnly: true},
	}
}

// mapConfig maps config as the engine does, without opening its driver.
func mapConfig(t *testing.T, engine storepb.Engine, config db.ConnectionConfig) (odriver.Config, error) {
	t.Helper()
	d := newDriver(specs[engine])
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	return d.spec.config(context.Background(), d, config)
}

func TestConfig(t *testing.T) {
	extra := map[string]string{"k": "v"}
	cluster := []*storepb.DataSource_Address{{Host: "n2", Port: "2"}, {Host: "[2001:db8::3]", Port: "3"}}
	taskRunUID := int64(7)
	for _, tc := range []struct {
		name   string
		engine storepb.Engine
		edit   func(config *db.ConnectionConfig)
		want   func(want *odriver.Config)
		err    string
	}{
		{engine: storepb.Engine_BIGQUERY, want: func(c *odriver.Config) { c.Params = map[string]string{"project": ""} }},
		{engine: storepb.Engine_CASSANDRA, want: func(c *odriver.Config) { c.Host = "db.example.com:1234" }},
		{engine: storepb.Engine_CLICKHOUSE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_COCKROACHDB, want: func(c *odriver.Config) { c.ApplicationName = "bytebase" }},
		{engine: storepb.Engine_COSMOSDB, want: func(c *odriver.Config) {
			c.User, c.Password, c.Params = "", "", map[string]string{"auth": "default"}
		}},
		{engine: storepb.Engine_DATABRICKS, want: func(c *odriver.Config) { c.Params = map[string]string{"warehouseId": ""} }},
		{engine: storepb.Engine_DORIS, want: func(c *odriver.Config) { c.ApplicationName = "bytebase" }},
		{engine: storepb.Engine_ELASTICSEARCH},
		{engine: storepb.Engine_HIVE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_MARIADB, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_MONGODB, want: func(c *odriver.Config) { c.Host, c.Params = "db.example.com:1234", extra }},
		{engine: storepb.Engine_MSSQL, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_MYSQL, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_OCEANBASE, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_ORACLE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_POSTGRES, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_REDIS, want: func(c *odriver.Config) { c.Host = "db.example.com:1234" }},
		{engine: storepb.Engine_REDSHIFT},
		{engine: storepb.Engine_SNOWFLAKE},
		{engine: storepb.Engine_SPANNER, want: func(c *odriver.Config) {
			c.Params = map[string]string{"project": "", "instance": "", "k": "v"}
		}},
		{engine: storepb.Engine_STARROCKS, want: func(c *odriver.Config) { c.ApplicationName = "bytebase" }},
		{engine: storepb.Engine_TIDB, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_TRINO},

		{
			name: "task run", engine: storepb.Engine_POSTGRES,
			edit: func(c *db.ConnectionConfig) { c.ConnectionContext.TaskRunUID = &taskRunUID },
			want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase-taskrun-7", extra },
		},
		{
			name: "task run", engine: storepb.Engine_COCKROACHDB,
			edit: func(c *db.ConnectionConfig) { c.ConnectionContext.TaskRunUID = &taskRunUID },
			want: func(c *odriver.Config) { c.ApplicationName = "bytebase-taskrun-7" },
		},
		{name: "no user", engine: storepb.Engine_POSTGRES, edit: func(c *db.ConnectionConfig) { c.DataSource.Username = "" }, err: "user must be set"},
		{name: "no user", engine: storepb.Engine_REDSHIFT, edit: func(c *db.ConnectionConfig) { c.DataSource.Username = "" }, err: "user must be set"},
		{name: "half a certificate", engine: storepb.Engine_POSTGRES, edit: func(c *db.ConnectionConfig) { c.DataSource.SslCert = "cert" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{name: "half a certificate", engine: storepb.Engine_REDSHIFT, edit: func(c *db.ConnectionConfig) { c.DataSource.SslCert = "cert" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{name: "half a certificate", engine: storepb.Engine_COCKROACHDB, edit: func(c *db.ConnectionConfig) { c.DataSource.SslKey = "key" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{
			name: "datashare", engine: storepb.Engine_REDSHIFT,
			edit: func(c *db.ConnectionConfig) { c.ConnectionContext.DataShare = true },
			want: func(c *odriver.Config) { c.Params = map[string]string{"datashare": "true"} },
		},
		{
			name: "azure", engine: storepb.Engine_MSSQL,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationType = storepb.DataSource_AZURE_IAM
				c.DataSource.IamExtension = &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}}
			},
			want: func(c *odriver.Config) { c.User, c.Password, c.Params = "", "", extra },
		},
		{
			name: "app registration", engine: storepb.Engine_COSMOSDB,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.IamExtension = &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant", ClientId: "client", ClientSecret: "cs"}}
			},
			want: func(c *odriver.Config) {
				c.User, c.Password, c.Params = "client", "cs", map[string]string{"auth": "clientsecret", "tenantId": "tenant"}
			},
		},
		{
			name: "emulator in a development build", engine: storepb.Engine_COSMOSDB,
			edit: func(c *db.ConnectionConfig) { c.DataSource.Host = "https://host.docker.internal:8081" },
			want: func(c *odriver.Config) {
				c.Host, c.User, c.Password, c.Params = "https://host.docker.internal:8081", "", "", map[string]string{"emulator": "true"}
			},
		},
		{
			name: "data source credential", engine: storepb.Engine_BIGQUERY,
			edit: func(c *db.ConnectionConfig) {
				c.Password, c.DataSource.ProjectId = "", "p"
				c.DataSource.IamExtension = &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{Content: "{}"}}
			},
			want: func(c *odriver.Config) { c.Password, c.Params = "{}", map[string]string{"project": "p"} },
		},
		{
			name: "data source credential", engine: storepb.Engine_SPANNER,
			edit: func(c *db.ConnectionConfig) {
				c.Password, c.DataSource.ProjectId, c.DataSource.InstanceId = "", "p", "i"
				c.DataSource.IamExtension = &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{Content: "{}"}}
			},
			want: func(c *odriver.Config) {
				c.Password, c.Params = "{}", map[string]string{"project": "p", "instance": "i", "k": "v"}
			},
		},
		{
			name: "token in the private key", engine: storepb.Engine_DATABRICKS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationPrivateKey, c.DataSource.WarehouseId = "token", "w"
			},
			want: func(c *odriver.Config) { c.Password, c.Params = "token", map[string]string{"warehouseId": "w"} },
		},
		{
			name: "private key", engine: storepb.Engine_SNOWFLAKE,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationPrivateKey, c.DataSource.AuthenticationPrivateKeyPassphrase = "key", "pass"
			},
			want: func(c *odriver.Config) {
				c.Params = map[string]string{"privateKey": "key", "privateKeyPassphrase": "pass"}
			},
		},
		{
			name: "kerberos", engine: storepb.Engine_HIVE,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.SaslConfig = &storepb.SASLConfig{Mechanism: &storepb.SASLConfig_KrbConfig{KrbConfig: &storepb.KerberosConfig{Primary: "p"}}}
			},
			want: func(c *odriver.Config) { c.Params = map[string]string{"auth": "KERBEROS", "service": "p", "k": "v"} },
		},
		{
			name: "no SSH", engine: storepb.Engine_HIVE,
			edit: func(c *db.ConnectionConfig) { c.DataSource.SshHost, c.DataSource.Port = "jump.example.com", "" },
			err:  "forward a local port to db.example.com:10000",
		},
		{
			name: "sentinel", engine: storepb.Engine_REDIS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.RedisType, c.DataSource.AdditionalAddresses = storepb.DataSource_SENTINEL, cluster
				c.DataSource.MasterUsername, c.DataSource.MasterPassword = "mu", "mp"
			},
			want: func(c *odriver.Config) {
				c.Host, c.User, c.Password = "db.example.com:1234,n2:2,[2001:db8::3]:3", "mu", "mp"
			},
		},
		{
			name: "cluster", engine: storepb.Engine_REDIS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.RedisType, c.DataSource.AdditionalAddresses = storepb.DataSource_CLUSTER, cluster
			},
			want: func(c *odriver.Config) { c.Host = "db.example.com:1234,n2:2,[2001:db8::3]:3" },
		},
		{name: "unknown type", engine: storepb.Engine_REDIS, edit: func(c *db.ConnectionConfig) { c.DataSource.RedisType = 99 }, err: "unsupported redis type"},
		{name: "bad TLS material", engine: storepb.Engine_REDIS, edit: func(c *db.ConnectionConfig) { c.DataSource.UseSsl, c.DataSource.SslKey = true, "key" }, err: "redis: failed to get tls config"},
		{
			name: "cluster without a port", engine: storepb.Engine_CASSANDRA,
			edit: func(c *db.ConnectionConfig) { c.DataSource.Port, c.DataSource.AdditionalAddresses = "", cluster },
			want: func(c *odriver.Config) { c.Host, c.Port = "db.example.com,n2:2,[2001:db8::3]:3", "" },
		},
		{
			name: "replica set", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) {
				ds := c.DataSource
				ds.AdditionalAddresses, ds.ReplicaSet, ds.AuthenticationDatabase, ds.DirectConnection = cluster, "rs0", "admin", true
			},
			want: func(c *odriver.Config) {
				c.Host = "db.example.com:1234,n2:2,[2001:db8::3]:3"
				c.Params = map[string]string{"k": "v", "replicaSet": "rs0", "authSource": "admin", "directConnection": "true"}
			},
		},
		{
			name: "IPv6 without a port", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.Host, c.DataSource.Port, c.DataSource.ExtraConnectionParameters = "2001:db8::1", "", nil
			},
			want: func(c *odriver.Config) { c.Host, c.Port = "[2001:db8::1]", "" },
		},
		{
			name: "managed OpenSearch", engine: storepb.Engine_ELASTICSEARCH,
			edit: func(c *db.ConnectionConfig) { c.DataSource.AuthenticationType = storepb.DataSource_AWS_RDS_IAM },
			want: func(c *odriver.Config) { c.User, c.Password = "", "" },
		},
	} {
		t.Run(tc.engine.String()+"/"+tc.name, func(t *testing.T) {
			config := testConnection()
			want := odriver.Config{
				Host: "db.example.com", Port: "1234", Database: "app", User: "dba", Password: "secret", ReadOnly: true, EngineVersion: "1.0",
			}
			if tc.edit != nil {
				tc.edit(&config)
			}
			if tc.want != nil {
				tc.want(&want)
			}
			given := maps.Clone(config.DataSource.ExtraConnectionParameters)
			got, err := mapConfig(t, tc.engine, config)
			require.Equal(t, given, config.DataSource.ExtraConnectionParameters, "the data source must not be changed")
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.name == "azure", got.TokenProvider != nil)
			require.Nil(t, got.Dial)
			got.TLS, got.TokenProvider = nil, nil
			require.Equal(t, want, got)
		})
	}

	// These engines fall back to the data source's database.
	for _, engine := range []storepb.Engine{
		storepb.Engine_COCKROACHDB, storepb.Engine_MSSQL, storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT, storepb.Engine_SPANNER, storepb.Engine_TRINO,
	} {
		config := testConnection()
		config.ConnectionContext.DatabaseName = ""
		got, err := mapConfig(t, engine, config)
		require.NoError(t, err)
		require.Equal(t, "from-data-source", got.Database, engine)
	}
}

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

// TestConfigSSH pins the engines that dial through a data source's SSH server,
// and that the others ignore it.
func TestConfigSSH(t *testing.T) {
	ignored := []storepb.Engine{
		storepb.Engine_BIGQUERY, storepb.Engine_COSMOSDB, storepb.Engine_DATABRICKS, storepb.Engine_DYNAMODB,
		storepb.Engine_MSSQL, storepb.Engine_SNOWFLAKE, storepb.Engine_SPANNER, storepb.Engine_TRINO,
	}
	for engine := range specs {
		if engine == storepb.Engine_HIVE {
			continue
		}
		config := testConnection()
		config.DataSource.Region = "us-east-1"
		config.DataSource.SshHost, config.DataSource.SshPort = "127.0.0.1", "1"
		got, err := mapConfig(t, engine, config)
		if slices.Contains(ignored, engine) {
			require.NoError(t, err, engine)
			require.Nil(t, got.Dial, engine)
			continue
		}
		require.ErrorContains(t, err, "127.0.0.1:1", engine)
	}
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
		driver, err := newDriver(specs[engine]).Open(background, engine, db.ConnectionConfig{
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
	for _, engine := range []storepb.Engine{storepb.Engine_COCKROACHDB, storepb.Engine_REDSHIFT} {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			ping(t, engine)
		})
	}
}

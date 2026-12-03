package drivers

import (
	"context"
	"maps"
	"slices"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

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
	return d.spec.mapConfig(context.Background(), d, config)
}

func TestConfig(t *testing.T) {
	extra := map[string]string{"k": "v"}
	// The driver settings Bytebase always writes over a same-named extra parameter.
	mongodbExtra := map[string]string{"k": "v", "srv": "false"}
	mssqlExtra := map[string]string{"k": "v", "requireEncryption": "false", "verifyServerCertificate": "false", "caCertificate": ""}
	oracleExtra := map[string]string{"k": "v", "defaultServiceName": "", "defaultSID": ""}
	pgExtra := map[string]string{"k": "v", "tenantMode": "false", "neon": "false"}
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
		{engine: storepb.Engine_MONGODB, want: func(c *odriver.Config) { c.Host, c.Params = "db.example.com:1234", mongodbExtra }},
		{engine: storepb.Engine_MSSQL, want: func(c *odriver.Config) { c.Params = mssqlExtra }},
		{engine: storepb.Engine_MYSQL, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_OCEANBASE, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", extra }},
		{engine: storepb.Engine_ORACLE, want: func(c *odriver.Config) { c.Params = oracleExtra }},
		{engine: storepb.Engine_POSTGRES, want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase", pgExtra }},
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
			want: func(c *odriver.Config) { c.ApplicationName, c.Params = "bytebase-taskrun-7", pgExtra },
		},
		{
			name: "task run", engine: storepb.Engine_COCKROACHDB,
			edit: func(c *db.ConnectionConfig) { c.ConnectionContext.TaskRunUID = &taskRunUID },
			want: func(c *odriver.Config) { c.ApplicationName = "bytebase-taskrun-7" },
		},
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
			want: func(c *odriver.Config) { c.User, c.Password, c.Params = "", "", mssqlExtra },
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
				c.DataSource.MasterName, c.DataSource.MasterUsername, c.DataSource.MasterPassword = "m", "mu", "mp"
			},
			want: func(c *odriver.Config) {
				c.Host, c.User, c.Password = "db.example.com:1234,n2:2,[2001:db8::3]:3", "mu", "mp"
				c.Params = map[string]string{"topology": "SENTINEL", "masterName": "m", "sentinelUser": "dba", "sentinelPassword": "secret"}
			},
		},
		{
			name: "cluster", engine: storepb.Engine_REDIS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.RedisType, c.DataSource.AdditionalAddresses = storepb.DataSource_CLUSTER, cluster
			},
			want: func(c *odriver.Config) {
				c.Host, c.Params = "db.example.com:1234,n2:2,[2001:db8::3]:3", map[string]string{"topology": "CLUSTER"}
			},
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
				c.Params = map[string]string{"k": "v", "replicaSet": "rs0", "authSource": "admin", "directConnection": "true", "srv": "false"}
			},
		},
		{
			name: "IPv6 without a port", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.Host, c.DataSource.Port, c.DataSource.ExtraConnectionParameters = "2001:db8::1", "", nil
			},
			want: func(c *odriver.Config) {
				c.Host, c.Port, c.Params = "[2001:db8::1]", "", map[string]string{"srv": "false"}
			},
		},
		{
			name: "SRV", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) { c.DataSource.Srv = true },
			want: func(c *odriver.Config) {
				c.Host, c.Params = "db.example.com:1234", map[string]string{"k": "v", "srv": "true"}
			},
		},
		{
			name: "TLS", engine: storepb.Engine_MSSQL,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.UseSsl, c.DataSource.VerifyTlsCertificate, c.DataSource.SslCa = true, true, "ca"
			},
			want: func(c *odriver.Config) {
				c.Params = map[string]string{"k": "v", "requireEncryption": "true", "verifyServerCertificate": "true", "caCertificate": "ca"}
			},
		},
		{
			name: "service and SID", engine: storepb.Engine_ORACLE,
			edit: func(c *db.ConnectionConfig) { c.DataSource.ServiceName, c.DataSource.Sid = "s", "sid" },
			want: func(c *odriver.Config) {
				c.Params = map[string]string{"k": "v", "defaultServiceName": "s", "defaultSID": "sid"}
			},
		},
		{
			name: "tenant on Neon", engine: storepb.Engine_POSTGRES,
			edit: func(c *db.ConnectionConfig) {
				c.ConnectionContext.TenantMode, c.ConnectionContext.Vendor = true, storepb.Vendor_NEON
			},
			want: func(c *odriver.Config) {
				c.ApplicationName, c.Params = "bytebase", map[string]string{"k": "v", "tenantMode": "true", "neon": "true"}
			},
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
			got.TLS, got.TokenProvider, got.AccessKeyProvider = nil, nil, nil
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

// TestConfigSSH pins the engines that dial through a data source's SSH server,
// and that the others ignore it.
func TestConfigExtraParamsCannotSetDriverSettings(t *testing.T) {
	for engine, keys := range map[storepb.Engine][]string{
		storepb.Engine_MONGODB:  {"srv"},
		storepb.Engine_MSSQL:    {"requireEncryption", "verifyServerCertificate", "caCertificate"},
		storepb.Engine_ORACLE:   {"defaultServiceName", "defaultSID"},
		storepb.Engine_POSTGRES: {"tenantMode", "neon"},
	} {
		config := testConnection()
		config.DataSource.ExtraConnectionParameters = map[string]string{}
		for _, key := range keys {
			config.DataSource.ExtraConnectionParameters[key] = "true"
		}
		got, err := mapConfig(t, engine, config)
		require.NoError(t, err, engine)
		for _, key := range keys {
			require.Contains(t, []string{"false", ""}, got.Params[key], "%s %s", engine, key)
		}
	}
}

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

// TestMSSQLOpenRequiresTLS pins that the data source's TLS mode reaches the
// driver, whose own tests hold what it requires.
func TestMSSQLOpenRequiresTLS(t *testing.T) {
	config := testConnection()
	// A pinned certificate cannot stand beside an authority, which only a
	// required encryption has.
	config.DataSource.ExtraConnectionParameters = map[string]string{"serverCertificate": "/nonexistent.pem", "encrypt": "disable"}
	config.DataSource.SslCa = "ca"
	for useSSL, wantErr := range map[bool]bool{false: false, true: true} {
		config.DataSource.UseSsl = useSSL
		d, err := newDriver(specs[storepb.Engine_MSSQL]).Open(context.Background(), storepb.Engine_MSSQL, config)
		require.Equal(t, wantErr, err != nil)
		if err == nil {
			require.NoError(t, d.Close(context.Background()))
		}
	}
}

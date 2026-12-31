package drivers

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	bigquerydriver "github.com/bytebase/omni/bigquery/driver"
	cosmosdbdriver "github.com/bytebase/omni/cosmosdb/driver"
	databricksdriver "github.com/bytebase/omni/databricks/driver"
	odriver "github.com/bytebase/omni/driver"
	hivedriver "github.com/bytebase/omni/hive/driver"
	mongodriver "github.com/bytebase/omni/mongo/driver"
	mssqldriver "github.com/bytebase/omni/mssql/driver"
	oracledriver "github.com/bytebase/omni/oracle/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"
	redisdriver "github.com/bytebase/omni/redis/driver"
	redshiftdriver "github.com/bytebase/omni/redshift/driver"
	snowflakedriver "github.com/bytebase/omni/snowflake/driver"
	spannerdriver "github.com/bytebase/omni/spanner/driver"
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
	d := &Driver{}
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	return specs[engine].mapConfig(context.Background(), d, config)
}

func TestConfig(t *testing.T) {
	extra := map[string]string{"k": "v"}
	cluster := []*storepb.DataSource_Address{{Host: "n2", Port: "2"}, {Host: "[2001:db8::3]", Port: "3"}}
	for _, tc := range []struct {
		name   string
		engine storepb.Engine
		edit   func(config *db.ConnectionConfig)
		want   func(want *odriver.Config)
		err    string
	}{
		{engine: storepb.Engine_BIGQUERY, want: func(c *odriver.Config) { c.Options = bigquerydriver.Options{} }},
		{engine: storepb.Engine_CASSANDRA, want: func(c *odriver.Config) { c.Host = "db.example.com:1234" }},
		{engine: storepb.Engine_CLICKHOUSE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_COCKROACHDB},
		{engine: storepb.Engine_COSMOSDB, want: func(c *odriver.Config) {
			c.User, c.Password, c.Options = "", "", cosmosdbdriver.Options{Auth: cosmosdbdriver.AuthDefault}
		}},
		{engine: storepb.Engine_DATABRICKS, want: func(c *odriver.Config) { c.Options = databricksdriver.Options{} }},
		{engine: storepb.Engine_DORIS},
		{engine: storepb.Engine_ELASTICSEARCH},
		{engine: storepb.Engine_HIVE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_MARIADB, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_MONGODB, want: func(c *odriver.Config) {
			c.Host, c.Params, c.Options = "db.example.com:1234", extra, mongodriver.Options{}
		}},
		{engine: storepb.Engine_MSSQL, want: func(c *odriver.Config) { c.Params, c.Options = extra, mssqldriver.Options{} }},
		{engine: storepb.Engine_MYSQL, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_OCEANBASE, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_ORACLE, want: func(c *odriver.Config) { c.Params, c.Options = extra, oracledriver.Options{} }},
		{engine: storepb.Engine_POSTGRES, want: func(c *odriver.Config) {
			c.Params, c.Options = extra, pgdriver.Options{}
		}},
		{engine: storepb.Engine_REDIS, want: func(c *odriver.Config) { c.Host = "db.example.com:1234" }},
		{engine: storepb.Engine_REDSHIFT, want: func(c *odriver.Config) { c.Options = redshiftdriver.Options{} }},
		{engine: storepb.Engine_SNOWFLAKE, want: func(c *odriver.Config) { c.Options = snowflakedriver.Options{} }},
		{engine: storepb.Engine_SPANNER, want: func(c *odriver.Config) { c.Options = spannerdriver.Options{} }},
		{engine: storepb.Engine_STARROCKS},
		{engine: storepb.Engine_TIDB, want: func(c *odriver.Config) { c.Params = extra }},
		{engine: storepb.Engine_TRINO},

		{name: "half a certificate", engine: storepb.Engine_POSTGRES, edit: func(c *db.ConnectionConfig) { c.DataSource.SslCert = "cert" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{name: "half a certificate", engine: storepb.Engine_REDSHIFT, edit: func(c *db.ConnectionConfig) { c.DataSource.SslCert = "cert" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{name: "half a certificate", engine: storepb.Engine_COCKROACHDB, edit: func(c *db.ConnectionConfig) { c.DataSource.SslKey = "key" }, err: "ssl-cert and ssl-key must be both set or unset"},
		{
			name: "datashare", engine: storepb.Engine_REDSHIFT,
			edit: func(c *db.ConnectionConfig) { c.ConnectionContext.DataShare = true },
			want: func(c *odriver.Config) { c.Options = redshiftdriver.Options{Datashare: true} },
		},
		{
			name: "azure", engine: storepb.Engine_MSSQL,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationType = storepb.DataSource_AZURE_IAM
				c.DataSource.IamExtension = &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}}
			},
			want: func(c *odriver.Config) {
				c.User, c.Password, c.Params, c.Options = "", "", extra, mssqldriver.Options{}
			},
		},
		{
			name: "app registration", engine: storepb.Engine_COSMOSDB,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.IamExtension = &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant", ClientId: "client", ClientSecret: "cs"}}
			},
			want: func(c *odriver.Config) {
				c.User, c.Password = "client", "cs"
				c.Options = cosmosdbdriver.Options{Auth: cosmosdbdriver.AuthClientSecret, TenantID: "tenant"}
			},
		},
		{
			name: "emulator in a development build", engine: storepb.Engine_COSMOSDB,
			edit: func(c *db.ConnectionConfig) { c.DataSource.Host = "https://host.docker.internal:8081" },
			want: func(c *odriver.Config) {
				c.Host, c.User, c.Password = "https://host.docker.internal:8081", "", ""
				c.Options = cosmosdbdriver.Options{Emulator: true}
			},
		},
		{
			name: "data source credential", engine: storepb.Engine_BIGQUERY,
			edit: func(c *db.ConnectionConfig) {
				c.Password, c.DataSource.ProjectId = "", "p"
				c.DataSource.IamExtension = &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{Content: "{}"}}
			},
			want: func(c *odriver.Config) { c.Password, c.Options = "{}", bigquerydriver.Options{Project: "p"} },
		},
		{
			name: "data source credential", engine: storepb.Engine_SPANNER,
			edit: func(c *db.ConnectionConfig) {
				c.Password, c.DataSource.ProjectId, c.DataSource.InstanceId = "", "p", "i"
				c.DataSource.IamExtension = &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{Content: "{}"}}
			},
			want: func(c *odriver.Config) {
				c.Password, c.Options = "{}", spannerdriver.Options{Project: "p", Instance: "i"}
			},
		},
		{
			name: "emulator", engine: storepb.Engine_SPANNER,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.ExtraConnectionParameters = map[string]string{"emulator": "Yes", "project": "other"}
			},
			want: func(c *odriver.Config) { c.Options = spannerdriver.Options{Emulator: true} },
		},
		{
			name: "token in the private key", engine: storepb.Engine_DATABRICKS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationPrivateKey, c.DataSource.WarehouseId = "token", "w"
			},
			want: func(c *odriver.Config) { c.Password, c.Options = "token", databricksdriver.Options{WarehouseID: "w"} },
		},
		{
			name: "private key", engine: storepb.Engine_SNOWFLAKE,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.AuthenticationPrivateKey, c.DataSource.AuthenticationPrivateKeyPassphrase = "key", "pass"
			},
			want: func(c *odriver.Config) {
				c.Options = snowflakedriver.Options{PrivateKey: "key", PrivateKeyPassphrase: "pass"}
			},
		},
		{
			name: "kerberos", engine: storepb.Engine_HIVE,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.SaslConfig = &storepb.SASLConfig{Mechanism: &storepb.SASLConfig_KrbConfig{KrbConfig: &storepb.KerberosConfig{
					Primary: "p", Instance: "i", Realm: "EXAMPLE.COM", Keytab: []byte("keytab"),
					KdcHost: "kdc.example.com", KdcPort: "88", KdcTransportProtocol: "tcp",
				}}}
			},
			want: func(c *odriver.Config) {
				c.Params = map[string]string{"k": "v"}
				c.Options = hivedriver.Options{Kerberos: &hivedriver.Kerberos{
					Primary: "p", Instance: "i", Realm: "EXAMPLE.COM", Keytab: []byte("keytab"),
					KDCHost: "kdc.example.com", KDCPort: "88", KDCTransportProtocol: "tcp",
				}}
			},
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
				c.Options = redisdriver.Options{Topology: redisdriver.Sentinel, MasterName: "m", SentinelUser: "dba", SentinelPassword: "secret"}
			},
		},
		{
			name: "cluster", engine: storepb.Engine_REDIS,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.RedisType, c.DataSource.AdditionalAddresses = storepb.DataSource_CLUSTER, cluster
			},
			want: func(c *odriver.Config) {
				c.Host, c.Options = "db.example.com:1234,n2:2,[2001:db8::3]:3", redisdriver.Options{Topology: redisdriver.Cluster}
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
				c.Params = map[string]string{"k": "v", "replicaSet": "rs0", "authSource": "admin", "directConnection": "true"}
				c.Options = mongodriver.Options{}
			},
		},
		{
			name: "IPv6 without a port", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.Host, c.DataSource.Port, c.DataSource.ExtraConnectionParameters = "2001:db8::1", "", nil
			},
			want: func(c *odriver.Config) {
				c.Host, c.Port, c.Options = "[2001:db8::1]", "", mongodriver.Options{}
			},
		},
		{
			name: "SRV", engine: storepb.Engine_MONGODB,
			edit: func(c *db.ConnectionConfig) { c.DataSource.Srv = true },
			want: func(c *odriver.Config) {
				c.Host, c.Params, c.Options = "db.example.com:1234", extra, mongodriver.Options{SRV: true}
			},
		},
		{
			name: "TLS", engine: storepb.Engine_MSSQL,
			edit: func(c *db.ConnectionConfig) {
				c.DataSource.UseSsl, c.DataSource.VerifyTlsCertificate, c.DataSource.SslCa = true, true, "ca"
			},
			want: func(c *odriver.Config) {
				c.Params, c.Options = extra, mssqldriver.Options{Encrypt: true, VerifyServerCertificate: true, CA: "ca"}
			},
		},
		{
			name: "service and SID", engine: storepb.Engine_ORACLE,
			edit: func(c *db.ConnectionConfig) { c.DataSource.ServiceName, c.DataSource.Sid = "s", "sid" },
			want: func(c *odriver.Config) {
				c.Params, c.Options = extra, oracledriver.Options{ServiceName: "s", SID: "sid"}
			},
		},
		{
			name: "tenant on Neon", engine: storepb.Engine_POSTGRES,
			edit: func(c *db.ConnectionConfig) {
				c.ConnectionContext.TenantMode, c.ConnectionContext.Vendor = true, storepb.Vendor_NEON
			},
			want: func(c *odriver.Config) {
				c.Params, c.Options = extra, pgdriver.Options{TenantMode: true, Neon: true}
			},
		},
	} {
		t.Run(tc.engine.String()+"/"+tc.name, func(t *testing.T) {
			config := testConnection()
			want := odriver.Config{
				Host: "db.example.com", Port: "1234", Database: "app", User: "dba", Password: "secret", ReadOnly: true, EngineVersion: "1.0",
				ApplicationName: "bytebase", ConnectTimeout: 30 * time.Second,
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

func TestConfigApplicationName(t *testing.T) {
	setHermeticAWSEnv(t)
	for engine := range specs {
		config := testConnection()
		got, err := mapConfig(t, engine, config)
		require.NoError(t, err, engine)
		require.Equal(t, "bytebase", got.ApplicationName, engine)

		config.ConnectionContext.TaskRun = &db.TaskRun{ProjectID: "hr", UID: 7}
		got, err = mapConfig(t, engine, config)
		require.NoError(t, err, engine)
		require.Equal(t, "bytebase-taskrun-7-1b52f3a2e1514873", got.ApplicationName, engine)
	}
}

// TestConfigExtraParamsCannotSetDriverSettings holds every engine's Options to
// the data source: no extra connection parameter changes them, apart from the two
// Bytebase reads on purpose, Spanner's emulator and DynamoDB's account ID.
func TestConfigExtraParamsCannotSetDriverSettings(t *testing.T) {
	setHermeticAWSEnv(t)
	names := []string{
		"auth", "caCertificate", "datashare", "defaultSID", "defaultServiceName", "instance", "masterName", "neon",
		"openSearch", "privateKey", "privateKeyPassphrase", "project", "region", "requireEncryption", "role",
		"sentinelPassword", "sentinelUser", "sessionToken", "srv", "tenantId", "tenantMode", "topology",
		"verifyServerCertificate", "warehouse", "warehouseId", "warehouse_id",
	}
	for engine := range specs {
		want, err := mapConfig(t, engine, testConnection())
		require.NoError(t, err, engine)
		for _, value := range []string{"true", "x"} {
			config := testConnection()
			for _, name := range names {
				config.DataSource.ExtraConnectionParameters[name] = value
			}
			got, err := mapConfig(t, engine, config)
			require.NoError(t, err, engine)
			require.Equal(t, want.Options, got.Options, "%s %s", engine, value)
		}
	}
}

// TestOpenRefusesAnotherEngineOptions holds every engine to its own Options
// type: the one its config steps map, which every other engine's driver refuses.
func TestOpenRefusesAnotherEngineOptions(t *testing.T) {
	setHermeticAWSEnv(t)
	ctx := context.Background()
	mapped := map[storepb.Engine]any{}
	for engine := range specs {
		config := testConnection()
		if engine == storepb.Engine_ELASTICSEARCH {
			config.DataSource.AuthenticationType, config.DataSource.Region = storepb.DataSource_AWS_RDS_IAM, "us-east-1"
		}
		cfg, err := mapConfig(t, engine, config)
		require.NoError(t, err, engine)
		mapped[engine] = cfg.Options
	}
	for engine, s := range specs {
		own := mapped[engine]
		// Open reaches nothing for a Config that names no endpoint.
		if d, err := s.engine.Open(ctx, odriver.Config{Options: own}); err == nil {
			require.NoError(t, d.Close())
		} else {
			require.NotErrorIs(t, err, odriver.ErrWrongOptions, engine)
		}
		for other, opts := range mapped {
			if opts == nil || reflect.TypeOf(opts) == reflect.TypeOf(own) {
				continue
			}
			_, err := s.engine.Open(ctx, odriver.Config{Options: opts})
			require.ErrorIs(t, err, odriver.ErrWrongOptions, "%s opened with %s's options", engine, other)
		}
	}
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
		d, err := Open(context.Background(), storepb.Engine_MSSQL, config)
		require.Equal(t, wantErr, err != nil)
		if err == nil {
			require.NoError(t, d.Close(context.Background()))
		}
	}
}

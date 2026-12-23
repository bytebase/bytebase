package drivers

import (
	"cmp"
	"context"
	"crypto/tls"
	"maps"
	"strings"
	"time"

	bigquerydriver "github.com/bytebase/omni/bigquery/driver"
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
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// specs is every engine's driver. Its config steps run in order, so an engine
// that fails two of them reports the first.
var specs = map[storepb.Engine]spec{
	storepb.Engine_BIGQUERY:    {config: []step{gcpCredential, bigqueryProject}},
	storepb.Engine_CASSANDRA:   {config: []step{allHosts, hostTLS, tunnel}},
	storepb.Engine_CLICKHOUSE:  {config: []step{extraParams, staticTLS, tunnel}},
	storepb.Engine_COCKROACHDB: {config: []step{certKeyPair, fallbackDatabase, hostTLS, tunnel}},
	// Cosmos DB executes nothing: the query language has no statement that
	// changes data, and the omni driver has no Executor.
	storepb.Engine_COSMOSDB:      {config: []step{cosmosdbCredential}},
	storepb.Engine_DATABRICKS:    {config: []step{databricksToken}},
	storepb.Engine_DORIS:         {config: []step{tunnel, staticTLS}},
	storepb.Engine_DYNAMODB:      {config: []step{dynamodbLogin}},
	storepb.Engine_ELASTICSEARCH: {config: []step{elasticsearchTLS, openSearchIAMOrTunnel}},
	storepb.Engine_HIVE:          {config: []step{hiveParams, staticTLS}},
	storepb.Engine_MARIADB:       {config: []step{extraParams, mysqlLogin}},
	storepb.Engine_MONGODB:       {config: []step{allHosts, mongodbParams, hostTLS, tunnel}},
	storepb.Engine_MSSQL: {config: []step{
		fallbackDatabase, extraParams, mssqlEncryption, azureToken,
	}},
	storepb.Engine_MYSQL:     {config: []step{extraParams, mysqlLogin}},
	storepb.Engine_OCEANBASE: {config: []step{extraParams, mysqlLogin}},
	storepb.Engine_ORACLE:    {config: []step{extraParams, oracleService, oracleTLS, tunnel}},
	storepb.Engine_POSTGRES: {
		config: []step{certKeyPair, fallbackDatabase, extraParams, pgLogin, tunnel, pgMode},
	},
	storepb.Engine_REDIS: {config: []step{redisTopology}},
	storepb.Engine_REDSHIFT: {
		config: []step{certKeyPair, fallbackDatabase, redshiftDatashare, clientCertTLS, tunnel},
	},
	storepb.Engine_SNOWFLAKE: {config: []step{snowflakeKey}},
	storepb.Engine_SPANNER:   {config: []step{fallbackDatabase, gcpCredential, spannerOptions, spannerTLS}},
	storepb.Engine_STARROCKS: {config: []step{tunnel, staticTLS}},
	storepb.Engine_TIDB:      {config: []step{extraParams, tunnel, staticTLS}},
	// Trino's database is the catalog.
	storepb.Engine_TRINO: {config: []step{fallbackDatabase, staticTLS}},
}

// step maps one part of a connection onto the contract's Config.
type step func(o *opening) error

// opening is a connection being mapped onto the contract's Config. Tunnels and
// dialers a step acquires register their closers on d.
type opening struct {
	ctx    context.Context
	d      *Driver
	config db.ConnectionConfig
	ds     *storepb.DataSource
	cfg    odriver.Config
}

// connectTimeout bounds opening a connection, never a query on it. Only MySQL,
// MariaDB, TiDB, OceanBase, Doris, StarRocks, PostgreSQL, CockroachDB and
// Redshift apply it.
//
// Others keep their client's limits: ClickHouse, Cassandra, MongoDB and Redis
// bound the whole connect, Oracle and SQL Server only reaching the server,
// Elasticsearch only the wait for its answer, and Hive nothing. SQL Server and
// Hive also ignore the context while a server that accepted stays silent.
const connectTimeout = 30 * time.Second

// mapConfig maps config onto the contract's Config: the data source's endpoint
// and login, the connection's database, what the server last reported and the
// session's application name, then the engine's steps.
func (s spec) mapConfig(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	o := &opening{ctx: ctx, d: d, config: config, ds: ds, cfg: odriver.Config{
		Host:            ds.GetHost(),
		Port:            ds.GetPort(),
		Database:        config.ConnectionContext.DatabaseName,
		User:            ds.GetUsername(),
		Password:        config.Password,
		ReadOnly:        config.ConnectionContext.ReadOnly,
		EngineVersion:   config.ConnectionContext.EngineVersion,
		ApplicationName: applicationName(config.ConnectionContext.TaskRunUID),
		ConnectTimeout:  connectTimeout,
	}}
	for _, step := range s.config {
		if err := step(o); err != nil {
			return o.cfg, err
		}
	}
	return o.cfg, nil
}

func (o *opening) setParam(key, value string) {
	if o.cfg.Params == nil {
		o.cfg.Params = map[string]string{}
	}
	o.cfg.Params[key] = value
}

// extraParams makes the data source's extra connection parameters Params.
func extraParams(o *opening) error {
	o.cfg.Params = maps.Collect(maps.All(o.ds.GetExtraConnectionParameters()))
	return nil
}

// mergeExtraParams lets the extra connection parameters override Params.
func mergeExtraParams(o *opening) error {
	for key, value := range o.ds.GetExtraConnectionParameters() {
		o.setParam(key, value)
	}
	return nil
}

// hiveParams logs in to HiveServer2 with the data source's Kerberos principal,
// if it has one. Hive's client cannot dial through a tunnel.
func hiveParams(o *opening) error {
	ds := o.ds
	if ds.GetSshHost() != "" {
		return errors.Errorf("an SSH data source is not supported for Hive: forward a local port to %s:%s and use the forwarded host and port instead", ds.GetHost(), cmp.Or(ds.GetPort(), "10000"))
	}
	if krb := ds.GetSaslConfig().GetKrbConfig(); krb != nil {
		o.cfg.Options = hivedriver.Options{Kerberos: &hivedriver.Kerberos{
			Primary:              krb.Primary,
			Instance:             krb.Instance,
			Realm:                krb.Realm,
			Keytab:               krb.Keytab,
			KDCHost:              krb.KdcHost,
			KDCPort:              krb.KdcPort,
			KDCTransportProtocol: krb.KdcTransportProtocol,
		}}
	}
	return mergeExtraParams(o)
}

// fallbackDatabase is the connection's database, else the data source's.
func fallbackDatabase(o *opening) error {
	o.cfg.Database = cmp.Or(o.cfg.Database, o.ds.GetDatabase())
	return nil
}

// applicationName names a task run's session db.TaskRunApplicationName, by
// which the rollout page finds it, and any other session "bytebase".
func applicationName(taskRunUID *int64) string {
	if taskRunUID == nil {
		return "bytebase"
	}
	return db.TaskRunApplicationName(*taskRunUID)
}

// allHosts lists the data source's host and every additional address, each
// with its own port.
func allHosts(o *opening) error {
	o.cfg.Host = hostList(o.ds)
	return nil
}

func databricksToken(o *opening) error {
	// The product stores the personal access token in the authentication
	// private key; a token the caller resolved stands in when there is none.
	o.cfg.Password = cmp.Or(o.ds.GetAuthenticationPrivateKey(), o.config.Password)
	o.cfg.Options = databricksdriver.Options{WarehouseID: o.ds.GetWarehouseId()}
	return nil
}

func bigqueryProject(o *opening) error {
	o.cfg.Options = bigquerydriver.Options{Project: o.ds.GetProjectId()}
	return nil
}

// spannerOptions names the instance, and the emulator when the extra connection
// parameter "emulator" is 1, true or yes in any case.
func spannerOptions(o *opening) error {
	emulator := strings.ToLower(o.ds.GetExtraConnectionParameters()["emulator"])
	o.cfg.Options = spannerdriver.Options{
		Project:  o.ds.GetProjectId(),
		Instance: o.ds.GetInstanceId(),
		Emulator: emulator == "1" || emulator == "true" || emulator == "yes",
	}
	return nil
}

// mongodbParams maps the data source's connection settings onto connection
// string options, which the extra parameters override. The driver defaults
// authSource to admin and appName to Config.ApplicationName.
func mongodbParams(o *opening) error {
	ds := o.ds
	if authDatabase := ds.GetAuthenticationDatabase(); authDatabase != "" {
		o.setParam("authSource", authDatabase)
	}
	if replicaSet := ds.GetReplicaSet(); replicaSet != "" {
		o.setParam("replicaSet", replicaSet)
	}
	if ds.GetDirectConnection() {
		o.setParam("directConnection", "true")
	}
	for key, value := range ds.GetExtraConnectionParameters() {
		if key != "" {
			o.setParam(key, value)
		}
	}
	o.cfg.Options = mongodriver.Options{SRV: ds.GetSrv()}
	return nil
}

func mssqlEncryption(o *opening) error {
	o.cfg.Options = mssqldriver.Options{
		Encrypt:                 o.ds.GetUseSsl(),
		VerifyServerCertificate: o.ds.GetVerifyTlsCertificate(),
		CA:                      o.ds.GetSslCa(),
	}
	return nil
}

func oracleService(o *opening) error {
	o.cfg.Options = oracledriver.Options{ServiceName: o.ds.GetServiceName(), SID: o.ds.GetSid()}
	return nil
}

// mysqlLogin logs in with Cloud SQL or RDS IAM, which reach the server
// themselves, or else tunnels and applies the data source's TLS.
func mysqlLogin(o *opening) error {
	switch o.ds.GetAuthenticationType() {
	case storepb.DataSource_GOOGLE_CLOUD_SQL_IAM:
		return cloudSQLDial(o)
	case storepb.DataSource_AWS_RDS_IAM:
		token, err := rdsAuthToken(o)
		if err != nil {
			return err
		}
		tlsConfig, err := db.RDSTLSConfig(o.ctx, o.ds)
		if err != nil {
			return err
		}
		o.cfg.Password = token
		o.cfg.TLS = func(string) (*tls.Config, error) { return tlsConfig, nil }
		o.setParam("allowCleartextPasswords", "true")
		return nil
	default:
		if err := tunnel(o); err != nil {
			return err
		}
		return staticTLS(o)
	}
}

// pgLogin dials a Cloud SQL instance through its connector, which names the
// instance itself and provides the TLS, so the host and port stay empty; logs
// in to RDS with a token over pgx's default TLS negotiation; and otherwise
// verifies each dialed host.
func pgLogin(o *opening) error {
	switch o.ds.GetAuthenticationType() {
	case storepb.DataSource_GOOGLE_CLOUD_SQL_IAM:
		if err := cloudSQLDial(o); err != nil {
			return err
		}
		o.cfg.Host, o.cfg.Port = "", ""
		return nil
	case storepb.DataSource_AWS_RDS_IAM:
		token, err := rdsAuthToken(o)
		o.cfg.Password = token
		return err
	default:
		return hostTLS(o)
	}
}

// pgMode runs a tenant's statements as the database owner and leaves Neon's
// reserved database out of a sync.
func pgMode(o *opening) error {
	o.cfg.Options = pgdriver.Options{
		TenantMode: o.config.ConnectionContext.TenantMode,
		Neon:       o.config.ConnectionContext.Vendor == storepb.Vendor_NEON,
	}
	return nil
}

func redshiftDatashare(o *opening) error {
	o.cfg.Options = redshiftdriver.Options{Datashare: o.config.ConnectionContext.DataShare}
	return nil
}

// redisTopology reaches a standalone server at its one address, and a sentinel
// deployment or a cluster at every address. A sentinel deployment's login is
// the master's, and the data source's own login is the sentinels'.
func redisTopology(o *opening) error {
	ds := o.ds
	tlsErr := staticTLS(o)
	if tlsErr != nil {
		return errors.Wrap(tlsErr, "redis: failed to get tls config")
	}
	switch ds.GetRedisType() {
	case storepb.DataSource_REDIS_TYPE_UNSPECIFIED, storepb.DataSource_STANDALONE:
		o.cfg.Host = hostPort(ds.GetHost(), ds.GetPort())
	case storepb.DataSource_SENTINEL:
		o.cfg.Host = hostList(ds)
		o.cfg.User, o.cfg.Password = ds.GetMasterUsername(), ds.GetMasterPassword()
		o.cfg.Options = redisdriver.Options{
			Topology:         redisdriver.Sentinel,
			MasterName:       ds.GetMasterName(),
			SentinelUser:     ds.GetUsername(),
			SentinelPassword: o.config.Password,
		}
	case storepb.DataSource_CLUSTER:
		o.cfg.Host = hostList(ds)
		o.cfg.Options = redisdriver.Options{Topology: redisdriver.Cluster}
	default:
		return errors.Errorf("unsupported redis type %s", ds.GetRedisType().String())
	}
	return tunnel(o)
}

func snowflakeKey(o *opening) error {
	o.cfg.Options = snowflakedriver.Options{
		PrivateKey:           o.ds.GetAuthenticationPrivateKey(),
		PrivateKeyPassphrase: o.ds.GetAuthenticationPrivateKeyPassphrase(),
	}
	return nil
}

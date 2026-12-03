package drivers

import (
	"cmp"
	"context"
	"crypto/tls"
	"fmt"
	"maps"
	"time"

	bigquerydriver "github.com/bytebase/omni/bigquery/driver"
	cassandradriver "github.com/bytebase/omni/cassandra/driver"
	clickhousedriver "github.com/bytebase/omni/clickhouse/driver"
	cockroachdbdriver "github.com/bytebase/omni/cockroachdb/driver"
	cosmosdbdriver "github.com/bytebase/omni/cosmosdb/driver"
	databricksdriver "github.com/bytebase/omni/databricks/driver"
	dorisdriver "github.com/bytebase/omni/doris/driver"
	odriver "github.com/bytebase/omni/driver"
	dynamodbdriver "github.com/bytebase/omni/dynamodb/driver"
	elasticsearchdriver "github.com/bytebase/omni/elasticsearch/driver"
	hivedriver "github.com/bytebase/omni/hive/driver"
	mariadbdriver "github.com/bytebase/omni/mariadb/driver"
	mongodriver "github.com/bytebase/omni/mongo/driver"
	mssqldriver "github.com/bytebase/omni/mssql/driver"
	mysqldriver "github.com/bytebase/omni/mysql/driver"
	oceanbasedriver "github.com/bytebase/omni/oceanbase/driver"
	oracledriver "github.com/bytebase/omni/oracle/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"
	redisdriver "github.com/bytebase/omni/redis/driver"
	redshiftdriver "github.com/bytebase/omni/redshift/driver"
	snowflakedriver "github.com/bytebase/omni/snowflake/driver"
	spannerdriver "github.com/bytebase/omni/spanner/driver"
	starrocksdriver "github.com/bytebase/omni/starrocks/driver"
	tidbdriver "github.com/bytebase/omni/tidb/driver"
	trinodriver "github.com/bytebase/omni/trino/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// specs is every engine's driver. Its config steps run in order, so an engine
// that fails two of them reports the first.
var specs = map[storepb.Engine]spec{
	storepb.Engine_BIGQUERY: {engine: bigquerydriver.Engine, config: []step{
		gcpCredential, param(bigquerydriver.ParamProject, (*storepb.DataSource).GetProjectId),
	}},
	storepb.Engine_CASSANDRA:  {engine: cassandradriver.Engine, config: []step{allHosts, hostTLS, tunnel}},
	storepb.Engine_CLICKHOUSE: {engine: clickhousedriver.Engine, config: []step{extraParams, staticTLS, tunnel}},
	// CockroachDB and Redshift print timestamps as PostgreSQL does.
	storepb.Engine_COCKROACHDB: {
		engine: cockroachdbdriver.Engine, config: []step{certKeyPair, fallbackDatabase, taskRunApplicationName, hostTLS, tunnel},
		noRetries: true, fillZeroAffectedRows: true, formatTimestamp: pgdriver.FormatTimestamp,
	},
	// Cosmos DB executes nothing: the query language has no statement that
	// changes data, and the omni driver has no Executor.
	storepb.Engine_COSMOSDB: {engine: cosmosdbdriver.Engine, config: []step{cosmosdbCredential}, query: cosmosdbQuery},
	storepb.Engine_DATABRICKS: {engine: databricksdriver.Engine, config: []step{
		databricksToken, param(databricksdriver.ParamWarehouseID, (*storepb.DataSource).GetWarehouseId),
	}},
	storepb.Engine_DORIS:    {engine: dorisdriver.Engine, config: []step{bytebaseApplicationName, plainTunnel, staticTLS}},
	storepb.Engine_DYNAMODB: {engine: dynamodbdriver.Engine, config: []step{dynamodbLogin}},
	storepb.Engine_ELASTICSEARCH: {
		engine: elasticsearchdriver.Engine, config: []step{elasticsearchTLS, openSearchIAMOrTunnel},
		query: elasticsearchQuery, ping: elasticsearchPing,
	},
	storepb.Engine_HIVE: {engine: hivedriver.Engine, config: []step{hiveParams, staticTLS}, open: hiveOpen, ephemeral: true},
	storepb.Engine_MARIADB: {
		engine: mariadbdriver.Engine, config: []step{bytebaseApplicationName, extraParams, mysqlLogin}, passIsolation: true,
	},
	storepb.Engine_MONGODB: {engine: mongodriver.Engine, config: []step{allHosts, mongodbParams, hostTLS, tunnel}},
	storepb.Engine_MSSQL: {engine: mssqldriver.Engine, config: []step{
		fallbackDatabase, extraParams, mssqlEncryption, azureToken,
	}},
	storepb.Engine_MYSQL: {
		engine: mysqldriver.Engine, config: []step{bytebaseApplicationName, extraParams, mysqlLogin}, passIsolation: true, noRetries: true,
	},
	storepb.Engine_OCEANBASE: {
		engine: oceanbasedriver.Engine, config: []step{bytebaseApplicationName, extraParams, mysqlLogin}, passIsolation: true,
	},
	storepb.Engine_ORACLE: {engine: oracledriver.Engine, config: []step{extraParams, oracleService, oracleTLS, tunnel}},
	storepb.Engine_POSTGRES: {
		engine: pgdriver.Engine, config: []step{certKeyPair, fallbackDatabase, extraParams, taskRunApplicationName, pgLogin, tunnel, pgMode},
		fillZeroAffectedRows: true, formatTimestamp: pgdriver.FormatTimestamp, query: pgQuery, dump: pgDump,
	},
	storepb.Engine_REDIS: {engine: redisdriver.Engine, config: []step{redisTopology}, ephemeral: true, query: redisQuery},
	storepb.Engine_REDSHIFT: {
		engine: redshiftdriver.Engine, config: []step{certKeyPair, fallbackDatabase, redshiftDatashare, clientCertTLS, tunnel},
		formatTimestamp: pgdriver.FormatTimestamp,
	},
	storepb.Engine_SNOWFLAKE: {
		engine: snowflakedriver.Engine, config: []step{snowflakeKey}, fillZeroAffectedRows: true, formatTimestamp: snowflakeTimestamp,
	},
	storepb.Engine_SPANNER: {engine: spannerdriver.Engine, config: []step{
		fallbackDatabase, gcpCredential,
		param(spannerdriver.ParamProject, (*storepb.DataSource).GetProjectId),
		param(spannerdriver.ParamInstance, (*storepb.DataSource).GetInstanceId),
		mergeExtraParams, spannerTLS,
	}},
	storepb.Engine_STARROCKS: {engine: starrocksdriver.Engine, config: []step{bytebaseApplicationName, plainTunnel, staticTLS}},
	storepb.Engine_TIDB:      {engine: tidbdriver.Engine, config: []step{bytebaseApplicationName, extraParams, plainTunnel, staticTLS}},
	// Trino's database is the catalog.
	storepb.Engine_TRINO: {engine: trinodriver.Engine, config: []step{fallbackDatabase, staticTLS}, fillZeroAffectedRows: true},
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

// mapConfig maps config onto the contract's Config: the data source's endpoint
// and login, the connection's database and what the server last reported, then
// the engine's steps.
func (s spec) mapConfig(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	o := &opening{ctx: ctx, d: d, config: config, ds: ds, cfg: odriver.Config{
		Host:          ds.GetHost(),
		Port:          ds.GetPort(),
		Database:      config.ConnectionContext.DatabaseName,
		User:          ds.GetUsername(),
		Password:      config.Password,
		ReadOnly:      config.ConnectionContext.ReadOnly,
		EngineVersion: config.ConnectionContext.EngineVersion,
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

// param sets Params' key to the data source's value, empty or not.
func param(key string, value func(*storepb.DataSource) string) step {
	return func(o *opening) error {
		o.setParam(key, value(o.ds))
		return nil
	}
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

// fallbackDatabase is the connection's database, else the data source's.
func fallbackDatabase(o *opening) error {
	o.cfg.Database = cmp.Or(o.cfg.Database, o.ds.GetDatabase())
	return nil
}

func bytebaseApplicationName(o *opening) error {
	o.cfg.ApplicationName = "bytebase"
	return nil
}

// taskRunApplicationName names a task run's session "bytebase-taskrun-<uid>",
// which TaskRunSession looks it up by, and any other "bytebase".
func taskRunApplicationName(o *opening) error {
	o.cfg.ApplicationName = "bytebase"
	if uid := o.config.ConnectionContext.TaskRunUID; uid != nil {
		o.cfg.ApplicationName = fmt.Sprintf("bytebase-taskrun-%d", *uid)
	}
	return nil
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
	return nil
}

// mongodbParams maps the data source's connection settings onto connection
// string options, which the extra parameters override. The driver defaults
// authSource to admin and appName to "bytebase".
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
	if ds.GetSrv() {
		o.setParam(mongodriver.ParamSRV, "true")
	}
	return nil
}

func mssqlEncryption(o *opening) error {
	if o.ds.GetUseSsl() {
		o.setParam(mssqldriver.ParamRequireEncryption, "true")
	}
	if o.ds.GetVerifyTlsCertificate() {
		o.setParam(mssqldriver.ParamVerifyServerCertificate, "true")
	}
	if ca := o.ds.GetSslCa(); ca != "" {
		o.setParam(mssqldriver.ParamCA, ca)
	}
	return nil
}

func oracleService(o *opening) error {
	if serviceName := o.ds.GetServiceName(); serviceName != "" {
		o.setParam(oracledriver.ParamDefaultServiceName, serviceName)
	}
	if sid := o.ds.GetSid(); sid != "" {
		o.setParam(oracledriver.ParamDefaultSID, sid)
	}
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
		tlsConfig, err := util.RDSTLSConfig(o.ctx, o.ds)
		if err != nil {
			return err
		}
		o.cfg.Password = token
		o.cfg.TLS = func(string) (*tls.Config, error) { return tlsConfig, nil }
		o.setParam("allowCleartextPasswords", "true")
		return nil
	default:
		if err := plainTunnel(o); err != nil {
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
	if o.config.ConnectionContext.TenantMode {
		o.setParam(pgdriver.ParamTenantMode, "true")
	}
	if o.config.ConnectionContext.Vendor == storepb.Vendor_NEON {
		o.setParam(pgdriver.ParamNeon, "true")
	}
	return nil
}

func redshiftDatashare(o *opening) error {
	if o.config.ConnectionContext.DataShare {
		o.setParam(redshiftdriver.ParamDatashare, "true")
	}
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
		o.setParam(redisdriver.ParamTopology, string(redisdriver.Sentinel))
		for key, value := range map[string]string{
			redisdriver.ParamMasterName:       ds.GetMasterName(),
			redisdriver.ParamSentinelUser:     ds.GetUsername(),
			redisdriver.ParamSentinelPassword: o.config.Password,
		} {
			if value != "" {
				o.setParam(key, value)
			}
		}
	case storepb.DataSource_CLUSTER:
		o.cfg.Host = hostList(ds)
		o.setParam(redisdriver.ParamTopology, string(redisdriver.Cluster))
	default:
		return errors.Errorf("unsupported redis type %s", ds.GetRedisType().String())
	}
	return noDeadlineTunnel(o)
}

func snowflakeKey(o *opening) error {
	if key := o.ds.GetAuthenticationPrivateKey(); key != "" {
		o.setParam(snowflakedriver.ParamPrivateKey, key)
		if passphrase := o.ds.GetAuthenticationPrivateKeyPassphrase(); passphrase != "" {
			o.setParam(snowflakedriver.ParamPrivateKeyPassphrase, passphrase)
		}
	}
	return nil
}

// snowflakeTimestamp writes a timestamp google.protobuf.Timestamp cannot hold:
// RFC 3339 with its offset, or the UTC wall time without a zone.
func snowflakeTimestamp(t time.Time, withTZ bool) string {
	if withTZ {
		return t.Format(time.RFC3339Nano)
	}
	return t.UTC().Format("2006-01-02 15:04:05.999999999")
}

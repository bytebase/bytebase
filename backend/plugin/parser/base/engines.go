package base

import (
	bigqueryanalysis "github.com/bytebase/omni/bigquery/analysis"
	bigqueryv1review "github.com/bytebase/omni/bigquery/v1review"
	cassandraanalysis "github.com/bytebase/omni/cassandra/analysis"
	clickhouseanalysis "github.com/bytebase/omni/clickhouse/analysis"
	clickhousecompletion "github.com/bytebase/omni/clickhouse/completion"
	cockroachdbanalysis "github.com/bytebase/omni/cockroachdb/analysis"
	cockroachdbcatalog "github.com/bytebase/omni/cockroachdb/catalog"
	cockroachdbcompletion "github.com/bytebase/omni/cockroachdb/completion"
	cosmosdbanalysis "github.com/bytebase/omni/cosmosdb/analysis"
	databricksanalysis "github.com/bytebase/omni/databricks/analysis"
	dorisanalysis "github.com/bytebase/omni/doris/analysis"
	doriscompletion "github.com/bytebase/omni/doris/completion"
	dynamodbanalysis "github.com/bytebase/omni/dynamodb/analysis"
	dynamodbcompletion "github.com/bytebase/omni/dynamodb/completion"
	"github.com/bytebase/omni/elasticsearch"
	omniengine "github.com/bytebase/omni/engine"
	hiveanalysis "github.com/bytebase/omni/hive/analysis"
	mariadbanalysis "github.com/bytebase/omni/mariadb/analysis"
	mariadbcompletion "github.com/bytebase/omni/mariadb/completion"
	mariadbreview "github.com/bytebase/omni/mariadb/review"
	mariadbv1review "github.com/bytebase/omni/mariadb/v1review"
	mongoanalysis "github.com/bytebase/omni/mongo/analysis"
	mongocompletion "github.com/bytebase/omni/mongo/completion"
	mssqlanalysis "github.com/bytebase/omni/mssql/analysis"
	mssqlcatalog "github.com/bytebase/omni/mssql/catalog"
	mssqlcompletion "github.com/bytebase/omni/mssql/completion"
	mssqlreview "github.com/bytebase/omni/mssql/review"
	mssqlv1review "github.com/bytebase/omni/mssql/v1review"
	mysqlanalysis "github.com/bytebase/omni/mysql/analysis"
	mysqlcompletion "github.com/bytebase/omni/mysql/completion"
	mysqlreview "github.com/bytebase/omni/mysql/review"
	mysqlv1review "github.com/bytebase/omni/mysql/v1review"
	oceanbaseanalysis "github.com/bytebase/omni/oceanbase/analysis"
	oceanbasecompletion "github.com/bytebase/omni/oceanbase/completion"
	oceanbasereview "github.com/bytebase/omni/oceanbase/review"
	oceanbasev1review "github.com/bytebase/omni/oceanbase/v1review"
	oracleanalysis "github.com/bytebase/omni/oracle/analysis"
	oraclecatalog "github.com/bytebase/omni/oracle/catalog"
	oraclecompletion "github.com/bytebase/omni/oracle/completion"
	oraclereview "github.com/bytebase/omni/oracle/review"
	oraclev1review "github.com/bytebase/omni/oracle/v1review"
	pganalysis "github.com/bytebase/omni/pg/analysis"
	pgcompletion "github.com/bytebase/omni/pg/completion"
	pgreview "github.com/bytebase/omni/pg/review"
	pgv1review "github.com/bytebase/omni/pg/v1review"
	redisanalysis "github.com/bytebase/omni/redis/analysis"
	redshiftanalysis "github.com/bytebase/omni/redshift/analysis"
	redshiftcompletion "github.com/bytebase/omni/redshift/completion"
	redshiftv1review "github.com/bytebase/omni/redshift/v1review"
	snowflakeanalysis "github.com/bytebase/omni/snowflake/analysis"
	snowflakecompletion "github.com/bytebase/omni/snowflake/completion"
	snowflakereview "github.com/bytebase/omni/snowflake/review"
	snowflakev1review "github.com/bytebase/omni/snowflake/v1review"
	spanneranalysis "github.com/bytebase/omni/spanner/analysis"
	starrocksanalysis "github.com/bytebase/omni/starrocks/analysis"
	starrockscompletion "github.com/bytebase/omni/starrocks/completion"
	tidbanalysis "github.com/bytebase/omni/tidb/analysis"
	tidbcompletion "github.com/bytebase/omni/tidb/completion"
	tidbreview "github.com/bytebase/omni/tidb/review"
	tidbv1review "github.com/bytebase/omni/tidb/v1review"
	trinoanalysis "github.com/bytebase/omni/trino/analysis"
	trinocompletion "github.com/bytebase/omni/trino/completion"
	trinodeparse "github.com/bytebase/omni/trino/deparse"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// engines maps each engine to its omni identity and the omni values whose
// contracts it implements: its analysis package's and, where it has them, its
// catalog, completion, deparse, SQL Review V2 (review) and SQL Review V1
// (v1review) packages'.
var engines = map[storepb.Engine][]any{
	storepb.Engine_BIGQUERY:      {omniengine.BigQuery, bigqueryanalysis.Engine, bigqueryv1review.Engine},
	storepb.Engine_CASSANDRA:     {omniengine.Cassandra, cassandraanalysis.Engine},
	storepb.Engine_CLICKHOUSE:    {omniengine.ClickHouse, clickhouseanalysis.Engine, clickhousecompletion.Engine},
	storepb.Engine_COCKROACHDB:   {omniengine.CockroachDB, cockroachdbanalysis.Engine, cockroachdbcatalog.Engine, cockroachdbcompletion.Engine},
	storepb.Engine_COSMOSDB:      {omniengine.CosmosDB, cosmosdbanalysis.Engine},
	storepb.Engine_DATABRICKS:    {omniengine.Databricks, databricksanalysis.Engine},
	storepb.Engine_DORIS:         {omniengine.Doris, dorisanalysis.Engine, doriscompletion.Engine},
	storepb.Engine_DYNAMODB:      {omniengine.DynamoDB, dynamodbanalysis.Engine, dynamodbcompletion.Engine},
	storepb.Engine_ELASTICSEARCH: {omniengine.Elasticsearch, elasticsearch.Engine},
	storepb.Engine_HIVE:          {omniengine.Hive, hiveanalysis.Engine},
	storepb.Engine_MARIADB:       {omniengine.MariaDB, mariadbanalysis.Engine, mariadbcompletion.Engine, mariadbreview.Engine, mariadbv1review.Engine},
	storepb.Engine_MONGODB:       {omniengine.MongoDB, mongoanalysis.Engine, mongocompletion.Engine},
	storepb.Engine_MSSQL:         {omniengine.MSSQL, mssqlanalysis.Engine, mssqlcatalog.Engine, mssqlcompletion.Engine, mssqlreview.Engine, mssqlv1review.Engine},
	storepb.Engine_MYSQL:         {omniengine.MySQL, mysqlanalysis.Engine, mysqlcompletion.Engine, mysqlreview.Engine, mysqlv1review.Engine},
	storepb.Engine_OCEANBASE:     {omniengine.OceanBase, oceanbaseanalysis.Engine, oceanbasecompletion.Engine, oceanbasereview.Engine, oceanbasev1review.Engine},
	storepb.Engine_ORACLE:        {omniengine.Oracle, oracleanalysis.Engine, oraclecatalog.Engine, oraclecompletion.Engine, oraclereview.Engine, oraclev1review.Engine},
	storepb.Engine_POSTGRES:      {omniengine.Postgres, pganalysis.Engine, pgcompletion.Engine, pgreview.Engine, pgv1review.Engine},
	storepb.Engine_REDIS:         {omniengine.Redis, redisanalysis.Engine},
	storepb.Engine_REDSHIFT:      {omniengine.Redshift, redshiftanalysis.Engine, redshiftcompletion.Engine, redshiftv1review.Engine},
	storepb.Engine_SNOWFLAKE:     {omniengine.Snowflake, snowflakeanalysis.Engine, snowflakecompletion.Engine, snowflakereview.Engine, snowflakev1review.Engine},
	storepb.Engine_SPANNER:       {omniengine.Spanner, spanneranalysis.Engine},
	storepb.Engine_STARROCKS:     {omniengine.StarRocks, starrocksanalysis.Engine, starrockscompletion.Engine},
	storepb.Engine_TIDB:          {omniengine.TiDB, tidbanalysis.Engine, tidbcompletion.Engine, tidbreview.Engine, tidbv1review.Engine},
	storepb.Engine_TRINO:         {omniengine.Trino, trinoanalysis.Engine, trinocompletion.Engine, trinodeparse.Engine},
}

// Capability returns engine's implementation of an omni contract.
func Capability[T any](engine storepb.Engine) (T, bool) {
	for _, value := range engines[engine] {
		if c, ok := value.(T); ok {
			return c, true
		}
	}
	var zero T
	return zero, false
}

// OmniKind returns omni's identity for engine, the zero Kind for an engine omni
// does not know.
func OmniKind(engine storepb.Engine) omniengine.Kind {
	kind, _ := Capability[omniengine.Kind](engine)
	return kind
}

func has[T any](engine storepb.Engine) bool {
	_, ok := Capability[T](engine)
	return ok
}

func unsupported(engine storepb.Engine) error {
	return errors.Errorf("engine %s is not supported", engine)
}

// Package engines is Bytebase's table of engines: omni's identity for each and
// the Bytebase features offered for it, a product choice.
package engines

import (
	omniengine "github.com/bytebase/omni/engine"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Feature is a Bytebase feature an engine is offered or not.
type Feature uint16

const (
	SQLReview Feature = 1 << iota
	// SDLExport is GetDatabaseSDLSchema's dump. OceanBase shares MySQL's
	// definition writer but stays excluded until its SDL dump is validated.
	SDLExport
	QueryNewACL
	Masking
	StatementAdvise
	StatementReport
	CreateDatabase
	// QuerySpanPlainField makes masking trust a span result's IsPlainField,
	// fully masking a masked column read through an expression.
	QuerySpanPlainField
	SyntaxCheck
)

type engine struct {
	kind     omniengine.Kind
	features Feature
}

var engines = map[storepb.Engine]engine{
	storepb.Engine_BIGQUERY:      {omniengine.BigQuery, SQLReview | QueryNewACL | Masking | StatementAdvise},
	storepb.Engine_CASSANDRA:     {omniengine.Cassandra, Masking},
	storepb.Engine_CLICKHOUSE:    {omniengine.ClickHouse, CreateDatabase},
	storepb.Engine_COCKROACHDB:   {omniengine.CockroachDB, SDLExport | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_COSMOSDB:      {omniengine.CosmosDB, 0},
	storepb.Engine_DATABRICKS:    {omniengine.Databricks, 0},
	storepb.Engine_DORIS:         {omniengine.Doris, CreateDatabase},
	storepb.Engine_DYNAMODB:      {omniengine.DynamoDB, StatementAdvise | SyntaxCheck},
	storepb.Engine_ELASTICSEARCH: {omniengine.Elasticsearch, QueryNewACL},
	storepb.Engine_HIVE:          {omniengine.Hive, CreateDatabase},
	storepb.Engine_MARIADB:       {omniengine.MariaDB, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck},
	storepb.Engine_MONGODB:       {omniengine.MongoDB, QueryNewACL | CreateDatabase},
	storepb.Engine_MSSQL:         {omniengine.MSSQL, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_MYSQL:         {omniengine.MySQL, SQLReview | SDLExport | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck},
	storepb.Engine_OCEANBASE:     {omniengine.OceanBase, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck},
	storepb.Engine_ORACLE:        {omniengine.Oracle, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | SyntaxCheck},
	storepb.Engine_POSTGRES:      {omniengine.Postgres, SQLReview | SDLExport | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_REDIS:         {omniengine.Redis, 0},
	storepb.Engine_REDSHIFT:      {omniengine.Redshift, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_SNOWFLAKE:     {omniengine.Snowflake, SQLReview | QueryNewACL | Masking | StatementAdvise | CreateDatabase | SyntaxCheck},
	storepb.Engine_SPANNER:       {omniengine.Spanner, QueryNewACL | Masking},
	storepb.Engine_STARROCKS:     {omniengine.StarRocks, CreateDatabase},
	storepb.Engine_TIDB:          {omniengine.TiDB, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_TRINO:         {omniengine.Trino, Masking},
}

// Kind returns omni's identity for e, the zero Kind for an engine omni does
// not know.
func Kind(e storepb.Engine) omniengine.Kind {
	return engines[e].kind
}

// Supports reports whether Bytebase offers feature for e.
func Supports(e storepb.Engine, feature Feature) bool {
	return engines[e].features&feature != 0
}

// BackupDatabaseName returns the database prior backups are written to, or on
// PostgreSQL the schema. Oracle's name is uppercase, as an unquoted Oracle
// identifier folds to it.
func BackupDatabaseName(e storepb.Engine) string {
	if e == storepb.Engine_ORACLE {
		return "BBDATAARCHIVE"
	}
	return "bbdataarchive"
}

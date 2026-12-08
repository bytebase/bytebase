// Package engines is Bytebase's table of engines: omni's identity for each and
// the Bytebase features offered for it, a product choice.
package engines

import (
	omniengine "github.com/bytebase/omni/engine"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Feature is a Bytebase feature an engine is offered or not.
type Feature uint32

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
	// Ghost is gh-ost online migration; the frontend offers the ghost directive
	// for the same engines.
	Ghost
	// PredicateColumnsCheck refuses a query whose conditions read a masked
	// column. An engine gets it only once its omni query span is shown to
	// attribute every condition's columns correctly. BigQuery and Spanner spans
	// leave predicate columns empty.
	PredicateColumnsCheck
	DiffMetadata
	// NeonVendor offers Neon as the instance's vendor.
	NeonVendor
	// OwnershipChecks makes SQL review check object ownership against the
	// role a change runs as.
	OwnershipChecks
	// ExportResolvesTables resolves an exported statement to the tables it
	// reads, for an export as SQL.
	ExportResolvesTables
	// ExportOtherDatabases keeps a resolved table of another database on the
	// instance.
	ExportOtherDatabases
	// ExportUnvalidated exports without the read-only query validation.
	ExportUnvalidated
)

type engine struct {
	kind     omniengine.Kind
	features Feature
}

var engines = map[storepb.Engine]engine{
	storepb.Engine_BIGQUERY:      {omniengine.BigQuery, SQLReview | QueryNewACL | Masking | StatementAdvise},
	storepb.Engine_CASSANDRA:     {omniengine.Cassandra, Masking | PredicateColumnsCheck},
	storepb.Engine_CLICKHOUSE:    {omniengine.ClickHouse, CreateDatabase},
	storepb.Engine_COCKROACHDB:   {omniengine.CockroachDB, SDLExport | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck},
	storepb.Engine_COSMOSDB:      {omniengine.CosmosDB, 0},
	storepb.Engine_DATABRICKS:    {omniengine.Databricks, 0},
	storepb.Engine_DORIS:         {omniengine.Doris, CreateDatabase},
	storepb.Engine_DYNAMODB:      {omniengine.DynamoDB, StatementAdvise | SyntaxCheck},
	storepb.Engine_ELASTICSEARCH: {omniengine.Elasticsearch, QueryNewACL},
	storepb.Engine_HIVE:          {omniengine.Hive, CreateDatabase},
	storepb.Engine_MARIADB:       {omniengine.MariaDB, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck | Ghost | PredicateColumnsCheck | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_MONGODB:       {omniengine.MongoDB, QueryNewACL | CreateDatabase},
	storepb.Engine_MSSQL:         {omniengine.MSSQL, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | PredicateColumnsCheck | DiffMetadata | ExportResolvesTables},
	storepb.Engine_MYSQL:         {omniengine.MySQL, SQLReview | SDLExport | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck | Ghost | PredicateColumnsCheck | DiffMetadata | ExportResolvesTables | ExportOtherDatabases | ExportUnvalidated},
	storepb.Engine_OCEANBASE:     {omniengine.OceanBase, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | QuerySpanPlainField | SyntaxCheck | PredicateColumnsCheck | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_ORACLE:        {omniengine.Oracle, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | SyntaxCheck | PredicateColumnsCheck | DiffMetadata | ExportResolvesTables},
	storepb.Engine_POSTGRES:      {omniengine.Postgres, SQLReview | SDLExport | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | PredicateColumnsCheck | DiffMetadata | NeonVendor | ExportResolvesTables | OwnershipChecks},
	storepb.Engine_REDIS:         {omniengine.Redis, 0},
	storepb.Engine_REDSHIFT:      {omniengine.Redshift, SQLReview | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | PredicateColumnsCheck | ExportResolvesTables},
	storepb.Engine_SNOWFLAKE:     {omniengine.Snowflake, SQLReview | QueryNewACL | Masking | StatementAdvise | CreateDatabase | SyntaxCheck | PredicateColumnsCheck | ExportResolvesTables},
	storepb.Engine_SPANNER:       {omniengine.Spanner, QueryNewACL | Masking},
	storepb.Engine_STARROCKS:     {omniengine.StarRocks, CreateDatabase},
	storepb.Engine_TIDB:          {omniengine.TiDB, SQLReview | QueryNewACL | Masking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | PredicateColumnsCheck | DiffMetadata | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_TRINO:         {omniengine.Trino, Masking | PredicateColumnsCheck},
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

// ExportDefaultSchema returns the schema an exported statement's unqualified
// names resolve in: public on PostgreSQL and Redshift rather than the synced
// search_path, else the engine's own default.
func ExportDefaultSchema(e storepb.Engine) string {
	if e == storepb.Engine_POSTGRES || e == storepb.Engine_REDSHIFT {
		return "public"
	}
	return ""
}

// BackupLocation is where Bytebase writes an engine's prior backups, under
// BackupDatabaseName.
type BackupLocation uint8

const (
	// BackupInDatabase is a database on the instance.
	BackupInDatabase BackupLocation = iota
	// BackupInSchema is a schema of the changed database.
	BackupInSchema
)

// PriorBackup returns where Bytebase writes e's prior backups and the schema
// holding the backup tables: the backup schema itself, or the backup
// database's schema, empty where e's metadata leaves it unnamed.
func PriorBackup(e storepb.Engine) (BackupLocation, string) {
	switch e {
	case storepb.Engine_POSTGRES:
		return BackupInSchema, BackupDatabaseName(e)
	case storepb.Engine_MSSQL:
		return BackupInDatabase, "dbo"
	default:
		return BackupInDatabase, ""
	}
}

// LegacyHost is what a data source's host held before the project and the
// instance had fields of their own.
type LegacyHost uint8

const (
	LegacyHostNone LegacyHost = iota
	// LegacyHostSpannerInstance is projects/<project>/instances/<instance>.
	LegacyHostSpannerInstance
	// LegacyHostProject is the project ID.
	LegacyHostProject
)

// LegacyHostOf returns what a data source of e kept in host.
func LegacyHostOf(e storepb.Engine) LegacyHost {
	switch e {
	case storepb.Engine_SPANNER:
		return LegacyHostSpannerInstance
	case storepb.Engine_BIGQUERY:
		return LegacyHostProject
	default:
		return LegacyHostNone
	}
}

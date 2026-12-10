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
	QueryNewACL Feature = 1 << iota
	// ColumnMasking masks result columns by column masking policy. A JSON
	// column masks as a whole value.
	ColumnMasking
	// DocumentMasking masks fields inside documents through omni's
	// DocumentMasker; the frontend's instanceV1MaskingForNoSQL lists the same
	// engines.
	DocumentMasking
	StatementAdvise
	StatementReport
	CreateDatabase
	SyntaxCheck
	// Ghost is gh-ost online migration; the frontend offers the ghost directive
	// for the same engines.
	Ghost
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
	// Schemas means a database holds schemas, so a query request may name
	// one. Elsewhere a schema names another database.
	Schemas
)

type engine struct {
	kind     omniengine.Kind
	features Feature
}

var engines = map[storepb.Engine]engine{
	storepb.Engine_BIGQUERY:      {omniengine.BigQuery, QueryNewACL | ColumnMasking | StatementAdvise},
	storepb.Engine_CASSANDRA:     {omniengine.Cassandra, ColumnMasking},
	storepb.Engine_CLICKHOUSE:    {omniengine.ClickHouse, CreateDatabase},
	storepb.Engine_COCKROACHDB:   {omniengine.CockroachDB, StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | Schemas},
	storepb.Engine_COSMOSDB:      {omniengine.CosmosDB, DocumentMasking},
	storepb.Engine_DATABRICKS:    {omniengine.Databricks, Schemas},
	storepb.Engine_DORIS:         {omniengine.Doris, CreateDatabase},
	storepb.Engine_DYNAMODB:      {omniengine.DynamoDB, StatementAdvise | SyntaxCheck},
	storepb.Engine_ELASTICSEARCH: {omniengine.Elasticsearch, QueryNewACL | DocumentMasking},
	storepb.Engine_HIVE:          {omniengine.Hive, CreateDatabase},
	storepb.Engine_MARIADB:       {omniengine.MariaDB, ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | Ghost | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_MONGODB:       {omniengine.MongoDB, QueryNewACL | CreateDatabase | DocumentMasking},
	storepb.Engine_MSSQL:         {omniengine.MSSQL, QueryNewACL | ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | DiffMetadata | ExportResolvesTables | Schemas},
	storepb.Engine_MYSQL:         {omniengine.MySQL, QueryNewACL | ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | Ghost | DiffMetadata | ExportResolvesTables | ExportOtherDatabases | ExportUnvalidated},
	storepb.Engine_OCEANBASE:     {omniengine.OceanBase, ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_ORACLE:        {omniengine.Oracle, QueryNewACL | ColumnMasking | StatementAdvise | StatementReport | SyntaxCheck | DiffMetadata | ExportResolvesTables},
	storepb.Engine_POSTGRES:      {omniengine.Postgres, QueryNewACL | ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | DiffMetadata | NeonVendor | ExportResolvesTables | OwnershipChecks | Schemas},
	storepb.Engine_REDIS:         {omniengine.Redis, 0},
	storepb.Engine_REDSHIFT:      {omniengine.Redshift, ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | ExportResolvesTables | Schemas},
	storepb.Engine_SNOWFLAKE:     {omniengine.Snowflake, QueryNewACL | ColumnMasking | StatementAdvise | CreateDatabase | SyntaxCheck | ExportResolvesTables | Schemas},
	storepb.Engine_SPANNER:       {omniengine.Spanner, QueryNewACL | ColumnMasking | Schemas},
	storepb.Engine_STARROCKS:     {omniengine.StarRocks, CreateDatabase},
	storepb.Engine_TIDB:          {omniengine.TiDB, QueryNewACL | ColumnMasking | StatementAdvise | StatementReport | CreateDatabase | SyntaxCheck | DiffMetadata | ExportResolvesTables | ExportOtherDatabases},
	storepb.Engine_TRINO:         {omniengine.Trino, ColumnMasking | Schemas},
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

// SupportsMasking reports whether Bytebase offers any data masking for e.
func SupportsMasking(e storepb.Engine) bool {
	return Supports(e, ColumnMasking) || Supports(e, DocumentMasking)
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

//nolint:revive
package common

import (
	"slices"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// The functions below are product policy: the engines each Bytebase feature is
// offered for. An engine absent from a list does not get the feature.

func EngineSupportSQLReview(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_MARIADB,
		storepb.Engine_ORACLE, storepb.Engine_OCEANBASE, storepb.Engine_SNOWFLAKE, storepb.Engine_REDSHIFT,
		storepb.Engine_MSSQL, storepb.Engine_BIGQUERY,
	}, engine)
}

// EngineSupportSDLExport reports whether GetDatabaseSDLSchema can produce an SDL dump
// for the engine. OceanBase shares MySQL's definition writer but stays excluded until
// its SDL dump is validated.
func EngineSupportSDLExport(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_POSTGRES, storepb.Engine_COCKROACHDB, storepb.Engine_MYSQL,
	}, engine)
}

func EngineSupportQueryNewACL(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_ORACLE, storepb.Engine_MSSQL,
		storepb.Engine_TIDB, storepb.Engine_SNOWFLAKE, storepb.Engine_SPANNER, storepb.Engine_BIGQUERY,
		storepb.Engine_MONGODB, storepb.Engine_ELASTICSEARCH,
	}, engine)
}

func EngineSupportMasking(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_ORACLE, storepb.Engine_MSSQL,
		storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB, storepb.Engine_BIGQUERY,
		storepb.Engine_SPANNER, storepb.Engine_REDSHIFT, storepb.Engine_CASSANDRA, storepb.Engine_TRINO,
		storepb.Engine_SNOWFLAKE,
	}, engine)
}

func EngineSupportStatementAdvise(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_POSTGRES, storepb.Engine_ORACLE,
		storepb.Engine_OCEANBASE, storepb.Engine_SNOWFLAKE, storepb.Engine_MSSQL, storepb.Engine_DYNAMODB,
		storepb.Engine_COCKROACHDB, storepb.Engine_REDSHIFT, storepb.Engine_MARIADB, storepb.Engine_BIGQUERY,
	}, engine)
}

func EngineSupportStatementReport(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_OCEANBASE,
		storepb.Engine_ORACLE, storepb.Engine_MSSQL, storepb.Engine_MARIADB, storepb.Engine_REDSHIFT,
		storepb.Engine_COCKROACHDB,
	}, engine)
}

func EngineSupportCreateDatabase(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_MSSQL, storepb.Engine_SNOWFLAKE,
		storepb.Engine_CLICKHOUSE, storepb.Engine_MONGODB, storepb.Engine_TIDB, storepb.Engine_OCEANBASE,
		storepb.Engine_REDSHIFT, storepb.Engine_MARIADB, storepb.Engine_STARROCKS, storepb.Engine_HIVE,
		storepb.Engine_COCKROACHDB, storepb.Engine_DORIS,
	}, engine)
}

// EngineSupportQuerySpanPlainField reports whether masking trusts a span
// result's IsPlainField, fully masking a masked column read through an expression.
func EngineSupportQuerySpanPlainField(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_MYSQL, storepb.Engine_OCEANBASE, storepb.Engine_MARIADB,
	}, engine)
}

func EngineSupportSyntaxCheck(engine storepb.Engine) bool {
	return slices.Contains([]storepb.Engine{
		storepb.Engine_TIDB, storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE,
		storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT, storepb.Engine_ORACLE, storepb.Engine_SNOWFLAKE,
		storepb.Engine_MSSQL, storepb.Engine_DYNAMODB, storepb.Engine_COCKROACHDB,
	}, engine)
}

// BackupDatabaseNameOfEngine returns the database prior backups are written
// to, or on PostgreSQL the schema. Oracle's name is uppercase, as an unquoted
// Oracle identifier folds to it.
func BackupDatabaseNameOfEngine(engine storepb.Engine) string {
	if engine == storepb.Engine_ORACLE {
		return "BBDATAARCHIVE"
	}
	return "bbdataarchive"
}

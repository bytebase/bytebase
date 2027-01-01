package parser

import (
	"slices"
	"strings"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/bytebase/omni/review"
	"github.com/bytebase/omni/v1review"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// A contract omni changes stops matching the engine's value without a build error.
func TestEngineCapabilities(t *testing.T) {
	for _, tc := range []struct {
		contract string
		has      func(storepb.Engine) bool
		want     string
	}{
		{"Splitter", has[omnianalysis.Splitter], "BIGQUERY CASSANDRA CLICKHOUSE COCKROACHDB COSMOSDB DATABRICKS DORIS DYNAMODB ELASTICSEARCH HIVE MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"Parser", has[omnianalysis.Parser], "BIGQUERY CASSANDRA COCKROACHDB DATABRICKS DORIS DYNAMODB MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"StatementClassifier", has[omnianalysis.StatementClassifier], "BIGQUERY COCKROACHDB DATABRICKS MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SPANNER TIDB"},
		{"StatementRanger", has[omnianalysis.StatementRanger], "DATABRICKS DORIS ELASTICSEARCH MONGODB POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB"},
		{"Diagnoser", has[omnianalysis.Diagnoser], "BIGQUERY CLICKHOUSE COCKROACHDB DATABRICKS DORIS ELASTICSEARCH MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"QueryValidator", HasQueryValidator, "BIGQUERY CASSANDRA CLICKHOUSE COCKROACHDB COSMOSDB DATABRICKS DORIS DYNAMODB HIVE MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDIS REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"Explainer", has[omnianalysis.Explainer], "CLICKHOUSE COCKROACHDB DATABRICKS DORIS HIVE MARIADB MONGODB MYSQL OCEANBASE POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB TRINO"},
		{"QuerySpanResolver", has[omnianalysis.QuerySpanResolver], "BIGQUERY CASSANDRA COCKROACHDB COSMOSDB DATABRICKS DORIS ELASTICSEARCH MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"ChangeExtractor", has[omnianalysis.ChangeExtractor], "COCKROACHDB DATABRICKS DORIS MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT STARROCKS TIDB"},
		{"BackupGenerator", has[omnianalysis.BackupGenerator], "MARIADB MSSQL MYSQL ORACLE POSTGRES TIDB"},
		{"DatabaseCreator", has[omnianalysis.DatabaseCreator], "CLICKHOUSE COCKROACHDB DATABRICKS DORIS HIVE MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB"},
		{"LiteralWriter", has[omnianalysis.LiteralWriter], "CLICKHOUSE DATABRICKS MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER TIDB"},
		{"Completer", has[omnianalysis.Completer], "CLICKHOUSE COCKROACHDB DATABRICKS DORIS DYNAMODB MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB TRINO"},
		{"MetadataUpgrader", has[omnianalysis.MetadataUpgrader], "MARIADB MYSQL OCEANBASE"},
		{"review.Reviewer", has[review.Reviewer], "MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES SNOWFLAKE TIDB"},
		{"v1review.Reviewer", has[v1review.Reviewer], "BIGQUERY MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE TIDB"},
	} {
		var got []string
		for number, name := range storepb.Engine_name {
			if tc.has(storepb.Engine(number)) {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		require.Equal(t, tc.want, strings.Join(got, " "), tc.contract)
	}
}

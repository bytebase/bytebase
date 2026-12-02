package base

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// A forked engine reads only its own omni tree.
func TestEnginesAreTheirOwn(t *testing.T) {
	trees := map[storepb.Engine]string{storepb.Engine_POSTGRES: "pg", storepb.Engine_MONGODB: "mongo"}
	for engine, values := range engines {
		tree := trees[engine]
		if tree == "" {
			tree = strings.ToLower(engine.String())
		}
		for _, value := range values {
			path := reflect.TypeOf(value).PkgPath() + "/"
			require.True(t, strings.HasPrefix(path, "github.com/bytebase/omni/"+tree+"/"), "%s reads %s", engine, path)
		}
	}
}

// A contract omni changes stops matching the engine's value without a build error.
func TestEngineCapabilities(t *testing.T) {
	for _, tc := range []struct {
		contract string
		has      func(storepb.Engine) bool
		want     string
	}{
		{"Splitter", has[omnianalysis.Splitter], "BIGQUERY CASSANDRA CLICKHOUSE COCKROACHDB DATABRICKS DORIS DYNAMODB HIVE MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"StrictSplitter", has[omnianalysis.StrictSplitter], "COSMOSDB ELASTICSEARCH MONGODB"},
		{"Parser", has[omnianalysis.Parser], "BIGQUERY CASSANDRA COCKROACHDB DORIS DYNAMODB MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"StatementClassifier", has[omnianalysis.StatementClassifier], "BIGQUERY COCKROACHDB MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SPANNER TIDB"},
		{"StatementRanger", has[omnianalysis.StatementRanger], "DORIS ELASTICSEARCH MONGODB POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB"},
		{"Diagnoser", has[omnianalysis.Diagnoser], "BIGQUERY CLICKHOUSE COCKROACHDB DORIS ELASTICSEARCH MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"QueryValidator", HasQueryValidator, "BIGQUERY CASSANDRA CLICKHOUSE COCKROACHDB COSMOSDB DORIS DYNAMODB HIVE MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDIS REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"Explainer", HasExplainStatement, "CLICKHOUSE COCKROACHDB DATABRICKS DORIS HIVE MARIADB MONGODB MYSQL OCEANBASE POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB TRINO"},
		{"QuerySpanResolver", has[omnianalysis.QuerySpanResolver], "BIGQUERY CASSANDRA COCKROACHDB DORIS MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB TRINO"},
		{"ChangeExtractor", has[omnianalysis.ChangeExtractor], "COCKROACHDB DORIS MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT STARROCKS TIDB"},
		{"BackupGenerator", HasBackupGenerator, "MARIADB MSSQL MYSQL ORACLE POSTGRES TIDB"},
		{"RestoreGenerator", has[omnianalysis.RestoreGenerator], "MARIADB MSSQL MYSQL ORACLE POSTGRES TIDB"},
		{"BackupCommenter", has[omnianalysis.BackupCommenter], "MARIADB MSSQL MYSQL ORACLE POSTGRES TIDB"},
		{"DatabaseCreator", has[omnianalysis.DatabaseCreator], "CLICKHOUSE COCKROACHDB DORIS HIVE MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER STARROCKS TIDB"},
		{"LiteralWriter", has[omnianalysis.LiteralWriter], "CLICKHOUSE MARIADB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE SPANNER TIDB"},
		{"Completer", HasCompleter, "CLICKHOUSE COCKROACHDB DORIS DYNAMODB MARIADB MONGODB MSSQL MYSQL OCEANBASE ORACLE POSTGRES REDSHIFT SNOWFLAKE STARROCKS TIDB TRINO"},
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

package engines

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// A new engine needs a row in engines, with a decision for each feature;
// raise the count once it has one.
func TestEveryEngineHasARow(t *testing.T) {
	require.Len(t, storepb.Engine_name, 25)
	require.Len(t, engines, 24)
}

// Every engine but ENGINE_UNSPECIFIED has the omni identity of its own name.
func TestKind(t *testing.T) {
	for number, name := range storepb.Engine_name {
		engine := storepb.Engine(number)
		if engine == storepb.Engine_ENGINE_UNSPECIFIED {
			require.Zero(t, Kind(engine))
			continue
		}
		require.Equal(t, name, Kind(engine).String())
	}
}

func TestBackupDatabaseNameMariaDB(t *testing.T) {
	require.Equal(t, "bbdataarchive", BackupDatabaseName(storepb.Engine_MARIADB))
}

// OceanBase shares MySQL's SDL writer but stays excluded until its SDL dump is validated.
func TestSupportsSDLExport(t *testing.T) {
	supported := map[storepb.Engine]bool{storepb.Engine_MYSQL: true, storepb.Engine_POSTGRES: true, storepb.Engine_COCKROACHDB: true}
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		require.Equal(t, supported[engine], Supports(engine, SDLExport), engine)
	}
}

func TestSupportsProductEngineLists(t *testing.T) {
	supported := map[Feature][]storepb.Engine{
		Ghost: {storepb.Engine_MYSQL, storepb.Engine_MARIADB},
		PredicateColumnsCheck: {
			storepb.Engine_MSSQL, storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_CASSANDRA,
			storepb.Engine_OCEANBASE, storepb.Engine_TIDB, storepb.Engine_ORACLE, storepb.Engine_SNOWFLAKE, storepb.Engine_REDSHIFT, storepb.Engine_TRINO,
		},
		DiffMetadata:    {storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_TIDB, storepb.Engine_ORACLE, storepb.Engine_MSSQL},
		NeonVendor:      {storepb.Engine_POSTGRES},
		OwnershipChecks: {storepb.Engine_POSTGRES},
		ExportResolvesTables: {
			storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB,
			storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT, storepb.Engine_ORACLE, storepb.Engine_SNOWFLAKE, storepb.Engine_MSSQL,
		},
		ExportOtherDatabases: {storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB},
		ExportUnvalidated:    {storepb.Engine_MYSQL},
	}
	for feature, list := range supported {
		for value := range storepb.Engine_name {
			engine := storepb.Engine(value)
			require.Equal(t, slices.Contains(list, engine), Supports(engine, feature), "%d %v", feature, engine)
		}
	}
}

func TestExportDefaultSchema(t *testing.T) {
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		want := ""
		if engine == storepb.Engine_POSTGRES || engine == storepb.Engine_REDSHIFT {
			want = "public"
		}
		require.Equal(t, want, ExportDefaultSchema(engine), engine)
	}
}

func TestPriorBackup(t *testing.T) {
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		location, schema := PriorBackup(engine)
		switch engine {
		case storepb.Engine_POSTGRES:
			require.Equal(t, BackupInSchema, location)
			require.Equal(t, "bbdataarchive", schema)
		case storepb.Engine_MSSQL:
			require.Equal(t, BackupInDatabase, location)
			require.Equal(t, "dbo", schema)
		default:
			require.Equal(t, BackupInDatabase, location, engine)
			require.Empty(t, schema, engine)
		}
	}
}

func TestLegacyHostOf(t *testing.T) {
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		want := map[storepb.Engine]LegacyHost{storepb.Engine_SPANNER: LegacyHostSpannerInstance, storepb.Engine_BIGQUERY: LegacyHostProject}[engine]
		require.Equal(t, want, LegacyHostOf(engine), engine)
	}
}

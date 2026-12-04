package engines

import (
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

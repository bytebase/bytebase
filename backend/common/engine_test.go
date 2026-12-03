//nolint:revive
package common

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// A new engine needs a decision in each feature list in engine.go; raise the
// count once they are made.
func TestEngineListsDecideEveryEngine(t *testing.T) {
	require.Len(t, storepb.Engine_name, 25)
}

func TestBackupDatabaseNameOfEngineMariaDB(t *testing.T) {
	require.Equal(t, "bbdataarchive", BackupDatabaseNameOfEngine(storepb.Engine_MARIADB))
}

// OceanBase shares MySQL's SDL writer but stays excluded until its SDL dump is validated.
func TestEngineSupportSDLExport(t *testing.T) {
	supported := map[storepb.Engine]bool{storepb.Engine_MYSQL: true, storepb.Engine_POSTGRES: true, storepb.Engine_COCKROACHDB: true}
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		require.Equal(t, supported[engine], EngineSupportSDLExport(engine), engine)
	}
}

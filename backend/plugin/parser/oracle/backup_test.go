package oracle

import (
	"context"
	"strings"
	"testing"

	"github.com/bytebase/omni/oracle/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestTransformDMLToSelectSeam(t *testing.T) {
	sql := "\nUPDATE " + strings.Repeat("a", 40) + " SET c1 = 1 WHERE id = 2;"

	// The version reaches omni: 19c allows backup table names past 30 bytes.
	backups, err := base.TransformDMLToSelect(context.Background(), storepb.Engine_ORACLE, base.TransformContext{Version: &analysis.Version{First: 19}}, sql, "HR", "BACKUP", "bb_")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	require.Greater(t, len(backups[0].TargetTableName), 30)
	require.Equal(t, &storepb.Position{Line: 2, Column: 0}, backups[0].StartPosition)
	require.Equal(t, &storepb.Position{Line: 2, Column: 70}, backups[0].EndPosition)
}

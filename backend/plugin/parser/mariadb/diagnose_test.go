package mariadb_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/mariadb"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/mysql"
)

// TestDiagnoseSeam pins that MariaDB is registered with omni's MariaDB parser,
// not MySQL's: MariaDB-only syntax passes MariaDB and fails MySQL.
func TestDiagnoseSeam(t *testing.T) {
	ctx := context.Background()
	const mariaDBOnly = "CREATE OR REPLACE TABLE t (id INT)"
	mysqlDiags, err := base.Diagnose(ctx, base.DiagnoseContext{}, storepb.Engine_MYSQL, mariaDBOnly)
	require.NoError(t, err)
	require.NotEmpty(t, mysqlDiags)
	mariadbDiags, err := base.Diagnose(ctx, base.DiagnoseContext{}, storepb.Engine_MARIADB, mariaDBOnly)
	require.NoError(t, err)
	require.Empty(t, mariadbDiags)

	badDiags, err := base.Diagnose(ctx, base.DiagnoseContext{}, storepb.Engine_MARIADB, "SELECT 1;\nSELECT FROM WHERE )(")
	require.NoError(t, err)
	require.Len(t, badDiags, 1)
	require.Equal(t, uint32(1), badDiags[0].Range.Start.Line)
}

package starrocks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestStarRocksParserAndDiagnoseSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_STARROCKS, "SELECT * FROM schema1.t1 JOIN schema2.t2 ON t1.c1 = t2.c1")
	require.NoError(t, err)
	require.Len(t, stmts, 1)
	require.NotNil(t, stmts[0].AST)

	// StarRocks registers its own fork, not Doris's: StarRocks generated-column syntax is accepted.
	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_STARROCKS, "CREATE TABLE t (a INT, b INT AS (a + 1)) DUPLICATE KEY(a) DISTRIBUTED BY HASH(a)")
	require.NoError(t, err)
	require.Empty(t, diags)

	diags, err = base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_STARROCKS, "SELECT 1;\nSELECT FROM WHERE")
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	require.Equal(t, uint32(1), diags[0].Range.Start.Line)
}

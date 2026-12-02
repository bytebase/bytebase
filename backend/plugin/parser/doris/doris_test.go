package doris

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestDorisParserAndDiagnoseSeam(t *testing.T) {
	stmts, err := base.ParseStatements(storepb.Engine_DORIS, "SELECT * FROM schema1.t1 JOIN schema2.t2 ON t1.c1 = t2.c1")
	require.NoError(t, err)
	require.Len(t, stmts, 1)
	require.NotNil(t, stmts[0].AST)

	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_DORIS, "SELECT 1;\nSELECT FROM")
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	require.Equal(t, uint32(1), diags[0].Range.Start.Line)
}

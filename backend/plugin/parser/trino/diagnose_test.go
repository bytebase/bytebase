package trino

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestDiagnoseSeam(t *testing.T) {
	diags, err := base.Diagnose(context.Background(), base.DiagnoseContext{}, storepb.Engine_TRINO, "SELECT 1;\nSELECT * FFROM users")
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	require.Equal(t, uint32(1), diags[0].Range.Start.Line)

	_, err = base.ParseStatements(storepb.Engine_TRINO, "SELECT 1;\nSELECT * FFROM users")
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, omnianalysis.Position{Line: 2, Column: 10}, syntaxErr.Position)
}

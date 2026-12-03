package base

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestExplainStatement(t *testing.T) {
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		format    ExplainFormat
		want      string
	}{
		{storepb.Engine_POSTGRES, "SELECT 1", ExplainFormatJSON, "EXPLAIN (FORMAT JSON) SELECT 1"},
	} {
		got, err := ExplainStatement(tc.engine, tc.statement, tc.format)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	_, err := ExplainStatement(storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT 1", ExplainFormatJSON)
	require.ErrorIs(t, err, omnianalysis.ErrExplainAnalyzeExecutes)
	_, err = ExplainStatement(storepb.Engine_ORACLE, "SELECT 1 FROM DUAL", ExplainFormatDefault)
	require.EqualError(t, err, "ORACLE does not plan a statement by prefixing EXPLAIN")
}

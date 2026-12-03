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
		{storepb.Engine_MYSQL, "SELECT 1", ExplainFormatJSON, "EXPLAIN FORMAT=JSON SELECT 1"},
		{storepb.Engine_TIDB, "SELECT 1", ExplainFormatJSON, "EXPLAIN FORMAT=tidb_json SELECT 1"},
		{storepb.Engine_CLICKHOUSE, "SELECT 1", ExplainFormatJSON, "EXPLAIN json = 1, indexes = 1 SELECT 1"},
		{storepb.Engine_DATABRICKS, "SELECT 1", ExplainFormatDefault, "EXPLAIN FORMATTED SELECT 1"},
		{storepb.Engine_MONGODB, "db.orders.find({a: 1})", ExplainFormatJSON, `db.orders.find({a: 1}).explain("queryPlanner")`},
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

package pg

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestExplainStatementSeam(t *testing.T) {
	got, err := base.ExplainStatement(storepb.Engine_POSTGRES, "SELECT 1", base.ExplainFormatJSON)
	require.NoError(t, err)
	require.Equal(t, "EXPLAIN (FORMAT JSON) SELECT 1", got)

	_, err = base.ExplainStatement(storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT 1", base.ExplainFormatJSON)
	require.ErrorIs(t, err, base.ErrExplainAnalyzeExecutes)
}

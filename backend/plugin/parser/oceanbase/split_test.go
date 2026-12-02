package oceanbase

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestSplitSQLSeam(t *testing.T) {
	sql := "\n  SELECT '中';\n/* empty */;\nSELECT 2;"
	list, err := base.SplitMultiSQL(storepb.Engine_OCEANBASE, sql)
	require.NoError(t, err)
	filtered := slices.DeleteFunc(list, func(s base.Statement) bool { return s.Empty })
	require.Len(t, filtered, 2)

	require.Equal(t, "\n  SELECT '中';", filtered[0].Text)
	require.Equal(t, &storepb.Position{Line: 1, Column: 1}, filtered[0].Start)
	require.Equal(t, &storepb.Position{Line: 2, Column: 14}, filtered[0].End)
	require.Equal(t, 0, filtered[0].BaseLine())
	require.Equal(t, filtered[0].Text, sql[filtered[0].Range.Start:filtered[0].Range.End])

	require.Equal(t, "\nSELECT 2;", filtered[1].Text)
	require.Equal(t, &storepb.Position{Line: 3, Column: 13}, filtered[1].Start)
	require.Equal(t, &storepb.Position{Line: 4, Column: 10}, filtered[1].End)
	require.Equal(t, filtered[1].Text, sql[filtered[1].Range.Start:filtered[1].Range.End])
}

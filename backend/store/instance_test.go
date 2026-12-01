package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestIsObjectCaseSensitive(t *testing.T) {
	for _, c := range []struct {
		engine              storepb.Engine
		lowerCaseTableNames int32
		want                bool
	}{
		{storepb.Engine_MYSQL, 0, true},
		{storepb.Engine_MYSQL, 1, false},
		{storepb.Engine_DORIS, 0, true},
		{storepb.Engine_DORIS, 1, false},
		{storepb.Engine_DORIS, 2, false},
		// StarRocks holds lower_case_table_names read-only at 0.
		{storepb.Engine_STARROCKS, 0, true},
		{storepb.Engine_SPANNER, 0, false},
		{storepb.Engine_BIGQUERY, 0, true},
	} {
		instance := &InstanceMessage{Metadata: &storepb.Instance{Engine: c.engine, MysqlLowerCaseTableNames: c.lowerCaseTableNames}}
		require.Equal(t, c.want, IsObjectCaseSensitive(instance), "%v lower_case_table_names=%d", c.engine, c.lowerCaseTableNames)
	}
}

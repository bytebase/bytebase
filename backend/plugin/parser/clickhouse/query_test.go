package clickhouse

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateQuerySeam(t *testing.T) {
	readOnly, allQuery, err := base.ValidateSQLForEditor(storepb.Engine_CLICKHOUSE, "SELECT * FROM t")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.True(t, allQuery)

	readOnly, allQuery, err = base.ValidateSQLForEditor(storepb.Engine_CLICKHOUSE, "CREATE TABLE t (a Int32) ENGINE = Memory;")
	require.NoError(t, err)
	require.False(t, readOnly)
	require.False(t, allQuery)
}

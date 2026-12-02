package oceanbase

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateSQLForEditorSeam(t *testing.T) {
	valid, allQuery, err := base.ValidateSQLForEditor(storepb.Engine_OCEANBASE, "SET max_execution_time = 1000; SELECT * FROM t;")
	require.NoError(t, err)
	require.True(t, valid)
	require.False(t, allQuery)
}

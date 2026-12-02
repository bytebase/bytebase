package starrocks

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateQuerySeam(t *testing.T) {
	readOnly, returnsData, err := base.ValidateSQLForEditor(storepb.Engine_STARROCKS, "SET time_zone = 'UTC'")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.False(t, returnsData)
}

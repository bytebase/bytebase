package cosmosdb

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateQuerySeam(t *testing.T) {
	readOnly, returnsData, err := base.ValidateSQLForEditor(storepb.Engine_COSMOSDB, "SELECT * FROM c")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.True(t, returnsData)

	readOnly, returnsData, err = base.ValidateSQLForEditor(storepb.Engine_COSMOSDB, "SELECT * FROM c WHERE c.name = 'unclosed")
	require.Error(t, err)
	require.False(t, readOnly)
	require.False(t, returnsData)
}

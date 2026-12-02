package hive

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateQuerySeam(t *testing.T) {
	readOnly, allQuery, err := base.ValidateSQLForEditor(storepb.Engine_HIVE, "WITH c AS (SELECT 1 AS x) SELECT * FROM c")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.True(t, allQuery)
}

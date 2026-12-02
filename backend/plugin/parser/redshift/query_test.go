package redshift

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestValidateSQLForEditorSeam(t *testing.T) {
	readOnly, returnsData, err := base.ValidateSQLForEditor(storepb.Engine_REDSHIFT, "SET search_path TO public")
	require.NoError(t, err)
	require.True(t, readOnly)
	require.False(t, returnsData)
}

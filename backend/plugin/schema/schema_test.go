package schema

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestUnsupportedEngineErrors(t *testing.T) {
	const missing = storepb.Engine(99913)

	_, err := GetSchemaDefinition(missing, &metadatapb.SchemaMetadata{})
	require.EqualError(t, err, "engine 99913 is not supported")

	_, err = GetDatabaseMetadata(missing, "")
	require.EqualError(t, err, "engine 99913 is not supported")

	_, err = GetMultiFileDatabaseDefinition(missing, GetDefinitionContext{}, &metadatapb.DatabaseSchemaMetadata{})
	require.EqualError(t, err, "engine 99913 is not supported for multi-file database definition")

	_, err = SDLDropAdvices(missing, "", nil, "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL drop advices")

	_, err = DiffSDLMigration(missing, "", "", "")
	require.EqualError(t, err, "engine 99913 is not supported for SDL diff migration")

	_, err = DiffMigration(missing, nil, nil)
	require.EqualError(t, err, "engine 99913 is not supported")
}

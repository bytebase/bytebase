package schema

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/store/model"
)

type fakeSDLMigrator struct {
	request  omnianalysis.SDLMigrationRequest
	findings []omnianalysis.SDLFinding
}

func (f *fakeSDLMigrator) SDLMigration(_ context.Context, request omnianalysis.SDLMigrationRequest) (string, error) {
	f.request = request
	return "migration", nil
}

func (f *fakeSDLMigrator) SDLChanges(_ context.Context, request omnianalysis.SDLMigrationRequest) ([]omnianalysis.SDLFinding, error) {
	f.request = request
	return f.findings, nil
}

func TestOmniSDLDropAdvices(t *testing.T) {
	const engine = storepb.Engine_MYSQL
	migrator := &fakeSDLMigrator{findings: []omnianalysis.SDLFinding{
		omnianalysis.SDLDropFinding("drop t"),
		omnianalysis.SDLReplaceFinding("replace f"),
		{Code: omnianalysis.SDLUnsupportedVersion, Error: true, Title: "old", Content: "too old"},
	}}
	current := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
		Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}}},
	}}}, nil, nil, engine, true)
	sdl, err := MetadataToSDL(engine, current)
	require.NoError(t, err)
	require.Contains(t, sdl, "CREATE TABLE `t`")

	advices, err := omniSDLDropAdvices(engine, migrator, "archive")("target", current, "8.0")
	require.NoError(t, err)
	require.Equal(t, sdl, migrator.request.Source)
	require.Equal(t, "target", migrator.request.Target)
	require.Equal(t, "app", migrator.request.Current.Name)
	require.True(t, migrator.request.Current.ObjectCaseSensitive)
	require.Equal(t, "8.0", migrator.request.EngineVersion)
	require.Equal(t, []string{"archive"}, migrator.request.SkipSchemas)
	require.Equal(t, []*storepb.Advice{
		{Status: storepb.Advice_WARNING, Code: code.SDLDropOperation.Int32(), Title: "DROP operation detected", Content: "drop t"},
		{Status: storepb.Advice_WARNING, Code: code.SDLReplaceOperation.Int32(), Title: "CREATE OR REPLACE operation detected", Content: "replace f"},
		{Status: storepb.Advice_ERROR, Code: code.Unsupported.Int32(), Title: "old", Content: "too old"},
	}, advices)

	sql, err := omniSDLMigration(migrator)("a", "b", "", nil)
	require.NoError(t, err)
	require.Equal(t, "migration", sql)
	require.Nil(t, migrator.request.Current)
}

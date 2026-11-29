package schema

import (
	"context"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/store/model"
)

var sdlFindingCodes = map[omnianalysis.SDLFindingCode]code.Code{
	omnianalysis.SDLDropOperation:      code.SDLDropOperation,
	omnianalysis.SDLReplaceOperation:   code.SDLReplaceOperation,
	omnianalysis.SDLUnsupportedVersion: code.Unsupported,
}

// OmniSDLMigration returns a DiffSDLMigration capability backed by an omni
// engine's SDL migrator. skipSchemas are left out of the migration.
func OmniSDLMigration(migrator omnianalysis.SDLMigrator, skipSchemas ...string) func(sourceSDL, targetSDL, engineVersion string, current *model.DatabaseMetadata) (string, error) {
	return func(sourceSDL, targetSDL, engineVersion string, current *model.DatabaseMetadata) (string, error) {
		return migrator.SDLMigration(context.Background(), omnianalysis.SDLMigrationRequest{
			Source:        sourceSDL,
			Target:        targetSDL,
			Current:       omniDatabase(current),
			EngineVersion: engineVersion,
			SkipSchemas:   skipSchemas,
		})
	}
}

// OmniSDLDropAdvices returns an SDLDropAdvices capability backed by an omni
// engine's SDL migrator, diffing the current schema's SDL against the user's.
func OmniSDLDropAdvices(engine storepb.Engine, migrator omnianalysis.SDLMigrator, skipSchemas ...string) func(userSDLText string, currentSchema *model.DatabaseMetadata, engineVersion string) ([]*storepb.Advice, error) {
	return func(userSDLText string, currentSchema *model.DatabaseMetadata, engineVersion string) ([]*storepb.Advice, error) {
		sourceSDL, err := MetadataToSDL(engine, currentSchema)
		if err != nil {
			return nil, err
		}
		findings, err := migrator.SDLChanges(context.Background(), omnianalysis.SDLMigrationRequest{
			Source:        sourceSDL,
			Target:        userSDLText,
			Current:       omniDatabase(currentSchema),
			EngineVersion: engineVersion,
			SkipSchemas:   skipSchemas,
		})
		if err != nil {
			return nil, err
		}
		var advices []*storepb.Advice
		for _, finding := range findings {
			status := storepb.Advice_WARNING
			if finding.Error {
				status = storepb.Advice_ERROR
			}
			advices = append(advices, &storepb.Advice{
				Status:  status,
				Code:    sdlFindingCodes[finding.Code].Int32(),
				Title:   finding.Title,
				Content: finding.Content,
			})
		}
		return advices, nil
	}
}

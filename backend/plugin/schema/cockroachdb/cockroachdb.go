// Package cockroachdb implements Bytebase's schema contracts for CockroachDB on
// top of omni's CockroachDB catalog, which renders the database, multi-file
// and per-object definitions and generates the metadata and SDL migrations.
// Bytebase keeps the registry wiring.
package cockroachdb

import (
	"github.com/bytebase/omni/cockroachdb/catalog"
	metadatapb "github.com/bytebase/omni/metadata"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

func init() {
	schema.Register(schema.Engine{
		Definitions: schema.Definitions{
			Database:          GetDatabaseDefinition,
			Schema:            catalog.SchemaDefinition,
			Table:             catalog.TableDefinition,
			View:              catalog.ViewDefinition,
			MaterializedView:  catalog.MaterializedViewDefinition,
			Function:          catalog.FunctionDefinition,
			Sequence:          catalog.SequenceDefinition,
			MultiFileDatabase: GetMultiFileDatabaseDefinition,
		},
		DiffSDLMigration:      schema.OmniSDLMigration(catalog.Engine),
		DiffMetadataMigration: schema.OmniMetadataMigration(catalog.Engine),
		SDLDropAdvices:        schema.OmniSDLDropAdvices(storepb.Engine_COCKROACHDB, catalog.Engine),
	}, storepb.Engine_COCKROACHDB)
}

// GetDatabaseDefinition renders metadata through omni's
// catalog.DatabaseDefinition. CockroachDB has no backup schema, so
// SkipBackupSchema leaves nothing out.
func GetDatabaseDefinition(ctx schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return catalog.DatabaseDefinition(metadata, catalog.DefinitionOptions{
		PrintHeader: ctx.PrintHeader,
		SDLFormat:   ctx.SDLFormat,
	})
}

// GetMultiFileDatabaseDefinition renders metadata through omni's
// catalog.MultiFileDefinition.
func GetMultiFileDatabaseDefinition(_ schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (*schema.MultiFileSchemaResult, error) {
	files, err := catalog.MultiFileDefinition(metadata)
	if err != nil {
		return nil, err
	}
	result := &schema.MultiFileSchemaResult{}
	if files != nil {
		result.Files = make([]schema.File, 0, len(files))
		for _, file := range files {
			result.Files = append(result.Files, schema.File{Name: file.Name, Content: file.Content})
		}
	}
	return result, nil
}

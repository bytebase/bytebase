package schema

import (
	metadatapb "github.com/bytebase/omni/metadata"
	pgcatalog "github.com/bytebase/omni/pg/catalog"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

var pgBackupSchema = common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)

func pgDatabaseDefinition(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return pgcatalog.DatabaseDefinition(pgDefinitionMetadata(ctx, metadata), pgcatalog.DefinitionOptions{
		PrintHeader: ctx.PrintHeader,
		SDLFormat:   ctx.SDLFormat,
	})
}

func pgMultiFileDatabaseDefinition(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (*MultiFileSchemaResult, error) {
	return multiFileResult(pgcatalog.MultiFileDefinition(pgDefinitionMetadata(ctx, metadata)))
}

func pgDefinitionMetadata(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	if !ctx.SkipBackupSchema {
		return metadata
	}
	filtered := &metadatapb.DatabaseSchemaMetadata{
		Extensions:    metadata.Extensions,
		EventTriggers: metadata.EventTriggers,
	}
	for _, schema := range metadata.Schemas {
		if schema.Name != pgBackupSchema {
			filtered.Schemas = append(filtered.Schemas, schema)
		}
	}
	return filtered
}

package schema

import (
	metadatapb "github.com/bytebase/omni/metadata"
	pgcatalog "github.com/bytebase/omni/pg/catalog"
	"google.golang.org/protobuf/proto"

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

// pgDefinitionMetadata drops the backup schema when asked and repairs legacy
// metadata on a clone: the caller's metadata is often the shared pointer
// store.dbSchemaCache returns.
func pgDefinitionMetadata(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	if ctx.SkipBackupSchema {
		filtered := &metadatapb.DatabaseSchemaMetadata{
			Extensions:    metadata.Extensions,
			EventTriggers: metadata.EventTriggers,
		}
		for _, schema := range metadata.Schemas {
			if schema.Name != pgBackupSchema {
				filtered.Schemas = append(filtered.Schemas, schema)
			}
		}
		metadata = filtered
	}
	metadata = proto.CloneOf(metadata)
	// An older sync stored expression index keys without their outer parens
	// (BYT-9261). Remove this once a migrator has rewritten db_schema.metadata
	// and that release has shipped for 30+ days.
	pgcatalog.CanonicalizeIndexExpressions(metadata)
	return metadata
}

// Package pg implements Bytebase's schema contracts for PostgreSQL on top of
// omni's pg catalog. The catalog owns the database, multi-file and per-object
// definitions, the SDL and metadata diffs, their drop warnings and the DDL
// walk-through. Bytebase keeps the registry wiring, the backup-schema filter
// and the decision to repair legacy index expressions on read.
package pg

import (
	"google.golang.org/protobuf/proto"

	metadatapb "github.com/bytebase/omni/metadata"
	pganalysis "github.com/bytebase/omni/pg/analysis"
	"github.com/bytebase/omni/pg/catalog"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

var backupSchema = common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)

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
		DiffSDLMigration:      schema.OmniSDLMigration(pganalysis.Engine, backupSchema),
		DiffMetadataMigration: schema.OmniMetadataMigration(pganalysis.Engine, backupSchema),
		SDLDropAdvices:        schema.OmniSDLDropAdvices(storepb.Engine_POSTGRES, pganalysis.Engine, backupSchema),
	}, storepb.Engine_POSTGRES)
	schema.Register(schema.Engine{
		WalkThrough: schema.OmniWalkThrough(storepb.Engine_POSTGRES, pganalysis.Engine),
	}, storepb.Engine_POSTGRES)
}

// GetDatabaseDefinition renders metadata through omni's catalog.DatabaseDefinition
// after dropping the backup schema when asked and repairing legacy metadata.
func GetDatabaseDefinition(ctx schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return catalog.DatabaseDefinition(prepareDefinitionMetadata(ctx, metadata), catalog.DefinitionOptions{
		PrintHeader: ctx.PrintHeader,
		SDLFormat:   ctx.SDLFormat,
	})
}

// GetMultiFileDatabaseDefinition renders metadata through omni's
// catalog.MultiFileDefinition, prepared as GetDatabaseDefinition prepares it.
func GetMultiFileDatabaseDefinition(ctx schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (*schema.MultiFileSchemaResult, error) {
	files, err := catalog.MultiFileDefinition(prepareDefinitionMetadata(ctx, metadata))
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

func prepareDefinitionMetadata(ctx schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	metadata = filterBackupSchemaIfNecessary(ctx, metadata)

	// Clone before mutating: the caller's *DatabaseSchemaMetadata is often a
	// shared pointer returned from store.dbSchemaCache (see
	// backend/store/model/database.go:GetProto), so concurrent callers could
	// race on in-place normalization writes below.
	metadata = proto.CloneOf(metadata)

	// An older sync stored expression index keys without their outer parens
	// (BYT-9261). Remove this once a migrator has rewritten db_schema.metadata
	// and that release has shipped for 30+ days.
	catalog.CanonicalizeIndexExpressions(metadata)
	return metadata
}

func filterBackupSchemaIfNecessary(ctx schema.GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	if !ctx.SkipBackupSchema {
		return metadata
	}

	filtered := &metadatapb.DatabaseSchemaMetadata{
		Extensions:    metadata.Extensions,
		EventTriggers: metadata.EventTriggers,
	}
	for _, schema := range metadata.Schemas {
		if schema.Name == backupSchema {
			continue
		}
		filtered.Schemas = append(filtered.Schemas, schema)
	}
	return filtered
}

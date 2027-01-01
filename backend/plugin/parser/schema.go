package parser

import (
	"context"
	"slices"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func notSupportedError(engine storepb.Engine, feature string) error {
	if feature == "" {
		return errors.Errorf("engine %s is not supported", engine)
	}
	return errors.Errorf("engine %s is not supported for %s", engine, feature)
}

// backupSchemas are the schemas holding Bytebase's backups, which SDL and
// migrations leave out.
func backupSchemas(engine storepb.Engine) []string {
	if location, schema := engines.PriorBackup(engine); location == engines.BackupInSchema {
		return []string{schema}
	}
	return nil
}

// Definitions returns the engine's DDL writers, nil for one it does not offer.
func Definitions(engine storepb.Engine) omnianalysis.Definitions {
	if definer, ok := Capability[omnianalysis.Definer](engine); ok {
		return definer.Definitions()
	}
	return omnianalysis.Definitions{}
}

// GetDatabaseDefinition returns the DDL that recreates the database, backup schema included.
func GetDatabaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return databaseDefinition(engine, metadata, omnianalysis.DefinitionOptions{})
}

func databaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata, options omnianalysis.DefinitionOptions) (string, error) {
	define := Definitions(engine).Database
	if define == nil {
		return "", notSupportedError(engine, "")
	}
	return define(metadata, options)
}

// GetMultiFileDatabaseDefinition returns the database's SDL as a file per object,
// without the backup schema.
func GetMultiFileDatabaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) ([]omnianalysis.SDLFile, error) {
	define := Definitions(engine).MultiFile
	if define == nil {
		return nil, notSupportedError(engine, "multi-file database definition")
	}
	return define(omnianalysis.WithoutSchemas(metadata, backupSchemas(engine)))
}

// CheckSDL returns the advices on each declarative schema file, or nil for an
// engine whose declarative releases are not checked.
func CheckSDL(engine storepb.Engine, files []omnianalysis.SDLFile) [][]*storepb.Advice {
	checker, ok := Capability[omnianalysis.SDLChecker](engine)
	if !ok {
		return nil
	}
	advices := [][]*storepb.Advice{}
	for _, findings := range checker.CheckSDL(files) {
		advices = append(advices, sdlAdvices(findings))
	}
	return advices
}

// SDLMigration computes the migration SQL from a user-provided SDL text and the
// current database schema. It converts the current metadata to SDL, then diffs
// against the user SDL. engineVersion is the target server's version string (e.g.
// "8.0.32"); MySQL returns an error for a server older than 8.0, and other engines
// ignore it.
func SDLMigration(engine storepb.Engine, userSDLText string, currentSchema *store.DatabaseMetadata, engineVersion string) (string, error) {
	migrator, ok := Capability[omnianalysis.SDLMigrator](engine)
	if !ok {
		return "", notSupportedError(engine, "SDL migration")
	}
	sourceSDL, err := MetadataToSDL(engine, currentSchema)
	if err != nil {
		return "", errors.Wrap(err, "failed to convert current schema to SDL")
	}
	return migrator.SDLMigration(context.Background(), omnianalysis.SDLMigrationRequest{
		Source:        sourceSDL,
		Target:        userSDLText,
		Current:       currentSchema.Omni(),
		EngineVersion: engineVersion,
		SkipSchemas:   backupSchemas(engine),
	})
}

// SDLDropAdvices analyzes the SDL migration for destructive operations and returns warnings.
// engineVersion is the target server's version string; MySQL reports a server older
// than 8.0 as an error advice, and other engines ignore it.
func SDLDropAdvices(engine storepb.Engine, userSDLText string, currentSchema *store.DatabaseMetadata, engineVersion string) ([]*storepb.Advice, error) {
	migrator, ok := Capability[omnianalysis.SDLMigrator](engine)
	if !ok {
		return nil, notSupportedError(engine, "SDL drop advices")
	}
	sourceSDL, err := MetadataToSDL(engine, currentSchema)
	if err != nil {
		return nil, err
	}
	findings, err := migrator.SDLChanges(context.Background(), omnianalysis.SDLMigrationRequest{
		Source:        sourceSDL,
		Target:        userSDLText,
		Current:       currentSchema.Omni(),
		EngineVersion: engineVersion,
		SkipSchemas:   backupSchemas(engine),
	})
	if err != nil {
		return nil, err
	}
	return sdlAdvices(findings), nil
}

func sdlAdvices(findings []omnianalysis.SDLFinding) []*storepb.Advice {
	var advices []*storepb.Advice
	for _, finding := range findings {
		advice := &storepb.Advice{
			Status:  adviceStatus(finding.Error),
			Code:    int32(finding.Code),
			Title:   finding.Title,
			Content: finding.Content,
		}
		if finding.Line > 0 {
			advice.StartPosition = &storepb.Position{Line: int32(finding.Line)}
		}
		advices = append(advices, advice)
	}
	return advices
}

func adviceStatus(isError bool) storepb.Advice_Status {
	if isError {
		return storepb.Advice_ERROR
	}
	return storepb.Advice_WARNING
}

// UpgradedMetadata returns meta in the form today's sync stores, for a snapshot
// an older one may have stored. It leaves meta, which readers share, as it is.
func UpgradedMetadata(engine storepb.Engine, meta *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	upgrader, ok := Capability[omnianalysis.MetadataUpgrader](engine)
	if !ok || !holdsEventStatement(meta) {
		return meta
	}
	upgraded := proto.CloneOf(meta)
	upgrader.UpgradeMetadata(upgraded)
	return upgraded
}

// holdsEventStatement reports whether an older sync stored an event as its
// CREATE EVENT, the one form a MetadataUpgrader changes.
func holdsEventStatement(meta *metadatapb.DatabaseSchemaMetadata) bool {
	return slices.ContainsFunc(meta.GetSchemas(), func(schema *metadatapb.SchemaMetadata) bool {
		return slices.ContainsFunc(schema.GetEvents(), func(event *metadatapb.EventMetadata) bool {
			return event.GetDefinition() != ""
		})
	})
}

// DiffMigration computes the migration SQL between two database metadata states,
// for a server of engineVersion ("" when unknown).
func DiffMigration(engine storepb.Engine, oldSchema, newSchema *store.DatabaseMetadata, engineVersion string) (string, error) {
	migrator, ok := Capability[omnianalysis.MetadataMigrator](engine)
	if !ok {
		return "", notSupportedError(engine, "")
	}
	return migrator.MetadataMigration(context.Background(), omnianalysis.MetadataMigrationRequest{
		From:          oldSchema.Omni(),
		To:            newSchema.Omni(),
		EngineVersion: engineVersion,
		SkipSchemas:   backupSchemas(engine),
	})
}

// MetadataToSDL returns the database's SDL, without the backup schema.
func MetadataToSDL(engine storepb.Engine, meta *store.DatabaseMetadata) (string, error) {
	if meta.GetProto() == nil {
		return "", nil
	}
	return databaseDefinition(engine, omnianalysis.WithoutSchemas(meta.GetProto(), backupSchemas(engine)), omnianalysis.DefinitionOptions{SDLFormat: true})
}

// HasWalkThrough reports whether WalkThrough simulates engine's scripts.
func HasWalkThrough(engine storepb.Engine) bool {
	_, ok := Capability[omnianalysis.WalkThrougher](engine)
	return ok
}

// WalkThrough simulates script, whose statements are given parsed, on d, and returns
// the first problem it finds. It replaces d with the schema after the script
// when the walk-through returns one.
func WalkThrough(ctx context.Context, engine storepb.Engine, script, sessionUser, engineVersion string, d *store.DatabaseMetadata, statements []omnianalysis.ParsedStatement) *storepb.Advice {
	walker, ok := Capability[omnianalysis.WalkThrougher](engine)
	if !ok {
		return nil
	}
	result := walker.WalkThrough(ctx, omnianalysis.WalkThroughRequest{
		Database:      d.Omni(),
		Script:        script,
		SessionUser:   sessionUser,
		EngineVersion: engineVersion,
	}, statements)
	if result.Database != nil {
		d.ReplaceFrom(store.NewDatabaseMetadata(result.Database.Metadata, nil, d.GetConfig(), engine, result.Database.ObjectCaseSensitive))
	}
	finding := result.Finding
	if finding == nil {
		return nil
	}
	start := StorePosition(finding.Start)
	if finding.Statement >= 0 {
		start = &storepb.Position{}
		if finding.Statement < len(statements) {
			start = StorePosition(omnianalysis.PositionAt(script, statements[finding.Statement].Start))
		}
	}
	return &storepb.Advice{
		Status:        adviceStatus(finding.Error),
		Code:          int32(finding.Code),
		Title:         finding.Title,
		Content:       finding.Content,
		StartPosition: start,
	}
}

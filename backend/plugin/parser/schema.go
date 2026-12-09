package parser

import (
	"context"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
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

// ObjectDefinitions returns the engine's renderer of each kind of object, nil
// for a kind it does not render.
func ObjectDefinitions(engine storepb.Engine) omnianalysis.ObjectDefinitions {
	if definer, ok := Capability[omnianalysis.ObjectDefiner](engine); ok {
		return definer.ObjectDefinitions()
	}
	return omnianalysis.ObjectDefinitions{}
}

func definition[O any](engine storepb.Engine, render func(string, O) (string, error), schemaName string, object O) (string, error) {
	if render == nil {
		return "", notSupportedError(engine, "")
	}
	return render(schemaName, object)
}

func GetSequenceDefinition(engine storepb.Engine, schemaName string, sequence *metadatapb.SequenceMetadata) (string, error) {
	return definition(engine, ObjectDefinitions(engine).Sequence, schemaName, sequence)
}

func GetFunctionDefinition(engine storepb.Engine, schemaName string, function *metadatapb.FunctionMetadata) (string, error) {
	return definition(engine, ObjectDefinitions(engine).Function, schemaName, function)
}

func GetProcedureDefinition(engine storepb.Engine, schemaName string, procedure *metadatapb.ProcedureMetadata) (string, error) {
	return definition(engine, ObjectDefinitions(engine).Procedure, schemaName, procedure)
}

func GetMaterializedViewDefinition(engine storepb.Engine, schemaName string, view *metadatapb.MaterializedViewMetadata) (string, error) {
	return definition(engine, ObjectDefinitions(engine).MaterializedView, schemaName, view)
}

func GetViewDefinition(engine storepb.Engine, schemaName string, view *metadatapb.ViewMetadata) (string, error) {
	return definition(engine, ObjectDefinitions(engine).View, schemaName, view)
}

func GetTableDefinition(engine storepb.Engine, schemaName string, table *metadatapb.TableMetadata, sequences []*metadatapb.SequenceMetadata) (string, error) {
	render := ObjectDefinitions(engine).Table
	if render == nil {
		return "", notSupportedError(engine, "")
	}
	return render(schemaName, table, sequences)
}

func GetSchemaDefinition(engine storepb.Engine, schema *metadatapb.SchemaMetadata) (string, error) {
	definer, ok := Capability[omnianalysis.SchemaDefiner](engine)
	if !ok {
		return "", notSupportedError(engine, "")
	}
	return definer.SchemaDefinition(schema)
}

// GetDatabaseDefinition returns the DDL that recreates the database, backup schema included.
func GetDatabaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return databaseDefinition(engine, metadata, omnianalysis.DefinitionOptions{})
}

func databaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata, options omnianalysis.DefinitionOptions) (string, error) {
	definer, ok := Capability[omnianalysis.DatabaseDefiner](engine)
	if !ok {
		return "", notSupportedError(engine, "")
	}
	return definer.DatabaseDefinition(metadata, options)
}

// GetMultiFileDatabaseDefinition returns the database's SDL as a file per object,
// without the backup schema.
func GetMultiFileDatabaseDefinition(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) ([]omnianalysis.DefinitionFile, error) {
	definer, ok := Capability[omnianalysis.MultiFileDefiner](engine)
	if !ok {
		return nil, notSupportedError(engine, "multi-file database definition")
	}
	return definer.MultiFileDefinition(omnianalysis.WithoutSchemas(metadata, backupSchemas(engine)))
}

func GetDatabaseMetadata(engine storepb.Engine, schemaText string) (*metadatapb.DatabaseSchemaMetadata, error) {
	extractor, ok := Capability[omnianalysis.MetadataExtractor](engine)
	if !ok {
		return nil, notSupportedError(engine, "")
	}
	return extractor.ExtractMetadata(context.Background(), schemaText)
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
func SDLMigration(engine storepb.Engine, userSDLText string, currentSchema *model.DatabaseMetadata, engineVersion string) (string, error) {
	sourceSDL, err := MetadataToSDL(engine, currentSchema)
	if err != nil {
		return "", errors.Wrap(err, "failed to convert current schema to SDL")
	}
	return runSDLMigration(engine, sourceSDL, userSDLText, engineVersion, currentSchema)
}

// SDLDropAdvices analyzes the SDL migration for destructive operations and returns warnings.
// engineVersion is the target server's version string; MySQL reports a server older
// than 8.0 as an error advice, and other engines ignore it.
func SDLDropAdvices(engine storepb.Engine, userSDLText string, currentSchema *model.DatabaseMetadata, engineVersion string) ([]*storepb.Advice, error) {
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

// DiffMigration computes the migration SQL between two database metadata states.
func DiffMigration(engine storepb.Engine, oldSchema, newSchema *model.DatabaseMetadata) (string, error) {
	migrator, ok := Capability[omnianalysis.MetadataMigrator](engine)
	if !ok {
		return "", notSupportedError(engine, "")
	}
	return migrator.MetadataMigration(context.Background(), omnianalysis.MetadataMigrationRequest{
		From:        oldSchema.Omni(),
		To:          newSchema.Omni(),
		SkipSchemas: backupSchemas(engine),
	})
}

// MetadataToSDL returns the database's SDL, without the backup schema.
func MetadataToSDL(engine storepb.Engine, meta *model.DatabaseMetadata) (string, error) {
	if meta.GetProto() == nil {
		return "", nil
	}
	return databaseDefinition(engine, omnianalysis.WithoutSchemas(meta.GetProto(), backupSchemas(engine)), omnianalysis.DefinitionOptions{SDLFormat: true})
}

// DiffSDLMigration computes migration SQL between two SDL texts. engineVersion is the
// target server's version string: MySQL returns an error for a server older than 8.0,
// and other engines ignore it. Pass "" when no version is known.
func DiffSDLMigration(engine storepb.Engine, sourceSDL, targetSDL, engineVersion string) (string, error) {
	return runSDLMigration(engine, sourceSDL, targetSDL, engineVersion, nil)
}

func runSDLMigration(engine storepb.Engine, sourceSDL, targetSDL, engineVersion string, current *model.DatabaseMetadata) (string, error) {
	migrator, ok := Capability[omnianalysis.SDLMigrator](engine)
	if !ok {
		return "", notSupportedError(engine, "SDL diff migration")
	}
	return migrator.SDLMigration(context.Background(), omnianalysis.SDLMigrationRequest{
		Source:        sourceSDL,
		Target:        targetSDL,
		Current:       current.Omni(),
		EngineVersion: engineVersion,
		SkipSchemas:   backupSchemas(engine),
	})
}

// HasWalkThrough reports whether WalkThrough simulates engine's scripts.
func HasWalkThrough(engine storepb.Engine) bool {
	_, ok := Capability[omnianalysis.WalkThrougher](engine)
	return ok
}

// WalkThrough simulates script, whose statements are given parsed, on d, and returns
// the first problem it finds. It replaces d with the schema after the script
// when the walk-through returns one.
func WalkThrough(ctx context.Context, engine storepb.Engine, script, sessionUser string, d *model.DatabaseMetadata, statements []omnianalysis.ParsedStatement) *storepb.Advice {
	walker, ok := Capability[omnianalysis.WalkThrougher](engine)
	if !ok {
		return nil
	}
	result := walker.WalkThrough(ctx, omnianalysis.WalkThroughRequest{
		Database:    d.Omni(),
		Script:      script,
		SessionUser: sessionUser,
	}, statements)
	if result.Database != nil {
		d.ReplaceFrom(model.NewDatabaseMetadata(result.Database.Metadata, nil, d.GetConfig(), engine, result.Database.ObjectCaseSensitive))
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

package schema

import (
	"context"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

type GetDefinitionContext struct {
	SkipBackupSchema bool
	PrintHeader      bool
	SDLFormat        bool
}

// File represents a single file in a multi-file schema output.
type File struct {
	// Name is the file path or name (e.g., "schemas/public/tables/users.sql")
	Name string
	// Content is the file content
	Content string
}

func notSupportedError(engine storepb.Engine, feature string) error {
	if feature == "" {
		return errors.Errorf("engine %s is not supported", engine)
	}
	return errors.Errorf("engine %s is not supported for %s", engine, feature)
}

func definition[T any](engine storepb.Engine, f func(string, T) (string, error), name string, object T) (string, error) {
	if f == nil {
		return "", notSupportedError(engine, "")
	}
	return f(name, object)
}

func GetSequenceDefinition(engine storepb.Engine, sequenceName string, sequence *metadatapb.SequenceMetadata) (string, error) {
	return definition(engine, engines[engine].Sequence, sequenceName, sequence)
}

func GetFunctionDefinition(engine storepb.Engine, functionName string, function *metadatapb.FunctionMetadata) (string, error) {
	return definition(engine, engines[engine].Function, functionName, function)
}

func GetProcedureDefinition(engine storepb.Engine, procedureName string, procedure *metadatapb.ProcedureMetadata) (string, error) {
	return definition(engine, engines[engine].Procedure, procedureName, procedure)
}

func GetMaterializedViewDefinition(engine storepb.Engine, viewName string, view *metadatapb.MaterializedViewMetadata) (string, error) {
	return definition(engine, engines[engine].MaterializedView, viewName, view)
}

func GetViewDefinition(engine storepb.Engine, viewName string, view *metadatapb.ViewMetadata) (string, error) {
	return definition(engine, engines[engine].View, viewName, view)
}

func GetTableDefinition(engine storepb.Engine, tableName string, table *metadatapb.TableMetadata, sequences []*metadatapb.SequenceMetadata) (string, error) {
	f := engines[engine].Table
	if f == nil {
		return "", notSupportedError(engine, "")
	}
	return f(tableName, table, sequences)
}

func GetSchemaDefinition(engine storepb.Engine, schema *metadatapb.SchemaMetadata) (string, error) {
	f := engines[engine].Schema
	if f == nil {
		return "", notSupportedError(engine, "")
	}
	return f(schema)
}

func GetDatabaseDefinition(engine storepb.Engine, ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	f := engines[engine].Database
	if f == nil {
		return "", notSupportedError(engine, "")
	}
	return f(ctx, engines[engine].withoutBackupSchema(ctx, metadata))
}

func GetMultiFileDatabaseDefinition(engine storepb.Engine, ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) ([]File, error) {
	f := engines[engine].MultiFileDatabase
	if f == nil {
		return nil, notSupportedError(engine, "multi-file database definition")
	}
	return f(engines[engine].withoutBackupSchema(ctx, metadata))
}

func GetDatabaseMetadata(engine storepb.Engine, schemaText string) (*metadatapb.DatabaseSchemaMetadata, error) {
	extractor, ok := engines[engine].omni.(omnianalysis.MetadataExtractor)
	if !ok {
		return nil, notSupportedError(engine, "")
	}
	return extractor.ExtractMetadata(context.Background(), schemaText)
}

// CheckSDL returns the advices on each declarative schema file, or nil for an
// engine whose declarative releases are not checked.
func CheckSDL(engine storepb.Engine, files []omnianalysis.SDLFile) [][]*storepb.Advice {
	checker, ok := engines[engine].omni.(omnianalysis.SDLChecker)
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
	migrator, ok := engines[engine].omni.(omnianalysis.SDLMigrator)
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
		Current:       omniDatabase(currentSchema),
		EngineVersion: engineVersion,
		SkipSchemas:   engines[engine].backupSchemas,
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
	migrator, ok := engines[engine].omni.(omnianalysis.MetadataMigrator)
	if !ok {
		return "", notSupportedError(engine, "")
	}
	return migrator.MetadataMigration(context.Background(), omnianalysis.MetadataMigrationRequest{
		From:        omniDatabase(oldSchema),
		To:          omniDatabase(newSchema),
		SkipSchemas: engines[engine].backupSchemas,
	})
}

// MetadataToSDL converts database metadata to SDL text using the registered Database definition renderer.
func MetadataToSDL(engine storepb.Engine, meta *model.DatabaseMetadata) (string, error) {
	if meta == nil || meta.GetProto() == nil {
		return "", nil
	}
	return GetDatabaseDefinition(engine, GetDefinitionContext{
		SkipBackupSchema: true,
		SDLFormat:        true,
	}, meta.GetProto())
}

// DiffSDLMigration computes migration SQL between two SDL texts. engineVersion is the
// target server's version string: MySQL returns an error for a server older than 8.0,
// and other engines ignore it. Pass "" when no version is known.
func DiffSDLMigration(engine storepb.Engine, sourceSDL, targetSDL, engineVersion string) (string, error) {
	return runSDLMigration(engine, sourceSDL, targetSDL, engineVersion, nil)
}

func runSDLMigration(engine storepb.Engine, sourceSDL, targetSDL, engineVersion string, current *model.DatabaseMetadata) (string, error) {
	migrator, ok := engines[engine].omni.(omnianalysis.SDLMigrator)
	if !ok {
		return "", notSupportedError(engine, "SDL diff migration")
	}
	return migrator.SDLMigration(context.Background(), omnianalysis.SDLMigrationRequest{
		Source:        sourceSDL,
		Target:        targetSDL,
		Current:       omniDatabase(current),
		EngineVersion: engineVersion,
		SkipSchemas:   engines[engine].backupSchemas,
	})
}

func omniDatabase(d *model.DatabaseMetadata) *omnianalysis.Database {
	if d == nil {
		return nil
	}
	return &omnianalysis.Database{
		Name:                d.DatabaseName(),
		Metadata:            d.GetProto(),
		ObjectCaseSensitive: d.GetIsObjectCaseSensitive(),
	}
}

// HasWalkThrough reports whether WalkThrough simulates engine's scripts.
func HasWalkThrough(engine storepb.Engine) bool {
	_, ok := engines[engine].omni.(omnianalysis.WalkThrougher)
	return ok
}

// WalkThrough simulates script, whose statements are asts, on d, and returns
// the first problem it finds. It replaces d with the schema after the script
// when the walk-through returns one.
func WalkThrough(ctx context.Context, engine storepb.Engine, script, sessionUser string, d *model.DatabaseMetadata, asts []base.AST) *storepb.Advice {
	walker, ok := engines[engine].omni.(omnianalysis.WalkThrougher)
	if !ok {
		return nil
	}
	result := walker.WalkThrough(ctx, omnianalysis.WalkThroughRequest{
		Database:    omniDatabase(d),
		Script:      script,
		SessionUser: sessionUser,
	}, base.OmniParsedStatements(asts))
	if result.Database != nil {
		d.ReplaceFrom(model.NewDatabaseMetadata(result.Database.Metadata, nil, d.GetConfig(), engine, result.Database.ObjectCaseSensitive))
	}
	finding := result.Finding
	if finding == nil {
		return nil
	}
	// A finding at a statement starts where that statement's AST does, at line
	// 0 when the AST has no position.
	start := &storepb.Position{Line: int32(finding.Start.Line), Column: int32(finding.Start.Column)}
	if finding.Statement >= 0 {
		start = &storepb.Position{}
		if finding.Statement < len(asts) {
			if p := asts[finding.Statement].StartPosition; p != nil {
				start = &storepb.Position{Line: p.Line, Column: p.Column}
			}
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

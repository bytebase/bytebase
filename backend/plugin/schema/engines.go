package schema

import (
	"slices"

	"github.com/bytebase/omni/clickhouse/deparse"
	crdbcatalog "github.com/bytebase/omni/cockroachdb/catalog"
	mariadbanalysis "github.com/bytebase/omni/mariadb/analysis"
	mariadbcatalog "github.com/bytebase/omni/mariadb/catalog"
	metadatapb "github.com/bytebase/omni/metadata"
	mssqlcatalog "github.com/bytebase/omni/mssql/catalog"
	mysqlanalysis "github.com/bytebase/omni/mysql/analysis"
	mysqlcatalog "github.com/bytebase/omni/mysql/catalog"
	oceanbaseanalysis "github.com/bytebase/omni/oceanbase/analysis"
	oceanbasecatalog "github.com/bytebase/omni/oceanbase/catalog"
	oraclecatalog "github.com/bytebase/omni/oracle/catalog"
	pganalysis "github.com/bytebase/omni/pg/analysis"
	pgcatalog "github.com/bytebase/omni/pg/catalog"
	redshiftcatalog "github.com/bytebase/omni/redshift/catalog"
	tidbanalysis "github.com/bytebase/omni/tidb/analysis"
	tidbcatalog "github.com/bytebase/omni/tidb/catalog"
	trinodeparse "github.com/bytebase/omni/trino/deparse"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// capabilities holds the schema capabilities of one engine. A nil definition
// is one the engine does not have.
type capabilities struct {
	Database          func(GetDefinitionContext, *metadatapb.DatabaseSchemaMetadata) (string, error)
	MultiFileDatabase func(*metadatapb.DatabaseSchemaMetadata) ([]File, error)
	Schema            func(*metadatapb.SchemaMetadata) (string, error)
	Table             func(string, *metadatapb.TableMetadata, []*metadatapb.SequenceMetadata) (string, error)
	View              func(string, *metadatapb.ViewMetadata) (string, error)
	MaterializedView  func(string, *metadatapb.MaterializedViewMetadata) (string, error)
	Function          func(string, *metadatapb.FunctionMetadata) (string, error)
	Procedure         func(string, *metadatapb.ProcedureMetadata) (string, error)
	Sequence          func(string, *metadatapb.SequenceMetadata) (string, error)
	// omni implements the engine's metadata, migration, SDL and walk-through
	// capabilities.
	omni any
	// backupSchemas are the schemas holding Bytebase's backups, which
	// migrations and SDL leave out.
	backupSchemas []string
}

// withoutBackupSchema returns metadata without the backup schemas when ctx skips them.
func (c capabilities) withoutBackupSchema(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	if !ctx.SkipBackupSchema || len(c.backupSchemas) == 0 {
		return metadata
	}
	filtered := &metadatapb.DatabaseSchemaMetadata{
		Extensions:          metadata.Extensions,
		ForeignDataWrappers: metadata.ForeignDataWrappers,
		ForeignServers:      metadata.ForeignServers,
		EventTriggers:       metadata.EventTriggers,
	}
	for _, schema := range metadata.Schemas {
		if !slices.Contains(c.backupSchemas, schema.Name) {
			filtered.Schemas = append(filtered.Schemas, schema)
		}
	}
	return filtered
}

// engines maps each engine to the schema capabilities omni gives it.
var engines = map[storepb.Engine]capabilities{
	storepb.Engine_POSTGRES: {
		Database:          databaseDefinition(pgcatalog.DatabaseDefinition),
		MultiFileDatabase: multiFileDefinition(pgcatalog.MultiFileDefinition),
		Schema:            pgcatalog.SchemaDefinition,
		Table:             pgcatalog.TableDefinition,
		View:              pgcatalog.ViewDefinition,
		MaterializedView:  pgcatalog.MaterializedViewDefinition,
		Function:          pgcatalog.FunctionDefinition,
		Sequence:          pgcatalog.SequenceDefinition,
		omni:              pganalysis.Engine,
		backupSchemas:     []string{common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)},
	},
	storepb.Engine_COCKROACHDB: {
		Database:          databaseDefinition(crdbcatalog.DatabaseDefinition),
		MultiFileDatabase: multiFileDefinition(crdbcatalog.MultiFileDefinition),
		Schema:            crdbcatalog.SchemaDefinition,
		Table:             crdbcatalog.TableDefinition,
		View:              crdbcatalog.ViewDefinition,
		MaterializedView:  crdbcatalog.MaterializedViewDefinition,
		Function:          crdbcatalog.FunctionDefinition,
		Sequence:          crdbcatalog.SequenceDefinition,
		omni:              crdbcatalog.Engine,
	},
	storepb.Engine_MYSQL: {
		Database: databaseDefinition(mysqlcatalog.DatabaseDefinition),
		// Each declarative rollout re-concatenates the files
		// (action/command/file.go) into the single-file SDL dump.
		MultiFileDatabase: multiFileDefinition(mysqlcatalog.MultiFileDefinition),
		Table:             ignoreTableScope(mysqlcatalog.TableDefinition),
		View:              ignoreScope(mysqlcatalog.ViewDefinition),
		Function:          ignoreScope(mysqlcatalog.FunctionDefinition),
		Procedure:         ignoreScope(mysqlcatalog.ProcedureDefinition),
		omni:              mysqlanalysis.Engine,
	},
	storepb.Engine_MARIADB: {
		Database:  databaseDefinition(mariadbcatalog.DatabaseDefinition),
		Table:     ignoreTableScope(mariadbcatalog.TableDefinition),
		View:      ignoreScope(mariadbcatalog.ViewDefinition),
		Function:  ignoreScope(mariadbcatalog.FunctionDefinition),
		Procedure: ignoreScope(mariadbcatalog.ProcedureDefinition),
		Sequence:  ignoreScope(mariadbcatalog.SequenceDefinition),
		omni:      mariadbanalysis.Engine,
	},
	storepb.Engine_OCEANBASE: {
		Database:  databaseDefinition(oceanbasecatalog.DatabaseDefinition),
		Table:     ignoreTableScope(oceanbasecatalog.TableDefinition),
		View:      ignoreScope(oceanbasecatalog.ViewDefinition),
		Function:  ignoreScope(oceanbasecatalog.FunctionDefinition),
		Procedure: ignoreScope(oceanbasecatalog.ProcedureDefinition),
		omni:      oceanbaseanalysis.Engine,
	},
	// TiDB has no SDL form, so its dump ignores SDLFormat.
	storepb.Engine_TIDB: {
		Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
			return tidbcatalog.DatabaseDefinition(metadata, tidbcatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader})
		},
		Table:     ignoreTableScope(tidbcatalog.TableDefinition),
		View:      ignoreScope(tidbcatalog.ViewDefinition),
		Function:  ignoreScope(tidbcatalog.FunctionDefinition),
		Procedure: ignoreScope(tidbcatalog.ProcedureDefinition),
		omni:      tidbanalysis.Engine,
	},
	// Oracle schemas map 1:1 to database users, so Schema is left out, and
	// sequences are not rendered on their own.
	storepb.Engine_ORACLE: {
		Database:         ignoreContext(oraclecatalog.DatabaseDefinition),
		Table:            oraclecatalog.GetTableDefinition,
		View:             oraclecatalog.GetViewDefinition,
		MaterializedView: oraclecatalog.GetMaterializedViewDefinition,
		Function:         oraclecatalog.GetFunctionDefinition,
		Procedure:        oraclecatalog.GetProcedureDefinition,
		omni:             oraclecatalog.Engine,
	},
	// SQL Server's modules keep their stored text, with GO after each.
	storepb.Engine_MSSQL: {
		Database: func(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
			return mssqlcatalog.DatabaseDefinition(metadata, mssqlcatalog.DefinitionOptions{StoredModuleText: true})
		},
		Table: mssqlcatalog.GetTableDefinition,
		View: func(_ string, view *metadatapb.ViewMetadata) (string, error) {
			return view.GetDefinition() + ";\n\nGO\n\n", nil
		},
		Function: func(_ string, function *metadatapb.FunctionMetadata) (string, error) {
			return function.GetDefinition() + "\n\nGO\n\n", nil
		},
		Procedure: func(_ string, procedure *metadatapb.ProcedureMetadata) (string, error) {
			return procedure.GetDefinition() + "\n\nGO\n\n", nil
		},
		omni: mssqlcatalog.Engine,
	},
	storepb.Engine_REDSHIFT: {
		Database: ignoreContext(redshiftcatalog.DatabaseDefinition),
		Table:    ignoreSequences(redshiftcatalog.GetTableDefinition),
		View:     redshiftcatalog.GetViewDefinition,
	},
	storepb.Engine_CLICKHOUSE: {
		Database: ignoreContext(deparse.DatabaseDefinition),
		Table:    ignoreSequences(deparse.GetTableDefinition),
		View:     deparse.GetViewDefinition,
	},
	storepb.Engine_TRINO: {
		Database: ignoreContext(trinodeparse.DatabaseDefinitionFromProto),
	},
}

// databaseDefinition adapts an omni catalog's renderer, whose options every
// catalog declares alike.
func databaseDefinition[O ~struct {
	PrintHeader bool
	SDLFormat   bool
}](fn func(*metadatapb.DatabaseSchemaMetadata, O) (string, error)) func(GetDefinitionContext, *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
		return fn(metadata, O{PrintHeader: ctx.PrintHeader, SDLFormat: ctx.SDLFormat})
	}
}

func multiFileDefinition[F ~struct {
	Name    string
	Content string
}](fn func(*metadatapb.DatabaseSchemaMetadata) ([]F, error)) func(*metadatapb.DatabaseSchemaMetadata) ([]File, error) {
	return func(metadata *metadatapb.DatabaseSchemaMetadata) ([]File, error) {
		files, err := fn(metadata)
		var result []File
		for _, file := range files {
			result = append(result, File(file))
		}
		return result, err
	}
}

func ignoreContext(fn func(*metadatapb.DatabaseSchemaMetadata) (string, error)) func(GetDefinitionContext, *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return func(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
		return fn(metadata)
	}
}

func ignoreSequences(fn func(string, *metadatapb.TableMetadata) (string, error)) func(string, *metadatapb.TableMetadata, []*metadatapb.SequenceMetadata) (string, error) {
	return func(schemaName string, table *metadatapb.TableMetadata, _ []*metadatapb.SequenceMetadata) (string, error) {
		return fn(schemaName, table)
	}
}

// ignoreTableScope adapts a single-schema engine's table renderer, which takes
// neither the schema name nor the owned sequences.
func ignoreTableScope(fn func(*metadatapb.TableMetadata) (string, error)) func(string, *metadatapb.TableMetadata, []*metadatapb.SequenceMetadata) (string, error) {
	return func(_ string, table *metadatapb.TableMetadata, _ []*metadatapb.SequenceMetadata) (string, error) {
		return fn(table)
	}
}

// ignoreScope adapts a single-schema engine's object renderer.
func ignoreScope[T any](fn func(T) (string, error)) func(string, T) (string, error) {
	return func(_ string, object T) (string, error) {
		return fn(object)
	}
}

package schema

import (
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

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// engines maps each engine to the schema capabilities omni gives it. It is set
// in init because the capabilities read the table back through MetadataToSDL.
var engines map[storepb.Engine]capabilities

func init() {
	engines = map[storepb.Engine]capabilities{
		storepb.Engine_POSTGRES: {
			definitions: definitions{
				Database:          pgDatabaseDefinition,
				MultiFileDatabase: pgMultiFileDatabaseDefinition,
				Schema:            pgcatalog.SchemaDefinition,
				Table:             pgcatalog.TableDefinition,
				View:              pgcatalog.ViewDefinition,
				MaterializedView:  pgcatalog.MaterializedViewDefinition,
				Function:          pgcatalog.FunctionDefinition,
				Sequence:          pgcatalog.SequenceDefinition,
			},
			DiffSDLMigration:      omniSDLMigration(pganalysis.Engine, pgBackupSchema),
			DiffMetadataMigration: omniMetadataMigration(pganalysis.Engine, pgBackupSchema),
			SDLDropAdvices:        omniSDLDropAdvices(storepb.Engine_POSTGRES, pganalysis.Engine, pgBackupSchema),
			WalkThrough:           omniWalkThrough(storepb.Engine_POSTGRES, pganalysis.Engine),
		},
		// CockroachDB has no backup schema, so SkipBackupSchema leaves nothing out.
		storepb.Engine_COCKROACHDB: {
			definitions: definitions{
				Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return crdbcatalog.DatabaseDefinition(metadata, crdbcatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader, SDLFormat: ctx.SDLFormat})
				},
				MultiFileDatabase: func(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (*MultiFileSchemaResult, error) {
					return multiFileResult(crdbcatalog.MultiFileDefinition(metadata))
				},
				Schema:           crdbcatalog.SchemaDefinition,
				Table:            crdbcatalog.TableDefinition,
				View:             crdbcatalog.ViewDefinition,
				MaterializedView: crdbcatalog.MaterializedViewDefinition,
				Function:         crdbcatalog.FunctionDefinition,
				Sequence:         crdbcatalog.SequenceDefinition,
			},
			DiffSDLMigration:      omniSDLMigration(crdbcatalog.Engine),
			DiffMetadataMigration: omniMetadataMigration(crdbcatalog.Engine),
			SDLDropAdvices:        omniSDLDropAdvices(storepb.Engine_COCKROACHDB, crdbcatalog.Engine),
		},
		// MultiFileDatabase, DiffSDLMigration and SDLDropAdvices are MySQL-only:
		// OceanBase is intentionally unregistered pending live oracle validation.
		storepb.Engine_MYSQL: {
			definitions: definitions{
				Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return mysqlcatalog.DatabaseDefinition(metadata, mysqlcatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader, SDLFormat: ctx.SDLFormat})
				},
				// Each declarative rollout re-concatenates the files
				// (action/command/file.go) into the single-file SDL dump.
				MultiFileDatabase: func(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (*MultiFileSchemaResult, error) {
					return multiFileResult(mysqlcatalog.MultiFileDefinition(metadata))
				},
				Table:     ignoreTableScope(mysqlcatalog.TableDefinition),
				View:      ignoreScope(mysqlcatalog.ViewDefinition),
				Function:  ignoreScope(mysqlcatalog.FunctionDefinition),
				Procedure: ignoreScope(mysqlcatalog.ProcedureDefinition),
			},
			DatabaseMetadata:      omniDatabaseMetadata(mysqlanalysis.Engine),
			DiffSDLMigration:      omniSDLMigration(mysqlanalysis.Engine),
			SDLDropAdvices:        omniSDLDropAdvices(storepb.Engine_MYSQL, mysqlanalysis.Engine),
			DiffMetadataMigration: omniMetadataMigration(mysqlanalysis.Engine),
			WalkThrough:           omniWalkThrough(storepb.Engine_MYSQL, mysqlanalysis.Engine),
		},
		storepb.Engine_MARIADB: {
			definitions: definitions{
				Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return mariadbcatalog.DatabaseDefinition(metadata, mariadbcatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader, SDLFormat: ctx.SDLFormat})
				},
				Table:     ignoreTableScope(mariadbcatalog.TableDefinition),
				View:      ignoreScope(mariadbcatalog.ViewDefinition),
				Function:  ignoreScope(mariadbcatalog.FunctionDefinition),
				Procedure: ignoreScope(mariadbcatalog.ProcedureDefinition),
				Sequence:  ignoreScope(mariadbcatalog.SequenceDefinition),
			},
			DatabaseMetadata:      omniDatabaseMetadata(mariadbanalysis.Engine),
			DiffMetadataMigration: omniMetadataMigration(mariadbanalysis.Engine),
			WalkThrough:           omniWalkThrough(storepb.Engine_MARIADB, mariadbanalysis.Engine),
		},
		storepb.Engine_OCEANBASE: {
			definitions: definitions{
				Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return oceanbasecatalog.DatabaseDefinition(metadata, oceanbasecatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader, SDLFormat: ctx.SDLFormat})
				},
				Table:     ignoreTableScope(oceanbasecatalog.TableDefinition),
				View:      ignoreScope(oceanbasecatalog.ViewDefinition),
				Function:  ignoreScope(oceanbasecatalog.FunctionDefinition),
				Procedure: ignoreScope(oceanbasecatalog.ProcedureDefinition),
			},
			DatabaseMetadata:      omniDatabaseMetadata(oceanbaseanalysis.Engine),
			DiffMetadataMigration: omniMetadataMigration(oceanbaseanalysis.Engine),
			WalkThrough:           omniWalkThrough(storepb.Engine_OCEANBASE, oceanbaseanalysis.Engine),
		},
		// TiDB has no SDL form, so its dump ignores SDLFormat.
		storepb.Engine_TIDB: {
			definitions: definitions{
				Database: func(ctx GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return tidbcatalog.DatabaseDefinition(metadata, tidbcatalog.DefinitionOptions{PrintHeader: ctx.PrintHeader})
				},
				Table:     ignoreTableScope(tidbcatalog.TableDefinition),
				View:      ignoreScope(tidbcatalog.ViewDefinition),
				Function:  ignoreScope(tidbcatalog.FunctionDefinition),
				Procedure: ignoreScope(tidbcatalog.ProcedureDefinition),
			},
			DatabaseMetadata:      omniDatabaseMetadata(tidbanalysis.Engine),
			DiffMetadataMigration: omniMetadataMigration(tidbanalysis.Engine),
			WalkThrough:           omniWalkThrough(storepb.Engine_TIDB, tidbanalysis.Engine),
		},
		// Oracle schemas map 1:1 to database users, so Schema is left out, and
		// sequences are not rendered on their own.
		storepb.Engine_ORACLE: {
			definitions: definitions{
				Database: func(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
					return oraclecatalog.DatabaseDefinition(oracleStripUnrenderedFacts(metadata))
				},
				Table:            oracleTableDefinition,
				View:             oraclecatalog.GetViewDefinition,
				MaterializedView: oracleMaterializedViewDefinition,
				Function:         oraclecatalog.GetFunctionDefinition,
				Procedure:        oraclecatalog.GetProcedureDefinition,
			},
			DatabaseMetadata:      omniDatabaseMetadata(oraclecatalog.Engine),
			DiffMetadataMigration: omniMetadataMigration(oraclecatalog.Engine),
		},
		storepb.Engine_MSSQL: {
			definitions: definitions{
				Database:  mssqlDatabaseDefinition,
				Table:     mssqlTableDefinition,
				View:      mssqlViewDefinition,
				Function:  mssqlFunctionDefinition,
				Procedure: mssqlProcedureDefinition,
			},
			DatabaseMetadata:      omniDatabaseMetadata(mssqlcatalog.Engine),
			DiffMetadataMigration: omniMetadataMigration(mssqlcatalog.Engine),
		},
		storepb.Engine_REDSHIFT: {
			definitions: definitions{
				Database: ignoreContext(redshiftcatalog.DatabaseDefinition),
				Table:    ignoreSequences(redshiftcatalog.GetTableDefinition),
				View:     redshiftcatalog.GetViewDefinition,
			},
		},
		storepb.Engine_CLICKHOUSE: {
			definitions: definitions{
				Database: ignoreContext(deparse.DatabaseDefinition),
				Table:    ignoreSequences(deparse.GetTableDefinition),
				View:     deparse.GetViewDefinition,
			},
		},
		storepb.Engine_TRINO: {
			definitions: definitions{
				Database: ignoreContext(trinodeparse.DatabaseDefinitionFromProto),
			},
		},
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

// multiFileResult converts an omni catalog's definition files; no files from
// omni stay no files.
func multiFileResult[F ~struct {
	Name    string
	Content string
}](files []F, err error) (*MultiFileSchemaResult, error) {
	if err != nil {
		return nil, err
	}
	result := &MultiFileSchemaResult{}
	if files != nil {
		result.Files = make([]File, 0, len(files))
		for _, file := range files {
			result.Files = append(result.Files, File(file))
		}
	}
	return result, nil
}

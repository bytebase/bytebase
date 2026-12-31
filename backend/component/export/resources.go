package export

import (
	"context"

	"connectrpc.com/connect/v2"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

// GetResources extracts the resource list from the statement for exporting results as SQL.
// It analyzes the SQL query to determine which database tables/views are being queried.
func GetResources(
	ctx context.Context,
	storeInstance *store.Store,
	instance *store.InstanceMessage,
	databaseName string,
	statement string,
) ([]omnianalysis.ColumnResource, error) {
	engine := instance.Metadata.GetEngine()
	if !engines.Supports(engine, engines.ExportResolvesTables) {
		return []omnianalysis.ColumnResource{{Database: databaseName}}, nil
	}

	statements, err := parser.SplitMultiSQL(engine, statement)
	if err != nil {
		return nil, err
	}
	tables, err := statementTables(ctx, engine, parser.SpanRequest(storeInstance, storeInstance.GetDBSchema, instance, databaseName, engines.ExportDefaultSchema(engine)), statements)
	if err != nil {
		return nil, err
	}

	database, err := storeInstance.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    instance.Workspace,
		InstanceID:   &instance.ResourceID,
		DatabaseName: &databaseName,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to fetch database: %v", err).WithCause(err)
	}
	if database == nil {
		return nil, nil
	}
	dbMetadata, err := storeInstance.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    instance.Workspace,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to fetch database schema: %v", err).WithCause(err)
	}

	var result []omnianalysis.ColumnResource
	for _, sourceColumns := range tables {
		for sourceColumn := range sourceColumns {
			resourceMetadata := dbMetadata
			if sourceColumn.Database != dbMetadata.GetProto().Name {
				if !engines.Supports(engine, engines.ExportOtherDatabases) {
					continue
				}
				resourceDB, err := storeInstance.GetDatabase(ctx, &store.FindDatabaseMessage{
					Workspace:    instance.Workspace,
					InstanceID:   &instance.ResourceID,
					DatabaseName: &sourceColumn.Database,
				})
				if err != nil {
					return nil, connect.Errorf(connect.CodeInternal, "failed to get database %v in instance %v: %v", sourceColumn.Database, instance.ResourceID, err).WithCause(err)
				}
				if resourceDB == nil {
					continue
				}
				resourceMetadata, err = storeInstance.GetDBSchema(ctx, &store.FindDBSchemaMessage{
					Workspace:    instance.Workspace,
					InstanceID:   resourceDB.InstanceID,
					DatabaseName: resourceDB.DatabaseName,
				})
				if err != nil {
					return nil, connect.Errorf(connect.CodeInternal, "failed to get database schema %v in instance %v: %v", sourceColumn.Database, instance.ResourceID, err).WithCause(err)
				}
			}
			resource := sourceColumn
			resource.Column = ""
			if resourceExists(resourceMetadata, resource) {
				result = append(result, resource)
			}
		}
	}
	return result, nil
}

// statementTables returns the tables and views each statement names. Lineage may
// fail on a statement whose tables are known, as on a query of an encrypted
// view, so it answers only on an engine that states the tables nowhere else.
func statementTables(ctx context.Context, engine storepb.Engine, request omnianalysis.QuerySpanRequest, statements []omnianalysis.QuerySpanStatement) ([]omnianalysis.ColumnSet, error) {
	tables := make([]omnianalysis.ColumnSet, 0, len(statements))
	if parser.ResolvesAccess(engine) {
		accesses, err := parser.GetStatementAccesses(ctx, engine, request, statements)
		if err != nil {
			return nil, err
		}
		for _, access := range accesses {
			tables = append(tables, access.Tables)
		}
		return tables, nil
	}
	spans, err := parser.GetQuerySpan(ctx, engine, request, statements)
	if err != nil {
		return nil, err
	}
	for _, span := range spans {
		tables = append(tables, span.SourceColumns)
	}
	return tables, nil
}

func resourceExists(dbMetadata *store.DatabaseMetadata, resource omnianalysis.ColumnResource) bool {
	schema := dbMetadata.Schema(resource.Schema)
	if schema == nil {
		return false
	}
	return schema.Table(resource.Table) != nil ||
		schema.View(resource.Table) != nil ||
		schema.MaterializedView(resource.Table) != nil
}

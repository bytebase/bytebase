package export

import (
	"context"

	"connectrpc.com/connect/v2"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common/engines"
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
	spans, err := parser.GetQuerySpan(ctx, engine, parser.SpanRequest(storeInstance, storeInstance.GetDBSchema, instance, databaseName, engines.ExportDefaultSchema(engine)), statements)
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

	// The schemas of the other databases the statement reads. nil is a database
	// Bytebase does not track.
	otherSchemas := map[string]*store.DatabaseMetadata{}
	var result []omnianalysis.ColumnResource
	for _, span := range spans {
		for sourceColumn := range span.SourceColumns {
			resourceMetadata := dbMetadata
			if sourceColumn.Database != dbMetadata.GetProto().Name {
				if !engines.Supports(engine, engines.ExportOtherDatabases) {
					continue
				}
				schema, read := otherSchemas[sourceColumn.Database]
				if !read {
					if schema, err = getTrackedSchema(ctx, storeInstance, instance, sourceColumn.Database); err != nil {
						return nil, err
					}
					otherSchemas[sourceColumn.Database] = schema
				}
				if schema == nil {
					continue
				}
				resourceMetadata = schema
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

// getTrackedSchema returns nil for a database Bytebase does not track.
func getTrackedSchema(ctx context.Context, stores *store.Store, instance *store.InstanceMessage, databaseName string) (*store.DatabaseMetadata, error) {
	database, err := stores.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    instance.Workspace,
		InstanceID:   &instance.ResourceID,
		DatabaseName: &databaseName,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database %v in instance %v: %v", databaseName, instance.ResourceID, err).WithCause(err)
	}
	if database == nil {
		return nil, nil
	}
	schema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    instance.Workspace,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database schema %v in instance %v: %v", databaseName, instance.ResourceID, err).WithCause(err)
	}
	return schema, nil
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

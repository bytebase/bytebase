package export

import (
	"context"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// GetResources extracts the resource list from the statement for exporting results as SQL.
// It analyzes the SQL query to determine which database tables/views are being queried.
func GetResources(
	ctx context.Context,
	storeInstance *store.Store,
	engine storepb.Engine,
	databaseName string,
	statement string,
	instance *store.InstanceMessage,
	getDatabaseMetadataFunc base.GetDatabaseMetadataFunc,
	listDatabaseNamesFunc base.ListDatabaseNamesFunc,
	getLinkedDatabaseMetadataFunc base.GetLinkedDatabaseMetadataFunc,
) ([]base.SchemaResource, error) {
	var defaultSchema string
	// keepOtherDatabases keeps a table of another database on the instance
	// when that database has it; otherwise only the connected database's
	// tables are kept.
	keepOtherDatabases := false
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB:
		keepOtherDatabases = true
	case storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT:
		// Resolve unqualified names in public rather than in the database's
		// synced search_path, which an empty default schema would use.
		defaultSchema = "public"
	case storepb.Engine_ORACLE, storepb.Engine_SNOWFLAKE, storepb.Engine_MSSQL:
		// An empty default schema is the engine's own: the database for
		// Oracle, PUBLIC for Snowflake and dbo for SQL Server.
	default:
		if databaseName == "" {
			return nil, errors.Errorf("database must be specified")
		}
		return []base.SchemaResource{{Database: databaseName}}, nil
	}

	statements, err := base.SplitMultiSQL(engine, statement)
	if err != nil {
		return nil, err
	}
	spans, err := base.GetQuerySpan(ctx, base.GetQuerySpanContext{
		InstanceID:                    instance.ResourceID,
		GetDatabaseMetadataFunc:       getDatabaseMetadataFunc,
		ListDatabaseNamesFunc:         listDatabaseNamesFunc,
		GetLinkedDatabaseMetadataFunc: getLinkedDatabaseMetadataFunc,
		CaseSensitiveDatabaseNames:    store.IsDatabaseNameCaseSensitive(instance),
	}, engine, statements, databaseName, defaultSchema, !store.IsObjectCaseSensitive(instance))
	if err != nil {
		return nil, err
	}
	// With no database to check the tables against, every table read is kept.
	if databaseName == "" {
		var list []base.SchemaResource
		for _, span := range spans {
			for sourceColumn := range span.SourceColumns {
				list = append(list, schemaResource(sourceColumn))
			}
		}
		return list, nil
	}

	database, err := storeInstance.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    instance.Workspace,
		InstanceID:   &instance.ResourceID,
		DatabaseName: &databaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to fetch database"))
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
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to fetch database schema"))
	}

	var result []base.SchemaResource
	for _, span := range spans {
		for sourceColumn := range span.SourceColumns {
			resourceMetadata := dbMetadata
			if sourceColumn.Database != dbMetadata.GetProto().Name {
				if !keepOtherDatabases {
					continue
				}
				resourceDB, err := storeInstance.GetDatabase(ctx, &store.FindDatabaseMessage{
					Workspace:    instance.Workspace,
					InstanceID:   &instance.ResourceID,
					DatabaseName: &sourceColumn.Database,
				})
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database %v in instance %v", sourceColumn.Database, instance.ResourceID))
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
					return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database schema %v in instance %v", sourceColumn.Database, instance.ResourceID))
				}
			}
			resource := schemaResource(sourceColumn)
			if resourceExists(resourceMetadata, resource) {
				result = append(result, resource)
			}
		}
	}
	return result, nil
}

func schemaResource(column base.ColumnResource) base.SchemaResource {
	return base.SchemaResource{
		Database:     column.Database,
		Schema:       column.Schema,
		Table:        column.Table,
		LinkedServer: column.Server,
	}
}

func resourceExists(dbMetadata *model.DatabaseMetadata, resource base.SchemaResource) bool {
	schema := dbMetadata.GetSchemaMetadata(resource.Schema)
	if schema == nil {
		return false
	}
	if schema.GetTable(resource.Table) != nil {
		return true
	}
	if schema.GetView(resource.Table) != nil {
		return true
	}
	if schema.GetMaterializedView(resource.Table) != nil {
		return true
	}
	return false
}

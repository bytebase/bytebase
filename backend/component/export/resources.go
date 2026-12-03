package export

import (
	"context"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/component/parsercontext"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// resolutionScope returns the schema unqualified names resolve in, and whether
// a table of another database on the instance is kept when that database has
// it; otherwise only the connected database's tables are kept. ok is false for
// an engine whose statements are not resolved to tables.
func resolutionScope(engine storepb.Engine) (defaultSchema string, keepOtherDatabases bool, ok bool) {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB:
		return "", true, true
	case storepb.Engine_POSTGRES, storepb.Engine_REDSHIFT:
		// Resolve unqualified names in public rather than in the database's
		// synced search_path, which an empty default schema would use.
		return "public", false, true
	case storepb.Engine_ORACLE, storepb.Engine_SNOWFLAKE, storepb.Engine_MSSQL:
		// An empty default schema is the engine's own: the database for
		// Oracle, PUBLIC for Snowflake and dbo for SQL Server.
		return "", false, true
	default:
		return "", false, false
	}
}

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
	defaultSchema, keepOtherDatabases, ok := resolutionScope(engine)
	if !ok {
		return []omnianalysis.ColumnResource{{Database: databaseName}}, nil
	}

	statements, err := base.SplitMultiSQL(engine, statement)
	if err != nil {
		return nil, err
	}
	spans, err := base.GetQuerySpan(ctx, engine, omnianalysis.QuerySpanRequest{
		Instance:                   instance.ResourceID,
		DefaultDatabase:            databaseName,
		DefaultSchema:              defaultSchema,
		IgnoreCaseSensitive:        !store.IsObjectCaseSensitive(instance),
		CaseSensitiveDatabaseNames: store.IsDatabaseNameCaseSensitive(instance),
		Catalog:                    parsercontext.Catalog(storeInstance, instance),
	}, statements)
	if err != nil {
		return nil, err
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

	var result []omnianalysis.ColumnResource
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
			resource := sourceColumn
			resource.Column = ""
			if resourceExists(resourceMetadata, resource) {
				result = append(result, resource)
			}
		}
	}
	return result, nil
}

func resourceExists(dbMetadata *model.DatabaseMetadata, resource omnianalysis.ColumnResource) bool {
	schema := dbMetadata.GetSchemaMetadata(resource.Schema)
	if schema == nil {
		return false
	}
	return schema.GetTable(resource.Table) != nil ||
		schema.View(resource.Table) != nil ||
		schema.MaterializedView(resource.Table) != nil
}

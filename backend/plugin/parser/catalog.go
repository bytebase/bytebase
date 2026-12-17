// Package parsercontext reads the synced databases omni resolves a statement's
// cross-database and linked-database references in.
//
// Lives outside the api/v1 package so both the api layer (e.g. sql_service,
// release_service_check) and the runner layer (approval rule evaluation,
// taskrun export executor) can use these without creating an import cycle
// — `api/v1` imports the review workflow, so the workflow can't import
// from `api/v1` in return.
package parser

import (
	"context"
	"log/slog"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/store"

	"github.com/bytebase/bytebase/backend/common"
)

// GetDBSchemaFunc reads a database's synced schema, nil when it is not synced.
type GetDBSchemaFunc func(ctx context.Context, find *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error)

// SpanRequest is the query span request for statements that run on database
// of instance, with schema as their default schema.
func SpanRequest(s *store.Store, getSchema GetDBSchemaFunc, instance *store.InstanceMessage, database, schema string) omnianalysis.QuerySpanRequest {
	return omnianalysis.QuerySpanRequest{
		Instance:                   instance.ResourceID,
		DefaultDatabase:            database,
		DefaultSchema:              schema,
		IgnoreCaseSensitive:        !store.IsObjectCaseSensitive(instance),
		CaseSensitiveDatabaseNames: store.IsDatabaseNameCaseSensitive(instance),
		Catalog:                    catalogWith(s, getSchema, instance),
	}
}

// Catalog returns the synced databases of instance and, for an engine with
// database links, those its links reach.
func Catalog(s *store.Store, instance *store.InstanceMessage) omnianalysis.Catalog {
	return catalogWith(s, s.GetDBSchema, instance)
}

func catalogWith(s *store.Store, getSchema GetDBSchemaFunc, instance *store.InstanceMessage) omnianalysis.Catalog {
	catalog := omnianalysis.Catalog{
		ListDatabaseNames: BuildListDatabaseNamesFunc(s, instance.ResourceID),
		GetDatabase: func(ctx context.Context, name string) (*omnianalysis.Database, error) {
			return getDatabase(ctx, getSchema, instance.ResourceID, name)
		},
	}
	engine := instance.Metadata.GetEngine()
	if linker, ok := Capability[omnianalysis.DatabaseLinker](engine); ok {
		catalog.GetInstanceDatabase = func(ctx context.Context, instanceID, name string) (*omnianalysis.Database, error) {
			return getDatabase(ctx, getSchema, instanceID, name)
		}
		// A link whose database Bytebase cannot identify reaches none.
		catalog.GetLinkedDatabase = func(ctx context.Context, instanceID, link, schema string) (*omnianalysis.Database, error) {
			message, reason, err := resolveLink(ctx, s, getSchema, linker, engine, instanceID, link, schema)
			if err != nil {
				return nil, err
			}
			if message == nil {
				slog.Debug("database link not resolved", slog.String("instance", instanceID), slog.String("link", link), slog.String("reason", reason))
				return nil, nil
			}
			database, err := getDatabase(ctx, getSchema, message.InstanceID, message.DatabaseName)
			if err != nil || database == nil {
				return nil, err
			}
			database.Instance = message.InstanceID
			return database, nil
		}
	}
	return catalog
}

// BuildListDatabaseNamesFunc returns a closure that lists the instance's databases.
func BuildListDatabaseNamesFunc(s *store.Store, instanceID string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		databases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
			Workspace:  common.GetWorkspaceIDFromContext(ctx),
			InstanceID: &instanceID,
		})
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(databases))
		for _, database := range databases {
			names = append(names, database.DatabaseName)
		}
		return names, nil
	}
}

// getDatabase returns an instance's database, or nil when it is not synced.
func getDatabase(ctx context.Context, getSchema GetDBSchemaFunc, instanceID, name string) (*omnianalysis.Database, error) {
	metadata, err := getSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   instanceID,
		DatabaseName: name,
	})
	if err != nil || metadata == nil {
		return nil, err
	}
	database := metadata.Omni()
	database.Name = name
	return database, nil
}

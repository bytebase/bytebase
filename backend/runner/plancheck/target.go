package plancheck

import (
	"context"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/store"
)

// ResolveDatabaseTarget resolves a workspace- or project-scoped database resource name.
// A database that has left planProjectID, the project that owns the plan, is not found.
func ResolveDatabaseTarget(ctx context.Context, stores *store.Store, planProjectID, target string) (*store.InstanceMessage, *store.DatabaseMessage, error) {
	return resolveTargetWith(planProjectID, target,
		func(instanceID string) (*store.InstanceMessage, error) {
			return stores.GetInstanceByResourceID(ctx, instanceID)
		},
		func(key store.DatabaseKey) (*store.DatabaseMessage, error) {
			return stores.GetDatabase(ctx, &store.FindDatabaseMessage{ProjectID: &planProjectID, InstanceID: &key.InstanceID, DatabaseName: &key.DatabaseName})
		})
}

// NewDatabaseTargetResolver reads the instances and databases of the project's
// targets in one query each, and returns ResolveDatabaseTarget for one of them.
func NewDatabaseTargetResolver(ctx context.Context, stores *store.Store, project *store.ProjectMessage, targets []string) (func(target string) (*store.InstanceMessage, *store.DatabaseMessage, error), error) {
	instanceIDs, keys := []string{}, []store.DatabaseKey{}
	for _, target := range targets {
		if _, instanceID, databaseName, err := common.GetDatabaseResourceName(target); err == nil {
			instanceIDs = append(instanceIDs, instanceID)
			keys = append(keys, store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName})
		}
	}
	instances, err := stores.ListInstances(ctx, &store.FindInstanceMessage{Workspace: project.Workspace, ResourceIDs: &instanceIDs, ShowDeleted: true})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the instances of the targets")
	}
	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &project.ResourceID, Keys: &keys})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the databases of the targets")
	}
	instanceByID := make(map[string]*store.InstanceMessage, len(instances))
	for _, instance := range instances {
		instanceByID[instance.ResourceID] = instance
	}
	databaseByKey := make(map[store.DatabaseKey]*store.DatabaseMessage, len(databases))
	for _, database := range databases {
		databaseByKey[store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = database
	}
	return func(target string) (*store.InstanceMessage, *store.DatabaseMessage, error) {
		return resolveTargetWith(project.ResourceID, target,
			func(instanceID string) (*store.InstanceMessage, error) { return instanceByID[instanceID], nil },
			func(key store.DatabaseKey) (*store.DatabaseMessage, error) { return databaseByKey[key], nil })
	}, nil
}

func resolveTargetWith(
	planProjectID, target string,
	getInstance func(instanceID string) (*store.InstanceMessage, error),
	getDatabase func(key store.DatabaseKey) (*store.DatabaseMessage, error),
) (*store.InstanceMessage, *store.DatabaseMessage, error) {
	projectID, instanceID, databaseName, err := common.GetDatabaseResourceName(target)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to parse target %s", target)
	}

	instance, err := getInstance(instanceID)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get instance %s", instanceID)
	}
	if instance == nil {
		return nil, nil, errors.Errorf("instance %s not found", instanceID)
	}
	if instance.Deleted {
		return nil, nil, errors.Errorf("instance %s has been deleted", instanceID)
	}
	if (projectID == nil) != (instance.ProjectID == nil) ||
		projectID != nil && *instance.ProjectID != *projectID {
		if projectID == nil {
			return nil, nil, errors.Errorf("project instance %q must be addressed through its project", instanceID)
		}
		return nil, nil, errors.Errorf("instance %q does not belong to project %q", instanceID, *projectID)
	}

	database, err := getDatabase(store.DatabaseKey{InstanceID: instance.ResourceID, DatabaseName: databaseName})
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get database %q", databaseName)
	}
	if database == nil {
		return nil, nil, errors.Errorf("database %q not found in project %q", databaseName, planProjectID)
	}
	if projectID != nil && database.ProjectID != *projectID {
		return nil, nil, errors.Errorf("database %q does not belong to project %q", target, *projectID)
	}

	return instance, database, nil
}

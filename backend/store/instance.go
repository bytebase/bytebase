package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	celoverloads "github.com/google/cel-go/common/overloads"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// InstanceLimits bounds non-deleted instances in a workspace. Nil limits are unlimited.
type InstanceLimits struct {
	Count     *int
	Activated *int
}

type instanceQuotaUsage struct{ count, activated int }

func instanceQuotaCount(ctx context.Context, tx *sql.Tx, workspace string) (instanceQuotaUsage, error) {
	var usage instanceQuotaUsage
	err := tx.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE COALESCE((metadata->>'activation')::boolean, FALSE)) FROM instance WHERE workspace = $1 AND deleted = FALSE`, workspace).Scan(&usage.count, &usage.activated)
	return usage, err
}

// Every writer participates even without limits, so licensed and unlimited paths
// cannot race a quota check in another request. Locks precede all row locks.
func lockInstanceQuota(ctx context.Context, tx *sql.Tx, workspace string) (instanceQuotaUsage, error) {
	if err := AcquireAdvisoryXactLockWithStringKey(ctx, tx, AdvisoryLockKeyInstanceQuota, workspace); err != nil {
		return instanceQuotaUsage{}, err
	}
	return instanceQuotaCount(ctx, tx, workspace)
}

// CheckInstanceCapacity preflights one new inactive instance before provisioning.
// It reserves nothing; CreateInstance checks again when registering the instance.
func (s *Store) CheckInstanceCapacity(ctx context.Context, workspace string) error {
	if s.capacityResolver == nil {
		return errors.New("instance capacity resolver is not configured")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	before, err := lockInstanceQuota(ctx, tx, workspace)
	if err != nil {
		return err
	}
	after := before
	after.count++
	return s.checkInstanceQuota(ctx, tx, workspace, before, after)
}

func (s *Store) checkInstanceQuota(ctx context.Context, tx *sql.Tx, workspace string, before, after instanceQuotaUsage) error {
	if s.capacityResolver == nil || (after.count <= before.count && after.activated <= before.activated) {
		return nil
	}
	resolved, err := s.capacityResolver(ctx, tx, workspace, CapacityInstances)
	if err != nil {
		return err
	}
	limits := resolved.Instances
	if limits.Count != nil {
		if err := checkCapacity(CapacityInstances, before.count, after.count, *limits.Count); err != nil {
			return err
		}
	}
	if limits.Activated != nil {
		return checkCapacity(CapacityActivatedInstances, before.activated, after.activated, *limits.Activated)
	}
	return nil
}

// InstanceMessage is the message for instance.
type InstanceMessage struct {
	ResourceID    string
	Workspace     string
	ProjectID     *string
	EnvironmentID *string
	Deleted       bool
	Metadata      *storepb.Instance
}

// UpdateInstanceMessage is the message for updating an instance.
type UpdateInstanceMessage struct {
	// allow batch update
	ResourceID          *string
	FindByEnvironmentID *string
	Workspace           string

	Deleted       *bool
	EnvironmentID *string
	Metadata      *storepb.Instance
	// SyncMetadata replaces only server-observed fields, preserving concurrent
	// connection and governance changes. It is mutually exclusive with Metadata.
	SyncMetadata *storepb.Instance

	// MoveDatabasesToProjectID atomically transfers all databases while changing
	// the instance lifecycle. It is only valid when archiving a resource-scoped
	// workspace instance.
	MoveDatabasesToProjectID *string
}

// FindInstanceMessage is the message for finding instances.
type FindInstanceMessage struct {
	Workspace string
	// ProjectID filters instances to this exact project.
	ProjectID *string
	// WorkspaceOnly filters workspace-level instances.
	WorkspaceOnly bool
	ResourceID    *string
	ResourceIDs   *[]string
	ShowDeleted   bool
	Limit         *int
	Offset        *int
	FilterQ       *qb.Query
	OrderByKeys   []*OrderByKey
}

// GetInstance gets an instance by the resource_id.
func (s *Store) GetInstance(ctx context.Context, find *FindInstanceMessage) (*InstanceMessage, error) {
	if find.ProjectID != nil && find.WorkspaceOnly {
		return nil, errors.New("project ID and workspace-only scope cannot both be set")
	}

	if find.ResourceID != nil {
		if v, ok := s.instanceCache.Get(getInstanceCacheKey(*find.ResourceID)); ok && s.enableCache && v.Workspace == find.Workspace {
			if (find.ProjectID == nil && !find.WorkspaceOnly) ||
				(find.WorkspaceOnly && v.ProjectID == nil) ||
				(find.ProjectID != nil && v.ProjectID != nil && *find.ProjectID == *v.ProjectID) {
				return v, nil
			}
		}
	}

	// We will always return the resource regardless of its deleted state.
	find.ShowDeleted = true

	instances, err := s.ListInstances(ctx, find)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list instances with find instance message %+v", find)
	}
	if len(instances) == 0 {
		return nil, nil
	}
	if len(instances) > 1 {
		return nil, errors.Errorf("find %d instances with find instance message %+v, expected 1", len(instances), find)
	}

	instance := instances[0]
	s.instanceCache.Add(getInstanceCacheKey(instance.ResourceID), instance)
	return instance, nil
}

// ListInstances lists all instance.
func (s *Store) ListInstances(ctx context.Context, find *FindInstanceMessage) ([]*InstanceMessage, error) {
	if find.ProjectID != nil && find.WorkspaceOnly {
		return nil, errors.New("project ID and workspace-only scope cannot both be set")
	}

	where := qb.Q().Space("instance.workspace = ?", find.Workspace)
	if v := find.ProjectID; v != nil {
		where.And("instance.project = ?", *v)
	}
	if find.WorkspaceOnly {
		where.And("instance.project IS NULL")
	}
	if filterQ := find.FilterQ; filterQ != nil {
		where.And("?", filterQ)
	}

	if v := find.ResourceID; v != nil {
		where.And("instance.resource_id = ?", *v)
	}
	if v := find.ResourceIDs; v != nil {
		where.And("instance.resource_id = ANY(?)", *v)
	}
	if !find.ShowDeleted {
		where.And("instance.deleted = ?", false)
	}

	q := qb.Q().Space(`
		SELECT
			instance.resource_id,
			instance.workspace,
			instance.project,
			instance.environment,
			instance.deleted,
			instance.metadata
		FROM instance
		WHERE ?
	`, where)

	// Titles and environments are not unique; resource_id is the primary key.
	orderBy := []string{}
	for _, v := range find.OrderByKeys {
		orderBy = append(orderBy, fmt.Sprintf("%s %s", v.Key, v.SortOrder.String()))
	}
	orderBy = append(orderBy, "instance.resource_id ASC")
	q.Space("ORDER BY " + strings.Join(orderBy, ", "))

	if v := find.Limit; v != nil {
		q.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		q.Space("OFFSET ?", *v)
	}

	query, queryArgs, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var instanceMessages []*InstanceMessage
	rows, err := s.GetDB().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var instanceMessage InstanceMessage
		var project sql.NullString
		var environment sql.NullString
		var metadata []byte
		if err := rows.Scan(
			&instanceMessage.ResourceID,
			&instanceMessage.Workspace,
			&project,
			&environment,
			&instanceMessage.Deleted,
			&metadata,
		); err != nil {
			return nil, err
		}
		if environment.Valid {
			instanceMessage.EnvironmentID = &environment.String
		}
		if project.Valid {
			instanceMessage.ProjectID = &project.String
		}

		instanceMetadata := &storepb.Instance{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, instanceMetadata); err != nil {
			return nil, err
		}
		instanceMessage.Metadata = instanceMetadata
		instanceMessages = append(instanceMessages, &instanceMessage)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := s.deobfuscateInstances(ctx, instanceMessages); err != nil {
		return nil, err
	}
	for _, instance := range instanceMessages {
		s.instanceCache.Add(getInstanceCacheKey(instance.ResourceID), instance)
	}
	return instanceMessages, nil
}

// InstanceCommitError means the caller cannot assume the insert rolled back.
type InstanceCommitError struct{ Err error }

func (e *InstanceCommitError) Error() string { return e.Err.Error() }
func (e *InstanceCommitError) Unwrap() error { return e.Err }

// CreateInstance registers an instance under the workspace quota lock.
func (s *Store) CreateInstance(ctx context.Context, instanceCreate *InstanceMessage) (*InstanceMessage, error) {
	if err := ValidateDataSources(instanceCreate.Metadata.GetDataSources()); err != nil {
		return nil, err
	}

	redacted, err := s.obfuscateInstance(ctx, instanceCreate.Metadata)
	if err != nil {
		return nil, err
	}
	metadataBytes, err := protojson.Marshal(redacted)
	if err != nil {
		return nil, err
	}
	var environment *string
	if instanceCreate.EnvironmentID != nil && *instanceCreate.EnvironmentID != "" {
		environment = instanceCreate.EnvironmentID
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	before, err := lockInstanceQuota(ctx, tx, instanceCreate.Workspace)
	if err != nil {
		return nil, err
	}
	if instanceCreate.ProjectID != nil {
		if common.IsDefaultProject(instanceCreate.Workspace, *instanceCreate.ProjectID) {
			return nil, errors.Errorf("default project %s cannot own an instance", *instanceCreate.ProjectID)
		}
		var deleted bool
		if err := tx.QueryRowContext(ctx, `
			SELECT deleted
			FROM project
			WHERE resource_id = $1 AND workspace = $2
		`, *instanceCreate.ProjectID, instanceCreate.Workspace).Scan(&deleted); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, common.Errorf(common.NotFound, "project %s not found", *instanceCreate.ProjectID)
			}
			return nil, errors.Wrapf(err, "failed to find project %s", *instanceCreate.ProjectID)
		}
		if deleted {
			return nil, common.Errorf(common.NotFound, "project %s is deleted", *instanceCreate.ProjectID)
		}
	}

	q := qb.Q().Space(`
			INSERT INTO instance (
				resource_id,
				workspace,
				project,
				environment,
				metadata
			) VALUES (?, ?, ?, ?, ?)
		`, instanceCreate.ResourceID, instanceCreate.Workspace, instanceCreate.ProjectID, environment, metadataBytes)
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}
	after := before
	after.count++
	if instanceCreate.Metadata.GetActivation() {
		after.activated++
	}
	if err := s.checkInstanceQuota(ctx, tx, instanceCreate.Workspace, before, after); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, &InstanceCommitError{Err: err}
	}

	instance := &InstanceMessage{
		EnvironmentID: instanceCreate.EnvironmentID,
		ProjectID:     instanceCreate.ProjectID,
		ResourceID:    instanceCreate.ResourceID,
		Workspace:     instanceCreate.Workspace,
		Metadata:      instanceCreate.Metadata,
	}
	s.instanceCache.Add(getInstanceCacheKey(instance.ResourceID), instance)
	return instance, nil
}

// UpdateInstance updates an instance.
func (s *Store) UpdateInstance(ctx context.Context, patch *UpdateInstanceMessage) (*InstanceMessage, error) {
	if patch.MoveDatabasesToProjectID != nil && (patch.ResourceID == nil || patch.Deleted == nil || !*patch.Deleted) {
		return nil, errors.New("moving instance databases is only supported while archiving a resource-scoped instance")
	}
	if patch.Metadata != nil && patch.SyncMetadata != nil {
		return nil, errors.New("metadata and sync metadata cannot both be specified")
	}

	set := qb.Q()

	if v := patch.EnvironmentID; v != nil {
		if *v == "" {
			// Unset the environment by setting it to NULL
			set.Comma("environment = ?", nil)
		} else {
			set.Comma("environment = ?", *v)
		}
	}
	if v := patch.Deleted; v != nil {
		set.Comma("deleted = ?", *v)
	}
	if v := patch.Metadata; v != nil {
		redacted, err := s.obfuscateInstance(ctx, v)
		if err != nil {
			return nil, err
		}
		metadata, err := protojson.Marshal(redacted)
		if err != nil {
			return nil, err
		}
		set.Comma("metadata = ?", metadata)
	}

	if v := patch.SyncMetadata; v != nil {
		metadata, err := protojson.Marshal(&storepb.Instance{
			Version:                    v.Version,
			LastSyncTime:               v.LastSyncTime,
			MysqlLowerCaseTableNames:   v.MysqlLowerCaseTableNames,
			CaseSensitiveDatabaseNames: v.CaseSensitiveDatabaseNames,
			MysqlForeignKeyChecks:      v.MysqlForeignKeyChecks,
			Roles:                      v.Roles,
		})
		if err != nil {
			return nil, err
		}
		set.Comma("metadata = (metadata - 'version' - 'lastSyncTime' - 'mysqlLowerCaseTableNames' - 'caseSensitiveDatabaseNames' - 'mysqlForeignKeyChecks' - 'roles') || ?::jsonb", metadata)
	}

	if set.Len() == 0 {
		return nil, errors.New("no update field specified")
	}

	where := qb.Q()
	if v := patch.ResourceID; v != nil {
		where.And("resource_id = ?", *v)
	}
	if v := patch.FindByEnvironmentID; v != nil {
		where.And("environment = ?", *v)
	}
	if patch.Workspace != "" {
		where.And("workspace = ?", patch.Workspace)
	}

	if where.Len() == 0 {
		return nil, errors.Errorf("empty where")
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	scopeQuery, scopeArgs, err := qb.Q().Space("SELECT DISTINCT workspace FROM instance WHERE ? ORDER BY workspace", where).ToSQL()
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, scopeQuery, scopeArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var workspaces []string
	for rows.Next() {
		var workspace string
		if err := rows.Scan(&workspace); err != nil {
			return nil, err
		}
		workspaces = append(workspaces, workspace)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// A new matching instance in another workspace must not enter the update
	// while we wait for the locks of the discovered workspaces.
	where.And("workspace = ANY(?)", workspaces)
	before := make(map[string]instanceQuotaUsage)
	for _, workspace := range workspaces {
		usage, err := lockInstanceQuota(ctx, tx, workspace)
		if err != nil {
			return nil, err
		}
		before[workspace] = usage
	}
	commit := func() error {
		if s.capacityResolver != nil && ((patch.Deleted != nil && !*patch.Deleted) || patch.Metadata.GetActivation()) {
			for _, workspace := range workspaces {
				after, err := instanceQuotaCount(ctx, tx, workspace)
				if err != nil {
					return err
				}
				if err := s.checkInstanceQuota(ctx, tx, workspace, before[workspace], after); err != nil {
					return err
				}
			}
		}
		return tx.Commit()
	}

	q := qb.Q().Space("UPDATE instance SET ?", set).
		Space("WHERE ?", where)

	if v := patch.ResourceID; v != nil {
		if patch.Deleted != nil {
			return s.updateInstanceLifecycle(ctx, tx, commit, patch, q)
		}
		q.Space("RETURNING workspace, project")
		query, args, err := q.ToSQL()
		if err != nil {
			return nil, errors.Wrapf(err, "failed to build sql")
		}
		var workspace string
		var project sql.NullString
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&workspace, &project); err != nil {
			return nil, err
		}
		if err := commit(); err != nil {
			return nil, err
		}
		s.instanceCache.Remove(getInstanceCacheKey(*v))
		if patch.EnvironmentID != nil {
			s.removeInstanceDatabasesFromCache(instanceRef{workspace: workspace, resourceID: *v})
		}
		find := &FindInstanceMessage{Workspace: workspace, ResourceID: v}
		if project.Valid {
			find.ProjectID = &project.String
		} else {
			find.WorkspaceOnly = true
		}
		return s.GetInstance(ctx, find)
	}

	q.Space("RETURNING workspace, resource_id")
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	updated, err := scanUpdatedInstances(ctx, tx, query, args)
	if err != nil {
		return nil, err
	}
	if err := commit(); err != nil {
		return nil, err
	}
	for _, instance := range updated {
		s.instanceCache.Remove(getInstanceCacheKey(instance.resourceID))
	}
	if patch.EnvironmentID != nil {
		s.removeInstanceDatabasesFromCache(updated...)
	}
	return nil, nil
}

type instanceRef struct{ workspace, resourceID string }

func scanUpdatedInstances(ctx context.Context, tx *sql.Tx, query string, args []any) ([]instanceRef, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var updated []instanceRef
	for rows.Next() {
		var instance instanceRef
		if err := rows.Scan(&instance.workspace, &instance.resourceID); err != nil {
			return nil, err
		}
		updated = append(updated, instance)
	}
	return updated, rows.Err()
}

// removeInstanceDatabasesFromCache drops the instances' cached databases, in
// one pass over the cache. Each caches its effective environment, which is its
// instance's when the database has none of its own. Their keys carry the
// instance ID, so no database row is read.
func (s *Store) removeInstanceDatabasesFromCache(instances ...instanceRef) {
	if len(instances) == 0 {
		return
	}
	prefixes := make([]string, 0, 2*len(instances))
	for _, instance := range instances {
		prefixes = append(prefixes, getDatabaseCacheKey("", instance.resourceID, ""), getDatabaseCacheKey(instance.workspace, instance.resourceID, ""))
	}
	for _, key := range s.databaseCache.Keys() {
		if slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(key, prefix) }) {
			s.databaseCache.Remove(key)
		}
	}
}

func (s *Store) updateInstanceLifecycle(ctx context.Context, tx *sql.Tx, commit func() error, patch *UpdateInstanceMessage, q *qb.Query) (*InstanceMessage, error) {
	resourceID := *patch.ResourceID
	activeTaskRunCount, err := lockActiveTaskRunsForInstance(ctx, tx, resourceID)
	if err != nil {
		return nil, err
	}
	if activeTaskRunCount > 0 {
		operation := "archiving"
		if !*patch.Deleted {
			operation = "restoring"
		}
		return nil, common.Errorf(common.Conflict, "instance %s has %d active task run(s); cancel them or wait for them to finish before %s", resourceID, activeTaskRunCount, operation)
	}

	var movedDatabases []instanceDatabaseTarget
	if destinationProjectID := patch.MoveDatabasesToProjectID; destinationProjectID != nil {
		movedDatabases, err = lockInstanceDatabases(ctx, tx, resourceID)
		if err != nil {
			return nil, err
		}
		var instanceProject sql.NullString
		if err := tx.QueryRowContext(ctx, `
			SELECT project FROM instance WHERE resource_id = $1 FOR NO KEY UPDATE
		`, resourceID).Scan(&instanceProject); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, common.Errorf(common.NotFound, "instance %s not found", resourceID)
			}
			return nil, errors.Wrapf(err, "failed to lock instance %s", resourceID)
		}
		if instanceProject.Valid {
			return nil, common.Errorf(common.Invalid, "cannot transfer databases while archiving project instance %s", resourceID)
		}

		projectIDs := append([]string(nil), *destinationProjectID)
		for _, database := range movedDatabases {
			projectIDs = append(projectIDs, database.projectID)
		}
		slices.Sort(projectIDs)
		projectIDs = slices.Compact(projectIDs)
		for _, projectID := range projectIDs {
			var foundProjectID string
			if err := tx.QueryRowContext(ctx, "SELECT resource_id FROM project WHERE resource_id = $1 FOR UPDATE", projectID).Scan(&foundProjectID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, common.Errorf(common.NotFound, "project %s not found", projectID)
				}
				return nil, errors.Wrapf(err, "failed to lock project %s", projectID)
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE db SET project = $1 WHERE instance = $2", *destinationProjectID, resourceID); err != nil {
			return nil, errors.Wrapf(err, "failed to transfer databases for instance %s", resourceID)
		}
	}

	q.Space("RETURNING workspace, project")
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build instance lifecycle query")
	}
	var workspace string
	var project sql.NullString
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&workspace, &project); err != nil {
		return nil, err
	}
	if err := commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit instance lifecycle transaction")
	}

	s.instanceCache.Remove(getInstanceCacheKey(resourceID))
	for _, database := range movedDatabases {
		s.removeDatabaseCache(ctx, resourceID, database.name)
	}
	find := &FindInstanceMessage{Workspace: workspace, ResourceID: patch.ResourceID}
	if project.Valid {
		find.ProjectID = &project.String
	} else {
		find.WorkspaceOnly = true
	}
	return s.GetInstance(ctx, find)
}

type instanceDatabaseTarget struct {
	name      string
	projectID string
}

func lockInstanceDatabases(ctx context.Context, tx *sql.Tx, resourceID string) ([]instanceDatabaseTarget, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT name, project
		FROM db
		WHERE instance = $1
		ORDER BY instance, name
		FOR UPDATE
	`, resourceID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to lock databases for instance %s", resourceID)
	}
	defer rows.Close()
	var databases []instanceDatabaseTarget
	for rows.Next() {
		var database instanceDatabaseTarget
		if err := rows.Scan(&database.name, &database.projectID); err != nil {
			return nil, errors.Wrap(err, "failed to scan instance database")
		}
		databases = append(databases, database)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read instance databases")
	}
	return databases, nil
}

// GetActiveTaskRunCountForInstance returns the number of task runs that would
// block a direct instance archive or restore.
func (s *Store) GetActiveTaskRunCountForInstance(ctx context.Context, resourceID string) (int, error) {
	var count int
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM task_run
		JOIN task
		  ON task.project = task_run.project
		 AND task.id = task_run.task_id
		WHERE task.instance = $1
		  AND task_run.status IN ('PENDING', 'AVAILABLE', 'RUNNING')
	`, resourceID).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "failed to count active task runs for instance %s", resourceID)
	}
	return count, nil
}

func lockActiveTaskRunsForInstance(ctx context.Context, tx *sql.Tx, resourceID string) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT task_run.project, task_run.id
		FROM task_run
		JOIN task
		  ON task.project = task_run.project
		 AND task.id = task_run.task_id
		WHERE task.instance = $1
		  AND task_run.status IN ('PENDING', 'AVAILABLE', 'RUNNING')
		ORDER BY task_run.project, task_run.id
		FOR UPDATE OF task_run
	`, resourceID)
	if err != nil {
		return 0, errors.Wrapf(err, "failed to lock active task runs for instance %s", resourceID)
	}
	defer rows.Close()
	activeTaskRunCount := 0
	for rows.Next() {
		var projectID string
		var taskRunID int64
		if err := rows.Scan(&projectID, &taskRunID); err != nil {
			return 0, errors.Wrap(err, "failed to scan active task run")
		}
		activeTaskRunCount++
	}
	if err := rows.Err(); err != nil {
		return 0, errors.Wrap(err, "failed to read active task runs")
	}
	return activeTaskRunCount, nil
}

// GetActivatedInstanceCount gets the number of activated instances.
func (s *Store) GetActivatedInstanceCount(ctx context.Context, workspaceID string) (int, error) {
	q := qb.Q().Space("SELECT COUNT(1) FROM instance WHERE workspace = ?", workspaceID).And("(metadata ?? 'activation') AND (metadata->>'activation')::boolean = TRUE AND deleted = FALSE")
	query, args, err := q.ToSQL()
	if err != nil {
		return 0, errors.Wrapf(err, "failed to build sql")
	}
	var count int
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func ValidateDataSources(dataSources []*storepb.DataSource) error {
	dataSourceMap := map[string]bool{}
	adminCount := 0
	readOnlyCount := 0
	for _, dataSource := range dataSources {
		if dataSourceMap[dataSource.GetId()] {
			return errors.Errorf("duplicate data source ID %s", dataSource.GetId())
		}
		dataSourceMap[dataSource.GetId()] = true
		switch dataSource.GetType() {
		case storepb.DataSourceType_ADMIN:
			adminCount++
		case storepb.DataSourceType_READ_ONLY:
			readOnlyCount++
		default:
		}
	}
	if adminCount != 1 {
		return errors.Errorf("require exactly one admin data source")
	}
	if readOnlyCount > 1 {
		return errors.Errorf("require at most one read-only data source")
	}
	return nil
}

// IsObjectCaseSensitive returns whether the instance compares database, schema,
// table and view names as written.
func IsObjectCaseSensitive(instance *InstanceMessage) bool {
	return omnianalysis.ObjectNamesCaseSensitive(engines.Kind(instance.Metadata.GetEngine()), instance.Metadata.GetMysqlLowerCaseTableNames())
}

// IsDatabaseNameCaseSensitive returns whether the instance compares database
// names as written.
func IsDatabaseNameCaseSensitive(instance *InstanceMessage) bool {
	return IsObjectCaseSensitive(instance) || instance.Metadata.GetCaseSensitiveDatabaseNames()
}

func (s *Store) obfuscateInstance(ctx context.Context, instance *storepb.Instance) (*storepb.Instance, error) {
	secret, err := s.GetAuthSecret(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get auth secret")
	}

	redacted := proto.CloneOf(instance)
	for _, ds := range redacted.GetDataSources() {
		ds.ObfuscatedPassword = obfuscate(ds.GetPassword(), secret)
		ds.Password = ""
		ds.ObfuscatedSslCa = obfuscate(ds.GetSslCa(), secret)
		ds.SslCa = ""
		ds.ObfuscatedSslCaPath = obfuscate(ds.GetSslCaPath(), secret)
		ds.SslCaPath = ""
		ds.ObfuscatedSslCert = obfuscate(ds.GetSslCert(), secret)
		ds.SslCert = ""
		ds.ObfuscatedSslCertPath = obfuscate(ds.GetSslCertPath(), secret)
		ds.SslCertPath = ""
		ds.ObfuscatedSslKey = obfuscate(ds.GetSslKey(), secret)
		ds.SslKey = ""
		ds.ObfuscatedSslKeyPath = obfuscate(ds.GetSslKeyPath(), secret)
		ds.SslKeyPath = ""
		ds.ObfuscatedSshPassword = obfuscate(ds.GetSshPassword(), secret)
		ds.SshPassword = ""
		ds.ObfuscatedSshPrivateKey = obfuscate(ds.GetSshPrivateKey(), secret)
		ds.SshPrivateKey = ""
		ds.ObfuscatedAuthenticationPrivateKey = obfuscate(ds.GetAuthenticationPrivateKey(), secret)
		ds.AuthenticationPrivateKey = ""
		ds.ObfuscatedAuthenticationPrivateKeyPassphrase = obfuscate(ds.GetAuthenticationPrivateKeyPassphrase(), secret)
		ds.AuthenticationPrivateKeyPassphrase = ""
		ds.ObfuscatedMasterPassword = obfuscate(ds.GetMasterPassword(), secret)
		ds.MasterPassword = ""

		if azureCredential := ds.GetAzureCredential(); azureCredential != nil {
			azureCredential.ObfuscatedClientSecret = obfuscate(azureCredential.ClientSecret, secret)
			azureCredential.ClientSecret = ""
		}
		if awsCredential := ds.GetAwsCredential(); awsCredential != nil {
			awsCredential.ObfuscatedAccessKeyId = obfuscate(awsCredential.AccessKeyId, secret)
			awsCredential.AccessKeyId = ""

			awsCredential.ObfuscatedSecretAccessKey = obfuscate(awsCredential.SecretAccessKey, secret)
			awsCredential.SecretAccessKey = ""

			awsCredential.ObfuscatedSessionToken = obfuscate(awsCredential.SessionToken, secret)
			awsCredential.SessionToken = ""
		}
		if gcpCredential := ds.GetGcpCredential(); gcpCredential != nil {
			gcpCredential.ObfuscatedContent = obfuscate(gcpCredential.Content, secret)
			gcpCredential.Content = ""
		}
		if externalSecret := ds.GetExternalSecret(); externalSecret != nil {
			externalSecret.ObfuscatedVaultSslCa = obfuscate(externalSecret.GetVaultSslCa(), secret)
			externalSecret.VaultSslCa = ""
			externalSecret.ObfuscatedVaultSslCert = obfuscate(externalSecret.GetVaultSslCert(), secret)
			externalSecret.VaultSslCert = ""
			externalSecret.ObfuscatedVaultSslKey = obfuscate(externalSecret.GetVaultSslKey(), secret)
			externalSecret.VaultSslKey = ""
		}
	}
	return redacted, nil
}

// deobfuscateInstances deobfuscate in-place.
func (s *Store) deobfuscateInstances(ctx context.Context, instances []*InstanceMessage) error {
	secret, err := s.GetAuthSecret(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get auth secret")
	}

	for _, instance := range instances {
		for _, ds := range instance.Metadata.GetDataSources() {
			password, err := unobfuscate(ds.GetObfuscatedPassword(), secret)
			if err != nil {
				return err
			}
			ds.Password = password

			sslCa, err := unobfuscate(ds.GetObfuscatedSslCa(), secret)
			if err != nil {
				return err
			}
			ds.SslCa = sslCa
			sslCaPath, err := unobfuscate(ds.GetObfuscatedSslCaPath(), secret)
			if err != nil {
				return err
			}
			ds.SslCaPath = sslCaPath

			sslCert, err := unobfuscate(ds.GetObfuscatedSslCert(), secret)
			if err != nil {
				return err
			}
			ds.SslCert = sslCert
			sslCertPath, err := unobfuscate(ds.GetObfuscatedSslCertPath(), secret)
			if err != nil {
				return err
			}
			ds.SslCertPath = sslCertPath

			sslKey, err := unobfuscate(ds.GetObfuscatedSslKey(), secret)
			if err != nil {
				return err
			}
			ds.SslKey = sslKey
			sslKeyPath, err := unobfuscate(ds.GetObfuscatedSslKeyPath(), secret)
			if err != nil {
				return err
			}
			ds.SslKeyPath = sslKeyPath

			sshPassword, err := unobfuscate(ds.GetObfuscatedSshPassword(), secret)
			if err != nil {
				return err
			}
			ds.SshPassword = sshPassword

			sshPrivateKey, err := unobfuscate(ds.GetObfuscatedSshPrivateKey(), secret)
			if err != nil {
				return err
			}
			ds.SshPrivateKey = sshPrivateKey

			authenticationPrivateKey, err := unobfuscate(ds.GetObfuscatedAuthenticationPrivateKey(), secret)
			if err != nil {
				return err
			}
			ds.AuthenticationPrivateKey = authenticationPrivateKey

			authenticationPrivateKeyPassphrase, err := unobfuscate(ds.GetObfuscatedAuthenticationPrivateKeyPassphrase(), secret)
			if err != nil {
				return err
			}
			ds.AuthenticationPrivateKeyPassphrase = authenticationPrivateKeyPassphrase

			masterPassword, err := unobfuscate(ds.GetObfuscatedMasterPassword(), secret)
			if err != nil {
				return err
			}
			ds.MasterPassword = masterPassword

			if azureCredential := ds.GetAzureCredential(); azureCredential != nil {
				clientSecret, err := unobfuscate(azureCredential.ObfuscatedClientSecret, secret)
				if err != nil {
					return err
				}
				ds.GetAzureCredential().ClientSecret = clientSecret
			}

			if awsCredential := ds.GetAwsCredential(); awsCredential != nil {
				accessKeyID, err := unobfuscate(awsCredential.ObfuscatedAccessKeyId, secret)
				if err != nil {
					return err
				}
				awsCredential.AccessKeyId = accessKeyID

				secretAccessKey, err := unobfuscate(awsCredential.ObfuscatedSecretAccessKey, secret)
				if err != nil {
					return err
				}
				awsCredential.SecretAccessKey = secretAccessKey

				sessionToken, err := unobfuscate(awsCredential.ObfuscatedSessionToken, secret)
				if err != nil {
					return err
				}
				awsCredential.SessionToken = sessionToken
			}

			if gcpCredential := ds.GetGcpCredential(); gcpCredential != nil {
				content, err := unobfuscate(gcpCredential.ObfuscatedContent, secret)
				if err != nil {
					return err
				}
				gcpCredential.Content = content
			}

			if externalSecret := ds.GetExternalSecret(); externalSecret != nil {
				sslCa, err := unobfuscate(externalSecret.GetObfuscatedVaultSslCa(), secret)
				if err != nil {
					return err
				}
				externalSecret.VaultSslCa = sslCa

				sslCert, err := unobfuscate(externalSecret.GetObfuscatedVaultSslCert(), secret)
				if err != nil {
					return err
				}
				externalSecret.VaultSslCert = sslCert

				sslKey, err := unobfuscate(externalSecret.GetObfuscatedVaultSslKey(), secret)
				if err != nil {
					return err
				}
				externalSecret.VaultSslKey = sslKey
			}
		}
	}
	return nil
}

// DeleteInstance permanently purges a soft-deleted instance and all related resources.
// This operation is irreversible and should only be used for:
// - Administrative cleanup of old soft-deleted instances
// - Test cleanup
// Following AIP-164/165, this only works on instances where deleted = TRUE.
func (s *Store) DeleteInstance(ctx context.Context, workspace string, resourceID string) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()
	// Delete query history before database-scoped rows.
	q := qb.Q().Space(`
		DELETE FROM query_history
		WHERE database LIKE 'instances/' || ? || '/databases/%'
		   OR database LIKE 'projects/%/instances/' || ? || '/databases/%'
	`, resourceID, resourceID)
	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrap(err, "failed to build query history delete query")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete query history for instance %s", resourceID)
	}

	// Delete task_run_log entries for tasks associated with this instance
	q = qb.Q().Space(`
		DELETE FROM task_run_log trl
		USING task_run tr, task t
		WHERE trl.project = tr.project
		  AND trl.task_run_id = tr.id
		  AND tr.project = t.project
		  AND tr.task_id = t.id
		  AND t.instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete task_run_log for instance %s", resourceID)
	}

	// Delete task_run entries for tasks associated with this instance
	q = qb.Q().Space(`
		DELETE FROM task_run tr
		USING task t
		WHERE tr.project = t.project
		  AND tr.task_id = t.id
		  AND t.instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete task_run for instance %s", resourceID)
	}

	// Delete tasks associated with this instance
	q = qb.Q().Space(`
		DELETE FROM task WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete tasks for instance %s", resourceID)
	}

	// Delete changelogs associated with this instance
	q = qb.Q().Space(`
		DELETE FROM changelog WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete changelogs for instance %s", resourceID)
	}

	// Delete sync_history associated with this instance
	q = qb.Q().Space(`
		DELETE FROM sync_history WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete sync_history for instance %s", resourceID)
	}

	// Delete revisions associated with this instance
	q = qb.Q().Space(`
		DELETE FROM revision WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete revisions for instance %s", resourceID)
	}

	// Delete db_schema entries associated with databases on this instance
	q = qb.Q().Space(`
		DELETE FROM db_schema WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete db_schema for instance %s", resourceID)
	}

	// Delete databases associated with this instance
	q = qb.Q().Space(`
		DELETE FROM db WHERE instance = ?
	`, resourceID)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to delete databases for instance %s", resourceID)
	}

	// Lock the instance while checking the required deleted state.
	var deleted bool
	if err := tx.QueryRowContext(ctx, `
		SELECT deleted
		FROM instance
		WHERE resource_id = $1 AND workspace = $2
		FOR UPDATE
	`, resourceID, workspace).Scan(&deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Errorf("instance %s not found or not marked as deleted", resourceID)
		}
		return errors.Wrapf(err, "failed to lock instance %s", resourceID)
	}
	if !deleted {
		return errors.Errorf("instance %s not found or not marked as deleted", resourceID)
	}
	// Delete the soft-deleted instance.
	q = qb.Q().Space(`
		DELETE FROM instance
		WHERE resource_id = ? AND deleted = TRUE AND workspace = ?
	`, resourceID, workspace)
	query, args, err = q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return errors.Wrapf(err, "failed to delete instance %s", resourceID)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "failed to get rows affected")
	}
	if rowsAffected == 0 {
		return errors.Errorf("instance %s not found or not marked as deleted", resourceID)
	}

	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit transaction")
	}

	// Publish cache invalidation only after the purge commits.
	s.instanceCache.Remove(getInstanceCacheKey(resourceID))
	s.removeInstanceDatabasesFromCache(instanceRef{workspace: workspace, resourceID: resourceID})
	dbSchemaCachePrefix := getDBSchemaCacheKey(resourceID, "")
	for _, key := range s.dbSchemaCache.Keys() {
		if strings.HasPrefix(key, dbSchemaCachePrefix) {
			s.dbSchemaCache.Remove(key)
		}
	}

	return nil
}

func GetListInstanceFilter(filter string) (*qb.Query, error) {
	if filter == "" {
		return nil, nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return nil, err
	}

	var getFilter func(expr celast.Expr) (*qb.Query, error)

	parseToSQL := func(variable, value any) (*qb.Query, error) {
		// Handle label filters like "labels.org_group"
		if varStr, ok := variable.(string); ok {
			if labelKey, ok := strings.CutPrefix(varStr, "labels."); ok {
				return buildLabelFilterSQL("instance.metadata", labelKey, value)
			}
		}

		switch variable {
		case "name":
			return qb.Q().Space("instance.metadata->>'title' = ?", value.(string)), nil
		case "resource_id":
			return qb.Q().Space("instance.resource_id = ?", value.(string)), nil
		case "environment":
			environment, ok := value.(string)
			if !ok {
				return nil, errors.Errorf("failed to parse value %v to string", value)
			}
			if environment != "" {
				environmentID, err := common.GetEnvironmentID(environment)
				if err != nil {
					return nil, errors.Errorf("invalid environment filter %q", value)
				}
				return qb.Q().Space("instance.environment = ?", environmentID), nil
			}
			return qb.Q().Space("instance.environment IS NULL"), nil
		case "state":
			v1State, ok := v1pb.State_value[value.(string)]
			if !ok {
				return nil, errors.Errorf("invalid state filter %q", value)
			}
			return qb.Q().Space("instance.deleted = ?", v1pb.State(v1State) == v1pb.State_DELETED), nil
		case "engine":
			v1Engine, ok := v1pb.Engine_value[value.(string)]
			if !ok {
				return nil, errors.Errorf("invalid engine filter %q", value)
			}
			engine := convertEngine(v1pb.Engine(v1Engine))
			return qb.Q().Space("instance.metadata->>'engine' = ?", engine), nil
		case "host":
			return qb.Q().Space(
				`instance.metadata -> 'dataSources' @> jsonb_build_array(jsonb_build_object('host', ?))`,
				value.(string)), nil
		case "port":
			return qb.Q().Space(
				`instance.metadata -> 'dataSources' @> jsonb_build_array(jsonb_build_object('port', ?))`,
				value.(string)), nil
		case "project":
			projectID, err := common.GetProjectID(value.(string))
			if err != nil {
				return nil, errors.Errorf("invalid project filter %q", value)
			}
			return qb.Q().Space(
				`(instance.project = ? OR EXISTS (SELECT 1 FROM db WHERE db.instance = instance.resource_id AND db.project = ?))`,
				projectID, projectID), nil
		default:
			return nil, errors.Errorf("unsupport variable %q", variable)
		}
	}

	parseToEngineSQL := func(expr celast.Expr) (*qb.Query, error) {
		variable, value := getVariableAndValueFromExpr(expr)
		if variable != "engine" {
			return nil, errors.Errorf(`only "engine" support "engine in [xx]"/"!(engine in [xx])" operator`)
		}
		if value == nil {
			return nil, errors.Errorf(`empty value %v for "engine" operator`, value)
		}
		list, ok := value.([]any)
		if !ok {
			return nil, errors.Errorf(`expect list, got %T, hint: filter engine in ["xx"]`, value)
		}
		if len(list) == 0 {
			return nil, errors.Errorf(`empty value %v for "engine" operator`, value)
		}

		engineList := make([]any, len(list))
		for i, raw := range list {
			engine, ok := raw.(string)
			if !ok {
				return nil, errors.Errorf(`expect string, got %T for engine %v`, raw, raw)
			}
			v1Engine, ok := v1pb.Engine_value[engine]
			if !ok {
				return nil, errors.Errorf(`invalid engine filter %q`, engine)
			}
			storeEngine := convertEngine(v1pb.Engine(v1Engine))
			engineList[i] = storeEngine
		}
		return qb.Q().Space("instance.metadata->>'engine' = ANY(?)", engineList), nil
	}

	getFilter = func(expr celast.Expr) (*qb.Query, error) {
		q := qb.Q()
		switch expr.Kind() {
		case celast.CallKind:
			functionName := expr.AsCall().FunctionName()
			switch functionName {
			case celoperators.LogicalOr:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.Or("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.LogicalAnd:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.And("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.Equals:
				variable, value := getVariableAndValueFromExpr(expr)
				return parseToSQL(variable, value)
			case celoverloads.Contains:
				variable := expr.AsCall().Target().AsIdent()
				args := expr.AsCall().Args()
				if len(args) != 1 {
					return nil, errors.Errorf(`invalid args for %q`, variable)
				}
				value := args[0].AsLiteral().Value()
				strValue, ok := value.(string)
				if !ok {
					return nil, errors.Errorf("expect string, got %T, hint: filter literals should be string", value)
				}
				if strValue == "" {
					return nil, errors.Errorf(`empty value for %q`, variable)
				}

				switch variable {
				case "name":
					return qb.Q().Space("LOWER(instance.metadata->>'title') LIKE ? ESCAPE '\\'", containsPattern(strings.ToLower(strValue))), nil
				case "resource_id":
					return qb.Q().Space("LOWER(instance.resource_id) LIKE ? ESCAPE '\\'", containsPattern(strings.ToLower(strValue))), nil
				case "host", "port":
					return qb.Q().Space(
						fmt.Sprintf(`EXISTS (SELECT 1 FROM jsonb_array_elements(instance.metadata -> 'dataSources') AS ds WHERE ds ->> '%s' LIKE ? ESCAPE '\')`, variable),
						containsPattern(strValue)), nil
				default:
					return nil, errors.Errorf("unsupport variable %q", variable)
				}
			case celoperators.In:
				variable, value := getVariableAndValueFromExpr(expr)
				if variable == "engine" {
					return parseToEngineSQL(expr)
				} else if labelKey, ok := strings.CutPrefix(variable, "labels."); ok {
					return buildLabelFilterSQL("instance.metadata", labelKey, value)
				}
				return nil, errors.Errorf("unsupport variable %q", variable)
			case celoperators.LogicalNot:
				args := expr.AsCall().Args()
				if len(args) != 1 {
					return nil, errors.Errorf(`only support !(engine in ["{engine1}", "{engine2}"]) format`)
				}
				qq, err := getFilter(args[0])
				if err != nil {
					return nil, err
				}
				return qb.Q().Space("(NOT (?))", qq), nil
			default:
				return nil, errors.Errorf("unexpected function %v", functionName)
			}
		default:
			return nil, errors.Errorf("unexpected expr kind %v", expr.Kind())
		}
	}

	q, err := getFilter(ast.NativeRep().Expr())
	if err != nil {
		return nil, err
	}
	return qb.Q().Space("(?)", q), nil
}

func convertEngine(engine v1pb.Engine) string {
	return storepb.Engine_name[int32(engine)]
}

func GetInstanceOrders(orderBy string) ([]*OrderByKey, error) {
	keys, err := parseOrderBy(orderBy)
	if err != nil {
		return nil, err
	}

	orderByKeys := []*OrderByKey{}
	for _, orderByKey := range keys {
		switch orderByKey.Key {
		case "title":
			orderByKeys = append(orderByKeys, &OrderByKey{
				Key:       "instance.metadata->>'title'",
				SortOrder: orderByKey.SortOrder,
			})
		case "environment":
			orderByKeys = append(orderByKeys, &OrderByKey{
				Key:       "instance.environment",
				SortOrder: orderByKey.SortOrder,
			})
		default:
			return nil, errors.Errorf(`invalid order key "%v"`, orderByKey.Key)
		}
	}

	return orderByKeys, nil
}

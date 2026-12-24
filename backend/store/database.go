package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	celoverloads "github.com/google/cel-go/common/overloads"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// DatabaseMessage is the message for database.
type DatabaseMessage struct {
	ProjectID         string
	InstanceProjectID *string
	InstanceID        string
	DatabaseName      string

	EnvironmentID          *string
	EffectiveEnvironmentID *string

	Deleted  bool
	Metadata *storepb.DatabaseMetadata
	Engine   storepb.Engine
}

func (d *DatabaseMessage) String() string {
	return common.FormatDatabase(d.InstanceID, d.DatabaseName)
}

// ResourceName returns the canonical database resource name for the owning instance scope.
func (d *DatabaseMessage) ResourceName() string {
	if d.InstanceProjectID != nil {
		return common.FormatProjectDatabase(*d.InstanceProjectID, d.InstanceID, d.DatabaseName)
	}
	return common.FormatDatabase(d.InstanceID, d.DatabaseName)
}

// UpdateDatabaseMessage is the mssage for updating a database.
type UpdateDatabaseMessage struct {
	InstanceID   string
	DatabaseName string

	ProjectID *string
	Deleted   *bool
	// Empty string will unset the environment.
	EnvironmentID *string
	// MetadataUpdates run inside a write transaction. Callbacks must not acquire
	// another store connection; compute any required store reads before UpdateDatabase.
	MetadataUpdates []func(*storepb.DatabaseMetadata)
	// ValidateReplaced, when set, sees the project, environment and metadata of
	// the stored database, locked until this write commits. Its error aborts the
	// write.
	ValidateReplaced func(previous *DatabaseMessage) error
}

// BatchUpdateDatabases is the message for batch updating databases.
type BatchUpdateDatabases struct {
	// Workspace scopes the update to databases whose instance belongs to this workspace.
	// Empty string skips filtering (cross-workspace).
	Workspace           string
	ProjectID           *string
	FindByEnvironmentID *string
	// Empty string will unset the environment.
	EnvironmentID *string
}

// DatabaseKey is the primary key of a database.
type DatabaseKey struct {
	InstanceID   string
	DatabaseName string
}

// FindDatabaseMessage is the message for finding databases.
type FindDatabaseMessage struct {
	// Workspace filters databases by the parent instance's workspace.
	// Empty string skips filtering (for cross-workspace queries like runners).
	Workspace              string
	ProjectID              *string
	ProjectIDs             *[]string
	EffectiveEnvironmentID *string
	InstanceID             *string
	DatabaseName           *string
	DatabaseNames          []string
	Engine                 *storepb.Engine
	// Keys finds databases by primary key. An empty set matches no database.
	Keys *[]DatabaseKey
	// When this is used, we will return databases from archived instances or environments.
	// This is used for existing tasks with archived databases.
	ShowDeleted bool

	FilterQ     *qb.Query
	Limit       *int
	Offset      *int
	OrderByKeys []*OrderByKey
}

// GetDatabase gets a database.
func (s *Store) GetDatabase(ctx context.Context, find *FindDatabaseMessage) (*DatabaseMessage, error) {
	databases, err := s.ListDatabases(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(databases) == 0 {
		return nil, nil
	}
	if len(databases) > 1 {
		return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("found %d database with filter %+v, expect 1", len(databases), find)}
	}
	return databases[0], nil
}

// ListDatabases lists all databases.
func (s *Store) ListDatabases(ctx context.Context, find *FindDatabaseMessage) ([]*DatabaseMessage, error) {
	from := qb.Q().Space("db")
	where := qb.Q().Space("TRUE")

	if filterQ := find.FilterQ; filterQ != nil {
		where.And("?", filterQ)
		// Check if the filter requires the db_schema table for table filtering
		sql, _, err := filterQ.ToSQL()
		if err == nil && strings.Contains(sql, "ds.metadata") {
			from.Space("INNER JOIN db_schema ds ON db.instance = ds.instance AND db.name = ds.db_name")
		}
	}

	from.Space("LEFT JOIN instance ON db.instance = instance.resource_id")

	if find.Workspace != "" {
		where.And("instance.workspace = ?", find.Workspace)
	}
	if v := find.ProjectID; v != nil {
		where.And("db.project = ?", *v)
	}
	if v := find.ProjectIDs; v != nil {
		// Applied even when empty: an empty set must match no database, since
		// it is how a caller who can read no project is listed.
		where.And("db.project = ANY(?)", *v)
	}
	if v := find.EffectiveEnvironmentID; v != nil {
		where.And(`COALESCE(
			db.environment,
			instance.environment
		) = ?`, *v)
	}
	if v := find.InstanceID; v != nil {
		where.And("db.instance = ?", *v)
	}
	if v := find.DatabaseName; v != nil {
		where.And("db.name = ?", *v)
	}
	if len(find.DatabaseNames) > 0 {
		where.And("db.name = ANY(?)", find.DatabaseNames)
	}
	if v := find.Keys; v != nil {
		instances, names := make([]string, 0, len(*v)), make([]string, 0, len(*v))
		for _, key := range *v {
			instances, names = append(instances, key.InstanceID), append(names, key.DatabaseName)
		}
		where.And("(db.instance, db.name) IN (SELECT * FROM unnest(?::TEXT[], ?::TEXT[]))", instances, names)
	}
	if v := find.Engine; v != nil {
		where.And("instance.metadata->>'engine' = ?", v.String())
	}
	if !find.ShowDeleted {
		where.And("instance.deleted = ?", false)
		where.And("db.deleted = ?", false)
	}

	q := qb.Q().Space(`
		SELECT
			db.project,
			instance.project,
			COALESCE(
				db.environment,
				instance.environment
			),
			db.environment,
			db.instance,
			db.name,
			db.deleted,
			db.metadata,
			instance.metadata->>'engine'
		FROM ?
		WHERE ?
	`, from, where)

	// Neither project nor name identifies a database; (instance, name) is the
	// primary key. That stays unique in the result only because every join
	// above is at most 1:1 — db_schema is joined on its own full primary key,
	// and instance.resource_id is a primary key. A one-to-many join added here
	// would duplicate rows and silently un-stabilize paging again.
	//
	// A caller sorting by instance or name repeats that column below, which
	// PostgreSQL ignores as a redundant sort key.
	orderBy := []string{}
	for _, v := range find.OrderByKeys {
		orderBy = append(orderBy, fmt.Sprintf("%s %s", v.Key, v.SortOrder.String()))
	}
	if len(orderBy) == 0 {
		orderBy = append(orderBy, "db.project ASC")
	}
	orderBy = append(orderBy, "db.instance ASC", "db.name ASC")
	q.Space("ORDER BY " + strings.Join(orderBy, ", "))

	if v := find.Limit; v != nil {
		q.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		q.Space("OFFSET ?", *v)
	}

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql %+v", q)
	}

	var databases []*DatabaseMessage
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		databaseMessage := &DatabaseMessage{}
		var metadataString string
		var instanceProject, effectiveEnvironment, environment, engine sql.NullString
		if err := rows.Scan(
			&databaseMessage.ProjectID,
			&instanceProject,
			&effectiveEnvironment,
			&environment,
			&databaseMessage.InstanceID,
			&databaseMessage.DatabaseName,
			&databaseMessage.Deleted,
			&metadataString,
			&engine,
		); err != nil {
			return nil, err
		}
		if instanceProject.Valid {
			databaseMessage.InstanceProjectID = &instanceProject.String
		}
		if effectiveEnvironment.Valid {
			databaseMessage.EffectiveEnvironmentID = &effectiveEnvironment.String
		}
		if environment.Valid {
			databaseMessage.EnvironmentID = &environment.String
		}
		if engine.Valid {
			if v, ok := storepb.Engine_value[engine.String]; ok {
				databaseMessage.Engine = storepb.Engine(v)
			}
		}

		var metadata storepb.DatabaseMetadata
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(metadataString), &metadata); err != nil {
			return nil, err
		}
		databaseMessage.Metadata = &metadata

		databases = append(databases, databaseMessage)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return databases, nil
}

// CreateDatabaseDefault creates a database discovered by schema sync.
func (s *Store) CreateDatabaseDefault(ctx context.Context, create *DatabaseMessage) (*DatabaseMessage, error) {
	err := s.withDatabaseWrite(ctx, create.InstanceID, create.DatabaseName, nil, func(tx *sql.Tx, ownership *databaseOwnership) error {
		projectID, err := ownership.projectForDefaultCreate(create.ProjectID)
		if err != nil {
			return err
		}
		query, args, err := qb.Q().Space(`INSERT INTO db (instance, project, name, deleted)
			VALUES (?, ?, ?, ?)
			ON CONFLICT (instance, name) DO UPDATE SET deleted = EXCLUDED.deleted`,
			create.InstanceID, projectID, create.DatabaseName, false).ToSQL()
		if err != nil {
			return errors.Wrap(err, "failed to build sql")
		}
		_, err = tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetDatabase(ctx, &FindDatabaseMessage{InstanceID: &create.InstanceID, DatabaseName: &create.DatabaseName, ShowDeleted: true})
}

// UpsertDatabase upserts a database.
func (s *Store) UpsertDatabase(ctx context.Context, create *DatabaseMessage) (*DatabaseMessage, error) {
	metadata, err := protojson.Marshal(create.Metadata)
	if err != nil {
		return nil, err
	}
	var environment *string
	if create.EnvironmentID != nil && *create.EnvironmentID != "" {
		environment = create.EnvironmentID
	}
	err = s.withDatabaseWrite(ctx, create.InstanceID, create.DatabaseName, nil, func(tx *sql.Tx, ownership *databaseOwnership) error {
		projectID, err := ownership.projectForUpsert(create.ProjectID)
		if err != nil {
			return err
		}
		// The SET overwrites project, environment and metadata; the WHERE keeps
		// a row in its own project and must stay in the statement so the refusal
		// is atomic with the write. A soft-deleted row is held too, not exempted:
		// `deleted` also marks a live database the instance's sync allowlist
		// excluded, which the store cannot tell from a freed name. The only
		// caller is the create-database task.
		query, args, err := qb.Q().Space(`INSERT INTO db (instance, project, environment, name, deleted, metadata)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (instance, name) DO UPDATE SET
				project = EXCLUDED.project, environment = EXCLUDED.environment,
				name = EXCLUDED.name, metadata = EXCLUDED.metadata
			WHERE db.project = EXCLUDED.project
			RETURNING name`,
			create.InstanceID, projectID, environment, create.DatabaseName, create.Deleted, metadata).ToSQL()
		if err != nil {
			return errors.Wrap(err, "failed to build sql")
		}
		var name string
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&name); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return common.Errorf(common.Invalid, "a database with this name already belongs to another project on this instance")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetDatabase(ctx, &FindDatabaseMessage{InstanceID: &create.InstanceID, DatabaseName: &create.DatabaseName, ShowDeleted: true})
}

// UpdateDatabase updates a database.
func (s *Store) UpdateDatabase(ctx context.Context, patch *UpdateDatabaseMessage) (*DatabaseMessage, error) {
	err := s.withDatabaseWrite(ctx, patch.InstanceID, patch.DatabaseName, nil, func(tx *sql.Tx, ownership *databaseOwnership) error {
		if !ownership.exists {
			return common.Errorf(common.NotFound, "database %s not found", common.FormatDatabase(patch.InstanceID, patch.DatabaseName))
		}
		metadata := &storepb.DatabaseMetadata{}
		if patch.ValidateReplaced != nil || len(patch.MetadataUpdates) > 0 {
			if err := common.ProtojsonUnmarshaler.Unmarshal(ownership.metadata, metadata); err != nil {
				return errors.Wrapf(err, "failed to unmarshal metadata for database %q", common.FormatDatabase(patch.InstanceID, patch.DatabaseName))
			}
		}
		if patch.ValidateReplaced != nil {
			if err := patch.ValidateReplaced(&DatabaseMessage{
				InstanceID:    patch.InstanceID,
				DatabaseName:  patch.DatabaseName,
				ProjectID:     ownership.projectID,
				EnvironmentID: ownership.environmentID,
				Metadata:      metadata,
			}); err != nil {
				return err
			}
		}
		projectID, err := ownership.projectForUpdate(patch.ProjectID)
		if err != nil {
			return err
		}
		set := qb.Q()
		if patch.ProjectID != nil {
			set.Comma("project = ?", projectID)
		}
		if v := patch.EnvironmentID; v != nil {
			if *v == "" {
				set.Comma("environment = NULL")
			} else {
				set.Comma("environment = ?", *v)
			}
		}
		if v := patch.Deleted; v != nil {
			set.Comma("deleted = ?", *v)
		}
		if len(patch.MetadataUpdates) > 0 {
			for _, update := range patch.MetadataUpdates {
				update(metadata)
			}
			metadataBytes, err := protojson.Marshal(metadata)
			if err != nil {
				return err
			}
			set.Comma("metadata = ?", metadataBytes)
		}
		if set.Len() == 0 {
			return errors.New("no fields to update")
		}
		query, args, err := qb.Q().Space("UPDATE db SET ? WHERE instance = ? AND name = ?", set, patch.InstanceID, patch.DatabaseName).ToSQL()
		if err != nil {
			return errors.Wrap(err, "failed to build sql")
		}
		_, err = tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetDatabase(ctx, &FindDatabaseMessage{InstanceID: &patch.InstanceID, DatabaseName: &patch.DatabaseName, ShowDeleted: true})
}

// BatchUpdateDatabases updates databases in batch.
func (s *Store) BatchUpdateDatabases(ctx context.Context, databases []*DatabaseMessage, update *BatchUpdateDatabases) error {
	set := qb.Q()
	if update.ProjectID != nil {
		if *update.ProjectID == "" {
			return common.Errorf(common.Invalid, "database project cannot be empty")
		}
		set.Comma("project = ?", *update.ProjectID)
	}
	if v := update.EnvironmentID; v != nil {
		if *v == "" {
			set.Comma("environment = NULL")
		} else {
			set.Comma("environment = ?", *v)
		}
	}
	if set.Len() == 0 {
		return errors.New("no update field specified")
	}
	where := qb.Q()
	if v := update.FindByEnvironmentID; v != nil {
		where.Or("db.environment = ?", *v)
	}
	if len(databases) > 0 {
		instances, names := make([]string, 0, len(databases)), make([]string, 0, len(databases))
		for _, database := range databases {
			instances, names = append(instances, database.InstanceID), append(names, database.DatabaseName)
		}
		where.Or(`(db.instance, db.name) IN (SELECT * FROM unnest(?::TEXT[], ?::TEXT[]))`, instances, names)
	}
	if where.Len() == 0 {
		return errors.New("empty where")
	}
	if update.Workspace != "" {
		where.And("db.instance IN (SELECT resource_id FROM instance WHERE workspace = ?)", update.Workspace)
	}

	return s.withDatabaseBatchWrite(ctx, func(tx *sql.Tx) error {
		locked, err := lockDatabaseBatchTargets(ctx, tx, where)
		if err != nil {
			return err
		}
		instances, err := lockDatabaseBatchInstances(ctx, tx, locked)
		if err != nil {
			return err
		}
		if update.ProjectID != nil {
			for instanceID, instance := range instances {
				if instance.deleted {
					return common.Errorf(common.Conflict, "instance %s is archived", instanceID)
				}
			}
		}
		// Atomic validation: any invalid target rejects the whole batch before
		// any row is updated.
		if update.ProjectID != nil {
			for _, target := range locked {
				if instanceProject := instances[target.instanceID].projectID; instanceProject != "" {
					if target.projectID != instanceProject || instanceProject != *update.ProjectID {
						return common.Errorf(common.Invalid, "cannot move a project instance database to another project")
					}
				}
			}
		}
		if len(locked) == 0 {
			return nil
		}
		updateInstances, updateNames := make([]string, 0, len(locked)), make([]string, 0, len(locked))
		for _, target := range locked {
			updateInstances = append(updateInstances, target.instanceID)
			updateNames = append(updateNames, target.databaseName)
		}
		q := qb.Q().Space(`
			UPDATE db SET ?
			FROM unnest(?::TEXT[], ?::TEXT[]) AS u(instance, name)
			WHERE db.instance = u.instance AND db.name = u.name
		`, set, updateInstances, updateNames)
		query, args, err := q.ToSQL()
		if err != nil {
			return errors.Wrap(err, "failed to build batch database update sql")
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return errors.Wrap(err, "failed to update databases")
		}
		return nil
	})
}

type databaseBatchTarget struct {
	instanceID   string
	databaseName string
	projectID    string
}

func (s *Store) withDatabaseBatchWrite(ctx context.Context, write func(*sql.Tx) error) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin batch database transaction")
	}
	defer tx.Rollback()
	if err := write(tx); err != nil {
		return err
	}
	return errors.Wrap(tx.Commit(), "failed to commit batch database transaction")
}

// lockDatabaseBatchTargets locks the batch targets in full primary-key order.
// Only db rows are locked.
func lockDatabaseBatchTargets(ctx context.Context, tx *sql.Tx, where *qb.Query) ([]databaseBatchTarget, error) {
	q := qb.Q().Space(`
		SELECT db.instance, db.name, db.project
		FROM db
		JOIN instance ON instance.resource_id = db.instance
		WHERE ?
	`, where)
	q.Space("ORDER BY db.instance, db.name FOR UPDATE OF db")
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build batch database lock query")
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to lock batch database targets")
	}
	defer rows.Close()
	var locked []databaseBatchTarget
	for rows.Next() {
		var target databaseBatchTarget
		if err := rows.Scan(&target.instanceID, &target.databaseName, &target.projectID); err != nil {
			return nil, errors.Wrap(err, "failed to scan locked batch database target")
		}
		locked = append(locked, target)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read locked batch database targets")
	}
	return locked, nil
}

type databaseBatchInstance struct {
	projectID string
	deleted   bool
}

// lockDatabaseBatchInstances locks the instances of the locked targets in
// sorted order and returns their current lifecycle and owning project.
func lockDatabaseBatchInstances(ctx context.Context, tx *sql.Tx, targets []databaseBatchTarget) (map[string]databaseBatchInstance, error) {
	instanceIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		instanceIDs = append(instanceIDs, target.instanceID)
	}
	slices.Sort(instanceIDs)
	instanceIDs = slices.Compact(instanceIDs)
	instances := make(map[string]databaseBatchInstance, len(instanceIDs))
	if len(instanceIDs) == 0 {
		return instances, nil
	}
	q := qb.Q().Space(`
		SELECT resource_id, project, deleted
		FROM instance
		WHERE resource_id IN (SELECT * FROM unnest(?::TEXT[]))
		ORDER BY resource_id
		FOR NO KEY UPDATE
	`, instanceIDs)
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build batch database instance lock query")
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to lock batch database instances")
	}
	defer rows.Close()
	for rows.Next() {
		var instanceID string
		var project sql.NullString
		var deleted bool
		if err := rows.Scan(&instanceID, &project, &deleted); err != nil {
			return nil, errors.Wrap(err, "failed to scan locked batch database instance")
		}
		instance := databaseBatchInstance{deleted: deleted}
		if project.Valid {
			instance.projectID = project.String
		}
		instances[instanceID] = instance
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read locked batch database instances")
	}
	for _, instanceID := range instanceIDs {
		if _, ok := instances[instanceID]; !ok {
			return nil, common.Errorf(common.NotFound, "instance %s not found", instanceID)
		}
	}
	return instances, nil
}

type databaseOwnership struct {
	exists          bool
	projectID       string
	environmentID   *string
	metadata        []byte
	instanceProject *string
}

func (s *Store) withDatabaseWrite(
	ctx context.Context,
	instanceID, databaseName string,
	lockChild func(*sql.Tx) error,
	write func(*sql.Tx, *databaseOwnership) error,
) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin database write transaction")
	}
	defer tx.Rollback()
	if lockChild != nil {
		if err := lockChild(tx); err != nil {
			return err
		}
	}

	ownership, err := lockDatabaseOwnership(ctx, tx, instanceID, databaseName)
	if err != nil {
		return err
	}
	if err := write(tx, ownership); err != nil {
		return err
	}
	return errors.Wrap(tx.Commit(), "failed to commit database write transaction")
}

func lockDatabaseOwnership(ctx context.Context, tx *sql.Tx, instanceID, databaseName string) (*databaseOwnership, error) {
	ownership := &databaseOwnership{}
	var databaseProject sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT project, environment, metadata FROM db
		WHERE instance = $1 AND name = $2
		FOR UPDATE
	`, instanceID, databaseName).Scan(&databaseProject, &ownership.environmentID, &ownership.metadata); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrapf(err, "failed to lock database %s", common.FormatDatabase(instanceID, databaseName))
	}
	if databaseProject.Valid {
		ownership.exists = true
		ownership.projectID = databaseProject.String
	}

	var instanceProject sql.NullString
	var deleted bool
	if err := tx.QueryRowContext(ctx, `
		SELECT project, deleted FROM instance WHERE resource_id = $1
	`, instanceID).Scan(&instanceProject, &deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "instance %s not found", instanceID)
		}
		return nil, errors.Wrapf(err, "failed to find instance %s", instanceID)
	}
	if deleted {
		return nil, common.Errorf(common.NotFound, "instance %s is deleted", instanceID)
	}
	if instanceProject.Valid {
		projectID := instanceProject.String
		ownership.instanceProject = &projectID
	}
	return ownership, nil
}

func (ownership *databaseOwnership) projectForDefaultCreate(requestedProjectID string) (string, error) {
	if ownership.instanceProject != nil {
		if ownership.exists && ownership.projectID != *ownership.instanceProject {
			return "", common.Errorf(common.Invalid, "database on project instance must belong to project %s", *ownership.instanceProject)
		}
		return *ownership.instanceProject, nil
	}
	if requestedProjectID == "" {
		return "", common.Errorf(common.Invalid, "database project cannot be empty")
	}
	return requestedProjectID, nil
}

func (ownership *databaseOwnership) projectForUpsert(requestedProjectID string) (string, error) {
	if ownership.instanceProject != nil {
		if ownership.exists && (requestedProjectID != *ownership.instanceProject || ownership.projectID != *ownership.instanceProject) {
			return "", common.Errorf(common.Invalid, "database on project instance must belong to project %s", *ownership.instanceProject)
		}
		return *ownership.instanceProject, nil
	}
	if requestedProjectID == "" {
		return "", common.Errorf(common.Invalid, "database project cannot be empty")
	}
	return requestedProjectID, nil
}

func (ownership *databaseOwnership) projectForUpdate(requestedProjectID *string) (string, error) {
	projectID := ownership.projectID
	if requestedProjectID != nil {
		projectID = *requestedProjectID
	}
	if projectID == "" {
		return "", common.Errorf(common.Invalid, "database project cannot be empty")
	}
	if ownership.instanceProject != nil && (ownership.projectID != *ownership.instanceProject || projectID != *ownership.instanceProject) {
		return "", common.Errorf(common.Invalid, "database on project instance must belong to project %s", *ownership.instanceProject)
	}
	return projectID, nil
}

func GetListDatabaseFilter(workspace, filter string) (*qb.Query, error) {
	if filter == "" {
		return nil, nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return nil, err
	}

	var getFilter func(expr celast.Expr) (*qb.Query, error)

	parseToEngineSQL := func(expr celast.Expr) (*qb.Query, error) {
		variable, value := getVariableAndValueFromExpr(expr)
		if variable != "engine" {
			return nil, errors.Errorf(`only "engine" support "engine in [xx]"/"!(engine in [xx])" operator`)
		}

		rawEngineList, ok := value.([]any)
		if !ok {
			return nil, errors.Errorf("invalid engine value %q", value)
		}
		if len(rawEngineList) == 0 {
			return nil, errors.Errorf("empty engine filter")
		}
		engineList := []any{}
		for _, rawEngine := range rawEngineList {
			engineValue, ok := storepb.Engine_value[rawEngine.(string)]
			if !ok {
				return nil, errors.Errorf("invalid engine filter %q", rawEngine)
			}
			engine := storepb.Engine(engineValue)
			engineList = append(engineList, engine.String())
		}

		return qb.Q().Space("instance.metadata->>'engine' = ANY(?)", engineList), nil
	}

	parseToNamesSQL := func(value any) (*qb.Query, error) {
		rawNames, ok := value.([]any)
		if !ok {
			return nil, errors.Errorf("invalid name filter %v", value)
		}
		if len(rawNames) == 0 {
			return nil, errors.Errorf("empty name filter")
		}
		var projectIDs, instanceIDs, databaseNames []string
		for _, rawName := range rawNames {
			name, ok := rawName.(string)
			if !ok {
				return nil, errors.Errorf("invalid name filter %v", rawName)
			}
			projectID, instanceID, databaseName, err := common.GetDatabaseResourceName(name)
			if err != nil {
				return nil, errors.Errorf("invalid name filter %q", name)
			}
			owner := ""
			if projectID != nil {
				owner = *projectID
			}
			projectIDs, instanceIDs, databaseNames = append(projectIDs, owner), append(instanceIDs, instanceID), append(databaseNames, databaseName)
		}
		// The owner is compared too: a database answers only to its canonical name.
		return qb.Q().Space(
			"(db.instance, db.name, COALESCE(instance.project, '')) IN (SELECT * FROM unnest(?::TEXT[], ?::TEXT[], ?::TEXT[]))",
			instanceIDs, databaseNames, projectIDs,
		), nil
	}

	parseToSQL := func(variable, value any) (*qb.Query, error) {
		switch variable {
		case "project":
			projectID, err := common.GetProjectID(value.(string))
			if err != nil {
				return nil, errors.Errorf("invalid project filter %q", value)
			}
			return qb.Q().Space("db.project = ?", projectID), nil
		case "instance":
			instanceName, ok := value.(string)
			if !ok {
				return nil, errors.Errorf("invalid instance filter %q", value)
			}
			if projectID, instanceID, err := common.GetProjectIDInstanceID(instanceName); err == nil {
				return qb.Q().Space("db.instance = ? AND instance.project = ?", instanceID, projectID), nil
			}
			instanceID, err := common.GetInstanceID(instanceName)
			if err != nil {
				return nil, errors.Errorf("invalid instance filter %q", value)
			}
			return qb.Q().Space("db.instance = ? AND instance.project IS NULL", instanceID), nil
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
				return qb.Q().Space("COALESCE(db.environment, instance.environment) = ?", environmentID), nil
			}
			return qb.Q().Space("db.environment IS NULL AND instance.environment IS NULL"), nil
		case "engine":
			engineValue, ok := storepb.Engine_value[value.(string)]
			if !ok {
				return nil, errors.Errorf("invalid engine filter %q", value)
			}
			engine := storepb.Engine(engineValue)
			return qb.Q().Space("instance.metadata->>'engine' = ?", engine.String()), nil
		case "name":
			return qb.Q().Space("db.name = ?", value), nil
		case "exclude_unassigned":
			if excludeUnassigned, ok := value.(bool); excludeUnassigned && ok {
				return qb.Q().Space("db.project != ? AND db.project != 'default'", common.DefaultProjectID(workspace)), nil
			}
			return qb.Q().Space("TRUE"), nil
		case "table":
			return qb.Q().Space(`
				EXISTS (
					SELECT 1
					FROM json_array_elements(ds.metadata->'schemas') AS s,
						 json_array_elements(s->'tables') AS t
					WHERE t->>'name' = ?
				)
			`, value.(string)), nil
		default:
			varStr, ok := variable.(string)
			if !ok {
				return nil, errors.Errorf("unsupport variable %q", variable)
			}
			if labelKey, ok := strings.CutPrefix(varStr, "labels."); ok {
				return buildLabelFilterSQL("db.metadata", labelKey, value)
			}
			return nil, errors.Errorf("unsupport variable %q", variable)
		}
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
				strValue = strings.ToLower(strValue)

				switch variable {
				case "name":
					return qb.Q().Space("LOWER(db.name) LIKE ? ESCAPE '\\'", containsPattern(strValue)), nil
				case "table":
					return qb.Q().Space(`EXISTS (
						SELECT 1
						FROM json_array_elements(ds.metadata->'schemas') AS s,
						 	 json_array_elements(s->'tables') AS t
						WHERE t->>'name' LIKE ? ESCAPE '\')`, containsPattern(strValue)), nil
				default:
					return nil, errors.Errorf(`only "name" or "table" support %q operator, but found %q`, celoverloads.Contains, variable)
				}
			case celoperators.In:
				variable, value := getVariableAndValueFromExpr(expr)
				if variable == "engine" {
					return parseToEngineSQL(expr)
				} else if variable == "name" {
					return parseToNamesSQL(value)
				} else if labelKey, ok := strings.CutPrefix(variable, "labels."); ok {
					return buildLabelFilterSQL("db.metadata", labelKey, value)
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

	filterQ, err := getFilter(ast.NativeRep().Expr())
	if err != nil {
		return nil, err
	}
	return qb.Q().Space("(?)", filterQ), nil
}

func GetDatabaseOrders(orderBy string) ([]*OrderByKey, error) {
	keys, err := parseOrderBy(orderBy)
	if err != nil {
		return nil, err
	}

	orderByKeys := []*OrderByKey{}
	for _, orderByKey := range keys {
		switch orderByKey.Key {
		case "name":
			orderByKeys = append(orderByKeys, &OrderByKey{
				Key:       "db.name",
				SortOrder: orderByKey.SortOrder,
			})
		case "instance":
			orderByKeys = append(orderByKeys, &OrderByKey{
				Key:       "db.instance",
				SortOrder: orderByKey.SortOrder,
			})
		case "project":
			orderByKeys = append(orderByKeys, &OrderByKey{
				Key:       "db.project",
				SortOrder: orderByKey.SortOrder,
			})
		default:
			return nil, errors.Errorf(`invalid order key "%v"`, orderByKey.Key)
		}
	}
	return orderByKeys, nil
}

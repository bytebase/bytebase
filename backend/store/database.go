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
	Deleted       *bool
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

// BatchCreateDatabaseDefault creates the databases schema sync discovered on an
// instance. One that exists but was marked deleted is restored in its own project.
func (s *Store) BatchCreateDatabaseDefault(ctx context.Context, instanceID, requestedProjectID string, databaseNames []string) ([]*DatabaseMessage, error) {
	if len(databaseNames) == 0 {
		return nil, nil
	}
	databaseNames = common.Uniq(databaseNames)
	err := s.withDatabaseBatchWrite(ctx, func(tx *sql.Tx) error {
		existing, err := lockDatabaseBatchTargets(ctx, tx, qb.Q().Space("db.instance = ? AND db.name = ANY(?)", instanceID, databaseNames))
		if err != nil {
			return err
		}
		instanceProject, err := getActiveInstanceProject(ctx, tx, instanceID)
		if err != nil {
			return err
		}
		projectID, err := (&databaseOwnership{instanceProject: instanceProject}).projectForDefaultCreate(requestedProjectID)
		if err != nil {
			return err
		}
		for _, database := range existing {
			ownership := &databaseOwnership{exists: true, projectID: database.projectID, instanceProject: instanceProject}
			if _, err := ownership.projectForDefaultCreate(requestedProjectID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO db (instance, project, name, deleted)
			SELECT $1, $2, name, FALSE FROM unnest($3::TEXT[]) AS name ORDER BY name
			ON CONFLICT (instance, name) DO UPDATE SET deleted = EXCLUDED.deleted
		`, instanceID, projectID, databaseNames)
		return errors.Wrap(err, "failed to create databases")
	})
	if err != nil {
		return nil, err
	}
	return s.ListDatabases(ctx, &FindDatabaseMessage{InstanceID: &instanceID, DatabaseNames: databaseNames, ShowDeleted: true})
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
	databases, err := s.UpdateDatabases(ctx, patch)
	if err != nil {
		return nil, err
	}
	return databases[0], nil
}

// UpdateDatabases applies the patches in order, all or none, and returns the
// database of each patch as the whole batch left it.
func (s *Store) UpdateDatabases(ctx context.Context, patches ...*UpdateDatabaseMessage) ([]*DatabaseMessage, error) {
	if len(patches) == 0 {
		return nil, nil
	}
	keys := make([]DatabaseKey, 0, len(patches))
	for _, patch := range patches {
		keys = append(keys, DatabaseKey{InstanceID: patch.InstanceID, DatabaseName: patch.DatabaseName})
	}
	if err := s.withDatabaseBatchWrite(ctx, func(tx *sql.Tx) error {
		rows, err := lockDatabaseRows(ctx, tx, keys)
		if err != nil {
			return err
		}
		instances, err := getDatabaseInstances(ctx, tx, keys)
		if err != nil {
			return err
		}
		for i, patch := range patches {
			instance := instances[patch.InstanceID]
			if instance == nil {
				return common.Errorf(common.NotFound, "instance %s not found", patch.InstanceID)
			}
			if instance.deleted {
				return common.Errorf(common.NotFound, "instance %s is deleted", patch.InstanceID)
			}
			row := rows[keys[i]]
			if row == nil {
				return common.Errorf(common.NotFound, "database %s not found", common.FormatDatabase(patch.InstanceID, patch.DatabaseName))
			}
			if err := row.apply(patch, instance.projectID); err != nil {
				return err
			}
		}
		return updateDatabaseRows(ctx, tx, rows)
	}); err != nil {
		return nil, err
	}

	databases, err := s.ListDatabases(ctx, &FindDatabaseMessage{Keys: &keys, ShowDeleted: true})
	if err != nil {
		return nil, err
	}
	databaseByKey := make(map[DatabaseKey]*DatabaseMessage, len(databases))
	for _, database := range databases {
		databaseByKey[DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = database
	}
	updated := make([]*DatabaseMessage, 0, len(patches))
	for _, key := range keys {
		updated = append(updated, databaseByKey[key])
	}
	return updated, nil
}

// databaseRow is the columns of a locked database that an update can set.
type databaseRow struct {
	projectID     string
	environmentID *string
	deleted       bool
	metadata      []byte
}

// apply sets on the row what the patch updates. instanceProject is empty for a
// workspace instance.
func (row *databaseRow) apply(patch *UpdateDatabaseMessage, instanceProject string) error {
	metadata := &storepb.DatabaseMetadata{}
	if patch.ValidateReplaced != nil || len(patch.MetadataUpdates) > 0 {
		if err := common.ProtojsonUnmarshaler.Unmarshal(row.metadata, metadata); err != nil {
			return errors.Wrapf(err, "failed to unmarshal metadata for database %q", common.FormatDatabase(patch.InstanceID, patch.DatabaseName))
		}
	}
	if patch.ValidateReplaced != nil {
		if err := patch.ValidateReplaced(&DatabaseMessage{
			InstanceID:    patch.InstanceID,
			DatabaseName:  patch.DatabaseName,
			ProjectID:     row.projectID,
			EnvironmentID: row.environmentID,
			Metadata:      metadata,
		}); err != nil {
			return err
		}
	}
	projectID, err := row.projectForUpdate(patch.ProjectID, instanceProject)
	if err != nil {
		return err
	}
	if patch.ProjectID == nil && patch.EnvironmentID == nil && patch.Deleted == nil && len(patch.MetadataUpdates) == 0 {
		return errors.New("no fields to update")
	}
	row.projectID = projectID
	if v := patch.EnvironmentID; v != nil {
		row.environmentID = v
		if *v == "" {
			row.environmentID = nil
		}
	}
	if v := patch.Deleted; v != nil {
		row.deleted = *v
	}
	if len(patch.MetadataUpdates) > 0 {
		for _, update := range patch.MetadataUpdates {
			update(metadata)
		}
		if row.metadata, err = protojson.Marshal(metadata); err != nil {
			return err
		}
	}
	return nil
}

func (row *databaseRow) projectForUpdate(requestedProjectID *string, instanceProject string) (string, error) {
	projectID := row.projectID
	if requestedProjectID != nil {
		projectID = *requestedProjectID
	}
	if projectID == "" {
		return "", common.Errorf(common.Invalid, "database project cannot be empty")
	}
	if instanceProject != "" && (row.projectID != instanceProject || projectID != instanceProject) {
		return "", common.Errorf(common.Invalid, "database on project instance must belong to project %s", instanceProject)
	}
	return projectID, nil
}

// lockDatabaseRows locks the databases in primary-key order.
func lockDatabaseRows(ctx context.Context, tx *sql.Tx, keys []DatabaseKey) (map[DatabaseKey]*databaseRow, error) {
	instanceIDs, names := splitDatabaseKeys(keys)
	rows, err := tx.QueryContext(ctx, `
		SELECT instance, name, project, environment, deleted, metadata FROM db
		WHERE (instance, name) IN (SELECT * FROM unnest($1::TEXT[], $2::TEXT[]))
		ORDER BY instance, name
		FOR UPDATE
	`, instanceIDs, names)
	if err != nil {
		return nil, errors.Wrap(err, "failed to lock databases")
	}
	defer rows.Close()
	locked := make(map[DatabaseKey]*databaseRow, len(keys))
	for rows.Next() {
		var key DatabaseKey
		row := &databaseRow{}
		if err := rows.Scan(&key.InstanceID, &key.DatabaseName, &row.projectID, &row.environmentID, &row.deleted, &row.metadata); err != nil {
			return nil, errors.Wrap(err, "failed to scan locked database")
		}
		locked[key] = row
	}
	return locked, errors.Wrap(rows.Err(), "failed to lock databases")
}

// getDatabaseInstances reads the owner and lifecycle of the databases' instances,
// without locking them.
func getDatabaseInstances(ctx context.Context, tx *sql.Tx, keys []DatabaseKey) (map[string]*databaseBatchInstance, error) {
	instanceIDs, _ := splitDatabaseKeys(keys)
	rows, err := tx.QueryContext(ctx, `
		SELECT resource_id, COALESCE(project, ''), deleted FROM instance WHERE resource_id = ANY($1)
	`, common.Uniq(instanceIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to find the instances of databases")
	}
	defer rows.Close()
	instances := map[string]*databaseBatchInstance{}
	for rows.Next() {
		var instanceID string
		instance := &databaseBatchInstance{}
		if err := rows.Scan(&instanceID, &instance.projectID, &instance.deleted); err != nil {
			return nil, errors.Wrap(err, "failed to scan the instance of a database")
		}
		instances[instanceID] = instance
	}
	return instances, errors.Wrap(rows.Err(), "failed to find the instances of databases")
}

func updateDatabaseRows(ctx context.Context, tx *sql.Tx, rows map[DatabaseKey]*databaseRow) error {
	var instanceIDs, names, projects, metadatas []string
	var environments []*string
	var deleteds []bool
	for key, row := range rows {
		instanceIDs, names = append(instanceIDs, key.InstanceID), append(names, key.DatabaseName)
		projects, environments = append(projects, row.projectID), append(environments, row.environmentID)
		deleteds, metadatas = append(deleteds, row.deleted), append(metadatas, string(row.metadata))
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE db
		SET project = u.project, environment = u.environment, deleted = u.deleted, metadata = u.metadata::JSONB
		FROM unnest($1::TEXT[], $2::TEXT[], $3::TEXT[], $4::TEXT[], $5::BOOLEAN[], $6::TEXT[])
			AS u(instance, name, project, environment, deleted, metadata)
		WHERE db.instance = u.instance AND db.name = u.name
	`, instanceIDs, names, projects, environments, deleteds, metadatas)
	return errors.Wrap(err, "failed to update databases")
}

func splitDatabaseKeys(keys []DatabaseKey) (instanceIDs, names []string) {
	for _, key := range keys {
		instanceIDs, names = append(instanceIDs, key.InstanceID), append(names, key.DatabaseName)
	}
	return instanceIDs, names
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
	if v := update.Deleted; v != nil {
		set.Comma("deleted = ?", *v)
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
		SELECT project FROM db
		WHERE instance = $1 AND name = $2
		FOR UPDATE
	`, instanceID, databaseName).Scan(&databaseProject); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrapf(err, "failed to lock database %s", common.FormatDatabase(instanceID, databaseName))
	}
	if databaseProject.Valid {
		ownership.exists = true
		ownership.projectID = databaseProject.String
	}

	instanceProject, err := getActiveInstanceProject(ctx, tx, instanceID)
	if err != nil {
		return nil, err
	}
	ownership.instanceProject = instanceProject
	return ownership, nil
}

// getActiveInstanceProject returns the project that owns the instance, nil for a
// workspace instance. A deleted instance is not found.
func getActiveInstanceProject(ctx context.Context, tx *sql.Tx, instanceID string) (*string, error) {
	var project *string
	var deleted bool
	if err := tx.QueryRowContext(ctx, `
		SELECT project, deleted FROM instance WHERE resource_id = $1
	`, instanceID).Scan(&project, &deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "instance %s not found", instanceID)
		}
		return nil, errors.Wrapf(err, "failed to find instance %s", instanceID)
	}
	if deleted {
		return nil, common.Errorf(common.NotFound, "instance %s is deleted", instanceID)
	}
	return project, nil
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

package store

import (
	"context"
	"database/sql"
	"time"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// UpdateDBSchemaMessage is the message for updating db schema.
type UpdateDBSchemaMessage struct {
	Config *storepb.DatabaseConfig
}

type FindDBSchemaMessage struct {
	Workspace    string
	InstanceID   string
	DatabaseName string
}

// GetDBSchema gets the schema for a database.
func (s *Store) GetDBSchema(ctx context.Context, find *FindDBSchemaMessage) (*DatabaseMetadata, error) {
	q := qb.Q().Space(`
		SELECT
			db_schema.metadata,
			db_schema.raw_dump,
			db_schema.config,
			instance.workspace,
			db_schema.xmin::text
		FROM db_schema
		JOIN instance ON instance.resource_id = db_schema.instance
		WHERE db_schema.instance = ? AND db_schema.db_name = ?`, find.InstanceID, find.DatabaseName)
	if find.Workspace != "" {
		q.And("instance.workspace = ?", find.Workspace)
	}

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var metadata, schema, config []byte
	var workspace, version string
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&metadata,
		&schema,
		&config,
		&workspace,
		&version,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	dbMetadata, err := s.convertMetadataAndConfig(ctx, metadata, schema, config, workspace, find.InstanceID)
	if err != nil {
		return nil, err
	}
	dbMetadata.version = version

	s.dbSchemaCache.Add(getDBSchemaCacheKey(find.InstanceID, find.DatabaseName), dbMetadata)

	return dbMetadata, nil
}

// GetDBSchemaSnapshot is GetDBSchema without parsing a schema this process has
// already parsed. It asks the database whether the row is still the parsed one,
// so a write by any replica shows at once.
func (s *Store) GetDBSchemaSnapshot(ctx context.Context, workspaceID string, instanceID, databaseName string) (*DatabaseMetadata, error) {
	cacheKey := getDBSchemaCacheKey(instanceID, databaseName)
	if v, ok := s.dbSchemaCache.Get(cacheKey); ok {
		// Every write gives the row a new xmin.
		var current bool
		if err := s.GetDB().QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM db_schema
				JOIN instance ON instance.resource_id = db_schema.instance
				WHERE db_schema.instance = $1 AND db_schema.db_name = $2 AND instance.workspace = $3 AND db_schema.xmin::text = $4
			)`, instanceID, databaseName, workspaceID, v.version).Scan(&current); err != nil {
			return nil, errors.Wrap(err, "failed to check the database schema version")
		}
		if current {
			return v, nil
		}
	}
	return s.GetDBSchema(ctx, &FindDBSchemaMessage{Workspace: workspaceID, InstanceID: instanceID, DatabaseName: databaseName})
}

// ListDatabasesWithCrossDatabaseForeignKeys lists the instance's databases
// whose synced metadata may hold a foreign key into another database. The
// MySQL-family syncs fill a foreign key's referencedSchema only for another
// database, and protojson leaves an empty one out, so the key's name in the
// stored text is the test; matching the text spares parsing every database's
// metadata. It may list a database whose text names the key otherwise.
func (s *Store) ListDatabasesWithCrossDatabaseForeignKeys(ctx context.Context, instanceID string) ([]string, error) {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT db_name
		FROM db_schema
		WHERE instance = $1 AND metadata::text LIKE '%"referencedSchema"%'
		ORDER BY db_name`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

// UpsertDBSchema upserts the schema a sync read from the live database at
// syncedAt. Syncs overlap - a migration task dumps the schema it just changed
// while the queued syncer is still dumping what it read before the migration -
// and the projection has no other ordering between them, so a write whose read
// predates the stored one is refused and reports stored=false. A refused write
// is an ordinary outcome: the row already holds a newer schema.
//
// config belongs to the catalog, not to the sync, so an existing row keeps its
// own. Writing it back from the value the sync read would revert a catalog
// update made while the sync was dumping.
func (s *Store) UpsertDBSchema(
	ctx context.Context,
	instanceID,
	databaseName string,
	dbMetadata *metadatapb.DatabaseSchemaMetadata,
	rawDump []byte,
	syncedAt time.Time,
) (bool, error) {
	metadataBytes, err := protojson.Marshal(dbMetadata)
	if err != nil {
		return false, err
	}

	q := qb.Q().Space(`
		INSERT INTO db_schema (
			instance,
			db_name,
			metadata,
			raw_dump,
			synced_at
		)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(instance, db_name) DO UPDATE SET
			metadata = EXCLUDED.metadata,
			raw_dump = EXCLUDED.raw_dump,
			synced_at = EXCLUDED.synced_at
		WHERE db_schema.synced_at IS NULL OR db_schema.synced_at <= EXCLUDED.synced_at`,
		instanceID,
		databaseName,
		metadataBytes,
		// Convert to string because []byte{} is null which violates db schema constraints.
		string(rawDump),
		syncedAt)

	query, args, err := q.ToSQL()
	if err != nil {
		return false, errors.Wrapf(err, "failed to build sql")
	}

	var stored bool
	err = s.withDatabaseWrite(ctx, instanceID, databaseName, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "SELECT 1 FROM db_schema WHERE instance = $1 AND db_name = $2 FOR UPDATE", instanceID, databaseName)
		return err
	}, func(tx *sql.Tx, _ *databaseOwnership) error {
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		stored = rows > 0
		return nil
	})
	if err != nil {
		return false, err
	}

	return stored, nil
}

// UpdateDBSchema updates a database schema.
func (s *Store) UpdateDBSchema(ctx context.Context, instanceID, databaseName string, patch *UpdateDBSchemaMessage) error {
	set := qb.Q()
	if v := patch.Config; v != nil {
		bytes, err := protojson.Marshal(v)
		if err != nil {
			return err
		}
		set.Comma("config = ?", bytes)
	}
	if set.Len() == 0 {
		return errors.New("no fields to update")
	}

	q := qb.Q().Space("UPDATE db_schema SET ? WHERE instance = ? AND db_name = ?", set, instanceID, databaseName)

	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	err = s.withDatabaseWrite(ctx, instanceID, databaseName, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "SELECT 1 FROM db_schema WHERE instance = $1 AND db_name = $2 FOR UPDATE", instanceID, databaseName)
		return err
	}, func(tx *sql.Tx, _ *databaseOwnership) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		return err
	}

	return nil
}

func (s *Store) convertMetadataAndConfig(ctx context.Context, metadata, schema, config []byte, workspaceID string, instanceID string) (*DatabaseMetadata, error) {
	var databaseSchema metadatapb.DatabaseSchemaMetadata
	var databaseConfig storepb.DatabaseConfig
	if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, &databaseSchema); err != nil {
		return nil, err
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal(config, &databaseConfig); err != nil {
		return nil, err
	}
	instance, err := s.GetInstance(ctx, &FindInstanceMessage{Workspace: workspaceID, ResourceID: &instanceID})
	if err != nil {
		return nil, err
	}
	dbMetadata := NewDatabaseMetadata(&databaseSchema, schema, &databaseConfig, instance.Metadata.GetEngine(), IsObjectCaseSensitive(instance))
	dbMetadata.SetDatabaseNameCaseSensitive(IsDatabaseNameCaseSensitive(instance))
	return dbMetadata, nil
}

package store

// runner_queries.go provides cross-workspace query methods for background runners.
// These methods intentionally omit workspace filtering because runners process
// tasks across all workspaces. They should NOT be used by API handlers.
//
// After loading an entity, use its .Workspace field for subsequent workspace-scoped queries.

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// GetProjectByResourceID gets a project by its globally unique resource ID without workspace filter.
// For use by runners that resolve workspace from the loaded entity.
func (s *Store) GetProjectByResourceID(ctx context.Context, resourceID string) (*ProjectMessage, error) {
	projects, err := s.BatchGetProjectsByResourceID(ctx, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return projects[resourceID], nil
}

// BatchGetProjectsByResourceID is GetProjectByResourceID for many projects,
// keyed by resource ID. A project that does not exist has no entry.
func (s *Store) BatchGetProjectsByResourceID(ctx context.Context, resourceIDs []string) (map[string]*ProjectMessage, error) {
	projects := make(map[string]*ProjectMessage, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return projects, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT resource_id, workspace, name, setting, deleted
		FROM project
		WHERE resource_id = ANY($1)
	`, resourceIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		project := &ProjectMessage{Setting: &storepb.Project{}}
		var setting []byte
		if err := rows.Scan(&project.ResourceID, &project.Workspace, &project.Title, &setting, &project.Deleted); err != nil {
			return nil, err
		}
		if err := common.ProtojsonUnmarshaler.Unmarshal(setting, project.Setting); err != nil {
			return nil, err
		}
		projects[project.ResourceID] = project
	}
	return projects, rows.Err()
}

// ListActiveProjectIDs returns which of the projects exist and are not archived.
// An empty workspace skips the workspace filter, for runners.
func (s *Store) ListActiveProjectIDs(ctx context.Context, workspace string, resourceIDs []string) (map[string]bool, error) {
	active := make(map[string]bool, len(resourceIDs))
	if len(resourceIDs) == 0 {
		return active, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT resource_id
		FROM project
		WHERE resource_id = ANY($1) AND NOT deleted AND ($2 = '' OR workspace = $2)
	`, resourceIDs, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list active projects")
	}
	defer rows.Close()
	for rows.Next() {
		var resourceID string
		if err := rows.Scan(&resourceID); err != nil {
			return nil, errors.Wrap(err, "failed to scan active project")
		}
		active[resourceID] = true
	}
	return active, errors.Wrap(rows.Err(), "failed to list active projects")
}

// GetInstanceByResourceID gets an instance by its globally unique resource ID without workspace filter.
// For use by runners that resolve workspace from the loaded entity.
func (s *Store) GetInstanceByResourceID(ctx context.Context, resourceID string) (*InstanceMessage, error) {
	q := qb.Q().Space(`
		SELECT
			instance.resource_id,
			instance.workspace,
			instance.project,
			instance.environment,
			instance.deleted,
			instance.metadata
		FROM instance
		WHERE instance.resource_id = ?
	`, resourceID)
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var instance InstanceMessage
	var project sql.NullString
	var environment sql.NullString
	var metadata []byte
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&instance.ResourceID,
		&instance.Workspace,
		&project,
		&environment,
		&instance.Deleted,
		&metadata,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if environment.Valid {
		instance.EnvironmentID = &environment.String
	}
	if project.Valid {
		instance.ProjectID = &project.String
	}
	instanceMetadata := &storepb.Instance{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, instanceMetadata); err != nil {
		return nil, err
	}
	instance.Metadata = instanceMetadata

	if err := s.deobfuscateInstances(ctx, []*InstanceMessage{&instance}); err != nil {
		return nil, err
	}
	return &instance, nil
}

// ListAllInstances lists instances across all workspaces without workspace filter.
// For use by runners (e.g., schema sync) that need to process all instances.
func (s *Store) ListAllInstances(ctx context.Context, showDeleted bool) ([]*InstanceMessage, error) {
	where := qb.Q().Space("TRUE")
	if !showDeleted {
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
		ORDER BY resource_id ASC
	`, where)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var instances []*InstanceMessage
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var instance InstanceMessage
		var project sql.NullString
		var environment sql.NullString
		var metadata []byte
		if err := rows.Scan(
			&instance.ResourceID,
			&instance.Workspace,
			&project,
			&environment,
			&instance.Deleted,
			&metadata,
		); err != nil {
			return nil, err
		}
		if environment.Valid {
			instance.EnvironmentID = &environment.String
		}
		if project.Valid {
			instance.ProjectID = &project.String
		}
		instanceMetadata := &storepb.Instance{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, instanceMetadata); err != nil {
			return nil, err
		}
		instance.Metadata = instanceMetadata
		instances = append(instances, &instance)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := s.deobfuscateInstances(ctx, instances); err != nil {
		return nil, err
	}
	return instances, nil
}

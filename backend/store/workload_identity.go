package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// WorkloadIdentityMessage is the message for a workload identity.
type WorkloadIdentityMessage struct {
	// Email must be lower case, format: {name}@{project-id}.workload.bytebase.com or {name}@workload.bytebase.com
	Email         string
	Name          string
	Workspace     string
	MemberDeleted bool
	// Project is the owning project. NULL for workspace-level workload identities.
	Project *string
	// Config is the workload identity configuration.
	Config    *storepb.WorkloadIdentityConfig
	CreatedAt time.Time
}

// FindWorkloadIdentityMessage is the message for finding workload identities.
type FindWorkloadIdentityMessage struct {
	Workspace   string
	Email       *string
	ShowDeleted bool
	Limit       *int
	Offset      *int
	// Project filters by owning project. Use empty string for workspace-level workload identities.
	Project *string
	// FilterQ is the CEL filter query.
	FilterQ *qb.Query
}

// CreateWorkloadIdentityMessage is the message for creating a workload identity.
type CreateWorkloadIdentityMessage struct {
	// Email must be lower case.
	Email     string
	Name      string
	Workspace string
	// Project is the owning project. NULL for workspace-level workload identities.
	Project *string
	// Config is the workload identity configuration.
	Config *storepb.WorkloadIdentityConfig
}

// UpdateWorkloadIdentityMessage is the message to update a workload identity.
type UpdateWorkloadIdentityMessage struct {
	Name   *string
	Delete *bool
	Config *storepb.WorkloadIdentityConfig

	// ValidateReplaced, when set, sees the stored identity, locked until this
	// write commits. Its error aborts the write.
	ValidateReplaced func(previous *WorkloadIdentityMessage) error
}

// GetWorkloadIdentityByEmail gets a workload identity by email without workspace filter.
// For use by login flow, runners, and GetAccountByEmail (cross-workspace).
func (s *Store) GetWorkloadIdentityByEmail(ctx context.Context, email string) (*WorkloadIdentityMessage, error) {
	q := qb.Q().Space(`
		SELECT deleted, email, name, workspace, project, config, created_at
		FROM workload_identity
		WHERE email = ?
	`, strings.ToLower(email))

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var wi WorkloadIdentityMessage
	var project sql.NullString
	var configBytes []byte
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&wi.MemberDeleted, &wi.Email, &wi.Name, &wi.Workspace, &project, &configBytes, &wi.CreatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if project.Valid {
		wi.Project = &project.String
	}
	var config storepb.WorkloadIdentityConfig
	if err := common.ProtojsonUnmarshaler.Unmarshal(configBytes, &config); err != nil {
		return nil, err
	}
	wi.Config = &config
	return &wi, nil
}

// GetWorkloadIdentity gets a workload identity by workspace and email.
// For use by API layer (workspace-scoped).
func (s *Store) GetWorkloadIdentity(ctx context.Context, workspace string, email string) (*WorkloadIdentityMessage, error) {
	wis, err := s.ListWorkloadIdentities(ctx, &FindWorkloadIdentityMessage{Workspace: workspace, Email: &email, ShowDeleted: true})
	if err != nil {
		return nil, err
	}
	if len(wis) == 0 {
		return nil, nil
	}
	return wis[0], nil
}

// ListWorkloadIdentities lists workload identities.
func (s *Store) ListWorkloadIdentities(ctx context.Context, find *FindWorkloadIdentityMessage) ([]*WorkloadIdentityMessage, error) {
	where := qb.Q().Space("workspace = ?", find.Workspace)

	if v := find.Email; v != nil {
		where.And("email = ?", strings.ToLower(*v))
	}
	if !find.ShowDeleted {
		where.And("deleted = ?", false)
	}
	if v := find.Project; v != nil {
		if *v == "" {
			where.And("project IS NULL")
		} else {
			where.And("project = ?", *v)
		}
	}
	if v := find.FilterQ; v != nil {
		where.And("?", v)
	}

	q := qb.Q().Space(`
		SELECT
			deleted,
			email,
			name,
			workspace,
			project,
			config,
			created_at
		FROM workload_identity
		WHERE ?
	`, where)

	// created_at defaults to now() and is not unique; email is the primary key.
	q.Space("ORDER BY workload_identity.created_at ASC, workload_identity.email ASC")

	if v := find.Limit; v != nil {
		q.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		q.Space("OFFSET ?", *v)
	}

	sqlStr, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wis []*WorkloadIdentityMessage
	for rows.Next() {
		var wi WorkloadIdentityMessage
		var project sql.NullString
		var configBytes []byte
		if err := rows.Scan(
			&wi.MemberDeleted,
			&wi.Email,
			&wi.Name,
			&wi.Workspace,
			&project,
			&configBytes,
			&wi.CreatedAt,
		); err != nil {
			return nil, err
		}
		if project.Valid {
			wi.Project = &project.String
		}
		var config storepb.WorkloadIdentityConfig
		if err := common.ProtojsonUnmarshaler.Unmarshal(configBytes, &config); err != nil {
			return nil, err
		}
		wi.Config = &config
		wis = append(wis, &wi)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to scan rows")
	}

	return wis, nil
}

// CreateWorkloadIdentity creates a workload identity.
func (s *Store) CreateWorkloadIdentity(ctx context.Context, create *CreateWorkloadIdentityMessage) (*WorkloadIdentityMessage, error) {
	email := strings.ToLower(create.Email)

	configBytes, err := protojson.Marshal(create.Config)
	if err != nil {
		return nil, err
	}

	q := qb.Q().Space(`
		INSERT INTO workload_identity (
			email,
			name,
			workspace,
			project,
			config
		)
		VALUES (?, ?, ?, ?, ?)
		RETURNING created_at
	`, email, create.Name, create.Workspace, create.Project, configBytes)

	sqlStr, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	created := &WorkloadIdentityMessage{
		Email:     email,
		Name:      create.Name,
		Workspace: create.Workspace,
		Project:   create.Project,
		Config:    create.Config,
	}
	if err := s.GetDB().QueryRowContext(ctx, sqlStr, args...).Scan(&created.CreatedAt); err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateWorkloadIdentity updates a workload identity.
func (s *Store) UpdateWorkloadIdentity(ctx context.Context, wi *WorkloadIdentityMessage, patch *UpdateWorkloadIdentityMessage) (*WorkloadIdentityMessage, error) {
	set := qb.Q()
	if v := patch.Delete; v != nil {
		set.Comma("deleted = ?", *v)
	}
	if v := patch.Name; v != nil {
		set.Comma("name = ?", *v)
	}
	if v := patch.Config; v != nil {
		configBytes, err := protojson.Marshal(v)
		if err != nil {
			return nil, err
		}
		set.Comma("config = ?", configBytes)
	}

	if set.Len() == 0 {
		return wi, nil
	}

	q := qb.Q().Space(`UPDATE workload_identity SET ? WHERE email = ? AND workspace = ?
		RETURNING deleted, email, name, workspace, project, config, created_at`,
		set, wi.Email, wi.Workspace)
	current := qb.Q().Space("SELECT deleted, email, name, workspace, project, config, created_at FROM workload_identity WHERE email = ? AND workspace = ?", wi.Email, wi.Workspace)

	return replaceRow(ctx, s, current, q, func(row *sql.Row) (*WorkloadIdentityMessage, error) {
		identity := &WorkloadIdentityMessage{Config: &storepb.WorkloadIdentityConfig{}}
		var project sql.NullString
		var configBytes []byte
		if err := row.Scan(
			&identity.MemberDeleted,
			&identity.Email,
			&identity.Name,
			&identity.Workspace,
			&project,
			&configBytes,
			&identity.CreatedAt,
		); err != nil {
			return nil, err
		}
		if project.Valid {
			identity.Project = &project.String
		}
		if err := common.ProtojsonUnmarshaler.Unmarshal(configBytes, identity.Config); err != nil {
			return nil, err
		}
		return identity, nil
	}, patch.ValidateReplaced)
}

// DeleteWorkloadIdentity soft-deletes a workload identity.
func (s *Store) DeleteWorkloadIdentity(ctx context.Context, wi *WorkloadIdentityMessage) error {
	_, err := s.UpdateWorkloadIdentity(ctx, wi, &UpdateWorkloadIdentityMessage{Delete: new(true)})
	return err
}

// UndeleteWorkloadIdentity restores a soft-deleted workload identity.
func (s *Store) UndeleteWorkloadIdentity(ctx context.Context, wi *WorkloadIdentityMessage) (*WorkloadIdentityMessage, error) {
	return s.UpdateWorkloadIdentity(ctx, wi, &UpdateWorkloadIdentityMessage{Delete: new(false)})
}

package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// ServiceAccountMessage is the message for a service account.
type ServiceAccountMessage struct {
	// Email must be lower case, format: {name}@{project-id}.service.bytebase.com or {name}@service.bytebase.com
	Email          string
	Name           string
	Workspace      string
	ServiceKeyHash string
	MemberDeleted  bool
	// Project is the owning project. NULL for workspace-level service accounts.
	Project   *string
	CreatedAt time.Time
}

// FindServiceAccountMessage is the message for finding service accounts.
type FindServiceAccountMessage struct {
	Workspace   string
	Email       *string
	ShowDeleted bool
	Limit       *int
	Offset      *int
	// Project filters by owning project. Use empty string for workspace-level service accounts.
	Project *string
	// FilterQ is the CEL filter query.
	FilterQ *qb.Query
}

// CreateServiceAccountMessage is the message for creating a service account.
type CreateServiceAccountMessage struct {
	// Email must be lower case.
	Email          string
	Name           string
	Workspace      string
	ServiceKeyHash string
	// Project is the owning project. NULL for workspace-level service accounts.
	Project *string
}

// UpdateServiceAccountMessage is the message to update a service account.
type UpdateServiceAccountMessage struct {
	Name           *string
	ServiceKeyHash *string
	Delete         *bool
	// ValidateReplaced, when set, sees the stored account, locked until this
	// write commits. Its error aborts the write.
	ValidateReplaced func(previous *ServiceAccountMessage) error
}

// GetServiceAccountByEmail gets a service account by email without workspace filter.
// For use by login flow, runners, and GetAccountByEmail (cross-workspace).
func (s *Store) GetServiceAccountByEmail(ctx context.Context, email string) (*ServiceAccountMessage, error) {
	q := qb.Q().Space(`
		SELECT deleted, email, name, workspace, service_key_hash, project, created_at
		FROM service_account
		WHERE email = ?
	`, strings.ToLower(email))

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var sa ServiceAccountMessage
	var project sql.NullString
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&sa.MemberDeleted, &sa.Email, &sa.Name, &sa.Workspace, &sa.ServiceKeyHash, &project, &sa.CreatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if project.Valid {
		sa.Project = &project.String
	}
	return &sa, nil
}

// GetServiceAccount gets a service account by workspace and email.
// For use by API layer (workspace-scoped).
func (s *Store) GetServiceAccount(ctx context.Context, workspace string, email string) (*ServiceAccountMessage, error) {
	sas, err := s.ListServiceAccounts(ctx, &FindServiceAccountMessage{Workspace: workspace, Email: &email, ShowDeleted: true})
	if err != nil {
		return nil, err
	}
	if len(sas) == 0 {
		return nil, nil
	}
	return sas[0], nil
}

// ListServiceAccounts lists service accounts.
func (s *Store) ListServiceAccounts(ctx context.Context, find *FindServiceAccountMessage) ([]*ServiceAccountMessage, error) {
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
			service_key_hash,
			project,
			created_at
		FROM service_account
		WHERE ?
	`, where)

	// created_at defaults to now() and is not unique; email is the primary key.
	q.Space("ORDER BY service_account.created_at ASC, service_account.email ASC")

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

	var sas []*ServiceAccountMessage
	for rows.Next() {
		var sa ServiceAccountMessage
		var project sql.NullString
		if err := rows.Scan(
			&sa.MemberDeleted,
			&sa.Email,
			&sa.Name,
			&sa.Workspace,
			&sa.ServiceKeyHash,
			&project,
			&sa.CreatedAt,
		); err != nil {
			return nil, err
		}
		if project.Valid {
			sa.Project = &project.String
		}
		sas = append(sas, &sa)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrapf(err, "failed to scan rows")
	}

	return sas, nil
}

// CreateServiceAccount creates a service account.
func (s *Store) CreateServiceAccount(ctx context.Context, create *CreateServiceAccountMessage) (*ServiceAccountMessage, error) {
	email := strings.ToLower(create.Email)

	q := qb.Q().Space(`
		INSERT INTO service_account (
			email,
			name,
			workspace,
			service_key_hash,
			project
		)
		VALUES (?, ?, ?, ?, ?)
		RETURNING created_at
	`, email, create.Name, create.Workspace, create.ServiceKeyHash, create.Project)

	sqlStr, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	created := &ServiceAccountMessage{
		Email:          email,
		Name:           create.Name,
		Workspace:      create.Workspace,
		ServiceKeyHash: create.ServiceKeyHash,
		Project:        create.Project,
	}
	if err := s.GetDB().QueryRowContext(ctx, sqlStr, args...).Scan(&created.CreatedAt); err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateServiceAccount updates a service account. A new key also clears the
// sign-in lockout of the one it replaces.
func (s *Store) UpdateServiceAccount(ctx context.Context, sa *ServiceAccountMessage, patch *UpdateServiceAccountMessage) (*ServiceAccountMessage, error) {
	set := qb.Q()
	if v := patch.Delete; v != nil {
		set.Comma("deleted = ?", *v)
	}
	if v := patch.Name; v != nil {
		set.Comma("name = ?", *v)
	}
	if v := patch.ServiceKeyHash; v != nil {
		set.Comma("service_key_hash = ?", *v)
	}

	if set.Len() == 0 {
		return sa, nil
	}

	const columns = "deleted, email, name, workspace, service_key_hash, project, created_at"
	update := qb.Q().Space("UPDATE service_account SET ? WHERE email = ? AND workspace = ? RETURNING "+columns, set, sa.Email, sa.Workspace)
	if patch.ServiceKeyHash != nil {
		// One statement, because replaceRow opens a transaction only to validate.
		update = qb.Q().Space(`
			WITH updated AS (?), cleared AS (
				DELETE FROM login_attempt WHERE identity IN (SELECT email FROM updated) AND kind = ?
			)
			SELECT `+columns+` FROM updated
		`, update, storepb.LoginAttemptKind_PASSWORD.String())
	}
	return replaceRow(ctx, s,
		qb.Q().Space("SELECT "+columns+" FROM service_account WHERE email = ? AND workspace = ?", sa.Email, sa.Workspace),
		update,
		func(row *sql.Row) (*ServiceAccountMessage, error) {
			account := &ServiceAccountMessage{}
			var project sql.NullString
			if err := row.Scan(
				&account.MemberDeleted,
				&account.Email,
				&account.Name,
				&account.Workspace,
				&account.ServiceKeyHash,
				&project,
				&account.CreatedAt,
			); err != nil {
				return nil, err
			}
			if project.Valid {
				account.Project = &project.String
			}
			return account, nil
		}, patch.ValidateReplaced)
}

// DeleteServiceAccount soft-deletes a service account.
func (s *Store) DeleteServiceAccount(ctx context.Context, sa *ServiceAccountMessage) error {
	_, err := s.UpdateServiceAccount(ctx, sa, &UpdateServiceAccountMessage{Delete: new(true)})
	return err
}

// UndeleteServiceAccount restores a soft-deleted service account.
func (s *Store) UndeleteServiceAccount(ctx context.Context, sa *ServiceAccountMessage) (*ServiceAccountMessage, error) {
	return s.UpdateServiceAccount(ctx, sa, &UpdateServiceAccountMessage{Delete: new(false)})
}

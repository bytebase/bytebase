package store

import (
	"context"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/store/qb"
)

// CountWorkspaces counts all workspaces.
func (s *Store) CountWorkspaces(ctx context.Context) (int, error) {
	q := qb.Q().Space("SELECT count(1) FROM workspace")
	query, args, err := q.ToSQL()
	if err != nil {
		return 0, errors.Wrap(err, "failed to build sql")
	}

	var count int
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// CountActiveInstances counts the number of instances.
func (s *Store) CountActiveInstances(ctx context.Context, workspaceID string) (int, error) {
	q := qb.Q().Space("SELECT count(1) FROM instance WHERE instance.workspace = ?", workspaceID).And("instance.deleted = ?", false)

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

// CountActivePrincipals counts non-deleted principals cross-workspace. Used for display purposes
// (e.g. actuator info) — not for seat limit enforcement.
func (s *Store) CountActivePrincipals(ctx context.Context) (int, error) {
	q := qb.Q().Space(`SELECT count(*) FROM principal WHERE deleted = FALSE`)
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

// CountSeatOccupyingUsers counts the distinct end users occupying license seats
// in a workspace: direct workspace IAM members (users/{email}) plus members of
// IAM groups (groups/{email} or groups/{id}), deduplicated. Pending invites
// (emails without a principal yet) count; soft-deleted principals, service
// accounts, and workload identities do not. Only self-hosted workspaces
// expand allUsers to every active principal.
//
// The query reads the shared metadata tables directly and bypasses every
// per-replica cache so replicas derive equivalent values from the same state.
func (s *Store) CountSeatOccupyingUsers(ctx context.Context, workspaceID string) (int, error) {
	return countSeatOccupyingUsers(ctx, s.GetDB(), workspaceID, s.capacitySaaS)
}

// A nil workspace is used only to locate grants for a global principal change.
const seatEmailsSQL = `
WITH workspace_members AS (
	SELECT p.workspace, member
	FROM policy p,
		jsonb_array_elements(p.payload->'bindings') AS binding,
		jsonb_array_elements_text(binding->'members') AS member
	WHERE ($1::text IS NULL OR p.workspace = $1)
		AND p.resource_type = 'WORKSPACE'
		AND p.resource = 'workspaces/' || p.workspace
		AND p.type = 'IAM'
), seat_emails AS (
	SELECT workspace, lower(substring(member FROM char_length('users/') + 1)) AS email
	FROM workspace_members
	WHERE member LIKE 'users/%'
	UNION ALL
	SELECT ug.workspace, lower(substring(gm->>'member' FROM char_length('users/') + 1)) AS email
	FROM workspace_members m
		JOIN user_group ug ON ug.workspace = m.workspace
			AND ('groups/' || ug.email = m.member OR 'groups/' || ug.id = m.member),
		jsonb_array_elements(ug.payload->'members') AS gm
	WHERE m.member LIKE 'groups/%'
		AND gm->>'member' LIKE 'users/%'
) `

func countSeatOccupyingUsers(ctx context.Context, db rowQuerier, workspaceID string, saas bool) (int, error) {
	const query = seatEmailsSQL + `
SELECT count(*) FROM (
	SELECT email FROM seat_emails
	UNION
	SELECT email FROM principal
	WHERE NOT $2 AND NOT deleted
		AND EXISTS (SELECT 1 FROM workspace_members WHERE member = 'allUsers')
) AS seats
WHERE NOT EXISTS (SELECT 1 FROM principal p WHERE p.email = seats.email AND p.deleted)`
	var count int
	if err := db.QueryRowContext(ctx, query, workspaceID, saas).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "failed to count seat-occupying users for workspace %q", workspaceID)
	}
	return count, nil
}

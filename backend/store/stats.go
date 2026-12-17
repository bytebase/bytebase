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
// accounts, and workload identities do not. With allUsers on self-hosted,
// count active principals instead, so invitations count only on signup.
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
), group_refs AS (
	SELECT workspace, substring(member FROM char_length('groups/') + 1) AS identifier
	FROM workspace_members
	WHERE member LIKE 'groups/%'
), seat_emails AS (
	SELECT workspace, lower(substring(member FROM char_length('users/') + 1)) AS email
	FROM workspace_members
	WHERE member LIKE 'users/%'
	UNION ALL
	SELECT g.workspace, lower(substring(gm->>'member' FROM char_length('users/') + 1)) AS email
	FROM group_refs g
		-- Match GetGroupByName: a current email takes precedence over a legacy SCIM ID.
		LEFT JOIN user_group by_email ON by_email.workspace = g.workspace
			AND g.identifier LIKE '%@%' AND by_email.email = g.identifier
		LEFT JOIN user_group by_id ON by_id.workspace = g.workspace
			AND by_email.id IS NULL AND by_id.id = g.identifier
		CROSS JOIN LATERAL jsonb_array_elements(COALESCE(by_email.payload, by_id.payload)->'members') AS gm
	WHERE gm->>'member' LIKE 'users/%'
) `

func countSeatOccupyingUsers(ctx context.Context, db rowQuerier, workspaceID string, saas bool) (int, error) {
	const query = seatEmailsSQL + `
SELECT CASE
	WHEN NOT $2 AND EXISTS (SELECT 1 FROM workspace_members WHERE member = 'allUsers')
	THEN (SELECT count(*) FROM principal WHERE NOT deleted)
	ELSE (
		SELECT count(DISTINCT email) FROM seat_emails s
		WHERE NOT EXISTS (SELECT 1 FROM principal p WHERE p.email = s.email AND p.deleted)
	)
END`
	var count int
	if err := db.QueryRowContext(ctx, query, workspaceID, saas).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "failed to count seat-occupying users for workspace %q", workspaceID)
	}
	return count, nil
}

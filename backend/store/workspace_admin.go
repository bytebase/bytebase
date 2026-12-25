package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// ErrNoAdminLeft reports that a write would leave a workspace with no admin.
var ErrNoAdminLeft = errors.New("the workspace must have at least one admin")

// guardAdmin returns the check a write makes once it has run in tx: a workspace
// that had an admin still has one. The caller holds the seat quota lock. The
// check passes when keep is false.
func (s *Store) guardAdmin(ctx context.Context, tx *sql.Tx, workspace string, keep bool) (func() error, error) {
	had := false
	if keep {
		var err error
		if had, err = s.hasWorkspaceAdmin(ctx, tx, workspace); err != nil {
			return nil, err
		}
	}
	return func() error {
		if !had {
			return nil
		}
		left, err := s.hasWorkspaceAdmin(ctx, tx, workspace)
		if err != nil {
			return err
		}
		if !left {
			return ErrNoAdminLeft
		}
		return nil
	}, nil
}

// hasWorkspaceAdmin reports whether an active user is a workspace admin now. The
// seat quota lock keeps the answer true until tx ends: every write to a group,
// to the workspace's IAM policy or to whether a user is active takes it.
func (s *Store) hasWorkspaceAdmin(ctx context.Context, tx *sql.Tx, workspace string) (bool, error) {
	var payload []byte
	if err := tx.QueryRowContext(ctx, `
		SELECT payload FROM policy
		WHERE workspace = $1 AND resource_type = 'WORKSPACE' AND resource = 'workspaces/' || workspace AND type = 'IAM'`,
		workspace,
	).Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrapf(err, "failed to read the IAM policy of workspace %q", workspace)
	}
	policy := &storepb.IamPolicy{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(payload, policy); err != nil {
		return false, errors.Wrapf(err, "failed to parse the IAM policy of workspace %q", workspace)
	}
	var members []string
	for _, binding := range policy.GetBindings() {
		if binding.GetRole() != common.FormatRole(WorkspaceAdminRole) {
			continue
		}
		// A condition that cannot be read grants nothing.
		if holds, err := common.EvalBindingCondition(binding.GetCondition().GetExpression(), time.Now()); err != nil || !holds {
			continue
		}
		members = append(members, binding.GetMembers()...)
	}
	var found bool
	if err := tx.QueryRowContext(ctx, `
		WITH admin AS (
			SELECT unnest($2::TEXT[]) AS member
		), admin_group AS (
			SELECT substring(member FROM char_length('groups/') + 1) AS identifier FROM admin WHERE member LIKE 'groups/%'
		), admin_user AS (
			SELECT member FROM admin
			UNION ALL
			SELECT gm->>'member'
			FROM admin_group g
				-- Match GetGroupByName: an email takes precedence over an ID.
				LEFT JOIN user_group by_email ON by_email.workspace = $1
					AND g.identifier LIKE '%@%' AND by_email.email = g.identifier
				LEFT JOIN user_group by_id ON by_id.workspace = $1
					AND by_email.id IS NULL AND by_id.id = g.identifier
				CROSS JOIN LATERAL jsonb_array_elements(COALESCE(by_email.payload, by_id.payload)->'members') AS gm
		)
		SELECT EXISTS (
			SELECT 1 FROM principal p
			WHERE NOT p.deleted AND EXISTS (
				SELECT 1 FROM admin_user a
				WHERE a.member = 'users/' || p.email OR (a.member = 'allUsers' AND NOT $3)
			)
		)`, workspace, members, s.capacitySaaS).Scan(&found); err != nil {
		return false, errors.Wrapf(err, "failed to find an admin of workspace %q", workspace)
	}
	return found, nil
}

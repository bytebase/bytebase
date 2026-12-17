package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
)

type seatUsage struct {
	workspace string
	before    int
}

// SaaS principal deletion/restoration affects every workspace referencing the
// email. Keep that set stable during enumeration without serializing ordinary
// membership writes in different workspaces.
func (s *Store) lockWorkspaceSeats(ctx context.Context, tx *sql.Tx, workspace string) (seatUsage, error) {
	if s.capacityResolver == nil {
		return seatUsage{}, nil
	}
	if s.capacitySaaS {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock_shared($1)", int64(AdvisoryLockKeyPrincipalMembership)); err != nil {
			return seatUsage{}, err
		}
	}
	return s.readSeatsForUpdate(ctx, tx, workspace)
}

func (s *Store) readSeatsForUpdate(ctx context.Context, tx *sql.Tx, workspace string) (seatUsage, error) {
	if err := lockSeatQuota(ctx, tx, workspace); err != nil {
		return seatUsage{}, err
	}
	before, err := countSeatOccupyingUsers(ctx, tx, workspace, s.capacitySaaS)
	if err != nil {
		return seatUsage{}, err
	}
	return seatUsage{workspace: workspace, before: before}, nil
}

func (s *Store) lockPrincipalSeats(ctx context.Context, tx *sql.Tx, email, joinWorkspace string, creating bool) ([]seatUsage, error) {
	if s.capacityResolver == nil {
		return nil, nil
	}
	if creating && joinWorkspace != "" {
		usage, err := s.lockWorkspaceSeats(ctx, tx, joinWorkspace)
		return []seatUsage{usage}, err
	}
	// Without a new grant, only self-hosted allUsers can gain a seat on signup.
	// SaaS direct and group invitations already count before the principal exists.
	var rows *sql.Rows
	var err error
	if s.capacitySaaS {
		if creating {
			return nil, nil
		}
		if err := AcquireAdvisoryXactLock(ctx, tx, AdvisoryLockKeyPrincipalMembership); err != nil {
			return nil, err
		}
		rows, err = tx.QueryContext(ctx, seatEmailsSQL+`
			SELECT resource_id FROM workspace
			WHERE NOT deleted AND (resource_id = $3 OR resource_id IN (SELECT workspace FROM seat_emails WHERE email = $2))
			ORDER BY resource_id`, nil, email, joinWorkspace)
	} else {
		rows, err = tx.QueryContext(ctx, "SELECT resource_id FROM workspace WHERE NOT deleted ORDER BY resource_id")
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to find workspaces for principal seat change")
	}
	defer rows.Close()
	var usages []seatUsage
	for rows.Next() {
		var usage seatUsage
		if err := rows.Scan(&usage.workspace); err != nil {
			return nil, err
		}
		usages = append(usages, usage)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, usage := range usages {
		usages[i], err = s.readSeatsForUpdate(ctx, tx, usage.workspace)
		if err != nil {
			return nil, err
		}
	}
	return usages, nil
}

// Resolve paid capacity only for growth. Over-limit workspaces and those
// with temporarily unreadable billing may still reduce or swap members.
func (s *Store) checkSeatGrowth(ctx context.Context, tx *sql.Tx, usages ...seatUsage) error {
	for _, usage := range usages {
		if usage.workspace == "" {
			continue
		}
		after, err := countSeatOccupyingUsers(ctx, tx, usage.workspace, s.capacitySaaS)
		if err != nil {
			return err
		}
		if after <= usage.before {
			continue
		}
		limits, err := s.capacityResolver(ctx, tx, usage.workspace, CapacitySeats)
		if err != nil {
			return err
		}
		if err := checkCapacity(CapacitySeats, usage.before, after, limits.Seats); err != nil {
			return err
		}
	}
	return nil
}

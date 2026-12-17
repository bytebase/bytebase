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

func (s *Store) lockWorkspaceSeats(ctx context.Context, tx *sql.Tx, workspace string) (seatUsage, error) {
	if s.capacityResolver == nil {
		return seatUsage{}, nil
	}
	if err := lockSeatQuota(ctx, tx, workspace); err != nil {
		return seatUsage{}, err
	}
	before, err := countSeatOccupyingUsers(ctx, tx, workspace, s.capacitySaaS)
	if err != nil {
		return seatUsage{}, err
	}
	return seatUsage{workspace: workspace, before: before}, nil
}

// Only self-hosted supports principal lifecycle changes and allUsers grants.
// In SaaS, invitations already occupy seats before signup.
func (s *Store) lockSelfHostedPrincipalSeats(ctx context.Context, tx *sql.Tx) ([]seatUsage, error) {
	if s.capacityResolver == nil || s.capacitySaaS {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT resource_id FROM workspace WHERE NOT deleted ORDER BY resource_id")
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
		usages[i], err = s.lockWorkspaceSeats(ctx, tx, usage.workspace)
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

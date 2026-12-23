package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// StripeGrant records the signed quantities before any time-based reductions.
type StripeGrant struct {
	Seats      int
	GraceSeats int32
	PeriodEnd  int64
	ExpiresAt  int64
}

type CapacityTerms struct {
	billing      []byte
	Stripe       *StripeGrant
	Cloud        bool
	Manual       bool
	Subscription *v1pb.Subscription
	License      string
}

// CloudBilling decodes the same snapshot as the license, only for seat reads.
func (t *CapacityTerms) CloudBilling() (*storepb.SubscriptionPayload, error) {
	if len(t.billing) == 0 {
		return nil, nil
	}
	var payload storepb.SubscriptionPayload
	if err := common.ProtojsonUnmarshaler.Unmarshal(t.billing, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// ReadCapacityTerms bypasses replica caches and stays on the writer's connection.
func (s *Store) ReadCapacityTerms(ctx context.Context, tx *sql.Tx, workspace string) (*CapacityTerms, error) {
	if s.capacitySaaS {
		return s.readSaaSTerms(ctx, tx, workspace)
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT value FROM setting WHERE workspace = $1 AND name = $2`, workspace, storepb.SettingName_SYSTEM.String()).Scan(&raw)
	if err == sql.ErrNoRows {
		return &CapacityTerms{}, nil
	}
	if err != nil {
		return nil, err
	}
	var system storepb.SystemSetting
	if err := common.ProtojsonUnmarshaler.Unmarshal(raw, &system); err != nil {
		return nil, err
	}
	return &CapacityTerms{License: system.License}, nil
}

type CapacityResource string

const (
	CapacitySeats              CapacityResource = "seats"
	CapacityInstances          CapacityResource = "instances"
	CapacityActivatedInstances CapacityResource = "activatedInstances"
)

type CapacityLimits struct {
	Seats     int
	Instances InstanceLimits
}

// CapacityResolver reads the current terms on the writer's transaction after
// the quota lock is acquired. Instance writes do not need paid seat counts.
type CapacityResolver func(context.Context, *sql.Tx, string, CapacityResource) (CapacityLimits, error)

// SetCapacityResolver configures the store before it starts serving requests.
func (s *Store) SetCapacityResolver(saas bool, resolve CapacityResolver) {
	s.capacitySaaS = saas
	s.capacityResolver = resolve
}

func lockSeatQuota(ctx context.Context, tx *sql.Tx, workspace string) error {
	return AcquireAdvisoryXactLockWithStringKey(ctx, tx, AdvisoryLockKeySeatQuota, workspace)
}

type CapacityError struct {
	Resource CapacityResource
	Count    int
	Limit    int
	Increase int
}

func (e *CapacityError) Error() string {
	switch e.Resource {
	case CapacityInstances:
		return fmt.Sprintf("reached the maximum instance count %d", e.Limit)
	case CapacityActivatedInstances:
		return fmt.Sprintf("reached the maximum activated instance count %d", e.Limit)
	default:
		if e.Count == e.Limit {
			return fmt.Sprintf("workspace has %d users, reaching the limit of %d", e.Count, e.Limit)
		}
		return fmt.Sprintf("workspace would have %d users, exceeding the limit of %d", e.Count+e.Increase, e.Limit)
	}
}

// A downgrade must not prevent a workspace from keeping or reducing its usage.
func checkCapacity(resource CapacityResource, before, after, limit int) error {
	if after <= before || after <= limit {
		return nil
	}
	return &CapacityError{Resource: resource, Count: before, Limit: limit, Increase: after - before}
}

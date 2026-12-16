package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type CapacityTerms struct {
	Cloud   bool
	Billing *SubscriptionMessage
	License string
}

// ReadCapacityTerms bypasses replica caches and stays on the writer's connection.
func (s *Store) ReadCapacityTerms(ctx context.Context, tx *sql.Tx, workspace string, resource CapacityResource) (*CapacityTerms, error) {
	if s.capacitySaaS {
		cloud, err := usesCloudPricing(ctx, tx, workspace, s.cloudPricingPreview)
		if err != nil {
			return nil, err
		}
		if cloud {
			terms := &CapacityTerms{Cloud: true}
			if resource == CapacitySeats {
				terms.Billing, err = getSubscriptionByWorkspace(ctx, tx, workspace)
			}
			return terms, err
		}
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

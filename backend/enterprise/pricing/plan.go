// Package pricing resolves workspace entitlements and offers from the shared plan catalog.
package pricing

import (
	"slices"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// PlanLimitConfig defines pricing and limits for a plan.
type PlanLimitConfig struct {
	Plan                 storepb.SubscriptionPayload_Plan
	SelfServicePurchase  bool
	FreeSeatCount        int32
	MaximumSeatCount     int32 // -1 = unlimited
	PricePerSeatPerMonth int64 // USD cents
	InstanceCount        int32 // fixed instance count included in the plan
}

func cloudOffer(p *v1pb.PlanLimitConfig) (*PlanLimitConfig, error) {
	o := p.Offer
	if o.FreeSeatCount < 0 || (p.MaximumSeatCount > 0 && o.FreeSeatCount > p.MaximumSeatCount) {
		return nil, errors.Errorf("%s: invalid free seat count", p.Type)
	}
	if o.PricePerSeatPerMonth < 0 || (o.SelfServicePurchase && o.PricePerSeatPerMonth == 0) {
		return nil, errors.Errorf("%s: invalid seat price", p.Type)
	}
	if !slices.Equal(o.Intervals, []v1pb.BillingInterval{v1pb.BillingInterval_MONTH}) {
		return nil, errors.New("only monthly Cloud billing is supported")
	}
	return &PlanLimitConfig{
		InstanceCount:        p.MaximumInstanceCount,
		Plan:                 storepb.SubscriptionPayload_CLOUD,
		SelfServicePurchase:  o.SelfServicePurchase,
		FreeSeatCount:        o.FreeSeatCount,
		MaximumSeatCount:     p.MaximumSeatCount,
		PricePerSeatPerMonth: int64(o.PricePerSeatPerMonth),
	}, nil
}

// GetPlanLimit returns the purchase terms, or nil for plans without an offer.
func GetPlanLimit(plan storepb.SubscriptionPayload_Plan) *PlanLimitConfig {
	if plan != storepb.SubscriptionPayload_CLOUD {
		return nil
	}
	result := *plans.cloudOffer
	return &result
}

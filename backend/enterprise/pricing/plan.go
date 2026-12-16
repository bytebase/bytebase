// Package pricing resolves workspace entitlements and offers from the shared plan catalog.
package pricing

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// BillingMethodConfig defines a billing method.
type BillingMethodConfig struct {
	Interval storepb.SubscriptionPayload_BillingInterval
}

// GetPromotionCode returns the Stripe promotion code for the given plan and interval
// from environment variables. The env var name follows the pattern:
//
//	STRIPE_PROMOTION_CODE_<PLAN>_<INTERVAL>
//
// For example: STRIPE_PROMOTION_CODE_TEAM_MONTH=FIRSTMONTH90
//
// Returns empty string if not set.
func GetPromotionCode(plan storepb.SubscriptionPayload_Plan, interval storepb.SubscriptionPayload_BillingInterval) string {
	if plan == storepb.SubscriptionPayload_CLOUD {
		return ""
	}
	planName := strings.TrimPrefix(plan.String(), "PLAN_")
	intervalName := strings.TrimPrefix(interval.String(), "BILLING_INTERVAL_")
	key := fmt.Sprintf("STRIPE_PROMOTION_CODE_%s_%s", planName, intervalName)
	return os.Getenv(key)
}

// PlanLimitConfig defines pricing and limits for a plan.
type PlanLimitConfig struct {
	Plan                 storepb.SubscriptionPayload_Plan
	SelfServicePurchase  bool
	FreeSeatCount        int32
	MaximumSeatCount     int32 // -1 = unlimited
	PricePerSeatPerMonth int64 // USD cents
	InstanceCount        int32 // fixed instance count included in the plan
	BillingMethods       []BillingMethodConfig
}

// SubscriptionPayload and PlanType have different wire values for the same plans.
func (c *catalog) addOffer(p *v1pb.PlanLimitConfig) error {
	id, ok := storepb.SubscriptionPayload_Plan_value[p.Type.String()]
	if !ok {
		return errors.Errorf("unsupported purchase plan %s", p.Type)
	}
	o := p.Offer
	if o.FreeSeatCount < 0 || (p.MaximumSeatCount > 0 && o.FreeSeatCount > p.MaximumSeatCount) {
		return errors.Errorf("%s: invalid free seat count", p.Type)
	}
	if o.PricePerSeatPerMonth < 0 || (o.SelfServicePurchase && o.PricePerSeatPerMonth == 0) {
		return errors.Errorf("%s: invalid seat price", p.Type)
	}
	if o.SelfServicePurchase && len(o.Intervals) == 0 {
		return errors.Errorf("%s: missing billing intervals", p.Type)
	}
	limit := &PlanLimitConfig{
		Plan:                 storepb.SubscriptionPayload_Plan(id),
		SelfServicePurchase:  o.SelfServicePurchase,
		FreeSeatCount:        o.FreeSeatCount,
		MaximumSeatCount:     p.MaximumSeatCount,
		PricePerSeatPerMonth: int64(o.PricePerSeatPerMonth),
	}
	if p.MaximumInstanceCount > 0 {
		limit.InstanceCount = p.MaximumInstanceCount
	}
	for i, interval := range o.Intervals {
		value, ok := storepb.SubscriptionPayload_BillingInterval_value[interval.String()]
		if !ok || interval == v1pb.BillingInterval_BILLING_INTERVAL_UNSPECIFIED || slices.Contains(o.Intervals[:i], interval) {
			return errors.Errorf("%s: invalid or duplicate billing interval %s", p.Type, interval)
		}
		limit.BillingMethods = append(limit.BillingMethods, BillingMethodConfig{Interval: storepb.SubscriptionPayload_BillingInterval(value)})
	}
	c.offers = append(c.offers, limit.Plan)
	c.prices[limit.Plan] = limit
	return nil
}

// Offers returns purchase plans in catalog order.
func Offers() []storepb.SubscriptionPayload_Plan {
	return slices.Clone(plans.offers)
}

// GetPlanLimit returns the purchase terms, or nil for plans without an offer.
func GetPlanLimit(plan storepb.SubscriptionPayload_Plan) *PlanLimitConfig {
	terms := plans.prices[plan]
	if terms == nil {
		return nil
	}
	result := *terms
	result.BillingMethods = slices.Clone(terms.BillingMethods)
	return &result
}

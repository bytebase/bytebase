package pricing

import (
	"slices"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// CloudRenewalGrace allows a paid renewal to arrive late, not an extension of a canceled term.
const CloudRenewalGrace = 24 * time.Hour

// PriceModel holds the inputs for price calculation.
type PriceModel struct {
	Plan     *PlanLimitConfig
	Interval storepb.SubscriptionPayload_BillingInterval
	Seats    int32
}

// NewPriceModel validates inputs and returns a PriceModel.
func NewPriceModel(plan storepb.SubscriptionPayload_Plan, interval storepb.SubscriptionPayload_BillingInterval, seats int32) (*PriceModel, error) {
	limit := GetPlanLimit(plan)
	if limit == nil {
		return nil, errors.Errorf("unknown plan %v", plan)
	}
	if !limit.SelfServicePurchase {
		return nil, errors.Errorf("plan %v does not support self-service purchase", plan)
	}
	if interval == storepb.SubscriptionPayload_BILLING_INTERVAL_UNSPECIFIED {
		return nil, errors.New("billing interval is required")
	}
	if !slices.Contains(limit.BillingMethods, BillingMethodConfig{Interval: interval}) {
		return nil, errors.Errorf("billing interval %v is not offered for plan %v", interval, plan)
	}
	if seats <= limit.FreeSeatCount {
		return nil, errors.Errorf("seats must be at least %d, got %d", limit.FreeSeatCount+1, seats)
	}
	if limit.MaximumSeatCount >= 0 && seats > limit.MaximumSeatCount {
		return nil, errors.Errorf("seats %d exceeds maximum %d for plan %v", seats, limit.MaximumSeatCount, plan)
	}
	return &PriceModel{
		Plan:     limit,
		Interval: interval,
		Seats:    seats,
	}, nil
}

// GetPrice returns the total price in USD cents.
func (m *PriceModel) GetPrice() int64 {
	billableSeats := m.Seats - m.Plan.FreeSeatCount
	if billableSeats < 0 {
		billableSeats = 0
	}
	monthlyPrice := int64(billableSeats) * m.Plan.PricePerSeatPerMonth

	switch m.Interval {
	case storepb.SubscriptionPayload_YEAR:
		return monthlyPrice * 12
	default:
		return monthlyPrice
	}
}

// GetStripeInterval returns the Stripe recurring interval string.
func (m *PriceModel) GetStripeInterval() string {
	if m.Interval == storepb.SubscriptionPayload_YEAR {
		return "year"
	}
	return "month"
}

// GetPlanText returns a display name for the plan.
func (m *PriceModel) GetPlanText() string {
	switch m.Plan.Plan {
	case storepb.SubscriptionPayload_TEAM:
		return "Pro Plan"
	case storepb.SubscriptionPayload_ENTERPRISE:
		return "Enterprise Plan"
	case storepb.SubscriptionPayload_CLOUD:
		return "Cloud"
	default:
		return "Free Plan"
	}
}

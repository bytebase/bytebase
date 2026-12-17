package pricing

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestNewPriceModel(t *testing.T) {
	tests := []struct {
		name     string
		plan     storepb.SubscriptionPayload_Plan
		interval storepb.SubscriptionPayload_BillingInterval
		seats    int32
		wantErr  bool
	}{
		{
			name:     "valid TEAM monthly",
			plan:     storepb.SubscriptionPayload_TEAM,
			interval: storepb.SubscriptionPayload_MONTH,
			seats:    5,
		},
		{
			name:     "valid TEAM yearly",
			plan:     storepb.SubscriptionPayload_TEAM,
			interval: storepb.SubscriptionPayload_YEAR,
			seats:    1,
		},
		{
			name:     "enterprise not self-service",
			plan:     storepb.SubscriptionPayload_ENTERPRISE,
			interval: storepb.SubscriptionPayload_MONTH,
			seats:    5,
			wantErr:  true,
		},
		{
			name:     "unknown plan",
			plan:     storepb.SubscriptionPayload_PLAN_UNSPECIFIED,
			interval: storepb.SubscriptionPayload_MONTH,
			seats:    5,
			wantErr:  true,
		},
		{
			name:     "zero seats",
			plan:     storepb.SubscriptionPayload_TEAM,
			interval: storepb.SubscriptionPayload_MONTH,
			seats:    0,
			wantErr:  true,
		},
		{
			name:     "interval not in catalog",
			plan:     storepb.SubscriptionPayload_TEAM,
			interval: storepb.SubscriptionPayload_BillingInterval(99),
			seats:    5,
			wantErr:  true,
		},
		{
			name:     "unspecified interval",
			plan:     storepb.SubscriptionPayload_TEAM,
			interval: storepb.SubscriptionPayload_BILLING_INTERVAL_UNSPECIFIED,
			seats:    5,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewPriceModel(tc.plan, tc.interval, tc.seats)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestCloudPrice(t *testing.T) {
	const cloud = storepb.SubscriptionPayload_CLOUD
	const month = storepb.SubscriptionPayload_MONTH
	t.Setenv("STRIPE_PROMOTION_CODE_CLOUD_MONTH", "test-promotion")
	require.Empty(t, GetPromotionCode(cloud, month))
	for _, total := range []int32{0, 9, 10} {
		_, err := NewPriceModel(cloud, month, total)
		require.Error(t, err)
	}
	_, err := NewPriceModel(cloud, storepb.SubscriptionPayload_YEAR, 11)
	require.Error(t, err)
	included := &PriceModel{Plan: GetPlanLimit(cloud), Interval: month, Seats: 10}
	require.Zero(t, included.GetPrice())
	for total, cents := range map[int32]int64{11: 5000, 12: 10000, 15: 25000} {
		model, err := NewPriceModel(cloud, month, total)
		require.NoError(t, err)
		require.Equal(t, total, model.Seats)
		require.Equal(t, cents, model.GetPrice())
		require.Equal(t, "Cloud", model.GetPlanText())
	}
}

func TestGetPrice(t *testing.T) {
	tests := []struct {
		name      string
		interval  storepb.SubscriptionPayload_BillingInterval
		seats     int32
		wantCents int64
	}{
		{
			name:      "1 user monthly",
			interval:  storepb.SubscriptionPayload_MONTH,
			seats:     1,
			wantCents: 2000, // $20
		},
		{
			name:      "5 users monthly",
			interval:  storepb.SubscriptionPayload_MONTH,
			seats:     5,
			wantCents: 10000, // $100
		},
		{
			name:      "1 user yearly",
			interval:  storepb.SubscriptionPayload_YEAR,
			seats:     1,
			wantCents: 24000, // $240
		},
		{
			name:      "10 users yearly",
			interval:  storepb.SubscriptionPayload_YEAR,
			seats:     10,
			wantCents: 240000, // $2400
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := NewPriceModel(storepb.SubscriptionPayload_TEAM, tc.interval, tc.seats)
			require.NoError(t, err)
			require.Equal(t, tc.wantCents, m.GetPrice())
		})
	}
}

func TestGetStripeInterval(t *testing.T) {
	m, err := NewPriceModel(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_MONTH, 1)
	require.NoError(t, err)
	require.Equal(t, "month", m.GetStripeInterval())

	m, err = NewPriceModel(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_YEAR, 1)
	require.NoError(t, err)
	require.Equal(t, "year", m.GetStripeInterval())
}

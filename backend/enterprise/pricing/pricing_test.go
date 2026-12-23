package pricing

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestNoTierPurchases(t *testing.T) {
	for _, plan := range []storepb.SubscriptionPayload_Plan{storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_ENTERPRISE, storepb.SubscriptionPayload_PLAN_UNSPECIFIED} {
		for _, interval := range []storepb.SubscriptionPayload_BillingInterval{storepb.SubscriptionPayload_MONTH, storepb.SubscriptionPayload_YEAR} {
			_, err := NewPriceModel(plan, interval, 12)
			require.Error(t, err)
		}
	}
}

func TestCloudPrice(t *testing.T) {
	const cloud = storepb.SubscriptionPayload_CLOUD
	const month = storepb.SubscriptionPayload_MONTH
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
	}
}

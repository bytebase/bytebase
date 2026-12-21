package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUnsettledHistoryBlocksCheckoutAndDeletion(t *testing.T) {
	f := newStorePostgresFixture(t, `INSERT INTO workspace(resource_id) VALUES ('first'), ('second')`)
	for _, workspace := range []string{"first", "second"} {
		_, err := f.store.UpsertSubscription(f.ctx, workspace, &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED,
		})
		require.NoError(t, err)
	}
	first, err := f.store.GetSubscriptionByWorkspace(f.ctx, "first")
	require.NoError(t, err)
	require.ErrorIs(t, f.store.DeleteTierWorkspace(f.ctx, "second", first), store.ErrCloudBillingUnresolved)
	for _, payload := range []*storepb.SubscriptionPayload{
		{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE},
		{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_PAUSED},
		{Plan: storepb.SubscriptionPayload_TEAM, StripeCheckoutSessionId: "cs_old"},
		{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED, StripeCheckoutSessionId: "cs_old"},
	} {
		current, err := f.store.UpsertSubscription(f.ctx, "first", payload)
		require.NoError(t, err)
		require.ErrorIs(t, f.store.DeleteTierWorkspace(f.ctx, "first", first), store.ErrCloudBillingUnresolved)
		require.ErrorIs(t, f.store.DeleteTierWorkspace(f.ctx, "first", current), store.ErrCloudBillingUnresolved)
		require.ErrorIs(t, f.store.DeleteCloudWorkspace(f.ctx, "first"), store.ErrCloudBillingUnresolved)
		ok, err := f.store.CompareAndSwapCloudSubscription(f.ctx, "first", current, &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", Seat: 12,
		})
		require.Error(t, err)
		require.False(t, ok)
	}
	require.NoError(t, f.store.DeleteCloudWorkspace(f.ctx, "second"))
	other, err := f.store.GetWorkspaceByID(f.ctx, "first")
	require.NoError(t, err)
	require.NotNil(t, other)
}

func TestDeleteCloudWorkspaceConcurrentCheckout(t *testing.T) {
	for _, tc := range []struct {
		name          string
		trigger       string
		checkoutFirst bool
		unmarked      bool
	}{
		{"checkout wins", "BEFORE INSERT ON subscription FOR EACH ROW", true, false},
		{"deletion wins", "BEFORE UPDATE ON workspace FOR EACH ROW", false, false},
		{"unmarked workspace checkout wins", "BEFORE INSERT ON subscription FOR EACH ROW", true, true},
		{"unmarked workspace deletion wins", "BEFORE UPDATE ON workspace FOR EACH ROW", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := `INSERT INTO workspace(resource_id, payload) VALUES ('cloud', '{"pricingVersion":"CLOUD"}')`
			if tc.unmarked {
				setup = `INSERT INTO workspace(resource_id) VALUES ('cloud')`
			}
			f := newStorePostgresFixture(t, setup)
			const barrierID = 9989
			barrier := newMaintenanceLockBarrier(f.ctx, t, f.db, barrierID)
			installMaintenanceLockBarrier(t, f.db, barrierID, tc.trigger)

			type result struct {
				reserved bool
				err      error
			}
			checkout := make(chan result, 1)
			deletion := make(chan error, 1)
			first := func() {
				ok, err := f.store.CompareAndSwapCloudSubscription(f.ctx, "cloud", nil, &storepb.SubscriptionPayload{
					Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", Seat: 12,
				})
				checkout <- result{ok, err}
			}
			second := func() { deletion <- f.store.DeleteCloudWorkspace(f.ctx, "cloud") }
			if !tc.checkoutFirst {
				first, second = second, first
			}
			go first()
			waitForMaintenanceBarrier(f.ctx, t, f.db, barrierID)
			pid := maintenanceBarrierWaitingPID(f.ctx, t, f.db, barrierID)
			go second()
			waitForBackendBlockedByPID(f.ctx, t, f.db, pid)
			barrier.release(t)

			res := <-checkout
			require.NoError(t, res.err)
			require.Equal(t, tc.checkoutFirst, res.reserved)
			if tc.checkoutFirst {
				require.ErrorIs(t, <-deletion, store.ErrCloudBillingUnresolved)
			} else {
				require.NoError(t, <-deletion)
			}
			ws, err := f.store.GetWorkspaceByID(f.ctx, "cloud")
			require.NoError(t, err)
			require.Equal(t, tc.checkoutFirst, ws != nil)
			billing, err := f.store.GetSubscriptionByWorkspace(f.ctx, "cloud")
			require.NoError(t, err)
			require.Equal(t, tc.checkoutFirst, billing != nil)
		})
	}
}

package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestDeleteCloudWorkspaceConcurrentCheckout(t *testing.T) {
	for _, tc := range []struct {
		name          string
		trigger       string
		checkoutFirst bool
	}{
		{"checkout wins", "BEFORE INSERT ON subscription FOR EACH ROW", true},
		{"deletion wins", "BEFORE UPDATE ON workspace FOR EACH ROW", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStorePostgresFixture(t, `INSERT INTO workspace(resource_id, payload) VALUES ('cloud', '{"pricingVersion":"CLOUD"}')`)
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

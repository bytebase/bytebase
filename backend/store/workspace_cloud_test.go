package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestDeleteTierWorkspaceRechecksCheckout(t *testing.T) {
	f := newStorePostgresFixture(t, `INSERT INTO workspace(resource_id) VALUES ('first'), ('second')`)
	for _, workspace := range []string{"first", "second"} {
		ok, err := f.store.SetTierCheckout(f.ctx, workspace, nil, storepb.SubscriptionPayload_TEAM, "cs_old")
		require.NoError(t, err)
		require.True(t, ok)
	}
	first, err := f.store.GetSubscriptionByWorkspace(f.ctx, "first")
	require.NoError(t, err)
	require.ErrorIs(t, f.store.DeleteTierWorkspace(f.ctx, "second", first), store.ErrCloudBillingUnresolved)
	ok, err := f.store.SetTierCheckout(f.ctx, "first", first, storepb.SubscriptionPayload_TEAM, "cs_new")
	require.NoError(t, err)
	require.True(t, ok)
	require.ErrorIs(t, f.store.DeleteTierWorkspace(f.ctx, "first", first), store.ErrCloudBillingUnresolved)
	latest, err := f.store.GetSubscriptionByWorkspace(f.ctx, "first")
	require.NoError(t, err)
	require.Equal(t, "cs_new", latest.Payload.StripeCheckoutSessionId)
	require.NoError(t, f.store.DeleteTierWorkspace(f.ctx, "first", latest))
	other, err := f.store.GetWorkspaceByID(f.ctx, "second")
	require.NoError(t, err)
	require.NotNil(t, other)
}

func TestDeleteCloudWorkspaceConcurrentCheckout(t *testing.T) {
	for _, tc := range []struct {
		name          string
		trigger       string
		checkoutFirst bool
		tier          bool
	}{
		{"checkout wins", "BEFORE INSERT ON subscription FOR EACH ROW", true, false},
		{"deletion wins", "BEFORE UPDATE ON workspace FOR EACH ROW", false, false},
		{"Team checkout wins", "BEFORE INSERT ON subscription FOR EACH ROW", true, true},
		{"deletion beats Team checkout", "BEFORE UPDATE ON workspace FOR EACH ROW", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := `INSERT INTO workspace(resource_id, payload) VALUES ('cloud', '{"pricingVersion":"CLOUD"}')`
			if tc.tier {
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
			if tc.tier {
				first = func() {
					ok, err := f.store.SetTierCheckout(f.ctx, "cloud", nil, storepb.SubscriptionPayload_TEAM, "cs_team")
					checkout <- result{ok, err}
				}
				second = func() { deletion <- f.store.DeleteTierWorkspace(f.ctx, "cloud", nil) }
			}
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

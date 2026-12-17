package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudCapacityAfterConcurrentCancellation(t *testing.T) {
	f := newStorePostgresFixture(t, `INSERT INTO workspace(resource_id, payload) VALUES ('cloud', '{"pricingVersion":"CLOUD"}')`)
	_, err := enterprise.NewLicenseService(common.ReleaseModeDev, f.store, true, "")
	require.NoError(t, err)
	paid := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		Seat: 12, StripeSubscriptionId: "sub_test", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	}
	ok, err := f.store.CompareAndSwapCloudSubscription(f.ctx, "cloud", nil, paid)
	require.NoError(t, err)
	require.True(t, ok)
	var members []string
	for i := range 11 {
		members = append(members, fmt.Sprintf("users/member%d@example.com", i))
	}
	require.NoError(t, setSeatMembers(f.ctx, f.store, "cloud", members...))
	current, err := f.store.GetSubscriptionByWorkspace(f.ctx, "cloud")
	require.NoError(t, err)
	const barrierID = 9991
	barrier := newMaintenanceLockBarrier(f.ctx, t, f.db, barrierID)
	installMaintenanceLockBarrier(t, f.db, barrierID, "BEFORE UPDATE ON subscription FOR EACH ROW")
	canceled := make(chan error, 1)
	go func() {
		paid.Status = storepb.SubscriptionPayload_CANCELED
		ok, err := f.store.CompareAndSwapCloudSubscription(f.ctx, "cloud", current, paid)
		if !ok && err == nil {
			err = errors.New("cancellation lost its reservation")
		}
		canceled <- err
	}()
	waitForMaintenanceBarrier(f.ctx, t, f.db, barrierID)
	pid := maintenanceBarrierWaitingPID(f.ctx, t, f.db, barrierID)
	invited := make(chan error, 1)
	go func() {
		invited <- setSeatMembers(f.ctx, f.store, "cloud", append(members, "users/extra@example.com")...)
	}()
	waitForBackendBlockedByPID(f.ctx, t, f.db, pid)
	barrier.release(t)
	require.NoError(t, <-canceled)
	var capacity *store.CapacityError
	require.ErrorAs(t, <-invited, &capacity)
	require.Equal(t, &store.CapacityError{Resource: store.CapacitySeats, Count: 11, Limit: 10, Increase: 1}, capacity)
	count, err := f.store.CountSeatOccupyingUsers(f.ctx, "cloud")
	require.NoError(t, err)
	require.Equal(t, 11, count)
	require.NoError(t, setSeatMembers(f.ctx, f.store, "cloud", members...))
	require.NoError(t, setSeatMembers(f.ctx, f.store, "cloud", members[:9]...))
	require.NoError(t, setSeatMembers(f.ctx, f.store, "cloud", members[:10]...))
}

func TestCloudCheckoutRechecksTierAfterWaiting(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "ws"}, "admin@example.com")
	require.NoError(t, err)
	current, err := stores.UpsertSubscription(ctx, "ws", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED,
	})
	require.NoError(t, err)
	blocker, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer blocker.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeySeatQuota, "ws"))
	reservation := make(chan error, 1)
	go func() {
		ok, err := stores.CompareAndSwapCloudSubscription(ctx, "ws", current, &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, Seat: 12, CloudCheckoutId: "checkout",
		})
		if ok {
			err = errors.New("checkout replaced a renewed Team subscription")
		}
		reservation <- err
	}()
	waitForSeatWriters(t, db, 1)
	deletion := make(chan error, 1)
	go func() { deletion <- stores.DeleteCloudWorkspace(ctx, "ws") }()
	waitForSeatWriters(t, db, 2)
	renewed, err := stores.UpsertSubscription(ctx, "ws", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE, Seat: 15,
	})
	require.NoError(t, err)
	require.NoError(t, blocker.Commit())
	require.NoError(t, <-reservation)
	require.ErrorIs(t, <-deletion, store.ErrCloudBillingUnresolved)
	after, err := stores.GetSubscriptionByWorkspace(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, renewed.UpdatedAt, after.UpdatedAt)
	require.Equal(t, storepb.SubscriptionPayload_TEAM, after.Payload.Plan)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, after.Payload.Status)
	_, err = stores.GetWorkspacePricingVersion(ctx, "ws")
	require.NoError(t, err)
}

func TestTierSubscriptionAndLicenseAreAtomic(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('first'), ('second'), ('missing-setting')`)
	require.NoError(t, err)
	active := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE,
		StripeSubscriptionId: "sub_old",
	}
	for _, workspace := range []string{"first", "second"} {
		_, err := stores.UpsertSetting(ctx, &store.SettingMessage{
			Workspace: workspace, Name: storepb.SettingName_SYSTEM, Value: &storepb.SystemSetting{},
		})
		require.NoError(t, err)
		ok, err := stores.CompareAndSwapTierSubscription(ctx, workspace, nil, active, "initial")
		require.NoError(t, err)
		require.True(t, ok)
	}
	old, err := stores.GetSubscriptionByWorkspace(ctx, "first")
	require.NoError(t, err)
	require.NotNil(t, old)
	replacement := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE,
		StripeSubscriptionId: "sub_new",
	}
	ok, err := stores.CompareAndSwapTierSubscription(ctx, "first", old, replacement, "new")
	require.NoError(t, err)
	require.True(t, ok)
	canceled := &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED}
	ok, err = stores.CompareAndSwapTierSubscription(ctx, "first", old, canceled, "")
	require.NoError(t, err)
	require.False(t, ok)
	_, err = stores.CompareAndSwapTierSubscription(ctx, "second", old, canceled, "")
	require.Error(t, err)
	for _, tc := range []struct{ workspace, id, license string }{
		{"first", "sub_new", "new"}, {"second", "sub_old", "initial"},
	} {
		row, err := stores.GetSubscriptionByWorkspace(ctx, tc.workspace)
		require.NoError(t, err)
		require.NotNil(t, row)
		require.Equal(t, tc.id, row.Payload.StripeSubscriptionId)
		setting, err := stores.GetSystemSetting(ctx, tc.workspace)
		require.NoError(t, err)
		require.Equal(t, tc.license, setting.License)
	}

	_, err = stores.CompareAndSwapTierSubscription(ctx, "missing-setting", nil, active, "initial")
	require.Error(t, err)
	row, err := stores.GetSubscriptionByWorkspace(ctx, "missing-setting")
	require.NoError(t, err)
	require.Nil(t, row)
}

func TestTierCheckoutReservation(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	for _, ws := range []string{"first", "second"} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: ws}, "admin@example.com")
		require.NoError(t, err)
		ok, err := stores.SetTierCheckout(ctx, ws, nil, storepb.SubscriptionPayload_TEAM, "cs_original")
		require.NoError(t, err)
		require.True(t, ok)
	}
	first, err := stores.GetSubscriptionByWorkspace(ctx, "first")
	require.NoError(t, err)
	_, err = stores.SetTierCheckout(ctx, "second", first, storepb.SubscriptionPayload_TEAM, "cs_wrong")
	require.Error(t, err)
	second, err := stores.GetSubscriptionByWorkspace(ctx, "second")
	require.NoError(t, err)
	require.Equal(t, "cs_original", second.Payload.StripeCheckoutSessionId)
	require.ErrorIs(t, stores.DeleteCloudWorkspace(ctx, "first"), store.ErrCloudBillingUnresolved)

	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, 2)
	go func() {
		ok, err := stores.SetTierCheckout(ctx, "first", first, storepb.SubscriptionPayload_TEAM, "cs_new")
		results <- result{ok, err}
	}()
	go func() {
		ok, err := stores.CompareAndSwapCloudSubscription(ctx, "first", first, &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", Seat: 12,
		})
		results <- result{ok, err}
	}()
	a, b := <-results, <-results
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.NotEqual(t, a.ok, b.ok)
}

func TestCloudSubscriptionCompareAndSwap(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id, payload) VALUES
		('cloud', '{"pricingVersion":"CLOUD"}'), ('second', '{"pricingVersion":1}'), ('legacy', '{}')`)
	require.NoError(t, err)
	_, err = enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	_, err = stores.UpsertSubscription(ctx, "legacy", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE,
	})
	require.NoError(t, err)
	pending := &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_CLOUD, Seat: 12}
	ok, err := stores.CompareAndSwapCloudSubscription(ctx, "legacy", nil, pending)
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = stores.CompareAndSwapCloudSubscription(ctx, "second", nil, pending)
	require.NoError(t, err)
	require.True(t, ok)

	race := func(current *store.SubscriptionMessage) {
		t.Helper()
		type result struct {
			ok  bool
			err error
		}
		start := make(chan struct{})
		results := make(chan result, 2)
		for _, seats := range []int32{13, 14} {
			go func() {
				<-start
				ok, err := stores.CompareAndSwapCloudSubscription(ctx, "cloud", current, &storepb.SubscriptionPayload{
					Plan: storepb.SubscriptionPayload_CLOUD, Seat: seats,
				})
				results <- result{ok, err}
			}()
		}
		close(start)
		a, b := <-results, <-results
		require.NoError(t, a.err)
		require.NoError(t, b.err)
		require.NotEqual(t, a.ok, b.ok)
	}
	race(nil)
	before, err := stores.GetSubscriptionByWorkspace(ctx, "cloud")
	require.NoError(t, err)
	race(before)
	after, err := stores.GetSubscriptionByWorkspace(ctx, "cloud")
	require.NoError(t, err)
	require.NotEqual(t, before.Etag, after.Etag)
	_, err = stores.CompareAndSwapCloudSubscription(ctx, "second", after, pending)
	require.Error(t, err)
	second, err := stores.GetSubscriptionByWorkspace(ctx, "second")
	require.NoError(t, err)
	require.Equal(t, pending.Seat, second.Payload.Seat)

	_, err = db.ExecContext(ctx, `UPDATE workspace SET deleted = TRUE WHERE resource_id = 'cloud'`)
	require.NoError(t, err)
	ok, err = stores.CompareAndSwapCloudSubscription(ctx, "cloud", after, pending)
	require.NoError(t, err)
	require.False(t, ok)
}

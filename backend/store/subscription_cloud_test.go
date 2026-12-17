package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudPreviewRechecksTierAfterWaiting(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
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
	_, err = blocker.ExecContext(ctx, `SELECT 1 FROM workspace WHERE resource_id = 'ws' FOR UPDATE`)
	require.NoError(t, err)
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
	deletion := make(chan error, 1)
	go func() { deletion <- stores.DeleteCloudWorkspace(ctx, "ws") }()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&waiting)
		return err == nil && waiting == 2
	}, 10*time.Second, 10*time.Millisecond)
	var renewed time.Time
	require.NoError(t, blocker.QueryRowContext(ctx, `UPDATE subscription
		SET payload = jsonb_set(payload, '{status}', '"ACTIVE"'), updated_at = clock_timestamp()
		WHERE workspace = 'ws' RETURNING updated_at`).Scan(&renewed))
	require.NoError(t, blocker.Commit())
	require.NoError(t, <-reservation)
	require.ErrorIs(t, <-deletion, store.ErrCloudBillingUnresolved)
	after, err := stores.GetSubscriptionByWorkspace(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, renewed, after.UpdatedAt)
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

func TestCloudSubscriptionCompareAndSwap(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id, payload) VALUES
		('cloud', '{"pricingVersion":"CLOUD"}'), ('second', '{"pricingVersion":1}'), ('legacy', '{}')`)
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

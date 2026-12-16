package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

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

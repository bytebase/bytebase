package stripe

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
	"github.com/bytebase/bytebase/backend/store"
)

func paidSubscription(t *testing.T, seats int32, startSec, endSec int64, reason stripego.InvoiceBillingReason) *stripego.Subscription {
	t.Helper()
	model, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, seats)
	require.NoError(t, err)
	metadata := stripeplugin.GetMetadata("cloud", model)
	metadata[stripeplugin.CloudCheckoutKey] = "checkout"
	customer := &stripego.Customer{ID: "cus_test"}
	item := &stripego.SubscriptionItem{
		ID: "si_test", CurrentPeriodStart: startSec, CurrentPeriodEnd: endSec, Quantity: int64(seats - 10),
		Price: &stripego.Price{ID: "price_test", UnitAmount: 5000, Currency: stripego.CurrencyUSD,
			Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
	}
	line := &stripego.InvoiceLineItem{
		Period: &stripego.Period{Start: startSec, End: endSec}, Amount: model.GetPrice(), Quantity: item.Quantity,
		Pricing: &stripego.InvoiceLineItemPricing{PriceDetails: &stripego.InvoiceLineItemPricingPriceDetails{Price: item.Price}},
		Parent: &stripego.InvoiceLineItemParent{SubscriptionItemDetails: &stripego.InvoiceLineItemParentSubscriptionItemDetails{
			Subscription: "sub_test", SubscriptionItem: item.ID, Proration: reason == stripego.InvoiceBillingReasonSubscriptionUpdate,
		}},
	}
	inv := &stripego.Invoice{
		ID: "in_" + string(reason), Status: stripego.InvoiceStatusPaid, BillingReason: reason, Customer: customer,
		Currency: stripego.CurrencyUSD, Total: model.GetPrice(), Lines: &stripego.InvoiceLineItemList{Data: []*stripego.InvoiceLineItem{line}},
		Parent: &stripego.InvoiceParent{SubscriptionDetails: &stripego.InvoiceParentSubscriptionDetails{
			Subscription: &stripego.Subscription{ID: "sub_test"}, Metadata: metadata,
		}},
	}
	if reason == stripego.InvoiceBillingReasonSubscriptionUpdate {
		line.Period.Start = startSec + 60
		line.Amount /= 2
		credit := &stripego.InvoiceLineItem{Amount: -5000, Period: line.Period}
		inv.Lines.Data = []*stripego.InvoiceLineItem{credit, line}
		inv.Total = line.Amount + credit.Amount
	}
	return &stripego.Subscription{
		ID: "sub_test", Customer: customer, Metadata: metadata, LatestInvoice: inv,
		Status: stripego.SubscriptionStatusActive, CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
		Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{item}},
	}
}

func TestCloudBillingLifecycle(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: "cloud", Payload: &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
	}, "admin@example.com")
	require.NoError(t, err)
	license, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	h := NewWebhookHandler(stores, license, "")
	now := time.Now().Truncate(time.Second)
	startSec, endSec := now.AddDate(0, -1, 0).Add(time.Hour).Unix(), now.Add(time.Hour).Unix()
	reservation, err := stores.UpsertSubscription(ctx, "cloud", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Interval: storepb.SubscriptionPayload_MONTH, Seat: 12, InstanceCount: 10,
		CloudCheckoutId: "checkout", StripeCheckoutSessionId: "cs_test", ExpiresAt: timestamppb.New(now.Add(time.Hour)),
	})
	require.NoError(t, err)

	var live atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
		_, _ = w.Write(live.Load().([]byte))
	}))
	backend, key := stripego.GetBackend(stripego.APIBackend), stripego.Key
	t.Cleanup(func() {
		server.Close()
		stripego.SetBackend(stripego.APIBackend, backend)
		stripeplugin.Init(key)
	})
	stripeplugin.Init("sk_test_local")
	stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{
		URL: stripego.String(server.URL), MaxNetworkRetries: stripego.Int64(0),
	}))
	deliver := func(sub *stripego.Subscription, kind stripego.EventType, event any) *store.SubscriptionMessage {
		t.Helper()
		data, err := json.Marshal(sub)
		require.NoError(t, err)
		live.Store(data)
		raw, err := json.Marshal(event)
		require.NoError(t, err)
		require.NoError(t, h.processEvent(ctx, &stripego.Event{Type: kind, Data: &stripego.EventData{Raw: raw}}))
		row, err := stores.GetSubscriptionByWorkspace(ctx, "cloud")
		require.NoError(t, err)
		require.NotNil(t, row)
		return row
	}

	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "legacy"}, "admin@example.com")
	require.NoError(t, err)
	legacy, err := stores.UpsertSubscription(ctx, "legacy", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE, StripeSubscriptionId: "sub_test",
	})
	require.NoError(t, err)
	stale := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCreate)
	stale.Metadata["workspace"] = "legacy"
	stale.Status = stripego.SubscriptionStatusCanceled
	deliver(stale, "customer.subscription.deleted", stale)
	deliver(stale, "invoice.paid", stale.LatestInvoice)
	delete(stale.Metadata, "plan")
	deliver(stale, "customer.subscription.updated", stale)
	unchanged, err := stores.GetSubscriptionByWorkspace(ctx, "legacy")
	require.NoError(t, err)
	require.Equal(t, legacy.UpdatedAt, unchanged.UpdatedAt)
	require.Equal(t, storepb.SubscriptionPayload_TEAM, unchanged.Payload.Plan)

	for name, invalidate := range map[string]func(*stripego.Subscription){
		"unpaid":         func(s *stripego.Subscription) { s.LatestInvoice.Status = stripego.InvoiceStatusOpen },
		"wrong checkout": func(s *stripego.Subscription) { s.Metadata[stripeplugin.CloudCheckoutKey] = "superseded" },
		"wrong plan":     func(s *stripego.Subscription) { s.Metadata["plan"] = "TEAM" },
		"wrong quantity": func(s *stripego.Subscription) { s.Items.Data[0].Quantity++ },
		"wrong price":    func(s *stripego.Subscription) { s.Items.Data[0].Price.UnitAmount-- },
		"wrong amount":   func(s *stripego.Subscription) { s.LatestInvoice.Total-- },
		"wrong customer": func(s *stripego.Subscription) { s.LatestInvoice.Customer = &stripego.Customer{ID: "other"} },
		"wrong term":     func(s *stripego.Subscription) { s.LatestInvoice.Lines.Data[0].Period.End++ },
		"wrong invoice":  func(s *stripego.Subscription) { s.LatestInvoice.Parent.SubscriptionDetails.Subscription.ID = "other" },
		"unrequested seats": func(s *stripego.Subscription) {
			*s = *paidSubscription(t, 13, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCreate)
		},
	} {
		sub := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCreate)
		invalidate(sub)
		row := deliver(sub, "customer.subscription.created", sub)
		require.Equal(t, reservation.UpdatedAt, row.UpdatedAt, name)
	}

	first := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCreate)
	active := deliver(first, "invoice.paid", first.LatestInvoice)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, active.Payload.Status)
	require.Equal(t, "sub_test", active.Payload.StripeSubscriptionId)
	require.Empty(t, active.Payload.StripeCheckoutSessionId)
	require.Equal(t, "checkout", active.Payload.CloudCheckoutId)
	require.Equal(t, active.UpdatedAt, deliver(first, "customer.subscription.created", first).UpdatedAt)
	system, err := stores.GetSystemSetting(ctx, "cloud")
	require.NoError(t, err)
	require.Empty(t, system.GetLicense())

	edit := paidSubscription(t, 14, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
	edit.Status, edit.LatestInvoice.Status = stripego.SubscriptionStatusPastDue, stripego.InvoiceStatusOpen
	require.Equal(t, active.UpdatedAt, deliver(edit, "invoice.payment_failed", edit.LatestInvoice).UpdatedAt)
	edit.Status, edit.LatestInvoice.Status = stripego.SubscriptionStatusActive, stripego.InvoiceStatusPaid
	require.Equal(t, active.UpdatedAt, deliver(edit, "invoice.paid", first.LatestInvoice).UpdatedAt)
	updated := deliver(edit, "invoice.paid", edit.LatestInvoice)
	require.Equal(t, int32(14), updated.Payload.Seat)
	require.Equal(t, startSec, updated.Payload.StartedAt.Seconds)
	require.Equal(t, endSec, updated.Payload.ExpiresAt.Seconds)
	require.Equal(t, updated.UpdatedAt, deliver(edit, "customer.subscription.updated", first).UpdatedAt)

	old := paidSubscription(t, 14, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
	old.ID, old.Status = "sub_old", stripego.SubscriptionStatusCanceled
	require.Equal(t, updated.UpdatedAt, deliver(edit, "customer.subscription.deleted", old).UpdatedAt)
	edit.Status = stripego.SubscriptionStatusPaused
	paused := deliver(edit, "customer.subscription.paused", edit)
	require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Payload.Status)
	require.Equal(t, "sub_test", paused.Payload.StripeSubscriptionId)
	require.Equal(t, paused.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt)
	edit.Status = stripego.SubscriptionStatusActive
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, deliver(edit, "customer.subscription.resumed", edit).Payload.Status)

	edit.Status = stripego.SubscriptionStatusCanceled
	canceled := deliver(edit, "customer.subscription.deleted", edit)
	require.Equal(t, storepb.SubscriptionPayload_CANCELED, canceled.Payload.Status)
	edit.Status = stripego.SubscriptionStatusActive
	require.Equal(t, canceled.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt)
}

func TestCloudRenewal(t *testing.T) {
	now := time.Now().Add(-time.Hour)
	startSec, endSec := now.Unix(), now.AddDate(0, 1, 0).Unix()
	current := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, Seat: 12, InstanceCount: 10,
		StartedAt: timestamppb.New(now.AddDate(0, -1, 0)), ExpiresAt: timestamppb.New(now), CloudCheckoutId: "checkout",
	}
	sub := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
	sub.Status, sub.LatestInvoice.Status = stripego.SubscriptionStatusPastDue, stripego.InvoiceStatusOpen
	paused := cloudBillingState(current, sub)
	require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Status)
	require.Equal(t, startSec, paused.ExpiresAt.Seconds)
	sub.Status = stripego.SubscriptionStatusActive
	require.Nil(t, cloudBillingState(paused, sub))
	sub.LatestInvoice.Status = stripego.InvoiceStatusPaid
	renewed := cloudBillingState(paused, sub)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, renewed.Status)
	require.Equal(t, endSec, renewed.ExpiresAt.Seconds)

	t.Run("renewal after missed initial payment webhook", func(t *testing.T) {
		pending := &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, Seat: 12, CloudCheckoutId: "checkout",
			ExpiresAt: timestamppb.New(now.AddDate(0, -1, 0)),
		}
		recovered := cloudBillingState(pending, sub)
		require.NotNil(t, recovered)
		require.Equal(t, storepb.SubscriptionPayload_ACTIVE, recovered.Status)
		require.Equal(t, sub.ID, recovered.StripeSubscriptionId)
		pending.Seat = 11
		require.Nil(t, cloudBillingState(pending, sub))
	})

	t.Run("renewal overtakes a paid seat edit", func(t *testing.T) {
		for _, seats := range []int32{11, 14} {
			cycle := paidSubscription(t, seats, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
			next := cloudBillingState(current, cycle)
			require.NotNil(t, next)
			require.Equal(t, seats, next.Seat)
			require.Equal(t, endSec, next.ExpiresAt.Seconds)
			require.Nil(t, cloudBillingState(next, sub), "a replay cannot change seats within the same term")

			parent := cycle.LatestInvoice.Parent.SubscriptionDetails
			parent.Metadata = maps.Clone(cycle.Metadata)
			parent.Metadata["user_count"] = "12"
			require.Nil(t, cloudBillingState(current, cycle), "the invoice must confirm the new quantity")
		}
		overlap := paidSubscription(t, 14, startSec-1, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		require.Nil(t, cloudBillingState(current, overlap))
	})
}

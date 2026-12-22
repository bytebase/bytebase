package stripe

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise/licensetest"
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
	metadata[stripeplugin.CloudOrderKey] = "checkout"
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
		metadata[stripeplugin.CloudOrderKey] = "edit"
		line.Period.Start = startSec + 60
		line.Amount /= 2
		credit := &stripego.InvoiceLineItem{Amount: -5000, Period: line.Period}
		inv.Lines.Data = []*stripego.InvoiceLineItem{credit, line}
		inv.Total = line.Amount + credit.Amount
	}
	inv.AmountDue, inv.AmountPaid = inv.Total, inv.Total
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
	license := licensetest.NewCloudService(t, stores)
	checkSeats := func(want int32) {
		t.Helper()
		sub, err := license.LoadEffectiveSubscription(ctx, "cloud")
		require.NoError(t, err)
		require.Equal(t, want, sub.Seats)
	}
	const secret = "test-webhook-secret"
	callback := echo.New()
	NewWebhookHandler(stores, license, secret).RegisterRoutes(callback.Group("/stripe"))
	now := time.Now().Truncate(time.Second)
	startSec, endSec := now.AddDate(0, -1, 0).Add(time.Hour).Unix(), now.Add(time.Hour).Unix()
	reservation, err := stores.UpsertSubscription(ctx, "cloud", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Interval: storepb.SubscriptionPayload_MONTH, Seat: 12, InstanceCount: 10,
		CloudCheckoutId: "checkout", StripeCheckoutSessionId: "cs_test", ExpiresAt: timestamppb.New(now.Add(time.Hour)),
		CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout", Buyer: "users/admin@example.com"}, CloudSeatPrice: 5000,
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
		body, err := json.Marshal(&stripego.Event{Object: "event", Type: kind, Data: &stripego.EventData{Raw: raw}})
		require.NoError(t, err)
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/stripe/callback", bytes.NewReader(body))
		req.Header.Set("Stripe-Signature", signed.Header)
		rec := httptest.NewRecorder()
		callback.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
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
		"wrong order":    func(s *stripego.Subscription) { s.Metadata[stripeplugin.CloudOrderKey] = "different" },
		"wrong plan":     func(s *stripego.Subscription) { s.Metadata["plan"] = "TEAM" },
		"wrong quantity": func(s *stripego.Subscription) { s.Items.Data[0].Quantity++ },
		"wrong price":    func(s *stripego.Subscription) { s.Items.Data[0].Price.UnitAmount-- },
		"wrong amount":   func(s *stripego.Subscription) { s.LatestInvoice.Total-- },
		"underpaid":      func(s *stripego.Subscription) { s.LatestInvoice.AmountPaid-- },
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
	forged := httptest.NewRecorder()
	callback.ServeHTTP(forged, httptest.NewRequestWithContext(ctx, http.MethodPost, "/stripe/callback", bytes.NewReader([]byte("{}"))))
	require.Equal(t, http.StatusBadRequest, forged.Code)
	active := deliver(first, "invoice.paid", first.LatestInvoice)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, active.Payload.Status)
	require.Equal(t, "sub_test", active.Payload.StripeSubscriptionId)
	require.Empty(t, active.Payload.StripeCheckoutSessionId)
	require.Equal(t, "checkout", active.Payload.CloudCheckoutId)
	require.Equal(t, startSec, active.Payload.CloudOrder.EffectiveTime.GetSeconds())
	require.Equal(t, active.UpdatedAt, deliver(first, "customer.subscription.created", first).UpdatedAt)
	system, err := stores.GetSystemSetting(ctx, "cloud")
	require.NoError(t, err)
	require.NotEmpty(t, system.GetLicense())
	originalToken := system.License
	checkSeats(12)

	edit := paidSubscription(t, 14, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
	require.Equal(t, active.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt, "an unrequested edit cannot grant seats")
	order := proto.CloneOf(active.Payload)
	order.PendingSeat, order.PreviousCloudOrder, order.CloudOrder = 14, order.CloudOrder, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}
	active, err = stores.UpsertSubscription(ctx, "cloud", order)
	require.NoError(t, err)
	require.Equal(t, active.UpdatedAt, deliver(first, "invoice.paid", first.LatestInvoice).UpdatedAt, "old receipt cannot clear a pending edit")
	edit.Status, edit.LatestInvoice.Status = stripego.SubscriptionStatusPastDue, stripego.InvoiceStatusOpen
	require.Equal(t, active.UpdatedAt, deliver(edit, "invoice.payment_failed", edit.LatestInvoice).UpdatedAt)
	edit.Status, edit.LatestInvoice.Status = stripego.SubscriptionStatusActive, stripego.InvoiceStatusPaid
	require.Equal(t, active.UpdatedAt, deliver(edit, "invoice.paid", first.LatestInvoice).UpdatedAt)
	updated := deliver(edit, "invoice.paid", edit.LatestInvoice)
	checkSeats(14)
	require.Equal(t, int32(14), updated.Payload.Seat)
	require.Empty(t, updated.Payload.PendingSeat)
	require.Empty(t, updated.Payload.GetPreviousCloudOrder().GetId())
	require.Equal(t, "edit", updated.Payload.GetCloudOrder().GetId())
	require.Equal(t, startSec+60, updated.Payload.CloudOrder.EffectiveTime.GetSeconds())
	require.Equal(t, startSec, updated.Payload.StartedAt.Seconds)
	require.Equal(t, endSec, updated.Payload.ExpiresAt.Seconds)
	require.Equal(t, updated.UpdatedAt, deliver(edit, "customer.subscription.updated", first).UpdatedAt)

	old := paidSubscription(t, 14, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
	old.ID, old.Status = "sub_old", stripego.SubscriptionStatusCanceled
	require.Equal(t, updated.UpdatedAt, deliver(edit, "customer.subscription.deleted", old).UpdatedAt)
	edit.Status = stripego.SubscriptionStatusPaused
	paused := deliver(edit, "customer.subscription.paused", edit)
	checkSeats(10)
	require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Payload.Status)
	require.Equal(t, "sub_test", paused.Payload.StripeSubscriptionId)
	require.Equal(t, paused.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt)
	edit.Status = stripego.SubscriptionStatusActive
	resumed := deliver(edit, "customer.subscription.resumed", edit)
	checkSeats(14)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, resumed.Payload.Status)

	resumed.Payload.CloudCancelPending = true
	_, err = stores.UpsertSubscription(ctx, "cloud", resumed.Payload)
	require.NoError(t, err)
	require.True(t, deliver(edit, "invoice.paid", edit.LatestInvoice).Payload.CloudCancelPending)
	edit.CancelAtPeriodEnd = true
	scheduled := deliver(edit, "customer.subscription.updated", edit)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, scheduled.Payload.Status)
	require.Equal(t, int32(14), scheduled.Payload.Seat)
	require.True(t, scheduled.Payload.CloudCancelAtPeriodEnd)
	require.False(t, scheduled.Payload.CloudCancelPending)
	require.Equal(t, scheduled.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt)
	edit.CancelAtPeriodEnd = false
	reversed := deliver(edit, "customer.subscription.updated", edit)
	require.False(t, reversed.Payload.CloudCancelAtPeriodEnd)
	require.Equal(t, int32(14), reversed.Payload.Seat)
	require.Equal(t, startSec+60, reversed.Payload.CloudOrder.EffectiveTime.GetSeconds())
	edit.Status = stripego.SubscriptionStatusCanceled
	canceled := deliver(edit, "customer.subscription.deleted", edit)
	checkSeats(10)
	system, err = stores.GetSystemSetting(ctx, "cloud")
	require.NoError(t, err)
	require.Empty(t, system.License)
	require.Error(t, license.ValidateManualCloudLicense("cloud", originalToken))
	require.Empty(t, canceled.Payload.PendingSeat)
	require.Equal(t, storepb.SubscriptionPayload_CANCELED, canceled.Payload.Status)
	edit.Status = stripego.SubscriptionStatusActive
	require.Equal(t, canceled.UpdatedAt, deliver(edit, "invoice.paid", edit.LatestInvoice).UpdatedAt)
}

func TestCloudZeroProration(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	startSec, endSec := now.AddDate(0, -1, 0).Unix(), now.Add(time.Minute).Unix()
	current := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, Interval: storepb.SubscriptionPayload_MONTH,
		Seat: 12, PendingSeat: 13, CloudCheckoutId: "checkout", CloudSeatPrice: 5000,
		StartedAt: timestamppb.New(time.Unix(startSec, 0)), ExpiresAt: timestamppb.New(time.Unix(endSec, 0)),
		CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, PreviousCloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout"},
	}
	zero := func() *stripego.Subscription {
		sub := paidSubscription(t, 13, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
		inv := sub.LatestInvoice
		inv.Total, inv.AmountDue, inv.AmountPaid = 0, 0, 0
		for _, line := range inv.Lines.Data {
			line.Amount = 0
			line.Period.Start = now.Unix()
		}
		return sub
	}
	for _, debit := range []int64{0, 1} {
		sub := zero()
		lines := sub.LatestInvoice.Lines.Data
		lines[0].Amount, lines[1].Amount = -debit, debit
		confirmed := CloudBillingState(current, sub)
		require.NotNil(t, confirmed)
		require.Equal(t, int32(13), confirmed.Seat)
		require.Zero(t, confirmed.PendingSeat)
		require.Nil(t, confirmed.PreviousCloudOrder)
		require.Equal(t, now.Unix(), confirmed.CloudOrder.EffectiveTime.GetSeconds())
	}
	for name, invalidate := range map[string]func(*stripego.Invoice){
		"unpaid":           func(inv *stripego.Invoice) { inv.Status = stripego.InvoiceStatusOpen },
		"balance due":      func(inv *stripego.Invoice) { inv.AmountRemaining = 1 },
		"negative total":   func(inv *stripego.Invoice) { inv.Total = -1 },
		"negative line":    func(inv *stripego.Invoice) { inv.Lines.Data[1].Amount = -1 },
		"wrong quantity":   func(inv *stripego.Invoice) { inv.Lines.Data[1].Quantity-- },
		"no proration":     func(inv *stripego.Invoice) { inv.Lines.Data[1].Parent.SubscriptionItemDetails.Proration = false },
		"no matching line": func(inv *stripego.Invoice) { inv.Lines.Data = inv.Lines.Data[:1] },
		"stale invoice": func(inv *stripego.Invoice) {
			inv.Parent.SubscriptionDetails.Metadata = maps.Clone(inv.Parent.SubscriptionDetails.Metadata)
			inv.Parent.SubscriptionDetails.Metadata[stripeplugin.CloudOrderKey] = "checkout"
		},
	} {
		sub := zero()
		invalidate(sub.LatestInvoice)
		require.Nil(t, CloudBillingState(current, sub), name)
	}
	for _, reason := range []stripego.InvoiceBillingReason{stripego.InvoiceBillingReasonSubscriptionCreate, stripego.InvoiceBillingReasonSubscriptionCycle} {
		sub := paidSubscription(t, 12, startSec, endSec, reason)
		inv := sub.LatestInvoice
		inv.Total, inv.AmountDue, inv.AmountPaid, inv.Lines.Data[0].Amount = 0, 0, 0, 0
		pending := &storepb.SubscriptionPayload{Plan: current.Plan, Seat: 12, CloudCheckoutId: "checkout", CloudOrder: current.PreviousCloudOrder, CloudSeatPrice: 5000}
		require.Nil(t, CloudBillingState(pending, sub), reason)
	}
}

func TestCloudRenewal(t *testing.T) {
	now := time.Now().Add(-time.Hour)
	startSec, endSec := now.Unix(), now.AddDate(0, 1, 0).Unix()
	current := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, Interval: storepb.SubscriptionPayload_MONTH, Seat: 12, InstanceCount: 10,
		StartedAt: timestamppb.New(now.AddDate(0, -1, 0)), ExpiresAt: timestamppb.New(now), CloudCheckoutId: "checkout",
		CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout"}, CloudSeatPrice: 5000,
	}
	sub := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
	sub.Status, sub.LatestInvoice.Status = stripego.SubscriptionStatusPastDue, stripego.InvoiceStatusOpen
	require.Nil(t, CloudBillingState(current, sub), "preserve the original paid expiry during grace")
	expired := proto.CloneOf(current)
	expired.ExpiresAt = timestamppb.New(now.Add(-pricing.CloudRenewalGrace))
	paused := CloudBillingState(expired, sub)
	require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Status)
	require.Equal(t, expired.ExpiresAt.Seconds, paused.ExpiresAt.Seconds)
	sub.Status = stripego.SubscriptionStatusActive
	require.Nil(t, CloudBillingState(paused, sub))
	sub.LatestInvoice.Status = stripego.InvoiceStatusPaid
	paused.CloudCancelPending = true
	renewed := CloudBillingState(paused, sub)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, renewed.Status)
	require.False(t, renewed.CloudCancelPending)
	require.Equal(t, endSec, renewed.ExpiresAt.Seconds)

	t.Run("renewal after missed initial payment webhook", func(t *testing.T) {
		pending := &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, Seat: 12, CloudCheckoutId: "checkout",
			ExpiresAt: timestamppb.New(now.AddDate(0, -1, 0)), CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout"}, CloudSeatPrice: 5000,
		}
		recovered := CloudBillingState(pending, sub)
		require.NotNil(t, recovered)
		require.Equal(t, storepb.SubscriptionPayload_ACTIVE, recovered.Status)
		require.Equal(t, sub.ID, recovered.StripeSubscriptionId)
		pending.Seat = 11
		require.Nil(t, CloudBillingState(pending, sub))
	})

	t.Run("renewal overtakes a paid seat edit", func(t *testing.T) {
		for _, seats := range []int32{11, 14} {
			cycle := paidSubscription(t, seats, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
			cycle.Metadata[stripeplugin.CloudOrderKey] = "edit"
			require.Nil(t, CloudBillingState(current, cycle), "a renewal cannot silently change the seat count")
			order := proto.CloneOf(current)
			order.PendingSeat, order.CloudOrder, order.PreviousCloudOrder = seats, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, current.CloudOrder
			next := CloudBillingState(order, cycle)
			require.NotNil(t, next)
			require.Equal(t, seats, next.Seat)
			require.Equal(t, endSec, next.ExpiresAt.Seconds)
			require.Empty(t, next.PendingSeat)
			require.Equal(t, startSec, next.CloudOrder.EffectiveTime.Seconds)
			require.Nil(t, CloudBillingState(next, sub), "a replay cannot change seats within the same term")

			parent := cycle.LatestInvoice.Parent.SubscriptionDetails
			parent.Metadata = maps.Clone(cycle.Metadata)
			parent.Metadata["user_count"] = "12"
			require.Nil(t, CloudBillingState(order, cycle), "the invoice must confirm the new quantity")
			original := CloudBillingState(order, sub)
			require.NotNil(t, original)
			require.Equal(t, current.Seat, original.Seat)
			require.Equal(t, "edit", original.CloudOrder.Id)
			require.Equal(t, current.CloudOrder.Id, original.PreviousCloudOrder.Id)
			require.Equal(t, seats, original.PendingSeat)
			if seats > current.Seat {
				paid := paidSubscription(t, seats, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
				applied := CloudBillingState(original, paid)
				require.NotNil(t, applied)
				require.Equal(t, seats, applied.Seat)
				require.Empty(t, applied.PendingSeat)
				require.Nil(t, applied.PreviousCloudOrder)
				require.Nil(t, CloudBillingState(applied, sub), "old cycle cannot overwrite the paid edit")
			}
		}
		overlap := paidSubscription(t, 12, startSec-1, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		require.Nil(t, CloudBillingState(current, overlap))
	})

	t.Run("a reversed cancellation preserves a scheduled reduction", func(t *testing.T) {
		order := proto.CloneOf(renewed)
		order.PendingSeat, order.CloudOrder, order.PreviousCloudOrder = 11, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, order.CloudOrder
		reduction := paidSubscription(t, 11, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		reduction.Metadata[stripeplugin.CloudOrderKey] = "edit"
		reduction.LatestInvoice = sub.LatestInvoice
		reduction.CancelAtPeriodEnd = true
		scheduled := CloudBillingState(order, reduction)
		require.NotNil(t, scheduled)
		require.True(t, scheduled.CloudCancelAtPeriodEnd)
		reduction.CancelAtPeriodEnd = false
		restored := CloudBillingState(scheduled, reduction)
		require.NotNil(t, restored)
		require.False(t, restored.CloudCancelAtPeriodEnd)
		require.Equal(t, int32(12), restored.Seat)
		require.Equal(t, int32(11), restored.PendingSeat)
		require.Equal(t, endSec, restored.CloudOrder.EffectiveTime.GetSeconds())
		require.Nil(t, CloudBillingState(order, sub))
	})

	t.Run("resuming collection keeps an unapplied edit retryable", func(t *testing.T) {
		for _, seats := range []int32{11, 14} {
			order := proto.CloneOf(renewed)
			order.PendingSeat, order.CloudOrder, order.PreviousCloudOrder = seats, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, order.CloudOrder
			live := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
			live.PauseCollection = &stripego.SubscriptionPauseCollection{}
			paused := CloudBillingState(order, live)
			require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Status)
			live.PauseCollection = nil
			resumed := CloudBillingState(paused, live)
			require.NotNil(t, resumed)
			require.True(t, proto.Equal(order, resumed), "restore 12 paid seats and preserve the order for %d", seats)
			model, err := pricing.NewPriceModel(order.Plan, order.Interval, seats)
			require.NoError(t, err)
			retry, err := stripeplugin.PrepareCloudSeatUpdate("cloud", resumed, model, live)
			require.NoError(t, err)
			require.NotNil(t, retry)

			live.LatestInvoice.Status = stripego.InvoiceStatusOpen
			require.Nil(t, CloudBillingState(paused, live))
			live.LatestInvoice.Status = stripego.InvoiceStatusPaid
			live.LatestInvoice.Parent.SubscriptionDetails.Metadata = maps.Clone(live.Metadata)
			live.LatestInvoice.Parent.SubscriptionDetails.Metadata[stripeplugin.CloudOrderKey] = "stale"
			require.Nil(t, CloudBillingState(paused, live))
		}
	})

	t.Run("resuming collection restores the paid term before a scheduled reduction", func(t *testing.T) {
		order := proto.CloneOf(renewed)
		order.PendingSeat, order.CloudOrder, order.PreviousCloudOrder = 11, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, order.CloudOrder
		reduction := paidSubscription(t, 11, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		reduction.Metadata[stripeplugin.CloudOrderKey] = "edit"
		reduction.LatestInvoice = sub.LatestInvoice
		scheduled := CloudBillingState(order, reduction)
		require.NotNil(t, scheduled)
		reduction.PauseCollection = &stripego.SubscriptionPauseCollection{}
		paused := CloudBillingState(scheduled, reduction)
		require.Equal(t, storepb.SubscriptionPayload_PAUSED, paused.Status)
		reduction.PauseCollection = nil
		resumed := CloudBillingState(paused, reduction)
		require.True(t, proto.Equal(scheduled, resumed))

		reduction.LatestInvoice = paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle).LatestInvoice
		reduction.LatestInvoice.Status = stripego.InvoiceStatusOpen
		require.Nil(t, CloudBillingState(paused, reduction))
		reduction.LatestInvoice.Status = stripego.InvoiceStatusPaid
		reduction.LatestInvoice.Parent.SubscriptionDetails.Metadata[stripeplugin.CloudOrderKey] = "stale"
		require.Nil(t, CloudBillingState(paused, reduction))
	})

	t.Run("paid edit arrives before the renewal receipt", func(t *testing.T) {
		order := proto.CloneOf(current)
		order.PendingSeat, order.PreviousCloudOrder, order.CloudOrder = 14, order.CloudOrder, &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}
		edit := paidSubscription(t, 14, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionUpdate)
		require.Nil(t, cloudEventState(order, edit, edit.LatestInvoice), "proration alone does not prove the base term")
		wrong := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		wrong.LatestInvoice.Lines.Data[0].Quantity++
		require.Nil(t, cloudEventState(order, edit, wrong.LatestInvoice))

		updated := cloudEventState(order, edit, sub.LatestInvoice)
		require.NotNil(t, updated)
		require.Equal(t, int32(14), updated.Seat)
		require.Equal(t, endSec, updated.ExpiresAt.GetSeconds())
		require.Empty(t, updated.PendingSeat)
		require.Nil(t, cloudEventState(updated, edit, sub.LatestInvoice))
		edit.LatestInvoice.Status = stripego.InvoiceStatusOpen
		renewed := cloudEventState(order, edit, sub.LatestInvoice)
		require.NotNil(t, renewed)
		require.Equal(t, int32(12), renewed.Seat)
		require.Equal(t, int32(14), renewed.PendingSeat)
	})

	t.Run("paid renewal after cancellation reversal", func(t *testing.T) {
		cancel := proto.CloneOf(current)
		cancel.CloudCancelAtPeriodEnd = true
		wrongOrder := paidSubscription(t, 12, startSec, endSec, stripego.InvoiceBillingReasonSubscriptionCycle)
		wrongOrder.Metadata[stripeplugin.CloudOrderKey] = "other"
		require.Nil(t, CloudBillingState(cancel, wrongOrder))
		restored := CloudBillingState(cancel, sub)
		require.NotNil(t, restored)
		require.False(t, restored.CloudCancelAtPeriodEnd)
		require.Equal(t, int32(12), restored.Seat)
		require.Equal(t, endSec, restored.ExpiresAt.Seconds)
	})
}

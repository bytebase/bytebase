package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/api/stripe"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudSeatPurchase(t *testing.T) {
	t.Run("free workspace", func(t *testing.T) { checkCloudSeatPurchase(t, false) })
	t.Run("after canceled Team", func(t *testing.T) { checkCloudSeatPurchase(t, true) })
}

func checkCloudSeatPurchase(t *testing.T, canceledTeam bool) {
	const workspace = "cloud"
	requireRejection := func(err error, code connect.Code, reason string) {
		t.Helper()
		var rpcErr *connect.Error
		require.ErrorAs(t, err, &rpcErr)
		require.Equal(t, code, rpcErr.Code())
		require.Len(t, rpcErr.Details(), 1)
		detail, detailErr := rpcErr.Details()[0].Value()
		require.NoError(t, detailErr)
		require.True(t, proto.Equal(&errdetails.ErrorInfo{Domain: "bytebase.com", Reason: reason}, detail))
	}
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := context.WithValue(createWorkspace(t, workspace), common.UserContextKey, &store.UserMessage{Email: "buyer@example.com"})
	if canceledTeam {
		_, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED, StripeSubscriptionId: "sub_old",
		})
		require.NoError(t, err)
	}

	var mu sync.Mutex
	var key, orderID, sessionID, status string
	var cancelAtEnd bool
	var failPreflight bool
	liveStatus := stripego.SubscriptionStatusActive
	var pauseCollection *stripego.SubscriptionPauseCollection
	quantity := int64(3)
	var purchases, expirations int
	end := time.Now().AddDate(0, 1, 0)
	liveEnd := end
	var editKeys []string
	var reductionKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply := func(v any) { assert.NoError(t, json.NewEncoder(w).Encode(v)) }
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/checkout/sessions":
			assert.Equal(t, "5000", r.FormValue("line_items[0][price_data][unit_amount]"))
			if r.FormValue("line_items[0][quantity]") == "1000000" {
				w.WriteHeader(http.StatusBadRequest)
				reply(map[string]any{"error": map[string]string{"type": "invalid_request_error", "param": "line_items[0][quantity]"}})
				return
			}
			purchases++
			assert.Equal(t, min(purchases-1, 2), expirations)
			assert.NotEqual(t, key, r.Header.Get("Idempotency-Key"))
			key = r.Header.Get("Idempotency-Key")
			assert.Equal(t, key, r.FormValue("subscription_data[metadata][cloud_checkout_id]"))
			orderID = r.FormValue("subscription_data[metadata][cloud_order_id]")
			assert.Equal(t, key, orderID)
			sessionID = fmt.Sprintf("cs_%d", purchases)
			status = "open"
			reply(stripego.CheckoutSession{ID: sessionID, URL: "https://example.com/" + sessionID})
		case "GET /v1/checkout/sessions/" + sessionID:
			reply(stripego.CheckoutSession{
				ID: sessionID, URL: "https://example.com/" + sessionID, Status: stripego.CheckoutSessionStatus(status),
				Metadata: map[string]string{"workspace": workspace, "cloud_checkout_id": key},
			})
		case "POST /v1/checkout/sessions/" + sessionID + "/expire":
			expirations++
			status = "expired"
			reply(stripego.CheckoutSession{ID: sessionID, Status: stripego.CheckoutSessionStatusExpired})
		case "GET /v1/subscriptions/sub_test":
			if failPreflight && r.URL.RawQuery != "" {
				w.WriteHeader(http.StatusServiceUnavailable)
				reply(map[string]any{"error": map[string]string{"type": "api_error"}})
				return
			}
			reply(stripego.Subscription{
				ID: "sub_test", Customer: &stripego.Customer{ID: "cus_test"},
				CancelAtPeriodEnd: cancelAtEnd,
				Status:            liveStatus, PauseCollection: pauseCollection, CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
				Metadata: map[string]string{
					"workspace": workspace, "plan": "CLOUD", "source": "bytebase", "cloud_checkout_id": key,
					"interval": "MONTH", "user_count": fmt.Sprint(10 + quantity), "instance_count": "10", "cloud_order_id": orderID,
				},
				LatestInvoice: &stripego.Invoice{ID: "in_paid", Status: stripego.InvoiceStatusPaid},
				Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{
					ID: "si_test", CurrentPeriodEnd: liveEnd.Unix(), Quantity: quantity,
					Price: &stripego.Price{ID: "price_test", Currency: stripego.CurrencyUSD, UnitAmount: 5000,
						Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
				}}},
			})
		case "POST /v1/subscriptions/sub_test":
			if r.FormValue("items[0][quantity]") == "1000000" {
				w.WriteHeader(http.StatusBadRequest)
				reply(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": "amount_too_large"}})
				return
			}
			if r.FormValue("cancel_at_period_end") == "true" {
				if r.FormValue("cancellation_details[feedback]") == "invalid" {
					w.WriteHeader(http.StatusBadRequest)
					reply(map[string]any{"error": map[string]string{"type": "invalid_request_error"}})
					return
				}
				cancelAtEnd = true
				reply(stripego.Subscription{ID: "sub_test", CancelAtPeriodEnd: true})
				return
			}
			if r.FormValue("items[0][quantity]") == "2" {
				assert.Equal(t, "none", r.FormValue("proration_behavior"))
				if reductionKey == "" {
					reductionKey = r.Header.Get("Idempotency-Key")
					w.WriteHeader(http.StatusServiceUnavailable)
					reply(map[string]any{"error": map[string]string{"type": "api_error"}})
					return
				}
				assert.Equal(t, reductionKey, r.Header.Get("Idempotency-Key"))
				orderID = r.FormValue("metadata[cloud_order_id]")
				quantity = 2
				reply(stripego.Subscription{ID: "sub_test"})
				return
			}
			assert.Equal(t, "always_invoice", r.FormValue("proration_behavior"))
			editKeys = append(editKeys, r.Header.Get("Idempotency-Key"))
			if len(editKeys) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				reply(map[string]any{"error": map[string]string{"type": "api_error"}})
				return
			}
			w.WriteHeader(http.StatusPaymentRequired)
			reply(map[string]any{"error": map[string]string{"type": "card_error", "code": "card_declined"}})
		case "GET /v1/invoices":
			reply(stripego.InvoiceList{})
		case "POST /v1/invoices/create_preview":
			reply(stripego.Invoice{Total: 15000})
		case "POST /v1/billing_portal/sessions":
			reply(map[string]string{"url": "https://example.com/invoices"})
		default:
			t.Errorf("unexpected Stripe request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	backend := stripego.GetBackend(stripego.APIBackend)
	defer stripego.SetBackend(stripego.APIBackend, backend)
	stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{
		URL: &server.URL, MaxNetworkRetries: stripego.Int64(0),
	}))

	purchase := func(seats int32) (*connect.Response[v1pb.PurchaseResponse], error) {
		return s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: seats,
		}))
	}
	checkSeats := func(total, pending int32) *v1pb.PaymentInfo {
		t.Helper()
		current, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_CLOUD, current.Msg.Plan)
		require.Equal(t, total, current.Msg.Entitlements.MaximumSeatCount)
		requireSeatGuardLimit(ctx, t, s, int(total))
		require.Equal(t, int32(10), current.Msg.Entitlements.MaximumInstanceCount)
		require.Contains(t, current.Msg.Entitlements.Features, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW)
		require.Empty(t, current.Msg.Etag)
		billing, err := s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
		require.NoError(t, err)
		require.NotEmpty(t, billing.Msg.Etag)
		require.Equal(t, total, billing.Msg.Seats)
		require.Equal(t, pending, billing.Msg.PendingSeats)
		return billing.Msg
	}
	before, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	for _, credentials := range [][2]string{{"", ""}, {"api", ""}, {"", "webhook"}} {
		s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = credentials[0], credentials[1]
		_, err := purchase(12)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		after, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, before, after, "disabled checkout must not reserve a billing record")
	}
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	_, err = purchase(1000010)
	requireRejection(err, connect.CodeInvalidArgument, "CLOUD_SEAT_COUNT_REJECTED")
	first, err := purchase(12)
	require.NoError(t, err)
	require.Equal(t, "cs_1", first.Msg.SessionId)
	retry, err := purchase(12)
	require.NoError(t, err)
	require.Equal(t, first.Msg.PaymentUrl, retry.Msg.PaymentUrl)
	other := context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "other@example.com"})
	changedBuyer, err := s.CreatePurchase(other, connect.NewRequest(&v1pb.CreatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 12,
	}))
	require.NoError(t, err)
	require.NotEqual(t, first.Msg.SessionId, changedBuyer.Msg.SessionId)
	replacement, err := purchase(13)
	require.NoError(t, err)
	require.Equal(t, "cs_3", replacement.Msg.SessionId)
	mu.Lock()
	status = "complete"
	mu.Unlock()
	verified, err := s.VerifyCheckoutSession(ctx, connect.NewRequest(&v1pb.VerifyCheckoutSessionRequest{SessionId: replacement.Msg.SessionId}))
	require.NoError(t, err)
	require.Equal(t, "complete", verified.Msg.Status)
	_, err = purchase(14)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, v1pb.PaymentInfo_CHECKOUT_PENDING, checkSeats(10, 13).Status)

	// Simulate the committed webhook write; the webhook suite verifies payment evidence.
	row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	payload := row.Payload
	require.Equal(t, "users/buyer@example.com", payload.CloudOrder.Buyer)
	require.Equal(t, int64(5000), payload.CloudSeatPrice)
	require.True(t, payload.CloudOrder.CreateTime.IsValid())
	require.Equal(t, payload.CloudCheckoutId, payload.GetCloudOrder().GetId())
	payload.Status = storepb.SubscriptionPayload_ACTIVE
	payload.StripeSubscriptionId, payload.StripeCustomerId = "sub_test", "cus_test"
	payload.StripeCheckoutSessionId = ""
	payload.ExpiresAt = timestamppb.New(end)
	t.Run("renewal without a follow-up webhook", func(t *testing.T) {
		defer func() {
			mu.Lock()
			liveStatus = stripego.SubscriptionStatusActive
			mu.Unlock()
		}()
		renewal := proto.CloneOf(payload)
		for _, tc := range []struct {
			status      stripego.SubscriptionStatus
			sinceExpiry time.Duration
			wantStatus  v1pb.PaymentInfo_Status
			wantSeats   int32
		}{
			{stripego.SubscriptionStatusPastDue, 23 * time.Hour, v1pb.PaymentInfo_ACTIVE, 13},
			{stripego.SubscriptionStatusPastDue, 25 * time.Hour, v1pb.PaymentInfo_PAUSED, 10},
			{stripego.SubscriptionStatusUnpaid, 25 * time.Hour, v1pb.PaymentInfo_PAUSED, 10},
			{stripego.SubscriptionStatusActive, 25 * time.Hour, v1pb.PaymentInfo_ACTIVE, 10},
		} {
			mu.Lock()
			liveStatus = tc.status
			mu.Unlock()
			renewal.ExpiresAt = timestamppb.New(time.Now().Add(-tc.sinceExpiry))
			_, err := s.store.UpsertSubscription(ctx, workspace, renewal)
			require.NoError(t, err)
			info, err := s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
			require.NoError(t, err)
			assert.Equal(t, tc.wantStatus, info.Msg.Status, tc)
			assert.Equal(t, tc.wantSeats, info.Msg.Seats, tc)
			assert.Equal(t, tc.wantStatus == v1pb.PaymentInfo_ACTIVE, info.Msg.RenewalPending, tc)
		}
	})
	t.Run("cancel during collection pause", func(t *testing.T) {
		defer func() {
			mu.Lock()
			pauseCollection, cancelAtEnd, liveEnd = nil, false, end
			mu.Unlock()
		}()
		paused := proto.CloneOf(payload)
		paused.Status = storepb.SubscriptionPayload_PAUSED
		_, err := s.store.UpsertSubscription(ctx, workspace, paused)
		require.NoError(t, err)
		current, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		req := connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "unused", Etag: current.Etag})
		_, err = s.CancelPurchase(ctx, req)
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "collection has resumed")
		mu.Lock()
		pauseCollection = &stripego.SubscriptionPauseCollection{}
		liveEnd = end.AddDate(0, 1, 0)
		mu.Unlock()
		_, err = s.CancelPurchase(ctx, req)
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "the term has changed")
		mu.Lock()
		liveEnd = end
		mu.Unlock()
		_, err = s.CancelPurchase(ctx, req)
		require.NoError(t, err)
		scheduled, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		require.True(t, scheduled.Payload.CloudCancelAtPeriodEnd)
		require.Equal(t, storepb.SubscriptionPayload_PAUSED, scheduled.Payload.Status)
	})
	_, err = s.store.UpsertSubscription(ctx, workspace, payload)
	require.NoError(t, err)
	confirmed := checkSeats(13, 0)
	require.Equal(t, v1pb.PaymentInfo_ACTIVE, confirmed.Status)
	require.False(t, confirmed.RenewalPending)
	etag := confirmed.Etag
	mu.Lock()
	failPreflight = true
	mu.Unlock()
	for _, seats := range []int32{14, 12} {
		_, err := s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: seats, Etag: etag,
		}))
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		require.Equal(t, etag, checkSeats(13, 0).Etag, "a failed lookup cannot reserve an order")
	}
	mu.Lock()
	failPreflight = false
	mu.Unlock()
	_, err = purchase(14)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	edit := func(etag string) connect.Code {
		_, err := s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 14, Etag: etag,
		}))
		return connect.CodeOf(err)
	}
	require.Equal(t, connect.CodeAborted, edit("stale"))
	s.profile.StripeWebhookSecret = ""
	require.Equal(t, connect.CodeFailedPrecondition, edit(etag))
	s.profile.StripeWebhookSecret = "webhook"
	require.Equal(t, etag, checkSeats(13, 0).Etag)
	require.Equal(t, connect.CodeUnavailable, edit(etag))
	uncertain := checkSeats(13, 14)
	require.NotEqual(t, etag, uncertain.Etag)
	mu.Lock()
	failPreflight = true
	mu.Unlock()
	require.Equal(t, connect.CodeUnavailable, edit(uncertain.Etag))
	require.Equal(t, uncertain.Etag, checkSeats(13, 14).Etag, "failed retry must retain an uncertain POST")
	mu.Lock()
	failPreflight = false
	mu.Unlock()
	require.Equal(t, connect.CodeAborted, edit(etag))
	// A different manager must be able to finish the same uncertain order
	// without replacing its original buyer or charging a second time.
	_, err = s.UpdatePurchase(other, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 15, Etag: uncertain.Etag,
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	_, err = s.UpdatePurchase(other, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 14, Etag: uncertain.Etag,
	}))
	requireRejection(err, connect.CodeFailedPrecondition, "CLOUD_PAYMENT_DECLINED")
	refreshed := checkSeats(13, 0).Etag
	require.NotEqual(t, etag, refreshed)
	require.Equal(t, connect.CodeAborted, edit(etag))
	require.Equal(t, connect.CodeFailedPrecondition, edit(refreshed))
	mu.Lock()
	keys := append([]string(nil), editKeys...)
	mu.Unlock()
	require.Len(t, keys, 3)
	require.NotEmpty(t, keys[0])
	require.Equal(t, keys[0], keys[1], "uncertain retries must not charge twice")
	require.NotEqual(t, keys[1], keys[2], "a confirmed decline must not be replayed after refresh")
	payment, err := s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
	require.NoError(t, err)
	require.Equal(t, "https://example.com/invoices", payment.Msg.InvoiceUrl)
	cancel := func(etag string) error {
		_, err := s.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "unused", Etag: etag}))
		return err
	}
	require.Equal(t, connect.CodeAborted, connect.CodeOf(cancel("")))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(cancel(etag)))
	mu.Lock()
	liveEnd = end.AddDate(0, 1, 0)
	mu.Unlock()
	require.Equal(t, connect.CodeAborted, connect.CodeOf(cancel(payment.Msg.Etag)))
	mu.Lock()
	liveEnd = end
	mu.Unlock()
	_, err = s.UpdatePurchase(other, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 1000010, Etag: payment.Msg.Etag,
	}))
	requireRejection(err, connect.CodeInvalidArgument, "CLOUD_SEAT_COUNT_REJECTED")
	afterRejection := checkSeats(13, 0)
	preserved, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, payload.CloudOrder.Buyer, preserved.Payload.CloudOrder.Buyer)
	require.Equal(t, payload.CloudOrder.CreateTime.AsTime(), preserved.Payload.CloudOrder.CreateTime.AsTime())
	reduction := &v1pb.UpdatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 12, Etag: afterRejection.Etag,
	}
	_, err = s.UpdatePurchase(ctx, connect.NewRequest(reduction))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	pending := checkSeats(13, 12)
	require.Nil(t, pending.EffectiveTime)
	reduction.Etag = pending.Etag
	_, err = s.UpdatePurchase(ctx, connect.NewRequest(reduction))
	require.NoError(t, err)
	reduced := checkSeats(13, 12)
	require.Equal(t, end.Unix(), reduced.EffectiveTime.GetSeconds())
	_, err = s.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "invalid", Etag: reduced.Etag}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	reduced = checkSeats(13, 12)
	require.False(t, reduced.CancelAtPeriodEnd)
	require.NoError(t, cancel(reduced.Etag))
	scheduled := checkSeats(13, 10)
	require.True(t, scheduled.CancelAtPeriodEnd)
	require.Equal(t, end.Unix(), scheduled.EffectiveTime.GetSeconds())
	row, err = s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.True(t, row.Payload.CloudCancelAtPeriodEnd)
	require.Equal(t, int32(12), row.Payload.PendingSeat, "reversing cancellation must restore the agreed reduction")
	require.Equal(t, connect.CodeAborted, edit(scheduled.Etag))
	_, err = purchase(11)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	row, err = s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	row.Payload.Status = storepb.SubscriptionPayload_CANCELED
	row.Payload.CloudCancelAtPeriodEnd = false
	row.Payload.PendingSeat = 0
	require.NoError(t, saveCloudBilling(ctx, s.store, workspace, row, row.Payload))
	require.Equal(t, v1pb.PaymentInfo_CANCELED, checkSeats(10, 0).Status)
	again, err := purchase(11)
	require.NoError(t, err)
	require.Equal(t, "cs_4", again.Msg.SessionId)
	require.Equal(t, v1pb.PaymentInfo_CHECKOUT_PENDING, checkSeats(10, 11).Status)
	mu.Lock()
	status = "expired"
	mu.Unlock()
	require.Equal(t, v1pb.PaymentInfo_CANCELED, checkSeats(10, 0).Status)
	reopened, err := purchase(11)
	require.NoError(t, err)
	require.Equal(t, "cs_5", reopened.Msg.SessionId)
}

func TestCloudSeatIncreaseRetry(t *testing.T) {
	const workspace = "retry-increase"
	s, createWorkspace := newTestSubscriptionService(t, true)
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	ctx := context.WithValue(createWorkspace(t, workspace), common.UserContextKey, &store.UserMessage{Email: "buyer@example.com"})
	now := time.Now().UTC().Truncate(time.Second)
	start, end := now.Add(-15*24*time.Hour), now.Add(15*24*time.Hour)
	_, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, Interval: storepb.SubscriptionPayload_MONTH,
		Seat: 12, PendingSeat: 14, InstanceCount: 10, StartedAt: timestamppb.New(start), ExpiresAt: timestamppb.New(end),
		StripeSubscriptionId: "sub_test", StripeCustomerId: "cus_test", CloudCheckoutId: "checkout", CloudSeatPrice: 5000,
		CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "edit"}, PreviousCloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout"},
	})
	require.NoError(t, err)
	row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	model, err := pricing.NewPriceModel(row.Payload.Plan, row.Payload.Interval, row.Payload.PendingSeat)
	require.NoError(t, err)
	metadata := stripeplugin.GetMetadata(workspace, model)
	metadata[stripeplugin.CloudCheckoutKey], metadata[stripeplugin.CloudOrderKey] = "checkout", "edit"
	customer := &stripego.Customer{ID: "cus_test"}
	item := &stripego.SubscriptionItem{
		ID: "si_test", CurrentPeriodStart: start.Unix(), CurrentPeriodEnd: end.Unix(), Quantity: 4,
		Price: &stripego.Price{ID: "price_test", Currency: stripego.CurrencyUSD, UnitAmount: 5000,
			Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
	}
	period := &stripego.Period{Start: now.Unix(), End: end.Unix()}
	line := &stripego.InvoiceLineItem{
		Amount: 10000, Quantity: item.Quantity, Period: period,
		Pricing: &stripego.InvoiceLineItemPricing{PriceDetails: &stripego.InvoiceLineItemPricingPriceDetails{Price: item.Price}},
		Parent: &stripego.InvoiceLineItemParent{SubscriptionItemDetails: &stripego.InvoiceLineItemParentSubscriptionItemDetails{
			Subscription: "sub_test", SubscriptionItem: item.ID, Proration: true,
		}},
	}
	var paid atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method, "a retry must never charge again")
		assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
		inv := &stripego.Invoice{
			ID: "in_edit", Customer: customer, Currency: stripego.CurrencyUSD, BillingReason: stripego.InvoiceBillingReasonSubscriptionUpdate,
			Status: stripego.InvoiceStatusOpen, Total: 5000, AmountDue: 5000, AmountRemaining: 5000,
			Parent: &stripego.InvoiceParent{SubscriptionDetails: &stripego.InvoiceParentSubscriptionDetails{
				Subscription: &stripego.Subscription{ID: "sub_test"}, Metadata: metadata,
			}},
			Lines: &stripego.InvoiceLineItemList{Data: []*stripego.InvoiceLineItem{{Amount: -5000, Period: period}, line}},
		}
		if paid.Load() {
			inv.Status, inv.AmountPaid, inv.AmountRemaining = stripego.InvoiceStatusPaid, 5000, 0
		}
		assert.NoError(t, json.NewEncoder(w).Encode(&stripego.Subscription{
			ID: "sub_test", Customer: customer, Metadata: metadata, LatestInvoice: inv,
			Status: stripego.SubscriptionStatusActive, CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
			Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{item}},
		}))
	}))
	defer server.Close()
	backend := stripego.GetBackend(stripego.APIBackend)
	defer stripego.SetBackend(stripego.APIBackend, backend)
	stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{URL: &server.URL}))
	retry := func() error {
		_, err := s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 14, Etag: row.Etag,
		}))
		return err
	}
	require.Equal(t, connect.CodeAborted, connect.CodeOf(retry()))
	requireSeatGuardLimit(ctx, t, s, 12)
	paid.Store(true)
	require.NoError(t, retry())
	requireSeatGuardLimit(ctx, t, s, 14)
	confirmed, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Zero(t, confirmed.Payload.PendingSeat)
	require.Nil(t, confirmed.Payload.PreviousCloudOrder)
	require.Equal(t, "edit", confirmed.Payload.GetCloudOrder().GetId())
	require.Equal(t, connect.CodeAborted, connect.CodeOf(retry()))
}

func TestDeclinedEditRacingCloudRenewal(t *testing.T) {
	const workspace = "cloud"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	db := s.store.GetDB()
	_, err := db.ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = $1`, workspace)
	require.NoError(t, err)
	order := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		Seat: 12, PendingSeat: 14, ExpiresAt: timestamppb.Now(),
		CloudOrder:         &storepb.SubscriptionPayload_CloudOrder{Id: "edit"},
		PreviousCloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "original"},
	}
	_, err = s.store.UpsertSubscription(ctx, workspace, order)
	require.NoError(t, err)
	renewal, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer renewal.Rollback()
	var renewalPID int
	require.NoError(t, renewal.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM workspace WHERE resource_id = $1 FOR UPDATE`, workspace).Scan(&renewalPID))
	done := make(chan error, 1)
	go func() { done <- s.finishCloudSeatEdit(ctx, workspace, order, true) }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, renewalPID).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	end := time.Now().UTC().Truncate(time.Second).AddDate(0, 1, 0)
	_, err = renewal.ExecContext(ctx, `UPDATE subscription SET
		payload = jsonb_set(payload, '{expiresAt}', to_jsonb($1::text)), updated_at = clock_timestamp()
		WHERE workspace = $2`, end.Format(time.RFC3339), workspace)
	require.NoError(t, err)
	require.NoError(t, renewal.Commit())
	require.NoError(t, <-done)
	current, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, end, current.Payload.ExpiresAt.AsTime())
	require.Equal(t, "original", current.Payload.CloudOrder.Id)
	require.Empty(t, current.Payload.PendingSeat)
}

func TestLegacyCloudTeamRenewal(t *testing.T) {
	const workspace = "legacy-team"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	deliver := legacyTeamWebhook(ctx, t, s)
	invoicePaid := func(start, end time.Time, seats, instances string) {
		t.Helper()
		deliver(stripego.EventTypeInvoicePaid, "sub_test", start, end, seats, instances)
	}

	now := time.Now().UTC().Truncate(time.Second)
	invoicePaid(now.AddDate(0, -1, 0), now, "8", "10")
	before, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, before.Msg.Plan)
	require.Equal(t, int32(8), before.Msg.Seats)

	end := now.AddDate(0, 1, 0)
	invoicePaid(now, end, "12", "15")
	after, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, after.Msg.Plan)
	require.Equal(t, end.Add(24*time.Hour), after.Msg.ExpiresTime.AsTime())
	require.Equal(t, int32(12), after.Msg.Entitlements.MaximumSeatCount)
	require.Equal(t, int32(15), after.Msg.Entitlements.MaximumInstanceCount)
	require.Equal(t, int32(15), after.Msg.Entitlements.MaximumActiveInstanceCount)
	_, err = s.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "unused", Etag: "stale-cloud-order"}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	billing, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, billing.Payload.Status)
	require.Equal(t, end, billing.Payload.ExpiresAt.AsTime())
}

func TestDelayedTeamCancellation(t *testing.T) {
	const workspace = "team-race"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	deliver := legacyTeamWebhook(ctx, t, s)
	now := time.Now().UTC().Truncate(time.Second)
	end := now.AddDate(0, 1, 0)
	deliver(stripego.EventTypeInvoicePaid, "sub_old", now, end, "8", "10")

	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	mockTeamReplacement(t, workspace, end, "10", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		assert.NoError(t, json.NewEncoder(w).Encode(&stripego.Customer{ID: "cus_test", Email: "billing@example.com"}))
	})
	// The old cancellation needs a customer lookup. The replacement is
	// already paid by the time that lookup finishes.
	delayed := legacyTeamWebhookForCustomer(ctx, t, s, &stripego.Customer{ID: "cus_test"}, http.StatusOK)
	go func() {
		defer close(done)
		delayed(stripego.EventTypeCustomerSubscriptionDeleted, "sub_old", now, end, "8", "10")
	}()
	func() {
		defer close(release)
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("customer lookup did not start")
		}
		deliver(stripego.EventTypeCustomerSubscriptionCreated, "sub_new", now, end, "12", "10")
		deliver(stripego.EventTypeInvoicePaid, "sub_new", now, end, "12", "10")
	}()
	<-done
	row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, "sub_new", row.Payload.StripeSubscriptionId)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, row.Payload.Status)
	sub, err := s.licenseService.LoadSubscriptionFromDB(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, sub.GetPlan())
	require.Equal(t, int32(12), sub.GetSeats())
}

func TestCanceledTeamCannotBeReactivatedByDelayedEvents(t *testing.T) {
	const workspace = "canceled-team"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	deliver := legacyTeamWebhook(ctx, t, s)
	now := time.Now().UTC().Truncate(time.Second)
	end := now.AddDate(0, 1, 0)
	deliver(stripego.EventTypeInvoicePaid, "sub_old", now, end, "8", "10")
	deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_old", now, end, "8", "10")
	for _, event := range []stripego.EventType{
		stripego.EventTypeCustomerSubscriptionUpdated, stripego.EventTypeCustomerSubscriptionResumed, stripego.EventTypeInvoicePaid,
	} {
		deliver(event, "sub_old", now, end, "8", "10")
		row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, storepb.SubscriptionPayload_CANCELED, row.Payload.Status)
		setting, err := s.store.GetSystemSetting(ctx, workspace)
		require.NoError(t, err)
		require.Empty(t, setting.License)
	}
}

func TestTeamReplacementBeforeCreationEvent(t *testing.T) {
	for _, kind := range []stripego.EventType{stripego.EventTypeCustomerSubscriptionUpdated, stripego.EventTypeCustomerSubscriptionResumed} {
		t.Run(string(kind), func(t *testing.T) {
			const workspace = "team-replacement"
			s, createWorkspace := newTestSubscriptionService(t, true)
			ctx := createWorkspace(t, workspace)
			deliver := legacyTeamWebhook(ctx, t, s)
			now := time.Now().UTC().Truncate(time.Second)
			end := now.AddDate(0, 1, 0)
			mockTeamReplacement(t, workspace, end, "10", nil)
			deliver(stripego.EventTypeInvoicePaid, "sub_old", now, end, "8", "10")
			deliver(kind, "sub_new", now, end, "12", "10")
			deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_old", now, end, "8", "10")
			row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
			require.NoError(t, err)
			require.Equal(t, "sub_new", row.Payload.StripeSubscriptionId)
			sub, err := s.licenseService.LoadSubscriptionFromDB(ctx, workspace)
			require.NoError(t, err)
			require.Equal(t, v1pb.PlanType_TEAM, sub.GetPlan())
			require.Equal(t, int32(12), sub.GetSeats())
			require.Equal(t, end.Add(24*time.Hour), sub.GetExpiresTime().AsTime())
		})
	}
}

func TestDelayedActiveTeamEventsAfterReplacement(t *testing.T) {
	const workspace = "team-replacement"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	deliver := legacyTeamWebhook(ctx, t, s)
	now := time.Now().UTC().Truncate(time.Second)
	end := now.AddDate(0, 1, 0)
	oldEnd := end.AddDate(0, 0, -1)
	mockTeamReplacement(t, workspace, end, "15", nil)
	deliver(stripego.EventTypeInvoicePaid, "sub_old", now, oldEnd, "8", "10")
	deliver(stripego.EventTypeCustomerSubscriptionCreated, "sub_new", now, end, "12", "15")
	deliver(stripego.EventTypeInvoicePaid, "sub_new", now, end, "12", "15")
	paid, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, "sub_new", paid.Payload.StripeSubscriptionId)
	for _, kind := range []stripego.EventType{
		stripego.EventTypeCustomerSubscriptionCreated, stripego.EventTypeCustomerSubscriptionUpdated, stripego.EventTypeCustomerSubscriptionResumed,
	} {
		deliver(kind, "sub_old", now, oldEnd, "8", "10")
		row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, paid.UpdatedAt, row.UpdatedAt, kind)
		sub, err := s.licenseService.LoadSubscriptionFromDB(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, int32(12), sub.GetSeats(), kind)
		require.Equal(t, int32(15), sub.GetInstances(), kind)
		require.Equal(t, end.Add(24*time.Hour), sub.GetExpiresTime().AsTime(), kind)
	}
}

func TestLegacyTeamReplacement(t *testing.T) {
	const workspace = "legacy-team"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	_, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE,
		StripeSubscriptionId: "sub_old", StripeCustomerId: "cus_test", Seat: 8, InstanceCount: 10,
	})
	require.NoError(t, err)
	deliver := legacyTeamWebhook(ctx, t, s)
	now := time.Now().UTC().Truncate(time.Second)
	end := now.AddDate(0, 1, 0)
	mockTeamReplacement(t, workspace, end, "15", nil)
	billing := func() *store.SubscriptionMessage {
		t.Helper()
		row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		require.NotNil(t, row)
		return row
	}
	subscription := func() *v1pb.Subscription {
		t.Helper()
		res, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		return res.Msg
	}

	// A legacy plan change cancels one Stripe subscription before creating another.
	deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_old", now, end, "8", "10")
	canceled := billing()
	require.Equal(t, storepb.SubscriptionPayload_CANCELED, canceled.Payload.Status)
	require.Equal(t, v1pb.PlanType_CLOUD, subscription().Plan)
	_, err = s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	for _, event := range []stripego.EventType{stripego.EventTypeCustomerSubscriptionCreated, stripego.EventTypeInvoicePaid} {
		deliver(event, "sub_old", now, end, "8", "10")
		require.Equal(t, canceled.UpdatedAt, billing().UpdatedAt)
	}

	deliver(stripego.EventTypeCustomerSubscriptionCreated, "sub_new", now, end, "12", "15")
	require.Equal(t, "sub_new", billing().Payload.StripeSubscriptionId)
	require.Equal(t, int32(12), subscription().Seats)
	deliver(stripego.EventTypeInvoicePaid, "sub_new", now, end, "12", "15")
	require.Equal(t, now, billing().Payload.StartedAt.AsTime())
	paid := subscription()
	require.Equal(t, v1pb.PlanType_TEAM, paid.Plan)
	require.Equal(t, int32(12), paid.Seats)
	require.Equal(t, int32(15), paid.Instances)
	require.Equal(t, end.Add(24*time.Hour), paid.ExpiresTime.AsTime())

	deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_new", now, end, "12", "15")
	last := billing()
	deliver(stripego.EventTypeInvoicePaid, "sub_old", now, end, "8", "10")
	require.Equal(t, last.UpdatedAt, billing().UpdatedAt)
	require.Equal(t, v1pb.PlanType_CLOUD, subscription().Plan)
	reserved, err := s.store.CompareAndSwapCloudSubscription(ctx, workspace, billing(), &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", Seat: 13,
	})
	require.NoError(t, err)
	require.True(t, reserved)
	pending := billing()
	saved, err := s.store.CompareAndSwapTierSubscription(ctx, workspace, canceled, canceled.Payload, "")
	require.NoError(t, err)
	require.False(t, saved)
	require.Equal(t, pending.UpdatedAt, billing().UpdatedAt)
	for _, event := range []stripego.EventType{stripego.EventTypeCustomerSubscriptionCreated, stripego.EventTypeInvoicePaid} {
		deliver(event, "sub_late", now, end, "12", "15")
		require.Equal(t, pending.UpdatedAt, billing().UpdatedAt)
		require.Equal(t, v1pb.PlanType_CLOUD, subscription().Plan)
	}
	paidCloud := proto.CloneOf(pending.Payload)
	paidCloud.Status = storepb.SubscriptionPayload_ACTIVE
	paidCloud.StripeSubscriptionId, paidCloud.StripeCustomerId = "sub_cloud", "cus_cloud"
	paidCloud.ExpiresAt = timestamppb.New(end)
	updated, err := s.store.CompareAndSwapCloudSubscription(ctx, workspace, pending, paidCloud)
	require.NoError(t, err)
	require.True(t, updated)
	conflict := legacyTeamWebhookForCustomer(ctx, t, s, &stripego.Customer{ID: "cus_test"}, http.StatusInternalServerError)
	for _, kind := range []stripego.EventType{stripego.EventTypeCustomerSubscriptionCreated, stripego.EventTypeInvoicePaid} {
		deliver(kind, "sub_old", now, end, "8", "10")
		conflict(kind, "sub_new", now, end, "12", "15")
		require.True(t, proto.Equal(paidCloud, billing().Payload))
	}
}

func TestLegacyTeamWinsUnpaidCloudCheckout(t *testing.T) {
	for _, kind := range []stripego.EventType{stripego.EventTypeCustomerSubscriptionCreated, stripego.EventTypeInvoicePaid} {
		t.Run(string(kind), func(t *testing.T) {
			const workspace = "replacement"
			s, createWorkspace := newTestSubscriptionService(t, true)
			ctx := createWorkspace(t, workspace)
			start := time.Now().UTC().Truncate(time.Second)
			end := start.AddDate(0, 1, 0)
			var expired atomic.Bool
			mockTeamReplacement(t, workspace, end, "15", func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/checkout/sessions/cs_unpaid":
					_, _ = w.Write([]byte(`{"id":"cs_unpaid","status":"open","metadata":{"workspace":"replacement","cloud_checkout_id":"checkout"}}`))
				case "POST /v1/checkout/sessions/cs_unpaid/expire":
					expired.Store(true)
					_, _ = w.Write([]byte(`{"id":"cs_unpaid","status":"expired"}`))
				default:
					t.Errorf("unexpected Stripe request: %s", r.URL)
					http.NotFound(w, r)
				}
			})
			deliver := legacyTeamWebhook(ctx, t, s)
			deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_old", start, end, "8", "10")
			previous, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
			require.NoError(t, err)
			reserved, err := s.store.CompareAndSwapCloudSubscription(ctx, workspace, previous, &storepb.SubscriptionPayload{
				Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", StripeCheckoutSessionId: "cs_unpaid", Seat: 13,
			})
			require.NoError(t, err)
			require.True(t, reserved)
			deliver(kind, "sub_old", start, end, "8", "10")
			require.False(t, expired.Load(), "late events from the canceled tier cannot close a checkout")
			deliver(kind, "sub_new", start, end, "12", "15")
			require.True(t, expired.Load())
			current, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
			require.NoError(t, err)
			require.Equal(t, "sub_new", current.Payload.StripeSubscriptionId)
			paid, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, v1pb.PlanType_TEAM, paid.Msg.Plan)
			require.Equal(t, int32(12), paid.Msg.Seats)
			require.Equal(t, end.Add(pricing.CloudRenewalGrace), paid.Msg.ExpiresTime.AsTime())
		})
	}
}

func mockTeamReplacement(t *testing.T, workspace string, end time.Time, instances string, other http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/subscriptions/sub_late":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","code":"resource_missing"}}`))
		case "/v1/subscriptions/sub_old", "/v1/subscriptions/sub_new":
			sub := &stripego.Subscription{
				ID: "sub_new", Status: stripego.SubscriptionStatusActive,
				Customer: &stripego.Customer{ID: "cus_test", Email: "billing@example.com"},
				Metadata: teamMetadata(workspace, "12", instances),
				Items:    &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{CurrentPeriodEnd: end.Unix()}}},
			}
			if r.URL.Path == "/v1/subscriptions/sub_old" {
				sub.ID = "sub_old"
				sub.Status = stripego.SubscriptionStatusCanceled
				sub.Metadata = teamMetadata(workspace, "8", "10")
			}
			assert.NoError(t, json.NewEncoder(w).Encode(sub))
		default:
			if other != nil {
				other(w, r)
				return
			}
			t.Errorf("unexpected Stripe request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	backend := stripego.GetBackend(stripego.APIBackend)
	t.Cleanup(func() { stripego.SetBackend(stripego.APIBackend, backend) })
	stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{
		URL: &server.URL, MaxNetworkRetries: stripego.Int64(0),
	}))
}

func teamMetadata(workspace, seats, instances string) map[string]string {
	return map[string]string{
		"source": "bytebase", "workspace": workspace, "plan": "TEAM",
		"interval": "MONTH", "user_count": seats, "instance_count": instances,
	}
}

func legacyTeamWebhook(ctx context.Context, t *testing.T, s *SubscriptionService) func(stripego.EventType, string, time.Time, time.Time, string, string) {
	t.Helper()
	return legacyTeamWebhookForCustomer(ctx, t, s, &stripego.Customer{ID: "cus_test", Email: "billing@example.com"}, http.StatusOK)
}

func legacyTeamWebhookForCustomer(ctx context.Context, t *testing.T, s *SubscriptionService, customer *stripego.Customer, wantStatus int) func(stripego.EventType, string, time.Time, time.Time, string, string) {
	t.Helper()
	const secret = "test-webhook-secret"
	server := echo.New()
	stripe.NewWebhookHandler(s.store, s.licenseService, secret).RegisterRoutes(server.Group("/stripe"))
	return func(kind stripego.EventType, id string, start, end time.Time, seats, instances string) {
		t.Helper()
		metadata := teamMetadata(common.GetWorkspaceIDFromContext(ctx), seats, instances)
		var object any
		if kind == stripego.EventTypeInvoicePaid {
			object = &stripego.Invoice{
				Customer: customer,
				Parent: &stripego.InvoiceParent{SubscriptionDetails: &stripego.InvoiceParentSubscriptionDetails{
					Subscription: &stripego.Subscription{ID: id},
				}},
				Lines: &stripego.InvoiceLineItemList{Data: []*stripego.InvoiceLineItem{{
					Period: &stripego.Period{Start: start.Unix(), End: end.Unix()}, Metadata: metadata,
				}}},
			}
		} else {
			status := stripego.SubscriptionStatusActive
			if kind == stripego.EventTypeCustomerSubscriptionDeleted {
				status = stripego.SubscriptionStatusCanceled
			}
			object = &stripego.Subscription{
				ID: id, Customer: customer, Status: status, Metadata: metadata,
				Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{CurrentPeriodEnd: end.Unix()}}},
			}
		}
		raw, err := json.Marshal(object)
		require.NoError(t, err)
		event, err := json.Marshal(&stripego.Event{
			Object: "event", Type: kind, Data: &stripego.EventData{Raw: raw},
		})
		require.NoError(t, err)
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: event, Secret: secret})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/stripe/callback", bytes.NewReader(event))
		req.Header.Set("Stripe-Signature", signed.Header)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		require.Equal(t, wantStatus, rec.Code, "%s", rec.Body.String())
	}
}

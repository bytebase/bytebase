package v1

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/api/stripe"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestCloudSeatPurchase(t *testing.T) {
	const workspace = "cloud"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	_, err := s.store.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = $1`, workspace)
	require.NoError(t, err)

	var mu sync.Mutex
	var key, sessionID, status string
	var purchases, expirations int
	end := time.Now().AddDate(0, 1, 0)
	var editKeys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply := func(v any) { assert.NoError(t, json.NewEncoder(w).Encode(v)) }
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/checkout/sessions":
			if r.FormValue("line_items[0][quantity]") == "1000000" {
				w.WriteHeader(http.StatusBadRequest)
				reply(map[string]any{"error": map[string]string{"type": "invalid_request_error", "param": "line_items[0][quantity]"}})
				return
			}
			purchases++
			assert.Equal(t, min(purchases-1, 1), expirations)
			assert.NotEqual(t, key, r.Header.Get("Idempotency-Key"))
			key = r.Header.Get("Idempotency-Key")
			assert.Equal(t, key, r.FormValue("subscription_data[metadata][cloud_checkout_id]"))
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
		case "GET /v1/subscriptions/sub_test", "DELETE /v1/subscriptions/sub_test":
			if r.Method == http.MethodDelete {
				assert.Equal(t, "true", r.FormValue("prorate"))
			}
			reply(stripego.Subscription{
				ID: "sub_test", Customer: &stripego.Customer{ID: "cus_test"},
				Status: stripego.SubscriptionStatusActive, CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
				Metadata: map[string]string{
					"workspace": workspace, "plan": "CLOUD", "source": "bytebase", "cloud_checkout_id": key,
					"interval": "MONTH", "user_count": "13", "instance_count": "10",
				},
				LatestInvoice: &stripego.Invoice{ID: "in_paid", Status: stripego.InvoiceStatusPaid},
				Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{
					ID: "si_test", CurrentPeriodEnd: end.Unix(), Quantity: 3,
					Price: &stripego.Price{ID: "price_test", Currency: stripego.CurrencyUSD, UnitAmount: 5000,
						Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
				}}},
			})
		case "POST /v1/subscriptions/sub_test":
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
	checkSeats := func(total int32) string {
		t.Helper()
		current, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_CLOUD, current.Msg.Plan)
		require.Equal(t, total, current.Msg.Entitlements.MaximumSeatCount)
		require.Equal(t, int32(10), current.Msg.Entitlements.MaximumInstanceCount)
		require.Contains(t, current.Msg.Entitlements.Features, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW)
		return current.Msg.Etag
	}
	_, err = purchase(1000010)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	first, err := purchase(12)
	require.NoError(t, err)
	require.Equal(t, "cs_1", first.Msg.SessionId)
	retry, err := purchase(12)
	require.NoError(t, err)
	require.Equal(t, first.Msg.PaymentUrl, retry.Msg.PaymentUrl)
	replacement, err := purchase(13)
	require.NoError(t, err)
	require.Equal(t, "cs_2", replacement.Msg.SessionId)
	mu.Lock()
	status = "complete"
	mu.Unlock()
	verified, err := s.VerifyCheckoutSession(ctx, connect.NewRequest(&v1pb.VerifyCheckoutSessionRequest{SessionId: "cs_2"}))
	require.NoError(t, err)
	require.Equal(t, "complete", verified.Msg.Status)
	_, err = purchase(14)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, checkSeats(10), "checkout alone does not grant capacity")

	// Simulate the committed webhook write; the webhook suite verifies payment evidence.
	row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	payload := row.Payload
	payload.Status = storepb.SubscriptionPayload_ACTIVE
	payload.StripeSubscriptionId, payload.StripeCustomerId = "sub_test", "cus_test"
	payload.StripeCheckoutSessionId = ""
	payload.ExpiresAt = timestamppb.New(end)
	_, err = s.store.UpsertSubscription(ctx, workspace, payload)
	require.NoError(t, err)
	etag := checkSeats(13)
	require.NotEmpty(t, etag)
	_, err = purchase(14)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	edit := func(etag string) connect.Code {
		_, err := s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 14, Etag: etag,
		}))
		return connect.CodeOf(err)
	}
	require.Equal(t, connect.CodeAborted, edit("stale"))
	require.Equal(t, connect.CodeUnavailable, edit(etag))
	require.Equal(t, etag, checkSeats(13))
	require.Equal(t, connect.CodeFailedPrecondition, edit(etag))
	refreshed := checkSeats(13)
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
	require.NoError(t, cancel(checkSeats(13)))
	require.Empty(t, checkSeats(10))
	again, err := purchase(11)
	require.NoError(t, err)
	require.Equal(t, "cs_3", again.Msg.SessionId)
}

func TestLegacyCloudTeamRenewal(t *testing.T) {
	const workspace, secret = "legacy-team", "test-webhook-secret"
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, workspace)
	server := echo.New()
	stripe.NewWebhookHandler(s.store, s.licenseService, secret).RegisterRoutes(server.Group("/stripe"))

	invoicePaid := func(start, end time.Time, seats, instances string) {
		t.Helper()
		invoice, err := json.Marshal(&stripego.Invoice{
			// An expanded customer avoids a lookup against Stripe.
			Customer: &stripego.Customer{ID: "cus_test", Email: "billing@example.com"},
			Parent: &stripego.InvoiceParent{SubscriptionDetails: &stripego.InvoiceParentSubscriptionDetails{
				Subscription: &stripego.Subscription{ID: "sub_test"},
			}},
			Lines: &stripego.InvoiceLineItemList{Data: []*stripego.InvoiceLineItem{{
				Period: &stripego.Period{Start: start.Unix(), End: end.Unix()},
				Metadata: map[string]string{
					"source": "bytebase", "workspace": workspace, "plan": "TEAM",
					"interval": "MONTH", "user_count": seats, "instance_count": instances,
				},
			}}},
		})
		require.NoError(t, err)
		event, err := json.Marshal(&stripego.Event{
			Object: "event", Type: stripego.EventTypeInvoicePaid, Data: &stripego.EventData{Raw: invoice},
		})
		require.NoError(t, err)
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: event, Secret: secret})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/stripe/callback", bytes.NewReader(event))
		req.Header.Set("Stripe-Signature", signed.Header)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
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

	billing, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, storepb.SubscriptionPayload_ACTIVE, billing.Payload.Status)
	require.Equal(t, end, billing.Payload.ExpiresAt.AsTime())
}

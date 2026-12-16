package stripe

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func useStripeServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	backend, key := stripego.GetBackend(stripego.APIBackend), stripego.Key
	t.Cleanup(func() {
		server.Close()
		stripego.SetBackend(stripego.APIBackend, backend)
		Init(key)
	})
	Init("sk_test_local")
	stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{
		URL: stripego.String(server.URL), MaxNetworkRetries: stripego.Int64(0),
	}))
}

func TestCloudCheckout(t *testing.T) {
	const metadata = `{"workspace":"test","cloud_checkout_id":"reservation"}`
	useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/checkout/sessions":
			assert.NoError(t, r.ParseForm())
			form := r.PostForm
			if form.Get("subscription_data[metadata][plan]") == "TEAM" {
				assert.Equal(t, "true", form.Get("allow_promotion_codes"))
				assert.Equal(t, "1", form.Get("line_items[0][quantity]"))
				assert.False(t, form.Has("metadata[cloud_checkout_id]"))
			} else {
				assert.Equal(t, "reservation", r.Header.Get("Idempotency-Key"))
				assert.Equal(t, "reservation", form.Get("metadata[cloud_checkout_id]"))
				assert.Equal(t, "reservation", form.Get("subscription_data[metadata][cloud_checkout_id]"))
				assert.Equal(t, "CLOUD", form.Get("subscription_data[metadata][plan]"))
				assert.Equal(t, "12", form.Get("subscription_data[metadata][user_count]"))
				assert.Equal(t, "10", form.Get("subscription_data[metadata][instance_count]"))
				assert.Equal(t, "month", form.Get("line_items[0][price_data][recurring][interval]"))
				assert.Equal(t, "5000", form.Get("line_items[0][price_data][unit_amount]"))
				assert.Equal(t, "2", form.Get("line_items[0][quantity]"))
				assert.Equal(t, "1800000000", form.Get("expires_at"))
				assert.False(t, form.Has("allow_promotion_codes"))
			}
		case "GET /v1/checkout/sessions/cs_test", "POST /v1/checkout/sessions/cs_test/expire":
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"id":"cs_test","status":"open","url":"https://example.com/checkout","metadata":` + metadata + `}`))
	})
	model, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, 12)
	require.NoError(t, err)
	params := &CheckoutParams{Workspace: "test", PriceModel: model, IdempotencyKey: "reservation", ExpiresAt: 1800000000}
	result, err := CreateCheckoutSession(params)
	require.NoError(t, err)
	info, err := GetCheckoutSessionInfo(result.SessionID)
	require.NoError(t, err)
	require.Equal(t, &CheckoutSessionInfo{
		Status: "open", Workspace: "test", CloudCheckoutID: "reservation", URL: "https://example.com/checkout",
	}, info)
	require.NoError(t, ExpireCheckoutSession(result.SessionID))
	params.PromotionCode = "invalid"
	_, err = CreateCheckoutSession(params)
	require.Error(t, err)

	team, err := pricing.NewPriceModel(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_MONTH, 5)
	require.NoError(t, err)
	_, err = CreateCheckoutSession(&CheckoutParams{Workspace: "legacy", PriceModel: team})
	require.NoError(t, err)
}

func TestUpdateCloudSeats(t *testing.T) {
	model, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, 13)
	require.NoError(t, err)
	before, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, 12)
	require.NoError(t, err)
	end := time.Now().Add(24 * time.Hour)
	row := &storepb.SubscriptionPayload{
		Status: storepb.SubscriptionPayload_ACTIVE, Plan: before.Plan.Plan, Seat: before.Seats, ExpiresAt: timestamppb.New(end),
		StripeCustomerId: "cus_test", StripeSubscriptionId: "sub_test", CloudCheckoutId: "checkout",
	}
	for _, payment := range []string{"paid", "declined", "stale"} {
		t.Run(payment, func(t *testing.T) {
			sub := &stripego.Subscription{
				ID: row.StripeSubscriptionId, Customer: &stripego.Customer{ID: row.StripeCustomerId},
				Status: stripego.SubscriptionStatusActive, CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
				Metadata: GetMetadata("test", before), LatestInvoice: &stripego.Invoice{ID: "in_1", Status: stripego.InvoiceStatusPaid},
				Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{
					ID: "si_test", CurrentPeriodEnd: end.Unix(), Quantity: 2,
					Price: &stripego.Price{ID: "price_test", Currency: stripego.CurrencyUSD, UnitAmount: 5000,
						Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
				}}},
			}
			sub.Metadata[CloudCheckoutKey] = row.CloudCheckoutId
			if payment == "stale" {
				sub.Metadata["workspace"] = "other"
			}
			useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
				if r.Method != http.MethodGet {
					assert.NotEqual(t, "stale", payment)
					assert.Equal(t, http.MethodPost, r.Method)
					assert.NoError(t, r.ParseForm())
					assert.Equal(t, "si_test", r.PostForm.Get("items[0][id]"))
					assert.Equal(t, "3", r.PostForm.Get("items[0][quantity]"))
					assert.Equal(t, "13", r.PostForm.Get("metadata[user_count]"))
					assert.Equal(t, "error_if_incomplete", r.PostForm.Get("payment_behavior"))
					assert.Equal(t, "always_invoice", r.PostForm.Get("proration_behavior"))
					assert.Contains(t, r.Header.Get("Idempotency-Key"), "sub_test:in_1")
					if payment == "declined" {
						w.WriteHeader(http.StatusPaymentRequired)
						_, _ = w.Write([]byte(`{"error":{"type":"card_error","code":"card_declined"}}`))
						return
					}
				}
				assert.NoError(t, json.NewEncoder(w).Encode(sub))
			})
			err := UpdateCloudSeats("test", row, model, "revision")
			switch payment {
			case "paid":
				require.NoError(t, err)
			case "declined":
				var stripeErr *stripego.Error
				require.ErrorAs(t, err, &stripeErr)
				require.Equal(t, http.StatusPaymentRequired, stripeErr.HTTPStatusCode)
			case "stale":
				require.ErrorIs(t, err, ErrCloudSubscriptionChanged)
			default:
				t.Fatalf("unexpected payment status: %s", payment)
			}
			require.Equal(t, before.Seats, row.Seat)
		})
	}
}

func TestCancelCloudSubscription(t *testing.T) {
	sub := &stripego.Subscription{ID: "sub_test", Status: stripego.SubscriptionStatusPastDue}
	useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodDelete, r.Method)
		assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
		assert.Equal(t, "false", r.FormValue("invoice_now"))
		assert.Equal(t, "false", r.FormValue("prorate"))
		assert.Equal(t, "unused", r.FormValue("cancellation_details[feedback]"))
		_, _ = w.Write([]byte(`{"id":"sub_test","status":"canceled"}`))
	})
	require.ErrorIs(t, CancelCloudSubscription(sub, "test", "unused", ""), ErrCloudSubscriptionChanged)
	sub.LatestInvoice = &stripego.Invoice{ID: "in_unpaid", Status: stripego.InvoiceStatusOpen}
	require.NoError(t, CancelCloudSubscription(sub, "test", "unused", ""))
}

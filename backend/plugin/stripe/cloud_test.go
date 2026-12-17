package stripe

import (
	"encoding/json"
	"fmt"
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

func TestCloudCheckoutSessionErrors(t *testing.T) {
	const sessionID = "cs_test_sensitive"
	useStripeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Request-Id", "req_test")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, `{"error":{"type":"invalid_request_error","message":"No such session: %s"}}`, sessionID)
	})
	_, lookupErr := GetCheckoutSessionInfo(sessionID)
	for _, err := range []error{lookupErr, ExpireCheckoutSession(sessionID)} {
		require.Error(t, err)
		assert.NotContains(t, fmt.Sprintf("%+v", err), sessionID)
		assert.ErrorContains(t, err, "req_test")
	}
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
				assert.Equal(t, "reservation", form.Get("subscription_data[metadata][cloud_order_id]"))
				assert.Equal(t, "CLOUD", form.Get("subscription_data[metadata][plan]"))
				assert.Equal(t, "12", form.Get("subscription_data[metadata][user_count]"))
				assert.Equal(t, "10", form.Get("subscription_data[metadata][instance_count]"))
				assert.Equal(t, "month", form.Get("line_items[0][price_data][recurring][interval]"))
				assert.Equal(t, "5000", form.Get("line_items[0][price_data][unit_amount]"))
				assert.Equal(t, "2", form.Get("line_items[0][quantity]"))
				assert.Equal(t, "1800000000", form.Get("expires_at"))
				assert.False(t, form.Has("allow_promotion_codes"))
			}
		case "POST /v1/checkout/sessions/cs_test/expire":
			_, _ = w.Write([]byte(`{"id":"cs_test","status":"expired"}`))
			return
		case "GET /v1/checkout/sessions/cs_paid":
			_, _ = w.Write([]byte(`{"id":"cs_paid","status":"complete","metadata":` + metadata + `}`))
			return
		case "GET /v1/checkout/sessions/cs_test":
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
	pending := &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "reservation", StripeCheckoutSessionId: result.SessionID}
	require.ErrorIs(t, CloseUnpaidCloudCheckout("other", pending), ErrCloudSubscriptionChanged)
	require.NoError(t, CloseUnpaidCloudCheckout("test", pending))
	pending.StripeCheckoutSessionId = "cs_paid"
	require.ErrorIs(t, CloseUnpaidCloudCheckout("test", pending), ErrCloudCheckoutPending)
	params.PromotionCode = "invalid"
	_, err = CreateCheckoutSession(params)
	require.Error(t, err)

	team, err := pricing.NewPriceModel(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_MONTH, 5)
	require.NoError(t, err)
	_, err = CreateCheckoutSession(&CheckoutParams{Workspace: "legacy", PriceModel: team})
	require.NoError(t, err)
}

func TestUpdateCloudSeats(t *testing.T) {
	before, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, 12)
	require.NoError(t, err)
	end := time.Now().Add(24 * time.Hour)
	for _, payment := range []string{"paid", "declined", "stale", "stale order", "reduction", "retry"} {
		t.Run(payment, func(t *testing.T) {
			var target int32 = 13
			if payment == "reduction" {
				target = 11
			}
			model, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, target)
			require.NoError(t, err)
			row := &storepb.SubscriptionPayload{
				Status: storepb.SubscriptionPayload_ACTIVE, Plan: before.Plan.Plan, Seat: before.Seats, ExpiresAt: timestamppb.New(end),
				StripeCustomerId: "cus_test", StripeSubscriptionId: "sub_test", CloudCheckoutId: "checkout",
				PendingSeat: target, CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "revision"}, PreviousCloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "previous"}, CloudSeatPrice: 5000,
			}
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
			sub.Metadata[CloudOrderKey] = row.GetPreviousCloudOrder().GetId()
			switch payment {
			case "stale":
				sub.Metadata["workspace"] = "other"
			case "stale order":
				sub.Metadata[CloudOrderKey] = "different"
			case "retry":
				sub.Metadata[CloudOrderKey] = row.GetCloudOrder().GetId()
				sub.Metadata["user_count"] = "13"
				sub.Items.Data[0].Quantity = 3
				sub.LatestInvoice.ID = "in_2"
			default:
			}
			useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
				if r.Method != http.MethodGet {
					assert.Contains(t, []string{"paid", "declined", "reduction"}, payment)
					assert.Equal(t, http.MethodPost, r.Method)
					assert.NoError(t, r.ParseForm())
					assert.Equal(t, "si_test", r.PostForm.Get("items[0][id]"))
					assert.Equal(t, "revision", r.PostForm.Get("metadata[cloud_order_id]"))
					assert.Equal(t, "checkout", r.PostForm.Get("metadata[cloud_checkout_id]"))
					assert.Equal(t, "error_if_incomplete", r.PostForm.Get("payment_behavior"))
					assert.Equal(t, "cloud-seats:revision", r.Header.Get("Idempotency-Key"))
					if payment == "reduction" {
						assert.Equal(t, "1", r.PostForm.Get("items[0][quantity]"))
						assert.Equal(t, "11", r.PostForm.Get("metadata[user_count]"))
						assert.Equal(t, "none", r.PostForm.Get("proration_behavior"))
					} else {
						assert.Equal(t, "3", r.PostForm.Get("items[0][quantity]"))
						assert.Equal(t, "13", r.PostForm.Get("metadata[user_count]"))
						assert.Equal(t, "always_invoice", r.PostForm.Get("proration_behavior"))
					}
					if payment == "declined" {
						w.WriteHeader(http.StatusPaymentRequired)
						_, _ = w.Write([]byte(`{"error":{"type":"card_error","code":"card_declined"}}`))
						return
					}
				}
				assert.NoError(t, json.NewEncoder(w).Encode(sub))
			})
			apply, err := PrepareCloudSeatUpdate("test", row, model, sub)
			if payment == "retry" {
				require.Nil(t, apply)
			} else if err == nil {
				require.NotNil(t, apply)
				err = apply()
			}
			switch payment {
			case "paid", "reduction", "retry":
				require.NoError(t, err)
			case "declined":
				var stripeErr *stripego.Error
				require.ErrorAs(t, err, &stripeErr)
				require.Equal(t, http.StatusPaymentRequired, stripeErr.HTTPStatusCode)
			case "stale", "stale order":
				require.ErrorIs(t, err, ErrCloudSubscriptionChanged)
			default:
				t.Fatalf("unexpected payment status: %s", payment)
			}
			require.Equal(t, before.Seats, row.Seat)
		})
	}
}

func TestCancelCloudSubscription(t *testing.T) {
	sub := &stripego.Subscription{ID: "sub_test", Status: stripego.SubscriptionStatusActive}
	useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/subscriptions/sub_test", r.URL.Path)
		if r.Method == http.MethodPost {
			assert.Equal(t, "true", r.FormValue("cancel_at_period_end"))
			assert.Equal(t, "unused", r.FormValue("cancellation_details[feedback]"))
			_, _ = w.Write([]byte(`{"id":"sub_test","status":"active","cancel_at_period_end":true}`))
			return
		}
		assert.Equal(t, http.MethodDelete, r.Method)
		assert.Equal(t, "false", r.FormValue("invoice_now"))
		assert.Equal(t, "false", r.FormValue("prorate"))
		_, _ = w.Write([]byte(`{"id":"sub_test","status":"canceled"}`))
	})
	require.NoError(t, CancelCloudSubscription(sub, "test", "unused", ""))
	require.NoError(t, CancelCloudSubscriptionImmediately(sub, "test"))
}

func TestFindLastPaidInvoiceMissingLines(t *testing.T) {
	sub := &stripego.Subscription{ID: "sub_test", Customer: &stripego.Customer{ID: "cus_test"}}
	useStripeServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/invoices", r.URL.Path)
		_, _ = w.Write([]byte(`{"data":[{"id":"in_test","status":"paid"}]}`))
	})
	_, err := FindLastPaidInvoice(sub)
	require.ErrorContains(t, err, "no line items")
}

package v1

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestTierCheckoutFallback(t *testing.T) {
	for _, tc := range []struct {
		name                                    string
		cancelDuringCheckout, competingCheckout bool
	}{
		{name: "cancellation during checkout", cancelDuringCheckout: true},
		{name: "another checkout wins", cancelDuringCheckout: true, competingCheckout: true},
		{name: "old invoice arrives before cancellation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const workspace = "replacement"
			s, create := newTestSubscriptionService(t, true)
			ctx := create(t, workspace)
			t.Setenv("STRIPE_PROMOTION_CODE_TEAM_MONTH", "")
			now := time.Now().UTC().Truncate(time.Second)
			end := now.AddDate(0, 1, 0)
			deliver := legacyTeamWebhook(ctx, t, s)
			deliver(stripego.EventTypeInvoicePaid, "sub_existing", now, end, "8", "10")
			billing := func() *store.SubscriptionMessage {
				t.Helper()
				row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
				require.NoError(t, err)
				require.NotNil(t, row)
				return row
			}
			current := billing()
			var expired atomic.Bool
			mockTeamReplacement(t, workspace, end, "10", func(w http.ResponseWriter, r *http.Request) {
				var response any
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/subscriptions/sub_existing", "DELETE /v1/subscriptions/sub_existing":
					response = stripego.Subscription{ID: "sub_existing", Customer: &stripego.Customer{ID: "cus_test"}}
				case "GET /v1/invoices":
					response = json.RawMessage(`{"data":[{"lines":{"data":[{"period":{},"amount":0}]}}]}`)
				case "POST /v1/prices":
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error"}}`))
					return
				case "POST /v1/checkout/sessions":
					if tc.cancelDuringCheckout {
						canceled := proto.CloneOf(current.Payload)
						canceled.Status = storepb.SubscriptionPayload_CANCELED
						if tc.competingCheckout {
							canceled.StripeCheckoutSessionId = "cs_other"
						}
						ok, err := s.store.CompareAndSwapTierSubscription(ctx, workspace, current, canceled, "")
						assert.NoError(t, err)
						assert.True(t, ok)
					}
					response = stripego.CheckoutSession{ID: "cs_fallback", URL: "https://example.com/checkout"}
				case "POST /v1/checkout/sessions/cs_fallback/expire":
					expired.Store(true)
					response = stripego.CheckoutSession{ID: "cs_fallback", Status: stripego.CheckoutSessionStatusExpired}
				default:
					t.Errorf("unexpected Stripe request: %s", r.URL)
					http.NotFound(w, r)
					return
				}
				assert.NoError(t, json.NewEncoder(w).Encode(response))
			})
			resp, err := s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{
				Plan: v1pb.PlanType_TEAM, Interval: v1pb.BillingInterval_MONTH, Seats: 12, Etag: current.Etag,
			}))
			if tc.competingCheckout {
				require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
				require.True(t, expired.Load())
				require.Equal(t, "cs_other", billing().Payload.StripeCheckoutSessionId)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "cs_fallback", resp.Msg.SessionId)
			require.False(t, expired.Load())
			if !tc.cancelDuringCheckout {
				deliver(stripego.EventTypeInvoicePaid, "", now, end, "8", "10")
				require.Equal(t, "sub_existing", billing().Payload.StripeSubscriptionId)
				deliver(stripego.EventTypeInvoicePaid, "sub_existing", now, end, "8", "10")
				require.Equal(t, "cs_fallback", billing().Payload.StripeCheckoutSessionId)
				deliver(stripego.EventTypeCustomerSubscriptionDeleted, "sub_existing", now, end, "8", "10")
			}
			row := billing()
			require.Equal(t, storepb.SubscriptionPayload_CANCELED, row.Payload.Status)
			require.Equal(t, "cs_fallback", row.Payload.StripeCheckoutSessionId)
			deliver(stripego.EventTypeCustomerSubscriptionCreated, "sub_new", now, end, "12", "10")
			row = billing()
			require.Empty(t, row.Payload.StripeCheckoutSessionId)
			require.Equal(t, "sub_new", row.Payload.StripeSubscriptionId)
			require.Equal(t, storepb.SubscriptionPayload_ACTIVE, row.Payload.Status)
		})
	}
}

func TestTierCheckoutAcrossTrialExpiry(t *testing.T) {
	for _, tc := range []struct {
		name, status                  string
		returnedWorkspace, returnedID string
		expire, refuse                bool
	}{
		{name: "open", status: "open", expire: true},
		{name: "already expired", status: "expired"},
		{name: "waiting for webhook", status: "complete", refuse: true},
		{name: "payment races expiration", status: "open", expire: true, refuse: true},
		{name: "wrong workspace", status: "open", returnedWorkspace: "other", refuse: true},
		{name: "wrong session", status: "expired", returnedID: "cs_other", refuse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const workspace = "checkout"
			s, create := newTestSubscriptionService(t, true)
			ctx := context.WithValue(create(t, workspace), common.UserContextKey, &store.UserMessage{Email: "buyer@example.com"})
			s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
			t.Setenv("STRIPE_PROMOTION_CODE_TEAM_MONTH", "")
			var expired, cloud atomic.Bool
			mockTeamReplacement(t, workspace, time.Now().AddDate(0, 1, 0), "10", func(w http.ResponseWriter, r *http.Request) {
				var session stripego.CheckoutSession
				switch r.Method + " " + r.URL.Path {
				case "POST /v1/checkout/sessions":
					plan := r.FormValue("subscription_data[metadata][plan]")
					assert.Equal(t, workspace, r.FormValue("metadata[workspace]"))
					if plan == "CLOUD" {
						assert.Equal(t, tc.expire, expired.Load())
						cloud.Store(true)
					}
					session.ID, session.URL = "cs_"+plan, "https://example.com/"+plan
				case "GET /v1/checkout/sessions/cs_TEAM":
					session.ID = cmp.Or(tc.returnedID, "cs_TEAM")
					session.Status = stripego.CheckoutSessionStatus(tc.status)
					session.Metadata = map[string]string{"workspace": cmp.Or(tc.returnedWorkspace, workspace)}
				case "POST /v1/checkout/sessions/cs_TEAM/expire":
					expired.Store(true)
					if tc.refuse {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					session.ID, session.Status = "cs_TEAM", stripego.CheckoutSessionStatusExpired
				default:
					t.Errorf("unexpected Stripe request: %s", r.URL)
					http.NotFound(w, r)
					return
				}
				assert.NoError(t, json.NewEncoder(w).Encode(session))
			})
			setTrial := func(remaining time.Duration) {
				t.Helper()
				license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
					WorkspaceID: workspace, Plan: "ENTERPRISE", Trialing: true, Seats: 20, Instances: 10, ExpiresAt: time.Now().Add(remaining),
				})
				require.NoError(t, err)
				require.NoError(t, s.store.UpdateLicense(ctx, workspace, license))
			}
			purchase := func(plan v1pb.PlanType) error {
				_, err := s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{
					Plan: plan, Interval: v1pb.BillingInterval_MONTH, Seats: 12,
				}))
				return err
			}
			setTrial(time.Hour)
			require.NoError(t, purchase(v1pb.PlanType_TEAM))
			active, err := s.licenseService.LoadEffectiveSubscription(ctx, workspace)
			require.NoError(t, err)
			require.True(t, active.Trialing)
			setTrial(-time.Hour)
			free, err := s.licenseService.LoadEffectiveSubscription(ctx, workspace)
			require.NoError(t, err)
			require.Equal(t, v1pb.PlanType_CLOUD, free.Plan)
			require.Equal(t, int32(10), free.Seats)
			err = purchase(v1pb.PlanType_CLOUD)
			require.Equal(t, tc.expire, expired.Load())
			require.Equal(t, !tc.refuse, cloud.Load())
			row, readErr := s.store.GetSubscriptionByWorkspace(ctx, workspace)
			require.NoError(t, readErr)
			if tc.refuse {
				require.Error(t, err)
				require.Equal(t, "cs_TEAM", row.Payload.StripeCheckoutSessionId)
				if tc.status == "complete" {
					now := time.Now()
					legacyTeamWebhook(ctx, t, s)(stripego.EventTypeInvoicePaid, "sub_new", now, now.AddDate(0, 1, 0), "12", "10")
					paid, err := s.licenseService.LoadEffectiveSubscription(ctx, workspace)
					require.NoError(t, err)
					require.Equal(t, v1pb.PlanType_TEAM, paid.Plan)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, storepb.SubscriptionPayload_CLOUD, row.Payload.Plan)
			require.Equal(t, "cs_CLOUD", row.Payload.StripeCheckoutSessionId)
		})
	}
}

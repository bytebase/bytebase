package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestDeleteCloudWorkspaceBilling(t *testing.T) {
	stores := newAuthTestStore(t)
	profile := &config.Profile{SaaS: true}
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	authService := NewAuthService(stores, "test-secret", licenses, profile, nil)
	manager, err := iam.NewManager(stores, licenses, true)
	require.NoError(t, err)
	s := NewWorkspaceService(stores, manager, profile, licenses, authService)

	paid := func(plan storepb.SubscriptionPayload_Plan, status storepb.SubscriptionPayload_Status) *storepb.SubscriptionPayload {
		return &storepb.SubscriptionPayload{
			Plan: plan, Status: status, StripeSubscriptionId: "sub_test", StripeCustomerId: "cus_test",
			CloudCheckoutId: "checkout", CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "order"}, Seat: 12,
		}
	}
	pending := func(until time.Time) *storepb.SubscriptionPayload {
		return &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", CloudOrder: &storepb.SubscriptionPayload_CloudOrder{Id: "checkout"}, ExpiresAt: timestamppb.New(until),
		}
	}
	active := func() *storepb.SubscriptionPayload {
		return paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_ACTIVE)
	}
	unresolved := active()
	unresolved.PendingSeat = 15
	edit := active()
	edit.PendingSeat = 15
	edit.CloudSeatPrice = 5000
	edit.ExpiresAt = timestamppb.New(time.Now().Add(24 * time.Hour))
	edit.PreviousCloudOrder = edit.CloudOrder
	edit.CloudOrder = &storepb.SubscriptionPayload_CloudOrder{Id: "increase", Buyer: "users/original@example.com"}
	open := pending(time.Now().Add(time.Hour))
	open.StripeCheckoutSessionId = "cs_test"
	for _, tc := range []struct {
		id        string
		billing   *storepb.SubscriptionPayload
		wantErr   connect.Code
		wantCalls int32
	}{
		{"unpaid", nil, 0, 0},
		{"settled", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED}, 0, 0},
		{"unsettled", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, StripeCheckoutSessionId: "cs_old"}, connect.CodeFailedPrecondition, 0},
		{"replacement", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED, StripeCheckoutSessionId: "cs_old"}, connect.CodeFailedPrecondition, 0},
		{"canceled", paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_CANCELED), 0, 0},
		{"active", active(), 0, 2},
		{"paused", paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_PAUSED), 0, 2},
		{"mismatched", paid(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_ACTIVE), connect.CodeFailedPrecondition, 0},
		{"pending", pending(time.Now().Add(time.Hour)), connect.CodeAborted, 0},
		{"expired", pending(time.Now().Add(-time.Hour)), 0, 0},
		{"unresolved", unresolved, connect.CodeFailedPrecondition, 0},
		{"unchanged", edit, 0, 4},
		{"applied", edit, connect.CodeAborted, 2},
		{"in-flight", edit, connect.CodeAborted, 2},
		{"changed-order", edit, connect.CodeAborted, 2},
		{"changed-count", edit, connect.CodeAborted, 2},
		{"changed-price", edit, connect.CodeAborted, 2},
		{"open", open, 0, 2},
		{"complete", open, connect.CodeFailedPrecondition, 1},
		{"foreign", active(), connect.CodeAborted, 1},
		{"failure", active(), connect.CodeUnavailable, 2},
		{"denied", active(), connect.CodePermissionDenied, 0},
		{"denied-checkout", open, connect.CodePermissionDenied, 0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			user := &store.UserMessage{Email: tc.id + "@example.com", Type: storepb.PrincipalType_END_USER}
			ctx := context.WithValue(t.Context(), common.UserContextKey, user)
			ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, tc.id)
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
				ResourceID: tc.id, Payload: &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
			}, user.Email)
			require.NoError(t, err)
			if tc.billing != nil {
				_, err := stores.UpsertSubscription(ctx, tc.id, tc.billing)
				require.NoError(t, err)
			}
			if tc.wantErr == connect.CodePermissionDenied {
				role := "delete-only-" + tc.id
				_, err := stores.CreateRole(ctx, &store.RoleMessage{
					ResourceID: role, Workspace: tc.id, Name: "Delete only",
					Permissions: map[permission.Permission]bool{permission.WorkspacesDelete: true},
				})
				require.NoError(t, err)
				_, err = stores.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
					Workspace: tc.id, Member: common.FormatUserEmail(user.Email), Roles: []string{"roles/" + role},
				})
				require.NoError(t, err)
				ok, err := manager.CheckPermission(ctx, permission.WorkspacesDelete, user, tc.id)
				require.NoError(t, err)
				require.True(t, ok)
			}

			var calls atomic.Int32
			var scheduled atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				reply := func(v any) { assert.NoError(t, json.NewEncoder(w).Encode(v)) }
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/checkout/sessions/cs_test":
					reply(stripego.CheckoutSession{ID: "cs_test", Status: stripego.CheckoutSessionStatus(tc.id),
						Metadata: map[string]string{"workspace": tc.id, "cloud_checkout_id": "checkout"}})
				case "POST /v1/checkout/sessions/cs_test/expire":
					reply(stripego.CheckoutSession{ID: "cs_test", Status: stripego.CheckoutSessionStatusExpired})
				case "GET /v1/subscriptions/sub_test":
					workspace := tc.id
					if tc.id == "foreign" {
						workspace = "other"
					}
					sub := stripego.Subscription{
						ID: "sub_test", Status: stripego.SubscriptionStatusActive, Customer: &stripego.Customer{ID: "cus_test"},
						CancelAtPeriodEnd: scheduled.Load(), CollectionMethod: stripego.SubscriptionCollectionMethodChargeAutomatically,
						Metadata: map[string]string{"source": "bytebase", "workspace": workspace, "plan": "CLOUD",
							"cloud_checkout_id": "checkout", "cloud_order_id": "order", "interval": "MONTH", "instance_count": "10", "user_count": "12"},
						Items: &stripego.SubscriptionItemList{Data: []*stripego.SubscriptionItem{{
							ID: "si_test", CurrentPeriodEnd: edit.ExpiresAt.GetSeconds(), Quantity: 2,
							Price: &stripego.Price{ID: "price_test", Currency: stripego.CurrencyUSD, UnitAmount: 5000,
								Recurring: &stripego.PriceRecurring{Interval: stripego.PriceRecurringIntervalMonth, IntervalCount: 1}},
						}}},
					}
					switch tc.id {
					case "applied", "changed-count":
						sub.Metadata["user_count"] = "15"
						sub.Items.Data[0].Quantity = 5
						if tc.id == "applied" {
							sub.Metadata["cloud_order_id"] = "increase"
						}
					case "in-flight":
						sub.PendingUpdate = &stripego.SubscriptionPendingUpdate{}
					case "changed-order":
						sub.Metadata["cloud_order_id"] = "other"
					case "changed-price":
						sub.Items.Data[0].Price.UnitAmount++
					default:
					}
					reply(sub)
				case "POST /v1/subscriptions/sub_test":
					assert.Equal(t, "unchanged", tc.id)
					assert.Equal(t, "true", r.FormValue("cancel_at_period_end"))
					scheduled.Store(true)
					reply(stripego.Subscription{ID: "sub_test", CancelAtPeriodEnd: true})
				case "DELETE /v1/subscriptions/sub_test":
					assert.Equal(t, "false", r.FormValue("prorate"))
					assert.Equal(t, "false", r.FormValue("invoice_now"))
					if tc.id == "failure" {
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = w.Write([]byte(`{"error":{"type":"api_error"}}`))
						return
					}
					reply(stripego.Subscription{ID: "sub_test", Status: stripego.SubscriptionStatusCanceled})
				default:
					t.Errorf("unexpected Stripe request %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			defer stripego.SetBackend(stripego.APIBackend, stripego.GetBackend(stripego.APIBackend))
			stripego.SetBackend(stripego.APIBackend, stripego.GetBackendWithConfig(stripego.APIBackend, &stripego.BackendConfig{
				URL: &server.URL, MaxNetworkRetries: stripego.Int64(0),
			}))
			if tc.billing.GetPreviousCloudOrder() != nil {
				billing := NewSubscriptionService(profile, stores, licenses)
				row, err := stores.GetSubscriptionByWorkspace(ctx, tc.id)
				require.NoError(t, err)
				_, err = billing.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "unused", Etag: row.Etag}))
				if tc.wantErr == 0 {
					require.NoError(t, err)
				} else {
					require.Equal(t, tc.wantErr, connect.CodeOf(err))
				}
				row, err = stores.GetSubscriptionByWorkspace(ctx, tc.id)
				require.NoError(t, err)
				require.Equal(t, tc.wantErr == 0, row.Payload.CloudCancelAtPeriodEnd)
				require.False(t, row.Payload.CloudCancelPending)
				require.Equal(t, edit.PendingSeat, row.Payload.PendingSeat)
				require.Equal(t, edit.CloudOrder.Id, row.Payload.CloudOrder.Id)
				require.Equal(t, edit.CloudOrder.Buyer, row.Payload.CloudOrder.Buyer)
				require.Equal(t, edit.PreviousCloudOrder.Id, row.Payload.PreviousCloudOrder.Id)
			}
			_, err = s.DeleteWorkspace(ctx, connect.NewRequest(&v1pb.DeleteWorkspaceRequest{Name: common.FormatWorkspace(tc.id)}))
			require.Equal(t, tc.wantCalls, calls.Load())
			if tc.wantErr != 0 {
				require.Equal(t, tc.wantErr, connect.CodeOf(err))
			} else {
				require.NoError(t, err)
			}
			ws, err := stores.GetWorkspaceByID(ctx, tc.id)
			require.NoError(t, err)
			require.Equal(t, tc.wantErr != 0, ws != nil)
			if tc.billing != nil {
				row, err := stores.GetSubscriptionByWorkspace(ctx, tc.id)
				require.NoError(t, err)
				if tc.wantErr != 0 {
					require.Equal(t, tc.billing.Status, row.Payload.Status)
				} else {
					require.Equal(t, storepb.SubscriptionPayload_CANCELED, row.Payload.Status)
				}
				require.Equal(t, tc.id == "failure", row.Payload.CloudCancelPending)
			}
		})
	}
}

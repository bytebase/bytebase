package v1

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/bytebase/bytebase/backend/api/stripe"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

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

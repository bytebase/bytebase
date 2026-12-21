package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUnresolvedBillingIsNotManagedAsCloud(t *testing.T) {
	forbidStripeRequests(t)
	s, create := newTestSubscriptionService(t, true)
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	for _, tc := range []struct {
		name    string
		payload *storepb.SubscriptionPayload
	}{
		{"active", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE, StripeSubscriptionId: "sub_old"}},
		{"paused", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_ENTERPRISE, Status: storepb.SubscriptionPayload_PAUSED, StripeSubscriptionId: "sub_old"}},
		{"open", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, StripeCheckoutSessionId: "cs_old"}},
		{"replacing", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED, StripeCheckoutSessionId: "cs_old"}},
		{"cloud-replacing", &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_CANCELED, StripeCheckoutSessionId: "cs_old"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(create(t, tc.name), common.UserContextKey, &store.UserMessage{Email: "buyer@example.com"})
			before, err := s.store.UpsertSubscription(ctx, tc.name, tc.payload)
			require.NoError(t, err)
			current, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, v1pb.PlanType_CLOUD, current.Msg.Plan)
			require.Equal(t, int32(10), current.Msg.Seats)
			offers, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
			require.NoError(t, err)
			require.Len(t, offers.Msg.Plans, 1)
			require.False(t, offers.Msg.Plans[0].SelfServicePurchase)
			for _, plan := range []v1pb.PlanType{v1pb.PlanType_TEAM, v1pb.PlanType_CLOUD} {
				_, err = s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{Plan: plan, Interval: v1pb.BillingInterval_MONTH, Seats: 12}))
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
				_, err = s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{Plan: plan, Interval: v1pb.BillingInterval_MONTH, Seats: 12, Etag: before.Etag}))
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			}
			_, err = s.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{Feedback: "unused", Etag: before.Etag}))
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			_, err = s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			_, err = s.VerifyCheckoutSession(ctx, connect.NewRequest(&v1pb.VerifyCheckoutSessionRequest{SessionId: "cs_old"}))
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			after, err := s.store.GetSubscriptionByWorkspace(ctx, tc.name)
			require.NoError(t, err)
			require.Equal(t, before.Etag, after.Etag)
			require.True(t, proto.Equal(before.Payload, after.Payload))
		})
	}
}

func TestSignedLicenseBlocksCloudCheckoutButNotSettledDeletion(t *testing.T) {
	s, create := newTestSubscriptionService(t, true)
	const workspace = "licensed"
	ctx := create(t, workspace)
	installTestLicense(ctx, t, s.licenseService, workspace, v1pb.PlanType_ENTERPRISE)
	current, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_CANCELED,
	})
	require.NoError(t, err)
	ok, err := s.store.CompareAndSwapCloudSubscription(ctx, workspace, current, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", Seat: 12,
	})
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, s.store.DeleteCloudWorkspace(ctx, workspace))
}

func TestUnresolvedCheckoutAcrossTrialExpiry(t *testing.T) {
	forbidStripeRequests(t)
	s, create := newTestSubscriptionService(t, true)
	const workspace = "checkout"
	ctx := context.WithValue(create(t, workspace), common.UserContextKey, &store.UserMessage{Email: "buyer@example.com"})
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	_, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, StripeCheckoutSessionId: "cs_old",
	})
	require.NoError(t, err)
	for _, remaining := range []time.Duration{time.Hour, -time.Hour} {
		license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
			WorkspaceID: workspace, Plan: "ENTERPRISE", Trialing: true, Seats: 20, Instances: 10, ExpiresAt: time.Now().Add(remaining),
		})
		require.NoError(t, err)
		require.NoError(t, s.store.UpdateLicense(ctx, workspace, license))
		sub, err := s.licenseService.LoadEffectiveSubscription(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, remaining > 0, sub.Trialing)
		if remaining < 0 {
			require.Equal(t, v1pb.PlanType_CLOUD, sub.Plan)
			require.Equal(t, int32(10), sub.Seats)
		}
		_, err = s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{
			Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 12,
		}))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
}

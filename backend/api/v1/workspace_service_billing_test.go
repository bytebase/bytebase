package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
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
	s := NewWorkspaceService(stores, nil, profile, licenses, authService)

	paid := func(plan storepb.SubscriptionPayload_Plan, status storepb.SubscriptionPayload_Status) *storepb.SubscriptionPayload {
		return &storepb.SubscriptionPayload{Plan: plan, Status: status, StripeSubscriptionId: "sub_test"}
	}
	pending := func(until time.Time) *storepb.SubscriptionPayload {
		return &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout", ExpiresAt: timestamppb.New(until),
		}
	}
	for _, tc := range []struct {
		id      string
		billing *storepb.SubscriptionPayload
		wantErr connect.Code
	}{
		{"unpaid", nil, 0},
		{"canceled", paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_CANCELED), 0},
		{"active", paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_ACTIVE), connect.CodeFailedPrecondition},
		{"paused", paid(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_PAUSED), connect.CodeFailedPrecondition},
		{"mismatched", paid(storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_ACTIVE), connect.CodeFailedPrecondition},
		{"pending", pending(time.Now().Add(time.Hour)), connect.CodeAborted},
		{"expired", pending(time.Now().Add(-time.Hour)), 0},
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
			_, err = s.DeleteWorkspace(ctx, connect.NewRequest(&v1pb.DeleteWorkspaceRequest{Name: common.FormatWorkspace(tc.id)}))
			if tc.wantErr != 0 {
				require.Equal(t, tc.wantErr, connect.CodeOf(err))
				if tc.wantErr == connect.CodeFailedPrecondition {
					require.ErrorContains(t, err, "cancel")
				}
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
			}
		})
	}
}

package v1

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/enterprise/licensetest"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func newTestSubscriptionService(t *testing.T, saas bool) (*SubscriptionService, func(*testing.T, string) context.Context) {
	t.Helper()
	return newTestSubscriptionServiceForMode(t, saas, common.ReleaseModeProd)
}

func newTestSubscriptionServiceForMode(t *testing.T, saas bool, mode common.ReleaseMode) (*SubscriptionService, func(*testing.T, string) context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	_, stores, _ := testcontainer.NewMetadataDB(t)

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)})
	licenseService, err := enterprise.NewLicenseService(mode, stores, saas, string(privateKeyPEM))
	require.NoError(t, err)
	setLicenseServicePublicKey(t, licenseService, &privateKey.PublicKey)

	service := NewSubscriptionService(&config.Profile{SaaS: saas, Mode: mode}, stores, licenseService)
	createWorkspace := func(t *testing.T, workspace string) context.Context {
		t.Helper()
		_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ($1)`, workspace)
		require.NoError(t, err)
		_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
			Name:      storepb.SettingName_SYSTEM,
			Workspace: workspace,
			Value:     &storepb.SystemSetting{},
		})
		require.NoError(t, err)
		return context.WithValue(ctx, common.WorkspaceIDContextKey, workspace)
	}
	return service, createWorkspace
}

func installTestLicense(ctx context.Context, t *testing.T, licenses *enterprise.LicenseService, workspace string, plan v1pb.PlanType) {
	t.Helper()
	license, err := licenses.CreateLicense(&enterprise.LicenseParams{
		WorkspaceID: workspace, Plan: plan.String(), ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, workspace, license))
}

func TestSubscriptionServiceEntitlements(t *testing.T) {
	for _, tc := range []struct {
		name  string
		saas  bool
		plan  v1pb.PlanType
		seats int
	}{
		{name: "cloud", saas: true, plan: v1pb.PlanType_CLOUD, seats: 10},
		{name: "self-hosted", plan: v1pb.PlanType_FREE, seats: 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, createWorkspace := newTestSubscriptionService(t, tc.saas)
			const workspace = "entitlements"
			ctx := createWorkspace(t, workspace)
			licenses := service.licenseService
			free, err := licenses.LoadEffectiveSubscription(ctx, workspace)
			require.NoError(t, err)
			initial, err := service.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, tc.plan, initial.Msg.Plan)
			require.NotNil(t, initial.Msg.Entitlements)
			require.Nil(t, free.Entitlements)
			requireSeatGuardLimit(ctx, t, service, tc.seats)

			license, err := licenses.CreateLicense(&enterprise.LicenseParams{
				Plan:        v1pb.PlanType_TEAM.String(),
				WorkspaceID: workspace,
				Seats:       12,
				Instances:   10,
			})
			require.NoError(t, err)
			if tc.saas {
				require.NoError(t, licenses.StoreLicense(ctx, workspace, license))
			} else {
				upload, err := service.UploadLicense(ctx, connect.NewRequest(&v1pb.UploadLicenseRequest{License: license}))
				require.NoError(t, err)
				require.Equal(t, int32(12), upload.Msg.GetEntitlements().GetMaximumSeatCount())
				active, err := licenses.LoadEffectiveSubscription(ctx, workspace)
				require.NoError(t, err)
				require.NotSame(t, active, upload.Msg)
			}

			cached, err := licenses.LoadEffectiveSubscription(ctx, workspace)
			require.NoError(t, err)
			current, err := service.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, v1pb.PlanType_TEAM, current.Msg.Plan)
			require.Equal(t, int32(12), current.Msg.GetEntitlements().GetMaximumSeatCount())
			require.Contains(t, current.Msg.Entitlements.Features, v1pb.PlanFeature_FEATURE_BATCH_QUERY)
			require.NotContains(t, current.Msg.Entitlements.Features, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW)
			require.Equal(t, int32(7), current.Msg.Entitlements.AuditLogRetentionDays)
			offers, err := service.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
			require.NoError(t, err)
			require.Empty(t, offers.Msg.Plans)
			requireSeatGuardLimit(ctx, t, service, 12)
			require.Nil(t, cached.Entitlements)
			require.True(t, proto.Equal(current.Msg, licenses.SubscriptionWithEntitlements(cached)))
		})
	}
}

func TestCloudPricing(t *testing.T) {
	for _, mode := range []common.ReleaseMode{common.ReleaseModeProd, common.ReleaseModeDev} {
		t.Run(string(mode), func(t *testing.T) { checkCloudPricing(t, mode) })
	}
}

func checkCloudPricing(t *testing.T, mode common.ReleaseMode) {
	s, createWorkspace := newTestSubscriptionServiceForMode(t, true, mode)
	for _, tc := range []struct {
		name           string
		license        v1pb.PlanType
		trial, expired bool
		status         storepb.SubscriptionPayload_Status
		want           v1pb.PlanType
	}{
		{name: "free", want: v1pb.PlanType_CLOUD},
		{name: "signed-free", license: v1pb.PlanType_FREE, want: v1pb.PlanType_CLOUD},
		{name: "canceled", status: storepb.SubscriptionPayload_CANCELED, want: v1pb.PlanType_CLOUD},
		{name: "trial", license: v1pb.PlanType_ENTERPRISE, trial: true, want: v1pb.PlanType_ENTERPRISE},
		{name: "expired-trial", license: v1pb.PlanType_ENTERPRISE, trial: true, expired: true, want: v1pb.PlanType_CLOUD},
		{name: "license-only", license: v1pb.PlanType_TEAM, want: v1pb.PlanType_TEAM},
		{name: "enterprise", license: v1pb.PlanType_ENTERPRISE, want: v1pb.PlanType_ENTERPRISE},
		{name: "active", status: storepb.SubscriptionPayload_ACTIVE, license: v1pb.PlanType_TEAM, want: v1pb.PlanType_TEAM},
		{name: "grace", status: storepb.SubscriptionPayload_CANCELED, license: v1pb.PlanType_TEAM, want: v1pb.PlanType_TEAM},
		{name: "paused", status: storepb.SubscriptionPayload_PAUSED, want: v1pb.PlanType_CLOUD},
		{name: "expired-team", status: storepb.SubscriptionPayload_ACTIVE, license: v1pb.PlanType_TEAM, expired: true, want: v1pb.PlanType_CLOUD},
		{name: "expired-enterprise", status: storepb.SubscriptionPayload_PAUSED, license: v1pb.PlanType_ENTERPRISE, expired: true, want: v1pb.PlanType_CLOUD},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := createWorkspace(t, tc.name)
			if tc.license != 0 {
				expires := time.Now().Add(time.Hour)
				if tc.expired {
					expires = time.Now().Add(-time.Hour)
				}
				key, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
					WorkspaceID: tc.name, Plan: tc.license.String(), Trialing: tc.trial, ExpiresAt: expires, Seats: 17, Instances: 14,
				})
				require.NoError(t, err)
				require.NoError(t, s.store.UpdateLicense(ctx, tc.name, key))
			}
			if tc.status != 0 {
				_, err := s.store.UpsertSubscription(ctx, tc.name, &storepb.SubscriptionPayload{
					Status: tc.status, Plan: storepb.SubscriptionPayload_TEAM, StripeSubscriptionId: "sub_tier",
				})
				require.NoError(t, err)
			}
			sub, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, tc.want, sub.Msg.Plan)
			offers, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
			require.NoError(t, err)
			if tc.want == v1pb.PlanType_CLOUD {
				require.Len(t, offers.Msg.Plans, 1)
				offer := offers.Msg.Plans[0]
				require.Len(t, offer.Additionals, 1)
				require.Equal(t, v1pb.PlanType_CLOUD, offer.Type)
				require.Equal(t, int32(5000), offer.Additionals[0].UnitPrice)
				require.Equal(t, int32(10), sub.Msg.Entitlements.MaximumSeatCount)
				require.Equal(t, int32(10), sub.Msg.Entitlements.MaximumInstanceCount)
			} else {
				require.Empty(t, offers.Msg.Plans)
				require.Equal(t, int32(17), sub.Msg.Seats)
				require.Equal(t, int32(14), sub.Msg.Instances)
				require.Equal(t, tc.trial, sub.Msg.Trialing)
			}
			state, err := s.licenseService.GetVerifiedStateUncached(ctx, tc.name)
			require.NoError(t, err)
			require.Equal(t, int(sub.Msg.Entitlements.MaximumSeatCount), state.UserLimit)
			requireSeatGuardLimit(ctx, t, s, state.UserLimit)
		})
	}
}

func requireSeatGuardLimit(ctx context.Context, t *testing.T, s *SubscriptionService, limit int) {
	t.Helper()
	workspace := common.GetWorkspaceIDFromContext(ctx)
	members := &storepb.Binding{Role: common.FormatRole(store.WorkspaceMemberRole)}
	for i := range limit {
		members.Members = append(members.Members, fmt.Sprintf("users/invite%d@example.com", i))
	}
	_, _, err := s.store.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: workspace, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(workspace),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{members}},
	})
	require.NoError(t, err)
	_, err = s.store.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
		Workspace: workspace, Member: "users/extra@example.com", Roles: []string{members.Role},
	})
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(capacityError(err)))
	count, err := s.store.CountSeatOccupyingUsers(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, limit, count)
}

func TestCloudAfterLicenseRemoval(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	const id = "existing"
	ctx := createWorkspace(t, id)
	license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
		WorkspaceID: id, Plan: "TEAM", Seats: 15, Instances: 12,
	})
	require.NoError(t, err)
	require.NoError(t, s.store.UpdateLicense(ctx, id, license))
	before, err := s.licenseService.LoadEffectiveSubscription(ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, before.Plan)
	requireSeatGuardLimit(ctx, t, s, 15)
	require.NoError(t, s.store.UpdateLicense(ctx, id, ""))
	after, err := s.licenseService.LoadEffectiveSubscription(ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, after.Plan)
	requireSeatGuardLimit(ctx, t, s, 10)
}

func TestWorkspacePricingVersion(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	legacy := createWorkspace(t, "legacy")
	installTestLicense(legacy, t, s.licenseService, "legacy", v1pb.PlanType_TEAM)
	const workspace = "cloud"
	ctx := createWorkspace(t, workspace)
	_, err := s.store.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = $1`, workspace)
	require.NoError(t, err)

	initial, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, initial.Msg.Plan)
	require.False(t, initial.Msg.Trialing)
	require.Nil(t, initial.Msg.ExpiresTime)
	policy := initial.Msg.Entitlements
	require.NotNil(t, policy)
	require.Empty(t, policy.Requirements)
	require.Equal(t, int32(10), policy.MaximumSeatCount)
	require.Equal(t, int32(10), policy.MaximumInstanceCount)
	require.Equal(t, policy.MaximumInstanceCount, policy.MaximumActiveInstanceCount)
	require.False(t, policy.RequiresInstanceActivation)
	licenses := s.licenseService
	state, err := licenses.GetVerifiedStateUncached(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, int(policy.MaximumSeatCount), state.UserLimit)
	require.Equal(t, int(policy.MaximumInstanceCount), state.InstanceLimit)

	for _, f := range []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW, v1pb.PlanFeature_FEATURE_CUSTOM_ROLES,
		v1pb.PlanFeature_FEATURE_JIT, v1pb.PlanFeature_FEATURE_DATA_CLASSIFICATION,
		v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO,
	} {
		require.NoError(t, licenses.IsFeatureEnabled(ctx, workspace, f))
	}
	for _, f := range []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO, v1pb.PlanFeature_FEATURE_USER_EMAIL_DOMAIN_RESTRICTION,
		v1pb.PlanFeature_FEATURE_SCIM, v1pb.PlanFeature_FEATURE_DIRECTORY_SYNC,
		v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER, v1pb.PlanFeature_FEATURE_CUSTOM_LOGO,
		v1pb.PlanFeature_FEATURE_CUSTOM_MSA, v1pb.PlanFeature_FEATURE_DEDICATED_SUPPORT_WITH_SLA,
	} {
		err := licenses.IsFeatureEnabled(ctx, workspace, f)
		require.ErrorContains(t, err, "unavailable")
		require.NotContains(t, err.Error(), "upgrade")
	}
	instance := &store.InstanceMessage{Workspace: workspace, Metadata: &storepb.Instance{Activation: false}}
	require.True(t, licenses.IsInstanceEffectivelyActivated(ctx, workspace, instance))
	require.NoError(t, licenses.IsFeatureEnabledForInstance(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING, instance))
	require.NoError(t, licenses.IsFeatureEnabledForInstance(ctx, workspace, v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION, instance))

	legacyPlans, err := s.ListPurchasePlans(legacy, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Empty(t, legacyPlans.Msg.Plans)
	plans, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Len(t, plans.Msg.Plans, 1)
	cloud := plans.Msg.Plans[0]
	require.Equal(t, v1pb.PlanType_CLOUD, cloud.Type)
	require.False(t, cloud.SelfServicePurchase)
	require.Len(t, cloud.BillingMethods, 1)
	require.Equal(t, v1pb.BillingInterval_MONTH, cloud.BillingMethods[0].Interval)
	require.Len(t, cloud.Additionals, 1)
	require.True(t, proto.Equal(&v1pb.PurchasePlanAdditional{
		Type: v1pb.PurchasePlanAdditional_USER, UnitPrice: 5000, FreeCount: 10, MinimumCount: 11, MaximumCount: -1,
	}, cloud.Additionals[0]))
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	result, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.True(t, result.Msg.Plans[0].SelfServicePurchase)
	require.True(t, proto.Equal(cloud.Additionals[0], result.Msg.Plans[0].Additionals[0]))
	_, err = s.CreatePurchase(legacy, connect.NewRequest(&v1pb.CreatePurchaseRequest{Plan: v1pb.PlanType_CLOUD}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.UpdatePurchase(legacy, connect.NewRequest(&v1pb.UpdatePurchaseRequest{Plan: v1pb.PlanType_CLOUD}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{Plan: v1pb.PlanType_TEAM}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 10,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = s.UpdatePurchase(ctx, connect.NewRequest(&v1pb.UpdatePurchaseRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.CancelPurchase(ctx, connect.NewRequest(&v1pb.CancelPurchaseRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.GetPaymentInfo(ctx, connect.NewRequest(&v1pb.GetPaymentInfoRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.VerifyCheckoutSession(ctx, connect.NewRequest(&v1pb.VerifyCheckoutSessionRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	billing, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Nil(t, billing)

	// A stale tier record or license must not change the workspace's policy.
	require.NoError(t, s.store.UpdateLicense(ctx, workspace, "invalid"))
	for _, status := range []storepb.SubscriptionPayload_Status{
		storepb.SubscriptionPayload_ACTIVE, storepb.SubscriptionPayload_PAUSED, storepb.SubscriptionPayload_CANCELED,
	} {
		_, err := s.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_TEAM, Status: status})
		require.NoError(t, err)
		current, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.True(t, proto.Equal(initial.Msg, current.Msg))
	}

	cutoff, err := licenses.GetAuditLogRetentionCutoff(ctx, workspace)
	require.NoError(t, err)
	require.NotNil(t, cutoff)
	require.WithinDuration(t, time.Now().AddDate(0, 0, -7), *cutoff, time.Minute)
	audit := NewAuditLogService(s.store, licenses)
	_, err = audit.SearchAuditLogs(ctx, connect.NewRequest(&v1pb.SearchAuditLogsRequest{}))
	require.NoError(t, err)
	_, err = audit.ExportAuditLogs(ctx, connect.NewRequest(&v1pb.ExportAuditLogsRequest{Filter: `method == "GetProject"`, Format: v1pb.ExportFormat_CSV}))
	require.NoError(t, err)
}

func TestCloudSeatsAfterBillingOnlyWrite(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	const workspace = "mixed"
	ctx := createWorkspace(t, workspace)
	payload := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		StripeSubscriptionId: "sub_test", Seat: 20, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	}
	ok, err := s.store.CompareAndSwapCloudSubscription(ctx, workspace, nil, payload)
	require.NoError(t, err)
	require.True(t, ok)
	original, err := s.store.GetSystemSetting(ctx, workspace)
	require.NoError(t, err)
	require.NotEmpty(t, original.License)

	check := func(want int) {
		t.Helper()
		sub, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.EqualValues(t, want, sub.Msg.Entitlements.MaximumSeatCount)
		limit, err := s.licenseService.GetUserLimitUncached(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, want, limit)
		requireSeatGuardLimit(ctx, t, s, want)
	}
	check(20)
	// Older replicas update the billing row but not the signed license.
	for _, tc := range []struct {
		status storepb.SubscriptionPayload_Status
		want   int
	}{
		{storepb.SubscriptionPayload_ACTIVE, 25},
		{storepb.SubscriptionPayload_PAUSED, 10},
		{storepb.SubscriptionPayload_CANCELED, 10},
	} {
		payload.Status, payload.Seat = tc.status, 25
		_, err := s.store.UpsertSubscription(ctx, workspace, payload)
		require.NoError(t, err)
		check(tc.want)
	}
	after, err := s.store.GetSystemSetting(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, original.License, after.License)
}

func TestCloudBillingUnavailable(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	const workspace = "cloud"
	ctx := createWorkspace(t, workspace)
	db := s.store.GetDB()
	_, err := db.ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = $1`, workspace)
	require.NoError(t, err)
	patch := &store.PatchIamPolicyMessage{Workspace: workspace, Member: "users/invited@example.com", Roles: []string{common.FormatRole(store.WorkspaceMemberRole)}}
	_, err = s.store.PatchWorkspaceIamPolicy(ctx, patch)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO subscription(workspace, payload) VALUES ($1, '{"plan":"CLOUD","seat":"invalid"}')`, workspace)
	require.NoError(t, err)
	offers, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Len(t, offers.Msg.Plans, 1)
	require.Equal(t, v1pb.PlanType_CLOUD, offers.Msg.Plans[0].Type)
	require.False(t, offers.Msg.Plans[0].SelfServicePurchase)
	require.NoError(t, s.licenseService.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING))
	instances := &InstanceService{store: s.store, profile: s.profile, licenseService: s.licenseService}
	_, err = instances.createInstanceWithSync(ctx, connect.NewRequest(instanceCapacityRequest("demo")), false)
	require.NoError(t, err)
	patch.Roles = nil
	_, err = s.store.PatchWorkspaceIamPolicy(ctx, patch)
	require.NoError(t, err)
	patch.Roles = []string{common.FormatRole(store.WorkspaceMemberRole)}
	_, err = s.store.PatchWorkspaceIamPolicy(ctx, patch)
	require.ErrorIs(t, err, enterprise.ErrPolicyUnavailable)
	count, err := s.store.CountSeatOccupyingUsers(ctx, workspace)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestCloudIsNotASelfHostedLicense(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, "self-hosted")
	_, err := s.store.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = 'self-hosted'`)
	require.NoError(t, err)
	license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{Plan: "CLOUD", WorkspaceID: "self-hosted", Seats: 20, ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	_, err = s.UploadLicense(ctx, connect.NewRequest(&v1pb.UploadLicenseRequest{License: license}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	resp, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, resp.Msg.Plan)
	plans, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Empty(t, plans.Msg.Plans)
}

func TestUnknownPricingVersion(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	roles := NewRoleService(s.store, s.licenseService)
	grants := &AccessGrantService{store: s.store, licenseService: s.licenseService}
	actuator := NewActuatorService(s.store, s.profile, s.licenseService, nil)
	legacy := createWorkspace(t, "legacy")
	installTestLicense(legacy, t, s.licenseService, "legacy", v1pb.PlanType_TEAM)
	_, err := roles.CreateRole(legacy, connect.NewRequest(&v1pb.CreateRoleRequest{}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.ErrorContains(t, err, "FEATURE_CUSTOM_ROLES")

	ctx := createWorkspace(t, "unknown")
	for _, payload := range []string{`{"pricingVersion":"FUTURE"}`, `{"pricingVersion":99}`} {
		_, err := s.store.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = $1 WHERE resource_id = 'unknown'`, payload)
		require.NoError(t, err)
		_, err = s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = getEffectiveQueryDataPolicy(ctx, s.store, s.licenseService, 0, "project")
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = s.store.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
			Workspace: "unknown", Member: "users/new@example.com", Roles: []string{common.FormatRole(store.WorkspaceMemberRole)},
		})
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(capacityError(err)))

		_, roleErr := roles.CreateRole(ctx, connect.NewRequest(&v1pb.CreateRoleRequest{}))
		_, grantErr := grants.CreateAccessGrant(ctx, connect.NewRequest(&v1pb.CreateAccessGrantRequest{}))
		for _, err := range []error{roleErr, grantErr} {
			require.EqualError(t, err, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable).Error())
		}
		require.Empty(t, actuator.getUnlicensedFeatures(ctx, "unknown", []v1pb.PlanFeature{v1pb.PlanFeature_FEATURE_CUSTOM_ROLES}))
	}
}

func TestLegacyCloudTrialVisibleAcrossReplicas(t *testing.T) {
	writer, createWorkspace := newTestSubscriptionService(t, true)
	const workspace = "legacy"
	ctx := createWorkspace(t, workspace)
	reader, err := enterprise.NewLicenseService(common.ReleaseModeProd, writer.store, true, "")
	require.NoError(t, err)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	writer.licenseService, err = enterprise.NewLicenseService(common.ReleaseModeProd, writer.store, true, string(pemKey))
	require.NoError(t, err)
	setLicenseServicePublicKey(t, reader, &key.PublicKey)
	setLicenseServicePublicKey(t, writer.licenseService, &key.PublicKey)
	before, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, before.Plan)
	license, err := writer.licenseService.CreateLicense(&enterprise.LicenseParams{
		Plan: "ENTERPRISE", WorkspaceID: workspace, Seats: 20, Instances: 10, Trialing: true, ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, writer.store.UpdateLicense(ctx, workspace, license))
	after, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.True(t, after.Trialing)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, after.Plan)
}

func TestSelfHostedTrialExpiry(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, false)
	for _, tc := range []struct {
		name      string
		remaining time.Duration
		want      v1pb.PlanType
		seats     int32
	}{
		{"active", time.Hour, v1pb.PlanType_ENTERPRISE, 35},
		{"expired", -time.Hour, v1pb.PlanType_FREE, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := createWorkspace(t, tc.name)
			license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
				WorkspaceID: tc.name, Plan: "ENTERPRISE", Trialing: true,
				Seats: 35, Instances: 15, ExpiresAt: time.Now().Add(tc.remaining),
			})
			require.NoError(t, err)
			require.NoError(t, s.store.UpdateLicense(ctx, tc.name, license))
			sub, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
			require.NoError(t, err)
			require.Equal(t, tc.want, sub.Msg.Plan)
			require.Equal(t, tc.remaining > 0, sub.Msg.Trialing)
			require.Equal(t, tc.seats, sub.Msg.Entitlements.MaximumSeatCount)
		})
	}
}

func TestInternallyIssuedCloudLicense(t *testing.T) {
	s, create := newTestSubscriptionService(t, true)
	s.profile.StripeAPISecret = "test"
	s.profile.StripeWebhookSecret = "test"
	ctx := create(t, "manual")
	other := create(t, "other")
	_, err := s.store.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = '{"pricingVersion":"CLOUD"}' WHERE resource_id = 'manual'`)
	require.NoError(t, err)
	params := enterprise.LicenseParams{Plan: "CLOUD", WorkspaceID: "manual", Seats: 20, Instances: 99, ExpiresAt: time.Now().Add(time.Hour)}
	token, err := s.licenseService.CreateLicense(&params)
	require.NoError(t, err)
	require.Error(t, s.licenseService.StoreLicense(other, "other", token))
	for _, change := range []func(*enterprise.LicenseParams){
		func(p *enterprise.LicenseParams) { p.WorkspaceID = "" },
		func(p *enterprise.LicenseParams) { p.ExpiresAt = time.Time{} },
		func(p *enterprise.LicenseParams) { p.ExpiresAt = time.Now().Add(-time.Minute) },
		func(p *enterprise.LicenseParams) { p.Trialing = true },
		func(p *enterprise.LicenseParams) { p.Seats = -1 },
	} {
		p := params
		change(&p)
		invalid, err := s.licenseService.CreateLicense(&p)
		require.NoError(t, err)
		require.Error(t, s.licenseService.StoreLicense(ctx, "manual", invalid))
	}
	require.NoError(t, s.store.UpdateLicense(ctx, "manual", token))
	resp, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, resp.Msg.Plan)
	require.Equal(t, int32(20), resp.Msg.Entitlements.MaximumSeatCount)
	require.Equal(t, int32(10), resp.Msg.Entitlements.MaximumInstanceCount)
	require.Equal(t, params.ExpiresAt.Unix(), resp.Msg.ExpiresTime.Seconds)
	requireSeatGuardLimit(ctx, t, s, 20)
	requireSeatGuardLimit(other, t, s, 10)
	offers, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Len(t, offers.Msg.Plans, 1)
	require.False(t, offers.Msg.Plans[0].SelfServicePurchase)
	_, err = s.loadCloudBilling(ctx)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	checkout := &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_CLOUD, CloudCheckoutId: "checkout"}
	ok, err := s.store.CompareAndSwapCloudSubscription(ctx, "manual", nil, checkout)
	require.NoError(t, err)
	require.False(t, ok)

	ok, err = s.store.CompareAndSwapCloudSubscription(other, "other", nil, checkout)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestCloudRejectsLicenseUpload(t *testing.T) {
	forbidStripeRequests(t)
	s, create := newTestSubscriptionService(t, true)
	ctx := create(t, "cloud")
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	tokens := []string{"", "invalid"}
	for _, plan := range []string{"CLOUD", "TEAM", "ENTERPRISE"} {
		token, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
			Plan: plan, WorkspaceID: "cloud", Seats: 20, ExpiresAt: time.Now().Add(time.Hour),
		})
		require.NoError(t, err)
		tokens = append(tokens, token)
	}
	check := func() {
		t.Helper()
		before, err := s.store.GetSystemSetting(ctx, "cloud")
		require.NoError(t, err)
		billing, err := s.store.GetSubscriptionByWorkspace(ctx, "cloud")
		require.NoError(t, err)
		for _, token := range tokens {
			_, err := s.UploadLicense(ctx, connect.NewRequest(&v1pb.UploadLicenseRequest{License: token}))
			require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
		}
		after, err := s.store.GetSystemSetting(ctx, "cloud")
		require.NoError(t, err)
		require.Equal(t, before.License, after.License)
		current, err := s.store.GetSubscriptionByWorkspace(ctx, "cloud")
		require.NoError(t, err)
		require.Equal(t, billing, current)
	}
	check()
	ok, err := s.store.CompareAndSwapCloudSubscription(ctx, "cloud", nil, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, StripeSubscriptionId: "sub_test",
		Seat: 15, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	})
	require.NoError(t, err)
	require.True(t, ok)
	check()
}

func TestCloudCheckoutRequiresSigner(t *testing.T) {
	forbidStripeRequests(t)
	s, create := newTestSubscriptionService(t, true)
	ctx := create(t, "cloud")
	s.profile.StripeAPISecret, s.profile.StripeWebhookSecret = "api", "webhook"
	var err error
	s.licenseService, err = enterprise.NewLicenseService(common.ReleaseModeProd, s.store, true, "")
	require.NoError(t, err)
	offers, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Len(t, offers.Msg.Plans, 1)
	require.False(t, offers.Msg.Plans[0].SelfServicePurchase)
	_, err = s.CreatePurchase(ctx, connect.NewRequest(&v1pb.CreatePurchaseRequest{
		Plan: v1pb.PlanType_CLOUD, Interval: v1pb.BillingInterval_MONTH, Seats: 15,
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	row, err := s.store.GetSubscriptionByWorkspace(ctx, "cloud")
	require.NoError(t, err)
	require.Nil(t, row)
}

func setLicenseServicePublicKey(t *testing.T, service *enterprise.LicenseService, publicKey *rsa.PublicKey) {
	t.Helper()
	licensetest.SetPublicKey(t, service, publicKey)
}

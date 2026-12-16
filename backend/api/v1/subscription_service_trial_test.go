package v1

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestNewTrialLicenseParams(t *testing.T) {
	startedAt := time.Date(2026, time.September, 8, 3, 4, 5, 123, time.FixedZone("test", 8*60*60))
	params := newTrialLicenseParams("workspace-a", startedAt)
	require.Equal(t, v1pb.PlanType_ENTERPRISE.String(), params.Plan)
	require.Equal(t, 20, params.Seats)
	require.Equal(t, 10, params.Instances)
	require.Equal(t, "workspace-a", params.WorkspaceID)
	require.True(t, params.Trialing)
	require.Equal(t, time.Date(2026, time.September, 21, 19, 4, 5, 0, time.UTC), params.ExpiresAt)

	subscription := subscriptionFromTrialParams(params)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, subscription.Plan)
	require.Equal(t, int32(20), subscription.Seats)
	require.Equal(t, int32(10), subscription.Instances)
	require.Equal(t, int32(10), subscription.ActiveInstances)
	require.True(t, subscription.Trialing)
	require.Equal(t, params.ExpiresAt, subscription.ExpiresTime.AsTime())
}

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

func TestSubscriptionServiceEntitlements(t *testing.T) {
	for _, tc := range []struct {
		name string
		saas bool
	}{
		{name: "cloud", saas: true},
		{name: "self-hosted"},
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
			require.Equal(t, v1pb.PlanType_FREE, initial.Msg.Plan)
			require.NotNil(t, initial.Msg.Entitlements)
			require.Nil(t, free.Entitlements)

			license, err := licenses.CreateLicense(&enterprise.LicenseParams{
				Plan:        v1pb.PlanType_TEAM.String(),
				WorkspaceID: workspace,
				Seats:       12,
				Instances:   10,
			})
			require.NoError(t, err)
			var etag string
			if tc.saas {
				require.NoError(t, licenses.StoreLicense(ctx, workspace, license))
				billing, err := service.store.UpsertSubscription(ctx, workspace, &storepb.SubscriptionPayload{
					Plan:   storepb.SubscriptionPayload_TEAM,
					Status: storepb.SubscriptionPayload_ACTIVE,
				})
				require.NoError(t, err)
				etag = billing.Etag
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
			require.Equal(t, etag, current.Msg.Etag)
			require.Nil(t, cached.Entitlements)
			require.Empty(t, cached.Etag)
		})
	}
}

func TestCloudPricingPreview(t *testing.T) {
	t.Setenv("STRIPE_PROMOTION_CODE_TEAM_MONTH", "")
	t.Setenv("STRIPE_PROMOTION_CODE_TEAM_YEAR", "")
	s, createWorkspace := newTestSubscriptionServiceForMode(t, true, common.ReleaseModeDev)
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
		{name: "paused", status: storepb.SubscriptionPayload_PAUSED, want: v1pb.PlanType_FREE},
		{name: "renewing", status: storepb.SubscriptionPayload_ACTIVE, license: v1pb.PlanType_TEAM, expired: true, want: v1pb.PlanType_FREE},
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
			require.NotEmpty(t, offers.Msg.Plans)
			offer := offers.Msg.Plans[0]
			require.Len(t, offer.Additionals, 1)
			if tc.want == v1pb.PlanType_CLOUD {
				require.Len(t, offers.Msg.Plans, 1)
				require.Equal(t, v1pb.PlanType_CLOUD, offer.Type)
				require.Equal(t, int32(5000), offer.Additionals[0].UnitPrice)
				require.Equal(t, int32(10), sub.Msg.Entitlements.MaximumSeatCount)
				require.Equal(t, int32(10), sub.Msg.Entitlements.MaximumInstanceCount)
			} else {
				require.Equal(t, v1pb.PlanType_TEAM, offer.Type)
				require.Equal(t, int32(2000), offer.Additionals[0].UnitPrice)
				if tc.want != v1pb.PlanType_FREE {
					require.Equal(t, int32(17), sub.Msg.Seats)
					require.Equal(t, int32(14), sub.Msg.Instances)
					require.Equal(t, tc.trial, sub.Msg.Trialing)
				}
			}
			state, err := s.licenseService.GetVerifiedStateUncached(ctx, tc.name)
			require.NoError(t, err)
			require.Equal(t, int(sub.Msg.Entitlements.MaximumSeatCount), state.UserLimit)
		})
	}
}

func TestCloudPreviewCapacity(t *testing.T) {
	s, createWorkspace := newTestSubscriptionServiceForMode(t, true, common.ReleaseModeDev)
	const id = "existing"
	ctx := createWorkspace(t, id)
	members := &storepb.Binding{Role: common.FormatRole(store.WorkspaceMemberRole)}
	setMembers := func(n int) error {
		members.Members = nil
		for i := range n {
			members.Members = append(members.Members, fmt.Sprintf("users/invite%d@example.com", i))
		}
		_, _, err := s.store.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
			Workspace: id, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(id),
			Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{members}},
		})
		return err
	}
	license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{
		WorkspaceID: id, Plan: "TEAM", Seats: 15, Instances: 12,
	})
	require.NoError(t, err)
	require.NoError(t, s.store.UpdateLicense(ctx, id, license))
	before, err := s.licenseService.LoadEffectiveSubscription(ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, before.Plan)
	require.NoError(t, setMembers(12))
	require.NoError(t, s.store.UpdateLicense(ctx, id, ""))
	after, err := s.licenseService.LoadEffectiveSubscription(ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, after.Plan)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(capacityError(setMembers(13))))
	count, err := s.store.CountSeatOccupyingUsers(ctx, id)
	require.NoError(t, err)
	require.Equal(t, 12, count)
	require.NoError(t, setMembers(11))
	require.NoError(t, setMembers(10))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(capacityError(setMembers(11))))
	require.NoError(t, s.store.DeleteCloudWorkspace(ctx, id))
}

func TestWorkspacePricingVersion(t *testing.T) {
	s, createWorkspace := newTestSubscriptionService(t, true)
	legacy := createWorkspace(t, "legacy")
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

	members := &storepb.Binding{Role: common.FormatRole(store.WorkspaceMemberRole)}
	for i := range 10 {
		members.Members = append(members.Members, fmt.Sprintf("users/member%d@example.com", i))
	}
	setMembers := func(ctx context.Context, id string) error {
		_, _, err := s.store.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
			Workspace: id, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(id),
			Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{members}},
		})
		return err
	}
	require.NoError(t, setMembers(ctx, workspace))
	members.Members = append(members.Members, "users/eleventh@example.com")
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(capacityError(setMembers(ctx, workspace))))
	require.NoError(t, setMembers(legacy, "legacy"))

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
	require.Len(t, legacyPlans.Msg.Plans, 2)
	team := legacyPlans.Msg.Plans[0]
	require.Equal(t, v1pb.PlanType_TEAM, team.Type)
	require.True(t, team.SelfServicePurchase)
	require.Len(t, team.Additionals, 1)
	require.Equal(t, int32(2000), team.Additionals[0].UnitPrice)
	require.Zero(t, team.Additionals[0].FreeCount)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, legacyPlans.Msg.Plans[1].Type)
	plans, err := s.ListPurchasePlans(ctx, connect.NewRequest(&v1pb.ListPurchasePlansRequest{}))
	require.NoError(t, err)
	require.Len(t, plans.Msg.Plans, 1)
	cloud := plans.Msg.Plans[0]
	require.Equal(t, v1pb.PlanType_CLOUD, cloud.Type)
	require.True(t, cloud.SelfServicePurchase)
	require.Len(t, cloud.BillingMethods, 1)
	require.Equal(t, v1pb.BillingInterval_MONTH, cloud.BillingMethods[0].Interval)
	require.Len(t, cloud.Additionals, 1)
	require.True(t, proto.Equal(&v1pb.PurchasePlanAdditional{
		Type: v1pb.PurchasePlanAdditional_USER, UnitPrice: 5000, FreeCount: 10, MinimumCount: 11, MaximumCount: -1,
	}, cloud.Additionals[0]))
	_, err = s.CreatePurchase(legacy, connect.NewRequest(&v1pb.CreatePurchaseRequest{Plan: v1pb.PlanType_CLOUD}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.UpdatePurchase(legacy, connect.NewRequest(&v1pb.UpdatePurchaseRequest{Plan: v1pb.PlanType_CLOUD}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = s.StartTrial(ctx, connect.NewRequest(&v1pb.StartTrialRequest{}))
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
		licenses.InvalidateCache(workspace)
		current, err := s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.True(t, proto.Equal(initial.Msg, current.Msg))
	}

	audit := NewAuditLogService(s.store, licenses)
	_, err = audit.SearchAuditLogs(ctx, connect.NewRequest(&v1pb.SearchAuditLogsRequest{}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err), "an undecided audit window must not mean unlimited visibility")
	_, err = audit.ExportAuditLogs(ctx, connect.NewRequest(&v1pb.ExportAuditLogsRequest{Filter: `method == "GetProject"`}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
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
	license, err := s.licenseService.CreateLicense(&enterprise.LicenseParams{Plan: "CLOUD", WorkspaceID: "self-hosted"})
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
	roles := NewRoleService(s.store, nil, s.licenseService)
	grants := &AccessGrantService{store: s.store, licenseService: s.licenseService}
	actuator := NewActuatorService(s.store, s.profile, s.licenseService, nil)
	_, err := roles.CreateRole(createWorkspace(t, "free"), connect.NewRequest(&v1pb.CreateRoleRequest{}))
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
		_, err = s.StartTrial(ctx, connect.NewRequest(&v1pb.StartTrialRequest{}))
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
	require.Equal(t, v1pb.PlanType_FREE, before.Plan)
	_, err = writer.StartTrial(ctx, connect.NewRequest(&v1pb.StartTrialRequest{}))
	require.NoError(t, err)
	after, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.True(t, after.Trialing)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, after.Plan)
}

func TestSubscriptionServiceStartTrial(t *testing.T) {
	service, createWorkspace := newTestSubscriptionService(t, true)
	stores := service.store
	licenseService := service.licenseService

	t.Run("starts ENTERPRISE trial", func(t *testing.T) {
		requestContext := createWorkspace(t, "starts-enterprise-trial")
		response, err := service.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_ENTERPRISE, response.Msg.Plan)
		require.Equal(t, int32(20), response.Msg.Seats)
		require.Equal(t, int32(10), response.Msg.Instances)
		require.Equal(t, int32(20), response.Msg.GetEntitlements().GetMaximumSeatCount())
		require.Equal(t, int32(10), response.Msg.GetEntitlements().GetMaximumInstanceCount())
		require.True(t, response.Msg.Trialing)
		require.WithinDuration(t, time.Now().Add(14*24*time.Hour), response.Msg.ExpiresTime.AsTime(), 5*time.Second)

		setting, err := stores.GetSystemSettingUncached(requestContext, "starts-enterprise-trial")
		require.NoError(t, err)
		require.NotEmpty(t, setting.License)
		stored, err := licenseService.LoadSubscriptionFromDB(requestContext, "starts-enterprise-trial")
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_ENTERPRISE, stored.Plan)
		require.True(t, stored.Trialing)
		billingSubscription, err := stores.GetSubscriptionByWorkspace(requestContext, "starts-enterprise-trial")
		require.NoError(t, err)
		require.Nil(t, billingSubscription, "a trial must not create Stripe subscription history")

		current, err := service.GetSubscription(requestContext, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_ENTERPRISE, current.Msg.Plan)
		require.True(t, current.Msg.Trialing)
		require.True(t, proto.Equal(response.Msg.Entitlements, current.Msg.Entitlements))

		_, err = service.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	})

	t.Run("rejects subscription history", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			payload *storepb.SubscriptionPayload
		}{
			{name: "active", payload: &storepb.SubscriptionPayload{Status: storepb.SubscriptionPayload_ACTIVE}},
			{name: "paused", payload: &storepb.SubscriptionPayload{Status: storepb.SubscriptionPayload_PAUSED}},
			{name: "canceled", payload: &storepb.SubscriptionPayload{Status: storepb.SubscriptionPayload_CANCELED}},
			{name: "unspecified", payload: &storepb.SubscriptionPayload{}},
			{name: "expired", payload: &storepb.SubscriptionPayload{
				Status:    storepb.SubscriptionPayload_ACTIVE,
				ExpiresAt: timestamppb.New(time.Now().Add(-time.Hour)),
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				workspace := "subscription-history-" + tc.name
				requestContext := createWorkspace(t, workspace)
				_, err := stores.UpsertSubscription(requestContext, workspace, tc.payload)
				require.NoError(t, err)

				_, err = service.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			})
		}
	})

	t.Run("rejects expired trial", func(t *testing.T) {
		requestContext := createWorkspace(t, "expired-trial")
		license, err := licenseService.CreateLicense(&enterprise.LicenseParams{
			Plan:        v1pb.PlanType_TEAM.String(),
			WorkspaceID: "expired-trial",
			Trialing:    true,
			ExpiresAt:   time.Now().Add(-time.Hour),
		})
		require.NoError(t, err)
		require.NoError(t, stores.UpdateLicense(requestContext, "expired-trial", license))

		_, err = service.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	})

	t.Run("rejects invalid stored license", func(t *testing.T) {
		requestContext := createWorkspace(t, "invalid-license")
		require.NoError(t, stores.UpdateLicense(requestContext, "invalid-license", "not-a-license"))

		_, err := service.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})

	t.Run("rejects self-host", func(t *testing.T) {
		requestContext := createWorkspace(t, "self-host")
		selfHostService := NewSubscriptionService(&config.Profile{}, stores, licenseService)
		_, err := selfHostService.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	})

	t.Run("starts trial in SaaS development", func(t *testing.T) {
		requestContext := createWorkspace(t, "saas-development")
		developmentService := NewSubscriptionService(&config.Profile{SaaS: true, Mode: common.ReleaseModeDev}, stores, licenseService)
		response, err := developmentService.StartTrial(requestContext, connect.NewRequest(&v1pb.StartTrialRequest{}))
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_ENTERPRISE, response.Msg.Plan)
		require.True(t, response.Msg.Trialing)
	})

	t.Run("rejects license upload in SaaS production", func(t *testing.T) {
		requestContext := createWorkspace(t, "saas-production-upload")
		_, err := service.UploadLicense(requestContext, connect.NewRequest(&v1pb.UploadLicenseRequest{}))
		require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	})
}

func setLicenseServicePublicKey(t *testing.T, service *enterprise.LicenseService, publicKey *rsa.PublicKey) {
	t.Helper()
	field := reflect.ValueOf(service).Elem().FieldByName("config")
	licenseConfig, ok := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface().(*enterprise.Config)
	require.True(t, ok)
	licenseConfig.PublicKey = publicKey
}

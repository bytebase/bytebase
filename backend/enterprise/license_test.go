package enterprise

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func newTestLicenseService(t *testing.T, sub *v1pb.Subscription) *LicenseService {
	t.Helper()
	const workspace = "test-workspace"
	_, st, _ := testcontainer.NewMetadataDB(t)
	_, err := st.CreateWorkspace(t.Context(), &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	require.NoError(t, st.UpdateLicense(t.Context(), workspace, "test-license"))
	s := &LicenseService{
		store: st,
		cache: expirable.NewLRU[string, *v1pb.Subscription](8, nil, time.Minute),
	}
	s.cache.Add(licenseCacheKey(workspace, "test-license"), sub)
	return s
}

func TestSubscriptionEntitlementParity(t *testing.T) {
	const workspace = "test-workspace"
	limit := func(count int32) int {
		if count == -1 {
			return math.MaxInt
		}
		return int(count)
	}
	tests := []struct {
		name                        string
		sub                         *v1pb.Subscription
		seats, instances, auditDays int32
		scheduledSync               bool
	}{
		{
			name: "free", sub: &v1pb.Subscription{Plan: v1pb.PlanType_FREE},
			seats: 20, instances: 10,
		},
		{
			name: "legacy team", sub: &v1pb.Subscription{Plan: v1pb.PlanType_TEAM},
			seats: -1, instances: 10, auditDays: 7, scheduledSync: true,
		},
		{
			name: "team overrides", sub: &v1pb.Subscription{Plan: v1pb.PlanType_TEAM, Seats: 8, Instances: 12, ActiveInstances: 12},
			seats: 8, instances: 12, auditDays: 7, scheduledSync: true,
		},
		{
			name: "enterprise split", sub: &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, Seats: 25, Instances: 50, ActiveInstances: 20},
			seats: 25, instances: 50, auditDays: -1, scheduledSync: true,
		},
		{
			name: "enterprise licensed count alone", sub: &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, ActiveInstances: 20},
			seats: -1, instances: -1, auditDays: -1, scheduledSync: true,
		},
		{
			name: "enterprise unlimited", sub: &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, ActiveInstances: -1},
			seats: -1, instances: -1, auditDays: -1, scheduledSync: true,
		},
	}
	for _, deployment := range []string{"self-hosted", "cloud"} {
		for _, tt := range tests {
			t.Run(deployment+"/"+tt.name, func(t *testing.T) {
				ctx := t.Context()
				s := newTestLicenseService(t, tt.sub)
				s.saas = deployment == "cloud"
				sub, err := s.LoadEffectiveSubscription(ctx, workspace)
				require.NoError(t, err)
				got := s.SubscriptionWithEntitlements(sub)
				policy := got.GetEntitlements()
				require.NotNil(t, policy)
				require.Equal(t, tt.seats, policy.MaximumSeatCount)
				require.Equal(t, tt.instances, policy.MaximumInstanceCount)
				require.Equal(t, tt.sub.ActiveInstances, got.ActiveInstances)
				require.Equal(t, tt.scheduledSync, policy.ScheduledInstanceSync)
				require.Equal(t, tt.auditDays, policy.AuditLogRetentionDays)
				resolved, err := s.Entitlements(ctx, workspace)
				require.NoError(t, err)
				require.Equal(t, limit(tt.seats), resolved.UserLimit)
				require.Equal(t, limit(tt.instances), resolved.InstanceLimit)
				require.Equal(t, tt.scheduledSync, resolved.ScheduledInstanceSync())
				require.Equal(t, tt.scheduledSync, s.ScheduledInstanceSync(ctx, workspace))

				require.NoError(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_SYNC_TIME))
				minimum := make(map[v1pb.PlanFeature]v1pb.PlanType)
				for _, r := range policy.Requirements {
					minimum[r.Feature] = r.MinimumPlan
				}
				if tt.sub.Plan == v1pb.PlanType_FREE {
					target := v1pb.PlanType_ENTERPRISE
					require.Equal(t, target, minimum[v1pb.PlanFeature_FEATURE_AUDIT_LOG])
					require.NotContains(t, policy.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG)
					require.ErrorContains(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_AUDIT_LOG), target.String()+" feature")
				} else {
					require.NotContains(t, minimum, v1pb.PlanFeature_FEATURE_AUDIT_LOG)
				}
				if tt.sub.Plan != v1pb.PlanType_ENTERPRISE {
					require.Equal(t, v1pb.PlanType_ENTERPRISE, minimum[v1pb.PlanFeature_FEATURE_DATA_MASKING])
					require.NotContains(t, policy.Features, v1pb.PlanFeature_FEATURE_DATA_MASKING)
					require.ErrorContains(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING), "ENTERPRISE feature")
				} else {
					require.Empty(t, minimum)
				}
			})
		}
	}
}

func TestSubscriptionWithEntitlementsIsolatedResponses(t *testing.T) {
	sub := &v1pb.Subscription{
		Plan:        v1pb.PlanType_TEAM,
		ExpiresTime: timestamppb.New(time.Now().Add(time.Hour)),
		Trialing:    true,
		Seats:       12,
	}
	s := &LicenseService{}
	original := proto.CloneOf(sub)
	first := s.SubscriptionWithEntitlements(sub)
	second := s.SubscriptionWithEntitlements(sub)
	want := proto.CloneOf(second)
	require.Equal(t, original.ExpiresTime.AsTime(), first.GetExpiresTime().AsTime())
	require.NotEmpty(t, first.GetEntitlements().GetFeatures())
	require.NotEmpty(t, first.Entitlements.Requirements)
	first.Seats++
	first.ExpiresTime.Seconds++
	first.Entitlements.Features[0] = v1pb.PlanFeature_FEATURE_UNSPECIFIED
	first.Entitlements.Requirements[0].MinimumPlan = v1pb.PlanType_PLAN_TYPE_UNSPECIFIED
	require.True(t, proto.Equal(original, sub))
	require.True(t, proto.Equal(want, second))
}

func TestCreateLicenseUsesEqualInstanceClaims(t *testing.T) {
	claims := newLicenseClaims(&LicenseParams{
		Plan:        v1pb.PlanType_ENTERPRISE.String(),
		Seats:       5,
		Instances:   10,
		WorkspaceID: "test-workspace",
	})
	if claims.Instances != 10 {
		t.Fatalf("Instances = %d, want 10", claims.Instances)
	}
	if claims.ActiveInstances != 10 {
		t.Fatalf("ActiveInstances = %d, want 10", claims.ActiveInstances)
	}
}

func TestNewLicenseClaimsPropagatesTrialing(t *testing.T) {
	trial := newLicenseClaims(&LicenseParams{Plan: v1pb.PlanType_TEAM.String(), Trialing: true})
	require.True(t, trial.Trialing)

	paid := newLicenseClaims(&LicenseParams{Plan: v1pb.PlanType_TEAM.String()})
	require.False(t, paid.Trialing)
}

func TestParseLicenseExpiredIsInvalid(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	service := &LicenseService{
		config: &Config{
			PublicKey:  &privateKey.PublicKey,
			PrivateKey: privateKey,
			Version:    keyID,
			Issuer:     issuer,
			Audience:   audience,
		},
	}
	license, err := service.CreateLicense(&LicenseParams{
		Plan:      v1pb.PlanType_TEAM.String(),
		ExpiresAt: time.Now().Add(-time.Hour),
	})
	require.NoError(t, err)

	err = service.validateLicense(license, "test-workspace")
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

func TestLoadSubscriptionFromDB(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	_, stores, _ := testcontainer.NewMetadataDB(t)

	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default')`)
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_SYSTEM,
		Workspace: "default",
		Value:     &storepb.SystemSetting{},
	})
	require.NoError(t, err)

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	service := &LicenseService{
		store: stores,
		config: &Config{
			PublicKey:  &privateKey.PublicKey,
			PrivateKey: privateKey,
			Version:    keyID,
			Issuer:     issuer,
			Audience:   audience,
		},
		cache: expirable.NewLRU[string, *v1pb.Subscription](8, nil, time.Minute),
	}

	stored, err := service.LoadSubscriptionFromDB(ctx, "default")
	require.NoError(t, err)
	require.Nil(t, stored)
	effective, err := service.LoadEffectiveSubscription(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, effective.Plan)

	expiresAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	license, err := service.CreateLicense(&LicenseParams{
		Plan:        v1pb.PlanType_TEAM.String(),
		WorkspaceID: "default",
		Trialing:    true,
		ExpiresAt:   expiresAt,
	})
	require.NoError(t, err)
	require.NoError(t, stores.UpdateLicense(ctx, "default", license))

	stored, err = service.LoadSubscriptionFromDB(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, stored.Plan)
	require.True(t, stored.Trialing)
	require.Equal(t, expiresAt, stored.ExpiresTime.AsTime())

	effective, err = service.LoadEffectiveSubscription(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, effective.Plan)
	require.Equal(t, expiresAt, effective.ExpiresTime.AsTime())
	response := service.SubscriptionWithEntitlements(effective)
	require.Equal(t, expiresAt, response.GetExpiresTime().AsTime())
	require.Equal(t, int32(20), response.GetEntitlements().GetMaximumSeatCount())
	require.NotContains(t, response.Entitlements.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG)

	// A second read of the same license does not verify it again.
	cached, err := service.LoadSubscriptionFromDB(ctx, "default")
	require.NoError(t, err)
	require.Same(t, stored, cached)
	before, err := stores.GetSystemSetting(ctx, "default")
	require.NoError(t, err)
	require.NoError(t, stores.UpdateLicense(ctx, "default", "not-a-license"))
	require.Equal(t, license, before.License)
	_, err = service.LoadSubscriptionFromDB(ctx, "default")
	require.Error(t, err)
	effective, err = service.LoadEffectiveSubscription(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, effective.Plan)
}

func TestLicenseReplacementAcrossReplicas(t *testing.T) {
	ctx := t.Context()
	const workspace = "default"
	_, st, dsn := testcontainer.NewMetadataDB(t)
	_, err := st.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	replica, err := store.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, replica.Close()) })
	writer, err := NewLicenseService(common.ReleaseModeDev, st, false, "")
	require.NoError(t, err)
	reader, err := NewLicenseService(common.ReleaseModeDev, replica, false, "")
	require.NoError(t, err)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	writer.config.PrivateKey = key
	writer.config.PublicKey = &key.PublicKey
	reader.config.PublicKey = &key.PublicKey
	issue := func(plan v1pb.PlanType, instances int) string {
		t.Helper()
		token, err := writer.CreateLicense(&LicenseParams{Plan: plan.String(), WorkspaceID: workspace, Instances: instances})
		require.NoError(t, err)
		require.NoError(t, writer.StoreLicense(ctx, workspace, token))
		return token
	}

	previous := issue(v1pb.PlanType_TEAM, 3)
	first, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, first.Plan)
	require.Equal(t, int32(3), first.ActiveInstances)
	require.Error(t, reader.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW))

	current := issue(v1pb.PlanType_ENTERPRISE, 12)
	next, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, next.Plan)
	require.Equal(t, int32(12), next.ActiveInstances)
	require.NoError(t, reader.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW))

	// Finish verification of the previous snapshot after the replacement is cached.
	reader.cache.Remove(licenseCacheKey(workspace, previous))
	_, err = reader.parseStoredLicense(previous, workspace, false)
	require.NoError(t, err)
	cached, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.Same(t, next, cached)
	_, err = reader.parseStoredLicense(current, "other", false)
	require.ErrorIs(t, err, errInvalidLicense)

	require.True(t, reader.ScheduledInstanceSync(ctx, workspace))
	require.NoError(t, writer.StoreLicense(ctx, workspace, ""))
	require.False(t, reader.ScheduledInstanceSync(ctx, workspace))
	free, err := reader.LoadEffectiveSubscription(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, free.Plan)
	require.Error(t, reader.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW))
}

func TestCloudTermsCoalesceAfterInFlightRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads cloudTermsReads
		first := make(chan struct{})
		second := make(chan struct{})
		calls := 0
		read := func(_ context.Context, workspace string) (*store.CapacityTerms, error) {
			if workspace != "cloud" {
				return nil, ErrPolicyUnavailable
			}
			calls++
			if calls == 1 {
				<-first
				return &store.CapacityTerms{License: "old"}, nil
			}
			<-second
			return &store.CapacityTerms{Cloud: true}, nil
		}
		const waiters = 10
		results := make(chan *store.CapacityTerms, waiters+1)
		load := func() {
			terms, err := reads.get(t.Context(), "cloud", read)
			if err != nil {
				t.Error(err)
			}
			results <- terms
		}
		go load()
		synctest.Wait()
		other, err := reads.get(t.Context(), "other", read)
		require.ErrorIs(t, err, ErrPolicyUnavailable)
		require.Nil(t, other)
		for range waiters {
			go load()
		}
		synctest.Wait()
		close(first)
		synctest.Wait()
		require.Equal(t, "old", (<-results).License)
		close(second)
		synctest.Wait()
		for range waiters {
			require.True(t, (<-results).Cloud)
		}
		require.Equal(t, 2, calls)
		load()
		require.Equal(t, 3, calls)
	})
}

func TestCloudSeatLifecycleAcrossReplicas(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	const workspace = "cloud"
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspace,
		Payload:    &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
	}, "admin@example.com")
	require.NoError(t, err)
	reader, err := NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	reader.config.PublicKey = &key.PublicKey
	reader.config.PrivateKey = key

	check := func(want int32) {
		t.Helper()
		sub, err := reader.LoadEffectiveSubscription(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, v1pb.PlanType_CLOUD, sub.Plan)
		require.Nil(t, sub.ExpiresTime)
		require.Equal(t, want, sub.Seats)
		require.Equal(t, int32(10), sub.Instances)
		require.Equal(t, int32(10), sub.ActiveInstances)
		require.Nil(t, sub.Entitlements)
		policy, err := reader.Entitlements(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, int(want), policy.UserLimit)
		require.True(t, policy.HasFeature(v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW))
		state, err := reader.GetVerifiedStateUncached(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, &VerifiedState{UserLimit: int(want), InstanceLimit: 10}, state)
	}

	check(10)
	now := time.Now()
	payload := &storepb.SubscriptionPayload{
		Plan:          storepb.SubscriptionPayload_CLOUD,
		Interval:      storepb.SubscriptionPayload_MONTH,
		Seat:          16,
		InstanceCount: 99,
		ExpiresAt:     timestamppb.New(now.Add(time.Hour)),
	}
	update := func(want int32) {
		t.Helper()
		current, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
		require.NoError(t, err)
		ok, err := stores.CompareAndSwapCloudSubscription(ctx, workspace, current, payload)
		require.NoError(t, err)
		require.True(t, ok)
		check(want)
	}
	update(10)
	payload.Status = storepb.SubscriptionPayload_ACTIVE
	update(10)
	payload.StripeSubscriptionId = "sub_test"
	update(16)
	payload.PendingSeat = 12
	update(16)
	payload.ExpiresAt = timestamppb.New(now.Add(-23 * time.Hour))
	update(16)
	payload.CloudOrder = &storepb.SubscriptionPayload_CloudOrder{Id: "reduction", EffectiveTime: payload.ExpiresAt}
	update(12)
	payload.CloudCancelAtPeriodEnd = true
	update(10)
	payload.CloudCancelAtPeriodEnd = false
	update(12)
	payload.PendingSeat = 20
	update(16)
	payload.PendingSeat = 0
	update(16)
	payload.ExpiresAt = timestamppb.New(now.Add(-25 * time.Hour))
	update(10)
	payload.ExpiresAt = nil
	update(10)
	payload.ExpiresAt = timestamppb.New(now.Add(time.Hour))
	payload.Seat = 25
	update(25)
	payload.Status = storepb.SubscriptionPayload_PAUSED
	update(10)
	payload.Status = storepb.SubscriptionPayload_CANCELED
	update(10)
	payload.Status = storepb.SubscriptionPayload_ACTIVE
	payload.Plan = storepb.SubscriptionPayload_TEAM
	_, err = stores.UpsertSubscription(ctx, workspace, payload)
	require.NoError(t, err)
	check(10)
}

func TestCloudFeatureChecksDoNotReadBilling(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	s, err := NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	const workspace = "cloud"
	_, err = stores.GetDB().ExecContext(ctx, `INSERT INTO workspace(resource_id,payload) VALUES ('cloud','{"pricingVersion":"CLOUD"}')`)
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `INSERT INTO subscription(workspace,payload) VALUES ('cloud','{"seat":"malformed"}')`)
	require.NoError(t, err)
	_, err = s.Entitlements(ctx, workspace)
	require.ErrorIs(t, err, ErrPolicyUnavailable)
	_, err = s.GetUserLimitUncached(ctx, workspace)
	require.ErrorIs(t, err, ErrPolicyUnavailable)
	require.NoError(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_CUSTOM_ROLES))
	require.NoError(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING))
	require.True(t, s.ScheduledInstanceSync(ctx, workspace))
}

func TestPricingReadFailure(t *testing.T) {
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO workspace(resource_id,payload) VALUES ('cloud','{"pricingVersion":"CLOUD"}')`)
	require.NoError(t, err)
	s, err := NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	deadline, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	verify := func() {
		t.Helper()
		sub, err := s.LoadEffectiveSubscription(deadline, "cloud")
		require.Nil(t, sub)
		require.ErrorIs(t, err, ErrPolicyUnavailable)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, ErrPolicyUnavailable, s.IsFeatureEnabled(deadline, "cloud", v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW))
		require.Equal(t, ErrPolicyUnavailable, s.IsFeatureEnabled(deadline, "cloud", v1pb.PlanFeature_FEATURE_DATA_MASKING))
		require.False(t, s.ScheduledInstanceSync(deadline, "cloud"))
	}
	verify()
	sub, err := s.LoadEffectiveSubscription(t.Context(), "cloud")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_CLOUD, sub.Plan)
	verify()
}

func TestVerifiedStateBeforeWorkspaceCreation(t *testing.T) {
	_, stores, _ := testcontainer.NewMetadataDB(t)
	s, err := NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	workspaceID, err := stores.GetWorkspaceID(t.Context())
	require.NoError(t, err)
	require.Empty(t, workspaceID)

	state, err := s.GetVerifiedStateUncached(t.Context(), workspaceID)
	require.NoError(t, err)
	require.Equal(t, &VerifiedState{UserLimit: 20, InstanceLimit: 10}, state)

	_, err = s.GetVerifiedStateUncached(t.Context(), "missing")
	require.Error(t, err)
	_, err = s.LoadEffectiveSubscription(t.Context(), workspaceID)
	require.ErrorIs(t, err, ErrPolicyUnavailable)
}

func TestGetUserLimitUncached(t *testing.T) {
	ctx := context.Background()
	_, s, _ := testcontainer.NewMetadataDB(t)

	t.Cleanup(func() { s.Close() })

	// Sign licenses with a test-only keypair so finite and expired licenses can
	// be exercised.
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	publicKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&privateKey.PublicKey)})
	publicKey, err := jwt.ParseRSAPublicKeyFromPEM(publicKeyPEM)
	require.NoError(t, err)
	licenseService := &LicenseService{
		store: s,
		config: &Config{
			PublicKey:  publicKey,
			PrivateKey: privateKey,
			Version:    keyID,
			Issuer:     issuer,
			Audience:   audience,
		},
		cache: expirable.NewLRU[string, *v1pb.Subscription](8, nil, time.Minute),
	}
	licenseService.replicaCache.Store(&replicaCacheState{replicaCount: 1, loadedAt: time.Now()})

	// No workspace: the Free plan limit applies.
	limit, err := licenseService.GetUserLimitUncached(ctx, "")
	require.NoError(t, err)
	require.Equal(t, 20, limit)

	// Workspace without a license: the Free plan limit applies.
	_, err = s.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "ws-a"}, "admin@example.com")
	require.NoError(t, err)
	limit, err = licenseService.GetUserLimitUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.Equal(t, 20, limit)

	storeLicense := func(t *testing.T, params *LicenseParams) {
		t.Helper()
		token, err := licenseService.CreateLicense(params)
		require.NoError(t, err)
		require.NoError(t, s.UpdateLicense(ctx, "ws-a", token))
	}

	// Finite Enterprise license: the seat claim wins.
	storeLicense(t, &LicenseParams{
		Plan: v1pb.PlanType_ENTERPRISE.String(), Seats: 100, WorkspaceID: "ws-a",
	})
	limit, err = licenseService.GetUserLimitUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.Equal(t, 100, limit)
	state, err := licenseService.GetVerifiedStateUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.Nil(t, state.ExpiresAt)
	require.Equal(t, 100, state.UserLimit)
	require.Equal(t, math.MaxInt, state.InstanceLimit)

	// Legacy Enterprise license without a seat claim: unlimited.
	storeLicense(t, &LicenseParams{
		Plan: v1pb.PlanType_ENTERPRISE.String(), Seats: 0, WorkspaceID: "ws-a",
	})
	limit, err = licenseService.GetUserLimitUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.Equal(t, math.MaxInt, limit)

	// Expired Enterprise license: falls back to the Free plan limit.
	expiresAt := time.Now().Add(-time.Hour)
	storeLicense(t, &LicenseParams{
		Plan: v1pb.PlanType_ENTERPRISE.String(), Seats: 100, WorkspaceID: "ws-a",
		ExpiresAt: expiresAt,
	})
	limit, err = licenseService.GetUserLimitUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.Equal(t, 20, limit)
	state, err = licenseService.GetVerifiedStateUncached(ctx, "ws-a")
	require.NoError(t, err)
	require.WithinDuration(t, expiresAt, *state.ExpiresAt, time.Second)
	require.Equal(t, 20, state.UserLimit)
	require.Equal(t, 10, state.InstanceLimit)

	require.NoError(t, s.UpdateLicense(ctx, "ws-a", "not-a-license"))
	_, err = licenseService.GetVerifiedStateUncached(ctx, "ws-a")
	require.Error(t, err)
}

func TestReplicaLimitBeforeWorkspaceCreation(t *testing.T) {
	_, stores, _ := testcontainer.NewMetadataDB(t)
	s, err := NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	require.NoError(t, s.CheckReplicaLimit(t.Context()))
}

func TestCheckReplicaLimit(t *testing.T) {
	require.NoError(t, checkReplicaLimit(1))
	err := checkReplicaLimit(3)
	var limit *ReplicaLimitError
	require.ErrorAs(t, err, &limit)
	require.Equal(t, 3, limit.Count)
	require.EqualError(
		t,
		err,
		"multiple Bytebase server replicas detected (3) sharing the metadata database, but HA is not enabled in license; scale Bytebase server down to 1 replica or upgrade to an HA license",
	)
}

package enterprise

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func newTestLicenseService(sub *v1pb.Subscription) *LicenseService {
	s := &LicenseService{
		cache: expirable.NewLRU[string, *v1pb.Subscription](8, nil, time.Minute),
	}
	s.cache.Add(licenseCacheKey("test-workspace"), sub)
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
		name                                string
		sub                                 *v1pb.Subscription
		seats, instances, active, auditDays int32
		requiresActivation                  bool
	}{
		{
			name: "free", sub: &v1pb.Subscription{Plan: v1pb.PlanType_FREE},
			seats: 20, instances: 10,
		},
		{
			name: "legacy team", sub: &v1pb.Subscription{Plan: v1pb.PlanType_TEAM},
			seats: -1, instances: 10, auditDays: 7, requiresActivation: true,
		},
		{
			name: "team overrides", sub: &v1pb.Subscription{Plan: v1pb.PlanType_TEAM, Seats: 8, Instances: 12, ActiveInstances: 12},
			seats: 8, instances: 12, active: 12, auditDays: 7,
		},
		{
			name: "enterprise split", sub: &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, Seats: 25, Instances: 50, ActiveInstances: 20},
			seats: 25, instances: 50, active: 20, auditDays: -1, requiresActivation: true,
		},
		{
			name: "enterprise unlimited", sub: &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, ActiveInstances: -1},
			seats: -1, instances: -1, active: -1, auditDays: -1,
		},
	}
	for _, deployment := range []string{"self-hosted", "cloud"} {
		for _, tt := range tests {
			t.Run(deployment+"/"+tt.name, func(t *testing.T) {
				ctx := t.Context()
				s := newTestLicenseService(tt.sub)
				s.saas = deployment == "cloud"
				got := s.SubscriptionWithEntitlements(s.LoadEffectiveSubscription(ctx, workspace))
				policy := got.GetEntitlements()
				require.NotNil(t, policy)
				require.Equal(t, tt.seats, policy.MaximumSeatCount)
				require.Equal(t, tt.instances, policy.MaximumInstanceCount)
				require.Equal(t, tt.active, policy.MaximumActiveInstanceCount)
				require.Equal(t, tt.auditDays, policy.AuditLogRetentionDays)
				require.Equal(t, tt.requiresActivation, policy.RequiresInstanceActivation)
				require.Equal(t, limit(tt.seats), s.GetUserLimit(ctx, workspace))
				require.Equal(t, limit(tt.instances), s.GetInstanceLimit(ctx, workspace))
				require.Equal(t, limit(tt.active), s.GetActivatedInstanceLimit(ctx, workspace))
				require.Equal(t, int(tt.auditDays), s.GetAuditLogRetentionDays(ctx, workspace))

				require.ElementsMatch(t, []v1pb.PlanFeature{
					v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_SYNC_TIME,
					v1pb.PlanFeature_FEATURE_DATA_MASKING,
					v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION,
					v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER,
				}, policy.InstanceFeatures)
				require.Contains(t, policy.Features, v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_SYNC_TIME)
				instance := &store.InstanceMessage{ResourceID: "prod", Workspace: workspace, Metadata: &storepb.Instance{}}
				for _, feature := range policy.InstanceFeatures {
					if !slices.Contains(policy.Features, feature) {
						continue
					}
					instance.Metadata.Activation = false
					err := s.IsFeatureEnabledForInstance(ctx, workspace, feature, instance)
					if tt.requiresActivation {
						require.ErrorContains(t, err, "requires an activated instance", feature)
					} else {
						require.NoError(t, err, feature)
					}
					instance.Metadata.Activation = true
					require.NoError(t, s.IsFeatureEnabledForInstance(ctx, workspace, feature, instance), feature)
				}

				minimum := make(map[v1pb.PlanFeature]v1pb.PlanType)
				for _, r := range policy.Requirements {
					minimum[r.Feature] = r.MinimumPlan
				}
				require.Equal(t, v1pb.PlanType_TEAM, minimum[v1pb.PlanFeature_FEATURE_AUDIT_LOG])
				require.Equal(t, v1pb.PlanType_ENTERPRISE, minimum[v1pb.PlanFeature_FEATURE_DATA_MASKING])
				if tt.sub.Plan == v1pb.PlanType_FREE {
					require.NotContains(t, policy.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG)
					require.ErrorContains(t, s.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_AUDIT_LOG), "TEAM feature")
				}
				if tt.sub.Plan != v1pb.PlanType_ENTERPRISE {
					require.NotContains(t, policy.Features, v1pb.PlanFeature_FEATURE_DATA_MASKING)
					require.ErrorContains(t, s.IsFeatureEnabledForInstance(ctx, workspace, v1pb.PlanFeature_FEATURE_DATA_MASKING, instance), "ENTERPRISE feature")
				}
			})
		}
	}
}

func TestSubscriptionWithEntitlementsIsolatedResponses(t *testing.T) {
	sub := &v1pb.Subscription{
		Plan:        v1pb.PlanType_ENTERPRISE,
		ExpiresTime: timestamppb.New(time.Now().Add(time.Hour)),
		Trialing:    true,
		Etag:        "original",
	}
	s := newTestLicenseService(sub)
	original := proto.CloneOf(sub)
	first := s.SubscriptionWithEntitlements(sub)
	second := s.SubscriptionWithEntitlements(sub)
	want := proto.CloneOf(second)
	require.Equal(t, original.ExpiresTime.AsTime(), first.GetExpiresTime().AsTime())
	require.NotEmpty(t, first.GetEntitlements().GetFeatures())
	require.Contains(t, first.Entitlements.InstanceFeatures, v1pb.PlanFeature_FEATURE_DATA_MASKING)
	require.NotEmpty(t, first.Entitlements.Requirements)
	first.Etag = "changed"
	first.ExpiresTime.Seconds++
	first.Entitlements.Features[0] = v1pb.PlanFeature_FEATURE_UNSPECIFIED
	first.Entitlements.InstanceFeatures[0] = v1pb.PlanFeature_FEATURE_UNSPECIFIED
	first.Entitlements.Requirements[0].MinimumPlan = v1pb.PlanType_PLAN_TYPE_UNSPECIFIED
	require.True(t, proto.Equal(original, sub))
	require.True(t, proto.Equal(want, second))
}

func TestIsUnifiedInstanceLimit(t *testing.T) {
	tests := []struct {
		name           string
		instanceLimit  int
		activatedLimit int
		want           bool
	}{
		{name: "equal finite caps", instanceLimit: 10, activatedLimit: 10, want: true},
		{name: "activated cap larger than registration cap", instanceLimit: 10, activatedLimit: 20, want: true},
		{name: "split cap", instanceLimit: 50, activatedLimit: 20, want: false},
		{name: "unlimited both sides", instanceLimit: math.MaxInt, activatedLimit: math.MaxInt, want: true},
		{name: "unlimited registration finite activation", instanceLimit: math.MaxInt, activatedLimit: 20, want: false},
		{name: "finite registration unlimited activation", instanceLimit: 20, activatedLimit: math.MaxInt, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := pricing.Entitlements{InstanceLimit: tt.instanceLimit, ActivatedInstanceLimit: tt.activatedLimit}
			if got := policy.Unified(); got != tt.want {
				t.Fatalf("Unified() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsFeatureEnabledForInstanceUnifiedLicense(t *testing.T) {
	ctx := context.Background()
	instance := &store.InstanceMessage{
		ResourceID: "prod",
		Workspace:  "test-workspace",
		Metadata:   &storepb.Instance{Activation: false},
	}
	service := newTestLicenseService(&v1pb.Subscription{
		Plan:            v1pb.PlanType_ENTERPRISE,
		Instances:       10,
		ActiveInstances: 10,
	})

	if err := service.IsFeatureEnabledForInstance(ctx, "test-workspace", v1pb.PlanFeature_FEATURE_DATA_MASKING, instance); err != nil {
		t.Fatalf("unified license should enable feature for inactive stored instance: %v", err)
	}
}

func TestIsFeatureEnabledForInstanceSplitLicense(t *testing.T) {
	ctx := context.Background()
	instance := &store.InstanceMessage{
		ResourceID: "prod",
		Workspace:  "test-workspace",
		Metadata:   &storepb.Instance{Activation: false},
	}
	service := newTestLicenseService(&v1pb.Subscription{
		Plan:            v1pb.PlanType_ENTERPRISE,
		Instances:       50,
		ActiveInstances: 20,
	})

	if err := service.IsFeatureEnabledForInstance(ctx, "test-workspace", v1pb.PlanFeature_FEATURE_DATA_MASKING, instance); err == nil {
		t.Fatal("split license should still require stored activation")
	}
}

func TestInstanceActivationWithoutSubscriptionLookup(t *testing.T) {
	// No store or license cache: these answers depend only on the instance.
	service := &LicenseService{}
	require.False(t, service.IsInstanceEffectivelyActivated(t.Context(), "test-workspace", nil))
	require.True(t, service.IsInstanceEffectivelyActivated(t.Context(), "test-workspace", &store.InstanceMessage{
		Metadata: &storepb.Instance{Activation: true},
	}))
}

func TestIsInstanceEffectivelyActivated(t *testing.T) {
	ctx := context.Background()
	instance := &store.InstanceMessage{
		ResourceID: "prod",
		Workspace:  "test-workspace",
		Metadata:   &storepb.Instance{Activation: false},
	}

	unifiedService := newTestLicenseService(&v1pb.Subscription{
		Plan:            v1pb.PlanType_ENTERPRISE,
		Instances:       10,
		ActiveInstances: 10,
	})
	if !unifiedService.IsInstanceEffectivelyActivated(ctx, "test-workspace", instance) {
		t.Fatal("unified license should effectively activate stored inactive instance")
	}

	splitService := newTestLicenseService(&v1pb.Subscription{
		Plan:            v1pb.PlanType_ENTERPRISE,
		Instances:       50,
		ActiveInstances: 20,
	})
	if splitService.IsInstanceEffectivelyActivated(ctx, "test-workspace", instance) {
		t.Fatal("split license should use stored inactive state")
	}

	instance.Metadata.Activation = true
	if !splitService.IsInstanceEffectivelyActivated(ctx, "test-workspace", instance) {
		t.Fatal("split license should keep stored active state")
	}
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
	_, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)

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
	require.Equal(t, v1pb.PlanType_FREE, service.LoadEffectiveSubscription(ctx, "default").Plan)

	expiresAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	license, err := service.CreateLicense(&LicenseParams{
		Plan:        v1pb.PlanType_TEAM.String(),
		WorkspaceID: "default",
		Trialing:    true,
		ExpiresAt:   expiresAt,
	})
	require.NoError(t, err)
	require.NoError(t, stores.UpdateLicense(ctx, "default", license))
	service.InvalidateCache("default")

	stored, err = service.LoadSubscriptionFromDB(ctx, "default")
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_TEAM, stored.Plan)
	require.True(t, stored.Trialing)
	require.Equal(t, expiresAt, stored.ExpiresTime.AsTime())

	effective := service.LoadEffectiveSubscription(ctx, "default")
	require.Equal(t, v1pb.PlanType_FREE, effective.Plan)
	require.Equal(t, expiresAt, effective.ExpiresTime.AsTime())
	response := service.SubscriptionWithEntitlements(effective)
	require.Equal(t, expiresAt, response.GetExpiresTime().AsTime())
	require.Equal(t, int32(20), response.GetEntitlements().GetMaximumSeatCount())
	require.NotContains(t, response.Entitlements.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG)

	require.NoError(t, stores.UpdateLicense(ctx, "default", "not-a-license"))
	service.InvalidateCache("default")
	_, err = service.LoadSubscriptionFromDB(ctx, "default")
	require.Error(t, err)
	require.Equal(t, v1pb.PlanType_FREE, service.LoadEffectiveSubscription(ctx, "default").Plan)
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

func TestCheckReplicaLimit(t *testing.T) {
	require.NoError(t, checkReplicaLimit(1))
	require.EqualError(
		t,
		checkReplicaLimit(3),
		"multiple Bytebase server replicas detected (3) sharing the metadata database, but HA is not enabled in license; scale Bytebase server down to 1 replica or upgrade to an HA license",
	)
}

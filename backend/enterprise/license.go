// Package enterprise implements the enterprise license service.
package enterprise

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	stderrors "errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/pkg/errors"
	"golang.org/x/sync/singleflight"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

//go:embed keys
var keysFS embed.FS

var defaultFreeSubscription = &v1pb.Subscription{
	Plan: v1pb.PlanType_FREE,
}

// Config is the API message for enterprise config.
type Config struct {
	// PublicKey is the parsed RSA public key.
	PublicKey *rsa.PublicKey
	// PrivateKey is the parsed RSA private key (only set in SaaS mode for license signing).
	PrivateKey *rsa.PrivateKey
	// Version is the JWT key version.
	Version string
	// Issuer is the license issuer, it should always be "bytebase".
	Issuer string
	// Audience is the license audience, it should always be "bb.license".
	Audience string
}

const (
	// keyID is the license key version.
	keyID = "v1"
	// issuer is the license issuer.
	issuer = "bytebase"
	// audience is the license token audience.
	audience = "bb.license"
)

// NewConfig will create a new enterprise config instance.
func NewConfig(mode common.ReleaseMode) (*Config, error) {
	licensePubKey, err := fs.ReadFile(keysFS, fmt.Sprintf("keys/%s.pub.pem", mode))
	if err != nil {
		return nil, errors.Errorf("cannot read license public key for env %s", mode)
	}

	key, err := jwt.ParseRSAPublicKeyFromPEM(licensePubKey)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to parse license public key for env %s", mode)
	}

	return &Config{
		PublicKey: key,
		Version:   keyID,
		Issuer:    issuer,
		Audience:  audience,
	}, nil
}

// replicaActiveWindow is the time window for considering a replica active.
// Replicas without heartbeats within this window are considered inactive.
// This should be at least 3x the heartbeat interval (10s) to tolerate missed heartbeats.
const replicaActiveWindow = 30 * time.Second

type replicaCacheState struct {
	replicaCount int
	loadedAt     time.Time
}

// LicenseService is the service for enterprise license.
type LicenseService struct {
	store        *store.Store
	config       *Config
	saas         bool
	sfGroup      singleflight.Group
	cloudReads   cloudTermsReads
	cache        *expirable.LRU[string, *v1pb.Subscription]
	replicaCache atomic.Pointer[replicaCacheState]
}

// Claims creates a struct that will be encoded to a JWT.
// We add jwt.RegisteredClaims as an embedded type, to provide fields such as name.
type Claims struct {
	ActiveInstances int    `json:"instanceCount"`
	Instances       int    `json:"instance"`
	Seats           int    `json:"seat"`
	HA              bool   `json:"ha"`
	Trialing        bool   `json:"trialing"`
	Plan            string `json:"plan"`
	OrgName         string `json:"orgName"`
	WorkspaceID     string `json:"workspaceId"`
	jwt.RegisteredClaims
}

// NewLicenseService will create a new enterprise license service.
// privateKeyPEM is optional — only needed in SaaS mode for signing license JWTs.
func NewLicenseService(mode common.ReleaseMode, store *store.Store, saas bool, privateKeyPEM string) (*LicenseService, error) {
	config, err := NewConfig(mode)
	if err != nil {
		return nil, err
	}

	if privateKeyPEM != "" {
		// Support base64-encoded PEM (for env vars that can't contain newlines).
		decoded, err := base64.StdEncoding.DecodeString(privateKeyPEM)
		if err == nil {
			privateKeyPEM = string(decoded)
		}
		// If base64 decode fails, assume it's already raw PEM.
		privKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(privateKeyPEM))
		if err != nil {
			return nil, errors.Wrap(err, "failed to parse license private key")
		}
		config.PrivateKey = privKey
	}

	service := &LicenseService{
		store:  store,
		config: config,
		saas:   saas,
		cache:  expirable.NewLRU[string, *v1pb.Subscription](128, nil, 1*time.Minute),
	}
	service.replicaCache.Store(&replicaCacheState{
		replicaCount: 1,
		loadedAt:     time.Now(),
	})
	if store != nil {
		store.SetCapacityResolver(saas, service.resolveCapacity)
		store.SetLicenseVerifier(service.hasFreeLicense)
	}

	return service, nil
}

func licenseCacheKey(workspaceID, license string) string {
	digest := sha256.Sum256([]byte(license))
	return workspaceID + "/" + string(digest[:])
}

// ErrPolicyUnavailable distinguishes a failed read from a verified denial.
var ErrPolicyUnavailable = errors.New("workspace subscription policy unavailable")

var errInvalidLicense = errors.New("invalid configured license")

func (s *LicenseService) hasFreeLicense(workspace, license string) bool {
	sub, err := s.parseLicenseUncheckedExpiry(license, workspace)
	return err == nil && (sub.Plan == v1pb.PlanType_FREE || isExpired(sub))
}

// IsCloudWorkspace selects the non-tiered Cloud model. A missing workspace
// must not authorize legacy checkout.
func (s *LicenseService) IsCloudWorkspace(ctx context.Context, workspaceID string) (bool, error) {
	if !s.saas {
		return false, nil
	}
	terms, err := s.store.GetSaaSTerms(ctx, workspaceID)
	if err != nil {
		return false, err
	}
	return terms.Cloud, nil
}

// LoadEffectiveSubscription reads Cloud seat capacity outside the profile cache
// so every replica observes a committed billing change on the next request.
func (s *LicenseService) LoadEffectiveSubscription(ctx context.Context, workspaceID string) (*v1pb.Subscription, error) {
	sub, err := s.loadProfile(ctx, workspaceID)
	if err != nil || sub.Plan != v1pb.PlanType_CLOUD {
		return sub, err
	}
	return s.cloudSubscription(ctx, workspaceID)
}

func (s *LicenseService) cloudSubscription(ctx context.Context, workspaceID string) (*v1pb.Subscription, error) {
	billing, err := s.store.GetSubscriptionByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, stderrors.Join(ErrPolicyUnavailable, err)
	}
	return CloudSubscriptionFromBilling(billing, time.Now()), nil
}

// CloudSubscriptionFromBilling projects a single billing revision into public
// capacity. Only billing managers receive the order details and revision.
func CloudSubscriptionFromBilling(billing *store.SubscriptionMessage, now time.Time) *v1pb.Subscription {
	terms := pricing.GetPlanLimit(storepb.SubscriptionPayload_CLOUD)
	sub := &v1pb.Subscription{
		Plan:            v1pb.PlanType_CLOUD,
		Seats:           terms.FreeSeatCount,
		Instances:       terms.InstanceCount,
		ActiveInstances: terms.InstanceCount,
	}
	if billing == nil || billing.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD || billing.Payload.GetStripeSubscriptionId() == "" {
		return sub
	}
	p := billing.Payload
	if p.Status == storepb.SubscriptionPayload_ACTIVE && p.ExpiresAt.IsValid() && now.Before(p.ExpiresAt.AsTime().Add(pricing.CloudRenewalGrace)) {
		seats := p.Seat
		// Grace protects renewals, not seats deliberately given up at term end.
		if !now.Before(p.ExpiresAt.AsTime()) {
			if p.CloudCancelAtPeriodEnd {
				return sub
			}
			if p.PendingSeat > 0 && p.GetCloudOrder().GetEffectiveTime().AsTime().Equal(p.ExpiresAt.AsTime()) {
				seats = min(seats, p.PendingSeat)
			}
		}
		sub.Seats = max(sub.Seats, seats)
	}
	return sub
}

func (s *LicenseService) resolveCapacity(ctx context.Context, tx *sql.Tx, workspace string, resource store.CapacityResource) (store.CapacityLimits, error) {
	terms, err := s.store.ReadCapacityTerms(ctx, tx, workspace, resource)
	if err != nil {
		return store.CapacityLimits{}, stderrors.Join(ErrPolicyUnavailable, err)
	}
	sub := defaultFreeSubscription
	if terms.Cloud {
		sub = CloudSubscriptionFromBilling(terms.Billing, time.Now())
	} else if terms.License != "" {
		if signed, err := s.parseLicenseUncheckedExpiry(terms.License, workspace); err == nil && !isExpired(signed) {
			sub = signed
		}
	}
	policy := s.resolve(sub)
	limits := store.CapacityLimits{Seats: policy.UserLimit, Instances: store.InstanceLimits{Count: new(policy.InstanceLimit)}}
	if !policy.Unified() {
		limits.Instances.Activated = new(policy.ActivatedInstanceLimit)
	}
	return limits, nil
}

func (s *LicenseService) loadProfile(ctx context.Context, workspaceID string) (*v1pb.Subscription, error) {
	if workspaceID == "" {
		return nil, ErrPolicyUnavailable
	}
	subscription, err := s.LoadSubscriptionFromDB(ctx, workspaceID)
	if err != nil && !errors.Is(err, errInvalidLicense) {
		slog.DebugContext(ctx, "failed to load subscription policy", slog.String("workspace", workspaceID), log.BBError(err))
		return nil, stderrors.Join(ErrPolicyUnavailable, err)
	}
	if subscription == nil {
		return defaultFreeSubscription, nil
	}

	// Switch to free plan if the subscription is expired.
	if isExpired(subscription) {
		return &v1pb.Subscription{
			Plan:        v1pb.PlanType_FREE,
			ExpiresTime: subscription.ExpiresTime,
		}, nil
	}

	slog.Debug(
		"Load valid license",
		slog.String("workspace", workspaceID),
		slog.String("plan", subscription.Plan.String()),
		slog.Time("expiresAt", subscription.ExpiresTime.AsTime()),
		slog.Int("activeInstances", int(subscription.ActiveInstances)),
		slog.Int("instances", int(subscription.Instances)),
		slog.Int("seats", int(subscription.Seats)),
	)

	return subscription, nil
}

// LoadSubscriptionFromDB reads the workspace profile before Cloud seat billing,
// license expiry or Free fallback.
func (s *LicenseService) LoadSubscriptionFromDB(ctx context.Context, workspaceID string) (*v1pb.Subscription, error) {
	return s.readSubscription(ctx, workspaceID, false)
}

type cloudTermsReads struct {
	group   singleflight.Group
	started atomic.Uint64
}

// Only share a read that started after the caller arrived. A read already in
// progress may predate a commit on another replica. Its waiters coalesce on
// the next read instead, without caching Cloud terms between requests.
func (r *cloudTermsReads) get(ctx context.Context, workspace string, read func(context.Context, string) (*store.CapacityTerms, error)) (*store.CapacityTerms, error) {
	type snapshot struct {
		sequence uint64
		terms    *store.CapacityTerms
	}
	before := r.started.Load()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		value, err, _ := r.group.Do(workspace, func() (any, error) {
			sequence := r.started.Add(1)
			terms, err := read(ctx, workspace)
			return snapshot{sequence, terms}, err
		})
		result, ok := value.(snapshot)
		if !ok {
			return nil, ErrPolicyUnavailable
		}
		if result.sequence > before {
			return result.terms, err
		}
	}
}

func (s *LicenseService) readSubscription(ctx context.Context, workspaceID string, uncached bool) (*v1pb.Subscription, error) {
	if s.saas {
		var terms *store.CapacityTerms
		var err error
		if uncached {
			terms, err = s.store.GetSaaSTerms(ctx, workspaceID)
		} else {
			terms, err = s.cloudReads.get(ctx, workspaceID, s.store.GetSaaSTerms)
		}
		if err != nil {
			return nil, err
		}
		if terms.Cloud {
			return &v1pb.Subscription{Plan: v1pb.PlanType_CLOUD}, nil
		}
		return s.parseStoredLicense(terms.License, workspaceID, uncached)
	}
	getSetting := s.store.GetSetting
	if uncached {
		getSetting = s.store.GetSettingUncached
	}
	setting, err := getSetting(ctx, workspaceID, storepb.SettingName_SYSTEM)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get system setting")
	}
	if setting == nil {
		return nil, nil
	}
	system, ok := setting.Value.(*storepb.SystemSetting)
	if !ok || system == nil {
		return nil, errors.New("invalid system setting")
	}
	return s.parseStoredLicense(system.License, workspaceID, uncached)
}

// Read the setting before joining a flight. The store caches it on standalone
// servers and reads it fresh in HA. A late verification of an older license
// can never populate or satisfy a lookup for its replacement.
func (s *LicenseService) parseStoredLicense(license, workspaceID string, uncached bool) (*v1pb.Subscription, error) {
	if license == "" {
		return nil, nil
	}
	if uncached {
		return s.verifyStoredLicense(license, workspaceID)
	}
	key := licenseCacheKey(workspaceID, license)
	if sub, ok := s.cache.Get(key); ok {
		return sub, nil
	}
	value, err, _ := s.sfGroup.Do(key, func() (any, error) {
		if sub, ok := s.cache.Get(key); ok {
			return sub, nil
		}
		sub, err := s.verifyStoredLicense(license, workspaceID)
		if err != nil {
			return nil, err
		}
		s.cache.Add(key, sub)
		return sub, nil
	})
	if err != nil {
		return nil, err
	}
	sub, ok := value.(*v1pb.Subscription)
	if !ok {
		return nil, ErrPolicyUnavailable
	}
	return sub, nil
}

func (s *LicenseService) verifyStoredLicense(license, workspaceID string) (*v1pb.Subscription, error) {
	subscription, err := s.parseLicenseUncheckedExpiry(license, workspaceID)
	if err != nil {
		return nil, stderrors.Join(errInvalidLicense, err)
	}
	return subscription, nil
}

func isExpired(sub *v1pb.Subscription) bool {
	if sub == nil {
		return false
	}
	return sub.ExpiresTime != nil && sub.ExpiresTime.AsTime().Before(time.Now())
}

func (s *LicenseService) resolve(sub *v1pb.Subscription) pricing.Entitlements {
	if s.saas && sub.GetPlan() != v1pb.PlanType_CLOUD {
		return pricing.ResolveLegacyCloud(sub)
	}
	return pricing.Resolve(sub)
}

// SubscriptionWithEntitlements creates an API response without modifying the
// cached subscription or the shared Free fallback.
func (s *LicenseService) SubscriptionWithEntitlements(sub *v1pb.Subscription) *v1pb.Subscription {
	response := proto.CloneOf(sub)
	response.Entitlements = s.resolve(sub).Proto()
	return response
}

// Entitlements returns a verified policy snapshot including paid Cloud seats.
func (s *LicenseService) Entitlements(ctx context.Context, workspaceID string) (pricing.Entitlements, error) {
	sub, err := s.LoadEffectiveSubscription(ctx, workspaceID)
	if err != nil {
		return pricing.Entitlements{}, ErrPolicyUnavailable
	}
	return s.resolve(sub), nil
}

// FeaturePolicy resolves features and instance limits without reading paid
// seat counts. Use Entitlements for seat limits.
func (s *LicenseService) FeaturePolicy(ctx context.Context, workspaceID string) (pricing.Entitlements, error) {
	sub, err := s.loadProfile(ctx, workspaceID)
	if err != nil {
		// Feature checks can reach clients outside the Connect API as well.
		return pricing.Entitlements{}, ErrPolicyUnavailable
	}
	return s.resolve(sub), nil
}

// IsFeatureEnabled returns whether a feature is enabled.
func (s *LicenseService) IsFeatureEnabled(ctx context.Context, workspaceID string, f v1pb.PlanFeature) error {
	policy, err := s.FeaturePolicy(ctx, workspaceID)
	if err != nil {
		return err
	}
	return checkFeature(policy, f)
}

func checkFeature(policy pricing.Entitlements, f v1pb.PlanFeature) error {
	if policy.HasFeature(f) {
		return nil
	}
	target := policy.MinimumPlan(f)
	if target == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED {
		return errors.Errorf("feature %s is unavailable in this workspace", f.String())
	}
	return errors.Errorf("feature %s is a %s feature, please upgrade to access it", f.String(), target.String())
}

// IsFeatureEnabledForInstance returns whether a feature is enabled for the instance.
func (s *LicenseService) IsFeatureEnabledForInstance(ctx context.Context, workspaceID string, f v1pb.PlanFeature, instance *store.InstanceMessage) error {
	policy, err := s.FeaturePolicy(ctx, workspaceID)
	if err != nil {
		return err
	}
	if err := checkFeature(policy, f); err != nil {
		return err
	}
	if policy.ChecksActivation() && !effectivelyActivated(instance, policy.Unified) {
		instanceID := ""
		if instance != nil {
			instanceID = instance.ResourceID
		}
		return errors.Errorf(`feature "%s" requires an activated instance under the current license: %s`, f.String(), instanceID)
	}
	return nil
}

// GetUserLimitUncached returns the effective user limit read directly from the
// database, bypassing the per-replica subscription and setting caches. Metrics
// collection uses this so replicas derive equivalent values from shared
// metadata. A metadata read failure is returned as an error instead of silently
// falling back to the Free plan.
func (s *LicenseService) GetUserLimitUncached(ctx context.Context, workspaceID string) (int, error) {
	state, err := s.GetVerifiedStateUncached(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	return state.UserLimit, nil
}

// VerifiedState is the effective license state read directly from shared
// metadata. Expired, correctly signed licenses use Free limits while retaining
// their expiration timestamp; a malformed configured license is an error.
type VerifiedState struct {
	ExpiresAt     *time.Time
	UserLimit     int
	InstanceLimit int
}

// GetVerifiedStateUncached bypasses all setting and subscription caches. It is
// used by state-metric collection so every replica observes the same verified
// license state for a scrape.
func (s *LicenseService) GetVerifiedStateUncached(ctx context.Context, workspaceID string) (*VerifiedState, error) {
	// An installation with no workspace reports zero usage against Free limits.
	if workspaceID == "" {
		return verifiedState(defaultFreeSubscription), nil
	}
	subscription, err := s.readSubscription(ctx, workspaceID, true)
	if err != nil {
		return nil, err
	}
	if subscription == nil {
		return verifiedState(defaultFreeSubscription), nil
	}
	if subscription.Plan == v1pb.PlanType_CLOUD {
		subscription, err = s.cloudSubscription(ctx, workspaceID)
		if err != nil {
			return nil, err
		}
	}
	state := verifiedState(subscription)
	if isExpired(subscription) {
		free := verifiedState(defaultFreeSubscription)
		free.ExpiresAt = state.ExpiresAt
		return free, nil
	}
	return state, nil
}

func verifiedState(subscription *v1pb.Subscription) *VerifiedState {
	policy := pricing.Resolve(subscription)
	state := &VerifiedState{
		UserLimit:     policy.UserLimit,
		InstanceLimit: policy.InstanceLimit,
	}
	if subscription.GetExpiresTime() != nil {
		expiresAt := subscription.GetExpiresTime().AsTime()
		state.ExpiresAt = &expiresAt
	}
	return state
}

// IsUnifiedInstanceLicense returns whether every registrable instance is effectively activated.
func (s *LicenseService) IsUnifiedInstanceLicense(ctx context.Context, workspaceID string) bool {
	policy, err := s.FeaturePolicy(ctx, workspaceID)
	return err == nil && policy.Unified()
}

// InstanceActivation resolves a single workspace policy lazily for one response.
// Explicitly activated instances do not need a license lookup.
func (s *LicenseService) InstanceActivation(ctx context.Context, workspaceID string) func(*store.InstanceMessage) bool {
	unified := sync.OnceValue(func() bool {
		return s.IsUnifiedInstanceLicense(ctx, workspaceID)
	})
	return func(instance *store.InstanceMessage) bool {
		return effectivelyActivated(instance, unified)
	}
}

// IsInstanceEffectivelyActivated returns whether the instance can use instance-gated features.
func (s *LicenseService) IsInstanceEffectivelyActivated(ctx context.Context, workspaceID string, instance *store.InstanceMessage) bool {
	return effectivelyActivated(instance, func() bool {
		return s.IsUnifiedInstanceLicense(ctx, workspaceID)
	})
}

func effectivelyActivated(instance *store.InstanceMessage, unified func() bool) bool {
	return instance != nil && (instance.Metadata.GetActivation() || unified())
}

// StoreLicense validates and updates the workspace license.
func (s *LicenseService) StoreLicense(ctx context.Context, workspaceID string, license string) error {
	if license != "" {
		if err := s.validateLicense(license, workspaceID); err != nil {
			return err
		}
	}

	return s.store.UpdateLicense(ctx, workspaceID, license)
}

// ApplyTierSubscription signs the license before committing both halves of a
// legacy SaaS billing change. Only the license gets the renewal grace period.
func (s *LicenseService) ApplyTierSubscription(ctx context.Context, workspace string, current *store.SubscriptionMessage, next *storepb.SubscriptionPayload) (bool, error) {
	if !s.saas {
		return false, errors.New("tier billing requires SaaS")
	}
	var license string
	if next.GetStatus() == storepb.SubscriptionPayload_ACTIVE {
		if !next.ExpiresAt.IsValid() {
			return false, errors.New("active Stripe subscription is missing its period end")
		}
		var err error
		license, err = s.CreateLicense(&LicenseParams{
			Plan: next.Plan.String(), Seats: int(next.Seat), Instances: int(next.InstanceCount),
			WorkspaceID: workspace, ExpiresAt: next.ExpiresAt.AsTime().Add(pricing.CloudRenewalGrace),
		})
		if err != nil {
			return false, errors.Wrap(err, "failed to create license JWT")
		}
		if err := s.validateLicense(license, workspace); err != nil {
			return false, err
		}
	}
	return s.store.CompareAndSwapTierSubscription(ctx, workspace, current, next, license)
}

// LicenseParams contains the business fields for license generation.
type LicenseParams struct {
	Plan        string
	Seats       int
	Instances   int
	WorkspaceID string
	Trialing    bool
	ExpiresAt   time.Time // zero value means no expiration
}

func newLicenseClaims(params *LicenseParams) *Claims {
	return &Claims{
		Plan:            params.Plan,
		Seats:           params.Seats,
		ActiveInstances: params.Instances,
		Instances:       params.Instances,
		WorkspaceID:     params.WorkspaceID,
		Trialing:        params.Trialing,
	}
}

// CreateLicense signs a new license JWT from business params.
// Only available when private key is configured (SaaS mode).
// Handles JWT plumbing (issuer, audience, kid) internally.
func (s *LicenseService) CreateLicense(params *LicenseParams) (string, error) {
	if s.config.PrivateKey == nil {
		return "", errors.New("license signing not available: private key not configured")
	}

	c := newLicenseClaims(params)
	c.Issuer = s.config.Issuer
	c.Audience = jwt.ClaimStrings{s.config.Audience}
	c.IssuedAt = jwt.NewNumericDate(time.Now())
	c.Subject = params.WorkspaceID
	if !params.ExpiresAt.IsZero() {
		c.ExpiresAt = jwt.NewNumericDate(params.ExpiresAt)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	token.Header["kid"] = s.config.Version
	return token.SignedString(s.config.PrivateKey)
}

// GetAuditLogRetentionCutoff checks access and visibility against one snapshot.
// Only a verified unlimited window may return a nil cutoff without an error.
func (s *LicenseService) GetAuditLogRetentionCutoff(ctx context.Context, workspaceID string) (*time.Time, error) {
	policy, err := s.FeaturePolicy(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if err := checkFeature(policy, v1pb.PlanFeature_FEATURE_AUDIT_LOG); err != nil {
		return nil, err
	}
	days := policy.AuditLogRetentionDays()
	if days == -1 {
		return nil, nil
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	return &cutoff, nil
}

// CountActiveReplicas returns the count of active replicas.
// A replica is considered active if it has sent a heartbeat within the last 30 seconds.
// Returns at least 1 (the current replica is always counted).
func (s *LicenseService) CountActiveReplicas(ctx context.Context) int {
	if state := s.replicaCache.Load(); state != nil && time.Since(state.loadedAt) < replicaActiveWindow {
		return state.replicaCount
	}

	count, err := s.store.CountActiveReplicas(ctx, replicaActiveWindow)
	if err != nil {
		slog.Warn("failed to count active replicas", log.BBError(err))
		return 1
	}

	if count < 1 {
		count = 1
	}
	s.replicaCache.Store(&replicaCacheState{
		replicaCount: count,
		loadedAt:     time.Now(),
	})

	return count
}

// ReplicaLimitError identifies a confirmed violation, not a failed policy read.
type ReplicaLimitError struct {
	Count int
}

func (e *ReplicaLimitError) Error() string {
	return fmt.Sprintf(
		"multiple Bytebase server replicas detected (%d) sharing the metadata database, but HA is not enabled in license; scale Bytebase server down to 1 replica or upgrade to an HA license",
		e.Count,
	)
}

// CheckReplicaLimit checks whether the self-hosted license permits the replica count.
func (s *LicenseService) CheckReplicaLimit(ctx context.Context) error {
	if s.saas {
		return nil
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return err
	}
	if workspaceID == "" {
		return checkReplicaLimit(s.CountActiveReplicas(ctx))
	}
	sub, err := s.LoadEffectiveSubscription(ctx, workspaceID)
	if err != nil {
		return err
	}
	if sub.Ha {
		return nil
	}
	return checkReplicaLimit(s.CountActiveReplicas(ctx))
}

func checkReplicaLimit(count int) error {
	if count > 1 {
		return &ReplicaLimitError{Count: count}
	}
	return nil
}

func (s *LicenseService) validateLicense(license, workspaceID string) error {
	subscription, err := s.parseLicenseUncheckedExpiry(license, workspaceID)
	if err != nil {
		return err
	}
	if isExpired(subscription) {
		return common.Errorf(common.Invalid, "license has expired at %v", subscription.ExpiresTime.AsTime())
	}
	return nil
}

// parseLicenseUncheckedExpiry verifies a license's signature and all static
// claims while deliberately retaining an otherwise valid expired token. The
// caller chooses whether expiry is an error or an effective Free fallback.
func (s *LicenseService) parseLicenseUncheckedExpiry(license, workspaceID string) (*v1pb.Subscription, error) {
	claim := &Claims{}
	token, err := jwt.NewParser(jwt.WithoutClaimsValidation()).ParseWithClaims(license, claim, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, common.Errorf(common.Invalid, "unexpected signing method: %v", token.Header["alg"])
		}

		kid, ok := token.Header["kid"].(string)
		if !ok || kid != s.config.Version {
			return nil, common.Errorf(common.Invalid, "version '%v' is not valid. expect %s", token.Header["kid"], s.config.Version)
		}

		return s.config.PublicKey, nil
	})
	if err != nil {
		return nil, common.Wrap(err, common.Invalid)
	}

	if !token.Valid {
		return nil, common.Errorf(common.Invalid, "invalid token")
	}
	if claim.NotBefore != nil && time.Now().Before(claim.NotBefore.Time) {
		return nil, common.Errorf(common.Invalid, "license is not valid before %v", claim.NotBefore.Time)
	}

	if s.config.Issuer != claim.Issuer {
		return nil, common.Errorf(common.Invalid, "iss is not valid, expect %s but found '%v'", s.config.Issuer, claim.Issuer)
	}
	if !slices.Contains(claim.Audience, s.config.Audience) {
		return nil, common.Errorf(common.Invalid, "aud is not valid, expect %s but found '%v'", s.config.Audience, claim.Audience)
	}

	v, ok := v1pb.PlanType_value[claim.Plan]
	if !ok {
		return nil, common.Errorf(common.Invalid, "plan type %q is not valid", claim.Plan)
	}
	planType := v1pb.PlanType(v)

	if claim.WorkspaceID != "" && planType == v1pb.PlanType_ENTERPRISE && !claim.Trialing {
		if workspaceID != claim.WorkspaceID {
			return nil, common.Errorf(common.Invalid, "the workspace id not match")
		}
	}

	switch planType {
	case v1pb.PlanType_FREE, v1pb.PlanType_TEAM, v1pb.PlanType_ENTERPRISE:
	default:
		return nil, common.Errorf(common.Invalid, "plan %q is not valid, expect %s or %s",
			planType.String(),
			v1pb.PlanType_TEAM.String(),
			v1pb.PlanType_ENTERPRISE.String(),
		)
	}

	var expiresTime *timestamppb.Timestamp
	if claim.ExpiresAt != nil && !claim.ExpiresAt.IsZero() {
		expiresTime = timestamppb.New(claim.ExpiresAt.Time)
	}
	return &v1pb.Subscription{
		ActiveInstances: int32(claim.ActiveInstances),
		Instances:       int32(claim.Instances),
		Seats:           int32(claim.Seats),
		ExpiresTime:     expiresTime,
		Plan:            planType,
		Trialing:        claim.Trialing,
		OrgName:         claim.OrgName,
		Ha:              claim.HA,
	}, nil
}

// Package enterprise implements the enterprise license service.
package enterprise

import (
	"context"
	"crypto/rsa"
	"embed"
	"encoding/base64"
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
	cache        *expirable.LRU[string, *v1pb.Subscription]
	cacheMu      sync.Mutex
	cacheEpoch   uint64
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

	return service, nil
}

func licenseCacheKey(workspaceID string) string {
	return "license/" + workspaceID
}

// LoadEffectiveSubscription returns the subscription used for entitlement
// checks. Missing, invalid, and unreadable licenses fall back to Free; expired
// licenses retain their expiration time but no paid-plan entitlement.
func (s *LicenseService) LoadEffectiveSubscription(ctx context.Context, workspaceID string) *v1pb.Subscription {
	if workspaceID == "" {
		return defaultFreeSubscription
	}
	key := licenseCacheKey(workspaceID)

	subscription, ok := s.cache.Get(key)
	if !ok {
		// Load from DB with singleflight to prevent thundering herd.
		v, err, _ := s.sfGroup.Do(key, func() (any, error) {
			if sub, ok := s.cache.Get(key); ok {
				return sub, nil
			}

			s.cacheMu.Lock()
			epoch := s.cacheEpoch
			s.cacheMu.Unlock()
			subscription, err := s.LoadSubscriptionFromDB(ctx, workspaceID)
			if err != nil {
				return nil, err
			}
			if subscription == nil {
				return nil, nil
			}
			// Forget stops new callers from joining an old read, but that
			// read can still complete after invalidation. Do not republish it.
			s.cacheMu.Lock()
			if epoch == s.cacheEpoch {
				s.cache.Add(key, subscription)
			}
			s.cacheMu.Unlock()
			return subscription, nil
		})
		if err != nil {
			slog.Debug("failed to load subscription", log.BBError(err))
			return defaultFreeSubscription
		}
		var valid bool
		subscription, valid = v.(*v1pb.Subscription)
		if !valid {
			return defaultFreeSubscription
		}
	}

	// Switch to free plan if the subscription is expired.
	if isExpired(subscription) {
		return &v1pb.Subscription{
			Plan:        v1pb.PlanType_FREE,
			ExpiresTime: subscription.ExpiresTime,
		}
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

	return subscription
}

// LoadSubscriptionFromDB reads and verifies the workspace license without
// applying expiration or Free-plan fallback behavior. No license returns nil.
func (s *LicenseService) LoadSubscriptionFromDB(ctx context.Context, workspaceID string) (*v1pb.Subscription, error) {
	setting, err := s.store.GetSystemSetting(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get system setting")
	}
	if setting == nil || setting.License == "" {
		return nil, nil
	}

	subscription, err := s.parseLicenseUncheckedExpiry(setting.License, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse enterprise license")
	}
	return subscription, nil
}

func isExpired(sub *v1pb.Subscription) bool {
	if sub == nil {
		return false
	}
	return sub.ExpiresTime != nil && sub.ExpiresTime.AsTime().Before(time.Now())
}

// GetEffectivePlan gets the effective plan.
func (s *LicenseService) GetEffectivePlan(ctx context.Context, workspaceID string) v1pb.PlanType {
	return s.LoadEffectiveSubscription(ctx, workspaceID).Plan
}

// SubscriptionWithEntitlements creates an API response without modifying the
// cached subscription or the shared Free fallback.
func (*LicenseService) SubscriptionWithEntitlements(sub *v1pb.Subscription) *v1pb.Subscription {
	response := proto.CloneOf(sub)
	response.Entitlements = pricing.Resolve(sub).Proto()
	return response
}

func (s *LicenseService) entitlements(ctx context.Context, workspaceID string) pricing.Entitlements {
	return pricing.Resolve(s.LoadEffectiveSubscription(ctx, workspaceID))
}

// IsFeatureEnabled returns whether a feature is enabled.
func (s *LicenseService) IsFeatureEnabled(ctx context.Context, workspaceID string, f v1pb.PlanFeature) error {
	return checkFeature(s.entitlements(ctx, workspaceID), f)
}

func checkFeature(policy pricing.Entitlements, f v1pb.PlanFeature) error {
	if policy.HasFeature(f) {
		return nil
	}
	target := pricing.MinimumPlan(f)
	// Preserve the legacy denial for uncatalogued and Free-only features.
	if target == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED || target == v1pb.PlanType_FREE {
		target = v1pb.PlanType_ENTERPRISE
	}
	return errors.Errorf("feature %s is a %s feature, please upgrade to access it", f.String(), target.String())
}

// IsFeatureEnabledForInstance returns whether a feature is enabled for the instance.
func (s *LicenseService) IsFeatureEnabledForInstance(ctx context.Context, workspaceID string, f v1pb.PlanFeature, instance *store.InstanceMessage) error {
	policy := s.entitlements(ctx, workspaceID)
	if err := checkFeature(policy, f); err != nil {
		return err
	}
	if policy.ChecksActivation() && !effectivelyActivated(policy, instance) {
		instanceID := ""
		if instance != nil {
			instanceID = instance.ResourceID
		}
		return errors.Errorf(`feature "%s" requires an activated instance under the current license: %s`, f.String(), instanceID)
	}
	return nil
}

// GetUserLimit gets the user limit value for the plan.
func (s *LicenseService) GetUserLimit(ctx context.Context, workspaceID string) int {
	return s.entitlements(ctx, workspaceID).UserLimit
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

// GetInstanceLimit gets the instance limit value for the plan.
func (s *LicenseService) GetInstanceLimit(ctx context.Context, workspaceID string) int {
	return s.entitlements(ctx, workspaceID).InstanceLimit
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
	setting, err := s.store.GetSystemSettingUncached(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get system setting")
	}
	if setting == nil || setting.License == "" {
		return verifiedState(defaultFreeSubscription), nil
	}
	subscription, err := s.parseLicenseUncheckedExpiry(setting.License, workspaceID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to verify configured license")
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

// GetActivatedInstanceLimit returns the activated instance limit for the current subscription.
func (s *LicenseService) GetActivatedInstanceLimit(ctx context.Context, workspaceID string) int {
	return s.entitlements(ctx, workspaceID).ActivatedInstanceLimit
}

// IsUnifiedInstanceLicense returns whether every registrable instance is effectively activated.
func (s *LicenseService) IsUnifiedInstanceLicense(ctx context.Context, workspaceID string) bool {
	return s.entitlements(ctx, workspaceID).Unified()
}

// IsInstanceEffectivelyActivated returns whether the instance can use instance-gated features.
func (s *LicenseService) IsInstanceEffectivelyActivated(ctx context.Context, workspaceID string, instance *store.InstanceMessage) bool {
	return effectivelyActivated(s.entitlements(ctx, workspaceID), instance)
}

func effectivelyActivated(policy pricing.Entitlements, instance *store.InstanceMessage) bool {
	return instance != nil && (instance.Metadata.GetActivation() || policy.Unified())
}

// StoreLicense will store license into file.
func (s *LicenseService) StoreLicense(ctx context.Context, workspaceID string, license string) error {
	if license != "" {
		if err := s.validateLicense(license, workspaceID); err != nil {
			return err
		}
	}

	if err := s.store.UpdateLicense(ctx, workspaceID, license); err != nil {
		return err
	}

	s.InvalidateCache(workspaceID)

	return nil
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

// InvalidateCache prevents subsequent lookups from joining a pre-upload read.
func (s *LicenseService) InvalidateCache(workspaceID string) {
	key := licenseCacheKey(workspaceID)
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	s.cacheEpoch++
	s.sfGroup.Forget(key)
	s.cache.Remove(key)
}

// GetAuditLogRetentionDays returns the audit log retention period in days for the current plan.
func (s *LicenseService) GetAuditLogRetentionDays(ctx context.Context, workspaceID string) int {
	return s.entitlements(ctx, workspaceID).AuditLogRetentionDays()
}

// GetAuditLogRetentionCutoff returns the earliest timestamp for accessible audit logs.
// Returns nil for unlimited retention (ENTERPRISE plan) or no access (FREE plan).
func (s *LicenseService) GetAuditLogRetentionCutoff(ctx context.Context, workspaceID string) *time.Time {
	days := s.GetAuditLogRetentionDays(ctx, workspaceID)
	if days <= 0 {
		return nil // Either no access (0) or unlimited (-1)
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	return &cutoff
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

// CheckReplicaLimit returns an error when more than one Bytebase server replica
// shares the metadata database without an HA license. SaaS skips the check
// because the operator manages replicas there.
func (s *LicenseService) CheckReplicaLimit(ctx context.Context) error {
	if s.saas {
		return nil
	}
	workspaceID, _ := s.store.GetWorkspaceID(ctx)
	if s.LoadEffectiveSubscription(ctx, workspaceID).Ha {
		return nil
	}
	return checkReplicaLimit(s.CountActiveReplicas(ctx))
}

func checkReplicaLimit(count int) error {
	if count > 1 {
		return errors.Errorf(
			"multiple Bytebase server replicas detected (%d) sharing the metadata database, but HA is not enabled in license; scale Bytebase server down to 1 replica or upgrade to an HA license",
			count,
		)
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
		return nil, errors.Errorf("plan %q is not valid, expect %s or %s",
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

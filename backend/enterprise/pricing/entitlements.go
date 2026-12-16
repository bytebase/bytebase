package pricing

import (
	"math"
	"slices"

	"google.golang.org/protobuf/proto"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Entitlements is the effective policy for a verified subscription. The catalog
// stays immutable; per-workspace overrides are applied only to the limit values.
type Entitlements struct {
	profile                *v1pb.PlanLimitConfig
	requirements           []*v1pb.FeatureRequirement
	UserLimit              int
	InstanceLimit          int
	ActivatedInstanceLimit int
}

// Resolve uses the profile's default upgrade targets after license expiry and fallback.
func Resolve(sub *v1pb.Subscription) Entitlements {
	p := plans.profiles[sub.GetPlan()]
	return resolveProfile(sub, p.config, p.requirements)
}

// ResolveLegacyCloud preserves upgrade targets for workspaces on legacy Cloud billing.
func ResolveLegacyCloud(sub *v1pb.Subscription) Entitlements {
	p := plans.profiles[sub.GetPlan()]
	return resolveProfile(sub, p.config, p.legacyCloudRequirements)
}

func resolveProfile(sub *v1pb.Subscription, p *v1pb.PlanLimitConfig, requirements []*v1pb.FeatureRequirement) Entitlements {
	seats, instances := p.GetMaximumSeatCount(), p.GetMaximumInstanceCount()
	if p.GetType() == v1pb.PlanType_CLOUD {
		// The Cloud seat maximum is a purchase cap, not the included allowance.
		seats = max(p.GetOffer().GetFreeSeatCount(), sub.GetSeats())
	} else {
		if sub.GetSeats() > 0 {
			seats = sub.Seats
		}
		if sub.GetInstances() > 0 {
			instances = sub.Instances
		}
	}
	active := sub.GetActiveInstances()
	if p.GetActivateAllInstances() {
		active = instances
	}
	return Entitlements{
		profile:                p,
		requirements:           requirements,
		UserLimit:              limit(seats),
		InstanceLimit:          limit(instances),
		ActivatedInstanceLimit: limit(active),
	}
}

func limit(n int32) int {
	if n < 0 {
		return math.MaxInt
	}
	return int(n)
}

func apiLimit(n int) int32 {
	if n == math.MaxInt {
		return -1
	}
	return int32(n)
}

// HasFeature checks product access, not the caller's IAM permissions.
func (e Entitlements) HasFeature(f v1pb.PlanFeature) bool {
	return slices.Contains(e.profile.GetFeatures(), f)
}

// MinimumPlan returns the upgrade target for a missing feature, or unspecified if none applies.
func (e Entitlements) MinimumPlan(f v1pb.PlanFeature) v1pb.PlanType {
	for _, r := range e.requirements {
		if r.Feature == f {
			return r.MinimumPlan
		}
	}
	return v1pb.PlanType_PLAN_TYPE_UNSPECIFIED
}

// ChecksActivation reports whether instance features require a licensed instance.
func (e Entitlements) ChecksActivation() bool {
	return e.profile.GetRequiresInstanceActivation()
}

// Unified reports whether every registrable instance is effectively activated.
func (e Entitlements) Unified() bool {
	return e.InstanceLimit <= e.ActivatedInstanceLimit
}

// AuditLogRetentionDays is zero for no access and -1 for unlimited access.
func (e Entitlements) AuditLogRetentionDays() int {
	return int(e.profile.GetAuditLogRetentionDays())
}

// Proto returns an independent response; callers must not mutate the shared catalog.
func (e Entitlements) Proto() *v1pb.SubscriptionEntitlements {
	return proto.CloneOf(&v1pb.SubscriptionEntitlements{
		Features:                   e.profile.GetFeatures(),
		InstanceFeatures:           plans.instanceFeatures,
		MaximumSeatCount:           apiLimit(e.UserLimit),
		MaximumInstanceCount:       apiLimit(e.InstanceLimit),
		MaximumActiveInstanceCount: apiLimit(e.ActivatedInstanceLimit),
		AuditLogRetentionDays:      e.profile.GetAuditLogRetentionDays(),
		Requirements:               e.requirements,
		RequiresInstanceActivation: e.ChecksActivation() && !e.Unified(),
	})
}

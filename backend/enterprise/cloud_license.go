package enterprise

import (
	"errors"
	"time"

	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// StripeTerm limits grace to seats retained at renewal. The JWT expires at
// the end of grace, or exactly at period end for a scheduled cancellation.
type StripeTerm struct {
	PeriodEnd  int64 `json:"periodEnd"`
	GraceSeats int32 `json:"graceSeats"`
}

func cloudSubscription(seats int32) *v1pb.Subscription {
	limit := pricing.GetPlanLimit(storepb.SubscriptionPayload_CLOUD)
	return &v1pb.Subscription{
		Plan:            v1pb.PlanType_CLOUD,
		Seats:           max(limit.FreeSeatCount, seats),
		Instances:       limit.InstanceCount,
		ActiveInstances: limit.InstanceCount,
	}
}

func (s *LicenseService) subscriptionFromTerms(terms *store.CapacityTerms, workspace string, opts subscriptionRead) (*v1pb.Subscription, error) {
	if terms.Cloud && !opts.profileOnly {
		billing, err := terms.CloudBilling()
		now := time.Now()
		// A valid signed grant can still serve seats if the billing row is unreadable.
		if err != nil && (terms.Stripe == nil || now.Unix() >= terms.Stripe.ExpiresAt) {
			return nil, ErrPolicyUnavailable
		}
		// A billing-only writer can change or cancel a subscription without
		// replacing the signed grant. The committed billing row wins on mismatch.
		if billing != nil {
			if seats := CloudBillingSeats(billing, now); seats != terms.Subscription.GetSeats() {
				return cloudSubscription(seats), nil
			}
		}
	}
	if terms.Subscription != nil {
		return terms.Subscription, nil
	}
	return s.parseStoredLicense(terms.License, workspace, opts.uncached)
}

// ResolveSaaSLicense evaluates each snapshot at read time, including the
// transition to renewal grace even when no webhook arrives.
func (s *LicenseService) ResolveSaaSLicense(workspace, license string, explicitCloud bool) *store.CapacityTerms {
	terms := &store.CapacityTerms{Cloud: true, License: license, Subscription: cloudSubscription(0)}
	if license == "" {
		return terms
	}
	claim, err := s.parseClaims(license, workspace)
	if err != nil {
		if !explicitCloud {
			return &store.CapacityTerms{License: license}
		}
		return terms
	}
	terms.Stripe = claim.stripeGrant()
	now := time.Now()
	if claim.ExpiresAt != nil && !now.Before(claim.ExpiresAt.Time) {
		return terms
	}
	sub := claim.subscription(now)
	switch sub.Plan {
	case v1pb.PlanType_CLOUD:
		terms.Manual = claim.Stripe == nil
		if !terms.Manual {
			// Stripe renewal dates belong to the billing manager's payment info.
			sub.ExpiresTime = nil
		}
		terms.Subscription = sub
	case v1pb.PlanType_FREE:
	default:
		if !explicitCloud {
			return &store.CapacityTerms{License: license, Subscription: sub}
		}
	}
	return terms
}

func stripeLicense(workspace string, p *storepb.SubscriptionPayload) *Claims {
	if p.GetPlan() != storepb.SubscriptionPayload_CLOUD || p.Status != storepb.SubscriptionPayload_ACTIVE ||
		p.StripeSubscriptionId == "" || !p.ExpiresAt.IsValid() || p.Seat <= 0 {
		return nil
	}
	end := p.ExpiresAt.AsTime()
	params := &LicenseParams{
		Plan:        v1pb.PlanType_CLOUD.String(),
		WorkspaceID: workspace,
		Seats:       int(p.Seat),
		ExpiresAt:   end,
		Instances:   int(pricing.GetPlanLimit(p.Plan).InstanceCount),
	}
	term := &StripeTerm{PeriodEnd: end.Unix()}
	if !p.CloudCancelAtPeriodEnd {
		params.ExpiresAt = end.Add(pricing.CloudRenewalGrace)
		term.GraceSeats = p.Seat
		if p.PendingSeat > 0 && p.GetCloudOrder().GetEffectiveTime().AsTime().Equal(end) {
			term.GraceSeats = min(p.Seat, p.PendingSeat)
		}
	}
	c := newLicenseClaims(params)
	c.Stripe = term
	return c
}

// CloudBillingSeats displays the quantity for a specific billing revision.
func CloudBillingSeats(p *storepb.SubscriptionPayload, now time.Time) int32 {
	c := stripeLicense("", p)
	if c == nil || !now.Before(c.ExpiresAt.Time) {
		return cloudSubscription(0).Seats
	}
	return c.subscription(now).Seats
}

func (s *LicenseService) CanSignCloudLicense() bool {
	return s.config.PrivateKey != nil && s.config.PrivateKey.PublicKey.Equal(s.config.PublicKey)
}

func (claim *Claims) stripeGrant() *store.StripeGrant {
	if claim.Plan != v1pb.PlanType_CLOUD.String() || claim.Stripe == nil {
		return nil
	}
	return &store.StripeGrant{Seats: claim.Seats, GraceSeats: claim.Stripe.GraceSeats, PeriodEnd: claim.Stripe.PeriodEnd, ExpiresAt: claim.ExpiresAt.Unix()}
}

// SignCloudSubscription returns the existing token for billing-only changes.
func (s *LicenseService) SignCloudSubscription(workspace string, p *storepb.SubscriptionPayload, previous *store.CapacityTerms) (string, error) {
	next := stripeLicense(workspace, p)
	if next == nil || !time.Now().Before(next.ExpiresAt.Time) {
		if previous.Stripe != nil {
			return "", nil
		}
		return previous.License, nil
	}
	if previous.Stripe != nil && *previous.Stripe == *next.stripeGrant() {
		return previous.License, nil
	}
	if !s.CanSignCloudLicense() {
		return "", errors.New("configure LICENSE_PRIVATE_KEY matching the license public key for Cloud billing")
	}
	return s.signLicense(next)
}

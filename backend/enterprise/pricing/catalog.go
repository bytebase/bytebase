package pricing

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/yaml.v3"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

//go:embed plan.yaml
var catalogYAML []byte

var plans = mustLoadCatalog()

type catalog struct {
	profiles         map[v1pb.PlanType]profile
	instanceFeatures []v1pb.PlanFeature
	offers           []storepb.SubscriptionPayload_Plan
	prices           map[storepb.SubscriptionPayload_Plan]*PlanLimitConfig
}

type profile struct {
	config                  *v1pb.PlanLimitConfig
	requirements            []*v1pb.FeatureRequirement
	legacyCloudRequirements []*v1pb.FeatureRequirement
}

func mustLoadCatalog() *catalog {
	c, err := loadCatalog(catalogYAML)
	if err != nil {
		panic(fmt.Sprintf("invalid plan.yaml: %v", err))
	}
	return c
}

func loadCatalog(data []byte) (*catalog, error) {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	conf := &v1pb.PlanConfig{}
	//nolint:forbidigo // Reject unknown catalog fields instead of silently dropping them.
	if err := protojson.Unmarshal(b, conf); err != nil {
		return nil, err
	}
	c := &catalog{
		profiles:         make(map[v1pb.PlanType]profile),
		instanceFeatures: conf.InstanceFeatures,
		prices:           make(map[storepb.SubscriptionPayload_Plan]*PlanLimitConfig),
	}
	available := make(map[v1pb.PlanFeature]bool)
	for _, p := range conf.Plans {
		if _, ok := v1pb.PlanType_name[int32(p.Type)]; !ok || p.Type == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED || c.profiles[p.Type].config != nil {
			return nil, errors.Errorf("invalid or duplicate plan %s", p.Type)
		}
		if !validLimit(p.MaximumInstanceCount) || !validLimit(p.MaximumSeatCount) || p.AuditLogRetentionDays < -1 {
			return nil, errors.Errorf("%s: invalid limit or retention", p.Type)
		}
		if p.ActivateAllInstances && p.RequiresInstanceActivation {
			return nil, errors.Errorf("%s: conflicting instance activation policies", p.Type)
		}
		var features []v1pb.PlanFeature
		for _, name := range p.Groups {
			group := conf.FeatureGroups[name]
			if len(group.GetFeatures()) == 0 {
				return nil, errors.Errorf("%s: unknown or empty group %q", p.Type, name)
			}
			features = append(features, group.Features...)
		}
		p.Features = append(features, p.Features...)
		// Cloud includes the audit feature but grants no visibility until a window is configured.
		pendingCloudWindow := p.Type == v1pb.PlanType_CLOUD && p.AuditLogRetentionDays == 0
		if !pendingCloudWindow && slices.Contains(p.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG) != (p.AuditLogRetentionDays != 0) {
			return nil, errors.Errorf("%s: audit retention must match audit log access", p.Type)
		}
		for i, f := range p.Features {
			if _, ok := v1pb.PlanFeature_name[int32(f)]; !ok || f == v1pb.PlanFeature_FEATURE_UNSPECIFIED || slices.Contains(p.Features[:i], f) {
				return nil, errors.Errorf("%s: invalid or duplicate feature %s", p.Type, f)
			}
			available[f] = true
		}
		c.profiles[p.Type] = profile{config: p}
		if p.Type == v1pb.PlanType_CLOUD {
			// Preview terms must never appear in the legacy checkout catalog.
			offer := p.GetOffer()
			if offer.GetPricePerSeatPerMonth() <= 0 || offer.GetSelfServicePurchase() || len(offer.GetIntervals()) != 0 {
				return nil, errors.New("CLOUD preview requires a seat price without checkout")
			}
		} else if p.Offer != nil {
			if err := c.addOffer(p); err != nil {
				return nil, err
			}
		}
	}
	for _, t := range []v1pb.PlanType{v1pb.PlanType_FREE, v1pb.PlanType_TEAM, v1pb.PlanType_ENTERPRISE, v1pb.PlanType_CLOUD} {
		if c.profiles[t].config == nil {
			return nil, errors.Errorf("missing plan %s", t)
		}
	}
	for i, f := range c.instanceFeatures {
		if !available[f] || slices.Contains(c.instanceFeatures[:i], f) {
			return nil, errors.Errorf("invalid or duplicate instance feature %s", f)
		}
	}
	// Targets can reference later profiles. Resolve them only after expanding all groups.
	for _, p := range conf.Plans {
		entry := c.profiles[p.Type]
		entry.requirements, err = c.requirementsFor(p, p.UpgradeTargets)
		if err != nil {
			return nil, err
		}
		entry.legacyCloudRequirements, err = c.requirementsFor(p, p.LegacyCloudUpgradeTargets)
		if err != nil {
			return nil, err
		}
		c.profiles[p.Type] = entry
	}
	return c, nil
}

func (c *catalog) requirementsFor(p *v1pb.PlanLimitConfig, targets []v1pb.PlanType) ([]*v1pb.FeatureRequirement, error) {
	var requirements []*v1pb.FeatureRequirement
	seen := make(map[v1pb.PlanFeature]bool)
	for _, f := range p.Features {
		seen[f] = true
	}
	for i, target := range targets {
		next := c.profiles[target].config
		if next == nil || target == p.Type || slices.Contains(targets[:i], target) {
			return nil, errors.Errorf("%s: invalid or duplicate upgrade target %s", p.Type, target)
		}
		for _, f := range next.Features {
			if !seen[f] {
				seen[f] = true
				requirements = append(requirements, &v1pb.FeatureRequirement{Feature: f, MinimumPlan: target})
			}
		}
	}
	return requirements, nil
}

func validLimit(count int32) bool {
	return count == -1 || count > 0
}

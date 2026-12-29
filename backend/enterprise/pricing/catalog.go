package pricing

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/yaml.v3"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

//go:embed plan.yaml
var catalogYAML []byte

var plans = mustLoadCatalog()

type catalog struct {
	profiles         map[v1pb.PlanType]profile
	legacyTeam       profile
	instanceFeatures []v1pb.PlanFeature
	cloudOffer       *PlanLimitConfig
}

type profile struct {
	config       *v1pb.PlanLimitConfig
	requirements []*v1pb.FeatureRequirement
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
	//lint:ignore forbidigo Reject unknown catalog fields instead of silently dropping them.
	if err := protojson.Unmarshal(b, conf); err != nil {
		return nil, err
	}
	c := &catalog{
		profiles:         make(map[v1pb.PlanType]profile),
		instanceFeatures: conf.InstanceFeatures,
	}
	available := make(map[v1pb.PlanFeature]bool)
	for _, p := range conf.Plans {
		if _, ok := v1pb.PlanType_name[int32(p.Type)]; !ok || p.Type == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED || p.Type == v1pb.PlanType_TEAM || c.profiles[p.Type].config != nil {
			return nil, errors.Errorf("invalid or duplicate plan %s", p.Type)
		}
		if !validLimit(p.MaximumInstanceCount) || !validLimit(p.MaximumSeatCount) || p.AuditLogRetentionDays < -1 {
			return nil, errors.Errorf("%s: invalid limit or retention", p.Type)
		}
		if p.ActivateAllInstances && p.RequiresInstanceActivation {
			return nil, errors.Errorf("%s: conflicting instance activation policies", p.Type)
		}
		if p.Type == v1pb.PlanType_CLOUD && (p.GetOffer().GetFreeSeatCount() <= 0 || p.MaximumInstanceCount <= 0 || !p.ActivateAllInstances) {
			return nil, errors.New("CLOUD requires included seats and a fixed number of active instances")
		}
		if err := expandFeatures(conf, p); err != nil {
			return nil, err
		}
		for _, f := range p.Features {
			available[f] = true
		}
		c.profiles[p.Type] = profile{config: p}
		if p.Offer != nil {
			if p.Type != v1pb.PlanType_CLOUD {
				return nil, errors.Errorf("%s: only Cloud can have a purchase offer", p.Type)
			}
			c.cloudOffer, err = cloudOffer(p)
			if err != nil {
				return nil, err
			}
		}
	}
	for _, t := range []v1pb.PlanType{v1pb.PlanType_FREE, v1pb.PlanType_ENTERPRISE, v1pb.PlanType_CLOUD} {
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
		c.profiles[p.Type] = entry
	}
	// Honor signed Team licenses without advertising a purchasable plan.
	legacy := &v1pb.PlanLimitConfig{
		Type:   v1pb.PlanType_TEAM,
		Groups: []string{"core"},
		Features: []v1pb.PlanFeature{
			v1pb.PlanFeature_FEATURE_BATCH_QUERY,
			v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION,
			v1pb.PlanFeature_FEATURE_QUERY_POLICY,
			v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO,
			v1pb.PlanFeature_FEATURE_USER_GROUPS,
			v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP,
			v1pb.PlanFeature_FEATURE_AUDIT_LOG,
			v1pb.PlanFeature_FEATURE_DATABASE_GROUPS,
			v1pb.PlanFeature_FEATURE_EMAIL_SUPPORT,
		},
		MaximumSeatCount:           -1,
		MaximumInstanceCount:       10,
		RequiresInstanceActivation: true,
		AuditLogRetentionDays:      7,
		UpgradeTargets:             []v1pb.PlanType{v1pb.PlanType_ENTERPRISE},
	}
	if err := expandFeatures(conf, legacy); err != nil {
		return nil, err
	}
	c.legacyTeam.config = legacy
	c.legacyTeam.requirements, err = c.requirementsFor(legacy, legacy.UpgradeTargets)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func expandFeatures(conf *v1pb.PlanConfig, p *v1pb.PlanLimitConfig) error {
	var features []v1pb.PlanFeature
	for _, name := range p.Groups {
		group := conf.FeatureGroups[name]
		if len(group.GetFeatures()) == 0 {
			return errors.Errorf("%s: unknown or empty group %q", p.Type, name)
		}
		features = append(features, group.Features...)
	}
	p.Features = append(features, p.Features...)
	if slices.Contains(p.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG) != (p.AuditLogRetentionDays != 0) {
		return errors.Errorf("%s: audit retention must match audit log access", p.Type)
	}
	for i, f := range p.Features {
		if _, ok := v1pb.PlanFeature_name[int32(f)]; !ok || f == v1pb.PlanFeature_FEATURE_UNSPECIFIED || slices.Contains(p.Features[:i], f) {
			return errors.Errorf("%s: invalid or duplicate feature %s", p.Type, f)
		}
	}
	return nil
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

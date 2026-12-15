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
	profiles         map[v1pb.PlanType]*v1pb.PlanLimitConfig
	instanceFeatures []v1pb.PlanFeature
	minimum          map[v1pb.PlanFeature]v1pb.PlanType
	requirements     []*v1pb.FeatureRequirement
	offers           []storepb.SubscriptionPayload_Plan
	prices           map[storepb.SubscriptionPayload_Plan]*PlanLimitConfig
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
		profiles:         make(map[v1pb.PlanType]*v1pb.PlanLimitConfig),
		instanceFeatures: conf.InstanceFeatures,
		minimum:          make(map[v1pb.PlanFeature]v1pb.PlanType),
		prices:           make(map[storepb.SubscriptionPayload_Plan]*PlanLimitConfig),
	}
	for _, p := range conf.Plans {
		if _, ok := v1pb.PlanType_name[int32(p.Type)]; !ok || p.Type == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED || c.profiles[p.Type] != nil {
			return nil, errors.Errorf("invalid or duplicate plan %s", p.Type)
		}
		if !validLimit(p.MaximumInstanceCount) || !validLimit(p.MaximumSeatCount) || p.AuditLogRetentionDays < -1 {
			return nil, errors.Errorf("%s: invalid limit or retention", p.Type)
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
		if slices.Contains(p.Features, v1pb.PlanFeature_FEATURE_AUDIT_LOG) != (p.AuditLogRetentionDays != 0) {
			return nil, errors.Errorf("%s: audit retention must match audit log access", p.Type)
		}
		for i, f := range p.Features {
			if _, ok := v1pb.PlanFeature_name[int32(f)]; !ok || f == v1pb.PlanFeature_FEATURE_UNSPECIFIED || slices.Contains(p.Features[:i], f) {
				return nil, errors.Errorf("%s: invalid or duplicate feature %s", p.Type, f)
			}
			if _, ok := c.minimum[f]; !ok {
				c.minimum[f] = p.Type
				c.requirements = append(c.requirements, &v1pb.FeatureRequirement{Feature: f, MinimumPlan: p.Type})
			}
		}
		c.profiles[p.Type] = p
		if p.Offer != nil {
			if err := c.addOffer(p); err != nil {
				return nil, err
			}
		}
	}
	for _, t := range []v1pb.PlanType{v1pb.PlanType_FREE, v1pb.PlanType_TEAM, v1pb.PlanType_ENTERPRISE} {
		if c.profiles[t] == nil {
			return nil, errors.Errorf("missing plan %s", t)
		}
	}
	for i, f := range c.instanceFeatures {
		if _, ok := c.minimum[f]; !ok || slices.Contains(c.instanceFeatures[:i], f) {
			return nil, errors.Errorf("invalid or duplicate instance feature %s", f)
		}
	}
	return c, nil
}

func validLimit(count int32) bool {
	return count == -1 || count > 0
}

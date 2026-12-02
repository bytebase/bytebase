package tests

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// addCustomSemanticTypes adds custom semantic types to the workspace's catalog
// tags, keeping the definitions already there.
func (ctl *controller) addCustomSemanticTypes(ctx context.Context, types ...*v1pb.CatalogTagSetting_SemanticType) error {
	name := "settings/" + v1pb.Setting_CATALOG_TAGS.String()
	current, err := ctl.settingServiceClient.GetSetting(ctx, connect.NewRequest(&v1pb.GetSettingRequest{Name: name}))
	if err != nil {
		return err
	}
	setting := current.Msg.GetValue().GetCatalogTags()
	setting.SemanticTypes = append(setting.SemanticTypes, types...)
	_, err = ctl.settingServiceClient.UpdateSetting(ctx, connect.NewRequest(&v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name:  name,
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_CatalogTags{CatalogTags: setting}},
		},
	}))
	return err
}

// setMaskingRules replaces the workspace's masking rules.
func (ctl *controller) setMaskingRules(ctx context.Context, rules ...*v1pb.MaskingRulePolicy_MaskingRule) error {
	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: "workspaces/-"}))
	if err != nil {
		return err
	}
	_, err = ctl.orgPolicyServiceClient.UpdatePolicy(ctx, connect.NewRequest(&v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: workspace.Msg.Name + "/policies/masking_rule",
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules},
			},
		},
		AllowMissing: true,
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	}))
	return err
}

func newMaskingRule(id, title, expression string, algorithm *v1pb.MaskingAlgorithm) *v1pb.MaskingRulePolicy_MaskingRule {
	return &v1pb.MaskingRulePolicy_MaskingRule{
		Id:        id,
		Condition: &expr.Expr{Title: title, Expression: expression},
		Algorithm: algorithm,
	}
}

func fullMaskAlgorithm() *v1pb.MaskingAlgorithm {
	return &v1pb.MaskingAlgorithm{Mask: &v1pb.MaskingAlgorithm_FullMask_{FullMask: &v1pb.MaskingAlgorithm_FullMask{}}}
}

func semanticTypeTag(id string) map[string]*v1pb.TagValue {
	return map[string]*v1pb.TagValue{"bb.semantic_type": {Value: &v1pb.TagValue_StringValue{StringValue: id}}}
}

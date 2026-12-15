package pricing

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestCatalogFeatures(t *testing.T) {
	all := []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_DATABASE_CHANGE,
		v1pb.PlanFeature_FEATURE_GIT_BASED_SCHEMA_VERSION_CONTROL,
		v1pb.PlanFeature_FEATURE_DECLARATIVE_SCHEMA_MIGRATION,
		v1pb.PlanFeature_FEATURE_COMPARE_AND_SYNC_SCHEMA,
		v1pb.PlanFeature_FEATURE_ONLINE_SCHEMA_CHANGE,
		v1pb.PlanFeature_FEATURE_PRE_DEPLOYMENT_SQL_REVIEW,
		v1pb.PlanFeature_FEATURE_AUTOMATIC_BACKUP_BEFORE_DATA_CHANGES,
		v1pb.PlanFeature_FEATURE_ONE_CLICK_DATA_ROLLBACK,
		v1pb.PlanFeature_FEATURE_MULTI_DATABASE_BATCH_CHANGES,
		v1pb.PlanFeature_FEATURE_PROGRESSIVE_ENVIRONMENT_DEPLOYMENT,
		v1pb.PlanFeature_FEATURE_SCHEDULED_ROLLOUT_TIME,
		v1pb.PlanFeature_FEATURE_DATABASE_CHANGELOG,
		v1pb.PlanFeature_FEATURE_ROLLOUT_POLICY,
		v1pb.PlanFeature_FEATURE_WEB_BASED_SQL_EDITOR,
		v1pb.PlanFeature_FEATURE_SQL_EDITOR_ADMIN_MODE,
		v1pb.PlanFeature_FEATURE_NATURAL_LANGUAGE_TO_SQL,
		v1pb.PlanFeature_FEATURE_AI_QUERY_EXPLANATION,
		v1pb.PlanFeature_FEATURE_AI_QUERY_SUGGESTIONS,
		v1pb.PlanFeature_FEATURE_AUTO_COMPLETE,
		v1pb.PlanFeature_FEATURE_SCHEMA_DIAGRAM,
		v1pb.PlanFeature_FEATURE_SCHEMA_EDITOR,
		v1pb.PlanFeature_FEATURE_DATA_EXPORT,
		v1pb.PlanFeature_FEATURE_QUERY_HISTORY,
		v1pb.PlanFeature_FEATURE_SAVED_AND_SHARED_SQL_SCRIPTS,
		v1pb.PlanFeature_FEATURE_IAM,
		v1pb.PlanFeature_FEATURE_INSTANCE_SSL_CONNECTION,
		v1pb.PlanFeature_FEATURE_INSTANCE_CONNECTION_OVER_SSH_TUNNEL,
		v1pb.PlanFeature_FEATURE_INSTANCE_CONNECTION_IAM_AUTHENTICATION,
		v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_SYNC_TIME,
		v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_CONNECTION_LIMIT,
		v1pb.PlanFeature_FEATURE_ENVIRONMENT_MANAGEMENT,
		v1pb.PlanFeature_FEATURE_IM_NOTIFICATIONS,
		v1pb.PlanFeature_FEATURE_TERRAFORM_PROVIDER,
	}
	paid := slices.Concat(all, []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_BATCH_QUERY,
		v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION,
		v1pb.PlanFeature_FEATURE_QUERY_POLICY,
		v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO,
		v1pb.PlanFeature_FEATURE_USER_GROUPS,
		v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP,
		v1pb.PlanFeature_FEATURE_AUDIT_LOG,
		v1pb.PlanFeature_FEATURE_DATABASE_GROUPS,
	})
	enterprise := slices.Concat(paid, []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_AI_SQL_REVIEW,
		v1pb.PlanFeature_FEATURE_RESTRICT_COPYING_DATA,
		v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT,
		v1pb.PlanFeature_FEATURE_RISK_ASSESSMENT,
		v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW,
		v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO,
		v1pb.PlanFeature_FEATURE_TWO_FA,
		v1pb.PlanFeature_FEATURE_PASSWORD_RESTRICTIONS,
		v1pb.PlanFeature_FEATURE_DISALLOW_PASSWORD_SIGNIN,
		v1pb.PlanFeature_FEATURE_CUSTOM_ROLES,
		v1pb.PlanFeature_FEATURE_REQUEST_ROLE_WORKFLOW,
		v1pb.PlanFeature_FEATURE_JIT,
		v1pb.PlanFeature_FEATURE_DATA_MASKING,
		v1pb.PlanFeature_FEATURE_DATA_CLASSIFICATION,
		v1pb.PlanFeature_FEATURE_SCIM,
		v1pb.PlanFeature_FEATURE_DIRECTORY_SYNC,
		v1pb.PlanFeature_FEATURE_TOKEN_DURATION_CONTROL,
		v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER,
		v1pb.PlanFeature_FEATURE_USER_EMAIL_DOMAIN_RESTRICTION,
		v1pb.PlanFeature_FEATURE_ENVIRONMENT_TIERS,
		v1pb.PlanFeature_FEATURE_DASHBOARD_ANNOUNCEMENT,
		v1pb.PlanFeature_FEATURE_API_INTEGRATION_GUIDANCE,
		v1pb.PlanFeature_FEATURE_CUSTOM_LOGO,
		v1pb.PlanFeature_FEATURE_WATERMARK,
		v1pb.PlanFeature_FEATURE_ROADMAP_PRIORITIZATION,
		v1pb.PlanFeature_FEATURE_CUSTOM_MSA,
		v1pb.PlanFeature_FEATURE_DEDICATED_SUPPORT_WITH_SLA,
	})
	wantMinimum := make(map[v1pb.PlanFeature]v1pb.PlanType)
	for _, tc := range []struct {
		plan     v1pb.PlanType
		features []v1pb.PlanFeature
	}{
		{v1pb.PlanType_FREE, append(all, v1pb.PlanFeature_FEATURE_COMMUNITY_SUPPORT)},
		{v1pb.PlanType_TEAM, append(paid, v1pb.PlanFeature_FEATURE_EMAIL_SUPPORT)},
		{v1pb.PlanType_ENTERPRISE, enterprise},
	} {
		policy := Resolve(&v1pb.Subscription{Plan: tc.plan})
		require.ElementsMatch(t, tc.features, policy.Proto().Features, tc.plan)
		for id, name := range v1pb.PlanFeature_name {
			f := v1pb.PlanFeature(id)
			want := slices.Contains(tc.features, f)
			require.Equal(t, want, policy.HasFeature(f), "%s: %s", tc.plan, name)
			if want && wantMinimum[f] == v1pb.PlanType_PLAN_TYPE_UNSPECIFIED {
				wantMinimum[f] = tc.plan
			}
		}
	}
	for id, name := range v1pb.PlanFeature_name {
		f := v1pb.PlanFeature(id)
		require.Equal(t, wantMinimum[f], MinimumPlan(f), name)
	}
}

func TestCatalogRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, before, after, want string }{
		{"missing group", "[core]", "[missing]", "unknown or empty group"},
		{"duplicate membership", "[core]", "[core, core]", "duplicate feature"},
		{"unknown feature", "FEATURE_IAM", "FEATURE_UNKNOWN", "FEATURE_UNKNOWN"},
		{"invalid plan", "type: TEAM", "type: 99", "invalid or duplicate plan"},
		{"invalid capacity", "maximumSeatCount: 20", "maximumSeatCount: -2", "invalid limit"},
		{"missing retention", "auditLogRetentionDays: 7", "", "audit retention"},
		{"invalid price", "pricePerSeatPerMonth: 2000", "pricePerSeatPerMonth: -1", "price"},
		{"duplicate interval", "[MONTH, YEAR]", "[YEAR, YEAR]", "duplicate billing interval"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(string(catalogYAML), tc.before, tc.after, 1)
			_, err := loadCatalog([]byte(data))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestCatalogOffers(t *testing.T) {
	require.Equal(t, []storepb.SubscriptionPayload_Plan{storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_ENTERPRISE}, Offers())
	team := GetPlanLimit(storepb.SubscriptionPayload_TEAM)
	require.True(t, team.SelfServicePurchase)
	require.Equal(t, int64(2000), team.PricePerSeatPerMonth)
	require.Equal(t, int32(-1), team.MaximumSeatCount)
	require.Equal(t, int32(10), team.InstanceCount)
	require.Equal(t, []BillingMethodConfig{{Interval: storepb.SubscriptionPayload_MONTH}, {Interval: storepb.SubscriptionPayload_YEAR}}, team.BillingMethods)
	enterprise := GetPlanLimit(storepb.SubscriptionPayload_ENTERPRISE)
	require.False(t, enterprise.SelfServicePurchase)
	require.Empty(t, enterprise.BillingMethods)
	require.Zero(t, enterprise.InstanceCount)
	require.Nil(t, GetPlanLimit(storepb.SubscriptionPayload_PLAN_UNSPECIFIED))
}

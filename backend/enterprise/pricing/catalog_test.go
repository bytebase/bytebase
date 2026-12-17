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
	core := []v1pb.PlanFeature{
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
	collaboration := []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_BATCH_QUERY,
		v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION,
		v1pb.PlanFeature_FEATURE_QUERY_POLICY,
		v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO,
		v1pb.PlanFeature_FEATURE_USER_GROUPS,
		v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP,
		v1pb.PlanFeature_FEATURE_AUDIT_LOG,
		v1pb.PlanFeature_FEATURE_DATABASE_GROUPS,
	}
	advanced := []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_AI_SQL_REVIEW,
		v1pb.PlanFeature_FEATURE_RESTRICT_COPYING_DATA,
		v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT,
		v1pb.PlanFeature_FEATURE_RISK_ASSESSMENT,
		v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW,
		v1pb.PlanFeature_FEATURE_TWO_FA,
		v1pb.PlanFeature_FEATURE_PASSWORD_RESTRICTIONS,
		v1pb.PlanFeature_FEATURE_DISALLOW_PASSWORD_SIGNIN,
		v1pb.PlanFeature_FEATURE_CUSTOM_ROLES,
		v1pb.PlanFeature_FEATURE_REQUEST_ROLE_WORKFLOW,
		v1pb.PlanFeature_FEATURE_JIT,
		v1pb.PlanFeature_FEATURE_DATA_MASKING,
		v1pb.PlanFeature_FEATURE_DATA_CLASSIFICATION,
		v1pb.PlanFeature_FEATURE_TOKEN_DURATION_CONTROL,
		v1pb.PlanFeature_FEATURE_ENVIRONMENT_TIERS,
		v1pb.PlanFeature_FEATURE_DASHBOARD_ANNOUNCEMENT,
		v1pb.PlanFeature_FEATURE_API_INTEGRATION_GUIDANCE,
		v1pb.PlanFeature_FEATURE_WATERMARK,
		v1pb.PlanFeature_FEATURE_ROADMAP_PRIORITIZATION,
	}
	orgScale := []v1pb.PlanFeature{
		v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO,
		v1pb.PlanFeature_FEATURE_USER_EMAIL_DOMAIN_RESTRICTION,
		v1pb.PlanFeature_FEATURE_SCIM,
		v1pb.PlanFeature_FEATURE_DIRECTORY_SYNC,
		v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER,
		v1pb.PlanFeature_FEATURE_CUSTOM_LOGO,
		v1pb.PlanFeature_FEATURE_CUSTOM_MSA,
		v1pb.PlanFeature_FEATURE_DEDICATED_SUPPORT_WITH_SLA,
	}
	email := []v1pb.PlanFeature{v1pb.PlanFeature_FEATURE_EMAIL_SUPPORT}
	type targets map[v1pb.PlanType][]v1pb.PlanFeature
	teamTargets := targets{v1pb.PlanType_ENTERPRISE: slices.Concat(advanced, orgScale)}
	for _, tc := range []struct {
		plan        v1pb.PlanType
		features    []v1pb.PlanFeature
		upgrades    targets
		legacyCloud targets
	}{
		{
			plan:     v1pb.PlanType_FREE,
			features: append(core, v1pb.PlanFeature_FEATURE_COMMUNITY_SUPPORT),
			upgrades: targets{v1pb.PlanType_ENTERPRISE: slices.Concat(collaboration, advanced, orgScale)},
			legacyCloud: targets{
				v1pb.PlanType_TEAM:       slices.Concat(collaboration, email),
				v1pb.PlanType_ENTERPRISE: slices.Concat(advanced, orgScale),
			},
		},
		{
			plan:        v1pb.PlanType_TEAM,
			features:    slices.Concat(core, collaboration, email),
			upgrades:    teamTargets,
			legacyCloud: teamTargets,
		},
		{plan: v1pb.PlanType_ENTERPRISE, features: slices.Concat(core, collaboration, advanced, orgScale)},
		{plan: v1pb.PlanType_CLOUD, features: slices.Concat(core, collaboration, advanced, email)},
	} {
		t.Run(tc.plan.String(), func(t *testing.T) {
			sub := &v1pb.Subscription{Plan: tc.plan}
			check := func(policy Entitlements, upgrades targets) {
				t.Helper()
				want := make(map[v1pb.PlanFeature]v1pb.PlanType)
				for target, features := range upgrades {
					for _, f := range features {
						want[f] = target
					}
				}
				response := policy.Proto()
				require.ElementsMatch(t, tc.features, response.Features)
				require.Len(t, response.Requirements, len(want))
				got := make(map[v1pb.PlanFeature]v1pb.PlanType)
				for _, r := range response.Requirements {
					got[r.Feature] = r.MinimumPlan
				}
				require.Equal(t, want, got)
				for id, name := range v1pb.PlanFeature_name {
					f := v1pb.PlanFeature(id)
					require.Equal(t, slices.Contains(tc.features, f), policy.HasFeature(f), name)
					require.Equal(t, want[f], policy.MinimumPlan(f), name)
				}
			}
			check(Resolve(sub), tc.upgrades)
			check(ResolveLegacyCloud(sub), tc.legacyCloud)
		})
	}
}

func TestCloudLimits(t *testing.T) {
	for _, tc := range []struct {
		seats, instances, active int32
		wantSeats, wantInstances int32
	}{
		{0, 0, 0, 10, 10},
		{35, 15, 4, 35, 10},
		{5, 3, -1, 10, 10},
	} {
		policy := Resolve(&v1pb.Subscription{
			Plan:            v1pb.PlanType_CLOUD,
			Seats:           tc.seats,
			Instances:       tc.instances,
			ActiveInstances: tc.active,
		})
		require.Equal(t, int(tc.wantSeats), policy.UserLimit)
		require.Equal(t, int(tc.wantInstances), policy.InstanceLimit)
		require.Equal(t, policy.InstanceLimit, policy.ActivatedInstanceLimit)
		require.True(t, policy.Unified())
		require.False(t, policy.ChecksActivation())
		response := policy.Proto()
		require.Equal(t, tc.wantSeats, response.MaximumSeatCount)
		require.Equal(t, tc.wantInstances, response.MaximumInstanceCount)
		require.Equal(t, tc.wantInstances, response.MaximumActiveInstanceCount)
		require.False(t, response.RequiresInstanceActivation)
	}
}

func TestCloudAuditWindowPending(t *testing.T) {
	policy := Resolve(&v1pb.Subscription{Plan: v1pb.PlanType_CLOUD})
	require.True(t, policy.HasFeature(v1pb.PlanFeature_FEATURE_AUDIT_LOG))
	require.Zero(t, policy.AuditLogRetentionDays())
	require.Zero(t, policy.Proto().AuditLogRetentionDays)
}

func TestUpgradePriorityIndependentOfCatalogOrderAndOffers(t *testing.T) {
	data := strings.Replace(string(catalogYAML), "[TEAM, ENTERPRISE]", "[ENTERPRISE, TEAM]", 1)
	data = strings.Replace(data, "offer: {}", "", 1)
	c, err := loadCatalog([]byte(data))
	require.NoError(t, err)
	p := c.profiles[v1pb.PlanType_FREE]
	policy := resolveProfile(&v1pb.Subscription{Plan: v1pb.PlanType_FREE}, p.config, p.legacyCloudRequirements)
	require.Equal(t, v1pb.PlanType_ENTERPRISE, policy.MinimumPlan(v1pb.PlanFeature_FEATURE_DATABASE_GROUPS))
	require.Equal(t, v1pb.PlanType_TEAM, policy.MinimumPlan(v1pb.PlanFeature_FEATURE_EMAIL_SUPPORT))
}

func TestCatalogRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, before, after, want string }{
		{"missing group", "[core]", "[missing]", "unknown or empty group"},
		{"duplicate membership", "[core]", "[core, core]", "duplicate feature"},
		{"unknown feature", "FEATURE_IAM", "FEATURE_UNKNOWN", "FEATURE_UNKNOWN"},
		{"invalid plan", "type: TEAM", "type: 99", "invalid or duplicate plan"},
		{"unknown upgrade", "upgradeTargets: [ENTERPRISE]", "upgradeTargets: [99]", "invalid or duplicate upgrade target"},
		{"self upgrade", "upgradeTargets: [ENTERPRISE]", "upgradeTargets: [FREE]", "invalid or duplicate upgrade target"},
		{"duplicate legacy upgrade", "[TEAM, ENTERPRISE]", "[TEAM, TEAM]", "duplicate upgrade target"},
		{"conflicting activation", "activateAllInstances: true", "activateAllInstances: true\n    requiresInstanceActivation: true", "conflicting instance activation"},
		{"invalid capacity", "maximumSeatCount: 20", "maximumSeatCount: -2", "invalid limit"},
		{"missing Cloud allowance", "freeSeatCount: 10", "", "requires included seats"},
		{"inactive Cloud instances", "activateAllInstances: true", "activateAllInstances: false", "active instances"},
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
	require.Equal(t, []storepb.SubscriptionPayload_Plan{storepb.SubscriptionPayload_TEAM, storepb.SubscriptionPayload_ENTERPRISE, storepb.SubscriptionPayload_CLOUD}, Offers())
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
	cloud := GetPlanLimit(storepb.SubscriptionPayload_CLOUD)
	require.True(t, cloud.SelfServicePurchase)
	require.Equal(t, int64(5000), cloud.PricePerSeatPerMonth)
	require.Equal(t, int32(10), cloud.FreeSeatCount)
	require.Equal(t, int32(-1), cloud.MaximumSeatCount)
	require.Equal(t, int32(10), cloud.InstanceCount)
	require.Equal(t, []BillingMethodConfig{{Interval: storepb.SubscriptionPayload_MONTH}}, cloud.BillingMethods)
	require.Nil(t, GetPlanLimit(storepb.SubscriptionPayload_PLAN_UNSPECIFIED))
}

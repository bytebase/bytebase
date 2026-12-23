package plancheck

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCombinedExecutorLeavesSQLReviewToV2(t *testing.T) {
	ctx := context.Background()
	s := setupPlancheckStore(ctx, t)
	for instanceID, engine := range map[string]storepb.Engine{
		"pg":     storepb.Engine_POSTGRES,
		"dynamo": storepb.Engine_DYNAMODB,
	} {
		_, err := s.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instanceID,
			Workspace:  "default",
			Metadata: &storepb.Instance{
				Engine:      engine,
				DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
			},
		})
		require.NoError(t, err)
		_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
			ProjectID:    "project-a",
			InstanceID:   instanceID,
			DatabaseName: "app",
			Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
		})
		require.NoError(t, err)
	}
	coversPostgres := func(engine storepb.Engine) bool { return engine == storepb.Engine_POSTGRES }
	withV2 := NewCombinedExecutor(s, nil, coversPostgres, false)
	withoutV2 := NewCombinedExecutor(s, nil, nil, false)
	target := func(instanceID string) *CheckTarget {
		return &CheckTarget{ProjectID: "project-a", Target: "instances/" + instanceID + "/databases/app"}
	}
	advise := storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_ADVISE

	require.True(t, withV2.supersededBySQLReviewV2(ctx, target("pg"), advise))
	require.False(t, withV2.supersededBySQLReviewV2(ctx, target("dynamo"), advise), "V1 keeps advising an engine the rule review does not cover")
	require.False(t, withV2.supersededBySQLReviewV2(ctx, target("pg"), storepb.PlanCheckType_PLAN_CHECK_TYPE_GHOST_SYNC), "no rule dry-runs gh-ost against the instance")
	require.False(t, withV2.supersededBySQLReviewV2(ctx, target("pg"), storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_SUMMARY_REPORT))
	require.False(t, withoutV2.supersededBySQLReviewV2(ctx, target("pg"), advise))

	// Without a sheet manager, running the advice would panic.
	pg := target("pg")
	pg.Types = []storepb.PlanCheckType{advise}
	results, err := withV2.RunForTarget(ctx, pg)
	require.NoError(t, err)
	require.Empty(t, results)
}

func TestCombinedExecutorSkipsDatabaseMovedToAnotherProject(t *testing.T) {
	ctx := context.Background()
	s := setupPlancheckStore(ctx, t)
	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "mysql",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_MYSQL,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "project-b",
		InstanceID:   "mysql",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	targets, err := DeriveCheckTargets(ctx, s, &store.ProjectMessage{ResourceID: "project-a"}, &store.PlanMessage{
		ProjectID: "project-a",
		Config: &storepb.PlanConfig{Specs: []*storepb.PlanConfig_Spec{{
			Id: "spec",
			Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
				Targets: []string{"instances/mysql/databases/app"},
			}},
		}}},
	}, nil)
	require.NoError(t, err)
	require.Len(t, targets, 1)

	targets[0].Types = []storepb.PlanCheckType{storepb.PlanCheckType_PLAN_CHECK_TYPE_GHOST_SYNC}
	results, err := NewCombinedExecutor(s, nil, nil, false).RunForTarget(ctx, targets[0])
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, storepb.Advice_ERROR, results[0].Status)
	require.Equal(t, `database "app" not found in project "project-a"`, results[0].Content)
}

func TestCombinedExecutorHandsSQLReviewToV1WhereEveryRuleIsOff(t *testing.T) {
	ctx := context.Background()
	s := setupPlancheckStore(ctx, t)
	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "pg",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "project-a",
		InstanceID:   "pg",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)
	setRules := func(resourceType storepb.Policy_Resource, resource string, rules ...storepb.ReviewRuleType) {
		payload, err := protojson.Marshal(&storepb.ReviewRulePolicy{Rules: rules})
		require.NoError(t, err)
		_, err = s.CreatePolicy(ctx, &store.PolicyMessage{
			Workspace:    "default",
			ResourceType: resourceType,
			Resource:     resource,
			Type:         storepb.Policy_REVIEW_RULE,
			Payload:      string(payload),
			Enforce:      true,
		})
		require.NoError(t, err)
	}
	coversAll := func(storepb.Engine) bool { return true }
	executor := NewCombinedExecutor(s, nil, coversAll, true)
	withoutFallback := NewCombinedExecutor(s, nil, coversAll, false)
	target := &CheckTarget{ProjectID: "project-a", Target: "instances/pg/databases/app"}
	advise := storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_ADVISE

	setRules(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"))
	require.False(t, executor.supersededBySQLReviewV2(ctx, target, advise))
	require.True(t, withoutFallback.supersededBySQLReviewV2(ctx, target, advise), "with every rule off, Cloud runs no SQL review advice")

	setRules(storepb.Policy_PROJECT, common.FormatProject("project-a"), storepb.ReviewRuleType_SYNTAX)
	require.True(t, executor.supersededBySQLReviewV2(ctx, target, advise), "the project's own policy wins over the workspace's")

	setRules(storepb.Policy_PROJECT, common.FormatProject("project-a"), storepb.ReviewRuleType_REQUIRE_WHERE)
	require.False(t, executor.supersededBySQLReviewV2(ctx, target, advise), "without SYNTAX no rule runs")
}

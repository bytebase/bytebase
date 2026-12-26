package review

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/enterprise/licensetest"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/plancheck"
	"github.com/bytebase/bytebase/backend/store"
)

func TestRiskLevelToString(t *testing.T) {
	tests := []struct {
		name  string
		level storepb.RiskLevel
		want  string
	}{
		{
			name:  "LOW",
			level: storepb.RiskLevel_LOW,
			want:  "LOW",
		},
		{
			name:  "MODERATE",
			level: storepb.RiskLevel_MODERATE,
			want:  "MODERATE",
		},
		{
			name:  "HIGH",
			level: storepb.RiskLevel_HIGH,
			want:  "HIGH",
		},
		{
			name:  "UNSPECIFIED defaults to LOW",
			level: storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED,
			want:  "LOW",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			got := riskLevelToString(tt.level)
			a.Equal(tt.want, got)
		})
	}
}

func TestInjectRiskLevelIntoCELVars(t *testing.T) {
	tests := []struct {
		name       string
		celVars    []map[string]any
		riskLevel  storepb.RiskLevel
		wantValue  string
		wantLength int
	}{
		{
			name: "inject HIGH into single map",
			celVars: []map[string]any{
				{"resource.environment_id": "prod"},
			},
			riskLevel:  storepb.RiskLevel_HIGH,
			wantValue:  "HIGH",
			wantLength: 1,
		},
		{
			name: "inject MODERATE into multiple maps",
			celVars: []map[string]any{
				{"resource.environment_id": "prod"},
				{"resource.environment_id": "test"},
			},
			riskLevel:  storepb.RiskLevel_MODERATE,
			wantValue:  "MODERATE",
			wantLength: 2,
		},
		{
			name:       "inject into empty list",
			celVars:    []map[string]any{},
			riskLevel:  storepb.RiskLevel_LOW,
			wantValue:  "LOW",
			wantLength: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)

			injectRiskLevelIntoCELVars(tt.celVars, tt.riskLevel)

			a.Len(tt.celVars, tt.wantLength)
			for _, vars := range tt.celVars {
				riskLevel, ok := vars[common.CELAttributeRiskLevel]
				a.True(ok, "risk.level should be present")
				a.Equal(tt.wantValue, riskLevel)
			}
		})
	}
}

func TestCalculateRiskLevelFromCELVars(t *testing.T) {
	tests := []struct {
		name    string
		celVars []map[string]any
		want    storepb.RiskLevel
	}{
		{
			name:    "nil returns LOW",
			celVars: nil,
			want:    storepb.RiskLevel_LOW,
		},
		{
			name:    "empty returns LOW",
			celVars: []map[string]any{},
			want:    storepb.RiskLevel_LOW,
		},
		{
			name: "SELECT returns LOW",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "SELECT"},
			},
			want: storepb.RiskLevel_LOW,
		},
		{
			name: "UPDATE returns MODERATE",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "UPDATE"},
			},
			want: storepb.RiskLevel_MODERATE,
		},
		{
			name: "DELETE returns MODERATE",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "DELETE"},
			},
			want: storepb.RiskLevel_MODERATE,
		},
		{
			name: "DROP_TABLE returns HIGH",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "DROP_TABLE"},
			},
			want: storepb.RiskLevel_HIGH,
		},
		{
			name: "TRUNCATE returns HIGH",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "TRUNCATE"},
			},
			want: storepb.RiskLevel_HIGH,
		},
		{
			name: "mixed SELECT and DROP_TABLE returns HIGH (highest)",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "SELECT"},
				{common.CELAttributeStatementSQLType: "DROP_TABLE"},
			},
			want: storepb.RiskLevel_HIGH,
		},
		{
			name: "mixed UPDATE and DELETE returns MODERATE",
			celVars: []map[string]any{
				{common.CELAttributeStatementSQLType: "UPDATE"},
				{common.CELAttributeStatementSQLType: "DELETE"},
			},
			want: storepb.RiskLevel_MODERATE,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			got := calculateRiskLevelFromCELVars(tt.celVars)
			a.Equal(tt.want, got)
		})
	}
}

func TestApprovalTemplateMatchesUnspecifiedStatementSQLType(t *testing.T) {
	a := require.New(t)

	approvalTemplate, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{
		Rules: []*storepb.WorkspaceApprovalSetting_Rule{
			{
				Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
				Condition: &expr.Expr{Expression: `statement.sql_type == "STATEMENT_TYPE_UNSPECIFIED"`},
				Template:  &storepb.ApprovalTemplate{Title: "Unspecified SQL type rule"},
			},
		},
	}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, expandCELVars(map[string]any{
		common.CELAttributeResourceProjectID: "project",
	}, []storepb.StatementType{storepb.StatementType_STATEMENT_TYPE_UNSPECIFIED}, nil))
	a.NoError(err)
	a.NotNil(approvalTemplate)
	a.Equal("Unspecified SQL type rule", approvalTemplate.Title)
}

func TestApprovalTemplateMatchesIssueLabels(t *testing.T) {
	a := require.New(t)

	celVars := map[string]any{
		common.CELAttributeResourceProjectID: "project",
		common.CELAttributeIssueLabels:       []string{"prod", "security"},
	}
	injectRiskLevelIntoCELVars([]map[string]any{celVars}, storepb.RiskLevel_HIGH)

	approvalTemplate, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{
		Rules: []*storepb.WorkspaceApprovalSetting_Rule{
			{
				Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
				Condition: &expr.Expr{Expression: `"prod" in issue.labels && risk.level == "HIGH"`},
				Template:  &storepb.ApprovalTemplate{Title: "Production label rule"},
			},
		},
	}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, []map[string]any{celVars})
	a.NoError(err)
	a.NotNil(approvalTemplate)
	a.Equal("Production label rule", approvalTemplate.Title)
}

func TestInjectIssueLabelsIntoCELVars(t *testing.T) {
	celVarsList := []map[string]any{
		{common.CELAttributeResourceProjectID: "project-a"},
		{common.CELAttributeResourceProjectID: "project-a"},
	}

	injectIssueLabelsIntoCELVars(celVarsList, []string{" security ", "prod", "prod"})

	for _, celVars := range celVarsList {
		require.Equal(t, []string{"prod", "security"}, celVars[common.CELAttributeIssueLabels])
	}
}

func TestBuildStatementSummaryResultMapUsesSheetSHA256(t *testing.T) {
	results := []*storepb.PlanCheckRunResult_Result{
		{
			Target:      "instances/prod/databases/app",
			Type:        storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_SUMMARY_REPORT,
			SheetSha256: "sheet-a",
			Report: &storepb.PlanCheckRunResult_Result_SqlSummaryReport_{
				SqlSummaryReport: &storepb.PlanCheckRunResult_Result_SqlSummaryReport{
					AffectedRows: 10,
				},
			},
		},
		{
			Target:      "instances/prod/databases/app",
			Type:        storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_SUMMARY_REPORT,
			SheetSha256: "sheet-b",
			Report: &storepb.PlanCheckRunResult_Result_SqlSummaryReport_{
				SqlSummaryReport: &storepb.PlanCheckRunResult_Result_SqlSummaryReport{
					AffectedRows: 20,
				},
			},
		},
	}

	got := buildStatementSummaryResultMap(results)

	require.Equal(t, int64(10), got[statementSummaryKey{
		InstanceID:   "prod",
		DatabaseName: "app",
		SheetSHA256:  "sheet-a",
	}].GetSqlSummaryReport().GetAffectedRows())
	require.Equal(t, int64(20), got[statementSummaryKey{
		InstanceID:   "prod",
		DatabaseName: "app",
		SheetSHA256:  "sheet-b",
	}].GetSqlSummaryReport().GetAffectedRows())
}

func TestDeriveCheckTargetsSkipsCreateDatabaseAndReleaseSpecs(t *testing.T) {
	project := &store.ProjectMessage{ResourceID: "project"}
	plan := &store.PlanMessage{
		ProjectID: "project",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{
				{
					Config: &storepb.PlanConfig_Spec_CreateDatabaseConfig{
						CreateDatabaseConfig: &storepb.PlanConfig_CreateDatabaseConfig{},
					},
				},
				{
					Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
							Release: "projects/project/releases/release",
						},
					},
				},
				{
					Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
							Targets: []string{"instances/prod/databases/app"},
						},
					},
				},
			},
		},
	}

	got, err := plancheck.DeriveCheckTargets(context.Background(), nil, project, plan, nil)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "instances/prod/databases/app", got[0].Target)
}

func TestIsPlanCheckRunCurrentForApprovalInputVersion(t *testing.T) {
	tests := []struct {
		name         string
		planVersion  int64
		planCheckRun *store.PlanCheckRunMessage
		wantCurrent  bool
		wantPending  bool
	}{
		{
			name:         "nil run waits for plan check",
			planVersion:  0,
			planCheckRun: nil,
			wantPending:  true,
		},
		{
			name:        "available run is pending",
			planVersion: 2,
			planCheckRun: &store.PlanCheckRunMessage{
				Status: store.PlanCheckRunStatusAvailable,
				Result: &storepb.PlanCheckRunResult{ApprovalInputVersion: 2},
			},
			wantPending: true,
		},
		{
			name:        "running run is pending",
			planVersion: 2,
			planCheckRun: &store.PlanCheckRunMessage{
				Status: store.PlanCheckRunStatusRunning,
				Result: &storepb.PlanCheckRunResult{ApprovalInputVersion: 2},
			},
			wantPending: true,
		},
		{
			name:        "done matching version is current",
			planVersion: 2,
			planCheckRun: &store.PlanCheckRunMessage{
				Status: store.PlanCheckRunStatusDone,
				Result: &storepb.PlanCheckRunResult{ApprovalInputVersion: 2},
			},
			wantCurrent: true,
		},
		{
			name:        "done stale version is not current",
			planVersion: 2,
			planCheckRun: &store.PlanCheckRunMessage{
				Status: store.PlanCheckRunStatusDone,
				Result: &storepb.PlanCheckRunResult{ApprovalInputVersion: 1},
			},
		},
		{
			name:        "missing result defaults to version zero",
			planVersion: 0,
			planCheckRun: &store.PlanCheckRunMessage{
				Status: store.PlanCheckRunStatusDone,
				Result: &storepb.PlanCheckRunResult{},
			},
			wantCurrent: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current, pending := isPlanCheckRunCurrentForApprovalInputVersion(tt.planCheckRun, tt.planVersion)
			require.Equal(t, tt.wantCurrent, current)
			require.Equal(t, tt.wantPending, pending)
		})
	}
}

func TestUnfoldDatabaseTargetsUsesResolvedDatabaseGroup(t *testing.T) {
	database := &store.DatabaseMessage{
		InstanceID:   "prod",
		DatabaseName: "app",
	}
	databaseGroup := &v1pb.DatabaseGroup{
		Name: "projects/project/databaseGroups/group",
		MatchedDatabases: []*v1pb.DatabaseGroup_Database{{
			Name: common.FormatDatabase(database.InstanceID, database.DatabaseName),
		}},
	}

	got, err := unfoldDatabaseTargets(
		context.Background(),
		// nil store is intentional: the resolved-group path must not touch the store.
		nil,
		[]string{databaseGroup.Name},
		"project",
		[]*store.DatabaseMessage{database},
		databaseGroup,
	)
	require.NoError(t, err)
	require.Equal(t, []string{common.FormatDatabase(database.InstanceID, database.DatabaseName)}, got)
}

func TestUnfoldDatabaseTargetsFallsBackWhenResolvedGroupNameDiffers(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)
	allDatabases := setupApprovalDatabaseGroupFixture(ctx, t, s)

	got, err := unfoldDatabaseTargets(
		ctx,
		s,
		[]string{"projects/project-a/databaseGroups/group"},
		"project-a",
		allDatabases,
		&v1pb.DatabaseGroup{Name: "projects/project-a/databaseGroups/other"},
	)
	require.NoError(t, err)
	require.Equal(t, []string{"instances/prod/databases/app"}, got)
}

func TestUnfoldSpecTargetsDirectTargetDoesNotListProjectDatabases(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)
	setupApprovalDatabaseGroupFixture(ctx, t, s)

	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "other",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)

	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO db (instance, name, project, metadata)
		VALUES ($1, $2, $3, $4::jsonb)
	`, "other", "broken", "project-a", `{"labels":"not-a-map"}`)
	require.NoError(t, err)

	targets, err := unfoldSpecTargets(ctx, s, []*storepb.PlanConfig_Spec{{
		Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
			ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
				Targets: []string{"instances/prod/databases/app"},
			},
		},
	}}, "project-a", nil, nil)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, "prod", targets[0].database.InstanceID)
	require.Equal(t, "app", targets[0].database.DatabaseName)
}

func TestUnfoldSpecTargetsResolvesEveryTarget(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)
	_, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace, project) VALUES
			('prod', 'default', NULL), ('staging', 'default', NULL), ('team', 'default', 'project-a');
		INSERT INTO db (instance, name, project) VALUES
			('prod', 'app', 'project-a'), ('staging', 'app', 'project-a'),
			('team', 'app', 'project-a'), ('prod', 'other', 'project-b');
	`)
	require.NoError(t, err)

	const prodApp, stagingApp, teamApp = "instances/prod/databases/app", "instances/staging/databases/app", "projects/project-a/instances/team/databases/app"
	for _, tc := range []struct {
		name    string
		targets []string
		wantErr string
	}{
		{name: "request order, with a duplicate", targets: []string{teamApp, stagingApp, prodApp, stagingApp}},
		{name: "missing", targets: []string{prodApp, "instances/prod/databases/missing"}, wantErr: `database "instances/prod/databases/missing" not found`},
		{name: "in another project", targets: []string{"instances/prod/databases/other"}, wantErr: `database "instances/prod/databases/other" not found`},
		{name: "names another project", targets: []string{"projects/project-b/instances/team/databases/app"}, wantErr: `does not belong to project "project-a"`},
		{name: "not canonical", targets: []string{"instances/team/databases/app"}, wantErr: "is not canonical for its instance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			targets, err := unfoldSpecTargets(ctx, s, []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{Targets: tc.targets},
				},
			}}, "project-a", nil, nil)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			var got []string
			for _, target := range targets {
				got = append(got, target.database.ResourceName())
			}
			require.Equal(t, tc.targets, got)
		})
	}
}

func TestBuildCELVariablesForDatabaseChangeCreatesMissingPlanCheckRun(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)

	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID:   "project-a",
		Name:        "plan-a",
		Description: "",
		Config: &storepb.PlanConfig{
			ApprovalInputVersion: 2,
			Specs: []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
						Targets: []string{"instances/prod/databases/app"},
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)

	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "project-a",
		CreatorEmail: "creator@example.com",
		Title:        "issue-a",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Description:  "",
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	celVarsList, approvalInputVersion, done, err := buildCELVariablesForDatabaseChange(ctx, s, issue)
	require.NoError(t, err)
	require.False(t, done)
	require.Nil(t, celVarsList)
	require.EqualValues(t, 2, approvalInputVersion)

	planCheckRun, err := s.GetPlanCheckRun(ctx, "project-a", plan.UID)
	require.NoError(t, err)
	require.NotNil(t, planCheckRun)
	require.Equal(t, store.PlanCheckRunStatusAvailable, planCheckRun.Status)
	require.EqualValues(t, 2, planCheckRun.Result.GetApprovalInputVersion())
}

func TestFindApprovalTemplateForIssueSkipsDatabaseChangeAfterRolloutWhenApprovalRequired(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: "project-a",
		Workspace:  "default",
		Setting:    &storepb.Project{RequireIssueApproval: true},
	}))

	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID:   "project-a",
		Name:        "plan-a",
		Description: "",
		Config: &storepb.PlanConfig{
			ApprovalInputVersion: 2,
			HasRollout:           true,
			Specs: []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_CreateDatabaseConfig{
					CreateDatabaseConfig: &storepb.PlanConfig_CreateDatabaseConfig{
						Target:      "instances/prod",
						Database:    "app",
						Environment: "prod",
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)

	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "project-a",
		CreatorEmail: "creator@example.com",
		Title:        "issue-a",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Description:  "",
		Payload:      &storepb.Issue{Labels: []string{"prod"}},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, false, "")
	require.NoError(t, err)
	_, err = findApprovalTemplateForIssue(ctx, s, licenseService, issue, &storepb.WorkspaceApprovalSetting{})
	require.NoError(t, err)

	got, err := s.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}, UID: &issue.UID})
	require.NoError(t, err)
	require.Nil(t, got.Payload.GetApproval())
	require.Equal(t, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, got.Payload.GetRiskLevel())
}

func TestFindApprovalTemplateForIssueCompletesAfterRolloutWhenApprovalNotRequired(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)

	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID:   "project-a",
		Name:        "plan-a",
		Description: "",
		Config: &storepb.PlanConfig{
			ApprovalInputVersion: 2,
			HasRollout:           true,
			Specs: []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_CreateDatabaseConfig{
					CreateDatabaseConfig: &storepb.PlanConfig_CreateDatabaseConfig{
						Target:      "instances/prod",
						Database:    "app",
						Environment: "prod",
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)

	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "project-a",
		CreatorEmail: "creator@example.com",
		Title:        "issue-a",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Description:  "",
		Payload:      &storepb.Issue{Labels: []string{"prod"}},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, false, "")
	require.NoError(t, err)
	_, err = findApprovalTemplateForIssue(ctx, s, licenseService, issue, &storepb.WorkspaceApprovalSetting{})
	require.NoError(t, err)

	got, err := s.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"project-a"}, UID: &issue.UID})
	require.NoError(t, err)
	require.True(t, got.Payload.GetApproval().GetApprovalFindingDone())
	require.EqualValues(t, 2, got.Payload.GetApproval().GetApprovalInputVersion())
	require.Nil(t, got.Payload.GetApproval().GetApprovalTemplate())
}

func TestApprovalFindingRequiresVerifiedPolicy(t *testing.T) {
	s := setupApprovalRunnerStore(t.Context(), t)
	license, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, true, "")
	require.NoError(t, err)
	issue := &store.IssueMessage{Type: storepb.Issue_ROLE_GRANT, Payload: &storepb.Issue{}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = evaluateApprovalTemplateForIssue(ctx, s, license, issue, &store.ProjectMessage{Workspace: "default"}, &storepb.WorkspaceApprovalSetting{})
	require.ErrorIs(t, err, enterprise.ErrPolicyUnavailable)
	require.Nil(t, issue.Payload.Approval)
}

func TestProcessIssueSkipsDraft(t *testing.T) {
	ctx := context.Background()
	s := setupApprovalRunnerStore(ctx, t)

	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "draft plan",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_CreateDatabaseConfig{
					CreateDatabaseConfig: &storepb.PlanConfig_CreateDatabaseConfig{
						Target:      "instances/prod",
						Database:    "app",
						Environment: "prod",
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)

	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "project-a",
		CreatorEmail: "creator@example.com",
		Title:        "draft issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{Draft: true},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, false, "")
	require.NoError(t, err)

	NewRunner(s, b, nil, licenseService).processIssue(ctx, bus.IssueRef{
		ProjectID: issue.ProjectID,
		UID:       issue.UID,
	})

	gotIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{
		ProjectIDs: []string{issue.ProjectID},
		UID:        &issue.UID,
	})
	require.NoError(t, err)
	require.NotNil(t, gotIssue)
	require.True(t, gotIssue.Payload.GetDraft())
	require.Nil(t, gotIssue.Payload.GetApproval())

	gotPlan, err := s.GetPlan(ctx, &store.FindPlanMessage{
		ProjectID: issue.ProjectID,
		UID:       &plan.UID,
	})
	require.NoError(t, err)
	require.NotNil(t, gotPlan)
	require.False(t, gotPlan.Config.GetHasRollout())
	require.Empty(t, b.RolloutCreationChan)
}

func createIssueAwaitingApprovalFinding(ctx context.Context, t *testing.T, s *store.Store) *store.IssueMessage {
	t.Helper()
	_, err := s.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_WORKSPACE_APPROVAL,
		Workspace: "default",
		Value:     &storepb.WorkspaceApprovalSetting{},
	})
	require.NoError(t, err)
	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "plan",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{{
				Config: &storepb.PlanConfig_Spec_CreateDatabaseConfig{
					CreateDatabaseConfig: &storepb.PlanConfig_CreateDatabaseConfig{
						Target:      "instances/prod",
						Database:    "app",
						Environment: "prod",
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)
	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "project-a",
		CreatorEmail: "creator@example.com",
		Title:        "issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)
	return issue
}

func TestRunnerRecoversLostApprovalCheckEvent(t *testing.T) {
	ctx := t.Context()
	s := setupApprovalRunnerStore(ctx, t)
	issue := createIssueAwaitingApprovalFinding(ctx, t, s)
	_, err := s.GetDB().ExecContext(ctx, `UPDATE issue SET updated_at = now() - INTERVAL '2 minutes'`)
	require.NoError(t, err)

	b, err := bus.New()
	require.NoError(t, err)
	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, false, "")
	require.NoError(t, err)
	runner := NewRunner(s, b, nil, licenseService)
	runner.sweepInterval = 10 * time.Millisecond

	runCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go runner.Run(runCtx, &wg)
	defer wg.Wait()
	defer stop()

	select {
	case ref := <-b.RolloutCreationChan:
		require.Equal(t, bus.PlanRef{ProjectID: issue.ProjectID, PlanID: *issue.PlanUID}, ref)
	case <-time.After(10 * time.Second):
		t.Fatal("the issue is still waiting for its approval finding")
	}
	got, err := s.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{issue.ProjectID}, UID: &issue.UID})
	require.NoError(t, err)
	require.True(t, got.Payload.GetApproval().GetApprovalFindingDone())
}

func TestConcurrentApprovalFindingsNotifyOnce(t *testing.T) {
	ctx := t.Context()
	s := setupApprovalRunnerStore(ctx, t)
	issue := createIssueAwaitingApprovalFinding(ctx, t, s)

	const replicas = 2
	var evaluated sync.WaitGroup
	evaluated.Add(replicas)
	errs := make([]error, replicas)
	events := make([][]Event, replicas)
	var wg sync.WaitGroup
	for i := range replicas {
		evaluator := &ApprovalEvaluator{
			workflow: NewWorkflow(s),
			evaluateApproval: func(_ context.Context, issue *store.IssueMessage, _ *store.ProjectMessage, _ *storepb.WorkspaceApprovalSetting) error {
				issue.Payload.Approval = &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
				return nil
			},
			beforeCommit: func() {
				evaluated.Done()
				evaluated.Wait()
			},
		}
		wg.Go(func() {
			result, err := evaluator.ApplyApprovalTemplate(ctx, ApplyApprovalTemplateInput{
				Workspace: "default",
				ProjectID: issue.ProjectID,
				IssueUID:  issue.UID,
			})
			errs[i] = err
			if result != nil {
				events[i] = result.Events
			}
		})
	}
	wg.Wait()

	winner, loser := 0, 1
	if errs[winner] != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, errs[winner])
	require.Equal(t, []Event{ApprovalRequestedEvent{}}, events[winner])
	var workflowErr *Error
	require.ErrorAs(t, errs[loser], &workflowErr)
	require.Equal(t, ErrorConflict, workflowErr.Code)
	require.Empty(t, events[loser])
}

func TestApplyApprovalTemplateResolvesProjectInstanceOutsideRequestContext(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)

	environment := "prod"
	projectID := "project-a"
	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID:    "prod",
		Workspace:     workspaceID,
		ProjectID:     &projectID,
		EnvironmentID: &environment,
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    projectID,
		InstanceID:   "prod",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)

	plan, err := s.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: projectID,
		Name:      "approval plan",
		Config: &storepb.PlanConfig{
			ApprovalInputVersion: 2,
			Specs: []*storepb.PlanConfig_Spec{{
				Id: "change",
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
						Targets: []string{"projects/project-a/instances/prod/databases/app"},
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)
	issue, err := s.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    projectID,
		CreatorEmail: "creator@example.com",
		Title:        "approval issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)
	created, err := s.CreatePlanCheckRun(ctx, &store.PlanCheckRunMessage{
		ProjectID: projectID,
		PlanUID:   plan.UID,
		Result:    &storepb.PlanCheckRunResult{ApprovalInputVersion: 2},
	})
	require.NoError(t, err)
	require.True(t, created)
	planCheckRun, err := s.GetPlanCheckRun(ctx, projectID, plan.UID)
	require.NoError(t, err)
	require.NoError(t, s.UpdatePlanCheckRun(ctx, projectID, store.PlanCheckRunStatusDone, &storepb.PlanCheckRunResult{
		ApprovalInputVersion: 2,
	}, planCheckRun.UID))

	evaluator := &ApprovalEvaluator{workflow: NewWorkflow(s)}
	evaluator.evaluateApproval = func(ctx context.Context, issue *store.IssueMessage, _ *store.ProjectMessage, _ *storepb.WorkspaceApprovalSetting) error {
		_, approvalInputVersion, done, err := buildCELVariablesForIssue(ctx, s, issue)
		if err != nil {
			return err
		}
		if !done {
			return errors.New("approval variables are not ready")
		}
		issue.Payload.Approval = &storepb.IssuePayloadApproval{
			ApprovalFindingDone:  true,
			ApprovalInputVersion: approvalInputVersion,
		}
		return nil
	}
	result, err := evaluator.ApplyApprovalTemplate(ctx, ApplyApprovalTemplateInput{
		Workspace: workspaceID,
		ProjectID: projectID,
		IssueUID:  issue.UID,
	})
	require.NoError(t, err)
	require.True(t, result.Applied)
	require.True(t, result.Issue.Payload.GetApproval().GetApprovalFindingDone())
}

func TestBuildCELVariablesForAccessGrantResolvesProjectInstanceWithoutCache(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)

	accessGrant, err := s.CreateAccessGrant(ctx, &store.AccessGrantMessage{
		ProjectID: projectID,
		Creator:   "creator@example.com",
		Status:    storepb.AccessGrant_PENDING,
		Payload: &storepb.AccessGrantPayload{
			Targets: []string{"projects/project-a/instances/prod/databases/app"},
		},
	})
	require.NoError(t, err)

	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	variables, done, err := buildCELVariablesForAccessGrant(ctx, s, &store.IssueMessage{
		ProjectID: projectID,
		Payload:   &storepb.Issue{AccessGrantId: accessGrant.ID},
	})
	require.NoError(t, err)
	require.True(t, done)
	require.Len(t, variables, 1)
	require.Equal(t, "prod", variables[0][common.CELAttributeResourceInstanceID])
	require.Equal(t, "app", variables[0][common.CELAttributeResourceDatabaseName])
	require.Equal(t, storepb.Engine_POSTGRES.String(), variables[0][common.CELAttributeResourceDBEngine])
	require.Equal(t, "prod", variables[0][common.CELAttributeResourceEnvironmentID])
}

func TestEvaluateAccessGrantApproval(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)
	project, err := s.GetProject(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceID: &projectID})
	require.NoError(t, err)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	request := func(unmask bool) *storepb.AccessGrantPayload {
		return &storepb.AccessGrantPayload{
			Targets: []string{"projects/project-a/instances/prod/databases/app"},
			Query:   "SELECT 1",
			Unmask:  unmask,
		}
	}

	_, _, err = EvaluateAccessGrantApproval(ctx, s, project, request(true))
	require.ErrorContains(t, err, "WORKSPACE_APPROVAL")

	_, err = s.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_WORKSPACE_APPROVAL,
		Workspace: workspaceID,
		Value: &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{
			{
				Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
				Condition: &expr.Expr{Expression: "true"},
				Template:  &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			},
			{
				Source:    storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
				Condition: &expr.Expr{Expression: `resource.database_name == "app" && request.unmask`},
				Template:  &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/workspaceDBA"}}},
			},
		}},
	})
	require.NoError(t, err)

	unmasked, _, err := EvaluateAccessGrantApproval(ctx, s, project, request(true))
	require.NoError(t, err)
	require.True(t, unmasked.GetApprovalFindingDone())
	require.Equal(t, []string{"roles/workspaceDBA"}, unmasked.GetApprovalTemplate().GetFlow().GetRoles())

	plain, riskLevel, err := EvaluateAccessGrantApproval(ctx, s, project, request(false))
	require.NoError(t, err)
	require.True(t, plain.GetApprovalFindingDone())
	require.Nil(t, plain.GetApprovalTemplate(), "a rule for another source does not apply to an access request")
	require.Equal(t, storepb.RiskLevel_LOW, riskLevel)
}

func newApprovalLicenseService(ctx context.Context, t *testing.T, s *store.Store, workspaceID string) *enterprise.LicenseService {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, s, false, string(privateKey))
	require.NoError(t, err)
	licensetest.SetPublicKey(t, licenses, &key.PublicKey)
	_, err = s.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_SYSTEM, Workspace: workspaceID, Value: &storepb.SystemSetting{}})
	require.NoError(t, err)
	license, err := licenses.CreateLicense(&enterprise.LicenseParams{Plan: v1pb.PlanType_ENTERPRISE.String(), Seats: 10, Instances: 10, WorkspaceID: workspaceID})
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, workspaceID, license))
	return licenses
}

func TestEvaluateRoleGrantApproval(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)
	project, err := s.GetProject(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceID: &projectID})
	require.NoError(t, err)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	setRule := func(condition string) {
		_, err := s.UpsertSetting(ctx, &store.SettingMessage{
			Name:      storepb.SettingName_WORKSPACE_APPROVAL,
			Workspace: workspaceID,
			Value: &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
				Source:    storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE,
				Condition: &expr.Expr{Expression: condition},
				Template:  &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			}}},
		})
		require.NoError(t, err)
	}
	request := func(role string) *store.IssueMessage {
		return &store.IssueMessage{ProjectID: projectID, Type: storepb.Issue_ROLE_GRANT, Payload: &storepb.Issue{
			RoleGrant: &storepb.RoleGrant{Role: role, User: "users/creator@example.com"},
		}}
	}
	licenses := newApprovalLicenseService(ctx, t, s, workspaceID)

	setRule(`request.role == "roles/projectDeveloper"`)
	covered := request("roles/projectDeveloper")
	approval, _, err := EvaluateRoleGrantApproval(ctx, s, licenses, project, covered)
	require.NoError(t, err)
	require.True(t, approval.GetApprovalFindingDone())
	require.Equal(t, []string{"roles/projectOwner"}, approval.GetApprovalTemplate().GetFlow().GetRoles())
	require.Nil(t, covered.Payload.GetApproval(), "the request is not changed")

	approval, _, err = EvaluateRoleGrantApproval(ctx, s, licenses, project, request("roles/projectViewer"))
	require.NoError(t, err)
	require.True(t, approval.GetApprovalFindingDone())
	require.Nil(t, approval.GetApprovalTemplate())

	setRule("no_such_variable == 1")
	_, _, err = EvaluateRoleGrantApproval(ctx, s, licenses, project, request("roles/projectViewer"))
	require.Error(t, err)
}

func TestBuildCELVariablesForAccessGrantRejectsArchivedProjectInstanceWithoutCache(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)

	accessGrant, err := s.CreateAccessGrant(ctx, &store.AccessGrantMessage{
		ProjectID: projectID,
		Creator:   "creator@example.com",
		Status:    storepb.AccessGrant_PENDING,
		Payload: &storepb.AccessGrantPayload{
			Targets: []string{"projects/project-a/instances/prod/databases/app"},
		},
	})
	require.NoError(t, err)
	deleted := true
	instanceID := "prod"
	_, err = s.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		Workspace:  workspaceID,
		ResourceID: &instanceID,
		Deleted:    &deleted,
	})
	require.NoError(t, err)

	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	_, _, err = buildCELVariablesForAccessGrant(ctx, s, &store.IssueMessage{
		ProjectID: projectID,
		Payload:   &storepb.Issue{AccessGrantId: accessGrant.ID},
	})
	require.ErrorContains(t, err, `instance "prod" has been deleted`)
}

func TestGetDatabasesForRoleGrantRejectsEveryNoncanonicalAlias(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)

	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	_, err := getDatabasesForRoleGrant(ctx, s, projectID, []string{
		"instances/prod/databases/app",
		"projects/project-a/instances/prod/databases/app",
	})
	require.ErrorContains(t, err, `instance "prod" not found in requested scope`)
}

func TestGetDatabasesForRoleGrantRejectsNoncanonicalScopeForMissingDatabase(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	projectID := "project-a"
	setupApprovalProjectInstanceDatabase(ctx, t, s)

	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	_, err := getDatabasesForRoleGrant(ctx, s, projectID, []string{
		"instances/prod/databases/missing",
	})
	require.ErrorContains(t, err, `instance "prod" not found in requested scope`)
}

func TestRoleGrantDatabaseScopePreservesProductionApproval(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "workspace-a"
	const projectID = "project-a"
	const devDatabase = "projects/project-a/instances/dev/databases/app"
	s := setupApprovalRunnerStoreInWorkspace(ctx, t, workspaceID)
	setupApprovalProjectInstanceDatabase(ctx, t, s)
	_, err := s.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_ENVIRONMENT,
		Workspace: workspaceID,
		Value: &storepb.EnvironmentSetting{Environments: []*storepb.EnvironmentSetting_Environment{
			{Id: "dev", Title: "Development"},
			{Id: "prod", Title: "Production"},
		}},
	})
	require.NoError(t, err)
	devEnvironment := "dev"
	project := projectID
	_, err = s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID:    "dev",
		Workspace:     workspaceID,
		ProjectID:     &project,
		EnvironmentID: &devEnvironment,
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    projectID,
		InstanceID:   "dev",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, workspaceID)
	approvalSetting := &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{
		{
			Source:    storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE,
			Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`},
			Template:  &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
		},
	}}
	for _, tc := range []struct {
		name         string
		condition    string
		environments []string
		wantApproval bool
	}{
		{
			name:         "negated database membership",
			condition:    `!(resource.database in ["` + devDatabase + `"])`,
			environments: []string{"dev", "prod"},
			wantApproval: true,
		},
		{
			name:         "database or unrelated table predicate",
			condition:    `resource.database == "` + devDatabase + `" || resource.table_name.contains("orders")`,
			environments: []string{"dev", "prod"},
			wantApproval: true,
		},
		{
			name:         "positive database bound with table predicate",
			condition:    `resource.database in ["` + devDatabase + `"] && resource.table_name.contains("orders")`,
			environments: []string{"dev"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			variables, done, err := buildCELVariablesForRoleGrant(ctx, s, &store.IssueMessage{
				ProjectID: projectID,
				Payload: &storepb.Issue{RoleGrant: &storepb.RoleGrant{
					Role:      "roles/sqlEditorUser",
					Condition: &expr.Expr{Expression: tc.condition},
				}},
			})
			require.NoError(t, err)
			require.True(t, done)
			var environments []string
			for _, variable := range variables {
				environment, ok := variable[common.CELAttributeResourceEnvironmentID].(string)
				require.True(t, ok)
				environments = append(environments, environment)
			}
			require.ElementsMatch(t, tc.environments, environments)

			template, err := getApprovalTemplate(approvalSetting, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, variables)
			require.NoError(t, err)
			if tc.wantApproval {
				require.NotNil(t, template)
				require.Equal(t, []string{"roles/projectOwner"}, template.GetFlow().GetRoles())
			} else {
				require.Nil(t, template)
			}
		})
	}
}

func setupApprovalProjectInstanceDatabase(ctx context.Context, t *testing.T, s *store.Store) {
	t.Helper()
	const workspaceID = "workspace-a"
	projectID := "project-a"
	environment := "prod"
	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID:    "prod",
		Workspace:     workspaceID,
		ProjectID:     &projectID,
		EnvironmentID: &environment,
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    projectID,
		InstanceID:   "prod",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)
}

func setupApprovalRunnerStore(ctx context.Context, t *testing.T) *store.Store {
	return setupApprovalRunnerStoreInWorkspace(ctx, t, "default")
}

func setupApprovalRunnerStoreInWorkspace(ctx context.Context, t *testing.T, workspaceID string) *store.Store {
	t.Helper()

	db, s, _ := testcontainer.NewMetadataDB(t)

	_, err := db.ExecContext(ctx, "INSERT INTO workspace (resource_id) VALUES ($1)", workspaceID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO principal (name, email, password_hash) VALUES ('creator', 'creator@example.com', 'unused')")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', $1, 'Project A')", workspaceID)
	require.NoError(t, err)

	return s
}

func setupApprovalDatabaseGroupFixture(ctx context.Context, t *testing.T, s *store.Store) []*store.DatabaseMessage {
	t.Helper()

	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "prod",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "project-a",
		InstanceID:   "prod",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)
	_, err = s.CreateDatabaseGroup(ctx, &store.DatabaseGroupMessage{
		ProjectID:  "project-a",
		ResourceID: "group",
		Title:      "group",
		Expression: &expr.Expr{Expression: `resource.database_name == "app"`},
	})
	require.NoError(t, err)

	projectID := "project-a"
	allDatabases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &projectID})
	require.NoError(t, err)
	return allDatabases
}

// TestApprovalTemplateMatchesOnEngineWithoutStatementReport is the BYT-10131
// regression. BigQuery is outside engines.StatementReport, so no
// SQL summary report exists and statement.sql_type used to be absent from the
// activation; cel-go resolved it to an unknown and the rule was dropped as a
// non-match, so the issue reported "No approval required". Both polarities are
// covered: before the fix the DDL rule wrongly skipped approval, and the DML
// rule would still skip it under a plain "UNKNOWN" default.
func TestApprovalTemplateMatchesOnEngineWithoutStatementReport(t *testing.T) {
	const ddlRule = `!(statement.sql_type in ["INSERT", "UPDATE", "DELETE"]) && resource.environment_id == "prod"`
	const dmlRule = `statement.sql_type in ["INSERT", "UPDATE", "DELETE"] && resource.environment_id == "prod"`
	const mergeRule = `statement.sql_type in ["INSERT", "UPDATE", "DELETE", "MERGE"] && resource.environment_id == "prod"`
	const ddlRuleWithMerge = `!(statement.sql_type in ["INSERT", "UPDATE", "DELETE", "MERGE"]) && resource.environment_id == "prod"`
	const mergeStatement = "MERGE INTO `users` t USING `staging` s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.name = s.name;"

	tests := []struct {
		name       string
		expression string
		statement  string
		wantMatch  bool
	}{
		{"ddl rule matches ALTER TABLE", ddlRule, "ALTER TABLE `users` ADD COLUMN status STRING;", true},
		{"ddl rule skips INSERT", ddlRule, "INSERT INTO `users` (id) VALUES (1);", false},
		{"dml rule matches INSERT", dmlRule, "INSERT INTO `users` (id) VALUES (1);", true},
		{"dml rule skips ALTER TABLE", dmlRule, "ALTER TABLE `users` ADD COLUMN status STRING;", false},
		// MERGE writes rows, so a DML rule that names it must fire and the
		// DDL rule must not. Only the googlesql engines emit MERGE today.
		{"dml rule matches MERGE when named", mergeRule, mergeStatement, true},
		{"ddl rule skips MERGE when named", ddlRuleWithMerge, mergeStatement, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			statementTypes := statementTypesFromParser(storepb.Engine_BIGQUERY, tt.statement)
			a.NotEmpty(statementTypes, "BigQuery must classify the statement without a summary report")

			celVars := expandCELVars(map[string]any{
				common.CELAttributeResourceEnvironmentID: "prod",
				common.CELAttributeResourceProjectID:     "project",
				common.CELAttributeResourceDBEngine:      storepb.Engine_BIGQUERY.String(),
				common.CELAttributeStatementText:         tt.statement,
			}, statementTypes, nil)

			template, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{
				Rules: []*storepb.WorkspaceApprovalSetting_Rule{
					{
						Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
						Condition: &expr.Expr{Expression: tt.expression},
						Template:  &storepb.ApprovalTemplate{Title: "DDL Prod"},
					},
				},
			}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, celVars)
			a.NoError(err)
			if tt.wantMatch {
				a.NotNil(template)
				a.Equal("DDL Prod", template.Title)
			} else {
				a.Nil(template)
			}
		})
	}
}

func TestApprovalTemplateRoutesExecute(t *testing.T) {
	rules := []*storepb.WorkspaceApprovalSetting_Rule{
		{
			Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
			Condition: &expr.Expr{Expression: `statement.sql_type in ["DROP_TABLE", "ALTER_TABLE"]`},
			Template:  &storepb.ApprovalTemplate{Title: "Schema change"},
		},
		{
			Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
			Condition: &expr.Expr{Expression: `statement.sql_type == "EXECUTE"`},
			Template:  &storepb.ApprovalTemplate{Title: "Execute"},
		},
		{
			Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
			Condition: &expr.Expr{Expression: `resource.environment_id == "prod"`},
			Template:  &storepb.ApprovalTemplate{Title: "Fallback"},
		},
	}

	tests := []struct {
		name      string
		statement string
		want      string
	}{
		{"procedure call takes the execute rule", "EXEC dbo.usp_ArchiveOrders @Days = 30;", "Execute"},
		{"dynamic SQL takes the execute rule", "EXEC ('DROP TABLE dbo.Orders');", "Execute"},
		{"system procedure takes the execute rule", "EXEC sp_executesql N'DROP TABLE dbo.Orders';", "Execute"},
		{"unclassified statement takes the fallback rule", "GRANT SELECT ON dbo.Orders TO reporting;", "Fallback"},
		{"an earlier rule wins for a mixed sheet", "EXEC dbo.usp_ArchiveOrders;\nDROP TABLE dbo.Orders;", "Schema change"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			statementTypes := statementTypesFromParser(storepb.Engine_MSSQL, tt.statement)
			a.NotEmpty(statementTypes)

			celVars := expandCELVars(map[string]any{
				common.CELAttributeResourceEnvironmentID: "prod",
				common.CELAttributeResourceProjectID:     "project",
				common.CELAttributeResourceDBEngine:      storepb.Engine_MSSQL.String(),
				common.CELAttributeStatementText:         tt.statement,
			}, statementTypes, nil)

			template, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{Rules: rules}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, celVars)
			a.NoError(err)
			a.NotNil(template)
			a.Equal(tt.want, template.Title)
		})
	}
}

// A sheet of N statements yields N type entries, all identical when the sheet
// repeats one statement. Every rule is evaluated against every activation, so
// without deduplication a large sheet costs tens of thousands of pointless
// evaluations per target, multiplied again by a database group's target count.
func TestExpandCELVarsDeduplicatesActivations(t *testing.T) {
	a := require.New(t)
	base := map[string]any{common.CELAttributeResourceProjectID: "project"}

	repeated := make([]storepb.StatementType, 10000)
	for i := range repeated {
		repeated[i] = storepb.StatementType_INSERT
	}
	a.Len(expandCELVars(base, repeated, nil), 1)

	// Distinct types survive, in first-seen order.
	mixed := []storepb.StatementType{
		storepb.StatementType_INSERT,
		storepb.StatementType_ALTER_TABLE,
		storepb.StatementType_INSERT,
	}
	got := expandCELVars(base, mixed, nil)
	a.Len(got, 2)
	a.Equal("INSERT", got[0][common.CELAttributeStatementSQLType])
	a.Equal("ALTER_TABLE", got[1][common.CELAttributeStatementSQLType])

	// Deduplication is over the (type, table) pair, not the type alone.
	pairs := expandCELVars(base, mixed, []string{"users", "users", "orders"})
	a.Len(pairs, 4)

	// UNSPECIFIED collapses like any other value.
	unspecified := []storepb.StatementType{
		storepb.StatementType_STATEMENT_TYPE_UNSPECIFIED,
		storepb.StatementType_STATEMENT_TYPE_UNSPECIFIED,
	}
	a.Len(expandCELVars(base, unspecified, nil), 1)
}

// OceanBase runs the statement report, so its statement.sql_type comes from the
// report's StatementTypes that parser.GetStatementTypes produces
// (BYT-10136). Cells cover both rule polarities, fail-closed handling of an
// unclassified statement, first-matching-rule order on a mixed sheet, and the
// risk level derived from the same list.
func TestApprovalRuleMatchesOceanBaseSummaryReport(t *testing.T) {
	const ddlRule = `!(statement.sql_type in ["INSERT", "UPDATE", "DELETE"]) && resource.db_engine == "OCEANBASE"`
	const dmlRule = `statement.sql_type in ["INSERT", "UPDATE", "DELETE"] && resource.db_engine == "OCEANBASE"`
	const (
		insertStmt     = "INSERT INTO t1 (id, c1) VALUES (1, 'a');"
		updateStmt     = "UPDATE t1 SET c1 = 'x' WHERE id = 1;"
		alterStmt      = "ALTER TABLE t1 ADD COLUMN c2 INT;"
		dropStmt       = "DROP TABLE t1;"
		setSessionStmt = "SET SESSION ob_query_timeout = 10000000;"
	)
	ddl := &storepb.WorkspaceApprovalSetting_Rule{
		Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
		Condition: &expr.Expr{Expression: ddlRule},
		Template:  &storepb.ApprovalTemplate{Title: "DDL"},
	}
	dml := &storepb.WorkspaceApprovalSetting_Rule{
		Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
		Condition: &expr.Expr{Expression: dmlRule},
		Template:  &storepb.ApprovalTemplate{Title: "DML"},
	}

	tests := []struct {
		name      string
		statement string
		rules     []*storepb.WorkspaceApprovalSetting_Rule
		wantTitle string
		wantRisk  storepb.RiskLevel
	}{
		{"dml rule matches UPDATE", updateStmt, []*storepb.WorkspaceApprovalSetting_Rule{dml}, "DML", storepb.RiskLevel_MODERATE},
		{"ddl rule matches ALTER TABLE", alterStmt, []*storepb.WorkspaceApprovalSetting_Rule{ddl}, "DDL", storepb.RiskLevel_MODERATE},
		{"dml rule skips ALTER TABLE", alterStmt, []*storepb.WorkspaceApprovalSetting_Rule{dml}, "", storepb.RiskLevel_MODERATE},
		{"ddl rule skips UPDATE", updateStmt, []*storepb.WorkspaceApprovalSetting_Rule{ddl}, "", storepb.RiskLevel_MODERATE},
		{"INSERT is DML and low risk", insertStmt, []*storepb.WorkspaceApprovalSetting_Rule{dml}, "DML", storepb.RiskLevel_LOW},
		{"DROP TABLE is DDL and high risk", dropStmt, []*storepb.WorkspaceApprovalSetting_Rule{ddl}, "DDL", storepb.RiskLevel_HIGH},
		// The MySQL-family classifier keeps UNSPECIFIED, which is outside the DML
		// list, so the negated DML rule catches it.
		{"unclassified SET SESSION fails closed to the ddl rule", setSessionStmt, []*storepb.WorkspaceApprovalSetting_Rule{ddl}, "DDL", storepb.RiskLevel_LOW},
		{"unclassified SET SESSION does not pass as DML", setSessionStmt, []*storepb.WorkspaceApprovalSetting_Rule{dml}, "", storepb.RiskLevel_LOW},
		// Rules iterate outer, activations inner: the first rule any statement of
		// the sheet satisfies wins. Listing the DDL rule first protects a mixed
		// sheet; listing the DML no-approval rule first lets the DDL ride along.
		{"mixed sheet takes the DDL rule when it is listed first", updateStmt + "\n" + alterStmt, []*storepb.WorkspaceApprovalSetting_Rule{ddl, dml}, "DDL", storepb.RiskLevel_MODERATE},
		{"mixed sheet takes the DML rule when it is listed first", updateStmt + "\n" + alterStmt, []*storepb.WorkspaceApprovalSetting_Rule{dml, ddl}, "DML", storepb.RiskLevel_MODERATE},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			stmts, err := parser.ParseStatements(storepb.Engine_OCEANBASE, tt.statement)
			a.NoError(err)
			statementTypes, err := parser.GetStatementTypes(storepb.Engine_OCEANBASE, stmts)
			a.NoError(err)
			a.NotEmpty(statementTypes, "the OceanBase summary report must carry statement types")

			report := &storepb.PlanCheckRunResult_Result_SqlSummaryReport{StatementTypes: statementTypes}
			celVars := expandCELVars(map[string]any{
				common.CELAttributeResourceEnvironmentID: "test",
				common.CELAttributeResourceProjectID:     "project",
				common.CELAttributeResourceDBEngine:      storepb.Engine_OCEANBASE.String(),
				common.CELAttributeStatementText:         tt.statement,
			}, report.StatementTypes, nil)

			a.Equal(tt.wantRisk, calculateRiskLevelFromCELVars(celVars))

			template, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{Rules: tt.rules}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, celVars)
			a.NoError(err)
			if tt.wantTitle == "" {
				a.Nil(template)
				return
			}
			a.NotNil(template)
			a.Equal(tt.wantTitle, template.Title)
		})
	}
}

func TestApprovalRuleMatchesMSSQLAliasTarget(t *testing.T) {
	strict := &storepb.WorkspaceApprovalSetting_Rule{
		Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
		Condition: &expr.Expr{Expression: `statement.sql_type == "UPDATE" && resource.table_name.matches("(?i)^(orders)$")`},
		Template:  &storepb.ApprovalTemplate{Title: "Trigger tables"},
	}
	general := &storepb.WorkspaceApprovalSetting_Rule{
		Source:    storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE,
		Condition: &expr.Expr{Expression: "true"},
		Template:  &storepb.ApprovalTemplate{Title: "General"},
	}
	tests := []struct {
		name      string
		statement string
		wantTitle string
	}{
		{"aliased UPDATE of a listed table", `UPDATE o SET o.status = 'x' FROM dbo.Orders AS o WHERE o.id = 1;`, "Trigger tables"},
		{"alias named like a listed table writes another table", `UPDATE Orders SET name = 'x' FROM dbo.Customers AS Orders WHERE Orders.id = 1;`, "General"},
		{"UPDATE of an unlisted table", `UPDATE dbo.Customers SET name = 'x' WHERE id = 1;`, "General"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := require.New(t)
			stmts, err := parser.ParseStatements(storepb.Engine_MSSQL, tt.statement)
			a.NoError(err)
			statementTypes, err := parser.GetStatementTypes(storepb.Engine_MSSQL, stmts)
			a.NoError(err)
			changeSummary, err := parser.ExtractChangedResources(storepb.Engine_MSSQL, "db", "dbo", nil, stmts, tt.statement)
			a.NoError(err)

			report := &storepb.PlanCheckRunResult_Result_SqlSummaryReport{
				StatementTypes:   statementTypes,
				ChangedResources: changeSummary.ChangedResources.Build(),
			}
			tableNames, _ := changedTables(report)
			celVars := expandCELVars(map[string]any{
				common.CELAttributeResourceEnvironmentID: "prod",
				common.CELAttributeResourceProjectID:     "project",
				common.CELAttributeResourceDBEngine:      storepb.Engine_MSSQL.String(),
				common.CELAttributeStatementText:         tt.statement,
			}, report.StatementTypes, tableNames)

			template, err := getApprovalTemplate(&storepb.WorkspaceApprovalSetting{
				Rules: []*storepb.WorkspaceApprovalSetting_Rule{strict, general},
			}, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, celVars)
			a.NoError(err)
			a.NotNil(template)
			a.Equal(tt.wantTitle, template.Title)
		})
	}
}

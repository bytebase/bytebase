package tests

import (
	"context"
	"fmt"
	"path"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// TestApprovalRuleMatching pins which workspace approval rule an issue gets its
// approval template from.
//
//nolint:tparallel // Subtests rewrite one workspace's approval rules.
func TestApprovalRuleMatching(t *testing.T) {
	t.Parallel()
	ctl, ctx := startWorkspace(context.Background(), t)
	instance := createPgInstance(ctx, t, ctl, "instance")
	prodDatabase := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, uniqueDB("approval_prod")).Name
	testEnvironment, err := ctl.getEnvironment(ctx, "test")
	require.NoError(t, err)
	testDatabase := dbTargetName(instance, uniqueDB("approval_test"))
	require.NoError(t, ctl.createDatabase(ctx, ctl.project, instance, testEnvironment, path.Base(testDatabase), ""))

	const (
		changeDatabase = v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE
		fallback       = v1pb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED
		prod           = `resource.environment_id == "prod"`
	)
	project := fmt.Sprintf(`resource.project_id == "%s"`, path.Base(ctl.project.Name))

	for _, tc := range []struct {
		name   string
		target string
		rules  []*v1pb.WorkspaceApprovalSetting_Rule
		want   string // the template's title, "" for no template
	}{
		{
			name:   "a condition on the engine",
			target: prodDatabase,
			rules:  []*v1pb.WorkspaceApprovalSetting_Rule{approvalRule(changeDatabase, `resource.db_engine == "POSTGRES"`, "engine")},
			want:   "engine",
		},
		{
			name:   "the first matching rule wins",
			target: prodDatabase,
			rules:  []*v1pb.WorkspaceApprovalSetting_Rule{approvalRule(changeDatabase, prod, "first"), approvalRule(changeDatabase, `true`, "catch-all")},
			want:   "first",
		},
		{
			name:   "no rule matches",
			target: testDatabase,
			rules:  []*v1pb.WorkspaceApprovalSetting_Rule{approvalRule(changeDatabase, prod, "prod only")},
		},
		{
			name:   "the fallback applies when no source rule matches",
			target: testDatabase,
			rules:  []*v1pb.WorkspaceApprovalSetting_Rule{approvalRule(changeDatabase, prod, "prod only"), approvalRule(fallback, project, "fallback")},
			want:   "fallback",
		},
		{
			name:   "a source rule wins over a fallback listed before it",
			target: prodDatabase,
			rules:  []*v1pb.WorkspaceApprovalSetting_Rule{approvalRule(fallback, project, "fallback"), approvalRule(changeDatabase, prod, "source")},
			want:   "source",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := require.New(t)
			writeWorkspaceApproval(ctx, t, ctl, &v1pb.WorkspaceApprovalSetting{Rules: tc.rules})
			sheet := createSheetWithContent(ctx, t, ctl, ctl.project, []byte("CREATE TABLE approval_test (id INTEGER PRIMARY KEY);"))
			plan := createPlanWithSpecs(ctx, t, ctl, ctl.project, []taskSpec{{sheet, tc.target}})
			issue := createIssueForPlan(ctx, t, ctl, ctl.project, plan, tc.name)
			waitForApprovalFindingDone(ctx, t, ctl, issue)

			got, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issue.Name}))
			a.NoError(err)
			a.Equal(tc.want, got.Msg.GetApprovalTemplate().GetTitle())
			if tc.want == "" {
				a.Nil(got.Msg.ApprovalTemplate)
				a.Contains([]v1pb.ApprovalStatus{v1pb.ApprovalStatus_APPROVED, v1pb.ApprovalStatus_SKIPPED}, got.Msg.ApprovalStatus)
			}
		})
	}
}

// approvalRule is a rule whose template a workspace owner approves.
func approvalRule(source v1pb.WorkspaceApprovalSetting_Rule_Source, condition, title string) *v1pb.WorkspaceApprovalSetting_Rule {
	return &v1pb.WorkspaceApprovalSetting_Rule{
		Source:    source,
		Condition: &expr.Expr{Expression: condition},
		Template: &v1pb.ApprovalTemplate{
			Title: title,
			Flow:  &v1pb.ApprovalFlow{Roles: []string{"roles/workspaceOwner"}},
		},
	}
}

func TestApprovalFindingRerunsPlanCheckForStaleApprovalInputVersion(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	databaseName := ctl.createTestDatabase(ctx, t).Name
	writeWorkspaceApproval(ctx, t, ctl, &v1pb.WorkspaceApprovalSetting{Rules: []*v1pb.WorkspaceApprovalSetting_Rule{
		approvalRule(v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, `statement.text.contains("stale_approval_b")`, "Postgres change approval B"),
		approvalRule(v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, `statement.text.contains("stale_approval_a")`, "Postgres change approval A"),
	}})
	sheet1 := createSheetWithContent(ctx, t, ctl, ctl.project, []byte("CREATE TABLE stale_approval_a (id INTEGER PRIMARY KEY);"))
	sheet2 := createSheetWithContent(ctx, t, ctl, ctl.project, []byte("CREATE TABLE stale_approval_b (id INTEGER PRIMARY KEY);"))

	specID := uuid.NewString()
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan: &v1pb.Plan{
			Title: "Approval input version plan",
			Specs: []*v1pb.Plan_Spec{{
				Id: specID,
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
						Targets: []string{databaseName},
						Sheet:   sheet1,
					},
				},
			}},
		},
	}))
	a.NoError(err)

	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: ctl.project.Name,
		Issue: &v1pb.Issue{
			Title:       "Approval input version issue",
			Type:        v1pb.Issue_DATABASE_CHANGE,
			Description: "Testing approval input version rerun",
			Plan:        planResp.Msg.Name,
		},
	}))
	a.NoError(err)

	waitForApprovalFindingDone(ctx, t, ctl, issueResp.Msg)

	gotIssueResp, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issueResp.Msg.Name}))
	a.NoError(err)
	a.NotEqual(v1pb.ApprovalStatus_CHECKING, gotIssueResp.Msg.ApprovalStatus)
	a.Equal("Postgres change approval A", gotIssueResp.Msg.GetApprovalTemplate().GetTitle())

	updatedPlanResp, err := ctl.planServiceClient.UpdatePlan(ctx, connect.NewRequest(&v1pb.UpdatePlanRequest{
		Plan: &v1pb.Plan{
			Name: planResp.Msg.Name,
			Specs: []*v1pb.Plan_Spec{{
				Id: specID,
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
						Targets: []string{databaseName},
						Sheet:   sheet2,
					},
				},
			}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}},
	}))
	a.NoError(err)

	waitForApprovalFindingDone(ctx, t, ctl, issueResp.Msg)

	gotIssueResp, err = ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issueResp.Msg.Name}))
	a.NoError(err)
	a.NotEqual(v1pb.ApprovalStatus_CHECKING, gotIssueResp.Msg.ApprovalStatus)
	a.Equal("Postgres change approval B", gotIssueResp.Msg.GetApprovalTemplate().GetTitle())

	checkResp, err := ctl.planServiceClient.GetPlanCheckRun(ctx, connect.NewRequest(&v1pb.GetPlanCheckRunRequest{
		Name: fmt.Sprintf("%s/planCheckRun", updatedPlanResp.Msg.Name),
	}))
	a.NoError(err)
	a.Equal(v1pb.PlanCheckRun_DONE, checkResp.Msg.Status)
}

//nolint:tparallel // Subtests share one server lifecycle.
func TestApprovalActionRejectsStaleApprovalInputVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	stores := getStore(t, ctl.server)

	t.Run("ApproveIssue", func(t *testing.T) {
		issue, staleApproval, approver := createStaleApprovalInputVersionIssue(ctx, t, ctl, stores, "stale-approve")

		withImpersonation(ctx, t, ctl, approver, func() {
			_, err := ctl.issueServiceClient.ApproveIssue(ctx, connect.NewRequest(&v1pb.ApproveIssueRequest{
				Name:    issue.Name,
				Comment: "approve stale approval",
			}))
			require.Error(t, err)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		})

		got, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issue.Name}))
		require.NoError(t, err)
		require.Equal(t, v1pb.ApprovalStatus_PENDING, got.Msg.ApprovalStatus)
		requireApprovalPayloadApproverCount(ctx, t, stores, issue.Name, len(staleApproval.Approvers))
	})

	t.Run("RejectIssue", func(t *testing.T) {
		issue, staleApproval, approver := createStaleApprovalInputVersionIssue(ctx, t, ctl, stores, "stale-reject")

		withImpersonation(ctx, t, ctl, approver, func() {
			_, err := ctl.issueServiceClient.RejectIssue(ctx, connect.NewRequest(&v1pb.RejectIssueRequest{
				Name:    issue.Name,
				Comment: "reject stale approval",
			}))
			require.Error(t, err)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		})

		got, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issue.Name}))
		require.NoError(t, err)
		require.Equal(t, v1pb.ApprovalStatus_PENDING, got.Msg.ApprovalStatus)
		requireApprovalPayloadApproverCount(ctx, t, stores, issue.Name, len(staleApproval.Approvers))
	})

	t.Run("RequestIssue", func(t *testing.T) {
		issue, staleApproval, approver := createStaleApprovalInputVersionIssue(ctx, t, ctl, stores, "stale-request")
		staleApproval.Approvers = append(staleApproval.Approvers, &storepb.IssuePayloadApproval_Approver{
			Status:    storepb.IssuePayloadApproval_Approver_REJECTED,
			Principal: common.FormatUserEmail(approver.Email),
		})
		writeIssueApprovalPayload(ctx, t, stores, issue.Name, staleApproval)

		_, err := ctl.issueServiceClient.RequestIssue(ctx, connect.NewRequest(&v1pb.RequestIssueRequest{
			Name:    issue.Name,
			Comment: "request stale approval",
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		got, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{Name: issue.Name}))
		require.NoError(t, err)
		require.Equal(t, v1pb.ApprovalStatus_REJECTED, got.Msg.ApprovalStatus)
		requireApprovalPayloadApproverCount(ctx, t, stores, issue.Name, len(staleApproval.Approvers))
	})
}

func createStaleApprovalInputVersionIssue(ctx context.Context, t *testing.T, ctl *controller, stores *store.Store, suffix string) (*v1pb.Issue, *storepb.IssuePayloadApproval, testApprover) {
	t.Helper()
	project := ctl.createTestProject(ctx, t, suffix)

	target := createPgDatabaseOn(ctx, t, ctl, project, createPgInstance(ctx, t, ctl, "instance"), uniqueDB("db")).Name

	disableSelfApproval(ctx, t, ctl, project)
	installWorkspaceApprovalRule(ctx, t, ctl, project, []string{"roles/projectOwner"})
	approver := provisionApprover(ctx, t, ctl, project, suffix, "roles/projectOwner")

	sheet1 := createSheetWithContent(ctx, t, ctl, project, []byte(fmt.Sprintf("CREATE TABLE %s_a (id INTEGER PRIMARY KEY);", strings.ReplaceAll(suffix, "-", "_"))))

	specID := uuid.NewString()
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Title: "Stale approval input version plan " + suffix,
			Specs: []*v1pb.Plan_Spec{{
				Id: specID,
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
						Targets: []string{target},
						Sheet:   sheet1,
					},
				},
			}},
		},
	}))
	require.NoError(t, err)

	issue := createIssueForPlan(ctx, t, ctl, project, planResp.Msg, "stale approval input version "+suffix)
	waitForIssuePending(ctx, t, ctl, issue)

	_, issueUID, err := common.GetProjectIDIssueUID(issue.Name)
	require.NoError(t, err)
	projectID, err := common.GetProjectID(project.Name)
	require.NoError(t, err)
	storeIssue, err := stores.GetIssue(ctx, &store.FindIssueMessage{
		ProjectIDs: []string{projectID},
		UID:        &issueUID,
	})
	require.NoError(t, err)
	require.NotNil(t, storeIssue)
	staleApproval := proto.CloneOf(storeIssue.Payload.Approval)

	_, planUID, err := common.GetProjectIDPlanID(planResp.Msg.Name)
	require.NoError(t, err)
	plan, err := stores.GetPlan(ctx, &store.FindPlanMessage{ProjectID: projectID, UID: &planUID})
	require.NoError(t, err)
	require.NotNil(t, plan)
	storeProject, err := stores.GetProjectByResourceID(ctx, projectID)
	require.NoError(t, err)
	require.NotNil(t, storeProject)
	_, err = review.NewWorkflow(stores).UpdatePlan(ctx, review.UpdatePlanInput{
		Workspace: storeProject.Workspace,
		PlanUID:   plan.UID,
		ProjectID: plan.ProjectID,
		Specs:     new(proto.CloneOf(plan.Config).GetSpecs()),
	})
	require.NoError(t, err)

	writeIssueApprovalPayload(ctx, t, stores, issue.Name, staleApproval)
	return issue, staleApproval, approver
}

func createSheetWithContent(ctx context.Context, t *testing.T, ctl *controller, project *v1pb.Project, content []byte) string {
	t.Helper()
	resp, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: project.Name,
		Sheet:  &v1pb.Sheet{Content: content},
	}))
	require.NoError(t, err)
	return resp.Msg.Name
}

func writeIssueApprovalPayload(ctx context.Context, t *testing.T, stores *store.Store, issueName string, approval *storepb.IssuePayloadApproval) {
	t.Helper()
	projectID, issueUID, err := common.GetProjectIDIssueUID(issueName)
	require.NoError(t, err)
	_, err = stores.UpdateIssue(ctx, projectID, issueUID, &store.UpdateIssueMessage{
		PayloadUpsert: &storepb.Issue{
			Approval: approval,
		},
	})
	require.NoError(t, err)
}

func requireApprovalPayloadApproverCount(ctx context.Context, t *testing.T, stores *store.Store, issueName string, count int) {
	t.Helper()
	projectID, issueUID, err := common.GetProjectIDIssueUID(issueName)
	require.NoError(t, err)
	issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{
		ProjectIDs: []string{projectID},
		UID:        &issueUID,
	})
	require.NoError(t, err)
	require.NotNil(t, issue)
	require.Len(t, issue.Payload.GetApproval().GetApprovers(), count)
}

// TestFallbackRuleValidation tests that SOURCE_UNSPECIFIED rules
// can only use resource.project_id in conditions.
func TestFallbackRuleValidation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	write := func(condition string) error {
		_, err := ctl.settingServiceClient.UpdateSetting(ctx, connect.NewRequest(&v1pb.UpdateSettingRequest{
			AllowMissing: true,
			Setting: &v1pb.Setting{
				Name: "settings/WORKSPACE_APPROVAL",
				Value: &v1pb.SettingValue{
					Value: &v1pb.SettingValue_WorkspaceApproval{
						WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{
							Rules: []*v1pb.WorkspaceApprovalSetting_Rule{
								approvalRule(v1pb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, condition, "Fallback Rule"),
							},
						},
					},
				},
			},
		}))
		return err
	}
	a.NoError(write(`resource.project_id == "proj-123"`))
	a.ErrorContains(write(`resource.environment_id == "prod"`), "fallback rules can only use resource.project_id")
}

// TestSelfApprovalBlocked tests that when a project has allowSelfApproval disabled,
// the issue creator cannot approve or reject their own issue, but another eligible user can.
func TestSelfApprovalBlocked(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project := ctl.createTestProject(ctx, t, "self-approval-test")
	instance := createPgInstance(ctx, t, ctl, "instance")
	database := createPgDatabaseOn(ctx, t, ctl, project, instance, uniqueDB("self_approval"))
	disableSelfApproval(ctx, t, ctl, project)
	clearWorkspaceApprovalRules(ctx, t, ctl)
	installWorkspaceApprovalRule(ctx, t, ctl, project, []string{"roles/projectOwner"})

	// demo@example.com creates the issue (already has projectOwner role as project creator)
	sheet := createSheetWithContent(ctx, t, ctl, project, []byte("CREATE TABLE self_approval_test (id INTEGER PRIMARY KEY);"))
	plan := createPlanWithSpecs(ctx, t, ctl, project, []taskSpec{{sheet, database.Name}})
	issue := createIssueForPlan(ctx, t, ctl, project, plan, "self approval")
	waitForIssuePending(ctx, t, ctl, issue)

	// Try to approve as creator (should fail due to self-approval restriction)
	_, err := ctl.issueServiceClient.ApproveIssue(ctx, connect.NewRequest(&v1pb.ApproveIssueRequest{
		Name: issue.Name,
	}))
	a.Error(err, "Self-approval should be blocked")
	a.Equal(connect.CodePermissionDenied, connect.CodeOf(err))

	// Try to reject as creator (should fail due to self-approval restriction)
	_, err = ctl.issueServiceClient.RejectIssue(ctx, connect.NewRequest(&v1pb.RejectIssueRequest{
		Name: issue.Name,
	}))
	a.Error(err, "Self-reject should be blocked")
	a.Equal(connect.CodePermissionDenied, connect.CodeOf(err))

	// Another project owner can approve.
	approver := provisionApprover(ctx, t, ctl, project, "self-approval", "roles/projectOwner")
	approveIssueAs(ctx, t, ctl, issue, approver)
	issueGetResp, err := ctl.issueServiceClient.GetIssue(ctx, connect.NewRequest(&v1pb.GetIssueRequest{
		Name: issue.Name,
	}))
	a.NoError(err)
	a.Equal(v1pb.ApprovalStatus_APPROVED, issueGetResp.Msg.ApprovalStatus)
}

package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestSQLReviewForPostgreSQL pins how the plan check runs a review config: the
// rules run at their configured levels against the synced schema and a live
// connection, and the policy's state turns them off. What each rule finds is
// omni's, tested there.
func TestSQLReviewForPostgreSQL(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startWorkspace(context.Background(), t)

	rule := func(ruleType v1pb.SQLReviewRule_Type, level v1pb.SQLReviewRule_Level) *v1pb.SQLReviewRule {
		return &v1pb.SQLReviewRule{Type: ruleType, Level: level, Engine: v1pb.Engine_POSTGRES}
	}
	namingPK := rule(v1pb.SQLReviewRule_NAMING_INDEX_PK, v1pb.SQLReviewRule_WARNING)
	namingPK.Payload = &v1pb.SQLReviewRule_NamingPayload{
		NamingPayload: &v1pb.SQLReviewRule_NamingRulePayload{
			Format:    "^$|^pk_{{table}}_{{column_list}}$",
			MaxLength: 64,
		},
	}
	createdConfig, err := ctl.reviewConfigServiceClient.CreateReviewConfig(ctx, connect.NewRequest(&v1pb.CreateReviewConfigRequest{
		ReviewConfig: &v1pb.ReviewConfig{
			Name:    common.FormatReviewConfig(generateRandomString("review")),
			Title:   "Prod",
			Enabled: true,
			Rules: []*v1pb.SQLReviewRule{
				// Driver-dependent: this rule EXPLAINs each DML statement, so it only
				// produces advice when the plan check executor hands the advisor a live
				// connection. It is the one rule here that covers that wiring, which the
				// advisor-level tests cannot: they pass a driver in directly.
				rule(v1pb.SQLReviewRule_STATEMENT_DML_DRY_RUN, v1pb.SQLReviewRule_WARNING),
				namingPK,
				rule(v1pb.SQLReviewRule_STATEMENT_WHERE_REQUIRE_UPDATE_DELETE, v1pb.SQLReviewRule_ERROR),
				rule(v1pb.SQLReviewRule_SCHEMA_BACKWARD_COMPATIBILITY, v1pb.SQLReviewRule_WARNING),
			},
		},
	}))
	a.NoError(err)

	policy, err := ctl.orgPolicyServiceClient.CreatePolicy(ctx, connect.NewRequest(&v1pb.CreatePolicyRequest{
		Parent: "environments/prod",
		Policy: &v1pb.Policy{
			Type: v1pb.PolicyType_TAG,
			Policy: &v1pb.Policy_TagPolicy{
				TagPolicy: &v1pb.TagPolicy{
					Tags: map[string]string{
						common.ReservedTagReviewConfig: createdConfig.Msg.Name,
					},
				},
			},
		},
	}))
	a.NoError(err)
	database := ctl.createTestDatabase(ctx, t)

	advice := func(status v1pb.Advice_Level, code int32, title, content string, position *v1pb.Position) *v1pb.PlanCheckRun_Result {
		return &v1pb.PlanCheckRun_Result{
			Status:  status,
			Title:   title,
			Content: content,
			Code:    code,
			Report: &v1pb.PlanCheckRun_Result_SqlReviewReport_{
				SqlReviewReport: &v1pb.PlanCheckRun_Result_SqlReviewReport{StartPosition: position},
			},
		}
	}
	noAdvice := []*v1pb.PlanCheckRun_Result{{Status: v1pb.Advice_SUCCESS, Title: "OK"}}
	line1 := &v1pb.Position{Line: 1}
	const deleteAll = "DELETE FROM t"
	for _, tc := range []struct {
		statement string
		run       bool
		want      []*v1pb.PlanCheckRun_Result
	}{
		{
			statement: "CREATE TABLE tech_book(id int, CONSTRAINT pk_tech_book_id PRIMARY KEY (id));",
			run:       true,
			want:      noAdvice,
		},
		{
			statement: "CREATE TABLE user(id);",
			want: []*v1pb.PlanCheckRun_Result{
				advice(v1pb.Advice_ERROR, 201, "Syntax error", `Syntax error at line 1: syntax error at or near "user"`, &v1pb.Position{Line: 1, Column: 14}),
			},
		},
		{
			statement: deleteAll,
			want: []*v1pb.PlanCheckRun_Result{
				advice(v1pb.Advice_ERROR, 202, "STATEMENT_WHERE_REQUIRE_UPDATE_DELETE", `"DELETE FROM t" requires WHERE clause`, line1),
				advice(v1pb.Advice_WARNING, 208, "STATEMENT_DML_DRY_RUN", `"DELETE FROM t" dry runs failed: ERROR: relation "t" does not exist (SQLSTATE 42P01)`, line1),
			},
		},
		{
			statement: "ALTER INDEX pk_tech_book_id RENAME TO pk1",
			want: []*v1pb.PlanCheckRun_Result{
				advice(v1pb.Advice_WARNING, 306, "NAMING_INDEX_PK", `Primary key in table "tech_book" mismatches the naming convention, expect "^$|^pk_tech_book_id$" but found "pk1"`, line1),
				advice(v1pb.Advice_WARNING, 102, "SCHEMA_BACKWARD_COMPATIBILITY", `"ALTER INDEX pk_tech_book_id RENAME TO pk1" may cause incompatibility with the existing data and code`, line1),
			},
		},
	} {
		result := createIssueAndReturnSQLReviewResult(ctx, a, ctl, ctl.project, database, tc.statement, tc.run)
		equalReviewResultProtos(a, tc.want, result, database.Name, tc.statement)
	}

	// A disabled policy runs none of its rules.
	policy.Msg.Enforce = false
	_, err = ctl.orgPolicyServiceClient.UpdatePolicy(ctx, connect.NewRequest(&v1pb.UpdatePolicyRequest{
		Policy: policy.Msg,
		UpdateMask: &fieldmaskpb.FieldMask{
			Paths: []string{"enforce"},
		},
	}))
	a.NoError(err)
	result := createIssueAndReturnSQLReviewResult(ctx, a, ctl, ctl.project, database, deleteAll, false)
	equalReviewResultProtos(a, noAdvice, result, database.Name, "disabled policy")

	// Nor does a deleted one.
	_, err = ctl.orgPolicyServiceClient.DeletePolicy(ctx, connect.NewRequest(&v1pb.DeletePolicyRequest{
		Name: policy.Msg.Name,
	}))
	a.NoError(err)
	result = createIssueAndReturnSQLReviewResult(ctx, a, ctl, ctl.project, database, deleteAll, false)
	equalReviewResultProtos(a, noAdvice, result, database.Name, "deleted policy")

	// With no user-configured policy the builtin rules still run, and this is the
	// only place that proves it: tech_book was created for real by the run case
	// above, so re-creating it must draw the builtin DDL simulation.
	result = createIssueAndReturnSQLReviewResult(ctx, a, ctl, ctl.project, database, "CREATE TABLE tech_book(id INT);", false)
	equalReviewResultProtos(a, []*v1pb.PlanCheckRun_Result{
		advice(v1pb.Advice_WARNING, 607, "DDL simulation failed", `ERROR: relation "tech_book" already exists (SQLSTATE 42P07)`, line1),
	}, result, database.Name, "builtin rules")
}

func createIssueAndReturnSQLReviewResult(ctx context.Context, a *require.Assertions, ctl *controller, project *v1pb.Project, database *v1pb.Database, statement string, wait bool) []*v1pb.PlanCheckRun_Result {
	sheet, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: project.Name,
		Sheet: &v1pb.Sheet{
			Content: []byte(statement),
		},
	}))
	a.NoError(err)

	plan, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Targets: []string{database.Name},
							Sheet:   sheet.Msg.Name,
						},
					},
				},
			},
		},
	}))
	a.NoError(err)

	result, err := ctl.GetSQLReviewResult(ctx, plan.Msg)
	a.NoError(err)

	var statementAdviseResults []*v1pb.PlanCheckRun_Result
	for _, r := range result.Results {
		if r.Type == v1pb.PlanCheckRun_Result_STATEMENT_ADVISE {
			statementAdviseResults = append(statementAdviseResults, r)
		}
	}

	if wait {
		a.NotNil(result)
		a.Len(statementAdviseResults, 1)
		a.Equal(v1pb.Advice_SUCCESS, statementAdviseResults[0].Status)
		issue, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
			Parent: project.Name,
			Issue: &v1pb.Issue{
				Type:        v1pb.Issue_DATABASE_CHANGE,
				Title:       fmt.Sprintf("change database %s", database.Name),
				Description: fmt.Sprintf("change database %s", database.Name),
				Plan:        plan.Msg.Name,
			},
		}))
		a.NoError(err)
		rollout, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{Parent: plan.Msg.Name}))
		a.NoError(err)
		err = ctl.waitRollout(ctx, issue.Msg.Name, rollout.Msg.Name)
		a.NoError(err)
		// Wait some time till written data becomes consistent.
		time.Sleep(5 * time.Second)
	}

	return statementAdviseResults
}

func equalReviewResultProtos(a *require.Assertions, want, got []*v1pb.PlanCheckRun_Result, expectedTarget, message string) {
	a.Equal(len(want), len(got), message)
	for i := 0; i < len(want); i++ {
		// Verify target matches expected database
		a.Equal(expectedTarget, got[i].Target, message)
		// Verify type is STATEMENT_ADVISE (we filter for this type)
		a.Equal(v1pb.PlanCheckRun_Result_STATEMENT_ADVISE, got[i].Type, message)
		a.NotEmpty(got[i].SheetSha256, message)
		// Compare other fields, ignoring those checked above
		diff := cmp.Diff(want[i], got[i], protocmp.Transform(),
			protocmp.IgnoreFields(&v1pb.PlanCheckRun_Result{}, "target", "type", "sheet_sha256"))
		a.Empty(diff, message)
	}
}

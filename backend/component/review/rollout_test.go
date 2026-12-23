package review

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCreateRolloutAddsMissingTasksAfterRolloutExists(t *testing.T) {
	ctx := context.Background()
	stores := setupWorkflowStore(ctx, t)
	plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "project-a",
		Name:      "plan-a",
		Config:    &storepb.PlanConfig{ApprovalInputVersion: 1},
	}, "creator@example.com")
	require.NoError(t, err)
	workflow := NewWorkflow(stores)

	result, err := workflow.CreateRollout(ctx, CreateRolloutInput{
		Workspace: "default",
		ProjectID: "project-a",
		PlanUID:   plan.UID,
		BuildTasks: func(context.Context, *store.PlanMessage, *store.ProjectMessage) ([]*store.TaskMessage, error) {
			return []*store.TaskMessage{newRolloutReviewTask("database-a", "sheet-a")}, nil
		},
	})
	require.NoError(t, err)
	require.Len(t, result.Tasks, 1)

	result, err = workflow.CreateRollout(ctx, CreateRolloutInput{
		Workspace: "default",
		ProjectID: "project-a",
		PlanUID:   plan.UID,
		BuildTasks: func(context.Context, *store.PlanMessage, *store.ProjectMessage) ([]*store.TaskMessage, error) {
			return []*store.TaskMessage{
				newRolloutReviewTask("database-a", "sheet-a"),
				newRolloutReviewTask("database-b", "sheet-b"),
			}, nil
		},
	})
	require.NoError(t, err)
	require.Len(t, result.Tasks, 1)
	require.Equal(t, "database-b", result.Tasks[0].GetDatabaseName())
}

func newRolloutReviewTask(databaseName, sheetSHA256 string) *store.TaskMessage {
	return &store.TaskMessage{
		InstanceID:   "instance-a",
		DatabaseName: &databaseName,
		Type:         storepb.Task_DATABASE_MIGRATE,
		Payload: &storepb.Task{
			Source: &storepb.Task_SheetSha256{SheetSha256: sheetSHA256},
		},
	}
}

func TestCreateRolloutForIssuelessPlan(t *testing.T) {
	for _, test := range []struct {
		name                 string
		requireIssueApproval bool
		release              string
		wantRefused          bool
	}{
		{name: "issue approval required, sheet-based plan", requireIssueApproval: true, wantRefused: true},
		{name: "issue approval required, release-backed plan", requireIssueApproval: true, release: "projects/project-a/releases/1"},
		{name: "issue approval not required, sheet-based plan"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			stores := setupWorkflowStore(ctx, t)
			require.NoError(t, stores.UpdateProjects(ctx, &store.UpdateProjectMessage{
				Workspace:  "default",
				ResourceID: "project-a",
				Setting:    &storepb.Project{RequireIssueApproval: test.requireIssueApproval},
			}))
			plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
				ProjectID: "project-a",
				Name:      "change database",
				Config: &storepb.PlanConfig{
					ApprovalInputVersion: 1,
					Specs: []*storepb.PlanConfig_Spec{{
						Id: "spec-a",
						Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
							ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
								Targets: []string{"instances/instance-a/databases/database-a"},
								Release: test.release,
							},
						},
					}},
				},
			}, "creator@example.com")
			require.NoError(t, err)

			_, err = NewWorkflow(stores).CreateRollout(ctx, CreateRolloutInput{
				Workspace: "default",
				ProjectID: "project-a",
				PlanUID:   plan.UID,
				BuildTasks: func(context.Context, *store.PlanMessage, *store.ProjectMessage) ([]*store.TaskMessage, error) {
					return []*store.TaskMessage{newRolloutReviewTask("database-a", "sheet-a")}, nil
				},
			})
			got, getErr := stores.GetPlan(ctx, &store.FindPlanMessage{Workspace: "default", ProjectID: "project-a", UID: &plan.UID})
			require.NoError(t, getErr)
			if !test.wantRefused {
				require.NoError(t, err)
				require.True(t, got.Config.GetHasRollout())
				return
			}
			var workflowErr *Error
			require.ErrorAs(t, err, &workflowErr)
			require.Equal(t, ErrorFailedPrecondition, workflowErr.Code)
			require.Equal(t, ReasonIssueRequired, workflowErr.Reason)
			require.False(t, got.Config.GetHasRollout())
			tasks, err := stores.ListTasks(ctx, &store.TaskFind{Workspace: "default", ProjectID: "project-a", PlanID: &plan.UID})
			require.NoError(t, err)
			require.Empty(t, tasks)
		})
	}
}

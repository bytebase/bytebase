package tests

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestIssueApprovalAppliesToIssuelessPlans(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	target := ctl.createTestDatabase(ctx, t).Name

	createPlan := func(config *v1pb.Plan_ChangeDatabaseConfig) *v1pb.Plan {
		config.Targets = []string{target}
		resp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
			Parent: ctl.project.Name,
			Plan: &v1pb.Plan{Specs: []*v1pb.Plan_Spec{{
				Id:     uuid.NewString(),
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: config},
			}}},
		}))
		a.NoError(err)
		return resp.Msg
	}
	createSheetPlan := func() *v1pb.Plan {
		sheet := createSheetWithContent(ctx, t, ctl, ctl.project, []byte("CREATE TABLE issueless_sheet(id INT);"))
		return createPlan(&v1pb.Plan_ChangeDatabaseConfig{Sheet: sheet})
	}
	createRollout := func(plan *v1pb.Plan) (*v1pb.Rollout, error) {
		resp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{Parent: plan.Name}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
	// The run is scheduled an hour out so no task executes during the test.
	runTasks := func(rollout *v1pb.Rollout) error {
		a.NotEmpty(rollout.Stages)
		stage := rollout.Stages[0]
		var tasks []string
		for _, task := range stage.Tasks {
			tasks = append(tasks, task.Name)
		}
		_, err := ctl.rolloutServiceClient.BatchRunTasks(ctx, connect.NewRequest(&v1pb.BatchRunTasksRequest{
			Parent:  stage.Name,
			Tasks:   tasks,
			RunTime: timestamppb.New(time.Now().Add(time.Hour)),
		}))
		return err
	}

	rolloutBeforeApprovalRequired, err := createRollout(createSheetPlan())
	a.NoError(err)

	project := ctl.project
	project.RequireIssueApproval = true
	_, err = ctl.projectServiceClient.UpdateProject(ctx, connect.NewRequest(&v1pb.UpdateProjectRequest{
		Project:    project,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"require_issue_approval"}},
	}))
	a.NoError(err)

	issuelessPlan := createSheetPlan()
	_, err = createRollout(issuelessPlan)
	a.Equal(connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
	a.ErrorContains(err, "the plan has no issue")
	got, err := ctl.planServiceClient.GetPlan(ctx, connect.NewRequest(&v1pb.GetPlanRequest{Name: issuelessPlan.Name}))
	a.NoError(err)
	a.False(got.Msg.HasRollout)

	err = runTasks(rolloutBeforeApprovalRequired)
	a.Equal(connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
	a.ErrorContains(err, "the plan has no issue")

	release, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent: ctl.project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_VERSIONED,
			Files: []*v1pb.Release_File{{
				Path:      "migrations/001__create_gitops.sql",
				Version:   "001",
				Statement: []byte("CREATE TABLE issueless_gitops(id INT);"),
			}},
		},
	}))
	a.NoError(err)
	gitopsRollout, err := createRollout(createPlan(&v1pb.Plan_ChangeDatabaseConfig{Release: release.Msg.Name}))
	a.NoError(err, "a release-backed plan deploys without an issue")
	a.NoError(runTasks(gitopsRollout))
}

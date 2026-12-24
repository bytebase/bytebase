package tests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestProjectInstanceWorkflowTargets(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	pg := sharedPgTarget(t)
	databaseID := uniqueDB("bot36_workflow_database")
	createPgDatabase(t, pg, databaseID)

	otherProject := createProjectForProjectInstanceTest(ctx, t, ctl, "bot36-other-project")
	instance := createProjectInstanceTestInstance(ctx, t, ctl, &ctl.project.Name, "bot36-project-instance", "project instance", pg, databaseID)
	_, err := ctl.instanceServiceClient.SyncInstance(ctx, &v1pb.SyncInstanceRequest{Name: instance.Name})
	a.NoError(err)

	databaseName := fmt.Sprintf("%s/databases/%s", instance.Name, databaseID)
	database, err := ctl.databaseServiceClient.GetDatabase(ctx, &v1pb.GetDatabaseRequest{Name: databaseName})
	a.NoError(err)
	a.Equal(databaseName, database.Name)

	sheet := createSheetWithContent(ctx, t, ctl, ctl.project, []byte("SELECT 1;"))

	changeSpec := func(target string) *v1pb.Plan_Spec {
		return &v1pb.Plan_Spec{
			Id: uuid.NewString(),
			Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
				ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
					Targets: []string{target},
					Sheet:   sheet,
				},
			},
		}
	}

	plan, err := ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{changeSpec(databaseName)}},
	})
	a.NoError(err)
	a.Equal(databaseName, plan.Specs[0].GetChangeDatabaseConfig().Targets[0])

	updated, err := ctl.planServiceClient.UpdatePlan(ctx, &v1pb.UpdatePlanRequest{
		Plan: &v1pb.Plan{
			Name:  plan.Name,
			Specs: []*v1pb.Plan_Spec{changeSpec(databaseName)},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}},
	})
	a.NoError(err)
	a.Equal(databaseName, updated.Specs[0].GetChangeDatabaseConfig().Targets[0])
	crossProjectDatabaseName := fmt.Sprintf("%s/instances/%s/databases/%s", otherProject.Name, "bot36-project-instance", databaseID)
	_, err = ctl.planServiceClient.UpdatePlan(ctx, &v1pb.UpdatePlanRequest{
		Plan: &v1pb.Plan{
			Name:  plan.Name,
			Specs: []*v1pb.Plan_Spec{changeSpec(crossProjectDatabaseName)},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}},
	})
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	workspaceAliasDatabase := fmt.Sprintf("instances/%s/databases/%s", "bot36-project-instance", databaseID)
	_, err = ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{changeSpec(workspaceAliasDatabase)}},
	})
	a.Error(err)

	_, err = ctl.issueServiceClient.CreateIssue(ctx, &v1pb.CreateIssueRequest{
		Parent: ctl.project.Name,
		Issue: &v1pb.Issue{
			Title: "project instance workflow target",
			Type:  v1pb.Issue_DATABASE_CHANGE,
			Plan:  plan.Name,
		},
	})
	a.NoError(err)
	rollout, err := ctl.rolloutServiceClient.CreateRollout(ctx, &v1pb.CreateRolloutRequest{Parent: plan.Name})
	a.NoError(err)
	a.Equal(databaseName, rollout.Stages[0].Tasks[0].Target)

	// The instance's and database's descendant collections answer under the
	// canonical names and refuse the workspace form of the same instance.
	roles, err := ctl.instanceRoleServiceClient.ListInstanceRoles(ctx, &v1pb.ListInstanceRolesRequest{Parent: instance.Name})
	a.NoError(err)
	a.NotEmpty(roles.Roles)
	for _, role := range roles.Roles {
		a.True(strings.HasPrefix(role.Name, instance.Name+"/roles/"), role.Name)
	}
	changelogs, err := ctl.changelogServiceClient.ListChangelogs(ctx, &v1pb.ListChangelogsRequest{Parent: databaseName})
	a.NoError(err)
	for _, changelog := range changelogs.Changelogs {
		a.True(strings.HasPrefix(changelog.Name, databaseName+"/changelogs/"), changelog.Name)
	}
	revisions, err := ctl.revisionServiceClient.ListRevisions(ctx, &v1pb.ListRevisionsRequest{Parent: databaseName})
	a.NoError(err)
	for _, revision := range revisions.Revisions {
		a.True(strings.HasPrefix(revision.Name, databaseName+"/revisions/"), revision.Name)
	}
	_, err = ctl.instanceRoleServiceClient.ListInstanceRoles(ctx, &v1pb.ListInstanceRolesRequest{Parent: "instances/bot36-project-instance"})
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))
	_, err = ctl.changelogServiceClient.ListChangelogs(ctx, &v1pb.ListChangelogsRequest{Parent: workspaceAliasDatabase})
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))
	_, err = ctl.revisionServiceClient.ListRevisions(ctx, &v1pb.ListRevisionsRequest{Parent: workspaceAliasDatabase})
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))

	// A release check confines its targets the same way: the canonical name
	// is checked and answered under that name, the workspace form of the same
	// database is not found, a target spelling another project is malformed
	// for this project, and an archived project checks nothing at all.
	release := &v1pb.Release{
		Type:  v1pb.Release_DECLARATIVE,
		Files: []*v1pb.Release_File{{Path: "schema.sql", Version: "1", Statement: []byte("DROP TABLE obsolete;")}},
	}
	checkRelease := func(parent string, target string) (*v1pb.CheckReleaseResponse, error) {
		resp, err := ctl.releaseServiceClient.CheckRelease(ctx, &v1pb.CheckReleaseRequest{
			Parent:  parent,
			Release: release,
			Targets: []string{target},
		})
		if err != nil {
			return nil, err
		}
		return resp, nil
	}
	checked, err := checkRelease(ctl.project.Name, databaseName)
	a.NoError(err)
	a.Len(checked.Results, 1)
	a.Equal(databaseName, checked.Results[0].Target)
	_, err = checkRelease(ctl.project.Name, workspaceAliasDatabase)
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))
	_, err = checkRelease(ctl.project.Name, crossProjectDatabaseName)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = checkRelease(otherProject.Name, databaseName)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.projectServiceClient.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: otherProject.Name})
	a.NoError(err)
	_, err = checkRelease(otherProject.Name, databaseName)
	a.Equal(connect.CodeFailedPrecondition, connect.CodeOf(err))

	_, err = ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: otherProject.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{changeSpec(databaseName)}},
	})
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	createSpec := func(target string) *v1pb.Plan_Spec {
		return &v1pb.Plan_Spec{
			Id: uuid.NewString(),
			Config: &v1pb.Plan_Spec_CreateDatabaseConfig{
				CreateDatabaseConfig: &v1pb.Plan_CreateDatabaseConfig{
					Target:       target,
					Database:     "bot36_create_database",
					CharacterSet: "UTF8",
					Collation:    "en_US.UTF-8",
					Owner:        "postgres",
				},
			},
		}
	}
	created, err := ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{createSpec(instance.Name)}},
	})
	a.NoError(err)
	a.Equal(instance.Name, created.Specs[0].GetCreateDatabaseConfig().Target)
	_, err = ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: ctl.project.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{createSpec("instances/bot36-project-instance")}},
	})
	a.Error(err)
	_, err = ctl.issueServiceClient.CreateIssue(ctx, &v1pb.CreateIssueRequest{
		Parent: ctl.project.Name,
		Issue: &v1pb.Issue{
			Title: "project instance create database target",
			Type:  v1pb.Issue_DATABASE_CHANGE,
			Plan:  created.Name,
		},
	})
	a.NoError(err)
	createRollout, err := ctl.rolloutServiceClient.CreateRollout(ctx, &v1pb.CreateRolloutRequest{Parent: created.Name})
	a.NoError(err)
	a.Equal(instance.Name, createRollout.Stages[0].Tasks[0].Target)

	_, err = ctl.planServiceClient.CreatePlan(ctx, &v1pb.CreatePlanRequest{
		Parent: otherProject.Name,
		Plan:   &v1pb.Plan{Specs: []*v1pb.Plan_Spec{createSpec(instance.Name)}},
	})
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
}

package tests

import (
	"context"
	"encoding/csv"
	"fmt"
	"path"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/bytebase/omni/v1review/code"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGitOpsCheck(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	instance := createPgInstance(ctx, t, ctl, "gitops-check")
	first := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, uniqueDB("gitops_check")).Name
	second := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, uniqueDB("gitops_check")).Name

	// Create a release with migration files simulating GitOps workflow.
	release := &v1pb.Release{
		Type: v1pb.Release_VERSIONED,
		Files: []*v1pb.Release_File{
			{
				Path:    "migrations/001__create_users_table.sql",
				Version: "001",
				Statement: []byte(`CREATE TABLE users (
					id SERIAL PRIMARY KEY,
					username TEXT NOT NULL UNIQUE,
					email TEXT NOT NULL,
					created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
				);`),
			},
			{
				Path:      "migrations/002__add_email_index.sql",
				Version:   "002",
				Statement: []byte(`CREATE INDEX idx_users_email ON users(email);`),
			},
			{
				// Each file is checked against the database as it is, where users does not exist yet.
				Path:      "migrations/003__normalize_emails.sql",
				Version:   "003",
				Statement: []byte(`UPDATE users SET email = lower(email);`),
			},
		},
	}

	// Check release against one database.
	checkResp, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  ctl.project.Name,
		Release: release,
		Targets: []string{first},
	}))
	a.NoError(err)
	a.Len(checkResp.Msg.Results, 3) // 3 files x 1 target = 3 results

	updateChecked := false
	for _, result := range checkResp.Msg.Results {
		a.Equal(first, result.Target)
		var estimateWarnings []*v1pb.Advice
		for _, advice := range result.Advices {
			if advice.Title == "Affected rows estimate is incomplete" {
				estimateWarnings = append(estimateWarnings, advice)
			}
		}
		if result.File != "migrations/003__normalize_emails.sql" {
			a.Empty(estimateWarnings, result.File)
			continue
		}
		// The UPDATE cannot be explained before users exists, which the check reports instead of failing.
		updateChecked = true
		a.Len(estimateWarnings, 1)
		a.Equal(v1pb.Advice_WARNING, estimateWarnings[0].Status)
		a.Contains(estimateWarnings[0].Content, "Affected rows could not be estimated for 1 of 1 DML statements")
	}
	a.True(updateChecked)

	// Check release against both databases.
	checkResp, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  ctl.project.Name,
		Release: release,
		Targets: []string{first, second},
	}))
	a.NoError(err)
	checkedTargets := map[string]int{}
	for _, result := range checkResp.Msg.Results {
		checkedTargets[result.Target]++
	}
	a.Equal(map[string]int{first: 3, second: 3}, checkedTargets)
}

func TestGitOpsCheckReleaseRiskLevel(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, "CREATE TABLE public.risk_check_target (id INTEGER PRIMARY KEY);")

	release := &v1pb.Release{
		Type: v1pb.Release_VERSIONED,
		Files: []*v1pb.Release_File{
			{
				Path:      "migrations/002__drop_risk_check_target.sql",
				Version:   "002",
				Statement: []byte("DROP TABLE public.risk_check_target;"),
			},
		},
	}

	checkResp, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  ctl.project.Name,
		Release: release,
		Targets: []string{database.Name},
	}))
	a.NoError(err)
	a.Len(checkResp.Msg.Results, 1)
	a.Equal(v1pb.RiskLevel_HIGH, checkResp.Msg.Results[0].RiskLevel)
	a.Equal(v1pb.RiskLevel_HIGH, checkResp.Msg.RiskLevel)
}

func TestGitOpsCheckReleaseVCSUserTracking(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project := ctl.project
	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)

	targets := []string{"instances/missing/databases/missing"}
	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
	}))
	a.Error(err)
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))

	count, err := stores.CountActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Zero(count)

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: []string{"malformed-target"},
		VcsUser: &v1pb.VCSUser{
			VcsType:  v1pb.VCSType_GITHUB,
			UserId:   "malformed-target-user",
			UserName: "malformed-target-user",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	count, err = stores.CountActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Zero(count)

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType:     v1pb.VCSType_GITHUB,
			UserId:      "1001",
			UserName:    "alice",
			DisplayName: "Alice",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeNotFound, connect.CodeOf(err))

	users, err := stores.ListActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Empty(users)

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		VcsUser: &v1pb.VCSUser{
			VcsType:  v1pb.VCSType_GITLAB,
			UserId:   "1002",
			UserName: "bob",
		},
	}))
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	a.ErrorContains(err, "targets cannot be empty")

	count, err = stores.CountActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Zero(count)

	validTarget := ctl.createTestDatabase(ctx, t).Name
	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: []string{validTarget},
		VcsUser: &v1pb.VCSUser{
			VcsType:     v1pb.VCSType_GITHUB,
			UserId:      "1001",
			UserName:    "alice",
			DisplayName: "Alice",
		},
	}))
	a.NoError(err)

	users, err = stores.ListActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Len(users, 1)
	a.Equal(v1pb.VCSType_GITHUB, users[0].VCSType)
	a.Equal("1001", users[0].UserID)
	a.Equal("alice", users[0].Payload.GetUserName())
	a.Equal("Alice", users[0].Payload.GetDisplayName())
}

func TestGitOpsCheckReleaseVCSUserValidation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project := ctl.project
	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)
	targets := []string{"instances/missing/databases/missing"}

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			UserId: "1001",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType: v1pb.VCSType_GITHUB,
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType: v1pb.VCSType_GITHUB,
			UserId:  "1001",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType: v1pb.VCSType(999),
			UserId:  "1001",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType: v1pb.VCSType_GITHUB,
			UserId:  strings.Repeat("u", 257),
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent: project.Name,
		Release: &v1pb.Release{
			Type:  v1pb.Release_Type(999),
			Files: gitOpsVCSUserTestRelease().Files,
		},
		Targets: targets,
		VcsUser: &v1pb.VCSUser{
			VcsType: v1pb.VCSType_GITHUB,
			UserId:  "1001",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))

	count, err := stores.CountActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Zero(count)

	validTarget := ctl.createTestDatabase(ctx, t).Name
	a.NoError(ctl.removeLicense(ctx))
	const freeUserLimit = 20
	for i := 0; i < freeUserLimit; i++ {
		_, err := stores.GetDB().ExecContext(ctx, `
			INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
			VALUES ($1, $2, $3, now(), '{}'::jsonb)
		`, workspaceID, v1pb.VCSType_GITHUB.String(), fmt.Sprintf("seed-%02d", i))
		a.NoError(err)
	}

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: []string{validTarget},
		VcsUser: &v1pb.VCSUser{
			VcsType:  v1pb.VCSType_GITLAB,
			UserId:   "limit-user",
			UserName: "limit-user",
		},
	}))
	a.Error(err)
	a.Equal(connect.CodeResourceExhausted, connect.CodeOf(err))

	count, err = stores.CountActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Equal(freeUserLimit, count)
}

func TestGitOpsCheckReleaseVCSUserMetadataTruncation(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project := ctl.project
	target := ctl.createTestDatabase(ctx, t).Name

	_, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: []string{target},
		VcsUser: &v1pb.VCSUser{
			VcsType:     v1pb.VCSType_GITHUB,
			UserId:      "long-metadata-user",
			UserName:    strings.Repeat("n", 257),
			DisplayName: strings.Repeat("d", 257),
		},
	}))
	a.NoError(err)

	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)
	users, err := stores.ListActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Len(users, 1)
	a.Equal("long-metadata-user", users[0].UserID)
	a.Equal(strings.Repeat("n", 256), users[0].Payload.GetUserName())
	a.Equal(strings.Repeat("d", 256), users[0].Payload.GetDisplayName())
}

func TestGitOpsCheckReleaseVCSUserEmptyDatabaseGroup(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	project := ctl.project
	databaseGroup, err := ctl.databaseGroupServiceClient.CreateDatabaseGroup(ctx, connect.NewRequest(&v1pb.CreateDatabaseGroupRequest{
		Parent:          project.Name,
		DatabaseGroupId: "empty-vcs-user-group",
		DatabaseGroup: &v1pb.DatabaseGroup{
			Title:        "empty VCS user group",
			DatabaseExpr: &expr.Expr{Expression: "false"},
		},
	}))
	a.NoError(err)

	_, err = ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: gitOpsVCSUserTestRelease(),
		Targets: []string{databaseGroup.Msg.Name},
		VcsUser: &v1pb.VCSUser{
			VcsType:  v1pb.VCSType_GITHUB,
			UserId:   "empty-group-user",
			UserName: "empty-group-user",
		},
	}))
	a.NoError(err)

	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)
	users, err := stores.ListActiveVCSProviderUsers(ctx, workspaceID, 90*24*time.Hour)
	a.NoError(err)
	a.Len(users, 1)
	a.Equal("empty-group-user", users[0].UserID)
}

func TestVCSProviderUserActuatorAndExport(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)

	ok, err := stores.TouchVCSProviderUser(ctx, workspaceID, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "1001",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "alice",
			DisplayName: "Alice",
		},
	}, store.VCSProviderUserActiveWindow)
	a.NoError(err)
	a.True(ok)

	_, err = stores.GetDB().ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES ($1, $2, 'inactive-1', now() - interval '91 days', '{"userName":"inactive"}'::jsonb)
	`, workspaceID, v1pb.VCSType_GITHUB.String())
	a.NoError(err)

	info, err := ctl.actuatorServiceClient.GetActuatorInfo(ctx, connect.NewRequest(&v1pb.GetActuatorInfoRequest{}))
	a.NoError(err)
	a.Equal(int32(1), info.Msg.ActiveVcsUserCount)

	_, err = stores.GetDB().ExecContext(ctx, `
		INSERT INTO vcs_provider_user (workspace, vcs_type, user_id, last_seen_at, payload)
		VALUES ($1, $2, '1002', now(), '{"userName":"bob"}'::jsonb)
	`, workspaceID, v1pb.VCSType_GITHUB.String())
	a.NoError(err)
	info, err = ctl.actuatorServiceClient.GetActuatorInfo(ctx, connect.NewRequest(&v1pb.GetActuatorInfoRequest{}))
	a.NoError(err)
	a.Equal(int32(1), info.Msg.ActiveVcsUserCount)

	body, err := ctl.subscriptionServiceClient.ExportVCSProviderUsers(ctx, connect.NewRequest(&v1pb.ExportVCSProviderUsersRequest{}))
	a.NoError(err)
	csv := string(body.Msg.Content)
	a.Contains(csv, "vcs_type,user_id,user_name,display_name,last_seen_at")
	a.Contains(csv, "GITHUB,1001,alice,Alice,")
	a.Contains(csv, "GITHUB,1002,bob,,")
	a.NotContains(csv, "inactive-1")
}

func TestVCSProviderUserExportEscapesSpreadsheetFormulas(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	stores := getStore(t, ctl.server)
	workspaceID, err := stores.GetWorkspaceID(ctx)
	a.NoError(err)

	ok, err := stores.TouchVCSProviderUser(ctx, workspaceID, &store.VCSProviderUserMessage{
		VCSType: v1pb.VCSType_GITHUB,
		UserID:  "=1001",
		Payload: &storepb.VCSProviderUserPayload{
			UserName:    "+alice",
			DisplayName: "-Alice",
		},
	}, store.VCSProviderUserActiveWindow)
	a.NoError(err)
	a.True(ok)

	body, err := ctl.subscriptionServiceClient.ExportVCSProviderUsers(ctx, connect.NewRequest(&v1pb.ExportVCSProviderUsersRequest{}))
	a.NoError(err)
	rows, err := csv.NewReader(strings.NewReader(string(body.Msg.Content))).ReadAll()
	a.NoError(err)
	a.Len(rows, 2)
	a.Equal([]string{"vcs_type", "user_id", "user_name", "display_name", "last_seen_at"}, rows[0])
	a.Equal("GITHUB", rows[1][0])
	a.Equal("'=1001", rows[1][1])
	a.Equal("'+alice", rows[1][2])
	a.Equal("'-Alice", rows[1][3])
}

func gitOpsVCSUserTestRelease() *v1pb.Release {
	return &v1pb.Release{
		Type: v1pb.Release_VERSIONED,
		Files: []*v1pb.Release_File{
			{
				Path:      "migrations/001__create_table.sql",
				Version:   "001",
				Statement: []byte("CREATE TABLE vcs_user_test(id INTEGER PRIMARY KEY);"),
			},
		},
	}
}

func TestGitOpsRollout(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	project := ctl.project
	database := ctl.createTestDatabase(ctx, t).Name

	// Step 1: Create a release containing migration files.
	createReleaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent: project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_VERSIONED,
			Files: []*v1pb.Release_File{
				{
					Path:    "migrations/001__create_products_table.sql",
					Version: "001",
					Statement: []byte(`CREATE TABLE products (
						id SERIAL PRIMARY KEY,
						name TEXT NOT NULL,
						price DECIMAL(10,2) NOT NULL,
						description TEXT,
						created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
					);`),
				},
			},
		},
	}))
	a.NoError(err)
	a.NotNil(createReleaseResp)

	// Step 2: Create a plan with the release field set.
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Title:       "GitOps Deployment Plan",
			Description: "Deploy to test environment",
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Release: createReleaseResp.Msg.Name,
							Targets: []string{
								database,
							},
						},
					},
				},
			},
		},
	}))
	a.NoError(err)
	a.NotNil(planResp)
	plan := planResp.Msg

	// Verify the plan has the release reference.
	a.Len(plan.Specs, 1)
	changeDatabaseConfig := plan.Specs[0].GetChangeDatabaseConfig()
	a.NotNil(changeDatabaseConfig)
	a.Equal(createReleaseResp.Msg.Name, changeDatabaseConfig.Release)

	// A release-backed plan's specs are the release's: editing them here would
	// desynchronize the plan from what was released, so the update is refused
	// and the plan's editor attribution stays with its creator.
	_, err = ctl.planServiceClient.UpdatePlan(ctx, connect.NewRequest(&v1pb.UpdatePlanRequest{
		Plan: &v1pb.Plan{
			Name: plan.Name,
			Specs: []*v1pb.Plan_Spec{{
				Id:     uuid.NewString(),
				Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{}},
			}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"specs"}},
	}))
	a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	a.ErrorContains(err, "created from a release")
	unchanged, err := ctl.planServiceClient.GetPlan(ctx, connect.NewRequest(&v1pb.GetPlanRequest{Name: plan.Name}))
	a.NoError(err)
	a.Equal(plan.LastPlanEditor, unchanged.Msg.LastPlanEditor)

	// Step 3: Create a rollout from the plan.
	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	a.NotNil(rolloutResp)
	rollout := rolloutResp.Msg

	// Create an issue for the rollout.
	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: project.Name,
		Issue: &v1pb.Issue{
			Title:       "GitOps Rollout Issue",
			Description: "Deploy release via GitOps workflow",
			Type:        v1pb.Issue_DATABASE_CHANGE,
			Plan:        plan.Name,
		},
	}))
	a.NoError(err)
	issue := issueResp.Msg

	// Wait for the rollout to complete.
	err = ctl.waitRollout(ctx, issue.Name, rollout.Name)
	a.NoError(err)

	// Verify the schema changes were applied.
	testDBSchemaResp, err := ctl.databaseServiceClient.GetDatabaseSchema(ctx, connect.NewRequest(&v1pb.GetDatabaseSchemaRequest{
		Name: database + "/schema",
	}))
	a.NoError(err)
	testDBSchema := testDBSchemaResp.Msg
	a.Contains(testDBSchema.Schema, "products")
	a.Contains(testDBSchema.Schema, "\"id\" integer DEFAULT nextval")
	a.Contains(testDBSchema.Schema, "\"name\" text NOT NULL")

	// Verify database revision after migration using RevisionService.
	revisionsResp, err := ctl.revisionServiceClient.ListRevisions(ctx, connect.NewRequest(&v1pb.ListRevisionsRequest{
		Parent: database,
	}))
	a.NoError(err)
	revisions := revisionsResp.Msg
	a.NotEmpty(revisions.Revisions, "Database should have revisions after migration")
	a.Len(revisions.Revisions, 1, "Should have exactly 1 revision for the single migration file")

	// Verify the revision details.
	revision := revisions.Revisions[0]
	a.NotEmpty(revision.Name, "Revision should have a name")
	a.Equal(createReleaseResp.Msg.Name, revision.Release, "Revision should reference the correct release")
	a.NotEmpty(revision.Version, "Revision should have a version")
	a.NotNil(revision.CreateTime, "Revision should have a create time")

	// Call CreateRollout on the finished plan.
	// the rollout name is the same as the rollout created above.
	rolloutResp2, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	a.NotNil(rolloutResp2)
	a.Equal(rollout.Name, rolloutResp2.Msg.Name)
}

// TestGitOpsRolloutGhostDirective keeps MySQL deliberately. gh-ost is a MySQL-only
// online schema change tool, so the engine is the workflow here rather than a
// substitutable backing store, and no Postgres equivalent can prove it.
// Everything else in this package tests workflows against Postgres.
func TestGitOpsRolloutGhostDirective(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	mysqlContainer := provisionMySQLInstance(t)

	databaseName := uniqueDB("gitops_rollout_ghost_db")
	mysqlDB := mysqlContainer.GetDB()
	_, err := mysqlDB.Exec(fmt.Sprintf("DROP DATABASE IF EXISTS %v", databaseName))
	a.NoError(err)
	_, err = mysqlDB.Exec("DROP USER IF EXISTS bytebase")
	a.NoError(err)
	_, err = mysqlDB.Exec("CREATE USER 'bytebase' IDENTIFIED WITH mysql_native_password BY 'bytebase'")
	a.NoError(err)
	_, err = mysqlDB.Exec("GRANT ALTER, ALTER ROUTINE, CREATE, CREATE ROUTINE, CREATE VIEW, DELETE, DROP, EVENT, EXECUTE, INDEX, INSERT, PROCESS, REFERENCES, SELECT, SHOW DATABASES, SHOW VIEW, TRIGGER, UPDATE, USAGE, REPLICATION CLIENT, REPLICATION SLAVE, LOCK TABLES, RELOAD ON *.* to bytebase")
	a.NoError(err)

	project := ctl.project

	instanceResp, err := ctl.instanceServiceClient.CreateInstance(ctx, connect.NewRequest(&v1pb.CreateInstanceRequest{
		InstanceId: generateRandomString("instance"),
		Instance: &v1pb.Instance{
			Title:       "gitops-rollout-ghost",
			Engine:      v1pb.Engine_MYSQL,
			Environment: new("environments/test"),
			Activation:  true,
			DataSources: []*v1pb.DataSource{{Type: v1pb.DataSourceType_ADMIN, Host: mysqlContainer.GetHost(), Port: mysqlContainer.GetPort(), Username: "bytebase", Password: "bytebase", Id: "admin"}},
		},
	}))
	a.NoError(err)
	instance := instanceResp.Msg

	backupDBName := engines.BackupDatabaseName(storepb.Engine_MYSQL)
	err = ctl.createDatabaseByRollout(ctx, project, instance, nil, backupDBName)
	a.NoError(err)
	err = ctl.createDatabaseByRollout(ctx, project, instance, nil, databaseName)
	a.NoError(err)

	createReleaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent: project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_VERSIONED,
			Files: []*v1pb.Release_File{
				{
					Path:      "migrations/001__create_book.sql",
					Version:   "001",
					Statement: []byte(mysqlMigrationStatement),
				},
				{
					Path:    "migrations/002__add_author.sql",
					Version: "002",
					Statement: []byte(`-- gh-ost = {}
ALTER TABLE book ADD author VARCHAR(54);`),
				},
			},
		},
	}))
	a.NoError(err)

	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Title:       "GitOps gh-ost deployment",
			Description: "Deploy release with gh-ost directive",
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Release: createReleaseResp.Msg.Name,
							Targets: []string{
								fmt.Sprintf("%s/databases/%s", instance.Name, databaseName),
							},
						},
					},
				},
			},
		},
	}))
	a.NoError(err)
	plan := planResp.Msg

	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	rollout := rolloutResp.Msg

	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: project.Name,
		Issue: &v1pb.Issue{
			Title:       "GitOps gh-ost rollout",
			Description: "Deploy release via versioned release workflow with gh-ost",
			Type:        v1pb.Issue_DATABASE_CHANGE,
			Plan:        plan.Name,
		},
	}))
	a.NoError(err)
	issue := issueResp.Msg

	err = ctl.waitRollout(ctx, issue.Name, rollout.Name)
	a.NoError(err)

	dbSchemaResp, err := ctl.databaseServiceClient.GetDatabaseSchema(ctx, connect.NewRequest(&v1pb.GetDatabaseSchemaRequest{
		Name: fmt.Sprintf("%s/databases/%s/schema", instance.Name, databaseName),
	}))
	a.NoError(err)
	a.Equal(wantDBSchema2, dbSchemaResp.Msg.Schema)

	revisionsResp, err := ctl.revisionServiceClient.ListRevisions(ctx, connect.NewRequest(&v1pb.ListRevisionsRequest{
		Parent: fmt.Sprintf("%s/databases/%s", instance.Name, databaseName),
	}))
	a.NoError(err)
	a.Len(revisionsResp.Msg.Revisions, 2)
	for _, revision := range revisionsResp.Msg.Revisions {
		a.Equal(createReleaseResp.Msg.Name, revision.Release)
	}
}

// TestGitOpsRolloutMultiTarget tests a more complex GitOps scenario:
// - A release with 3 migration files targeting 2 databases (test and prod)
// - Verifies that all files are applied to all target databases
// - Ensures schema consistency across environments
func TestGitOpsRolloutMultiTarget(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	project := ctl.project
	testEnvironment, err := ctl.getEnvironment(ctx, "test")
	a.NoError(err)
	instance := createPgInstance(ctx, t, ctl, "gitops-multi")
	testDatabase := dbTargetName(instance, uniqueDB("gitops_multi_test"))
	a.NoError(ctl.createDatabase(ctx, project, instance, testEnvironment, path.Base(testDatabase), ""))
	prodDatabase := createPgDatabaseOn(ctx, t, ctl, project, instance, uniqueDB("gitops_multi_prod")).Name

	// Step 1: Create a release containing 3 simple migration files.
	createReleaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent: project.Name,
		Release: &v1pb.Release{
			Type: v1pb.Release_VERSIONED,
			Files: []*v1pb.Release_File{
				{
					Path:    "migrations/1.0.0__create_table_one.sql",
					Version: "1.0.0",
					Statement: []byte(`CREATE TABLE table_one (
						id SERIAL PRIMARY KEY,
						name TEXT NOT NULL
					);`),
				},
				{
					Path:    "migrations/1.0.1__create_table_two.sql",
					Version: "1.0.1",
					Statement: []byte(`CREATE TABLE table_two (
						id SERIAL PRIMARY KEY,
						value TEXT NOT NULL
					);`),
				},
				{
					Path:    "migrations/1.0.2__create_table_three.sql",
					Version: "1.0.2",
					Statement: []byte(`CREATE TABLE table_three (
						id SERIAL PRIMARY KEY,
						data TEXT NULL
					);`),
				},
			},
		},
	}))
	a.NoError(err)
	a.NotNil(createReleaseResp)

	// Step 2: Create a plan targeting both test and prod databases.
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Title:       "GitOps Multi-Target Deployment",
			Description: "Deploy 3 migration files to test and prod environments",
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Release: createReleaseResp.Msg.Name,
							Targets: []string{
								testDatabase,
								prodDatabase,
							},
						},
					},
				},
			},
		},
	}))
	a.NoError(err)
	a.NotNil(planResp)
	plan := planResp.Msg

	// Verify the plan configuration.
	a.Len(plan.Specs, 1)
	changeDatabaseConfig := plan.Specs[0].GetChangeDatabaseConfig()
	a.NotNil(changeDatabaseConfig)
	a.Equal(createReleaseResp.Msg.Name, changeDatabaseConfig.Release)
	a.Len(changeDatabaseConfig.Targets, 2) // Both test and prod databases

	// Step 3: Create a rollout from the plan.
	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	a.NotNil(rolloutResp)
	rollout := rolloutResp.Msg

	// Create an issue for the rollout.
	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: project.Name,
		Issue: &v1pb.Issue{
			Title:       "GitOps Multi-Target Rollout",
			Description: "Deploy 3-file release to test and prod via GitOps workflow",
			Type:        v1pb.Issue_DATABASE_CHANGE,
			Plan:        plan.Name,
		},
	}))
	a.NoError(err)
	issue := issueResp.Msg

	// Wait for the rollout to complete.
	err = ctl.waitRollout(ctx, issue.Name, rollout.Name)
	a.NoError(err)

	var schemas []string
	for _, database := range []string{testDatabase, prodDatabase} {
		schemaResp, err := ctl.databaseServiceClient.GetDatabaseSchema(ctx, connect.NewRequest(&v1pb.GetDatabaseSchemaRequest{
			Name: database + "/schema",
		}))
		a.NoError(err)
		schemas = append(schemas, schemaResp.Msg.Schema)
		for _, want := range []string{"table_one", "table_two", "table_three", `"name" text NOT NULL`, `"value" text NOT NULL`, `"data" text`} {
			a.Contains(schemaResp.Msg.Schema, want, database)
		}

		revisions, err := ctl.revisionServiceClient.ListRevisions(ctx, connect.NewRequest(&v1pb.ListRevisionsRequest{Parent: database}))
		a.NoError(err)
		var versions []string
		for _, revision := range revisions.Msg.Revisions {
			a.NotEmpty(revision.Name)
			a.Equal(createReleaseResp.Msg.Name, revision.Release)
			a.NotNil(revision.CreateTime)
			versions = append(versions, revision.Version)
		}
		a.ElementsMatch([]string{"1.0.0", "1.0.1", "1.0.2"}, versions, database)
	}
	a.Equal(schemas[0], schemas[1])

	// Call CreateRollout on the finished plan.
	// the rollout name is the same as the rollout created above.
	rolloutResp2, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	a.NotNil(rolloutResp2)
	a.Equal(rollout.Name, rolloutResp2.Msg.Name)
}

// TestGitOpsCheckAppliedButChanged tests that CheckRelease detects files that have been applied but with different content.
func TestGitOpsCheckAppliedButChanged(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	project := ctl.project
	database := ctl.createTestDatabase(ctx, t).Name

	// Step 1: Create a release with version 1.0.0 file.
	originalRelease := &v1pb.Release{
		Type: v1pb.Release_VERSIONED,
		Files: []*v1pb.Release_File{
			{
				Path:    "migrations/1.0.0__create_users_table.sql",
				Version: "1.0.0",
				Statement: []byte(`CREATE TABLE users (
					id SERIAL PRIMARY KEY,
					username TEXT NOT NULL,
					email TEXT NOT NULL
				);`),
			},
		},
	}

	originalReleaseResp, err := ctl.releaseServiceClient.CreateRelease(ctx, connect.NewRequest(&v1pb.CreateReleaseRequest{
		Parent:  project.Name,
		Release: originalRelease,
	}))
	a.NoError(err)

	// Step 2: Apply the release to a database.
	planResp, err := ctl.planServiceClient.CreatePlan(ctx, connect.NewRequest(&v1pb.CreatePlanRequest{
		Parent: project.Name,
		Plan: &v1pb.Plan{
			Description: "Apply original release to database",
			Specs: []*v1pb.Plan_Spec{
				{
					Id: uuid.NewString(),
					Config: &v1pb.Plan_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &v1pb.Plan_ChangeDatabaseConfig{
							Release: originalReleaseResp.Msg.Name,
							Targets: []string{database},
						},
					},
				},
			},
		},
	}))
	a.NoError(err)
	plan := planResp.Msg

	rolloutResp, err := ctl.rolloutServiceClient.CreateRollout(ctx, connect.NewRequest(&v1pb.CreateRolloutRequest{
		Parent: plan.Name,
	}))
	a.NoError(err)
	rollout := rolloutResp.Msg

	issueResp, err := ctl.issueServiceClient.CreateIssue(ctx, connect.NewRequest(&v1pb.CreateIssueRequest{
		Parent: project.Name,
		Issue: &v1pb.Issue{
			Description: "Apply original release to database",
			Type:        v1pb.Issue_DATABASE_CHANGE,
			Plan:        plan.Name,
		},
	}))
	a.NoError(err)
	issue := issueResp.Msg

	// Wait for the rollout to complete.
	err = ctl.waitRollout(ctx, issue.Name, rollout.Name)
	a.NoError(err)

	// Step 3: Create a release with version 1.0.0 file but with different content.
	modifiedRelease := &v1pb.Release{
		Type: v1pb.Release_VERSIONED,
		Files: []*v1pb.Release_File{
			{
				Path:    "migrations/1.0.0__create_users_table.sql",
				Version: "1.0.0",
				Statement: []byte(`CREATE TABLE users (
					id SERIAL PRIMARY KEY,
					username TEXT NOT NULL,
					email TEXT NOT NULL,
					phone TEXT,
					created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
				);`),
			},
		},
	}

	// Step 4: Call CheckRelease with the modified release against the same target.
	checkResp, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
		Parent:  project.Name,
		Release: modifiedRelease,
		Targets: []string{database},
	}))
	a.NoError(err)
	a.NotNil(checkResp)

	// Step 5: Expect that CheckRelease returns a warning about the changed file.
	a.Len(checkResp.Msg.Results, 1, "Should have 1 result for the single file-target combination")

	result := checkResp.Msg.Results[0]
	a.Equal(database, result.Target)
	a.Equal("migrations/1.0.0__create_users_table.sql", result.File)

	// Verify that CheckRelease detected the file has been applied but modified.
	a.Len(result.Advices, 1, "Should have exactly 1 advice about the modified file")

	advice := result.Advices[0]
	a.Equal(v1pb.Advice_WARNING, advice.Status, "Should return WARNING status for modified applied file")
	a.Equal("Applied file has been modified", advice.Title, "Should have correct warning title")
	a.Contains(advice.Content, "has already been applied to the database, but its content has been modified",
		"Should warn that the file was applied but content changed")
	a.Contains(advice.Content, "Applied SHA256:", "Should include the SHA256 of the applied file")
	a.Contains(advice.Content, "Release SHA256:", "Should include the SHA256 of the new release file")
	a.Contains(advice.Content, "migrations/1.0.0__create_users_table.sql", "Should mention the specific file")
	a.Contains(advice.Content, "version \"1.0.0\"", "Should mention the version")
}

// TestGitOpsCheckDeclarative checks declarative releases of several files.
func TestGitOpsCheckDeclarative(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	users := &v1pb.Release_File{
		Path:    "schema/users.sql",
		Version: "1.0.0",
		Statement: []byte(`CREATE TABLE public.users (
    id SERIAL NOT NULL,
    username VARCHAR(255) NOT NULL,
    CONSTRAINT pk_users PRIMARY KEY (id)
);`),
	}
	errorTitles := func(second string) []string {
		resp, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
			Parent: ctl.project.Name,
			Release: &v1pb.Release{
				Type: v1pb.Release_DECLARATIVE,
				Files: []*v1pb.Release_File{users, {
					Path:      "schema/products.sql",
					Version:   "1.0.0",
					Statement: []byte(second),
				}},
			},
			Targets: []string{database.Name},
		}))
		a.NoError(err)
		var titles []string
		for _, result := range resp.Msg.Results {
			for _, advice := range result.Advices {
				if advice.Status == v1pb.Advice_ERROR {
					titles = append(titles, advice.Title)
				}
			}
		}
		return titles
	}

	a.Empty(errorTitles(`CREATE TABLE public.products (
    id SERIAL NOT NULL,
    name VARCHAR(255) NOT NULL,
    price DECIMAL(10,2),
    CONSTRAINT pk_products PRIMARY KEY (id)
);`))
	a.Contains(errorTitles("DROP TABLE public.old_table;"), "Disallowed statement in SDL file")
}

// TestGitOpsCheckVersionedDependency tests that CheckRelease SQL review handles dependencies
// between migration files correctly.
// Test case 1: Create table t1, then alter table t1 - should pass with no SQL review errors
// Test case 2: Create table t1, then alter table t2 - should have SQL review error (t2 doesn't exist)
//
//nolint:tparallel // Subtests share one server lifecycle.
func TestGitOpsCheckVersionedDependency(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		files       []*v1pb.Release_File
		expectError bool
	}{
		{
			name: "alter_same_table_should_pass",
			files: []*v1pb.Release_File{
				{
					Path:    "migrations/001__create_t1.sql",
					Version: "001",
					Statement: []byte(`CREATE TABLE t1 (
	id SERIAL PRIMARY KEY,
	name VARCHAR(255) NOT NULL
);`),
				},
				{
					Path:      "migrations/002__alter_t1.sql",
					Version:   "002",
					Statement: []byte(`ALTER TABLE t1 ADD COLUMN email VARCHAR(255);`),
				},
			},
			expectError: false,
		},
		{
			name: "alter_nonexistent_table_should_error",
			files: []*v1pb.Release_File{
				{
					Path:    "migrations/001__create_t1.sql",
					Version: "001",
					Statement: []byte(`CREATE TABLE t1 (
	id SERIAL PRIMARY KEY,
	name VARCHAR(255) NOT NULL
);`),
				},
				{
					Path:      "migrations/002__alter_t2.sql",
					Version:   "002",
					Statement: []byte(`ALTER TABLE t2 ADD COLUMN email VARCHAR(255);`),
				},
			},
			expectError: true,
		},
	}

	a := require.New(t)
	ctl, ctx := startWorkspace(context.Background(), t)
	createdConfig, err := ctl.reviewConfigServiceClient.CreateReviewConfig(ctx, connect.NewRequest(&v1pb.CreateReviewConfigRequest{
		ReviewConfig: &v1pb.ReviewConfig{
			Name:    common.FormatReviewConfig(generateRandomString("review")),
			Title:   "Test Review Config",
			Enabled: true,
			Rules: []*v1pb.SQLReviewRule{
				{
					Type:   v1pb.SQLReviewRule_SCHEMA_BACKWARD_COMPATIBILITY,
					Level:  v1pb.SQLReviewRule_WARNING,
					Engine: v1pb.Engine_POSTGRES,
				},
			},
		},
	}))
	a.NoError(err)
	_, err = ctl.orgPolicyServiceClient.CreatePolicy(ctx, connect.NewRequest(&v1pb.CreatePolicyRequest{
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

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a := require.New(t)
			release := &v1pb.Release{
				Type:  v1pb.Release_VERSIONED,
				Files: tc.files,
			}

			checkResp, err := ctl.releaseServiceClient.CheckRelease(ctx, connect.NewRequest(&v1pb.CheckReleaseRequest{
				Parent:  ctl.project.Name,
				Release: release,
				Targets: []string{database.Name},
			}))
			a.NoError(err, "CheckRelease API call should succeed")
			a.NotNil(checkResp)

			// Check for SQL review errors in the results.
			var errorAdvices []*v1pb.Advice
			for _, result := range checkResp.Msg.Results {
				for _, advice := range result.Advices {
					if advice.Status == v1pb.Advice_ERROR || advice.Status == v1pb.Advice_WARNING {
						errorAdvices = append(errorAdvices, advice)
					}
				}
			}

			if tc.expectError {
				a.NotEmpty(errorAdvices, "Expected SQL review error for altering non-existent table t2")
				// Accept omni-native missing-table errors instead of legacy ANTLR titles.
				foundTableError := false
				for _, advice := range errorAdvices {
					if advice.Code == int32(code.TableNotExists) {
						foundTableError = true
						a.NotEqual("Table `t2` does not exist", advice.Title, "Should not require the legacy ANTLR advice title")
						a.Contains(advice.Content, `relation "t2" does not exist`, "Error content should preserve the omni-native missing-table message")
						a.Contains(advice.Content, "t2", "Error content should mention table t2")
					}
				}
				a.True(foundTableError, "Expected a missing-table SQL review error for table t2")
			} else {
				a.Empty(errorAdvices, "Expected no SQL review errors for valid migration sequence")
			}
		})
	}
}

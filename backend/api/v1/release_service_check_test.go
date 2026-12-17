package v1

import (
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudVCSProviderUserLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	const workspace = "cloud"
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspace,
		Payload:    &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
	}, "admin@example.com")
	require.NoError(t, err)
	_, err = enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	service := NewReleaseService(stores, nil)
	touch := func(id int) error {
		return service.touchVCSProviderUser(ctx, workspace, &v1pb.VCSUser{VcsType: v1pb.VCSType_GITHUB, UserId: strconv.Itoa(id)})
	}
	for i := range 10 {
		require.NoError(t, touch(i))
	}
	require.NoError(t, touch(0))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(10)))
	_, err = db.ExecContext(ctx, `
		UPDATE vcs_provider_user SET last_seen_at = now() - interval '91 days'
		WHERE workspace = $1 AND vcs_type = $2 AND user_id = '1'
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)
	require.NoError(t, touch(10))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(1)))
	billing, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Nil(t, billing)

	ok, err := stores.CompareAndSwapCloudSubscription(ctx, workspace, nil, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		Seat: 11, StripeSubscriptionId: "sub_test", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	})
	require.NoError(t, err)
	require.True(t, ok)
	paid, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.NoError(t, touch(1))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(11)))
	occupied, err := stores.CountSeatOccupyingUsers(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, 1, occupied)
	billing, err = stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, paid.Etag, billing.Etag)

	_, err = db.ExecContext(ctx, `UPDATE subscription SET payload = '{"plan":"CLOUD","seat":"invalid"}' WHERE workspace = $1`, workspace)
	require.NoError(t, err)
	require.NoError(t, touch(1), "active authors do not need a billing read")
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(touch(11)))
}

// TestCheckReleaseDatabaseTarget pins how a release check confines its
// database targets to the project it runs in. A target naming another project
// is malformed for this request; everything else that is not the project's
// own live database under its canonical name is simply not found, so the
// answer never says what lives in a project the caller cannot see. That the
// check runs end to end on a project instance is TestProjectInstanceWorkflowTargets
// in backend/tests.
func TestCheckReleaseDatabaseTarget(t *testing.T) {
	projectA, projectB := "project-a", "project-b"
	canonical := common.FormatProjectDatabase(projectA, "project-instance", "app")
	owned := func() *store.DatabaseMessage {
		return &store.DatabaseMessage{ProjectID: projectA, InstanceID: "project-instance", DatabaseName: "app", InstanceProjectID: &projectA}
	}
	live := &store.InstanceMessage{ResourceID: "project-instance", ProjectID: &projectA}

	require.Equal(t, connect.CodeInvalidArgument,
		connect.CodeOf(checkReleaseTargetProject(projectA, common.FormatProjectDatabase(projectB, "project-instance", "app"), &projectB)))
	require.NoError(t, checkReleaseTargetProject(projectA, canonical, &projectA))
	require.NoError(t, checkReleaseTargetProject(projectA, common.FormatDatabase("workspace-instance", "shared"), nil))

	require.NoError(t, checkReleaseDatabase(projectA, canonical, owned()))
	require.NoError(t, checkReleaseDatabaseInstance(canonical, owned(), live))

	for _, tc := range []struct {
		name     string
		target   string
		database *store.DatabaseMessage
		instance *store.InstanceMessage
	}{
		{"the workspace form of a project instance's database", common.FormatDatabase("project-instance", "app"), owned(), live},
		{"a database in another project", canonical, &store.DatabaseMessage{ProjectID: projectB, InstanceID: "project-instance", DatabaseName: "app", InstanceProjectID: &projectA}, live},
		{"an archived instance", canonical, owned(), &store.InstanceMessage{ResourceID: "project-instance", ProjectID: &projectA, Deleted: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkReleaseDatabase(projectA, tc.target, tc.database)
			if err == nil {
				err = checkReleaseDatabaseInstance(tc.target, tc.database, tc.instance)
			}
			require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
			require.EqualError(t, err, "not_found: database "+tc.target+" not found")
		})
	}
}

func TestReleaseSDLDropAdvices(t *testing.T) {
	meta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
		Name:   "public",
		Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}}},
	}}}, nil, nil, storepb.Engine_POSTGRES, false)

	t.Run("a dropped table", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", nil, meta, "")
		require.Len(t, advices, 1)
		require.Equal(t, int32(code.SDLDropOperation), advices[0].Code)
	})

	t.Run("a database never synced", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", nil, nil, "")
		require.Len(t, advices, 1)
		require.Equal(t, storepb.Advice_WARNING, advices[0].Status)
		require.Equal(t, "DROP check skipped", advices[0].Title)
	})

	t.Run("a schema change that cannot be computed", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "CREATE TABL t (id integer);", nil, meta, "")
		require.Len(t, advices, 1)
		require.Equal(t, storepb.Advice_ERROR, advices[0].Status)
		require.Equal(t, "Schema change cannot be computed", advices[0].Title)
	})

	t.Run("a release with a syntax error", func(t *testing.T) {
		files := []*v1pb.Release_File{
			{Path: "a.sql", Statement: []byte("CREATE TABLE public.u (id integer);")},
			{Path: "b.sql", Statement: []byte("CREATE TABL public.v (id integer);")},
		}
		syntaxAdvices := releaseSyntaxAdvices(storepb.Engine_POSTGRES, files)
		require.Empty(t, syntaxAdvices[0])
		require.NotEmpty(t, syntaxAdvices[1])
		require.Empty(t, releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", syntaxAdvices, meta, ""))
	})
}

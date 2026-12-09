package v1

import (
	"testing"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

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
	meta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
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

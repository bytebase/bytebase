package v1

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// Each batch is three valid revisions from two releases, then one that is
// rejected. The valid ones stay.
func TestBatchCreateRevisionsFromReleases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	sheets, err := stores.CreateSheets(ctx, "project-a", &store.SheetMessage{Statement: "SELECT 1;"}, &store.SheetMessage{Statement: "SELECT 2;"})
	require.NoError(t, err)
	sheetA, sheetB := sheets[0].Sha256, sheets[1].Sha256
	createRelease := func(projectID, train string, files ...*storepb.ReleasePayload_File) string {
		release, err := stores.CreateRelease(ctx, &store.ReleaseMessage{
			ProjectID: projectID,
			Train:     train,
			Payload:   &storepb.ReleasePayload{Files: files},
		}, "admin@example.com")
		require.NoError(t, err)
		return common.FormatReleaseName(projectID, release.ReleaseID)
	}
	first := createRelease("project-a", "first-",
		&storepb.ReleasePayload_File{Path: "1.sql", SheetSha256: sheetA},
		&storepb.ReleasePayload_File{Path: "2.sql", SheetSha256: sheetB},
	)
	second := createRelease("project-a", "second-", &storepb.ReleasePayload_File{Path: "1.sql", SheetSha256: sheetB})
	// The same release ID as first, in another project.
	foreign := createRelease("project-b", "first-", &storepb.ReleasePayload_File{Path: "1.sql", SheetSha256: sheetA})
	missing := common.FormatReleaseName("project-a", "missing")

	create := func(version, release, path, sheetSha256 string) *v1pb.CreateRevisionRequest {
		return &v1pb.CreateRevisionRequest{Parent: prodApp, Revision: &v1pb.Revision{
			Version: version,
			Type:    v1pb.Revision_VERSIONED,
			Release: release,
			File:    common.FormatReleaseFile(release, path),
			Sheet:   common.FormatSheet("project-a", sheetSha256),
		}}
	}
	service := NewRevisionService(stores)

	for _, tc := range []struct {
		name     string
		rejected *v1pb.CreateRevisionRequest
		wantErr  string
	}{
		{name: "missing release", rejected: create("4", missing, "1.sql", sheetA), wantErr: `not_found: release "` + missing + `" not found`},
		{name: "same release ID in another project", rejected: create("4", foreign, "1.sql", sheetA), wantErr: `not_found: release "` + foreign + `" not found`},
		{name: "file not in release", rejected: create("4", first, "3.sql", sheetA), wantErr: `invalid_argument: file "3.sql" not found in release "` + first + `"`},
		{name: "sheet mismatch", rejected: create("4", first, "1.sql", sheetB), wantErr: `invalid_argument: the sheet in file "1.sql" is different from revision.sheet "` + common.FormatSheet("project-a", sheetB) + `"`},
	} {
		_, err := stores.GetDB().ExecContext(ctx, `DELETE FROM revision`)
		require.NoError(t, err, tc.name)

		_, err = service.BatchCreateRevisions(ctx, connect.NewRequest(&v1pb.BatchCreateRevisionsRequest{
			Parent: prodApp,
			Requests: []*v1pb.CreateRevisionRequest{
				create("1", first, "1.sql", sheetA),
				create("2", second, "1.sql", sheetB),
				create("3", first, "2.sql", sheetB),
				tc.rejected,
			},
		}))
		require.EqualError(t, err, tc.wantErr, tc.name)

		stored, err := stores.ListRevisions(ctx, &store.FindRevisionMessage{InstanceID: "prod"})
		require.NoError(t, err, tc.name)
		var versions []string
		for _, r := range stored {
			versions = append(versions, r.Version)
		}
		require.Equal(t, []string{"3", "2", "1"}, versions, tc.name)
	}
}

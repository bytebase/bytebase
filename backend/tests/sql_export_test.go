package tests

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/alexmullins/zip"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestSQLExport(t *testing.T) {
	tests := []struct {
		databaseName     string
		prepareStatement string
		exportTests      []struct {
			format    v1pb.ExportFormat
			statement string
			password  string
			results   []struct {
				statement string
				content   string
			}
		}
	}{
		{
			databaseName:     "Test2",
			prepareStatement: "CREATE TABLE tbl(id INT PRIMARY KEY);",
			exportTests: []struct {
				format    v1pb.ExportFormat
				statement string
				password  string
				results   []struct {
					statement string
					content   string
				}
			}{
				{
					format: v1pb.ExportFormat_JSON,
					// Kept non-empty so the encrypted-ZIP path stays covered: the
					// entries below are opened with this password, so an export that
					// came back unencrypted or unreadable fails here. The MySQL case
					// that used to carry it was this test's only one.
					password: "123",
					statement: `
					SELECT 1;
					SELECT 2;
					`,
					results: []struct {
						statement string
						content   string
					}{
						{
							statement: "SELECT 1;",
							content: `[
  {
    "?column?": 1
  }
]`,
						},
						{
							statement: "SELECT 2;",
							content: `[
  {
    "?column?": 2
  }
]`,
						},
					},
				},
				{
					format:    v1pb.ExportFormat_CSV,
					statement: "SELECT 1;",
					results: []struct {
						statement string
						content   string
					}{
						{
							statement: "SELECT 1;",
							content:   "?column?\n1",
						},
					},
				},
			},
		},
	}

	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startProject(ctx, t)

	instance := createPgInstance(ctx, t, ctl, "instance")

	for _, tt := range tests {
		instanceID, err := common.GetInstanceID(instance.Name)
		a.NoError(err)
		database := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, tt.databaseName)
		dataSource := database.InstanceResource.DataSources[0]
		ctl.changeDatabase(ctx, t, ctl.project, database, tt.prepareStatement)

		for _, exportTest := range tt.exportTests {
			request := &v1pb.ExportRequest{
				Name:         database.Name,
				Format:       exportTest.format,
				Statement:    exportTest.statement,
				Password:     exportTest.password,
				DataSourceId: dataSource.Id,
			}
			exportResp, err := ctl.sqlServiceClient.Export(ctx, connect.NewRequest(request))
			a.NoError(err)
			export := exportResp.Msg

			reader := bytes.NewReader(export.Content)
			zipReader, err := zip.NewReader(reader, int64(len(export.Content)))
			a.NoError(err)

			a.Equal(len(exportTest.results)*2, len(zipReader.File))

			for i, compressedFile := range zipReader.File {
				if exportTest.password != "" {
					// SetPassword only supplies a credential; it does not require the
					// entry to be encrypted, so an export that ignored the password and
					// returned plaintext would still open cleanly below.
					a.True(compressedFile.IsEncrypted(), "entry %q must be encrypted when a password was supplied", compressedFile.Name)
					compressedFile.SetPassword(exportTest.password)
				}

				expectFilenamePrefix := fmt.Sprintf("%s/%s/statement-%d", instanceID, tt.databaseName, (i/2)+1)
				a.True(strings.HasPrefix(compressedFile.Name, expectFilenamePrefix))
				expectResult := exportTest.results[i/2]

				file, err := compressedFile.Open()
				a.NoError(err)
				content, err := io.ReadAll(file)
				a.NoError(err)
				if compressedFile.Name == fmt.Sprintf("%s.sql", expectFilenamePrefix) {
					a.Equal(strings.TrimSpace(expectResult.statement), strings.TrimSpace(string(content)))
				} else {
					a.Equal(fmt.Sprintf("%s.result.%s", expectFilenamePrefix, strings.ToLower(request.Format.String())), compressedFile.Name)
					a.Equal(expectResult.content, string(content))
				}
			}
		}
	}
}

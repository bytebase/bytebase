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

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestSQLExportMatchesQueryMasking checks that an export masks a column the
// same way a query does. SHA-256 masking is not idempotent, so masking a result
// twice changes the exported value.
func TestSQLExportMatchesQueryMasking(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startWorkspace(context.Background(), t)

	a.NoError(ctl.addCustomSemanticTypes(ctx, &v1pb.CatalogTagSetting_SemanticType{Id: "hashed", Title: "Hashed"}))
	a.NoError(ctl.setMaskingRules(ctx, newMaskingRule(
		"5d0c3b1e-8a8f-4b52-9a51-1f3a7c0d2e11", "Hashed", `resource.tags.bb.semantic_type == "hashed"`,
		&v1pb.MaskingAlgorithm{Mask: &v1pb.MaskingAlgorithm_Sha256Mask{Sha256Mask: &v1pb.MaskingAlgorithm_SHA256Mask{Salt: "salt"}}},
	)))

	instanceResp, err := ctl.instanceServiceClient.CreateInstance(ctx, connect.NewRequest(&v1pb.CreateInstanceRequest{
		InstanceId: generateRandomString("export-masking"),
		Instance: &v1pb.Instance{
			SyncDatabases: &v1pb.SyncDatabases{},
			Title:         "Export masking",
			Engine:        v1pb.Engine_POSTGRES,
			Environment:   new("environments/prod"),
			Activation:    true,
			DataSources:   []*v1pb.DataSource{sharedPgTarget(t).adminDataSource()},
		},
	}))
	a.NoError(err)
	databaseName := generateRandomString("maskdb")
	a.NoError(ctl.createDatabase(ctx, ctl.project, instanceResp.Msg, nil, databaseName, ""))
	databaseResp, err := ctl.databaseServiceClient.GetDatabase(ctx, connect.NewRequest(&v1pb.GetDatabaseRequest{
		Name: fmt.Sprintf("%s/databases/%s", instanceResp.Msg.Name, databaseName),
	}))
	a.NoError(err)
	database := databaseResp.Msg

	setup, err := ctl.sheetServiceClient.CreateSheet(ctx, connect.NewRequest(&v1pb.CreateSheetRequest{
		Parent: ctl.project.Name,
		Sheet:  &v1pb.Sheet{Content: []byte("CREATE TABLE employee(id INT PRIMARY KEY, secret TEXT); INSERT INTO employee VALUES (1, 'plain');")},
	}))
	a.NoError(err)
	a.NoError(ctl.changeDatabase(ctx, ctl.project, database, setup.Msg, false))
	_, err = ctl.databaseCatalogServiceClient.UpdateDatabaseCatalog(ctx, connect.NewRequest(&v1pb.UpdateDatabaseCatalogRequest{
		Catalog: &v1pb.DatabaseCatalog{
			Name: database.Name + "/catalog",
			Schemas: []*v1pb.SchemaCatalog{{
				Name: "public",
				Tables: []*v1pb.TableCatalog{{
					Name: "employee",
					Kind: &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{
						Columns: []*v1pb.ColumnCatalog{{Name: "secret", Tags: semanticTypeTag("hashed")}},
					}},
				}},
			}},
		},
	}))
	a.NoError(err)

	const statement = "SELECT secret FROM employee"
	queryResp, err := ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{Name: database.Name, Statement: statement}))
	a.NoError(err)
	a.Len(queryResp.Msg.Results, 1)
	a.Empty(queryResp.Msg.Results[0].Error)
	a.Len(queryResp.Msg.Results[0].Rows, 1)
	queried := queryResp.Msg.Results[0].Rows[0].Values[0].GetStringValue()
	a.NotEqual("plain", queried, "precondition: the semantic type must mask the column")

	exportResp, err := ctl.sqlServiceClient.Export(ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:      database.Name,
		Format:    v1pb.ExportFormat_CSV,
		Statement: statement,
	}))
	a.NoError(err)
	content := exportResp.Msg.Content
	zipReader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	a.NoError(err)
	var exported string
	for _, file := range zipReader.File {
		if !strings.HasSuffix(file.Name, ".result.csv") {
			continue
		}
		r, err := file.Open()
		a.NoError(err)
		data, err := io.ReadAll(r)
		a.NoError(err)
		exported = string(data)
	}
	// CSV export quotes text values.
	a.Equal("secret\n\""+queried+"\"", exported)
}

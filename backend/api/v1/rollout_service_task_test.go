package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetTaskCreatesFromCreateDatabaseConfigRefusesUnsupportedEngine(t *testing.T) {
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('default');`)
	require.NoError(t, err)
	_, err = stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "spanner",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:     storepb.Engine_SPANNER,
			Activation: true,
			DataSources: []*storepb.DataSource{{
				Id:   "admin",
				Type: storepb.DataSourceType_ADMIN,
			}},
		},
	})
	require.NoError(t, err)

	_, err = getTaskCreatesFromCreateDatabaseConfig(ctx, stores, &storepb.PlanConfig_Spec{Id: "spec"}, &storepb.PlanConfig_CreateDatabaseConfig{
		Target:   common.FormatInstance("spanner"),
		Database: "app",
	}, "project")
	require.ErrorContains(t, err, "creating database is not supported for engine SPANNER")
}

func TestGetDatabaseMessagesByTargets(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.CreateDatabaseGroup(ctx, &store.DatabaseGroupMessage{
		ProjectID:  "project-a",
		ResourceID: "apps",
		Title:      "apps",
		Expression: &expr.Expr{Expression: `resource.database_name == "app"`},
	})
	require.NoError(t, err)
	const group = "projects/project-a/databaseGroups/apps"

	for _, tc := range []struct {
		name    string
		targets []string
		want    []string
		wantErr string
	}{
		{name: "no target"},
		{name: "in target order with duplicates", targets: []string{stagingApp, teamApp, prodApp, stagingApp}, want: []string{stagingApp, teamApp, prodApp, stagingApp}},
		{name: "group between databases", targets: []string{prodOrders, group, stagingApp}, want: []string{prodOrders, prodApp, stagingApp, teamApp, stagingApp}},
		{name: "missing before invalid", targets: []string{prodApp, prodMissing, "malformed"}, wantErr: `database "` + prodMissing + `" not found`},
		{name: "invalid before missing", targets: []string{prodApp, "malformed", prodMissing}, wantErr: `invalid target "malformed"`},
		{name: "name exists on another instance only", targets: []string{prodOrders, stagingOrders}, wantErr: `database "` + stagingOrders + `" not found`},
		{name: "deleted database", targets: []string{prodDropped}, wantErr: `database "` + prodDropped + `" not found`},
		{name: "moved to another project", targets: []string{prodApp, prodHidden}, wantErr: `database "` + prodHidden + `" not found in project "project-a"`},
		{name: "archived instance", targets: []string{archivedApp}, wantErr: `database "` + archivedApp + `" not found`},
		{name: "another workspace", targets: []string{foreignApp}, wantErr: `database "` + foreignApp + `" not found`},
		{name: "project instance without its project", targets: []string{teamAppBare}, wantErr: `database target "` + teamAppBare + `" is not canonical for its instance`},
		{name: "project instance through another project", targets: []string{teamAppWrong}, wantErr: `database "` + teamAppWrong + `" does not belong to project "project-b"`},
	} {
		databases, err := getDatabaseMessagesByTargets(ctx, stores, "project-a", tc.targets)
		if tc.wantErr != "" {
			require.ErrorContains(t, err, tc.wantErr, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		var got []string
		for _, database := range databases {
			got = append(got, database.ResourceName())
		}
		require.Equal(t, tc.want, got, tc.name)
	}
}

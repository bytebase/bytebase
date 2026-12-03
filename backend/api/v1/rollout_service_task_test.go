package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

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

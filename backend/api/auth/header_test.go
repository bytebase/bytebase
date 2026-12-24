package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetRefreshTokenDurationPasswordRotation(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	// The Cloud plan includes both token duration control and password restrictions.
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)

	const workspace = "rotation"
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Workspace: workspace,
		Name:      storepb.SettingName_WORKSPACE_PROFILE,
		Value: &storepb.WorkspaceProfileSetting{
			RefreshTokenDuration: durationpb.New(72 * time.Hour),
			PasswordRestriction: &storepb.WorkspaceProfileSetting_PasswordRestriction{
				MinLength:        8,
				PasswordRotation: durationpb.New(24 * time.Hour),
			},
		},
	})
	require.NoError(t, err)

	require.Equal(t, 24*time.Hour, GetRefreshTokenDuration(ctx, stores, licenses, false, workspace), "self-hosted")
	require.Equal(t, 72*time.Hour, GetRefreshTokenDuration(ctx, stores, licenses, true, workspace), "Cloud has no password to rotate")
}

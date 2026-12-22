package v1

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Existing clients, such as the Terraform provider, still send the deprecated
// access_token_duration. It must not fail their update or change anything.
func TestAccessTokenDurationIsIgnored(t *testing.T) {
	profile := &v1pb.WorkspaceProfileSetting{
		AccessTokenDuration:  durationpb.New(24 * time.Hour), //nolint:staticcheck
		RefreshTokenDuration: durationpb.New(48 * time.Hour),
	}
	req := connect.NewRequest(&v1pb.UpdateSettingRequest{
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{
			"value.workspace_profile.access_token_duration",
			"value.workspace_profile.refresh_token_duration",
		}},
	})
	setting := &storepb.WorkspaceProfileSetting{}
	require.NoError(t, mergeWorkspaceProfilePaths(req, convertWorkspaceProfileSetting(profile), setting))
	require.Equal(t, 48*time.Hour, setting.RefreshTokenDuration.AsDuration())
}

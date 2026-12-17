package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

const testWorkspaceLogo = "https://example.com/logo.png"

func TestStoredWorkspaceLogo(t *testing.T) {
	t.Run("production", func(t *testing.T) {
		checkStoredWorkspaceLogo(t, common.ReleaseModeProd, "cloud", testWorkspaceLogo)
	})
	t.Run("preview", func(t *testing.T) {
		checkStoredWorkspaceLogo(t, common.ReleaseModeDev, "legacy", "")
	})
}

func checkStoredWorkspaceLogo(t *testing.T, mode common.ReleaseMode, currentID, unmarkedLogo string) {
	user := &store.UserMessage{Email: "admin@example.com"}
	ctx := context.WithValue(t.Context(), common.UserContextKey, user)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, currentID)
	_, stores, _ := testcontainer.NewMetadataDB(t)
	profile := &config.Profile{Mode: mode, SaaS: true}
	licenses, err := enterprise.NewLicenseService(mode, stores, true, "")
	require.NoError(t, err)
	service := NewWorkspaceService(stores, nil, profile, licenses, nil)
	actuator := NewActuatorService(stores, profile, licenses, nil)
	for id, version := range map[string]storepb.WorkspacePayload_PricingVersion{
		"cloud":         storepb.WorkspacePayload_CLOUD,
		"legacy":        storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"team":          storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"future-name":   storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"future-number": 999,
	} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
			ResourceID: id,
			Payload:    &storepb.WorkspacePayload{PricingVersion: version, Logo: testWorkspaceLogo},
		}, user.Email)
		require.NoError(t, err)
	}
	_, err = stores.UpsertSubscription(ctx, "team", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_ACTIVE,
	})
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = payload || '{"pricingVersion":"FUTURE"}' WHERE resource_id = 'future-name'`)
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `UPDATE workspace SET payload = payload || '{"futureField":true}' WHERE resource_id = 'legacy'`)
	require.NoError(t, err)
	_, err = stores.GetWorkspacePricingVersion(ctx, "future-name")
	require.Error(t, err)

	wantLogos := map[string]string{
		"workspaces/cloud":         "",
		"workspaces/legacy":        unmarkedLogo,
		"workspaces/team":          testWorkspaceLogo,
		"workspaces/future-name":   "",
		"workspaces/future-number": "",
	}
	for name, want := range wantLogos {
		ws, err := service.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: name}))
		require.NoError(t, err)
		require.Equal(t, want, ws.Msg.Logo, name)
	}
	current, err := service.GetWorkspace(ctx, connect.NewRequest(&v1pb.GetWorkspaceRequest{Name: "workspaces/-"}))
	require.NoError(t, err)
	require.Empty(t, current.Msg.Logo)
	list, err := service.ListWorkspaces(ctx, connect.NewRequest(&v1pb.ListWorkspacesRequest{}))
	require.NoError(t, err)
	logos := make(map[string]string)
	for _, ws := range list.Msg.Workspaces {
		logos[ws.Name] = ws.Logo
	}
	require.Equal(t, wantLogos, logos)

	features, err := actuator.getUsedFeatures(ctx, currentID)
	require.NoError(t, err)
	require.NotContains(t, features, v1pb.PlanFeature_FEATURE_CUSTOM_LOGO)
	features, err = actuator.getUsedFeatures(ctx, "team")
	require.NoError(t, err)
	require.Contains(t, features, v1pb.PlanFeature_FEATURE_CUSTOM_LOGO)

	patch := &v1pb.UpdateWorkspaceRequest{
		Workspace:  &v1pb.Workspace{Name: common.FormatWorkspace(currentID), Title: "Updated"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}
	updated, err := service.UpdateWorkspace(ctx, connect.NewRequest(patch))
	require.NoError(t, err)
	require.Equal(t, "Updated", updated.Msg.Title)
	require.Empty(t, updated.Msg.Logo)
	patch.UpdateMask.Paths = []string{"logo"}
	_, err = service.UpdateWorkspace(ctx, connect.NewRequest(patch))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	stored, err := stores.GetWorkspaceByID(ctx, currentID)
	require.NoError(t, err)
	require.Equal(t, testWorkspaceLogo, stored.Payload.GetLogo())
	require.Equal(t, testWorkspaceLogo, workspaceLogo(ctx, stored, false, nil))
	if mode == common.ReleaseModeDev {
		other := &store.WorkspaceMessage{ResourceID: "missing", Payload: &storepb.WorkspacePayload{Logo: testWorkspaceLogo}}
		require.Empty(t, workspaceLogo(ctx, other, true, licenses))
	}
}

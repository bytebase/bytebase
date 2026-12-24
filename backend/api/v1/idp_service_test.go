package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudIdentityProviders(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "cloud")
	sub, _ := newTestSubscriptionService(t, true)
	profile := &config.Profile{SaaS: true, ExternalURL: "https://example.com"}
	auth := NewAuthService(sub.store, "test-secret", sub.licenseService, profile)
	service := NewIdentityProviderService(sub.store, sub.licenseService, profile)
	_, err := sub.store.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "cloud"}, "member@example.com")
	require.NoError(t, err)
	global := globalSSOSignupRequest(t, sub.store, "member@example.com")

	t.Run("global sign-in with and without a workspace hint", func(t *testing.T) {
		for _, workspace := range []string{"", "workspaces/cloud"} {
			info, err := auth.GetAuthenticationInfo(ctx, &v1pb.GetAuthenticationInfoRequest{Workspace: workspace})
			require.NoError(t, err)
			require.True(t, info.Restriction.DisallowPasswordSignin)
			require.Len(t, info.IdentityProviders, 1)
			require.Equal(t, global.IdpName, info.IdentityProviders[0].Name)
		}
		global.Workspace = new("workspaces/cloud")
		resp, err := auth.Login(t.Context(), global)
		require.NoError(t, err)
		require.Equal(t, global.GetWorkspace(), resp.GetUser().GetWorkspace())
	})

	t.Run("workspace admins cannot manage sign-in providers", func(t *testing.T) {
		resp, err := service.ListIdentityProviders(ctx, &v1pb.ListIdentityProvidersRequest{Parent: "workspaces/cloud"})
		require.NoError(t, err)
		require.Empty(t, resp.IdentityProviders)
		_, err = service.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: global.IdpName})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{Name: "idps/missing", Title: "Sign in"},
			UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			AllowMissing:     true,
		})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = service.DeleteIdentityProvider(ctx, &v1pb.DeleteIdentityProviderRequest{Name: global.IdpName})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		for _, idp := range []*v1pb.IdentityProvider{
			{Type: v1pb.IdentityProviderType_OAUTH2, Domain: "google.com"},
			{Type: v1pb.IdentityProviderType_OAUTH2, Domain: "github.com"},
			{Type: v1pb.IdentityProviderType_OAUTH2, Domain: "example.com"},
			{Type: v1pb.IdentityProviderType_OIDC},
			{Type: v1pb.IdentityProviderType_LDAP},
		} {
			_, err := service.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{IdentityProvider: idp})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.TestIdentityProvider(ctx, &v1pb.TestIdentityProviderRequest{IdentityProvider: idp})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}
	})

	t.Run("global sign-in does not count as a workspace feature in use", func(t *testing.T) {
		used, err := (&ActuatorService{store: sub.store, profile: profile, licenseService: sub.licenseService}).getUsedFeatures(ctx, "cloud")
		require.NoError(t, err)
		require.NotContains(t, used, v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO)
		require.NotContains(t, used, v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO)
	})
}

func TestCloudLoginRejectsWorkspaceProviderID(t *testing.T) {
	sub, createWorkspace := newTestSubscriptionService(t, true)
	createWorkspace(t, "cloud")
	req := ssoLoginRequest(t, sub.store, "cloud", "member@example.com")
	auth := NewAuthService(sub.store, "test-secret", sub.licenseService, sub.profile)
	_, err := auth.Login(t.Context(), req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestSelfHostedSSOPlanChanges(t *testing.T) {
	const workspace = "local"
	sub, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, workspace)
	profile := &config.Profile{ExternalURL: "https://example.com"}
	service := NewIdentityProviderService(sub.store, sub.licenseService, profile)
	create := &v1pb.CreateIdentityProviderRequest{
		IdentityProviderId: "google",
		IdentityProvider: &v1pb.IdentityProvider{
			Type: v1pb.IdentityProviderType_OAUTH2, Domain: "google.com",
			Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{FieldMapping: &v1pb.FieldMapping{}},
			}},
		},
	}
	_, err := service.CreateIdentityProvider(ctx, create)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_TEAM)
	created, err := service.CreateIdentityProvider(ctx, create)
	require.NoError(t, err)
	update := &v1pb.UpdateIdentityProviderRequest{
		IdentityProvider: &v1pb.IdentityProvider{Name: created.Name, Title: "Google", Domain: "example.com"},
		UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}
	renamed, err := service.UpdateIdentityProvider(ctx, update)
	require.NoError(t, err)
	require.Equal(t, "google.com", renamed.Domain)
	update.UpdateMask.Paths = []string{"domain"}
	_, err = service.UpdateIdentityProvider(ctx, update)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_ENTERPRISE)
	changed, err := service.UpdateIdentityProvider(ctx, update)
	require.NoError(t, err)
	require.Equal(t, "example.com", changed.Domain)
}

func TestLegacyTeamSSOLogin(t *testing.T) {
	const workspace, email = "local", "member@example.com"
	for _, domain := range []string{"google.com", "github.com", "example.com"} {
		t.Run(domain, func(t *testing.T) {
			ctx := t.Context()
			sub, _ := newTestSubscriptionService(t, false)
			_, err := sub.store.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
			require.NoError(t, err)
			installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_TEAM)
			auth := newAuthClient(NewAuthService(sub.store, "test-secret", sub.licenseService, &config.Profile{ExternalURL: "https://example.com"}))
			req := ssoLoginRequest(t, sub.store, workspace, email)
			id, err := common.GetIdentityProviderID(req.IdpName)
			require.NoError(t, err)
			_, err = sub.store.UpdateIdentityProvider(ctx, &store.UpdateIdentityProviderMessage{ResourceID: id, Domain: &domain})
			require.NoError(t, err)

			first, err := auth.Login(ctx, req)
			if domain == "example.com" {
				// A stored custom provider may still sign in existing users, but cannot provision them on Team.
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
				user, err := sub.store.GetUserByEmail(ctx, email)
				require.NoError(t, err)
				require.Nil(t, user)
				_, err = sub.store.CreateUser(ctx, &store.UserMessage{Email: email, Type: storepb.PrincipalType_END_USER})
				require.NoError(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, email, first.GetUser().GetEmail())
				require.Equal(t, common.FormatWorkspace(workspace), first.GetUser().GetWorkspace())
			}

			returning, err := auth.Login(ctx, req)
			require.NoError(t, err)
			require.Equal(t, email, returning.GetUser().GetEmail())
			require.Equal(t, common.FormatWorkspace(workspace), returning.GetUser().GetWorkspace())
		})
	}
}

func TestSelfHostedSSOAfterLicenseExpiry(t *testing.T) {
	const workspace = "local"
	sub, _ := newTestSubscriptionService(t, false)
	ctx := t.Context()
	_, err := sub.store.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	auth := NewAuthService(sub.store, "test-secret", sub.licenseService, &config.Profile{ExternalURL: "https://example.com"})
	req := ssoLoginRequest(t, sub.store, workspace, "member@example.com")
	expired, err := sub.licenseService.CreateLicense(&enterprise.LicenseParams{
		WorkspaceID: workspace, Plan: v1pb.PlanType_ENTERPRISE.String(), ExpiresAt: time.Now().Add(-time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, sub.store.UpdateLicense(ctx, workspace, expired))
	info, err := auth.GetAuthenticationInfo(ctx, &v1pb.GetAuthenticationInfoRequest{Workspace: common.FormatWorkspace(workspace)})
	require.NoError(t, err)
	require.Len(t, info.IdentityProviders, 1)
	require.Equal(t, req.IdpName, info.IdentityProviders[0].Name)
	_, err = auth.getOrCreateUserWithIDP(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_ENTERPRISE)
	first, err := auth.getOrCreateUserWithIDP(ctx, req)
	require.NoError(t, err)
	require.NoError(t, sub.store.UpdateLicense(ctx, workspace, expired))
	returning, err := auth.getOrCreateUserWithIDP(ctx, req)
	require.NoError(t, err)
	require.Equal(t, first.Email, returning.Email)
}

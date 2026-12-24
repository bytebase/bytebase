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
	subscription, _ := newTestSubscriptionService(t, true)
	stores, licenses := subscription.store, subscription.licenseService
	profile := &config.Profile{SaaS: true, ExternalURL: "https://example.com"}
	auth := NewAuthService(stores, "test-secret", licenses, profile)
	service := NewIdentityProviderService(stores, licenses, profile)
	createWorkspaceWithProvider := func(t *testing.T, stores *store.Store, ws string) {
		t.Helper()
		ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, ws)
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: ws}, "member@example.com")
		require.NoError(t, err)
		_, err = stores.CreateIdentityProvider(ctx, &store.IdentityProviderMessage{
			Workspace: ws, ResourceID: ws + "-custom", Type: storepb.IdentityProviderType_OAUTH2,
			Domain: "google.com", Config: &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
					AuthUrl: "https://example.com/login", FieldMapping: &storepb.FieldMapping{},
				},
			}},
		})
		require.NoError(t, err)
	}
	createWorkspaceWithProvider(t, stores, "cloud")
	global := globalSSOSignupRequest(t, stores, "member@example.com")
	list := &v1pb.ListIdentityProvidersRequest{Parent: "workspaces/cloud"}

	t.Run("stored custom providers cannot displace global sign-in or authenticate by ID", func(t *testing.T) {
		resp, err := service.ListIdentityProviders(ctx, list)
		require.NoError(t, err)
		require.Empty(t, resp.IdentityProviders)
		for _, workspace := range []string{"", "cloud"} {
			login, err := auth.listLoginIdentityProviders(ctx, workspace)
			require.NoError(t, err)
			require.Len(t, login, 1)
			require.Equal(t, global.IdpName, login[0].Name)
		}
		_, err = service.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: "idps/cloud-custom"})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = auth.getOrCreateUserWithIDP(t.Context(), &v1pb.LoginRequest{IdpName: "idps/cloud-custom"})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("only self-hosted workspaces retain stored providers regardless of license", func(t *testing.T) {
		ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "legacy")
		check := func(service *AuthService, want string) {
			t.Helper()
			login, err := service.listLoginIdentityProviders(ctx, "legacy")
			require.NoError(t, err)
			require.Len(t, login, 1)
			require.Equal(t, want, login[0].Name)
		}
		createWorkspaceWithProvider(t, stores, "legacy")
		installTestLicense(ctx, t, licenses, "legacy", v1pb.PlanType_ENTERPRISE)
		check(auth, global.IdpName)
		_, err := auth.Login(t.Context(), &v1pb.LoginRequest{IdpName: "idps/legacy-custom", Workspace: new("workspaces/legacy")})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = service.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{Type: v1pb.IdentityProviderType_OIDC},
		})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		local, _ := newTestSubscriptionService(t, false)
		createWorkspaceWithProvider(t, local.store, "legacy")
		localAuth := NewAuthService(local.store, "test-secret", local.licenseService, local.profile)
		check(localAuth, "idps/legacy-custom")
		installTestLicense(ctx, t, local.licenseService, "legacy", v1pb.PlanType_ENTERPRISE)
		check(localAuth, "idps/legacy-custom")
	})

	t.Run("workspace providers are rejected before loading the license", func(t *testing.T) {
		ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "future")
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
			ResourceID: "future", Payload: &storepb.WorkspacePayload{PricingVersion: 999},
		}, "admin@example.com")
		require.NoError(t, err)
		_, err = stores.CreateIdentityProvider(ctx, &store.IdentityProviderMessage{
			Workspace: "future", ResourceID: "future-google", Type: storepb.IdentityProviderType_OAUTH2, Domain: "google.com",
			Config: &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
					AuthUrl:      "https://accounts.google.com/o/oauth2/v2/auth",
					TokenUrl:     "https://oauth2.googleapis.com/token",
					UserInfoUrl:  "https://www.googleapis.com/oauth2/v2/userinfo",
					FieldMapping: &storepb.FieldMapping{},
				},
			}},
		})
		require.NoError(t, err)
		const name = "idps/future-google"
		_, err = auth.getOrCreateUserWithIDP(t.Context(), &v1pb.LoginRequest{IdpName: name})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = service.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: name})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("workspace providers are disabled even for Google and GitHub", func(t *testing.T) {
		_, err := service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{Name: "idps/missing", Title: "Sign in"},
			UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			AllowMissing:     true,
		})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		for _, idp := range []*v1pb.IdentityProvider{
			{Type: v1pb.IdentityProviderType_OIDC},
			{Type: v1pb.IdentityProviderType_LDAP},
			{Type: v1pb.IdentityProviderType_OAUTH2, Domain: "example.com"},
		} {
			_, err := service.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{IdentityProvider: idp})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.TestIdentityProvider(ctx, &v1pb.TestIdentityProviderRequest{IdentityProvider: idp})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}
		for _, tc := range []struct{ id, domain, authURL, tokenURL, userInfoURL string }{
			{"google", "google.com", "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/oauth2/v2/userinfo"},
			{"github", "github.com", "https://github.com/login/oauth/authorize", "https://github.com/login/oauth/access_token", "https://api.github.com/user"},
		} {
			oauth := &v1pb.OAuth2IdentityProviderConfig{AuthUrl: tc.authURL, TokenUrl: tc.tokenURL, UserInfoUrl: tc.userInfoURL, FieldMapping: &v1pb.FieldMapping{}}
			idp := &v1pb.IdentityProvider{
				Type: v1pb.IdentityProviderType_OAUTH2, Domain: tc.domain,
				Config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_Oauth2Config{Oauth2Config: oauth}},
			}
			_, err := service.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
				IdentityProviderId: tc.id, IdentityProvider: idp,
			})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.TestIdentityProvider(ctx, &v1pb.TestIdentityProviderRequest{IdentityProvider: idp})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

			_, err = stores.CreateIdentityProvider(ctx, &store.IdentityProviderMessage{
				Workspace: "cloud", ResourceID: tc.id, Type: storepb.IdentityProviderType_OAUTH2,
				Domain: tc.domain, Config: convertIdentityProviderConfigToStore(idp.Config),
			})
			require.NoError(t, err)
			name := "idps/" + tc.id
			_, err = service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
				IdentityProvider: &v1pb.IdentityProvider{Name: name, Title: "Sign in"},
				UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.DeleteIdentityProvider(ctx, &v1pb.DeleteIdentityProviderRequest{Name: name})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = auth.Login(t.Context(), &v1pb.LoginRequest{IdpName: name})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}
		login, err := auth.listLoginIdentityProviders(ctx, "cloud")
		require.NoError(t, err)
		require.Len(t, login, 1)
		require.Equal(t, global.IdpName, login[0].Name)
		global.Workspace = new("workspaces/cloud")
		resp, err := auth.Login(t.Context(), global)
		require.NoError(t, err)
		require.Equal(t, global.GetWorkspace(), resp.GetUser().GetWorkspace())
		used, err := (&ActuatorService{store: stores, profile: profile, licenseService: licenses}).getUsedFeatures(ctx, "cloud")
		require.NoError(t, err)
		require.NotContains(t, used, v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO)
		require.NotContains(t, used, v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO)
	})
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

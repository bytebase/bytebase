package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudIdentityProviders(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "cloud")
	subscription, _ := newTestSubscriptionService(t, true)
	stores, licenses := subscription.store, subscription.licenseService
	profile := &config.Profile{SaaS: true, ExternalURL: "https://example.com"}
	auth := NewAuthService(stores, "test-secret", licenses, profile, nil)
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
	list := connect.NewRequest(&v1pb.ListIdentityProvidersRequest{Parent: "workspaces/cloud"})

	t.Run("stored custom providers cannot displace global sign-in or authenticate by ID", func(t *testing.T) {
		resp, err := service.ListIdentityProviders(ctx, list)
		require.NoError(t, err)
		require.Empty(t, resp.Msg.IdentityProviders)
		login, err := auth.listLoginIdentityProviders(ctx, "cloud")
		require.NoError(t, err)
		require.Len(t, login, 1)
		require.Equal(t, global.IdpName, login[0].Name)
		_, err = service.GetIdentityProvider(ctx, connect.NewRequest(&v1pb.GetIdentityProviderRequest{Name: "idps/cloud-custom"}))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = auth.getOrCreateUserWithIDP(t.Context(), &v1pb.LoginRequest{IdpName: "idps/cloud-custom"})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("signed Enterprise and self-hosted retain stored providers", func(t *testing.T) {
		ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "legacy")
		check := func(service *AuthService) {
			t.Helper()
			login, err := service.listLoginIdentityProviders(ctx, "legacy")
			require.NoError(t, err)
			require.Len(t, login, 1)
			require.Equal(t, "idps/legacy-custom", login[0].Name)
		}
		createWorkspaceWithProvider(t, stores, "legacy")
		installTestLicense(ctx, t, licenses, "legacy", v1pb.PlanType_ENTERPRISE)
		check(auth)

		local, _ := newTestSubscriptionService(t, false)
		createWorkspaceWithProvider(t, local.store, "legacy")
		localAuth := NewAuthService(local.store, "test-secret", local.licenseService, local.profile, nil)
		check(localAuth)
		installTestLicense(ctx, t, local.licenseService, "legacy", v1pb.PlanType_ENTERPRISE)
		check(localAuth)
	})

	t.Run("built-in sign-in requires a verified workspace policy", func(t *testing.T) {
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
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = service.GetIdentityProvider(ctx, connect.NewRequest(&v1pb.GetIdentityProviderRequest{Name: name}))
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	})

	t.Run("only the built-in OAuth providers are available", func(t *testing.T) {
		for _, idp := range []*v1pb.IdentityProvider{
			{Type: v1pb.IdentityProviderType_OIDC},
			{Type: v1pb.IdentityProviderType_LDAP},
			{Type: v1pb.IdentityProviderType_OAUTH2, Domain: "example.com"},
		} {
			_, err := service.CreateIdentityProvider(ctx, connect.NewRequest(&v1pb.CreateIdentityProviderRequest{IdentityProvider: idp}))
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.TestIdentityProvider(ctx, connect.NewRequest(&v1pb.TestIdentityProviderRequest{IdentityProvider: idp}))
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
			created, err := service.CreateIdentityProvider(ctx, connect.NewRequest(&v1pb.CreateIdentityProviderRequest{
				IdentityProviderId: tc.id, IdentityProvider: idp,
			}))
			require.NoError(t, err)
			renamed, err := service.UpdateIdentityProvider(ctx, connect.NewRequest(&v1pb.UpdateIdentityProviderRequest{
				IdentityProvider: &v1pb.IdentityProvider{Name: created.Msg.Name, Title: "Sign in"},
				UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			}))
			require.NoError(t, err)
			require.Equal(t, "Sign in", renamed.Msg.Title)
			idp.Name = "idps/cloud-custom"
			update := connect.NewRequest(&v1pb.UpdateIdentityProviderRequest{
				IdentityProvider: idp, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
			})
			_, err = service.UpdateIdentityProvider(ctx, update)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			idp.Name = created.Msg.Name
			idp.Domain = "github.com"
			update.Msg.UpdateMask.Paths = []string{"domain"}
			if tc.id == "google" {
				_, err = service.UpdateIdentityProvider(ctx, update)
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			}
			idp.Domain = tc.domain
			update.Msg.UpdateMask.Paths = []string{"config"}
			oauth.TokenUrl = "https://example.com/token"
			_, err = service.UpdateIdentityProvider(ctx, update)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = service.TestIdentityProvider(ctx, connect.NewRequest(&v1pb.TestIdentityProviderRequest{IdentityProvider: idp}))
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}
		login, err := auth.listLoginIdentityProviders(ctx, "cloud")
		require.NoError(t, err)
		require.Len(t, login, 2)
		used, err := (&ActuatorService{store: stores, profile: profile, licenseService: licenses}).getUsedFeatures(ctx, "cloud")
		require.NoError(t, err)
		require.Contains(t, used, v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO)
		require.NotContains(t, used, v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO)
	})
}

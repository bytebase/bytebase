package v1

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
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
	for _, path := range []string{"config.oauth2_config.token_url", "type", "nonsense"} {
		_, err = service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{Name: created.Name, Title: "Renamed"},
			UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title", path}},
		})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), path)
		require.ErrorContains(t, err, path)
		unchanged, err := service.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: created.Name})
		require.NoError(t, err)
		require.Equal(t, "Google", unchanged.Title, path)
	}
	for _, allowMissing := range []bool{false, true} {
		_, err = service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{Name: created.Name, Title: "Renamed"},
			UpdateMask:       &fieldmaskpb.FieldMask{},
			AllowMissing:     allowMissing,
		})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.ErrorContains(t, err, "update_mask must name title, domain or config")
	}
	_, err = service.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
		IdentityProvider: &v1pb.IdentityProvider{Name: created.Name + "-new", Type: created.Type, Domain: created.Domain, Config: create.IdentityProvider.Config},
		UpdateMask:       &fieldmaskpb.FieldMask{},
		AllowMissing:     true,
	})
	require.NoError(t, err, "a create saves every field, so its mask is not read")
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

// identityProviderKind builds complete requests for one provider type. Its
// addresses refuse connections, so a test that passes every check fails on them.
type identityProviderKind struct {
	kind v1pb.IdentityProviderType
	// field is the path of the config in the provider.
	field string
	// secret is the name of the secret in the provider package's errors, and
	// secretPath its path in the provider.
	secret, secretPath string
	unreachable        string
	config             func(secret string, mapping *v1pb.FieldMapping) *v1pb.IdentityProviderConfig
	// empty is the config that the API returns when no value is stored.
	empty *v1pb.IdentityProviderConfig
}

var identityProviderKinds = []identityProviderKind{
	{
		kind: v1pb.IdentityProviderType_OAUTH2, field: "config.oauth2_config", secret: "clientSecret", secretPath: "config.oauth2_config.client_secret", unreachable: "failed to exchange access token",
		config: func(secret string, mapping *v1pb.FieldMapping) *v1pb.IdentityProviderConfig {
			return &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_Oauth2Config{Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
				ClientId: "test", ClientSecret: secret, TokenUrl: "http://127.0.0.1:1", UserInfoUrl: "http://127.0.0.1:1", FieldMapping: mapping,
			}}}
		},
		empty: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_Oauth2Config{Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{FieldMapping: &v1pb.FieldMapping{}}}},
	},
	{
		kind: v1pb.IdentityProviderType_OIDC, field: "config.oidc_config", secret: "clientSecret", secretPath: "config.oidc_config.client_secret", unreachable: "create new provider",
		config: func(secret string, mapping *v1pb.FieldMapping) *v1pb.IdentityProviderConfig {
			return &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_OidcConfig{OidcConfig: &v1pb.OIDCIdentityProviderConfig{
				ClientId: "test", ClientSecret: secret, Issuer: "http://127.0.0.1:1", FieldMapping: mapping,
			}}}
		},
		empty: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_OidcConfig{OidcConfig: &v1pb.OIDCIdentityProviderConfig{FieldMapping: &v1pb.FieldMapping{}}}},
	},
	{
		kind: v1pb.IdentityProviderType_LDAP, field: "config.ldap_config", secret: "bindPassword", secretPath: "config.ldap_config.bind_password", unreachable: "failed to test connection",
		config: func(secret string, mapping *v1pb.FieldMapping) *v1pb.IdentityProviderConfig {
			return &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_LdapConfig{LdapConfig: &v1pb.LDAPIdentityProviderConfig{
				Host: "127.0.0.1", Port: 1, BindDn: "cn=test", BindPassword: secret, BaseDn: "dc=example", UserFilter: "(uid=%s)", FieldMapping: mapping,
			}}}
		},
		empty: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_LdapConfig{LdapConfig: &v1pb.LDAPIdentityProviderConfig{FieldMapping: &v1pb.FieldMapping{}}}},
	},
}

func (k identityProviderKind) testRequest(name string, config *v1pb.IdentityProviderConfig) *v1pb.TestIdentityProviderRequest {
	req := &v1pb.TestIdentityProviderRequest{IdentityProvider: &v1pb.IdentityProvider{Name: name, Type: k.kind, Config: config}}
	switch k.kind {
	case v1pb.IdentityProviderType_OAUTH2:
		req.Context = &v1pb.TestIdentityProviderRequest_Oauth2Context{Oauth2Context: &v1pb.OAuth2IdentityProviderTestRequestContext{Code: "test"}}
	case v1pb.IdentityProviderType_OIDC:
		req.Context = &v1pb.TestIdentityProviderRequest_OidcContext{OidcContext: &v1pb.OIDCIdentityProviderTestRequestContext{Code: "test"}}
	default:
	}
	return req
}

// newIdentityProviderClients serves the handlers behind ErrorInterceptor, so a
// panic fails one case with the error a caller sees.
func newIdentityProviderClients(t *testing.T) (*store.Store, v1connect.IdentityProviderServiceClient, v1connect.AuthServiceClient) {
	t.Helper()
	const workspace = "local"
	sub, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, workspace)
	installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_ENTERPRISE)
	profile := &config.Profile{ExternalURL: "https://example.com"}
	server := connect.NewServer(ErrorInterceptor, func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			return next(context.WithValue(ctx, common.WorkspaceIDContextKey, workspace), spec, stream)
		}
	})
	v1connect.RegisterIdentityProviderServiceHandler(server, NewIdentityProviderService(sub.store, sub.licenseService, profile))
	v1connect.RegisterAuthServiceHandler(server, NewAuthService(sub.store, "test-secret", sub.licenseService, profile))
	client := connect.NewClient(connectinprocess.New(server))
	return sub.store, v1connect.NewIdentityProviderServiceClient(client), v1connect.NewAuthServiceClient(client)
}

func TestIdentityProviderRequiresConfigAndFieldMapping(t *testing.T) {
	ctx := t.Context()
	_, client, _ := newIdentityProviderClients(t)
	configMask := &fieldmaskpb.FieldMask{Paths: []string{"config"}}
	mapping := &v1pb.FieldMapping{Identifier: "email"}

	for i, k := range identityProviderKinds {
		other := identityProviderKinds[(i+1)%len(identityProviderKinds)]
		id := strings.ToLower(k.kind.String())
		name := common.IdentityProviderNamePrefix + id
		_, err := client.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: id, IdentityProvider: &v1pb.IdentityProvider{Type: k.kind, Config: k.config("secret", mapping)},
		})
		require.NoError(t, err)

		methods := map[string]func(*v1pb.IdentityProviderConfig) error{
			"create": func(config *v1pb.IdentityProviderConfig) error {
				_, err := client.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
					IdentityProviderId: id + "-new", IdentityProvider: &v1pb.IdentityProvider{Type: k.kind, Config: config},
				})
				return err
			},
			"update": func(config *v1pb.IdentityProviderConfig) error {
				_, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
					IdentityProvider: &v1pb.IdentityProvider{Name: name, Config: config}, UpdateMask: configMask,
				})
				return err
			},
			"update that creates": func(config *v1pb.IdentityProviderConfig) error {
				_, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
					IdentityProvider: &v1pb.IdentityProvider{Name: name + "-missing", Type: k.kind, Config: config}, UpdateMask: configMask, AllowMissing: true,
				})
				return err
			},
			"test": func(config *v1pb.IdentityProviderConfig) error {
				_, err := client.TestIdentityProvider(ctx, k.testRequest(name, config))
				return err
			},
		}
		for method, call := range methods {
			t.Run(id+"/"+method, func(t *testing.T) {
				for _, tc := range []struct {
					name   string
					config *v1pb.IdentityProviderConfig
					want   string
				}{
					{"no config", nil, k.field + " is required"},
					{"config of another type", other.config("secret", mapping), k.field + " is required"},
					{"no field mapping", k.config("secret", nil), k.field + ".field_mapping is required"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						err := call(tc.config)
						require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
						require.ErrorContains(t, err, tc.want)
					})
				}
				t.Run("complete", func(t *testing.T) {
					err := call(k.config("secret", mapping))
					if method == "test" {
						require.ErrorContains(t, err, k.unreachable)
						return
					}
					require.NoError(t, err)
				})
			})
		}
	}

	// A mask without config leaves the config out of the update, complete or not.
	renamed, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
		IdentityProvider: &v1pb.IdentityProvider{Name: "idps/oauth2", Title: "Renamed", Config: identityProviderKinds[0].config("secret", nil)},
		UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	})
	require.NoError(t, err)
	require.Equal(t, "Renamed", renamed.Title)
}

func TestIdentityProviderRequiresPlanAndExternalURLFirst(t *testing.T) {
	const workspace = "local"
	sub, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, workspace)
	_, err := sub.store.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: workspace, Value: &storepb.WorkspaceProfileSetting{},
	})
	require.NoError(t, err)
	withURL := NewIdentityProviderService(sub.store, sub.licenseService, &config.Profile{ExternalURL: "https://example.com"})
	withoutURL := NewIdentityProviderService(sub.store, sub.licenseService, &config.Profile{})

	for _, k := range identityProviderKinds {
		t.Run(k.kind.String(), func(t *testing.T) {
			id := strings.ToLower(k.kind.String())
			create := &v1pb.CreateIdentityProviderRequest{
				IdentityProviderId: id,
				IdentityProvider:   &v1pb.IdentityProvider{Type: k.kind, Config: k.config("secret", &v1pb.FieldMapping{Identifier: "email"})},
			}
			installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_ENTERPRISE)
			provider, err := withURL.CreateIdentityProvider(ctx, create)
			require.NoError(t, err)

			incomplete := k.config("secret", nil)
			create.IdentityProvider.Config = incomplete
			_, err = withoutURL.CreateIdentityProvider(ctx, create)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			_, err = withoutURL.TestIdentityProvider(ctx, k.testRequest(provider.Name, incomplete))
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

			installTestLicense(ctx, t, sub.licenseService, workspace, v1pb.PlanType_TEAM)
			_, err = withURL.CreateIdentityProvider(ctx, create)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			_, err = withURL.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
				IdentityProvider: &v1pb.IdentityProvider{Name: provider.Name, Config: incomplete},
				UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"config"}},
			})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		})
	}
}

func TestSavedIdentityProviderSecretKeepsItsDestination(t *testing.T) {
	ctx := t.Context()
	stores, client, _ := newIdentityProviderClients(t)
	workspace := "local"
	mapping := &v1pb.FieldMapping{Identifier: "email"}
	changes := map[v1pb.IdentityProviderType]map[string]func(*v1pb.IdentityProviderConfig){
		v1pb.IdentityProviderType_OAUTH2: {
			"token URL":  func(c *v1pb.IdentityProviderConfig) { c.GetOauth2Config().TokenUrl = "http://127.0.0.1:2" },
			"TLS verify": func(c *v1pb.IdentityProviderConfig) { c.GetOauth2Config().SkipTlsVerify = true },
		},
		v1pb.IdentityProviderType_OIDC: {
			"issuer":     func(c *v1pb.IdentityProviderConfig) { c.GetOidcConfig().Issuer = "http://127.0.0.1:2" },
			"TLS verify": func(c *v1pb.IdentityProviderConfig) { c.GetOidcConfig().SkipTlsVerify = true },
		},
		v1pb.IdentityProviderType_LDAP: {
			"host": func(c *v1pb.IdentityProviderConfig) { c.GetLdapConfig().Host = "localhost" },
			"port": func(c *v1pb.IdentityProviderConfig) { c.GetLdapConfig().Port = 2 },
			"security protocol": func(c *v1pb.IdentityProviderConfig) {
				c.GetLdapConfig().SecurityProtocol = v1pb.LDAPIdentityProviderConfig_LDAPS
			},
			"TLS verify": func(c *v1pb.IdentityProviderConfig) { c.GetLdapConfig().SkipTlsVerify = true },
		},
	}

	for _, k := range identityProviderKinds {
		id := strings.ToLower(k.kind.String())
		name := common.IdentityProviderNamePrefix + id
		update := func(config *v1pb.IdentityProviderConfig) error {
			_, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
				IdentityProvider: &v1pb.IdentityProvider{Name: name, Type: k.kind, Config: config},
				UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"config"}},
				AllowMissing:     true,
			})
			return err
		}
		savedSecret := func(t *testing.T) string {
			t.Helper()
			saved, err := stores.GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{Workspace: &workspace, ResourceID: &id})
			require.NoError(t, err)
			return saved.Config.GetOauth2Config().GetClientSecret() + saved.Config.GetOidcConfig().GetClientSecret() + saved.Config.GetLdapConfig().GetBindPassword()
		}
		for change, apply := range changes[k.kind] {
			t.Run(id+"/"+change, func(t *testing.T) {
				require.NoError(t, update(k.config("saved", mapping)))
				config := k.config("", mapping)
				apply(config)

				_, err := client.TestIdentityProvider(ctx, k.testRequest(name, config))
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.ErrorContains(t, err, k.secretPath+" is required")
				err = update(config)
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.ErrorContains(t, err, k.secretPath+" is required")
				// The refused update saved nothing, so the saved destination still gets the secret.
				_, err = client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
				require.ErrorContains(t, err, k.unreachable)

				config = k.config("new", mapping)
				apply(config)
				require.NoError(t, update(config))
				require.Equal(t, "new", savedSecret(t))
			})
		}
		if k.kind == v1pb.IdentityProviderType_LDAP {
			for protocol, port := range map[v1pb.LDAPIdentityProviderConfig_SecurityProtocol]int32{
				v1pb.LDAPIdentityProviderConfig_START_TLS: 389,
				v1pb.LDAPIdentityProviderConfig_LDAPS:     636,
			} {
				t.Run(id+"/default port of "+protocol.String(), func(t *testing.T) {
					config := func(password string, port int32) *v1pb.IdentityProviderConfig {
						config := k.config(password, mapping)
						config.GetLdapConfig().SecurityProtocol = protocol
						config.GetLdapConfig().Port = port
						return config
					}
					require.NoError(t, update(config("saved", 0)))
					require.NoError(t, update(config("", port)))
					require.NoError(t, update(config("", 0)))
					require.Equal(t, "saved", savedSecret(t))
					require.ErrorContains(t, update(config("", port+1)), k.secretPath+" is required")
				})
			}
		}
		t.Run(id+"/other settings", func(t *testing.T) {
			require.NoError(t, update(k.config("saved", mapping)))
			require.NoError(t, update(k.config("", &v1pb.FieldMapping{Identifier: "login"})))
			require.Equal(t, "saved", savedSecret(t))
		})
	}
}

func TestStoredIdentityProviderMissingPart(t *testing.T) {
	ctx := t.Context()
	stores, client, auth := newIdentityProviderClients(t)
	mapping := &v1pb.FieldMapping{Identifier: "email"}

	for _, tc := range []struct {
		name string
		// damage is the SQL that turns the config of a saved provider into the damaged one.
		damage string
		// read is the config that the API returns for the damaged one.
		read        func(identityProviderKind) *v1pb.IdentityProviderConfig
		signInError string
	}{
		{"no field mapping", "config - 'fieldMapping'", func(k identityProviderKind) *v1pb.IdentityProviderConfig { return k.config("", &v1pb.FieldMapping{}) }, "fieldMapping.identifier"},
		{"empty config", "'{}'", func(k identityProviderKind) *v1pb.IdentityProviderConfig { return k.empty }, "is empty but required"},
		{"config that cannot be decoded", "'[]'", func(identityProviderKind) *v1pb.IdentityProviderConfig { return nil }, "is empty but required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range identityProviderKinds {
				id := strings.ToLower(k.kind.String())
				name := common.IdentityProviderNamePrefix + id
				damage := func(t *testing.T) {
					t.Helper()
					_, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
						IdentityProvider: &v1pb.IdentityProvider{Name: name, Type: k.kind, Config: k.config("secret", mapping)},
						UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"config"}},
						AllowMissing:     true,
					})
					require.NoError(t, err)
					result, err := stores.GetDB().ExecContext(ctx, `UPDATE idp SET config = `+tc.damage+` WHERE resource_id = $1`, id)
					require.NoError(t, err)
					rows, err := result.RowsAffected()
					require.NoError(t, err)
					require.EqualValues(t, 1, rows)
				}
				requireDamaged := func(t *testing.T, provider *v1pb.IdentityProvider) {
					t.Helper()
					require.Equal(t, name, provider.Name)
					require.Empty(t, cmp.Diff(tc.read(k), provider.Config, protocmp.Transform()))
				}

				t.Run(id+"/get", func(t *testing.T) {
					damage(t)
					provider, err := client.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: name})
					require.NoError(t, err)
					requireDamaged(t, provider)
				})
				t.Run(id+"/list", func(t *testing.T) {
					damage(t)
					resp, err := client.ListIdentityProviders(ctx, &v1pb.ListIdentityProvidersRequest{Parent: "workspaces/local"})
					require.NoError(t, err)
					i := slices.IndexFunc(resp.IdentityProviders, func(p *v1pb.IdentityProvider) bool { return p.Name == name })
					require.NotEqual(t, -1, i)
					requireDamaged(t, resp.IdentityProviders[i])
				})
				t.Run(id+"/update title", func(t *testing.T) {
					damage(t)
					provider, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
						IdentityProvider: &v1pb.IdentityProvider{Name: name, Title: tc.name},
						UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"title"}},
					})
					require.NoError(t, err)
					require.Equal(t, tc.name, provider.Title)
					requireDamaged(t, provider)
				})
				t.Run(id+"/update domain", func(t *testing.T) {
					damage(t)
					domain := strings.ReplaceAll(tc.name, " ", "-") + ".example.com"
					provider, err := client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
						IdentityProvider: &v1pb.IdentityProvider{Name: name, Domain: domain},
						UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"domain"}},
					})
					require.NoError(t, err)
					require.Equal(t, domain, provider.Domain)
					requireDamaged(t, provider)
				})
				repair := func(secret string) (*v1pb.IdentityProvider, error) {
					return client.UpdateIdentityProvider(ctx, &v1pb.UpdateIdentityProviderRequest{
						IdentityProvider: &v1pb.IdentityProvider{Name: name, Config: k.config(secret, mapping)},
						UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"config"}},
					})
				}
				t.Run(id+"/repair", func(t *testing.T) {
					damage(t)
					repaired, err := repair("secret")
					require.NoError(t, err)
					require.Empty(t, cmp.Diff(k.config("", mapping), repaired.Config, protocmp.Transform()))
					_, err = client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
					require.ErrorContains(t, err, k.unreachable)
				})
				t.Run(id+"/repair without the secret", func(t *testing.T) {
					damage(t)
					repaired, err := repair("")
					if tc.read(k) == nil {
						require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
						require.ErrorContains(t, err, k.secretPath+" is required")
						provider, err := client.GetIdentityProvider(ctx, &v1pb.GetIdentityProviderRequest{Name: name})
						require.NoError(t, err)
						requireDamaged(t, provider)
						return
					}
					require.NoError(t, err)
					require.Empty(t, cmp.Diff(k.config("", mapping), repaired.Config, protocmp.Transform()))
					// The test borrows the stored secret, so it gets past the secret check only if the update kept it.
					want := k.unreachable
					if tc.name == "empty config" {
						want = k.secret
					}
					_, err = client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
					require.ErrorContains(t, err, want)
				})
				t.Run(id+"/test without the secret", func(t *testing.T) {
					damage(t)
					want := k.secret
					if tc.name == "no field mapping" {
						want = k.unreachable
					}
					_, err := client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
					require.ErrorContains(t, err, want)
				})
				t.Run(id+"/sign in", func(t *testing.T) {
					damage(t)
					req := &v1pb.LoginRequest{IdpName: name, Email: "member@example.com", Password: "test"}
					switch k.kind {
					case v1pb.IdentityProviderType_OAUTH2:
						req.IdpContext = &v1pb.IdentityProviderContext{Context: &v1pb.IdentityProviderContext_Oauth2Context{Oauth2Context: &v1pb.OAuth2IdentityProviderContext{Code: "test"}}}
					case v1pb.IdentityProviderType_OIDC:
						req.IdpContext = &v1pb.IdentityProviderContext{Context: &v1pb.IdentityProviderContext_OidcContext{OidcContext: &v1pb.OIDCIdentityProviderContext{Code: "test"}}}
					default:
					}
					_, err := auth.Login(ctx, req)
					require.ErrorContains(t, err, tc.signInError)
				})
			}
		})
	}
}

func TestIdentityProviderTestNeedsSecret(t *testing.T) {
	ctx := t.Context()
	_, client, _ := newIdentityProviderClients(t)
	mapping := &v1pb.FieldMapping{Identifier: "email"}
	for _, k := range identityProviderKinds {
		_, err := client.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: strings.ToLower(k.kind.String()),
			IdentityProvider:   &v1pb.IdentityProvider{Type: k.kind, Config: k.config("secret", mapping)},
		})
		require.NoError(t, err)
	}
	for _, k := range identityProviderKinds {
		for _, stored := range identityProviderKinds {
			t.Run(k.kind.String()+" with the secret of "+stored.kind.String(), func(t *testing.T) {
				name := common.IdentityProviderNamePrefix + strings.ToLower(stored.kind.String())
				_, err := client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
				if stored.kind == k.kind {
					require.ErrorContains(t, err, k.unreachable)
					return
				}
				require.ErrorContains(t, err, k.secret)
			})
		}
		for _, name := range []string{"", "missing"} {
			t.Run(fmt.Sprintf("%s with %q, which names no provider", k.kind, name), func(t *testing.T) {
				_, err := client.TestIdentityProvider(ctx, k.testRequest(name, k.config("", mapping)))
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.ErrorContains(t, err, k.secretPath+" is required")
			})
		}
		t.Run(k.kind.String()+" with the name of a provider that does not exist", func(t *testing.T) {
			_, err := client.TestIdentityProvider(ctx, k.testRequest("idps/missing", k.config("", mapping)))
			require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
			require.ErrorContains(t, err, "idps/missing")
		})
	}
}

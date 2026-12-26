package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudSignupPricing(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", `{"from":"bytebase@example.com","type":"SMTP","smtp":{"host":"127.0.0.1","port":1,"encryption":"ENCRYPTION_NONE","authentication":"AUTHENTICATION_NONE"}}`)
	t.Setenv("GEMINI_API_KEY", "")
	const email = "signup@example.com"
	for _, tc := range []struct {
		name         string
		sso, invited bool
	}{
		{name: "email signup"},
		{name: "global SSO signup", sso: true},
		{name: "email invitation", invited: true},
		{name: "global SSO invitation", sso: true, invited: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			stores := newAuthTestStore(t)
			const invitedID = "invited"
			if tc.invited {
				_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
					ResourceID:         invitedID,
					AdditionalSettings: (&AuthService{}).getAdditionalWorkspaceSettings(),
				}, email)
				require.NoError(t, err)
			}
			req := &v1pb.LoginRequest{Email: email}
			if tc.sso {
				req = globalSSOSignupRequest(t, stores, email)
			}
			login := func(mode common.ReleaseMode) string {
				t.Helper()
				licenses, err := enterprise.NewLicenseService(mode, stores, true, "")
				require.NoError(t, err)
				profile := &config.Profile{Mode: mode, SaaS: true, ExternalURL: "https://example.com"}
				s := NewAuthService(stores, "test-secret", licenses, profile)
				if !tc.sso {
					code := "123456"
					sent, err := stores.UpsertEmailVerificationCodeIfCooldownExpired(ctx, &store.EmailVerificationCodeMessage{
						Email:      email,
						Purpose:    storepb.EmailVerificationCodePurpose_LOGIN,
						CodeHash:   hashEmailCode(s.secret, code),
						ExpiresAt:  time.Now().Add(emailCodeExpiry),
						LastSentAt: time.Now(),
					}, 0)
					require.NoError(t, err)
					require.True(t, sent)
					req.EmailCode = &code
				}
				resp, err := newAuthClient(s).Login(ctx, req)
				require.NoError(t, err)
				id, err := common.GetWorkspaceID(resp.GetUser().GetWorkspace())
				require.NoError(t, err)
				subscriptions := NewSubscriptionService(profile, stores, licenses)
				wsCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, id)
				sub, err := subscriptions.GetSubscription(wsCtx, &v1pb.GetSubscriptionRequest{})
				require.NoError(t, err)
				require.Equal(t, int32(10), sub.Entitlements.GetMaximumInstanceCount())
				require.Equal(t, v1pb.PlanType_CLOUD, sub.Plan)
				require.Equal(t, int32(10), sub.Entitlements.GetMaximumSeatCount())
				return id
			}
			first := login(common.ReleaseModeProd)
			require.Equal(t, first, login(common.ReleaseModeDev))
			workspaces, err := stores.ListWorkspacesByEmail(ctx, &store.FindWorkspaceMessage{Email: email})
			require.NoError(t, err)
			require.Len(t, workspaces, 1)
			ws := workspaces[0]
			require.Equal(t, first, ws.ResourceID)
			if tc.invited {
				require.Equal(t, invitedID, ws.ResourceID)
			}
			require.Equal(t, storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED, ws.Payload.GetPricingVersion())
			system, err := stores.GetSystemSetting(ctx, ws.ResourceID)
			require.NoError(t, err)
			require.Empty(t, system.GetLicense())
			sub, err := stores.GetSubscriptionByWorkspace(ctx, ws.ResourceID)
			require.NoError(t, err)
			require.Nil(t, sub)
		})
	}
}

func TestSelfHostedSignupPricing(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", "")
	t.Setenv("GEMINI_API_KEY", "")
	ctx := t.Context()
	s := &AuthService{store: newAuthTestStore(t), profile: &config.Profile{Mode: common.ReleaseModeDev}}
	id, err := s.provisionResolvedWorkspace(ctx, "signup@example.com", "", false)
	require.NoError(t, err)
	ws, err := s.store.GetWorkspaceByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, ws)
	require.Equal(t, storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED, ws.Payload.GetPricingVersion())
	licenses, err := enterprise.NewLicenseService(s.profile.Mode, s.store, false, "")
	require.NoError(t, err)
	sub, err := licenses.LoadEffectiveSubscription(ctx, id)
	require.NoError(t, err)
	require.Equal(t, v1pb.PlanType_FREE, sub.Plan)
}

func TestFirstLoginWithAllUsersAndPendingInvite(t *testing.T) {
	ctx := t.Context()
	s := &AuthService{store: newAuthTestStore(t), profile: &config.Profile{}}
	const ws = "self-hosted"
	admin, err := s.store.CreateUser(ctx, &store.UserMessage{Email: "admin@example.com"})
	require.NoError(t, err)
	_, err = s.store.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: ws}, admin.Email)
	require.NoError(t, err)
	_, _, err = s.store.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: ws, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(ws),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{
			{Role: common.FormatRole(store.WorkspaceAdminRole), Members: []string{common.FormatUserEmail(admin.Email)}},
			{Role: common.FormatRole(store.WorkspaceMemberRole), Members: []string{common.AllUsers, "users/invite@example.com"}},
		}},
	})
	require.NoError(t, err)
	seats, err := s.store.CountSeatOccupyingUsers(ctx, ws)
	require.NoError(t, err)
	require.Equal(t, 1, seats)
	restriction := &v1pb.Restriction{PasswordRestriction: &v1pb.WorkspaceProfileSetting_PasswordRestriction{RequireResetPasswordForFirstLogin: true}}
	require.False(t, s.needResetPassword(ctx, admin, ws, restriction))
	member, err := s.store.CreateUser(ctx, &store.UserMessage{Email: "invite@example.com"})
	require.NoError(t, err)
	require.True(t, s.needResetPassword(ctx, member, ws, restriction))
}

func TestAuthenticationPricingPolicy(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", "")
	ctx := t.Context()
	subscription, _ := newTestSubscriptionService(t, true)
	stores, licenses := subscription.store, subscription.licenseService
	s := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: true})
	user := &store.UserMessage{
		Email:     "member@example.org",
		Type:      storepb.PrincipalType_END_USER,
		MFAConfig: &storepb.MFAConfig{OtpSecret: "test"},
	}
	for id, version := range map[string]storepb.WorkspacePayload_PricingVersion{
		"legacy":     storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"enterprise": storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"cloud":      storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED,
		"future":     999,
	} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
			ResourceID: id, Payload: &storepb.WorkspacePayload{PricingVersion: version},
		}, user.Email)
		require.NoError(t, err)
		_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
			Workspace: id,
			Name:      storepb.SettingName_WORKSPACE_PROFILE,
			Value: &storepb.WorkspaceProfileSetting{
				PasswordRestriction:   &storepb.WorkspaceProfileSetting_PasswordRestriction{MinLength: 16},
				Domains:               []string{"example.com"},
				EnforceIdentityDomain: true,
			},
		})
		require.NoError(t, err)
	}

	t.Run("global sign-in without a workspace", func(t *testing.T) {
		_, err := s.GetAuthenticationInfo(ctx, &v1pb.GetAuthenticationInfoRequest{})
		require.NoError(t, err)
	})
	t.Run("unknown policy cannot disable protections", func(t *testing.T) {
		_, err := s.GetAuthenticationInfo(ctx, &v1pb.GetAuthenticationInfoRequest{Workspace: common.FormatWorkspace("future")})
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		err = validateEmailWithDomains(ctx, licenses, stores, "future", user.Email, false)
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = s.checkMFARequired(ctx, user, "future", false, loginAuthMethodPassword)
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		temp := "second-step"
		_, err = s.validateLoginPermissions(ctx, user, "future", &v1pb.LoginRequest{MfaTempToken: &temp})
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
		_, err = s.generateLoginToken(ctx, &store.UserMessage{Email: user.Email, Type: storepb.PrincipalType_END_USER}, "future", "", time.Hour)
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	})
	t.Run("a paused billing record cannot disable the Cloud MFA policy", func(t *testing.T) {
		_, err := stores.UpsertSubscription(ctx, "legacy", &storepb.SubscriptionPayload{
			Plan: storepb.SubscriptionPayload_TEAM, Status: storepb.SubscriptionPayload_PAUSED,
		})
		require.NoError(t, err)
		restriction, err := getAccountRestriction(ctx, stores, licenses, true, "legacy")
		require.NoError(t, err)
		require.Equal(t, int32(8), restriction.GetPasswordRestriction().GetMinLength())
		require.NoError(t, validateEmailWithDomains(ctx, licenses, stores, "legacy", user.Email, false))
		challenge, err := s.checkMFARequired(ctx, user, "legacy", false, loginAuthMethodPassword)
		require.NoError(t, err)
		require.NotNil(t, challenge)
		require.NotEmpty(t, challenge.GetMfaTempToken())
	})
	t.Run("Cloud retains the MFA policy without password or domain restrictions", func(t *testing.T) {
		restriction, err := getAccountRestriction(ctx, stores, licenses, true, "cloud")
		require.NoError(t, err)
		require.Equal(t, int32(8), restriction.GetPasswordRestriction().GetMinLength())
		require.NoError(t, validateEmailWithDomains(ctx, licenses, stores, "cloud", user.Email, false))
		require.NoError(t, validateEmailWithDomains(ctx, licenses, stores, "cloud", user.Email, true))
		challenge, err := s.checkMFARequired(ctx, user, "cloud", false, loginAuthMethodPassword)
		require.NoError(t, err)
		require.NotNil(t, challenge)
		require.NotEmpty(t, challenge.GetMfaTempToken())
	})
	t.Run("self-hosted retains the password policy", func(t *testing.T) {
		restriction, err := getAccountRestriction(ctx, stores, licenses, false, "cloud")
		require.NoError(t, err)
		require.Equal(t, int32(16), restriction.GetPasswordRestriction().GetMinLength())
	})
	t.Run("only legacy Enterprise can enable and enforce domain restrictions on SaaS", func(t *testing.T) {
		license, err := licenses.CreateLicense(&enterprise.LicenseParams{
			Plan: v1pb.PlanType_ENTERPRISE.String(), WorkspaceID: "enterprise",
		})
		require.NoError(t, err)
		require.NoError(t, licenses.StoreLicense(ctx, "enterprise", license))

		settings := &SettingService{licenseService: licenses, profile: s.profile}
		req := &v1pb.UpdateSettingRequest{
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.workspace_profile.enforce_identity_domain"}},
		}
		payload := &storepb.WorkspaceProfileSetting{EnforceIdentityDomain: true}
		require.NoError(t, settings.preflightWorkspaceProfilePaths(ctx, "enterprise", req, payload))
		err = validateEmailWithDomains(ctx, licenses, stores, "enterprise", user.Email, false)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		err = settings.preflightWorkspaceProfilePaths(ctx, "cloud", req, payload)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.NotContains(t, err.Error(), "upgrade")
	})
}

// Renewing never needs the plan: the token lifetime is fixed and the session
// keeps its original end.
func TestRefresh(t *testing.T) {
	ctx := t.Context()
	stores := newAuthTestStore(t)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	s := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: true})
	user, err := stores.CreateUser(ctx, &store.UserMessage{Email: "member@example.com"})
	require.NoError(t, err)
	for _, tc := range []struct {
		workspace string
		version   storepb.WorkspacePayload_PricingVersion
	}{
		{"unknown", 999},
		{"cloud", storepb.WorkspacePayload_CLOUD},
		{"free", storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED},
	} {
		t.Run(tc.workspace, func(t *testing.T) {
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
				ResourceID: tc.workspace, Payload: &storepb.WorkspacePayload{PricingVersion: tc.version},
			}, user.Email)
			require.NoError(t, err)
			access, err := auth.GenerateAccessToken(user.Email, tc.workspace, "", s.secret, -time.Minute)
			require.NoError(t, err)
			refresh, err := auth.GenerateOpaqueToken()
			require.NoError(t, err)
			expiresAt := time.Now().Add(2 * time.Hour).Truncate(time.Second)
			require.NoError(t, stores.CreateWebRefreshToken(ctx, &store.WebRefreshTokenMessage{
				SessionID: tc.workspace, TokenHash: auth.HashToken(refresh), UserEmail: user.Email, ExpiresAt: expiresAt,
			}))
			req := &v1pb.RefreshRequest{}
			client := newAuthClient(s)
			ctx, info := connect.NewClientContext(ctx)
			info.RequestHeader().Set("Cookie", auth.RefreshTokenCookieName+"="+refresh+"; "+auth.AccessTokenCookieName+"="+access)
			_, err = client.Refresh(ctx, req)
			require.NoError(t, err)
			var cookies http.Request
			cookies.Header = make(http.Header)
			for _, cookie := range responseCookies(info) {
				cookies.AddCookie(cookie)
			}
			newAccess, err := cookies.Cookie(auth.AccessTokenCookieName)
			require.NoError(t, err)
			claims := &jwt.RegisteredClaims{}
			_, err = jwt.ParseWithClaims(newAccess.Value, claims, func(*jwt.Token) (any, error) { return []byte(s.secret), nil })
			require.NoError(t, err)
			require.WithinDuration(t, claims.IssuedAt.Add(auth.AccessTokenDuration), claims.ExpiresAt.Time, time.Second)
			newRefresh, err := cookies.Cookie(auth.RefreshTokenCookieName)
			require.NoError(t, err)
			session, err := stores.GetWebRefreshToken(ctx, auth.RefreshTokenSessionID(newRefresh.Value), auth.HashToken(newRefresh.Value))
			require.NoError(t, err)
			require.NotNil(t, session)
			require.True(t, expiresAt.Equal(session.ExpiresAt))
			_, err = client.Refresh(ctx, req)
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
			info.RequestHeader().Set("Cookie", auth.RefreshTokenCookieName+"="+newRefresh.Value)
			_, err = client.Refresh(ctx, req)
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
			session, err = stores.GetWebRefreshToken(ctx, auth.RefreshTokenSessionID(newRefresh.Value), auth.HashToken(newRefresh.Value))
			require.NoError(t, err)
			require.Nil(t, session, "invalid credentials still invalidate the session")
		})
	}
}

func responseCookies(info *connect.CallInfo) []*http.Cookie {
	response := http.Response{Header: http.Header{"Set-Cookie": info.ResponseHeader().Values("Set-Cookie")}}
	return response.Cookies()
}

func TestDeleteWorkspaceWithUnavailableNextPolicy(t *testing.T) {
	stores := newAuthTestStore(t)
	user := &store.UserMessage{Email: "member@example.com", Type: storepb.PrincipalType_END_USER}
	ctx := context.WithValue(t.Context(), common.UserContextKey, user)
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "current")
	for id, version := range map[string]storepb.WorkspacePayload_PricingVersion{"current": 0, "next": 999} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
			ResourceID: id, Payload: &storepb.WorkspacePayload{PricingVersion: version},
		}, user.Email)
		require.NoError(t, err)
	}
	profile := &config.Profile{SaaS: true}
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	s := NewAuthService(stores, "test-secret", licenses, profile)
	workspaces := NewWorkspaceService(stores, nil, profile, licenses, s)
	client := newWorkspaceClient(workspaces)
	req := &v1pb.DeleteWorkspaceRequest{Name: "workspaces/current"}
	token, err := auth.GenerateAccessToken(user.Email, "current", "", s.secret, time.Hour)
	require.NoError(t, err)
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", "Bearer "+token)
	resp, err := client.DeleteWorkspace(ctx, req)
	require.NoError(t, err)
	require.Nil(t, resp.GetUser())
	cookies := responseCookies(info)
	require.Len(t, cookies, 2)
	for _, cookie := range cookies {
		require.Empty(t, cookie.Value)
	}
}

func TestSSOSeatAdmission(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", "")
	const workspace = "sso"
	const email = "member@example.com"
	ctx := t.Context()
	subscriptions, _ := newTestSubscriptionService(t, false)
	stores, licenses := subscriptions.store, subscriptions.licenseService
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
	require.NoError(t, err)
	license, err := licenses.CreateLicense(&enterprise.LicenseParams{
		Plan: v1pb.PlanType_ENTERPRISE.String(), WorkspaceID: workspace, Seats: 2,
	})
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, workspace, license))
	invite := func(member string, roles ...string) {
		t.Helper()
		_, err := stores.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
			Workspace: workspace, Member: common.FormatUserEmail(member), Roles: roles,
		})
		require.NoError(t, err)
	}
	invite("pending@example.com", common.FormatRole(store.WorkspaceMemberRole))
	service := NewAuthService(stores, "test-secret", licenses, &config.Profile{ExternalURL: "https://example.com"})
	req := ssoLoginRequest(t, stores, workspace, email)
	_, err = service.getOrCreateUserWithIDP(ctx, req)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	user, err := stores.GetUserByEmail(ctx, email)
	require.NoError(t, err)
	require.Nil(t, user)

	_, err = stores.CreateUser(ctx, &store.UserMessage{Email: email, Type: storepb.PrincipalType_END_USER})
	require.NoError(t, err)
	_, err = service.getOrCreateUserWithIDP(ctx, req)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	ws, err := stores.FindWorkspace(ctx, &store.FindWorkspaceMessage{WorkspaceID: new(workspace), Email: email})
	require.NoError(t, err)
	require.Nil(t, ws)

	invite("pending@example.com")
	invite(email, common.FormatRole(store.WorkspaceAdminRole))
	user, err = service.getOrCreateUserWithIDP(ctx, req)
	require.NoError(t, err)
	require.Equal(t, email, user.Email)
	admin, err := isUserWorkspaceAdmin(ctx, stores, user, workspace)
	require.NoError(t, err)
	require.True(t, admin)
	count, err := stores.CountSeatOccupyingUsers(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, 2, count)
}

func globalSSOSignupRequest(t *testing.T, stores *store.Store, email string) *v1pb.LoginRequest {
	t.Helper()
	return ssoLoginRequest(t, stores, "", email)
}

// ssoLoginRequest registers an identity provider that signs in as email. An
// empty workspaceID makes it global.
func ssoLoginRequest(t *testing.T, stores *store.Store, workspaceID, email string) *v1pb.LoginRequest {
	t.Helper()
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-token", "email": email})
	}))
	t.Cleanup(idp.Close)
	_, err := stores.CreateIdentityProvider(t.Context(), &store.IdentityProviderMessage{
		ResourceID: "test-idp",
		Workspace:  workspaceID,
		Title:      "Test",
		Type:       storepb.IdentityProviderType_OAUTH2,
		Config: &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_Oauth2Config{
			Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
				ClientId:     "test",
				ClientSecret: "test",
				TokenUrl:     idp.URL,
				UserInfoUrl:  idp.URL,
				FieldMapping: &storepb.FieldMapping{Identifier: "email"},
			},
		}},
	})
	require.NoError(t, err)
	return &v1pb.LoginRequest{
		IdpName: common.IdentityProviderNamePrefix + "test-idp",
		IdpContext: &v1pb.IdentityProviderContext{Context: &v1pb.IdentityProviderContext_Oauth2Context{
			Oauth2Context: &v1pb.OAuth2IdentityProviderContext{Code: "test"},
		}},
	}
}

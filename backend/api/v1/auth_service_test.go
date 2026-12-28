package v1

import (
	"context"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

func TestExtractDomain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		domain string
		want   string
	}{
		{
			domain: "www.google.com",
			want:   "google.com",
		},
		{
			domain: "code.google.com",
			want:   "google.com",
		},
		{
			domain: "code.google.com.cn",
			want:   "google.com.cn",
		},
		{
			domain: "google.com",
			want:   "google.com",
		},
	}

	for _, test := range tests {
		got := extractDomain(test.domain)
		if got != test.want {
			t.Errorf("extractDomain %s, got %s, want %s", test.domain, got, test.want)
		}
	}
}

// TestSwitchWorkspaceMCPRecognition pins the SwitchWorkspace guard predicate
// across both MCP credential generations. An MCP session must never mint a
// plain user token: that token is not audience-bound to the MCP resource, does
// not die with the OAuth grant, and ignores the workspace MCP kill switch.
//
// The delegated-credential row is the P1a PR 4 half. Tool traffic now rides the
// internal transport, so the bearer this guard sees is the delegated
// credential, not the client's MCP token — and it is signed with a derived key,
// invisible to the raw-secret extraction the guard used to do (asserted below).
// Recognizing only extractable claims would fail OPEN for every MCP session.
func TestSwitchWorkspaceMCPRecognition(t *testing.T) {
	t.Parallel()
	const secret = "test-secret"

	delegated, err := auth.GenerateInternalMCPToken(auth.DelegatedMCPCredential{
		Principal:   "demo@example.com",
		WorkspaceID: "ws-test",
		ClientID:    "client-A",
	}, secret)
	require.NoError(t, err)
	_, extractErr := auth.ExtractClaimsFromExpiredToken(delegated, secret)
	require.Error(t, extractErr, "the delegated credential must not verify under the raw secret")
	require.True(t, auth.IsMCPOriginatedToken(delegated, secret),
		"the delegated credential must be recognized as MCP-originated")

	// Current external MCP token: recognized by token_use, since its audience is
	// a per-deployment resource URI that cannot be matched by value.
	mcpToken, err := auth.GenerateOAuth2AccessToken("demo@example.com", "client-A", "ws-test", "https://bb.example.com/mcp", "", nil, secret, time.Hour)
	require.NoError(t, err)
	require.True(t, auth.IsMCPOriginatedToken(mcpToken, secret))

	// Pre-3.23 external token: recognized by the fixed legacy audience.
	require.True(t, auth.IsMCPOriginatedToken(mustLegacyOAuth2Token(t, secret), secret))

	webToken, err := auth.GenerateAccessToken("demo@example.com", "ws-test", "", secret, time.Hour)
	require.NoError(t, err)
	require.False(t, auth.IsMCPOriginatedToken(webToken, secret),
		"a web session token must stay eligible to switch workspaces")
	require.False(t, auth.IsMCPOriginatedToken("", secret))
	require.False(t, auth.IsMCPOriginatedToken("not-a-jwt", secret))
}

// mustLegacyOAuth2Token mints a pre-PR-3 fixed-audience OAuth2 token.
func mustLegacyOAuth2Token(t *testing.T, secret string) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss":          "bytebase",
		"sub":          "demo@example.com",
		"aud":          auth.OAuth2AccessTokenAudience,
		"workspace_id": "ws-test",
		"exp":          time.Now().Add(time.Hour).Unix(),
		"iat":          time.Now().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = "v1"
	tokenStr, err := token.SignedString([]byte(secret))
	require.NoError(t, err)
	return tokenStr
}

func TestLoginAuthMethodRequiresPasswordReset(t *testing.T) {
	t.Parallel()
	emailCode := "123456"
	tests := []struct {
		name    string
		request *v1pb.LoginRequest
		want    bool
	}{
		{
			name:    "password login enforces password reset",
			request: &v1pb.LoginRequest{Email: "user@example.com", Password: "password"},
			want:    true,
		},
		{
			name:    "idp login skips password reset",
			request: &v1pb.LoginRequest{IdpName: "idps/okta"},
			want:    false,
		},
		{
			name:    "email code login skips password reset",
			request: &v1pb.LoginRequest{Email: "user@example.com", EmailCode: &emailCode},
			want:    false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := loginAuthMethodFromRequest(test.request).requiresPasswordReset()
			require.Equal(t, test.want, got)
		})
	}
}

func TestRejectWebLoginForNonEndUser(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		principal storepb.PrincipalType
		web       bool
		wantCode  connect.Code
	}{
		{
			name:      "service account web login",
			principal: storepb.PrincipalType_SERVICE_ACCOUNT,
			web:       true,
			wantCode:  connect.CodePermissionDenied,
		},
		{
			name:      "workload identity web login",
			principal: storepb.PrincipalType_WORKLOAD_IDENTITY,
			web:       true,
			wantCode:  connect.CodePermissionDenied,
		},
		{
			name:      "service account API login",
			principal: storepb.PrincipalType_SERVICE_ACCOUNT,
			web:       false,
			wantCode:  connect.CodeUnknown,
		},
		{
			name:      "end user web login",
			principal: storepb.PrincipalType_END_USER,
			web:       true,
			wantCode:  connect.CodeUnknown,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := rejectWebLoginForNonEndUser(test.web, test.principal)
			require.Equal(t, test.wantCode, connect.CodeOf(err))
		})
	}
}

func TestMFATempTokenPreservesLoginAuthMethod(t *testing.T) {
	t.Parallel()
	const secret = "test-secret"

	tests := []struct {
		name       string
		method     loginAuthMethod
		wantReset  bool
		wantMethod loginAuthMethod
	}{
		{
			name:       "password mfa completion enforces password reset",
			method:     loginAuthMethodPassword,
			wantReset:  true,
			wantMethod: loginAuthMethodPassword,
		},
		{
			name:       "idp mfa completion skips password reset",
			method:     loginAuthMethodIDP,
			wantReset:  false,
			wantMethod: loginAuthMethodIDP,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			token, err := auth.GenerateMFATempTokenWithLoginMethod("user@example.com", string(test.method), secret, time.Minute)
			require.NoError(t, err)

			email, method, err := loginAuthMethodFromMFATempToken(token, secret)
			require.NoError(t, err)
			require.Equal(t, "user@example.com", email)
			require.Equal(t, test.wantMethod, method)
			require.Equal(t, test.wantReset, method.requiresPasswordReset())
		})
	}
}

func TestLegacyMFATempTokenDefaultsToPasswordLoginAuthMethod(t *testing.T) {
	t.Parallel()
	const secret = "test-secret"

	token, err := auth.GenerateMFATempTokenWithLoginMethod("user@example.com", "", secret, time.Minute)
	require.NoError(t, err)

	email, method, err := loginAuthMethodFromMFATempToken(token, secret)
	require.NoError(t, err)
	require.Equal(t, "user@example.com", email)
	require.Equal(t, loginAuthMethodPassword, method)
	require.True(t, method.requiresPasswordReset())
}

// newAuthClient calls s through Connect, which gives a handler the headers it
// reads and sets cookies on.
func newAuthClient(s *AuthService, interceptors ...connect.ServerInterceptor) v1connect.AuthServiceClient {
	server := connect.NewServer(interceptors...)
	v1connect.RegisterAuthServiceHandler(server, s)
	return v1connect.NewAuthServiceClient(connect.NewClient(connectinprocess.New(server)))
}

// newWorkspaceClient is newAuthClient for the workspace service.
func newWorkspaceClient(s *WorkspaceService) v1connect.WorkspaceServiceClient {
	server := connect.NewServer()
	v1connect.RegisterWorkspaceServiceHandler(server, s)
	return v1connect.NewWorkspaceServiceClient(connect.NewClient(connectinprocess.New(server)))
}

// TestSwitchWorkspaceInternalRefusesMCPCaller pins the refusal at the mint.
// The three handlers that reach switchWorkspaceInternal each refuse
// MCP-originated callers up front, where the refusal still precedes their
// mutations; the check inside switchWorkspaceInternal is the one that keeps a
// future caller from reopening the escape the way LeaveWorkspace and
// DeleteWorkspace did. Because the handlers refuse first, no e2e reaches it,
// so it needs its own pin.
//
// The AuthService here deliberately carries a nil store: the guard has to
// return before generateLoginToken touches it, so a regression panics rather
// than quietly minting a token.
func TestSwitchWorkspaceInternalRefusesMCPCaller(t *testing.T) {
	t.Parallel()
	const secret = "test-secret"
	s := &AuthService{secret: secret}
	user := &store.UserMessage{Email: "demo@example.com"}

	delegated, err := auth.GenerateInternalMCPToken(auth.DelegatedMCPCredential{
		Principal:   "demo@example.com",
		WorkspaceID: "ws-test",
		ClientID:    "client-A",
	}, secret)
	require.NoError(t, err)
	mcpCall := &connect.CallInfo{}
	mcpCall.RequestHeader().Set("Authorization", "Bearer "+delegated)

	resp, err := s.switchWorkspaceInternal(context.Background(), user, "ws-test", false, mcpCall)
	require.Nil(t, resp, "an MCP-originated caller must never reach the mint")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// A caller that forwards no headers must be refused just the same: on the
	// internal transport the AuthContext carries the delegated grant, and its
	// presence — not any field value — marks the request MCP-originated.
	ctx := context.WithValue(context.Background(), common.AuthContextKey,
		&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	resp, err = s.switchWorkspaceInternal(ctx, user, "ws-test", false, &connect.CallInfo{})
	require.Nil(t, resp, "the grant in the AuthContext must refuse on its own")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Control: a plain web session on the public chain carries no grant and is
	// not MCP-originated, so the guard lets it through to the mint.
	webToken, err := auth.GenerateAccessToken("demo@example.com", "ws-test", "", secret, time.Hour)
	require.NoError(t, err)
	webHeaders := &connect.Header{}
	webHeaders.Set("Authorization", "Bearer "+webToken)
	require.NoError(t, s.rejectMCPOriginatedTokenMint(context.Background(), webHeaders, "obtain a workspace token"))
}

// TestSignupOnSaaSDeniesBeforeAnyLookup pins that whether signup is allowed
// never depends on the address: SaaS refuses every signup outright, and it
// must not answer differently for an address that has an account than for
// one that does not. The nil store is the proof that nothing the address
// selects was read. The self-hosted ordering — a duplicate is reported once
// the workspace would accept a signup at all, and outranks the password
// policy — is pinned on a live server in backend/tests.
func TestSignupOnSaaSDeniesBeforeAnyLookup(t *testing.T) {
	t.Parallel()
	service := newAuthClient(&AuthService{profile: &config.Profile{SaaS: true}})
	signup := func(email string) error {
		_, err := service.Signup(context.Background(), &v1pb.SignupRequest{
			Email:    email,
			Title:    "Signup test",
			Password: "password-long-enough",
		})
		return err
	}
	takenErr := signup("taken@example.com")
	unknownErr := signup("unknown@example.com")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(takenErr))
	require.Equal(t, connect.CodeOf(unknownErr), connect.CodeOf(takenErr))
	require.Equal(t, unknownErr.Error(), takenErr.Error())
}

// Switching workspace must not extend how long the caller stays signed in.
func TestSwitchWorkspaceKeepsSessionEnd(t *testing.T) {
	stores := newAuthTestStore(t)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	s := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: true})
	user, err := stores.CreateUser(t.Context(), &store.UserMessage{Email: "member@example.com"})
	require.NoError(t, err)
	const workspaceID = "current"
	_, err = stores.CreateWorkspace(t.Context(), &store.WorkspaceMessage{ResourceID: workspaceID}, user.Email)
	require.NoError(t, err)

	userCtx := context.WithValue(t.Context(), common.UserContextKey, user)
	accessToken, err := auth.GenerateAccessToken(user.Email, workspaceID, "browser", s.secret, 5*time.Minute)
	require.NoError(t, err)
	parse := func(token string) (time.Time, string) {
		header := http.Header{"Authorization": {"Bearer " + token}}
		expiry, sessionID, err := auth.RequestSession(header, s.secret)
		require.NoError(t, err)
		return expiry, sessionID
	}

	t.Run("a bearer token keeps its expiry and session", func(t *testing.T) {
		ctx, info := connect.NewClientContext(userCtx)
		info.RequestHeader().Set("Authorization", "Bearer "+accessToken)
		resp, err := newAuthClient(s).SwitchWorkspace(ctx, &v1pb.SwitchWorkspaceRequest{Workspace: common.FormatWorkspace(workspaceID)})
		require.NoError(t, err)
		wantExpiry, _ := parse(accessToken)
		expiry, sessionID := parse(resp.Token)
		require.Equal(t, wantExpiry, expiry)
		require.Equal(t, "browser", sessionID, "logging out must still stop it")
	})

	switchWeb := func(t *testing.T, sessionID string, sessionEnd time.Time) (*connect.CallInfo, error) {
		refreshToken, err := auth.GenerateOpaqueToken()
		require.NoError(t, err)
		require.NoError(t, stores.CreateWebRefreshToken(t.Context(), &store.WebRefreshTokenMessage{
			SessionID: sessionID, TokenHash: auth.HashToken(refreshToken), UserEmail: user.Email, ExpiresAt: sessionEnd,
		}))
		ctx, info := connect.NewClientContext(userCtx)
		info.RequestHeader().Set("Cookie", auth.RefreshTokenCookieName+"="+refreshToken+"; "+auth.AccessTokenCookieName+"="+accessToken)
		_, err = newAuthClient(s).SwitchWorkspace(ctx, &v1pb.SwitchWorkspaceRequest{Workspace: common.FormatWorkspace(workspaceID), Web: true})
		return info, err
	}
	t.Run("a browser session keeps its end", func(t *testing.T) {
		sessionEnd := time.Now().Add(2 * time.Hour).Truncate(time.Second)
		info, err := switchWeb(t, "active", sessionEnd)
		require.NoError(t, err)
		access, refresh := sessionCookies(t, info)
		_, sessionID := parse(access)
		require.Equal(t, "active", sessionID)
		session, err := stores.GetWebRefreshToken(t.Context(), auth.HashToken(refresh))
		require.NoError(t, err)
		require.NotNil(t, session)
		require.True(t, sessionEnd.Equal(session.ExpiresAt))
	})
	t.Run("an ended browser session is refused", func(t *testing.T) {
		info, err := switchWeb(t, "ended", time.Now().Add(-time.Minute))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		require.Empty(t, responseCookies(info))
	})
}

// sessionCookies returns the access and refresh tokens a response set.
func sessionCookies(t *testing.T, info *connect.CallInfo) (access, refresh string) {
	t.Helper()
	for _, cookie := range responseCookies(info) {
		switch cookie.Name {
		case auth.AccessTokenCookieName:
			access = cookie.Value
		case auth.RefreshTokenCookieName:
			refresh = cookie.Value
		default:
		}
	}
	require.NotEmpty(t, access)
	require.NotEmpty(t, refresh)
	return access, refresh
}

func TestLogoutEndsSession(t *testing.T) {
	stores := newAuthTestStore(t)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	s := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: true})
	user, err := stores.CreateUser(t.Context(), &store.UserMessage{Email: "member@example.com"})
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(t.Context(), &store.WorkspaceMessage{ResourceID: "current"}, user.Email)
	require.NoError(t, err)
	client := newAuthClient(s)

	create := func(t *testing.T, sessionID string) {
		require.NoError(t, stores.CreateWebRefreshToken(t.Context(), &store.WebRefreshTokenMessage{
			SessionID: sessionID, TokenHash: auth.HashToken(sessionID), UserEmail: user.Email, ExpiresAt: time.Now().Add(time.Hour),
		}))
	}
	browser := func(t *testing.T, accessSession, refreshToken string) (context.Context, *connect.CallInfo) {
		// Expired, as it is when the browser renews.
		access, err := auth.GenerateAccessToken(user.Email, "current", accessSession, s.secret, -time.Minute)
		require.NoError(t, err)
		ctx, info := connect.NewClientContext(t.Context())
		info.RequestHeader().Set("Cookie", auth.AccessTokenCookieName+"="+access+"; "+auth.RefreshTokenCookieName+"="+refreshToken)
		return ctx, info
	}
	active := func(t *testing.T, sessionID string) bool {
		active, err := stores.WebSessionActive(t.Context(), sessionID, "current")
		require.NoError(t, err)
		return active
	}

	create(t, "bystander")
	for _, tc := range []struct{ name, accessSession, refreshToken string }{
		{name: "another tab has replaced the refresh token", accessSession: "session", refreshToken: "replaced"},
		{name: "no refresh token", accessSession: "session"},
		{name: "access token from before the upgrade", refreshToken: "session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			create(t, "session")
			ctx, info := browser(t, tc.accessSession, tc.refreshToken)
			_, err := client.Logout(ctx, &v1pb.LogoutRequest{})
			require.NoError(t, err)
			require.Len(t, responseCookies(info), 2)
			require.False(t, active(t, "session"))
			require.True(t, active(t, "bystander"))
		})
	}

	t.Run("renewal needs both tokens of one session", func(t *testing.T) {
		create(t, "mixed")
		ctx, _ := browser(t, "bystander", "mixed")
		_, err := client.Refresh(ctx, &v1pb.RefreshRequest{})
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		ctx, info := browser(t, "bystander", "bystander")
		_, err = client.Refresh(ctx, &v1pb.RefreshRequest{})
		require.NoError(t, err)
		sessionCookies(t, info)
	})

	t.Run("a failure is reported and keeps the cookies", func(t *testing.T) {
		require.NoError(t, stores.Close())
		ctx, info := browser(t, "bystander", "")
		_, err := client.Logout(ctx, &v1pb.LogoutRequest{})
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		require.Empty(t, responseCookies(info))
	})
}

func TestSessionActivity(t *testing.T) {
	db, stores, _ := testcontainer.NewMetadataDB(t)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, true, "")
	require.NoError(t, err)
	s := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: true})
	user, err := stores.CreateUser(t.Context(), &store.UserMessage{Email: "member@example.com"})
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(t.Context(), &store.WorkspaceMessage{ResourceID: "current"}, user.Email)
	require.NoError(t, err)
	_, err = stores.UpsertSetting(t.Context(), &store.SettingMessage{
		Workspace: "current", Name: storepb.SettingName_WORKSPACE_PROFILE,
		Value: &storepb.WorkspaceProfileSetting{InactiveSessionTimeout: durationpb.New(15 * time.Minute)},
	})
	require.NoError(t, err)
	client := newAuthClient(s, auth.New(stores, s.secret, nil, nil, s.profile).Intercept)

	refreshToken := "refresh"
	require.NoError(t, stores.CreateWebRefreshToken(t.Context(), &store.WebRefreshTokenMessage{
		SessionID: "session", TokenHash: auth.HashToken(refreshToken), UserEmail: user.Email, ExpiresAt: time.Now().Add(time.Hour),
	}))
	access, err := auth.GenerateAccessToken(user.Email, "current", "session", s.secret, time.Hour)
	require.NoError(t, err)
	browser := func() (context.Context, *connect.CallInfo) {
		ctx, info := connect.NewClientContext(t.Context())
		info.RequestHeader().Set("Cookie", auth.AccessTokenCookieName+"="+access+"; "+auth.RefreshTokenCookieName+"="+refreshToken)
		return ctx, info
	}
	idleFor := func(interval string) {
		_, err := db.ExecContext(t.Context(), `UPDATE web_refresh_token SET last_active_at = now() - $1::interval`, interval)
		require.NoError(t, err)
	}
	idleMinutes := func() (minutes float64) {
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT extract(epoch FROM now() - last_active_at) / 60 FROM web_refresh_token`).Scan(&minutes))
		return minutes
	}

	idleFor("14 minutes")
	ctx, info := browser()
	_, err = client.Refresh(ctx, &v1pb.RefreshRequest{})
	require.NoError(t, err)
	require.GreaterOrEqual(t, idleMinutes(), 14.0, "a renewal is not activity")
	for _, cookie := range responseCookies(info) {
		if cookie.Name == auth.RefreshTokenCookieName {
			refreshToken = cookie.Value
		}
	}

	ctx, _ = browser()
	_, err = client.ReportActivity(ctx, &v1pb.ReportActivityRequest{})
	require.NoError(t, err)
	require.Less(t, idleMinutes(), 1.0)

	idleFor("16 minutes")
	ctx, _ = browser()
	_, err = client.ReportActivity(ctx, &v1pb.ReportActivityRequest{})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.GreaterOrEqual(t, idleMinutes(), 16.0, "a report cannot revive an idle session")
	ctx, _ = browser()
	_, err = client.Refresh(ctx, &v1pb.RefreshRequest{})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	session, err := stores.GetWebRefreshToken(t.Context(), auth.HashToken(refreshToken))
	require.NoError(t, err)
	require.Nil(t, session, "renewing an idle session deletes it")
}

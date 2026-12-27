package v1

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"os"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/idp/oidc"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	// mfaTempTokenDuration is the duration for MFA temporary tokens.
	// Following industry standards (Okta: 5 minutes, Auth0: 10 minutes, AWS Cognito: 3 minutes).
	// A short duration reduces the attack window for TOTP brute-force attempts.
	mfaTempTokenDuration = 5 * time.Minute

	// Error messages for authentication failures.
	errMsgInvalidCredentials  = "invalid email or password"
	errMsgInvalidMFACode      = "invalid MFA code"
	errMsgInvalidRecoveryCode = "invalid recovery code"
)

const setCookieHeader = "Set-Cookie"

var (
	invalidCredentialsError = connect.NewError(connect.CodeUnauthenticated, errMsgInvalidCredentials)
)

type loginAuthMethod string

const (
	loginAuthMethodPassword  loginAuthMethod = "password"
	loginAuthMethodIDP       loginAuthMethod = "idp"
	loginAuthMethodEmailCode loginAuthMethod = "email_code"
)

func loginAuthMethodFromRequest(request *v1pb.LoginRequest) loginAuthMethod {
	if request.GetIdpName() != "" {
		return loginAuthMethodIDP
	}
	if request.EmailCode != nil && *request.EmailCode != "" {
		return loginAuthMethodEmailCode
	}
	return loginAuthMethodPassword
}

func loginAuthMethodFromMFATempToken(token, secret string) (string, loginAuthMethod, error) {
	email, method, err := auth.GetUserEmailAndLoginMethodFromMFATempToken(token, secret)
	if err != nil {
		return "", loginAuthMethodPassword, err
	}
	switch m := loginAuthMethod(method); m {
	case loginAuthMethodIDP, loginAuthMethodEmailCode:
		return email, m, nil
	default:
		return email, loginAuthMethodPassword, nil
	}
}

func (m loginAuthMethod) requiresPasswordReset() bool {
	return m == loginAuthMethodPassword
}

// AuthService implements the auth service.
type AuthService struct {
	v1connect.UnimplementedAuthServiceHandler
	store          *store.Store
	secret         string
	licenseService *enterprise.LicenseService
	profile        *config.Profile
}

// NewAuthService creates a new AuthService.
func NewAuthService(store *store.Store, secret string, licenseService *enterprise.LicenseService, profile *config.Profile) *AuthService {
	return &AuthService{
		store:          store,
		secret:         secret,
		licenseService: licenseService,
		profile:        profile,
	}
}

// GetAuthenticationInfo returns everything the login page renders: the sign-in
// restrictions and the identity providers it offers.
func (s *AuthService) GetAuthenticationInfo(
	ctx context.Context,
	req *v1pb.GetAuthenticationInfoRequest,
) (*v1pb.AuthenticationInfo, error) {
	workspaceID, err := s.resolveAuthenticationWorkspaceID(ctx, &req.Workspace)
	if err != nil {
		return nil, err
	}

	restriction, err := getAccountRestriction(ctx, s.store, s.licenseService, s.profile.SaaS, workspaceID)
	if err != nil {
		return nil, err
	}

	identityProviders, err := s.listLoginIdentityProviders(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	info := &v1pb.AuthenticationInfo{
		Restriction:       restriction,
		IdentityProviders: identityProviders,
	}
	if workspaceID != "" {
		info.Workspace = common.FormatWorkspace(workspaceID)
	}
	return info, nil
}

// resolveAuthenticationWorkspaceID resolves the workspace targeted by an
// authentication request and announces it to the audit interceptor. An explicit
// existing workspace is used regardless of account membership; self-hosted falls
// back to the singleton workspace when the request omits it.
func (s *AuthService) resolveAuthenticationWorkspaceID(ctx context.Context, workspaceName *string) (string, error) {
	workspaceID, err := parseOptionalWorkspace(workspaceName)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if workspaceID != "" {
		workspace, err := s.store.GetWorkspaceByID(ctx, workspaceID)
		if err != nil {
			return "", connect.Errorf(connect.CodeInternal, "failed to get workspace: %v", err).WithCause(err)
		}
		if workspace == nil {
			return "", connect.Errorf(connect.CodeInvalidArgument, "workspace %q not found", common.FormatWorkspace(workspaceID))
		}
	} else if !s.profile.SaaS {
		workspaceID, err = s.store.GetWorkspaceID(ctx)
		if err != nil {
			return "", connect.Errorf(connect.CodeInternal, "failed to get workspace: %v", err).WithCause(err)
		}
	}
	if workspaceID != "" {
		setAuditWorkspaceID(ctx, workspaceID)
	}
	return workspaceID, nil
}

// listLoginIdentityProviders returns global providers in SaaS mode and
// workspace providers in self-hosted deployments.
func (s *AuthService) listLoginIdentityProviders(ctx context.Context, workspaceID string) ([]*v1pb.LoginIdentityProvider, error) {
	find := &store.FindIdentityProviderMessage{}
	if !s.profile.SaaS {
		find.Workspace = &workspaceID
	}
	identityProviders, err := s.store.ListIdentityProviders(ctx, find)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list login identity providers: %v", err).WithCause(err)
	}

	var loginIdentityProviders []*v1pb.LoginIdentityProvider
	for _, identityProvider := range identityProviders {
		loginIdentityProviders = append(loginIdentityProviders, convertToLoginIdentityProvider(identityProvider))
	}
	return loginIdentityProviders, nil
}

// convertToLoginIdentityProvider publishes the fields a browser needs to start
// an SSO redirect and nothing else. This response is served without a
// credential, so fields are added here by hand, never copied from the config.
func convertToLoginIdentityProvider(identityProvider *store.IdentityProviderMessage) *v1pb.LoginIdentityProvider {
	provider := &v1pb.LoginIdentityProvider{
		Name:  common.IdentityProviderNamePrefix + identityProvider.ResourceID,
		Type:  v1pb.IdentityProviderType(identityProvider.Type),
		Title: identityProvider.Title,
	}

	if v := identityProvider.Config.GetOauth2Config(); v != nil {
		provider.AuthorizationRequest = &v1pb.AuthorizationRequest{
			Endpoint: v.AuthUrl,
			ClientId: v.ClientId,
			Scopes:   v.Scopes,
		}
	} else if v := identityProvider.Config.GetOidcConfig(); v != nil {
		provider.AuthorizationRequest = &v1pb.AuthorizationRequest{
			ClientId: v.ClientId,
			Scopes:   v.Scopes,
		}
		// The authorization endpoint is not stored; it comes from the issuer's
		// discovery document, which the plugin caches.
		openidConfiguration, err := oidc.GetOpenIDConfiguration(v.Issuer, v.SkipTlsVerify)
		if err != nil {
			slog.Warn("failed to fetch openid configuration", slog.String("issuer", v.Issuer), log.BBError(err))
		} else {
			provider.AuthorizationRequest.Endpoint = openidConfiguration.AuthorizationEndpoint
		}
	}
	return provider
}

// Login is the auth login method including SSO.
func (s *AuthService) Login(ctx context.Context, req *v1pb.LoginRequest) (*v1pb.LoginResponse, error) {
	info := serverCallInfo(ctx)
	request := req
	mfaSecondLogin := request.GetMfaTempToken() != ""
	// Resolve the audit workspace before authentication so failures for unknown
	// accounts can be recorded. SaaS requires an explicit workspace; self-hosted
	// falls back to the singleton workspace.
	if _, err := s.resolveAuthenticationWorkspaceID(ctx, request.Workspace); err != nil {
		return nil, err
	}

	// 1. Authenticate user (password, IDP, or MFA completion)
	loginUser, loginMethod, err := s.authenticateLogin(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := rejectWebLoginForNonEndUser(request.Web, loginUser.Type); err != nil {
		return nil, err
	}

	// 2. Reject deactivated users before any workspace provisioning.
	if loginUser.MemberDeleted {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user has been deactivated")
	}

	// 3. Resolve workspace early so all subsequent checks can use it.
	// Login is allow_without_credential, so workspace is NOT in the context from auth middleware.
	preferredWS, _ := parseOptionalWorkspace(request.Workspace)
	workspaceID, err := s.resolveWorkspaceForLogin(ctx, loginUser, preferredWS)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to resolve workspace: %v", err).WithCause(err)
	}
	// If the user has no workspace (e.g. left all workspaces), provision one.
	if workspaceID == "" {
		targetWorkspaceID, isMember, err := s.resolveWorkspaceIDByEmail(ctx, loginUser.Email, preferredWS)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to resolve target workspace: %v", err).WithCause(err)
		}
		workspaceID, err = s.provisionResolvedWorkspace(ctx, loginUser.Email, targetWorkspaceID, isMember)
		if err != nil {
			return nil, membershipWriteError(errors.Wrap(err, "failed to provision workspace"))
		}
	}
	setAuditWorkspaceID(ctx, workspaceID)

	// 4. Post-auth checks (deleted, domain, license). The fetched restriction
	// is reused by needResetPassword below to spare a duplicate settings read.
	restriction, err := s.validateLoginPermissions(ctx, loginUser, workspaceID, request)
	if err != nil {
		return nil, err
	}

	// 5. Check if MFA challenge needed (returns early with temp token)
	if resp, err := s.checkMFARequired(ctx, loginUser, workspaceID, mfaSecondLogin, loginMethod); err != nil {
		return nil, err
	} else if resp != nil {
		return resp, nil
	}

	// 6. Generate token (workspace already resolved)
	var sessionID string
	if request.Web {
		sessionID = uuid.NewString()
	}
	token, err := s.generateLoginToken(ctx, loginUser, workspaceID, sessionID, auth.AccessTokenDuration)
	if err != nil {
		return nil, err
	}

	// 7. Build response and finalize
	requireResetPassword := loginMethod.requiresPasswordReset() && s.needResetPassword(ctx, loginUser, workspaceID, restriction)
	return s.finalizeLogin(ctx, info, sessionID, loginUser, token, workspaceID, requireResetPassword)
}

func rejectWebLoginForNonEndUser(web bool, principalType storepb.PrincipalType) error {
	if web && principalType != storepb.PrincipalType_END_USER {
		return connect.NewError(connect.CodePermissionDenied, "only users can use web login")
	}
	return nil
}

func (s *AuthService) needResetPassword(ctx context.Context, user *store.UserMessage, workspaceID string, restriction *v1pb.Restriction) bool {
	// Reset password restriction only works for end user with email & password login.
	if user.Type != storepb.PrincipalType_END_USER {
		return false
	}

	// Don't need to reset password if password signin is not allowed.
	if restriction.DisallowPasswordSignin {
		return false
	}

	if user.Profile.LastLoginTime == nil {
		if !restriction.PasswordRestriction.GetRequireResetPasswordForFirstLogin() {
			return false
		}
		count, err := s.store.CountSeatOccupyingUsers(ctx, workspaceID)
		if err != nil {
			slog.Error("failed to count users in workspace IAM policy", log.BBError(err), slog.String("workspace", workspaceID))
			return false
		}
		// The 1st workspace admin login don't need to reset the password
		return count > 1
	}

	if restriction.PasswordRestriction.GetPasswordRotation() != nil {
		lastChangePasswordTime := user.CreatedAt
		if user.Profile.LastChangePasswordTime != nil {
			lastChangePasswordTime = user.Profile.LastChangePasswordTime.AsTime()
		}
		if lastChangePasswordTime.Add(restriction.PasswordRestriction.GetPasswordRotation().AsDuration()).Before(time.Now()) {
			return true
		}
	}

	return false
}

// Signup registers a new user account (self-service).
// Creates a principal and assigns a workspace:
// - If the user's email was pre-invited to a workspace, joins that workspace.
// - Otherwise, creates a new workspace with the user as admin.
func (s *AuthService) Signup(ctx context.Context, req *v1pb.SignupRequest) (*v1pb.LoginResponse, error) {
	info := serverCallInfo(ctx)
	request := req
	email := common.NormalizeEmail(request.Email)
	if email == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "email must be set")
	}
	if request.Title == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "title must be set")
	}
	if request.Password == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "password must be set")
	}
	if err := validateEndUserEmail(email); err != nil {
		return nil, err
	}

	// Whether signup is allowed at all never depends on the address, so decide it
	// without reading anything the address selects. Otherwise a registered
	// account and a stranger reach the same denial by different amounts of work
	// and are told apart by latency: SaaS refuses every signup outright, and
	// self-hosted takes its restriction from the singleton workspace, while
	// resolving by email costs one query for a member and two for a stranger.
	if s.profile.SaaS {
		return nil, connect.NewError(connect.CodePermissionDenied, "sign up is disallowed for this workspace")
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to resolve workspace: %v", err).WithCause(err)
	}
	// Announce it on every exit path so denied signups still produce audit entries.
	setAuditWorkspaceID(ctx, workspaceID)

	restriction, err := getAccountRestriction(ctx, s.store, s.licenseService, s.profile.SaaS, workspaceID)
	if err != nil {
		return nil, err
	}
	if restriction.DisallowSignup {
		return nil, connect.NewError(connect.CodePermissionDenied, "sign up is disallowed for this workspace")
	}

	// Past the gates the address matters: resolve where it would land, read-only,
	// so a rejected signup leaves no orphan user or workspace behind.
	targetWorkspaceID, targetIsMember, err := s.resolveWorkspaceIDByEmail(ctx, email, "")
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to resolve target workspace: %v", err).WithCause(err)
	}
	// Existence is checked only once the workspace would accept a signup at all.
	// Answering AlreadyExists ahead of that gate makes a workspace that refuses
	// every signup — every SaaS workspace, since the override above always sets
	// DisallowSignup — an account-existence oracle for anonymous callers.
	//
	// It stays ahead of the password policy, though. Only DisallowSignup decides
	// whether existence may be disclosed here; past it, a workspace that accepts
	// signups answers AlreadyExists to any caller who submits a valid password
	// anyway, so ordering the policy first would hide nothing and would tell a
	// registered user to pick a better password when what they need is to log in.
	existingUser, err := s.store.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find user by email: %v", err).WithCause(err)
	}
	if existingUser != nil {
		return nil, connect.Errorf(connect.CodeAlreadyExists, "email %s is already registered", request.Email)
	}

	if err := validatePasswordWithRestriction(request.Password, convertToStorePasswordRestriction(restriction.PasswordRestriction)); err != nil {
		return nil, err
	}

	workspaceID, err = s.provisionResolvedWorkspace(ctx, email, targetWorkspaceID, targetIsMember)
	if err != nil {
		return nil, membershipWriteError(errors.Wrap(err, "failed to provision workspace"))
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to generate password hash: %v", err).WithCause(err)
	}

	// Step 2: Create the principal (global identity).
	user, err := s.store.CreateUser(ctx, &store.UserMessage{
		Email:        email,
		Name:         request.Title,
		PasswordHash: string(passwordHash),
		Profile:      &storepb.UserProfile{},
	})
	if err != nil {
		return nil, membershipWriteError(errors.Wrap(err, "failed to create user"))
	}

	// Step 3: Generate token and finalize login. Signup is always web-based —
	// finalizeLogin sets the tokens as HTTP-only cookies.
	sessionID := uuid.NewString()
	token, err := s.generateLoginToken(ctx, user, workspaceID, sessionID, auth.AccessTokenDuration)
	if err != nil {
		return nil, err
	}
	return s.finalizeLogin(ctx, info, sessionID, user, token, workspaceID, false)
}

// resolveWorkspaceIDByEmail determines which workspace a signing-up email would
// land in WITHOUT mutating anything. Used by signup/signup-via-code to look up the
// applicable workspace restriction before creating a user or provisioning workspaces, so
// a rejected signup doesn't leave orphan state behind. Returns empty for SaaS brand-new
// signup (no pre-invite, no workspace) — the caller should apply default restriction.
// resolveWorkspaceIDByEmail returns (workspaceID, isMember).
// isMember is true when the user already has an IAM binding in the returned workspace.
// When false, the returned workspaceID is the self-host singleton (user needs to be added).
// A non-empty preferredWorkspaceID wins when it is one of the email's own
// memberships — mirroring resolveWorkspaceForLogin for existing users — so a
// multi-invited email lands in the workspace the login flow named rather than
// the oldest invitation.
func (s *AuthService) resolveWorkspaceIDByEmail(ctx context.Context, email, preferredWorkspaceID string) (string, bool, error) {
	if preferredWorkspaceID != "" {
		preferredWS, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
			WorkspaceID:    &preferredWorkspaceID,
			Email:          email,
			IncludeAllUser: !s.profile.SaaS,
		})
		if err != nil {
			return "", false, errors.Wrapf(err, "failed to find workspace")
		}
		if preferredWS != nil {
			return preferredWS.ResourceID, true, nil
		}
	}
	existingWS, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
		Email:          email,
		IncludeAllUser: !s.profile.SaaS,
	})
	if err != nil {
		return "", false, errors.Wrapf(err, "failed to find workspaces")
	}
	if existingWS != nil {
		return existingWS.ResourceID, true, nil
	}
	if !s.profile.SaaS {
		singletonID, err := s.store.GetWorkspaceID(ctx)
		if err != nil {
			return "", false, errors.Wrapf(err, "failed to resolve singleton workspace")
		}
		return singletonID, false, nil
	}
	return "", false, nil
}

// provisionResolvedWorkspace assigns a workspace for a user who has none: the
// pre-invited workspace (or self-hosted singleton) resolved by the caller via
// resolveWorkspaceIDByEmail — callers that gate-check first reuse that same
// snapshot here — or a freshly created workspace with the user as admin.
// isMember indicates whether the user already has an IAM binding; for
// pre-invited users we must NOT patch IAM — PatchWorkspaceIamPolicy is a
// set-replacement that would downgrade an admin to member.

func (s *AuthService) provisionResolvedWorkspace(ctx context.Context, email, workspaceID string, isMember bool) (string, error) {
	if workspaceID != "" {
		if !s.profile.SaaS && !isMember {
			// Self-hosted, new user joining the singleton workspace — add as member.
			if _, err := s.store.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
				Workspace: workspaceID,
				Member:    common.FormatUserEmail(email),
				Roles:     []string{common.FormatRole(store.WorkspaceMemberRole)},
			}); err != nil {
				return "", errors.Wrapf(err, "failed to add user to workspace")
			}
		}
		return workspaceID, nil
	}

	return s.createSignupWorkspace(ctx, email, "Default workspace")
}

func (s *AuthService) createSignupWorkspace(ctx context.Context, email, title string) (string, error) {
	wsID, err := common.RandomString(16)
	if err != nil {
		return "", errors.Wrap(err, "failed to generate workspace ID")
	}
	ws, err := s.store.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID:         wsID,
		Payload:            &storepb.WorkspacePayload{Title: title},
		AdditionalSettings: s.getAdditionalWorkspaceSettings(),
	}, email)
	if err != nil {
		return "", errors.Wrapf(err, "failed to create workspace")
	}

	return ws.ResourceID, nil
}

// Logout is the auth logout method.
func (s *AuthService) Logout(ctx context.Context, _ *v1pb.LogoutRequest) (*emptypb.Empty, error) {
	info := serverCallInfo(ctx)
	// Clearing the cookies of a session that is still alive would look like a logout.
	if err := s.endWebSession(ctx, info); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to log out: %v", err).WithCause(err)
	}
	s.clearSessionCookies(ctx, info, common.GetWorkspaceIDFromContext(ctx))
	return &emptypb.Empty{}, nil
}

// endWebSession ends the browser session a request belongs to. The access token names
// the session even when another tab has just replaced the refresh token. Access tokens
// issued before the upgrade name none, so the refresh token counts too.
func (s *AuthService) endWebSession(ctx context.Context, info *connect.CallInfo) error {
	var sessionID string
	if accessToken, err := auth.GetTokenFromHeaders(info.RequestHeader()); err == nil {
		if claims, err := auth.ExtractClaimsFromExpiredToken(accessToken, s.secret); err == nil {
			sessionID = claims.SessionID
		}
	}
	refreshToken := auth.GetRefreshTokenFromCookie(info.RequestHeader())
	return s.store.DeleteWebSession(ctx, sessionID, auth.HashToken(refreshToken))
}

func (s *AuthService) clearSessionCookies(ctx context.Context, info *connect.CallInfo, workspaceID string) {
	origin := info.RequestHeader().Get("Origin")
	respHeaders := info.ResponseHeader()
	respHeaders.Add(setCookieHeader, auth.GetTokenCookie(ctx, s.store, s.licenseService, s.profile.SaaS, workspaceID, origin, "").String())
	respHeaders.Add(setCookieHeader, auth.GetRefreshTokenCookie(origin, "", 0).String())
}

// getWebSession returns the session of a presented refresh token.
func (s *AuthService) getWebSession(ctx context.Context, refreshToken string) (*store.WebRefreshTokenMessage, error) {
	session, err := s.store.GetWebRefreshToken(ctx, auth.HashToken(refreshToken))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get refresh token: %v", err).WithCause(err)
	}
	if session == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "invalid or expired refresh token")
	}
	return session, nil
}

// Refresh exchanges a refresh token for new access and refresh tokens.
func (s *AuthService) Refresh(ctx context.Context, _ *v1pb.RefreshRequest) (*v1pb.RefreshResponse, error) {
	info := serverCallInfo(ctx)
	refreshToken := auth.GetRefreshTokenFromCookie(info.RequestHeader())
	if refreshToken == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "refresh token not found")
	}

	// Keep the session retryable on policy read failure, not on invalid credentials.
	session, err := s.getWebSession(ctx, refreshToken)
	if err != nil {
		return nil, err
	}
	reject := func(cause error) error {
		if err := s.store.DeleteWebSession(ctx, session.SessionID, session.TokenHash); err != nil {
			slog.Error("failed to end the session", log.BBError(err))
		}
		return connect.NewError(connect.CodeUnauthenticated, cause.Error()).WithCause(cause)
	}

	user, err := s.store.GetUserByEmail(ctx, session.UserEmail)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get user: %v", err).WithCause(err)
	}
	if user == nil || user.MemberDeleted {
		return nil, reject(errors.New("user not found"))
	}

	// The expired JWT still binds the refresh to a user and workspace.
	accessTokenStr, err := auth.GetTokenFromHeaders(info.RequestHeader())
	if err != nil {
		return nil, reject(errors.Wrap(err, "invalid access token header"))
	}
	if accessTokenStr == "" {
		return nil, reject(errors.New("access token cookie required for refresh"))
	}
	tokenClaims, err := auth.ExtractClaimsFromExpiredToken(accessTokenStr, s.secret)
	if err != nil || tokenClaims.WorkspaceID == "" {
		return nil, reject(errors.New("failed to extract workspace from access token"))
	}
	// Access tokens issued before the upgrade name no session.
	if tokenClaims.Subject != session.UserEmail || (tokenClaims.SessionID != "" && tokenClaims.SessionID != session.SessionID) {
		return nil, reject(errors.New("access token does not match refresh token"))
	}
	workspaceID := tokenClaims.WorkspaceID
	active, err := s.store.WebSessionActive(ctx, session.SessionID, workspaceID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check the session: %v", err).WithCause(err)
	}
	if !active {
		return nil, reject(errors.New("session has ended"))
	}

	// Verify the user is still a member of the workspace.
	ws, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
		WorkspaceID:    &workspaceID,
		Email:          user.Email,
		IncludeAllUser: !s.profile.SaaS,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to verify workspace membership: %v", err).WithCause(err)
	}
	if ws == nil {
		return nil, reject(errors.Errorf("user %q is no longer a member of workspace %q", user.Email, workspaceID))
	}

	accessToken, err := auth.GenerateAccessToken(user.Email, workspaceID, session.SessionID, s.secret, auth.AccessTokenDuration)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to generate access token: %v", err).WithCause(err)
	}
	if err := s.renewWebSession(ctx, info, session, workspaceID, accessToken); err != nil {
		return nil, err
	}
	return &v1pb.RefreshResponse{}, nil
}

// ReportActivity restarts the inactivity timeout of the browser session a request belongs
// to. Authentication has already refused a session that is idle.
func (s *AuthService) ReportActivity(ctx context.Context, _ *v1pb.ReportActivityRequest) (*emptypb.Empty, error) {
	_, sessionID, err := auth.RequestSession(serverCallInfo(ctx).RequestHeader(), s.secret)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err.Error()).WithCause(err)
	}
	if err := s.store.RecordWebSessionActivity(ctx, sessionID, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

// renewWebSession replaces the session's refresh token and sets both cookies. The
// session keeps its ID and its end.
func (s *AuthService) renewWebSession(ctx context.Context, info *connect.CallInfo, session *store.WebRefreshTokenMessage, workspaceID, accessToken string) error {
	newRefreshToken, err := auth.GenerateOpaqueToken()
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to generate refresh token: %v", err).WithCause(err)
	}
	renewed, err := s.store.ReplaceWebRefreshToken(ctx, session.TokenHash, auth.HashToken(newRefreshToken))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to renew the session: %v", err).WithCause(err)
	}
	if !renewed {
		return connect.NewError(connect.CodeUnauthenticated, "invalid or expired refresh token")
	}
	setSessionCookies(ctx, s.store, s.licenseService, s.profile, info, workspaceID, accessToken, newRefreshToken, session.ExpiresAt)
	return nil
}

func (s *AuthService) getAndVerifyUser(ctx context.Context, request *v1pb.LoginRequest) (*store.UserMessage, error) {
	email := common.NormalizeEmail(request.Email)
	// An invalid-syntax email can never be an account; reject it before the
	// claim with the same error a wrong password gets.
	if !common.IsValidEmail(email) {
		return nil, invalidCredentialsError
	}
	// Claim an attempt slot before the credential is checked; unknown emails
	// lock at the same attempt with the same error (no existence oracle).
	// A successful login holds its slot only until the clear below, so more
	// than loginAttemptMax concurrent correct logins for one identity can see
	// transient refusals — accepted; they end when the first clear lands.
	if err := s.claimLoginAttempt(ctx, email, storepb.LoginAttemptKind_PASSWORD); err != nil {
		return nil, err
	}

	// GetAccountByEmail is cross-workspace, which is correct for login.
	// Email is globally unique (PK). The token gets workspace from account.Workspace (SA/WI)
	// or from the default workspace (END_USER).
	account, err := s.store.GetAccountByEmail(ctx, email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get user by email %q: %v", email, err).WithCause(err)
	}
	if account == nil {
		return nil, invalidCredentialsError
	}

	// Compare the stored hashed password, with the hashed version of the password that was received.
	if err := bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(request.Password)); err != nil {
		// If the two passwords don't match, return a 401 status.
		return nil, invalidCredentialsError
	}

	s.clearLoginAttempt(ctx, email, storepb.LoginAttemptKind_PASSWORD)
	return account.AsUser(), nil
}

func challengeMFACode(user *store.UserMessage, mfaCode string) error {
	if !totp.Validate(mfaCode, user.MFAConfig.OtpSecret) {
		return connect.NewError(connect.CodeUnauthenticated, errMsgInvalidMFACode)
	}
	return nil
}

func (s *AuthService) challengeRecoveryCode(ctx context.Context, user *store.UserMessage, recoveryCode string) error {
	for i, code := range user.MFAConfig.RecoveryCodes {
		if subtle.ConstantTimeCompare([]byte(code), []byte(recoveryCode)) == 1 {
			// If the recovery code is valid, delete it from the user's recovery code list.
			user.MFAConfig.RecoveryCodes = slices.Delete(user.MFAConfig.RecoveryCodes, i, i+1)
			_, err := s.store.UpdateUser(ctx, user, &store.UpdateUserMessage{
				MFAConfig: &storepb.MFAConfig{
					OtpSecret:     user.MFAConfig.OtpSecret,
					RecoveryCodes: user.MFAConfig.RecoveryCodes,
				},
			})
			if err != nil {
				return connect.Errorf(connect.CodeInternal, "failed to update user: %v", err).WithCause(err)
			}
			return nil
		}
	}
	return connect.NewError(connect.CodeUnauthenticated, errMsgInvalidRecoveryCode)
}

// authenticateLogin handles all authentication paths: password, IDP, or MFA completion.
func (s *AuthService) authenticateLogin(ctx context.Context, request *v1pb.LoginRequest) (*store.UserMessage, loginAuthMethod, error) {
	mfaSecondLogin := request.GetMfaTempToken() != ""

	if mfaSecondLogin {
		return s.completeMFALogin(ctx, request)
	}

	loginMethod := loginAuthMethodFromRequest(request)
	if loginMethod == loginAuthMethodIDP {
		user, err := s.getOrCreateUserWithIDP(ctx, request)
		return user, loginAuthMethodIDP, err
	}

	if loginMethod == loginAuthMethodEmailCode {
		user, err := s.authenticateEmailCodeLogin(ctx, request)
		return user, loginAuthMethodEmailCode, err
	}

	user, err := s.getAndVerifyUser(ctx, request)
	return user, loginAuthMethodPassword, err
}

// completeMFALogin validates MFA temp token and verifies OTP or recovery code.
func (s *AuthService) completeMFALogin(ctx context.Context, request *v1pb.LoginRequest) (*store.UserMessage, loginAuthMethod, error) {
	userEmail, loginMethod, err := loginAuthMethodFromMFATempToken(*request.MfaTempToken, s.secret)
	if err != nil {
		return nil, loginAuthMethodPassword, err
	}
	// A request carrying no code at all is not a guess: nothing is compared,
	// so nothing may consume an attempt slot.
	if request.OtpCode == nil && request.RecoveryCode == nil {
		return nil, loginAuthMethodPassword, connect.NewError(connect.CodeUnauthenticated, "OTP or recovery code is required for MFA")
	}
	// Claim an MFA slot for the email inside the signed temp token: slots are
	// per identity, so a fresh temp token does not buy fresh guesses.
	if err := s.claimLoginAttempt(ctx, userEmail, storepb.LoginAttemptKind_MFA); err != nil {
		return nil, loginAuthMethodPassword, err
	}
	user, err := s.store.GetUserByEmail(ctx, userEmail)
	if err != nil {
		return nil, loginAuthMethodPassword, connect.Errorf(connect.CodeInternal, "failed to find user: %v", err).WithCause(err)
	}
	if user == nil {
		return nil, loginAuthMethodPassword, invalidCredentialsError
	}

	if err := s.challengeMFAAndClear(ctx, user, userEmail, request.OtpCode, request.RecoveryCode); err != nil {
		return nil, loginAuthMethodPassword, err
	}
	return user, loginMethod, nil
}

// validateLoginPermissions checks if the user is allowed to login. It returns
// the account restriction it fetched (nil when the checks were skipped) so the
// caller can reuse it.
func (s *AuthService) validateLoginPermissions(ctx context.Context, user *store.UserMessage, workspaceID string, request *v1pb.LoginRequest) (*v1pb.Restriction, error) {
	if user.MemberDeleted {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user has been deactivated by administrators")
	}

	// Login restrictions only apply to end users.
	if user.Type != storepb.PrincipalType_END_USER {
		return nil, nil
	}

	restriction, err := getAccountRestriction(
		ctx,
		s.store,
		s.licenseService,
		s.profile.SaaS,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	// The first step validated the sign-in method, but password reset checks
	// still need a verified policy before issuing a session.
	if request.GetMfaTempToken() != "" {
		return restriction, nil
	}
	if request.GetIdpName() == "" {
		if request.Password != "" && restriction.DisallowPasswordSignin {
			return nil, connect.NewError(connect.CodePermissionDenied, "password signin is disallowed")
		}
		if request.EmailCode != nil && *request.EmailCode != "" && !restriction.AllowEmailCodeSignin {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "email code login is not enabled for this workspace")
		}
	}

	// Check domain restriction
	if err := validateEmailWithDomains(ctx, s.licenseService, s.store, workspaceID, user.Email, false); err != nil {
		return nil, err
	}
	return restriction, nil
}

// checkMFARequired checks if MFA is required and returns a response with temp token if so.
// Returns (nil, nil) if MFA is not required or already completed.
func (s *AuthService) checkMFARequired(ctx context.Context, user *store.UserMessage, workspaceID string, mfaSecondLogin bool, loginMethod loginAuthMethod) (*v1pb.LoginResponse, error) {
	if mfaSecondLogin {
		return nil, nil
	}

	if user.MFAConfig.GetOtpSecret() == "" {
		return nil, nil
	}
	policy, err := s.licenseService.FeaturePolicy(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
	}
	if !policy.HasFeature(v1pb.PlanFeature_FEATURE_TWO_FA) {
		return nil, nil
	}

	mfaTempToken, err := auth.GenerateMFATempTokenWithLoginMethod(user.Email, string(loginMethod), s.secret, mfaTempTokenDuration)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "failed to generate MFA temp token")
	}

	return &v1pb.LoginResponse{
		MfaTempToken: &mfaTempToken,
	}, nil
}

// generateLoginToken generates an access token for a principal that can log in.
func (s *AuthService) generateLoginToken(ctx context.Context, user *store.UserMessage, workspaceID, sessionID string, lifetime time.Duration) (string, error) {
	switch user.Type {
	case storepb.PrincipalType_END_USER:
		// The plan decides how long the new session lasts. GetRefreshTokenDuration
		// falls back to the default when it cannot read the plan, which could
		// outlast the configured length, so refuse the login instead.
		if _, policyErr := s.licenseService.FeaturePolicy(ctx, workspaceID); policyErr != nil {
			return "", connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
		}
	case storepb.PrincipalType_SERVICE_ACCOUNT:
	default:
		return "", connect.Errorf(connect.CodeUnauthenticated, "user type %s cannot login", user.Type)
	}
	token, err := auth.GenerateAccessToken(user.Email, workspaceID, sessionID, s.secret, lifetime)
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to generate access token: %v", err).WithCause(err)
	}
	return token, nil
}

// resolveWorkspaceForLogin determines the workspace for a login token.
// For SA/WI: looks up the account record to get workspace.
// For END_USER: resolution order:
//  1. preferredWorkspaceID (from the login request's ?workspace= hint, e.g. invite links)
//  2. Last login workspace (from user profile)
//  3. First workspace from IAM membership
//
// Each candidate is validated for membership before use.
func (s *AuthService) resolveWorkspaceForLogin(ctx context.Context, user *store.UserMessage, preferredWorkspaceID string) (string, error) {
	// Determine member name format based on user type.
	switch user.Type {
	case storepb.PrincipalType_SERVICE_ACCOUNT:
		// SA has workspace on its record — look it up directly.
		sa, err := s.store.GetServiceAccountByEmail(ctx, user.Email)
		if err != nil {
			return "", errors.Wrap(err, "failed to get service account")
		}
		if sa != nil {
			return sa.Workspace, nil
		}
		return "", errors.Errorf("service account %q not found", user.Email)
	case storepb.PrincipalType_END_USER:
		includeAllUser := !s.profile.SaaS

		// Prefer the workspace from the login request hint (e.g. invite link).
		if preferredWorkspaceID != "" {
			ws, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
				WorkspaceID:    &preferredWorkspaceID,
				Email:          user.Email,
				IncludeAllUser: includeAllUser,
			})
			if err != nil {
				return "", errors.Wrap(err, "failed to find workspace")
			}
			if ws != nil {
				return ws.ResourceID, nil
			}
			// Not a member of preferred workspace — fall through.
		}

		// Prefer the last login workspace if it's still valid.
		if lastWS := user.Profile.GetLastLoginWorkspace(); lastWS != "" {
			ws, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
				WorkspaceID:    &lastWS,
				Email:          user.Email,
				IncludeAllUser: includeAllUser,
			})
			if err != nil {
				return "", errors.Wrap(err, "failed to find workspace")
			}
			if ws != nil {
				return ws.ResourceID, nil
			}
			// Last login workspace no longer valid — fall through to default.
		}

		// Use the first workspace the user is a member of.
		ws, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
			Email:          user.Email,
			IncludeAllUser: includeAllUser,
		})
		if err != nil {
			return "", errors.Wrap(err, "failed to find workspace")
		}
		if ws == nil {
			return "", nil
		}
		return ws.ResourceID, nil
	default:
		return "", errors.Errorf("unsupported user type %s for login", user.Type)
	}
}

// SwitchWorkspace switches the current user's active workspace and issues new tokens.
func (s *AuthService) SwitchWorkspace(ctx context.Context, req *v1pb.SwitchWorkspaceRequest) (*v1pb.LoginResponse, error) {
	info := serverCallInfo(ctx)
	request := req
	if request.Workspace == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "workspace is required")
	}

	workspaceID, err := common.GetWorkspaceID(request.Workspace)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid workspace name: %v", err).WithCause(err)
	}

	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user not found")
	}
	if user.Type != storepb.PrincipalType_END_USER {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only end users can switch workspaces")
	}

	if err := s.rejectMCPOriginatedTokenMint(ctx, info.RequestHeader(), "switch workspaces"); err != nil {
		return nil, err
	}

	// Verify the user is a member of the target workspace.
	ws, err := s.store.FindWorkspace(ctx, &store.FindWorkspaceMessage{
		WorkspaceID:    &workspaceID,
		Email:          user.Email,
		IncludeAllUser: !s.profile.SaaS,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find workspace: %v", err).WithCause(err)
	}
	if ws == nil {
		return nil, permissionDeniedError(ctx, errors.Errorf("not a member of workspace %q", workspaceID))
	}

	// Validate the target workspace's sign-in policies.
	if user.MemberDeleted {
		return nil, connect.NewError(connect.CodeUnauthenticated, "user has been deactivated")
	}
	if err := validateEmailWithDomains(ctx, s.licenseService, s.store, workspaceID, user.Email, false); err != nil {
		return nil, err
	}

	// Check MFA requirement for the target workspace.
	mfaSecondStep := request.GetMfaTempToken() != ""
	if mfaSecondStep {
		// Verify the MFA temp token, then claim from the same per-identity
		// bucket the login MFA step draws from.
		mfaEmail, err := auth.GetUserEmailFromMFATempToken(*request.MfaTempToken, s.secret)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, "invalid MFA temp token")
		}
		if mfaEmail != user.Email {
			return nil, connect.NewError(connect.CodeUnauthenticated, "MFA token does not match user")
		}
		// An argument error is not a guess — refuse it before the claim.
		if request.OtpCode == nil && request.RecoveryCode == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "OTP or recovery code required")
		}
		if err := s.claimLoginAttempt(ctx, mfaEmail, storepb.LoginAttemptKind_MFA); err != nil {
			return nil, err
		}
		if err := s.challengeMFAAndClear(ctx, user, mfaEmail, request.OtpCode, request.RecoveryCode); err != nil {
			return nil, err
		}
	} else {
		// First step: check if MFA is required for the target workspace.
		if resp, err := s.checkMFARequired(ctx, user, workspaceID, false, loginAuthMethodPassword); err != nil {
			return nil, err
		} else if resp != nil {
			return resp, nil
		}
	}

	return s.switchWorkspaceInternal(ctx, user, workspaceID, request.Web, info)
}

// rejectMCPOriginatedTokenMint refuses a request that originated from an MCP
// session. Every path into switchWorkspaceInternal hands the
// caller a plain bb.user.access token in the response body when there is no
// refresh cookie — and an MCP session never has one. That token is not
// audience-bound to the MCP resource, survives revocation of the OAuth grant,
// and ignores the workspace MCP kill switch, so an MCP session must not be
// able to obtain one, for its own workspace or any other. An MCP session is
// also bound to a specific workspace via the grant.
//
// It recognizes MCP origin two independent ways. The AuthContext is the
// structural one: the internal interceptor stamps the delegated grant on every
// request arriving on the internal MCP transport, and presence alone marks the
// request (see common.DelegatedGrant), so this holds even for a caller that
// forwards no headers. The bearer check then covers the public chain, where
// the AuthContext carries no grant.
//
// The bearer half asks auth rather than reading an audience itself. Audience
// stopped being the recognizer: the delegated credential is signed with a
// derived key, so its claims do not verify under the raw secret at all
// (TestSwitchWorkspaceMCPRecognition pins that), and since P1a PR 3 an
// external MCP token's audience is a per-deployment resource URI that cannot
// be matched by value, leaving token_use to identify it. auth.IsMCPOriginatedToken
// holds both recognizers.
//
// Callers must run this BEFORE any mutation — leaving or deleting a workspace
// and only then refusing the token would strand the caller.
func (s *AuthService) rejectMCPOriginatedTokenMint(ctx context.Context, reqHeaders *connect.Header, action string) error {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	mcpOriginated := ok && authCtx.DelegatedGrant != nil
	if !mcpOriginated {
		accessTokenStr, _ := auth.GetTokenFromHeaders(reqHeaders)
		mcpOriginated = auth.IsMCPOriginatedToken(accessTokenStr, s.secret)
	}
	if mcpOriginated {
		return connect.Errorf(connect.CodePermissionDenied, "MCP sessions cannot %s", action)
	}
	return nil
}

// switchWorkspaceInternal generates new tokens for the target workspace and
// returns a LoginResponse with cookies set. Used by SwitchWorkspace,
// LeaveWorkspace, and DeleteWorkspace.
func (s *AuthService) switchWorkspaceInternal(ctx context.Context, user *store.UserMessage, workspaceID string, web bool, info *connect.CallInfo) (*v1pb.LoginResponse, error) {
	// Each caller already refuses MCP-originated requests up front, where the
	// refusal still precedes that caller's mutations. Repeating it at the mint
	// costs nothing and makes the boundary structural: a future caller that
	// forgets cannot reopen the escape. This function acquired two unguarded
	// callers once already.
	if err := s.rejectMCPOriginatedTokenMint(ctx, info.RequestHeader(), "obtain a workspace token"); err != nil {
		return nil, err
	}

	var sessionID string
	var session *store.WebRefreshTokenMessage
	lifetime := auth.AccessTokenDuration
	if web {
		refreshToken := auth.GetRefreshTokenFromCookie(info.RequestHeader())
		if refreshToken == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "refresh token cookie required for web workspace switch")
		}
		var err error
		session, err = s.getWebSession(ctx, refreshToken)
		if err != nil {
			return nil, err
		}
		if session.UserEmail != user.Email {
			return nil, connect.NewError(connect.CodeUnauthenticated, "refresh token does not belong to current user")
		}
		sessionID = session.SessionID
	} else {
		// Without a refresh token, the new access token must not outlive the presented
		// one or leave its session, or a stolen token could outlast both.
		var expiry time.Time
		var err error
		expiry, sessionID, err = auth.RequestSession(info.RequestHeader(), s.secret)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err.Error()).WithCause(err)
		}
		lifetime = time.Until(expiry)
	}
	token, err := s.generateLoginToken(ctx, user, workspaceID, sessionID, lifetime)
	if err != nil {
		return nil, err
	}

	// Update last login workspace.
	if _, err := s.store.UpdateUser(ctx, user, &store.UpdateUserMessage{
		Profile: &storepb.UserProfile{
			LastLoginTime:          user.Profile.GetLastLoginTime(),
			LastChangePasswordTime: user.Profile.GetLastChangePasswordTime(),
			Source:                 user.Profile.GetSource(),
			LastLoginWorkspace:     workspaceID,
		},
	}); err != nil {
		slog.Error("failed to update user profile", log.BBError(err))
	}

	response := &v1pb.LoginResponse{}
	resp := response

	if web {
		if err := s.renewWebSession(ctx, info, session, workspaceID, token); err != nil {
			return nil, err
		}
	} else {
		response.Token = token
	}

	v1User, err := convertToUser(ctx, s.store, user)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert user: %v", err).WithCause(err)
	}
	v1User.Workspace = common.FormatWorkspace(workspaceID)
	response.User = v1User

	return resp, nil
}

// finalizeLogin builds the response, sets cookies if needed, and updates the
// user profile. Shared by Login and Signup. sessionID is the browser session to
// create, empty for a client that takes the token in the response body.
func (s *AuthService) finalizeLogin(ctx context.Context, info *connect.CallInfo, sessionID string, user *store.UserMessage, token string, workspaceID string, requireResetPassword bool) (*v1pb.LoginResponse, error) {
	response := &v1pb.LoginResponse{
		RequireResetPassword: requireResetPassword,
	}
	resp := response

	if sessionID != "" {
		// A fresh session: the refresh token gets the full refresh duration.
		d := auth.GetRefreshTokenDuration(ctx, s.store, s.licenseService, s.profile.SaaS, workspaceID)
		if err := s.createWebSession(ctx, info, sessionID, user.Email, workspaceID, token, time.Now().Add(d)); err != nil {
			return nil, err
		}
	} else {
		// For non-web clients (CLI, API), return the token in the response body.
		response.Token = token
	}

	if user.Type == storepb.PrincipalType_END_USER {
		if _, err := s.store.UpdateUser(ctx, user, &store.UpdateUserMessage{
			Profile: &storepb.UserProfile{
				LastLoginTime:          timestamppb.Now(),
				LastChangePasswordTime: user.Profile.GetLastChangePasswordTime(),
				Source:                 user.Profile.GetSource(),
				LastLoginWorkspace:     workspaceID,
			},
		}); err != nil {
			slog.Error("failed to update user profile", log.BBError(err), slog.String("user", user.Email))
		}

		v1User, err := convertToUser(ctx, s.store, user)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to convert user: %v", err).WithCause(err)
		}
		v1User.Workspace = common.FormatWorkspace(workspaceID)
		response.User = v1User
	}

	return resp, nil
}

// createWebSession stores a browser session that ends at expiresAt and sets both cookies.
func (s *AuthService) createWebSession(ctx context.Context, info *connect.CallInfo, sessionID, userEmail, workspaceID, accessToken string, expiresAt time.Time) error {
	refreshToken, err := auth.GenerateOpaqueToken()
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to generate refresh token: %v", err).WithCause(err)
	}
	if err := s.store.CreateWebRefreshToken(ctx, &store.WebRefreshTokenMessage{
		SessionID: sessionID,
		TokenHash: auth.HashToken(refreshToken),
		UserEmail: userEmail,
		ExpiresAt: expiresAt,
	}); err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to create refresh token: %v", err).WithCause(err)
	}
	setSessionCookies(ctx, s.store, s.licenseService, s.profile, info, workspaceID, accessToken, refreshToken, expiresAt)
	return nil
}

// setSessionCookies sets both HTTP-only session cookies. The refresh cookie lives until
// expiresAt (its max age truncates to whole seconds).
func setSessionCookies(ctx context.Context, stores *store.Store, licenseService *enterprise.LicenseService, profile *config.Profile, info *connect.CallInfo, workspaceID, accessToken, refreshToken string, expiresAt time.Time) {
	origin := info.RequestHeader().Get("Origin")
	respHeader := info.ResponseHeader()
	respHeader.Add(setCookieHeader, auth.GetTokenCookie(ctx, stores, licenseService, profile.SaaS, workspaceID, origin, accessToken).String())
	respHeader.Add(setCookieHeader, auth.GetRefreshTokenCookie(origin, refreshToken, time.Until(expiresAt)).String())
}

// ExchangeToken exchanges an external OIDC token for a Bytebase access token.
// Used by CI/CD pipelines with Workload Identity Federation.
func (s *AuthService) ExchangeToken(ctx context.Context, req *v1pb.ExchangeTokenRequest) (*v1pb.ExchangeTokenResponse, error) {
	request := req

	if request.Token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "token is required")
	}
	if request.Email == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "email is required")
	}

	if err := validateWorkloadIdentityEmail(request.Email); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			invalidAccountEmailError("workload identity", request.Email, err).Error())
	}

	// Find workload identity by email (cross-workspace lookup since this is unauthenticated).
	wi, err := s.store.GetWorkloadIdentityByEmail(ctx, request.Email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find workload identity: %v", err).WithCause(err)
	}
	if wi == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "workload identity %q not found", request.Email)
	}
	// Announce the workspace as soon as we know it (from the WI record) so
	// that a deactivated-WI attempt — which compliance wants to see — still
	// lands in the audit log.
	setAuditWorkspaceID(ctx, wi.Workspace)
	if wi.MemberDeleted {
		return nil, connect.NewError(connect.CodeUnauthenticated,
			"workload identity has been deactivated")
	}

	// Get workload identity config
	wicConfig := wi.Config
	if wicConfig == nil {
		return nil, connect.NewError(connect.CodeInternal,
			"workload identity config not found")
	}

	// Validate OIDC token
	claims, err := wif.ValidateToken(ctx, request.Token, wicConfig)
	if err != nil {
		return nil, connect.Errorf(connect.CodeUnauthenticated,
			"token validation failed: %v", err).WithCause(err)
	}

	// Generate Bytebase API token using workspace from the WI record.
	federated := common.FederatedIdentity{Issuer: claims.Issuer, Subject: claims.Subject}
	token, err := auth.GenerateWorkloadIdentityToken(wi.Email, wi.Workspace, federated, s.secret)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal,
			"failed to generate access token: %v", err).WithCause(err)
	}
	// The exchange itself carries no Bytebase token, so its audit row takes the
	// federated identity from here.
	if authContext, ok := common.GetAuthContextFromContext(ctx); ok {
		authContext.FederatedIdentity = &federated
	}

	return &v1pb.ExchangeTokenResponse{
		AccessToken: token,
	}, nil
}

func getAccountRestriction(
	ctx context.Context,
	stores *store.Store,
	licenseService *enterprise.LicenseService,
	saas bool,
	workspaceID string,
) (*v1pb.Restriction, error) {
	defaultPasswordRestriction := &v1pb.WorkspaceProfileSetting_PasswordRestriction{
		MinLength: 8,
	}
	restriction := &v1pb.Restriction{
		DisallowSignup:         false,
		DisallowPasswordSignin: false,
		AllowEmailCodeSignin:   false,
		PasswordResetEnabled:   false,
		PasswordRestriction:    defaultPasswordRestriction,
	}

	emailSetting, err := resolvePreLoginEmailSetting(ctx, stores, workspaceID)
	if err != nil {
		return nil, err
	}

	if workspaceID != "" {
		setting, err := stores.GetWorkspaceProfileSetting(ctx, workspaceID)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to find profile setting for workspace %v: %v", workspaceID, err).WithCause(err)
		}

		restriction = &v1pb.Restriction{
			PasswordRestriction:    convertToV1PasswordRestriction(setting.GetPasswordRestriction()),
			DisallowSignup:         setting.DisallowSignup,
			DisallowPasswordSignin: setting.DisallowPasswordSignin,
			AllowEmailCodeSignin:   setting.AllowEmailCodeSignin,
		}

		policy, err := licenseService.FeaturePolicy(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
		}
		if !policy.HasFeature(v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP) {
			restriction.DisallowSignup = false
		}
		if !policy.HasFeature(v1pb.PlanFeature_FEATURE_DISALLOW_PASSWORD_SIGNIN) {
			restriction.DisallowPasswordSignin = false
		}
		if !policy.HasFeature(v1pb.PlanFeature_FEATURE_PASSWORD_RESTRICTIONS) {
			restriction.PasswordRestriction = defaultPasswordRestriction
		}
	}

	// Override for SaaS
	if saas {
		restriction.DisallowSignup = true
		restriction.DisallowPasswordSignin = true
		restriction.AllowEmailCodeSignin = true
		restriction.PasswordRestriction = defaultPasswordRestriction
	}

	if !restriction.DisallowPasswordSignin {
		restriction.PasswordResetEnabled = emailSetting != nil
	}
	if emailSetting == nil {
		restriction.AllowEmailCodeSignin = false
	}

	return restriction, nil
}

// parseOptionalWorkspace extracts the workspace ID from an optional "workspaces/{id}"
// resource name. Returns empty when the caller has no workspace context yet
// (SaaS brand-new signup flow).
func parseOptionalWorkspace(name *string) (string, error) {
	if name == nil || *name == "" {
		return "", nil
	}
	return common.GetWorkspaceID(*name)
}

// getAdditionalWorkspaceSettings returns extra settings to inject during workspace creation.
// In SaaS mode with Gemini API key configured, injects AI settings.
func (*AuthService) getAdditionalWorkspaceSettings() []store.AdditionalSetting {
	var settings []store.AdditionalSetting
	if geminiAPIKey := os.Getenv("GEMINI_API_KEY"); geminiAPIKey != "" {
		settings = append(settings, store.AdditionalSetting{
			Name: storepb.SettingName_AI,
			Payload: &storepb.AISetting{
				Enabled:          true,
				Provider:         storepb.AISetting_GEMINI,
				ApiKey:           geminiAPIKey,
				Endpoint:         "https://generativelanguage.googleapis.com/v1beta",
				Model:            "gemini-3.7-flash",
				SqlReviewEnabled: true,
			},
		})
	}
	if raw := os.Getenv("EMAIL_CONFIG"); raw != "" { //nolint:nestif
		emailSetting := &storepb.EmailSetting{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(raw), emailSetting); err != nil {
			slog.Error("failed to parse EMAIL_CONFIG env var", log.BBError(err))
		} else if err := validateEmailSetting(emailSetting); err != nil {
			slog.Error("invalid EMAIL_CONFIG env var", log.BBError(err))
		} else {
			settings = append(settings, store.AdditionalSetting{
				Name:    storepb.SettingName_EMAIL,
				Payload: emailSetting,
			})
		}
	}
	return settings
}

package v1

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/bytebase/bytebase/backend/common/testcontainer"

	"connectrpc.com/connect/v2"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/runner/cleaner"
	"github.com/bytebase/bytebase/backend/store"
)

// The lockout rules of docs/design/login-attempt-lockout.md — every guessable
// credential claims a login_attempt slot for the identity under attack before
// the credential is checked, success deletes the row, and locked identities
// are refused with ResourceExhausted before any bcrypt, TOTP, or hash
// comparison — are pinned on a live server in backend/tests
// (TestLoginFailureLockout), and the claim itself in backend/store
// (TestLoginAttemptClaim). What stays here needs state no API can set up.

// TestEmailCodeLockoutClaims pins the claims around a pending code, which no
// API can plant without SMTP: the row outlives wrong guesses, a resend does
// not reset the counter, a matched code clears it and is single-use, and
// login and reset codes draw from one bucket per email. That the lockout
// precedes the code row at all is TestLoginFailureLockout in backend/tests.
func TestEmailCodeLockoutClaims(t *testing.T) {
	ctx := context.Background()
	stores := newAuthTestStore(t)
	service := &AuthService{store: stores, secret: "test-secret"}

	upsertCode := func(email string, purpose storepb.EmailVerificationCodePurpose, code string) {
		t.Helper()
		sent, err := stores.UpsertEmailVerificationCodeIfCooldownExpired(ctx, &store.EmailVerificationCodeMessage{
			Email:      email,
			Purpose:    purpose,
			CodeHash:   hashEmailCode(service.secret, code),
			ExpiresAt:  time.Now().Add(emailCodeExpiry),
			LastSentAt: time.Now(),
		}, 0)
		require.NoError(t, err)
		require.True(t, sent)
	}

	t.Run("resending a code does not reset the counter", func(t *testing.T) {
		const email = "resend@example.com"
		upsertCode(email, storepb.EmailVerificationCodePurpose_LOGIN, "111111")
		for range 4 {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		upsertCode(email, storepb.EmailVerificationCodePurpose_LOGIN, "222222")
		err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

		err = service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "222222")
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err),
			"the bound must survive code rotation: five wrong guesses lock the email even against a fresh valid code")
	})

	t.Run("wrong guesses do not delete the code row", func(t *testing.T) {
		const email = "cooldown@example.com"
		upsertCode(email, storepb.EmailVerificationCodePurpose_LOGIN, "111111")
		for range loginAttemptMax {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		row, err := stores.GetEmailVerificationCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN)
		require.NoError(t, err)
		require.NotNil(t, row, "the code row must live until it expires or is consumed")

		sent, err := stores.UpsertEmailVerificationCodeIfCooldownExpired(ctx, &store.EmailVerificationCodeMessage{
			Email:      email,
			Purpose:    storepb.EmailVerificationCodePurpose_LOGIN,
			CodeHash:   hashEmailCode(service.secret, "333333"),
			ExpiresAt:  time.Now().Add(emailCodeExpiry),
			LastSentAt: time.Now(),
		}, emailCodeResendCooldown)
		require.NoError(t, err)
		require.False(t, sent, "the resend cooldown must always have a row to evaluate — the exhaustion bypass is closed")
	})

	t.Run("a correct code within the limit clears the counter", func(t *testing.T) {
		const email = "matching@example.com"
		upsertCode(email, storepb.EmailVerificationCodePurpose_LOGIN, "111111")
		for range 4 {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		require.NoError(t, service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "111111"))

		row, err := stores.GetEmailVerificationCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN)
		require.NoError(t, err)
		require.Nil(t, row, "a matched code is single-use")

		for range loginAttemptMax {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		err = service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	})

	t.Run("login and reset codes share one bucket per email", func(t *testing.T) {
		const email = "shared@example.com"
		for range 3 {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		for range 2 {
			err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_PASSWORD_RESET, "000000")
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		}
		err := service.verifyEmailCode(ctx, email, storepb.EmailVerificationCodePurpose_LOGIN, "000000")
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err),
			"the attempt limit is per identity, across codes and purposes")
	})
}

func TestResetPasswordClearsPasswordLockout(t *testing.T) {
	ctx := context.Background()
	stores := newAuthTestStore(t)
	t.Setenv("EMAIL_CONFIG", "")
	service := &AuthService{store: stores, secret: "test-secret", profile: &config.Profile{}}

	const email = "reset@example.com"
	const oldPassword = "old-password-1024"
	const newPassword = "new-password-1024"
	createLockoutTestUser(ctx, t, stores, email, oldPassword)

	for range loginAttemptMax {
		_, err := service.getAndVerifyUser(ctx, &v1pb.LoginRequest{Email: email, Password: "wrong-password"})
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	}
	_, err := service.getAndVerifyUser(ctx, &v1pb.LoginRequest{Email: email, Password: oldPassword})
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	const resetCode = "123456"
	sent, err := stores.UpsertEmailVerificationCodeIfCooldownExpired(ctx, &store.EmailVerificationCodeMessage{
		Email:      email,
		Purpose:    storepb.EmailVerificationCodePurpose_PASSWORD_RESET,
		CodeHash:   hashEmailCode(service.secret, resetCode),
		ExpiresAt:  time.Now().Add(emailCodeExpiry),
		LastSentAt: time.Now(),
	}, 0)
	require.NoError(t, err)
	require.True(t, sent)

	_, err = service.ResetPassword(ctx, &v1pb.ResetPasswordRequest{
		Email:       email,
		Code:        resetCode,
		NewPassword: newPassword,
	})
	require.NoError(t, err)

	user, err := service.getAndVerifyUser(ctx, &v1pb.LoginRequest{Email: email, Password: newPassword})
	require.NoError(t, err, "a successful password reset must also clear the PASSWORD lock")
	require.Equal(t, email, user.Email)
}

// TestCredentialChangeClearsItsLockout pins rule 4 of the design's semantics:
// a changed credential forgets its own failed attempts, and nothing else does.
func TestCredentialChangeClearsItsLockout(t *testing.T) {
	const (
		workspaceID = "default"
		adminEmail  = "admin@example.com"
		userEmail   = "user@example.com"
		otherEmail  = "other@example.com"
		oldPassword = "Old-password-1024"
		newPassword = "New-password-1024"
		otpSecret   = "JBSWY3DPEHPK3PXP"
	)
	userName := common.FormatUserEmail(userEmail)
	password, mfa, emailCode := storepb.LoginAttemptKind_PASSWORD, storepb.LoginAttemptKind_MFA, storepb.LoginAttemptKind_EMAIL_CODE

	otpProof := func(t *testing.T) *v1pb.CredentialProof {
		code, err := totp.GenerateCode(otpSecret, time.Now())
		require.NoError(t, err)
		return &v1pb.CredentialProof{Proof: &v1pb.CredentialProof_OtpCode{OtpCode: code}}
	}

	for _, tc := range []struct {
		name     string
		caller   string
		noFactor bool
		// locked are the kinds locked beforehand. A kind the change must prove
		// cannot be among them.
		locked  []storepb.LoginAttemptKind
		change  func(ctx context.Context, t *testing.T, users *UserService) error
		wantErr connect.Code
		cleared []storepb.LoginAttemptKind
	}{
		{
			name:   "an admin sets a user's password",
			caller: adminEmail,
			locked: []storepb.LoginAttemptKind{password, mfa},
			change: func(ctx context.Context, _ *testing.T, users *UserService) error {
				_, err := users.UpdateUser(ctx, &v1pb.UpdateUserRequest{
					User:       &v1pb.User{Name: userName, Password: newPassword},
					UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
				})
				return err
			},
			cleared: []storepb.LoginAttemptKind{password},
		},
		{
			name:   "an admin edits something other than the password",
			caller: adminEmail,
			locked: []storepb.LoginAttemptKind{password, mfa},
			change: func(ctx context.Context, _ *testing.T, users *UserService) error {
				_, err := users.UpdateUser(ctx, &v1pb.UpdateUserRequest{
					User:       &v1pb.User{Name: userName, Title: "Renamed"},
					UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
				})
				return err
			},
		},
		{
			name:   "an admin's password change is refused",
			caller: adminEmail,
			locked: []storepb.LoginAttemptKind{password, mfa},
			change: func(ctx context.Context, _ *testing.T, users *UserService) error {
				_, err := users.UpdateUser(ctx, &v1pb.UpdateUserRequest{
					User:       &v1pb.User{Name: userName, Password: oldPassword},
					UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
				})
				return err
			},
			wantErr: connect.CodeInvalidArgument,
		},
		{
			name:   "a user changes their password with an OTP",
			caller: userEmail,
			locked: []storepb.LoginAttemptKind{password, emailCode},
			change: func(ctx context.Context, t *testing.T, users *UserService) error {
				_, err := users.ChangePassword(ctx, &v1pb.ChangePasswordRequest{
					Name: userName, NewPassword: newPassword, Credential: otpProof(t),
				})
				return err
			},
			cleared: []storepb.LoginAttemptKind{password},
		},
		{
			name:   "a user's password change is refused after its OTP is accepted",
			caller: userEmail,
			locked: []storepb.LoginAttemptKind{password, emailCode},
			change: func(ctx context.Context, t *testing.T, users *UserService) error {
				_, err := users.ChangePassword(ctx, &v1pb.ChangePasswordRequest{
					Name: userName, NewPassword: oldPassword, Credential: otpProof(t),
				})
				return err
			},
			wantErr: connect.CodeInvalidArgument,
		},
		{
			name:     "a user enrolls their first authenticator with their password",
			caller:   userEmail,
			noFactor: true,
			locked:   []storepb.LoginAttemptKind{mfa, emailCode},
			change: func(ctx context.Context, t *testing.T, users *UserService) error {
				enrollment, err := users.StartMFAEnrollment(ctx, &v1pb.StartMFAEnrollmentRequest{Name: userName})
				require.NoError(t, err)
				enrolling, err := users.store.GetUserByEmail(ctx, userEmail)
				require.NoError(t, err)
				code, err := totp.GenerateCode(enrollment.OtpSecret, time.Now())
				require.NoError(t, err)
				_, err = users.ConfirmRecoveryCodes(context.WithValue(ctx, common.UserContextKey, enrolling), &v1pb.ConfirmRecoveryCodesRequest{
					Name:           userName,
					PendingVersion: enrollment.PendingVersion,
					OtpCode:        code,
					Credential:     &v1pb.CredentialProof{Proof: &v1pb.CredentialProof_CurrentPassword{CurrentPassword: oldPassword}},
				})
				return err
			},
			cleared: []storepb.LoginAttemptKind{mfa},
		},
		{
			name:   "an admin turns off a user's MFA",
			caller: adminEmail,
			locked: []storepb.LoginAttemptKind{password, mfa},
			change: func(ctx context.Context, _ *testing.T, users *UserService) error {
				_, err := users.DisableMFA(ctx, &v1pb.DisableMFARequest{Name: userName})
				return err
			},
			cleared: []storepb.LoginAttemptKind{mfa},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stores := newAuthTestStore(t)
			ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, workspaceID)
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, adminEmail)
			require.NoError(t, err)
			for _, email := range []string{adminEmail, userEmail, otherEmail} {
				user := createLockoutTestUser(ctx, t, stores, email, oldPassword)
				if tc.noFactor {
					continue
				}
				_, err := stores.UpdateUser(ctx, user, &store.UpdateUserMessage{MFAConfig: &storepb.MFAConfig{OtpSecret: otpSecret}})
				require.NoError(t, err)
			}
			licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, false, "")
			require.NoError(t, err)
			users := NewUserService(stores, "test-secret", licenses, &config.Profile{}, iam.NewManager(stores, false))

			for _, kind := range tc.locked {
				for _, email := range []string{userEmail, otherEmail} {
					for range loginAttemptMax {
						require.NoError(t, claimLoginAttempt(ctx, stores, email, kind))
					}
					require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(claimLoginAttempt(ctx, stores, email, kind)))
				}
			}

			caller, err := stores.GetUserByEmail(ctx, tc.caller)
			require.NoError(t, err)
			err = tc.change(context.WithValue(ctx, common.UserContextKey, caller), t, users)
			if tc.wantErr != 0 {
				require.Equal(t, tc.wantErr, connect.CodeOf(err))
			} else {
				require.NoError(t, err)
			}

			for _, kind := range tc.locked {
				err := claimLoginAttempt(ctx, stores, userEmail, kind)
				if slices.Contains(tc.cleared, kind) {
					require.NoError(t, err, "%s must be cleared", kind)
				} else {
					require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err), "%s must stay locked", kind)
				}
				require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(claimLoginAttempt(ctx, stores, otherEmail, kind)),
					"another user's %s must stay locked", kind)
			}
		})
	}
}

func TestServiceKeyRotationClearsItsLockout(t *testing.T) {
	const (
		workspaceID = "default"
		email       = "ci@service.bytebase.com"
		otherEmail  = "other@service.bytebase.com"
	)
	password, mfa := storepb.LoginAttemptKind_PASSWORD, storepb.LoginAttemptKind_MFA

	for _, tc := range []struct {
		name    string
		mask    string
		cleared bool
	}{
		{name: "rotating the key", mask: "service_key", cleared: true},
		{name: "renaming the account", mask: "title"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stores := newAuthTestStore(t)
			ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, workspaceID)
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, "admin@example.com")
			require.NoError(t, err)
			for _, e := range []string{email, otherEmail} {
				_, err := stores.CreateServiceAccount(ctx, &store.CreateServiceAccountMessage{
					Email: e, Name: "CI", Workspace: workspaceID, ServiceKeyHash: "old-key-hash",
				})
				require.NoError(t, err)
				for _, kind := range []storepb.LoginAttemptKind{password, mfa} {
					for range loginAttemptMax {
						require.NoError(t, claimLoginAttempt(ctx, stores, e, kind))
					}
				}
			}

			updated, err := NewServiceAccountService(stores, &config.Profile{}).UpdateServiceAccount(ctx, &v1pb.UpdateServiceAccountRequest{
				ServiceAccount: &v1pb.ServiceAccount{Name: common.FormatServiceAccountEmail(email), Title: "Renamed"},
				UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{tc.mask}},
			})
			require.NoError(t, err)

			auth := &AuthService{store: stores, profile: &config.Profile{}}
			_, err = auth.getAndVerifyUser(ctx, &v1pb.LoginRequest{Email: email, Password: updated.ServiceKey})
			if tc.cleared {
				require.NoError(t, err)
			} else {
				require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
			}
			require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(claimLoginAttempt(ctx, stores, email, mfa)))
			require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(claimLoginAttempt(ctx, stores, otherEmail, password)))
		})
	}
}

// TestLDAPLoginIdentity pins the provider-scoped lockout key. "/" is legal in
// an email local part, so a "/" separator would let the literal email account
// "corpldap/alice@corp.com" share — lock out, and on success clear — the
// bucket of LDAP user "alice@corp.com" on IDP "corpldap". ":" is legal in
// neither alphabet, so an LDAP identity can never be a valid email.
func TestLDAPLoginIdentity(t *testing.T) {
	t.Parallel()
	// The submitted username is kept verbatim: a case-exact directory
	// attribute can name two accounts differing only by case, and merging
	// them would let either lock — or clear — the other.
	require.Equal(t, "corp-ldap:Alice@Corp.com", ldapLoginIdentity("corp-ldap", "Alice@Corp.com"))
	require.NotEqual(t, ldapLoginIdentity("corp-ldap", "alice"), ldapLoginIdentity("corp-ldap", "Alice"))
	require.True(t, common.IsValidEmail("corpldap/alice@corp.com"))
	require.False(t, common.IsValidEmail(ldapLoginIdentity("corpldap", "alice@corp.com")))
}

// TestLoginAttemptRetentionOutlivesLockouts ties the cleaner's purge horizon
// to the lockout window: a retention shorter than the window would delete
// still-running locks, silently capping every lockout at the retention.
func TestLoginAttemptRetentionOutlivesLockouts(t *testing.T) {
	t.Parallel()
	require.Greater(t, cleaner.LoginAttemptRetentionPeriod, loginAttemptWindow,
		"the hourly purge must never delete a still-running lock")
}

func newAuthTestStore(t *testing.T) *store.Store {
	t.Helper()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	return stores
}

func createLockoutTestUser(ctx context.Context, t *testing.T, stores *store.Store, email, password string) *store.UserMessage {
	t.Helper()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Email:        email,
		Name:         email,
		Type:         storepb.PrincipalType_END_USER,
		PasswordHash: string(passwordHash),
		Profile:      &storepb.UserProfile{},
	})
	require.NoError(t, err)
	return user
}

import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { Loader2 } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { authServiceClientConnect, userServiceClientConnect } from "@/api";
import {
  ignoredCodesContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import { router } from "@/app/router";
import { authReturnPath } from "@/app/router/authReturnPath";
import { AUTH_SIGNIN_MODULE } from "@/app/router/handles";
import { AuthCard } from "@/components/auth/AuthCard";
import { AuthDivider } from "@/components/auth/AuthDivider";
import { AuthFooter } from "@/components/auth/AuthFooter";
import { UserPasswordFields } from "@/components/auth/UserPasswordFields";
import { computePasswordValidation } from "@/components/auth/userPasswordValidation";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { credentialProofCallOptions } from "@/components/CredentialProofInput";
import { RouterLink } from "@/components/RouterLink";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { OtpInput } from "@/components/ui/otp-input";
import { useCurrentUser } from "@/hooks/useAppState";
import { resolveWorkspaceName } from "@/lib/workspace";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  LoginRequestSchema,
  ResetPasswordRequestSchema,
} from "@/types/proto-es/v1/auth_service_pb";
import {
  ChangePasswordRequestSchema,
  CredentialProofSchema,
} from "@/types/proto-es/v1/user_service_pb";

type Failure = "" | "resend" | "reset" | { readonly message: string };

export function PasswordResetPage() {
  const { t } = useTranslation();
  const [email, setEmail] = useState("");
  const [codeParts, setCodeParts] = useState<string[]>([]);
  const [pending, setPending] = useState<"confirm" | "resend">();
  const inFlight = useRef(false);
  const [needsSignin, setNeedsSignin] = useState(false);
  const [codeError, setCodeError] = useState<"invalid" | "used">();
  const [failure, setFailure] = useState<Failure>("");
  const emailId = useId();
  const [currentPassword, setCurrentPassword] = useState("");
  const currentPasswordId = useId();
  const [password, setPassword] = useState("");
  const [passwordConfirm, setPasswordConfirm] = useState("");
  const [resendCountdown, setResendCountdown] = useState(60);
  const countdownTimerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const query = router.currentRoute.value.query;
  const codeMode = !!query.email;

  const authenticationInfo = useAppStore((state) => state.authenticationInfo);
  const restriction = authenticationInfo?.restriction;
  const passwordRestriction = restriction?.passwordRestriction;
  const disallowPasswordSignin = restriction?.disallowPasswordSignin ?? false;
  const requireResetPassword = useAppStore((s) => s.requireResetPassword());
  const currentUser = useCurrentUser();

  // Password policy comes from the authentication API in both public and
  // forced-reset flows.
  useEffect(() => {
    void useAppStore.getState().loadAuthenticationInfo();
  }, []);

  const returnTo = authReturnPath(query.redirect);
  const signin = { name: AUTH_SIGNIN_MODULE, query: { redirect: returnTo } };

  const startCountdown = () => {
    setResendCountdown(60);
    if (countdownTimerRef.current) clearInterval(countdownTimerRef.current);
    countdownTimerRef.current = setInterval(() => {
      setResendCountdown((prev) => {
        if (prev <= 1) {
          if (countdownTimerRef.current) {
            clearInterval(countdownTimerRef.current);
            countdownTimerRef.current = null;
          }
          return 0;
        }
        return prev - 1;
      });
    }, 1000);
  };

  useEffect(() => {
    if (codeMode && disallowPasswordSignin) {
      router.replace({
        name: AUTH_SIGNIN_MODULE,
        query: { redirect: returnTo },
      });
    }
  }, [codeMode, disallowPasswordSignin, returnTo]);

  useEffect(() => {
    if (codeMode) {
      if (disallowPasswordSignin) return;
      setEmail(query.email as string);
      startCountdown();
      return () => {
        if (countdownTimerRef.current) clearInterval(countdownTimerRef.current);
      };
    }
    if (!requireResetPassword) {
      router.replace(returnTo ?? "/");
    }
    return () => {
      if (countdownTimerRef.current) clearInterval(countdownTimerRef.current);
    };
  }, []);

  const validation = computePasswordValidation(
    password,
    passwordConfirm,
    passwordRestriction
  );

  const allowConfirm = (() => {
    if (!password) return false;
    if (codeMode && (!email || codeParts.join("").length !== 6)) return false;
    if (!codeMode && !currentPassword) return false;
    return !validation.hint && !validation.mismatch;
  })();

  const resendCode = async () => {
    if (resendCountdown > 0 || !email || inFlight.current) return;
    inFlight.current = true;
    setPending("resend");
    setFailure("");
    try {
      await authServiceClientConnect.requestPasswordReset(
        {
          email,
          workspace: resolveWorkspaceName(),
        },
        {
          contextValues: createContextValues().set(
            skipErrorNotificationContextKey,
            true
          ),
        }
      );
      setCodeError(undefined);
      setCodeParts([]);
      startCountdown();
    } catch {
      setFailure("resend");
    } finally {
      inFlight.current = false;
      setPending(undefined);
    }
  };

  const onConfirm = async () => {
    if (inFlight.current || !allowConfirm || needsSignin || codeError) return;
    inFlight.current = true;
    setPending("confirm");
    setFailure("");
    try {
      if (codeMode) {
        try {
          await authServiceClientConnect.resetPassword(
            create(ResetPasswordRequestSchema, {
              email,
              code: codeParts.join(""),
              newPassword: password,
            }),
            {
              contextValues: createContextValues()
                .set(ignoredCodesContextKey, [Code.Unauthenticated])
                .set(skipErrorNotificationContextKey, true),
            }
          );
        } catch (error) {
          const connectError = ConnectError.from(error);
          if (connectError.code === Code.Unauthenticated) {
            setCodeError("invalid");
          } else if (
            connectError.rawMessage &&
            (connectError.code === Code.ResourceExhausted ||
              connectError.code === Code.InvalidArgument)
          ) {
            // ResetPassword consumes the code before validating the new
            // password. A rate limit, in contrast, precedes verification.
            if (connectError.code === Code.InvalidArgument) {
              setCodeParts([]);
              setCodeError("used");
            }
            setFailure({ message: connectError.rawMessage });
          } else {
            setFailure("reset");
          }
          return;
        }
        try {
          await useAppStore.getState().login({
            silent: true,
            request: create(LoginRequestSchema, {
              email,
              password,
              workspace: resolveWorkspaceName(),
            }),
          });
        } catch {
          setNeedsSignin(true);
          return;
        }
        if (useAppStore.getState().unauthenticatedOccurred)
          setNeedsSignin(true);
        return;
      }

      // Forced-reset mode: the caller just signed in with their password, so
      // the current password is the proof ChangePassword requires.
      if (!currentUser) return;
      try {
        const updated = await userServiceClientConnect.changePassword(
          create(ChangePasswordRequestSchema, {
            name: currentUser.name,
            newPassword: password,
            credential: create(CredentialProofSchema, {
              proof: { case: "currentPassword", value: currentPassword },
            }),
          }),
          credentialProofCallOptions()
        );
        // Adopt what the mutation answered with rather than refetching: the
        // guard that stranded this user on this page reads the shared store.
        useAppStore.getState().setCurrentUser(updated);
      } catch (error) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: (error as ConnectError).message,
        });
        return;
      }
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      useAppStore.getState().setRequireResetPassword(false);
      router.replace(returnTo ?? "/");
    } finally {
      inFlight.current = false;
      setPending(undefined);
    }
  };

  return (
    <div className="flex w-full flex-col items-center">
      <AuthCard>
        <BytebaseLogo className="mx-auto mb-3 h-8" />
        <h1 className="text-center text-lg font-semibold text-main">
          {t("auth.password-reset.title")}
        </h1>
        {needsSignin ? (
          <Alert
            className="mt-6"
            variant="info"
            description={t("auth.reset-complete")}
            actions={
              <AlertActions>
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => router.replace(signin)}
                >
                  {t("common.sign-in")}
                </Button>
              </AlertActions>
            }
          />
        ) : (
          <>
            {!codeMode && (
              <p className="textinfo mt-2 text-center">
                {t("auth.password-reset.content")}
              </p>
            )}

            <div className="mt-6 flex flex-col gap-y-4">
              {codeMode && (
                <>
                  <div>
                    <label
                      htmlFor={emailId}
                      className="block text-sm font-medium leading-5 text-control"
                    >
                      {t("common.email")}
                      <span className="text-error ml-0.5">*</span>
                    </label>
                    <Input
                      className="mt-1"
                      type="email"
                      id={emailId}
                      autoComplete="email"
                      value={email}
                      disabled
                      required
                      onChange={(e) => setEmail(e.target.value)}
                    />
                  </div>
                  <div>
                    <label className="block text-sm font-medium leading-5 text-control">
                      {t("auth.password-reset.code-label")}
                      <span className="text-error ml-0.5">*</span>
                    </label>
                    <div className="mt-1">
                      <OtpInput
                        value={codeParts}
                        disabled={!!pending}
                        onChange={(parts) => {
                          setCodeParts(parts);
                          setCodeError(undefined);
                          setFailure("");
                        }}
                        length={6}
                      />
                    </div>
                    {codeError && (
                      <FormError role="alert">
                        {codeError === "used"
                          ? t("auth.password-reset.code-used")
                          : t("auth.password-reset.invalid-or-expired-code")}
                      </FormError>
                    )}
                    <div className="mt-2 flex items-center justify-end">
                      <Button
                        appearance="secondary"
                        size="md"
                        type="button"
                        className="h-auto p-0 text-sm text-accent disabled:text-control-light disabled:cursor-not-allowed"
                        disabled={resendCountdown > 0 || !!pending}
                        aria-busy={pending === "resend"}
                        onClick={resendCode}
                      >
                        {pending === "resend" && (
                          <Loader2 className="animate-spin" />
                        )}
                        {resendCountdown > 0
                          ? t("auth.sign-in.resend-in", {
                              seconds: resendCountdown,
                            })
                          : t("auth.sign-in.resend-code")}
                      </Button>
                    </div>
                  </div>
                </>
              )}

              {!codeMode && (
                <div>
                  <label
                    htmlFor={currentPasswordId}
                    className="block text-sm font-medium leading-5 text-control"
                  >
                    {t("credential-proof.password-label")}
                    <span className="text-error ml-0.5">*</span>
                  </label>
                  <Input
                    id={currentPasswordId}
                    disabled={!!pending}
                    className="mt-1"
                    type="password"
                    autoComplete="current-password"
                    value={currentPassword}
                    required
                    onChange={(e) => setCurrentPassword(e.target.value)}
                  />
                </div>
              )}

              <UserPasswordFields
                disabled={!!pending}
                password={password}
                passwordConfirm={passwordConfirm}
                onPasswordChange={(value) => {
                  setPassword(value);
                  setFailure("");
                }}
                onPasswordConfirmChange={(value) => {
                  setPasswordConfirm(value);
                  setFailure("");
                }}
                passwordRestriction={passwordRestriction}
              />

              {failure && (
                <Alert
                  variant="error"
                  description={
                    typeof failure === "string"
                      ? failure === "reset"
                        ? t("auth.reset-failed")
                        : t("auth.password-forget.failed-to-send-code")
                      : failure.message
                  }
                />
              )}
              <Button
                size="lg"
                className="w-full"
                disabled={!allowConfirm || !!pending || !!codeError}
                aria-busy={pending === "confirm"}
                onClick={onConfirm}
              >
                {pending === "confirm" && <Loader2 className="animate-spin" />}
                {t("common.confirm")}
              </Button>
            </div>

            {codeMode && (
              <AuthDivider className="mt-6">
                <RouterLink
                  to={signin}
                  className="accent-link bg-background px-2"
                >
                  {t("auth.password-forget.return-to-sign-in")}
                </RouterLink>
              </AuthDivider>
            )}
          </>
        )}
      </AuthCard>

      <AuthFooter />
    </div>
  );
}

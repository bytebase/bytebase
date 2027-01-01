import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { KeyRound, Loader2, Smartphone } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router, useCurrentRoute } from "@/app/router";
import { authReturnPath } from "@/app/router/authReturnPath";
import { AUTH_SIGNIN_MODULE } from "@/app/router/handles";
import { AuthCard } from "@/components/auth/AuthCard";
import { AuthFooter } from "@/components/auth/AuthFooter";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { OtpInput } from "@/components/ui/otp-input";
import { Separator } from "@/components/ui/separator";
import { resolveWorkspaceName } from "@/lib/workspace";
import { useAppStore } from "@/stores/app";
import { LoginRequestSchema } from "@/types/proto-es/v1/auth_service_pb";

type MFAType = "OTP" | "RECOVERY_CODE";
type Failure = "" | "code" | "verification" | { readonly message: string };

export function MultiFactorPage() {
  const { t } = useTranslation();
  const [mfaType, setMfaType] = useState<MFAType>("OTP");
  const [otpCodes, setOtpCodes] = useState<string[]>([]);
  const [recoveryCode, setRecoveryCode] = useState("");

  const { query } = useCurrentRoute();
  const mfaTempToken =
    typeof query.mfaTempToken === "string" ? query.mfaTempToken : "";
  const [expired, setExpired] = useState(false);
  const [failure, setFailure] = useState<Failure>("");
  const [pending, setPending] = useState(false);
  const inFlight = useRef(false);
  const isComplete = (codes: string[]) =>
    mfaType === "OTP" ? codes.join("").length === 6 : !!recoveryCode.trim();

  const challengeDescription = useMemo(() => {
    if (mfaType === "OTP") {
      return t("multi-factor.other-methods.use-auth-app.description");
    }
    if (mfaType === "RECOVERY_CODE") {
      return t("multi-factor.other-methods.use-recovery-code.description");
    }
    return "";
  }, [mfaType, t]);

  const challenge = async (codes?: string[]) => {
    if (
      !mfaTempToken ||
      expired ||
      inFlight.current ||
      !isComplete(codes ?? otpCodes)
    )
      return;
    inFlight.current = true;
    setPending(true);
    setFailure("");
    const effectiveOtp = (codes ?? otpCodes).join("");
    const request = create(LoginRequestSchema, {
      mfaTempToken,
      workspace: resolveWorkspaceName(),
      ...(mfaType === "OTP"
        ? { otpCode: effectiveOtp }
        : { recoveryCode: recoveryCode.trim() }),
    });
    try {
      await useAppStore
        .getState()
        .login({ request, redirect: true, silent: true });
      if (useAppStore.getState().unauthenticatedOccurred) setExpired(true);
    } catch (err) {
      const error = ConnectError.from(err);
      if (
        error.code === Code.Unauthenticated &&
        (error.rawMessage === "failed to parse claim" ||
          error.rawMessage.startsWith("invalid MFA temp token"))
      ) {
        setExpired(true);
      } else if (
        error.code === Code.Unauthenticated &&
        ["invalid MFA code", "invalid recovery code"].includes(error.rawMessage)
      ) {
        // Clear OTP digits so correcting or retyping a code does not trigger
        // OtpInput's auto-submit on the first edit and burn lockout attempts.
        if (mfaType === "OTP") setOtpCodes([]);
        setFailure("code");
      } else if (
        error.rawMessage &&
        (error.code === Code.ResourceExhausted ||
          error.code === Code.PermissionDenied ||
          (error.code === Code.Unauthenticated &&
            error.rawMessage.startsWith("user has been deactivated")))
      ) {
        setFailure({ message: error.rawMessage });
      } else {
        setFailure("verification");
      }
    } finally {
      inFlight.current = false;
      setPending(false);
    }
  };

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    challenge();
  };

  const backToSignin = () =>
    router.replace({
      name: AUTH_SIGNIN_MODULE,
      query: { redirect: authReturnPath(query.redirect) },
    });

  return (
    <div className="flex w-full flex-col items-center">
      <AuthCard>
        <BytebaseLogo className="mx-auto mb-4 h-8" />
        {!mfaTempToken || expired ? (
          <Alert
            variant="error"
            description={t("auth.challenge-expired")}
            actions={
              <AlertActions>
                <Button size="sm" appearance="outline" onClick={backToSignin}>
                  {t("auth.back-to-signin")}
                </Button>
              </AlertActions>
            }
          />
        ) : (
          <>
            <form
              className="w-full h-auto flex flex-col justify-start items-center"
              onSubmit={onSubmit}
            >
              {mfaType === "OTP" ? (
                <>
                  <Smartphone className="size-7 text-control-light" />
                  <h1 className="my-2 mb-4 text-lg font-semibold text-main">
                    {t("multi-factor.auth-code")}
                  </h1>
                  <OtpInput
                    value={otpCodes}
                    disabled={pending}
                    onChange={(value) => {
                      setOtpCodes(value);
                      setFailure("");
                    }}
                    onFinish={challenge}
                  />
                </>
              ) : (
                <>
                  <KeyRound className="size-7 text-control-light" />
                  <h1 className="my-2 mb-4 text-lg font-semibold text-main">
                    {t("multi-factor.recovery-code")}
                  </h1>
                  <Input
                    value={recoveryCode}
                    aria-label={t("multi-factor.recovery-code")}
                    disabled={pending}
                    onChange={(e) => {
                      setRecoveryCode(e.target.value);
                      setFailure("");
                    }}
                    placeholder="XXXXXXXXXX"
                    className="w-full"
                  />
                </>
              )}
              {failure && (
                <Alert
                  className="mt-3"
                  variant="error"
                  description={
                    typeof failure === "string"
                      ? failure === "code"
                        ? t("auth.invalid-code")
                        : t("auth.verification-failed")
                      : failure.message
                  }
                />
              )}
              <div className="w-full mt-5">
                <Button
                  type="submit"
                  size="lg"
                  className="w-full"
                  disabled={!isComplete(otpCodes) || pending}
                  aria-busy={pending}
                >
                  {pending && <Loader2 className="animate-spin" />}
                  {t("common.verify")}
                </Button>
              </div>
              <p className="textinfolabel mt-3 text-center">
                {challengeDescription}
              </p>
            </form>
            <Separator className="my-4" />
            <div className="text-sm text-control">
              <p>{t("multi-factor.other-methods.self")}:</p>
              <ul className="list-disc list-inside pl-2 pt-1">
                {mfaType !== "OTP" && (
                  <li>
                    <Button
                      appearance="secondary"
                      size="xs"
                      type="button"
                      className="accent-link h-auto min-h-6 whitespace-normal text-left"
                      disabled={pending}
                      onClick={() => {
                        setFailure("");
                        setMfaType("OTP");
                      }}
                    >
                      {t("multi-factor.other-methods.use-auth-app.self")}
                    </Button>
                  </li>
                )}
                {mfaType !== "RECOVERY_CODE" && (
                  <li>
                    <Button
                      appearance="secondary"
                      size="xs"
                      type="button"
                      className="accent-link h-auto min-h-6 whitespace-normal text-left"
                      disabled={pending}
                      onClick={() => {
                        setFailure("");
                        setMfaType("RECOVERY_CODE");
                      }}
                    >
                      {t("multi-factor.other-methods.use-recovery-code.self")}
                    </Button>
                  </li>
                )}
              </ul>
            </div>
          </>
        )}
      </AuthCard>

      <AuthFooter />
    </div>
  );
}

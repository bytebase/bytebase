import { create } from "@bufbuild/protobuf";
import { KeyRound, Smartphone } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useCurrentRoute } from "@/app/router";
import { AuthCard } from "@/components/auth/AuthCard";
import { AuthFooter } from "@/components/auth/AuthFooter";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { OtpInput } from "@/components/ui/otp-input";
import { Separator } from "@/components/ui/separator";
import { resolveWorkspaceName } from "@/lib/workspace";
import { useAppStore } from "@/stores/app";
import { LoginRequestSchema } from "@/types/proto-es/v1/auth_service_pb";

type MFAType = "OTP" | "RECOVERY_CODE";

export function MultiFactorPage() {
  const { t } = useTranslation();
  const [mfaType, setMfaType] = useState<MFAType>("OTP");
  const [otpCodes, setOtpCodes] = useState<string[]>([]);
  const [recoveryCode, setRecoveryCode] = useState("");

  const mfaTempToken =
    (useCurrentRoute().query.mfaTempToken as string | undefined) ?? "";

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
    const effectiveOtp = (codes ?? otpCodes).join("");
    const request = create(LoginRequestSchema, {
      mfaTempToken,
      workspace: resolveWorkspaceName(),
      ...(mfaType === "OTP" ? { otpCode: effectiveOtp } : { recoveryCode }),
    });
    await useAppStore.getState().login({ request, redirect: true });
  };

  const onOtpFinish = (value: string[]) => {
    setOtpCodes(value);
    challenge(value);
  };

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    challenge();
  };

  return (
    <div className="flex w-full flex-col items-center">
      <AuthCard>
        <BytebaseLogo className="mx-auto mb-4 h-8" />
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
                onChange={setOtpCodes}
                onFinish={onOtpFinish}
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
                onChange={(e) => setRecoveryCode(e.target.value)}
                placeholder="XXXXXXXXXX"
                className="w-full"
              />
            </>
          )}
          <div className="w-full mt-5">
            <Button type="submit" size="lg" className="w-full">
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
                  className="accent-link"
                  onClick={() => setMfaType("OTP")}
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
                  className="accent-link"
                  onClick={() => setMfaType("RECOVERY_CODE")}
                >
                  {t("multi-factor.other-methods.use-recovery-code.self")}
                </Button>
              </li>
            )}
          </ul>
        </div>
      </AuthCard>

      <AuthFooter />
    </div>
  );
}

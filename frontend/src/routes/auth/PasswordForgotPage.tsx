import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { authServiceClientConnect } from "@/api";
import { router } from "@/app/router";
import {
  AUTH_PASSWORD_RESET_MODULE,
  AUTH_SIGNIN_MODULE,
} from "@/app/router/handles";
import { AuthCard } from "@/components/auth/AuthCard";
import { AuthDivider } from "@/components/auth/AuthDivider";
import { AuthFooter } from "@/components/auth/AuthFooter";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { RouterLink } from "@/components/RouterLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { resolveWorkspaceName } from "@/lib/workspace";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { isValidEmail } from "@/utils";

export function PasswordForgotPage() {
  const { t } = useTranslation();
  const [email, setEmail] = useState("");
  const [isLoading, setIsLoading] = useState(false);

  const authenticationInfo = useAppStore((state) => state.authenticationInfo);
  const passwordResetEnabled =
    authenticationInfo?.restriction?.passwordResetEnabled ?? false;
  const disallowPasswordSignin =
    authenticationInfo?.restriction?.disallowPasswordSignin ?? false;

  // This page renders outside any shell, so the workspace bootstrap hasn't
  // populated the app store yet — load authentication info so password-reset
  // restriction flags resolve.
  useEffect(() => {
    void useAppStore.getState().loadAuthenticationInfo();
  }, []);

  useEffect(() => {
    if (disallowPasswordSignin) {
      router.replace({
        name: AUTH_SIGNIN_MODULE,
        query: router.currentRoute.value.query,
      });
    }
  }, [disallowPasswordSignin]);

  const canSubmit = isValidEmail(email) && !isLoading;

  const onSubmit = async () => {
    if (!canSubmit) return;
    setIsLoading(true);
    try {
      await authServiceClientConnect.requestPasswordReset({
        email,
        workspace: resolveWorkspaceName(),
      });
      router.push({
        name: AUTH_PASSWORD_RESET_MODULE,
        query: { ...router.currentRoute.value.query, email },
      });
    } catch {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("auth.password-forget.failed-to-send-code"),
      });
    } finally {
      setIsLoading(false);
    }
  };

  return (
    <div className="flex w-full flex-col items-center">
      <AuthCard>
        <BytebaseLogo className="mx-auto mb-3 h-8" />
        <h1 className="text-center text-lg font-semibold text-main">
          {t("auth.password-forget.title")}
        </h1>

        <div className="mt-6 flex flex-col gap-y-4">
          {!passwordResetEnabled ? (
            <Alert
              variant="warning"
              description={t("auth.password-forget.selfhost")}
            />
          ) : (
            <>
              <div>
                <label
                  htmlFor="forgot-email"
                  className="block text-sm font-medium leading-5 text-control"
                >
                  {t("common.email")}
                </label>
                <div className="mt-1.5">
                  <Input
                    id="forgot-email"
                    type="email"
                    autoComplete="email"
                    placeholder="jim@example.com"
                    required
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    onKeyUp={(e) => {
                      if (e.key === "Enter") onSubmit();
                    }}
                  />
                </div>
              </div>
              <Button
                size="lg"
                className="w-full"
                disabled={!canSubmit}
                onClick={onSubmit}
              >
                {t("auth.password-forget.send-reset-code")}
              </Button>
            </>
          )}
        </div>

        <AuthDivider className="mt-6">
          <RouterLink
            to={{
              name: AUTH_SIGNIN_MODULE,
              query: router.currentRoute.value.query,
            }}
            className="accent-link bg-background px-2"
          >
            {t("auth.password-forget.return-to-sign-in")}
          </RouterLink>
        </AuthDivider>
      </AuthCard>

      <AuthFooter />
    </div>
  );
}

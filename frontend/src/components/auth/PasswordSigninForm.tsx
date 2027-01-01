import { create } from "@bufbuild/protobuf";
import { Eye, EyeOff } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { AUTH_PASSWORD_FORGOT_MODULE } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormLabel } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { resolveWorkspaceName } from "@/lib/workspace";
import {
  type LoginRequest,
  LoginRequestSchema,
} from "@/types/proto-es/v1/auth_service_pb";

type Props = {
  readonly loading: boolean;
  readonly returnTo?: string;
  readonly showForgotPassword?: boolean;
  readonly credentialLabel?: string;
  readonly credentialPlaceholder?: string;
  readonly credentialInputType?: "email" | "text";
  readonly credentialAutocomplete?: string;
  readonly onSignin: (request: LoginRequest) => void;
};

export function PasswordSigninForm({
  loading,
  returnTo,
  showForgotPassword = true,
  credentialLabel,
  credentialPlaceholder = "jim@example.com",
  credentialInputType = "email",
  credentialAutocomplete = "on",
  onSignin,
}: Props) {
  const { t } = useTranslation();
  const [identifier, setIdentifier] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const credentialFieldID =
    credentialInputType === "text" ? "username" : "email";

  useEffect(() => {
    const url = new URL(window.location.href);
    const params = new URLSearchParams(url.search);
    setIdentifier(params.get("email") ?? "");
    setPassword(params.get("password") ?? "");
  }, []);

  const allowSignin = identifier && password;

  const trySignin = (e: React.FormEvent) => {
    e.preventDefault();
    onSignin(
      create(LoginRequestSchema, {
        email: identifier,
        password,
        workspace: resolveWorkspaceName(),
      })
    );
  };

  return (
    <form onSubmit={trySignin}>
      <FormFieldGroup density="compact">
        <FormField>
          <FormLabel htmlFor={credentialFieldID}>
            {credentialLabel ?? t("common.email")}
            <span className="text-error ml-0.5">*</span>
          </FormLabel>
          <Input
            id={credentialFieldID}
            type={credentialInputType}
            autoComplete={credentialAutocomplete}
            placeholder={credentialPlaceholder}
            required
            value={identifier}
            onChange={(e) => setIdentifier(e.target.value)}
          />
        </FormField>

        <FormField>
          <div className="flex items-center justify-between gap-4">
            <FormLabel htmlFor="password">
              {t("common.password")}
              <span className="text-error ml-0.5">*</span>
            </FormLabel>
            {showForgotPassword && (
              <RouterLink
                to={{
                  name: AUTH_PASSWORD_FORGOT_MODULE,
                  query: {
                    hint: router.currentRoute.value.query.hint,
                    redirect: returnTo,
                  },
                }}
                className="rounded-xs text-sm font-normal text-accent hover:underline focus-visible:outline-2 focus-visible:outline-indicator"
              >
                {t("auth.sign-in.forget-password")}
              </RouterLink>
            )}
          </div>
          <div className="relative flex flex-row items-center">
            <Input
              id="password"
              type={showPassword ? "text" : "password"}
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Button
              type="button"
              appearance="secondary"
              size="xs"
              className="absolute right-2.5 text-control-light hover:text-control"
              onClick={() => setShowPassword((v) => !v)}
              aria-label={t("common.toggle-password-visibility")}
              aria-pressed={showPassword}
            >
              {showPassword ? <Eye /> : <EyeOff />}
            </Button>
          </div>
        </FormField>

        <div className="w-full pt-1">
          <Button
            type="submit"
            size="lg"
            className="w-full"
            disabled={!allowSignin || loading}
          >
            {t("common.sign-in")}
          </Button>
        </div>
      </FormFieldGroup>
    </form>
  );
}

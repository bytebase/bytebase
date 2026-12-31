import { useTranslation } from "react-i18next";
import logoFull from "@/assets/logo-full.svg";
import logoFullDark from "@/assets/logo-full-dark.svg";
import { RouterLink } from "@/components/RouterLink";
import { useWorkspace } from "@/hooks/useAppState";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";

type Props = {
  readonly redirect?: string;
  readonly projectId?: string;
  readonly className?: string;
  readonly builtinTheme?: "light" | "dark";
  /**
   * Read only the already-cached workspace logo without triggering
   * `loadWorkspace()`. Use on auth-callback routes where a pre-login session
   * request would race with the incoming SSO login.
   */
  readonly passive?: boolean;
};

type LogoViewProps = Omit<Props, "passive"> & {
  readonly customLogo: string;
};

function BytebaseLogoView({
  builtinTheme = "light",
  className,
  redirect,
  projectId,
  customLogo,
}: LogoViewProps) {
  const params = projectId ? { projectId } : undefined;
  const { t } = useTranslation();
  const builtinLogo = builtinTheme === "dark" ? logoFullDark : logoFull;

  const content = (
    <span
      className={cn(
        "h-full w-full select-none flex flex-row justify-center items-center",
        customLogo ? "" : "px-1 py-0.5"
      )}
    >
      {customLogo ? (
        <img
          src={customLogo}
          alt={t("settings.general.workspace.logo")}
          className="max-h-full max-w-full object-contain"
        />
      ) : (
        <img
          src={builtinLogo}
          alt="Bytebase"
          className="max-h-full max-w-full object-contain"
        />
      )}
    </span>
  );

  return (
    <div
      className={cn(
        "h-10 shrink-0 max-w-44 flex items-center overflow-hidden",
        className
      )}
    >
      {redirect ? (
        <RouterLink
          to={{ name: redirect, params }}
          className="h-full w-full cursor-pointer"
        >
          {content}
        </RouterLink>
      ) : (
        content
      )}
    </div>
  );
}

function ActiveBytebaseLogo(props: Omit<Props, "passive">) {
  const workspace = useWorkspace();
  return <BytebaseLogoView {...props} customLogo={workspace?.logo ?? ""} />;
}

function PassiveBytebaseLogo(props: Omit<Props, "passive">) {
  const customLogo = useAppStore((s) => s.workspace?.logo ?? "");
  return <BytebaseLogoView {...props} customLogo={customLogo} />;
}

/**
 * Shows the workspace's custom logo when set, otherwise the bundled Bytebase
 * fallback SVG.
 */
export function BytebaseLogo({ passive = false, ...props }: Props) {
  if (passive) {
    return <PassiveBytebaseLogo {...props} />;
  }
  return <ActiveBytebaseLogo {...props} />;
}

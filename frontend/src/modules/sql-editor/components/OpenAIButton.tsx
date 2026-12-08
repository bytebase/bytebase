import { Bot } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { SETTING_ROUTE_WORKSPACE_GENERAL } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import { buttonVariants } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Tooltip } from "@/components/ui/tooltip";
import {
  AI_ASSISTANT_PRODUCT_INTRO,
  PRODUCT_INTRO_QUERY_KEY,
} from "@/lib/productIntro";
import { cn } from "@/lib/utils";
import { getAgentAIConfigurationEnabled } from "@/modules/agent/logic/aiConfiguration";
import { useAgentStore } from "@/modules/agent/store/agent";
import { useAppStore } from "@/stores/app";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";

import { useToolbarEntry } from "./AgentEntryPoints";

type Size = "sm" | "default";

type Props = {
  readonly size?: Size;
  readonly fallback?: boolean;
};

export function OpenAIButton({ size = "sm", fallback = false }: Props) {
  const { t } = useTranslation();
  const show = useToolbarEntry(fallback);
  const isOpen = useAgentStore((s) => s.visible && !s.minimized);
  const toggle = useAgentStore((s) => s.toggle);
  const getOrFetchSettingByName = useAppStore((s) => s.getOrFetchSettingByName);

  // Make sure the AI setting is resolved before we gate the enabled state.
  useEffect(() => {
    void getOrFetchSettingByName(Setting_SettingName.AI, true /* silent */);
  }, [getOrFetchSettingByName]);

  const enabled = useAppStore((s) =>
    getAgentAIConfigurationEnabled(s.getSettingByName(Setting_SettingName.AI))
  );

  if (!show) return null;

  const buttonClass = cn(
    isOpen && "bg-accent/10 text-accent hover:bg-accent/20"
  );

  if (enabled === false) {
    return <AINotConfiguredButton size={size} className={buttonClass} />;
  }

  return (
    <Tooltip content={t("agent.self")} side="bottom">
      <IconButton
        appearance="secondary"
        size={size === "default" ? "md" : size}
        icon={Bot}
        className={buttonClass}
        aria-label={t("agent.self")}
        aria-pressed={isOpen}
        onClick={toggle}
      />
    </Tooltip>
  );
}

/** Hover-triggered popover shown when AI is not configured. */
function AINotConfiguredButton({
  size,
  className,
}: {
  size: "sm" | "default";
  className: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const closeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const allowConfigure = hasWorkspacePermissionV2("bb.settings.set");

  const handleEnter = useCallback(() => {
    if (closeTimerRef.current !== null) clearTimeout(closeTimerRef.current);
    setOpen(true);
  }, []);

  const handleLeave = useCallback(() => {
    closeTimerRef.current = setTimeout(() => setOpen(false), 150);
  }, []);

  useEffect(
    () => () => {
      if (closeTimerRef.current !== null) clearTimeout(closeTimerRef.current);
    },
    []
  );

  return (
    <Popover open={open}>
      <PopoverTrigger
        render={
          <IconButton
            appearance="secondary"
            size={size === "default" ? "md" : size}
            icon={Bot}
            aria-disabled
            className={cn(className, "opacity-50 cursor-default")}
            aria-label={t("agent.self")}
            onMouseEnter={handleEnter}
            onMouseLeave={handleLeave}
          />
        }
      />
      <PopoverContent
        align="end"
        className="max-w-[20rem]"
        onMouseEnter={handleEnter}
        onMouseLeave={handleLeave}
      >
        <div className="flex flex-col">
          <div className="border-b pb-1 font-semibold">{t("agent.self")}</div>
          <div className="pt-2 flex flex-col text-control-light">
            <p>
              {t("plugin.ai.not-configured.self")}{" "}
              {allowConfigure ? (
                <RouterLink
                  to={{
                    name: SETTING_ROUTE_WORKSPACE_GENERAL,
                    hash: "#ai-assistant",
                    query: {
                      [PRODUCT_INTRO_QUERY_KEY]: AI_ASSISTANT_PRODUCT_INTRO,
                    },
                  }}
                  tabIndex={-1}
                  className={buttonVariants({
                    appearance: "link",
                    size: "sm",
                    className: "h-auto p-0 text-accent",
                  })}
                  onClick={() => {
                    setOpen(false);
                  }}
                >
                  {t("plugin.ai.not-configured.go-to-configure")}
                </RouterLink>
              ) : (
                t("plugin.ai.not-configured.contact-admin-to-configure")
              )}
            </p>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}

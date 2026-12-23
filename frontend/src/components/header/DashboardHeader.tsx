import { CircleDot, Ellipsis, Menu, MessagesSquare } from "lucide-react";
import { useMemo, useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import {
  useNavigate,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useRecentVisit, useSubscription } from "@/hooks/useAppState";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { STORAGE_KEY_MY_ISSUES_TAB } from "@/utils/storage-keys";
import { HeaderBreadcrumb } from "./HeaderBreadcrumb";
import { ProfileMenuTrigger } from "./ProfileMenuTrigger";

export interface DashboardHeaderProps {
  showLogo: boolean;
  showMobileSidebarToggle?: boolean;
  mobileSidebarOpen?: boolean;
  onOpenMobileSidebar?: (trigger: HTMLButtonElement) => void;
}

function subscribeToViewport(onStoreChange: () => void) {
  window.addEventListener("resize", onStoreChange);
  return () => window.removeEventListener("resize", onStoreChange);
}

function getWindowWidth() {
  return window.innerWidth;
}

export function DashboardHeader({
  showLogo,
  showMobileSidebarToggle = false,
  mobileSidebarOpen = false,
  onOpenMobileSidebar,
}: DashboardHeaderProps) {
  const { t } = useTranslation();
  const { record } = useRecentVisit();
  const { subscription } = useSubscription();
  const navigate = useNavigate();
  const currentPlan = subscription?.plan ?? PlanType.FREE;
  const windowWidth = useSyncExternalStore(
    subscribeToViewport,
    getWindowWidth,
    () => 1024
  );
  const isDesktopLabelVisible = windowWidth >= 640;
  const isLargeLabelVisible = windowWidth >= 1024;
  const isNarrowPhone = windowWidth < 384;
  const useActionOverflow =
    isNarrowPhone || (!showMobileSidebarToggle && windowWidth < 640);

  const myIssueHref = useMemo(
    () =>
      navigate.resolve({
        name: WORKSPACE_ROUTE_MY_ISSUES,
      }).href,
    [navigate]
  );

  const openMyIssues = () => {
    record(myIssueHref);
    localStorage.setItem(STORAGE_KEY_MY_ISSUES_TAB, uuidv4());
    void navigate.push({ name: WORKSPACE_ROUTE_MY_ISSUES });
  };

  const openHelp = () => {
    window.open("https://docs.bytebase.com/faq#how-to-reach-us", "_blank");
  };

  return (
    <div className="my-1 flex min-h-10 flex-wrap items-center justify-between gap-1 px-3 sm:gap-x-3 sm:px-4 md:flex-nowrap">
      {showLogo ? (
        <BytebaseLogo
          className={cn(
            "h-10 sm:max-w-44",
            isNarrowPhone && !showMobileSidebarToggle ? "max-w-20" : "max-w-28"
          )}
          redirect={WORKSPACE_ROUTE_LANDING}
        />
      ) : null}

      {showMobileSidebarToggle ? (
        <Button
          type="button"
          appearance="secondary"
          size="xs"
          aria-label={t("common.open-mobile-sidebar")}
          aria-expanded={mobileSidebarOpen}
          aria-haspopup="dialog"
          title={t("common.open-mobile-sidebar")}
          className="text-control-light hover:text-main md:hidden"
          onClick={(event) => onOpenMobileSidebar?.(event.currentTarget)}
        >
          <Menu className="h-4 w-4" />
        </Button>
      ) : null}

      <div
        data-label="bb-header-breadcrumb-slot"
        className={cn(
          "min-w-0 flex-1",
          showMobileSidebarToggle ? "hidden md:flex" : "flex"
        )}
      >
        <HeaderBreadcrumb />
      </div>

      <div className="flex shrink-0 items-center justify-end gap-x-2">
        <AgentHelpButton
          size="sm"
          appearance="outline"
          iconOnly={!isLargeLabelVisible}
          aria-label={t("agent.self")}
          title={t("agent.self")}
          onClick={() => {
            void import("@/modules/agent/store/agent").then(
              ({ useAgentStore }) => {
                useAgentStore.getState().open();
              }
            );
          }}
        >
          {t("agent.self")}
        </AgentHelpButton>

        {currentPlan === PlanType.FREE && !useActionOverflow ? (
          <Button
            size="sm"
            appearance="outline"
            aria-label={t("common.want-help")}
            title={t("common.want-help")}
            className="border-success text-success hover:bg-success/10"
            onClick={openHelp}
          >
            <MessagesSquare className="h-4 w-4" />
            {isLargeLabelVisible ? <span>{t("common.want-help")}</span> : null}
          </Button>
        ) : null}

        <SQLEditorButton
          size="sm"
          appearance="outline"
          aria-label={t("sql-editor.self")}
          title={t("sql-editor.self")}
          openInNewTab
          label={
            isLargeLabelVisible ? (
              <span className="whitespace-nowrap">{t("sql-editor.self")}</span>
            ) : null
          }
        />

        {useActionOverflow ? (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  size="sm"
                  appearance="outline"
                  aria-label={t("common.more")}
                  title={t("common.more")}
                />
              }
            >
              <Ellipsis className="size-4" />
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem onClick={openMyIssues}>
                <CircleDot className="size-4" />
                {t("issue.my-issues")}
              </DropdownMenuItem>
              {currentPlan === PlanType.FREE ? (
                <DropdownMenuItem onClick={openHelp}>
                  <MessagesSquare className="size-4" />
                  {t("common.want-help")}
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        ) : (
          <Button
            size="sm"
            appearance="outline"
            aria-label={t("issue.my-issues")}
            title={t("issue.my-issues")}
            onClick={openMyIssues}
          >
            <CircleDot className="size-4" />
            {isDesktopLabelVisible ? <span>{t("issue.my-issues")}</span> : null}
          </Button>
        )}

        <ProfileMenuTrigger size="medium" link />
      </div>
    </div>
  );
}

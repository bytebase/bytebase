import { Menu, PanelLeftOpen } from "lucide-react";
import { type Ref, useContext, useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";
import { ReturnProjectContext } from "@/app/dashboard-shell";
import { useCurrentRoute } from "@/app/router";
import {
  ACCOUNT_ROUTE,
  ACCOUNT_ROUTE_TWO_FACTOR,
  INSTANCE_ROUTE_CREATE,
  PROJECT_V1_ROUTE_DATABASE_DETAIL,
  PROJECT_V1_ROUTE_DETAIL,
  PROJECT_V1_ROUTE_GITOPS,
  PROJECT_V1_ROUTE_INSTANCE_CREATE,
  PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE,
  PROJECT_V1_ROUTE_WEBHOOK_CREATE,
  SETTING_ROUTE_WORKSPACE_GENERAL,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router/handles";
import { useWorkspaceNavigation } from "@/components/DashboardSidebar";
import { useProjectNavigation } from "@/components/ProjectSidebar";
import { RouterLink } from "@/components/RouterLink";
import {
  currentDestination,
  type SidebarItem,
} from "@/components/SidebarNavigation";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { IconButton } from "@/components/ui/icon-button";
import { navigationStyles } from "@/components/ui/styles.stylex";
import { projectNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { useAppStore } from "@/stores/app";
import { HeaderBreadcrumb } from "./HeaderBreadcrumb";

export interface DashboardHeaderProps {
  sidebarHidden?: boolean;
  onShowSidebar?: () => void;
  showRef?: Ref<HTMLButtonElement>;
  mobileSidebarOpen?: boolean;
  onOpenMobileSidebar?: (trigger: HTMLButtonElement) => void;
}

function HomeLocation({
  inline,
  projectId,
}: {
  inline: boolean;
  projectId?: string;
}) {
  const { t } = useTranslation();
  const projectName = projectId ? projectNamePrefix + projectId : undefined;
  const title =
    useAppStore((state) =>
      projectName
        ? state.projectsByName[projectName]?.title
        : state.workspace?.title
    ) ||
    projectId ||
    t("common.workspace-home");
  return (
    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 wrap-anywhere">
      <h1
        className="min-w-0 text-sm font-semibold leading-5 text-main"
        aria-label={inline ? title : undefined}
      >
        {inline && projectId ? <HeaderBreadcrumb inline /> : title}
      </h1>
      {projectName && (
        <span className="min-w-0 font-mono text-xs text-control-light">
          {projectName}
        </span>
      )}
    </div>
  );
}

function PageLocation({
  items,
  inline,
}: {
  items: SidebarItem[];
  inline: boolean;
}) {
  const { t } = useTranslation();
  const { name = "", params } = useCurrentRoute();
  const previous = useContext(ReturnProjectContext).projectId;
  if (name === PROJECT_V1_ROUTE_DETAIL || name === WORKSPACE_ROUTE_LANDING) {
    return (
      <HomeLocation
        inline={inline}
        projectId={params.projectId as string | undefined}
      />
    );
  }
  const destination =
    name === ACCOUNT_ROUTE_TWO_FACTOR
      ? { name: ACCOUNT_ROUTE, title: t("settings.account.self") }
      : currentDestination(items, name);
  function detailLabel() {
    if (
      name === INSTANCE_ROUTE_CREATE ||
      name === PROJECT_V1_ROUTE_INSTANCE_CREATE
    ) {
      return t("common.add-instance");
    }
    if (name === ACCOUNT_ROUTE_TWO_FACTOR) return t("two-factor.self");
    if (params.planId === "create") return t("plan.create-plan");
    if (name === PROJECT_V1_ROUTE_GITOPS) return t("release.gitops-setup");
    if (name === PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE) {
      return t("project.masking-exemption.grant-exemption");
    }
    if (name.endsWith(".create")) return t("common.create");
    const id = params.planId ?? params.issueId ?? params.releaseId;
    if (id) return "#" + id;
    return (
      params.revisionId ??
      params.changelogId ??
      params.databaseName ??
      params.instanceId ??
      params.environmentName ??
      params.webhookResourceId ??
      params.databaseGroupName ??
      params.idpId ??
      params.sqlReviewPolicySlug
    );
  }
  const detail = detailLabel();
  const title =
    name === SETTING_ROUTE_WORKSPACE_GENERAL
      ? t("common.workspace-settings")
      : name === ACCOUNT_ROUTE
        ? t("settings.account.self")
        : name === WORKSPACE_ROUTE_MY_ISSUES
          ? t("issue.my-issues")
          : destination?.title;
  const scopeId =
    (params.projectId as string | undefined) ||
    (name === WORKSPACE_ROUTE_MY_ISSUES ? previous : undefined);
  const showScope = inline && scopeId;
  const nested = destination && detail && destination.name !== name;
  const LocationTag =
    !nested ||
    name === PROJECT_V1_ROUTE_DATABASE_DETAIL ||
    name === PROJECT_V1_ROUTE_GITOPS ||
    name === PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE ||
    name === PROJECT_V1_ROUTE_WEBHOOK_CREATE ||
    name === ACCOUNT_ROUTE_TWO_FACTOR
      ? "h1"
      : "div";
  return (
    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 text-sm leading-5 wrap-anywhere text-main">
      {showScope && <HeaderBreadcrumb inline projectId={scopeId} />}
      {title && (
        <LocationTag className="flex min-w-0 max-w-full items-center gap-2">
          {showScope && (
            <span aria-hidden="true" className="text-control-light">
              /
            </span>
          )}
          {nested ? (
            <>
              <RouterLink
                className="flex items-center text-control hover:underline max-md:min-h-11 max-md:min-w-11"
                to={{
                  name: destination.name,
                  params: params.projectId
                    ? { projectId: params.projectId }
                    : undefined,
                }}
              >
                {title}
              </RouterLink>
              <span aria-hidden="true" className="text-control-light">
                /
              </span>
              <span className="min-w-0 font-semibold">{detail}</span>
            </>
          ) : (
            <span className="font-semibold">{title}</span>
          )}
        </LocationTag>
      )}
    </div>
  );
}

function WorkspaceLocation({ inline }: { inline: boolean }) {
  return <PageLocation items={useWorkspaceNavigation()} inline={inline} />;
}
function ProjectLocation({ inline }: { inline: boolean }) {
  return <PageLocation items={useProjectNavigation()} inline={inline} />;
}
function subscribeToViewport(onStoreChange: () => void) {
  window.addEventListener("resize", onStoreChange);
  return () => window.removeEventListener("resize", onStoreChange);
}

function getWindowWidth() {
  return window.innerWidth;
}

export function DashboardHeader({
  sidebarHidden = false,
  onShowSidebar,
  showRef,
  mobileSidebarOpen = false,
  onOpenMobileSidebar,
}: DashboardHeaderProps) {
  const { t } = useTranslation();
  const width = useSyncExternalStore(
    subscribeToViewport,
    getWindowWidth,
    () => 1024
  );
  const mobile = width < 768;
  const compact = width < 1024;
  const inline = mobile || sidebarHidden;
  const Location = useCurrentRoute().params.projectId
    ? ProjectLocation
    : WorkspaceLocation;
  return (
    <div
      className={cn(
        navigationStyles.bar,
        "gap-2 border-b border-block-border bg-background px-3 py-1 md:px-6"
      )}
      data-label="bb-dashboard-header"
    >
      {mobile ? (
        <IconButton
          icon={Menu}
          size="lg"
          className="min-h-11 min-w-11"
          aria-label={t("common.open-mobile-sidebar")}
          aria-expanded={mobileSidebarOpen}
          aria-haspopup="dialog"
          onClick={(event) => onOpenMobileSidebar?.(event.currentTarget)}
        />
      ) : (
        sidebarHidden && (
          <IconButton
            ref={showRef}
            icon={PanelLeftOpen}
            tooltip
            aria-label={t("common.show-sidebar")}
            onClick={onShowSidebar}
          />
        )
      )}
      <Location inline={inline} />
      <div
        className={cn(
          "flex shrink-0 items-center gap-2",
          compact && "touch-ui:gap-6 touch-ui:px-2"
        )}
      >
        <SQLEditorButton
          size="sm"
          className={cn("touch-ui:hit-area", compact && "w-7 px-0")}
          appearance={compact ? "outline" : "secondary"}
          openInNewTab
          label={compact ? null : t("sql-editor.self")}
        />
        <AgentHelpButton
          size="sm"
          className="touch-ui:hit-area"
          appearance="outline"
          iconOnly={compact}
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
      </div>
    </div>
  );
}

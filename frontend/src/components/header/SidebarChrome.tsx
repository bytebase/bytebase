import { type ReactNode, useContext } from "react";
import { useTranslation } from "react-i18next";
import {
  ReturnProjectContext,
  SidebarVisibilityContext,
} from "@/app/dashboard-shell";
import { useCurrentRoute } from "@/app/router";
import {
  PROJECT_V1_ROUTE_DETAIL,
  WORKSPACE_ROUTE_CHOOSE_PROJECT,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router/handles";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { MyIssuesLink } from "@/components/SidebarNavigation";
import { Separator } from "@/components/ui/separator";
import { useWorkspace } from "@/hooks/useAppState";
import { HeaderBreadcrumb } from "./HeaderBreadcrumb";
import { ProfileMenuTrigger } from "./ProfileMenuTrigger";

function useBackProjectId() {
  const current = useCurrentRoute().params.projectId as string | undefined;
  const previous = useContext(ReturnProjectContext).projectId;
  return current || previous;
}

function WorkspaceContext() {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  return (
    <div className="shrink-0 px-2 py-1">
      <div className="text-xs text-control-light">{t("common.workspace")}</div>
      <div className="truncate text-sm font-medium" title={workspace?.title}>
        {workspace?.title}
      </div>
    </div>
  );
}

export function SidebarLogo() {
  const projectId = useBackProjectId();
  return (
    <BytebaseLogo
      className="h-8 max-w-36 max-md:h-11 max-md:[&>a]:py-1.5"
      redirect={
        projectId ? PROJECT_V1_ROUTE_DETAIL : WORKSPACE_ROUTE_CHOOSE_PROJECT
      }
      projectId={projectId}
    />
  );
}

export function SidebarChrome({
  visible,
  children,
}: {
  visible: boolean;
  children: ReactNode;
}) {
  const route = useCurrentRoute();
  const previous = useContext(ReturnProjectContext).projectId;
  const project =
    (route.params.projectId as string | undefined) ||
    (route.name === WORKSPACE_ROUTE_MY_ISSUES ? previous : undefined);
  return (
    <SidebarVisibilityContext.Provider value={visible}>
      {route.name !== WORKSPACE_ROUTE_CHOOSE_PROJECT && (
        <HeaderBreadcrumb projectId={project} />
      )}
      {!project && <WorkspaceContext />}
      {children}
      <Separator />
      {project && <MyIssuesLink />}
      {visible && <ProfileMenuTrigger sidebar projectContext={!!project} />}
    </SidebarVisibilityContext.Provider>
  );
}

import { ArrowLeft } from "lucide-react";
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
import { RouterLink } from "@/components/RouterLink";
import { Separator } from "@/components/ui/separator";
import { useProject } from "@/hooks/useAppState";
import { projectNamePrefix } from "@/lib/resourceName";
import { HeaderBreadcrumb } from "./HeaderBreadcrumb";
import { ProfileMenuTrigger } from "./ProfileMenuTrigger";

function useBackProjectId() {
  const current = useCurrentRoute().params.projectId as string | undefined;
  const previous = useContext(ReturnProjectContext).projectId;
  return current || previous;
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
  const { t } = useTranslation();
  const route = useCurrentRoute();
  const { projectId: previous, projectTitle: previousTitle } =
    useContext(ReturnProjectContext);
  const project =
    (route.params.projectId as string | undefined) ||
    (route.name === WORKSPACE_ROUTE_MY_ISSUES ? previous : undefined);
  const previousProject = useProject(
    !project && previous ? `${projectNamePrefix}${previous}` : ""
  );
  const backLabel = previous
    ? t("project.back-to", {
        project: previousProject?.title || previousTitle || previous,
      })
    : undefined;
  return (
    <SidebarVisibilityContext.Provider value={visible}>
      {route.name !== WORKSPACE_ROUTE_CHOOSE_PROJECT &&
        (!project && previous ? (
          <RouterLink
            to={{
              name: PROJECT_V1_ROUTE_DETAIL,
              params: { projectId: previous },
            }}
            title={backLabel}
            className="flex h-[34px] w-full min-w-0 shrink-0 items-center gap-1.5 rounded-xs border border-control-border bg-background px-2 text-left text-sm leading-5 font-medium text-main no-underline hover:bg-link-hover focus-visible:outline-indicator max-md:min-h-11"
          >
            <ArrowLeft
              aria-hidden="true"
              className="size-4 shrink-0 text-control-light"
            />
            <span className="min-w-0 flex-1 truncate">{backLabel}</span>
          </RouterLink>
        ) : (
          <HeaderBreadcrumb projectId={project} />
        ))}
      {children}
      <Separator />
      {visible && <ProfileMenuTrigger sidebar />}
    </SidebarVisibilityContext.Provider>
  );
}

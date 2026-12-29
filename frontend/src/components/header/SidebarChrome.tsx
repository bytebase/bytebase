import { ChevronLeft, GalleryHorizontalEnd } from "lucide-react";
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
import { MyIssuesLink } from "@/components/SidebarNavigation";
import { Separator } from "@/components/ui/separator";
import { useProject, useWorkspace } from "@/hooks/useAppState";
import { projectNamePrefix } from "@/lib/resourceName";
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
  const projectId = useBackProjectId();
  const project = useProject(
    projectId ? projectNamePrefix + projectId : undefined
  );
  const { title, duplicate, pending } = useContext(ReturnProjectContext);
  const projectTitle = title || project?.title || projectId;
  const Icon = projectId ? ChevronLeft : GalleryHorizontalEnd;
  const chooser = useCurrentRoute().name === WORKSPACE_ROUTE_CHOOSE_PROJECT;
  const label = projectId
    ? t("project.picker.back-to", {
        project: duplicate ? `${projectTitle} (${projectId})` : projectTitle,
      })
    : t("project.select");
  return (
    <div className="shrink-0">
      {!pending && (!chooser || projectId) && (
        <RouterLink
          className="flex min-h-8 items-center gap-1 rounded-xs px-1 text-sm text-control hover:bg-link-hover no-underline max-md:min-h-11"
          to={
            projectId
              ? { name: PROJECT_V1_ROUTE_DETAIL, params: { projectId } }
              : { name: WORKSPACE_ROUTE_CHOOSE_PROJECT }
          }
        >
          <Icon aria-hidden="true" className="size-4 shrink-0" />
          <span
            className="truncate"
            title={projectId && !duplicate ? `${label} (${projectId})` : label}
          >
            {label}
          </span>
        </RouterLink>
      )}
      <div className="px-2 py-1">
        <div className="text-xs text-control-light">
          {t("common.workspace")}
        </div>
        <div className="truncate text-sm font-medium" title={workspace?.title}>
          {workspace?.title}
        </div>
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
      {project ? (
        <HeaderBreadcrumb projectId={project} />
      ) : (
        <WorkspaceContext />
      )}
      {children}
      <Separator />
      {project && <MyIssuesLink />}
      {visible && <ProfileMenuTrigger sidebar projectContext={!!project} />}
    </SidebarVisibilityContext.Provider>
  );
}

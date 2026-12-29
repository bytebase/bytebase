import { type ReactNode, useContext } from "react";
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
      {children}
      <Separator />
      {project && <MyIssuesLink />}
      {visible && <ProfileMenuTrigger sidebar />}
    </SidebarVisibilityContext.Provider>
  );
}

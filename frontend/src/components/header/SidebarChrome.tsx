import type { ReactNode } from "react";
import { SidebarVisibilityContext } from "@/app/dashboard-shell";
import { useCurrentRoute } from "@/app/router";
import { WORKSPACE_ROUTE_LANDING } from "@/app/router/handles";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { MyIssuesLink } from "@/components/SidebarNavigation";
import { Separator } from "@/components/ui/separator";
import { useRecentVisit } from "@/hooks/useRecentVisit";
import { HeaderBreadcrumb } from "./HeaderBreadcrumb";
import { ProfileMenuTrigger } from "./ProfileMenuTrigger";

export function SidebarLogo() {
  return (
    <BytebaseLogo
      className="h-8 max-w-36 max-md:h-11 max-md:[&>a]:py-1.5"
      redirect={WORKSPACE_ROUTE_LANDING}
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
  const { record } = useRecentVisit();
  const project = useCurrentRoute().params.projectId;
  return (
    <SidebarVisibilityContext.Provider value={visible}>
      <HeaderBreadcrumb />
      {children}
      <Separator />
      {project && <MyIssuesLink record={record} />}
      {visible && <ProfileMenuTrigger sidebar />}
    </SidebarVisibilityContext.Provider>
  );
}

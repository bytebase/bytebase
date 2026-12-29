import {
  CircleDot,
  Database,
  House,
  ShieldCheck,
  Users,
  Workflow,
} from "lucide-react";
import { useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useCurrentRoute } from "@/app/router";
import {
  PROJECT_V1_ROUTE_ACCESS_GRANTS,
  PROJECT_V1_ROUTE_AUDIT_LOGS,
  PROJECT_V1_ROUTE_DATABASE_GROUPS,
  PROJECT_V1_ROUTE_DATABASES,
  PROJECT_V1_ROUTE_DETAIL,
  PROJECT_V1_ROUTE_GITOPS,
  PROJECT_V1_ROUTE_INSTANCES,
  PROJECT_V1_ROUTE_ISSUES,
  PROJECT_V1_ROUTE_MASKING_EXEMPTION,
  PROJECT_V1_ROUTE_MEMBERS,
  PROJECT_V1_ROUTE_PLAN_DETAIL,
  PROJECT_V1_ROUTE_PLANS,
  PROJECT_V1_ROUTE_RELEASES,
  PROJECT_V1_ROUTE_SERVICE_ACCOUNTS,
  PROJECT_V1_ROUTE_SETTINGS,
  PROJECT_V1_ROUTE_SQL_REVIEW,
  PROJECT_V1_ROUTE_SYNC_SCHEMA,
  PROJECT_V1_ROUTE_WEBHOOKS,
  PROJECT_V1_ROUTE_WORKLOAD_IDENTITIES,
} from "@/app/router/handles";
import { useRecentVisit } from "@/hooks/useRecentVisit";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import { type SidebarItem, SidebarNavigation } from "./SidebarNavigation";

export function useProjectNavigation(override?: string): SidebarItem[] {
  const { t } = useTranslation();
  const defaultProject = useAppStore((s) => s.serverInfo?.defaultProject ?? "");

  const sidebarRoute = useCurrentRoute();
  const sidebarProjectId =
    override ?? (sidebarRoute.params.projectId as string | undefined) ?? "";
  const sidebarProjectName = sidebarProjectId
    ? `${projectNamePrefix}${sidebarProjectId}`
    : "";
  const isDefault = !!defaultProject && sidebarProjectName === defaultProject;
  // Plan Detail serves both kinds of Plan; a GitOps Plan belongs to Releases.
  const sidebarPlanId = sidebarRoute.params.planId as string | undefined;
  const isGitOpsPlanDetail = useAppStore(
    (s) =>
      !!sidebarPlanId &&
      s.viewedPlan?.name === `${sidebarProjectName}/plans/${sidebarPlanId}` &&
      s.viewedPlan.isReleaseBacked
  );

  return useMemo(
    (): SidebarItem[] => [
      {
        title: t("common.home"),
        name: PROJECT_V1_ROUTE_DETAIL,
        icon: House,
      },
      {
        title: t("common.issues"),
        name: PROJECT_V1_ROUTE_ISSUES,
        icon: CircleDot,
        hide: isDefault,
      },
      {
        title: "CI/CD",
        id: "cicd",
        icon: Workflow,
        hide: isDefault,
        children: [
          {
            title: t("plan.plans"),
            name: PROJECT_V1_ROUTE_PLANS,
            inactiveRoutes: isGitOpsPlanDetail
              ? [PROJECT_V1_ROUTE_PLAN_DETAIL]
              : undefined,
          },
          {
            title: t("release.releases"),
            name: PROJECT_V1_ROUTE_RELEASES,
            activeRoutes: isGitOpsPlanDetail
              ? [PROJECT_V1_ROUTE_GITOPS, PROJECT_V1_ROUTE_PLAN_DETAIL]
              : [PROJECT_V1_ROUTE_GITOPS],
          },
          {
            title: t("sql-review.title"),
            name: PROJECT_V1_ROUTE_SQL_REVIEW,
          },
        ],
      },
      {
        id: "database",
        icon: Database,
        title: t("common.database"),
        children: [
          {
            title: t("common.instances"),
            name: PROJECT_V1_ROUTE_INSTANCES,
            hide: isDefault,
          },
          {
            title: t("common.databases"),
            name: PROJECT_V1_ROUTE_DATABASES,
          },
          {
            title: t("common.groups"),
            name: PROJECT_V1_ROUTE_DATABASE_GROUPS,
          },
          {
            title: t("database.sync-schema.title"),
            name: PROJECT_V1_ROUTE_SYNC_SCHEMA,
          },
        ],
      },
      {
        id: "data-access",
        icon: ShieldCheck,
        title: t("settings.sidebar.data-access"),
        hide: isDefault,
        children: [
          {
            title: t("sql-editor.access-grants"),
            name: PROJECT_V1_ROUTE_ACCESS_GRANTS,
          },
          {
            title: t("project.masking-exemption.self"),
            name: PROJECT_V1_ROUTE_MASKING_EXEMPTION,
          },
        ],
      },
      {
        id: "manage",
        icon: Users,
        title: t("common.manage"),
        hide: isDefault,
        children: [
          {
            title: t("common.members", { count: 2 }),
            name: PROJECT_V1_ROUTE_MEMBERS,
          },
          {
            title: t("settings.members.service-accounts"),
            name: PROJECT_V1_ROUTE_SERVICE_ACCOUNTS,
          },
          {
            title: t("settings.members.workload-identities"),
            name: PROJECT_V1_ROUTE_WORKLOAD_IDENTITIES,
          },
          {
            title: t("common.webhooks"),
            name: PROJECT_V1_ROUTE_WEBHOOKS,
          },
          {
            title: t("settings.sidebar.audit-log"),
            name: PROJECT_V1_ROUTE_AUDIT_LOGS,
          },
          {
            title: t("common.settings"),
            name: PROJECT_V1_ROUTE_SETTINGS,
          },
        ],
      },
    ],
    [t, isDefault, isGitOpsPlanDetail]
  );
}

export function ProjectSidebar({
  mobile = false,
  projectId: override,
}: {
  mobile?: boolean;
  projectId?: string;
}) {
  const items = useProjectNavigation(override);
  const route = useCurrentRoute();
  const projectId =
    override ?? (route.params.projectId as string | undefined) ?? "";
  const { record } = useRecentVisit();
  // Ensure the project is fetched into the store cache.
  // ProjectRouteGate also fetches it, but this guards against race conditions.
  useEffect(() => {
    if (projectId) {
      useAppStore
        .getState()
        .getOrFetchProjectByName(`${projectNamePrefix}${projectId}`, true);
    }
  }, [projectId]);

  return (
    <SidebarNavigation
      key={projectId}
      items={items}
      mobile={mobile}
      projectId={projectId}
      record={record}
    />
  );
}

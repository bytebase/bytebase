import {
  Boxes,
  Home,
  Inbox,
  Link,
  Settings,
  ShieldCheck,
  Users,
  Workflow,
} from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  DATABASE_ROUTE_DASHBOARD,
  ENVIRONMENT_V1_ROUTE_DASHBOARD,
  INSTANCE_ROUTE_DASHBOARD,
  PROJECT_V1_ROUTE_DASHBOARD,
  SETTING_ROUTE_WORKSPACE_GENERAL,
  SETTING_ROUTE_WORKSPACE_SUBSCRIPTION,
  WORKSPACE_ROUTE_AUDIT_LOG,
  WORKSPACE_ROUTE_CUSTOM_APPROVAL,
  WORKSPACE_ROUTE_DATA_CLASSIFICATION,
  WORKSPACE_ROUTE_EXPORT_DESTINATIONS,
  WORKSPACE_ROUTE_GLOBAL_MASKING,
  WORKSPACE_ROUTE_GROUPS,
  WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
  WORKSPACE_ROUTE_IM,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MCP,
  WORKSPACE_ROUTE_MEMBERS,
  WORKSPACE_ROUTE_MY_ISSUES,
  WORKSPACE_ROUTE_RISK_ASSESSMENT,
  WORKSPACE_ROUTE_ROLES,
  WORKSPACE_ROUTE_SEMANTIC_TYPES,
  WORKSPACE_ROUTE_SERVICE_ACCOUNTS,
  WORKSPACE_ROUTE_SQL_REVIEW,
  WORKSPACE_ROUTE_USERS,
  WORKSPACE_ROUTE_WORKLOAD_IDENTITIES,
} from "@/app/router/handles";
import { useIsSaaSMode, useWorkspace } from "@/hooks/useAppState";
import { type SidebarItem, SidebarNavigation } from "./SidebarNavigation";

export function useWorkspaceNavigation(): SidebarItem[] {
  const { t } = useTranslation();
  const isSaaSMode = useIsSaaSMode();
  const workspaceTitle = useWorkspace()?.title?.trim();

  return useMemo(
    (): SidebarItem[] => [
      {
        title: workspaceTitle || t("common.workspace-home"),
        description: workspaceTitle ? t("common.workspace-home") : undefined,
        icon: Home,
        name: WORKSPACE_ROUTE_LANDING,
      },
      {
        title: t("issue.my-issues"),
        name: WORKSPACE_ROUTE_MY_ISSUES,
        icon: Inbox,
      },
      {
        id: "resources",
        title: t("common.resources"),
        icon: Boxes,
        children: [
          { title: t("common.projects"), name: PROJECT_V1_ROUTE_DASHBOARD },
          { title: t("common.instances"), name: INSTANCE_ROUTE_DASHBOARD },
          { title: t("common.databases"), name: DATABASE_ROUTE_DASHBOARD },
          {
            title: t("common.environments"),
            name: ENVIRONMENT_V1_ROUTE_DASHBOARD,
          },
        ],
      },
      {
        title: t("settings.sidebar.iam-and-admin"),
        id: "iam",
        icon: Users,
        children: [
          {
            title: t("common.users"),
            name: WORKSPACE_ROUTE_USERS,
            hide: isSaaSMode,
          },
          {
            title: t("settings.members.service-accounts"),
            name: WORKSPACE_ROUTE_SERVICE_ACCOUNTS,
            hide: isSaaSMode,
          },
          {
            title: t("settings.members.workload-identities"),
            name: WORKSPACE_ROUTE_WORKLOAD_IDENTITIES,
            hide: isSaaSMode,
          },
          {
            title: t("settings.sidebar.members"),
            name: WORKSPACE_ROUTE_MEMBERS,
          },
          {
            title: t("settings.members.groups.self"),
            name: WORKSPACE_ROUTE_GROUPS,
          },
          {
            title: t("settings.sidebar.custom-roles"),
            name: WORKSPACE_ROUTE_ROLES,
          },
          {
            title: t("settings.sidebar.sso"),
            name: WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
            hide: isSaaSMode,
          },
          {
            title: t("settings.sidebar.audit-log"),
            name: WORKSPACE_ROUTE_AUDIT_LOG,
          },
        ],
      },
      {
        title: "CI/CD",
        id: "cicd",
        icon: Workflow,
        children: [
          {
            title: t("sql-review.title"),
            name: WORKSPACE_ROUTE_SQL_REVIEW,
          },
          {
            title: t("custom-approval.risk.self"),
            name: WORKSPACE_ROUTE_RISK_ASSESSMENT,
          },
          {
            title: t("custom-approval.self"),
            name: WORKSPACE_ROUTE_CUSTOM_APPROVAL,
          },
        ],
      },
      {
        title: t("settings.sidebar.data-access"),
        id: "data-access",
        icon: ShieldCheck,
        children: [
          {
            title: t("settings.sensitive-data.semantic-types.self"),
            name: WORKSPACE_ROUTE_SEMANTIC_TYPES,
          },
          {
            title: t("settings.sidebar.data-classification"),
            name: WORKSPACE_ROUTE_DATA_CLASSIFICATION,
          },
          {
            title: t("settings.sidebar.global-masking"),
            name: WORKSPACE_ROUTE_GLOBAL_MASKING,
          },
        ],
      },
      {
        title: t("settings.sidebar.integration"),
        id: "integration",
        icon: Link,
        children: [
          {
            title: t("settings.sidebar.im-integration"),
            name: WORKSPACE_ROUTE_IM,
          },
          {
            title: t("settings.sidebar.mcp"),
            name: WORKSPACE_ROUTE_MCP,
          },
          {
            title: t("settings.sidebar.export-destinations"),
            name: WORKSPACE_ROUTE_EXPORT_DESTINATIONS,
          },
        ],
      },
      {
        title: t("common.settings"),
        id: "settings",
        icon: Settings,
        children: [
          {
            title: t("settings.sidebar.general"),
            name: SETTING_ROUTE_WORKSPACE_GENERAL,
          },
          {
            title: t("settings.sidebar.subscription"),
            name: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION,
          },
        ],
      },
    ],
    [t, isSaaSMode, workspaceTitle]
  );
}

export function DashboardSidebar({ mobile = false }: { mobile?: boolean }) {
  const items = useWorkspaceNavigation();
  return <SidebarNavigation items={items} mobile={mobile} />;
}

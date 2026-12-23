import {
  ChevronDown,
  ChevronRight,
  CircleDot,
  Database,
  House,
  Settings,
  ShieldCheck,
  Users,
  Workflow,
} from "lucide-react";
import type { ElementType } from "react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router, useCurrentRoute } from "@/app/router";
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
import { RouterLink } from "@/components/RouterLink";
import { Button, buttonVariants } from "@/components/ui/button";
import { useRecentVisit } from "@/hooks/useRecentVisit";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface SidebarItem {
  title: string;
  path?: string;
  icon?: ElementType;
  hide?: boolean;
  type: "div";
  expand?: boolean;
  children?: SidebarItem[];
  // Routes outside `path` that also highlight this item, and routes under
  // `path` that do not.
  activeRoutes?: string[];
  inactiveRoutes?: string[];
}

// ---------------------------------------------------------------------------
// Active-route detection
// ---------------------------------------------------------------------------

const matchesRoute = (route: string | undefined, currentRouteName: string) =>
  !!route &&
  (route === currentRouteName || currentRouteName.startsWith(`${route}.`));

function getItemClass(item: SidebarItem, currentRouteName: string): string[] {
  const isActive =
    !item.inactiveRoutes?.some((route) =>
      matchesRoute(route, currentRouteName)
    ) &&
    [item.path, ...(item.activeRoutes ?? [])].some((route) =>
      matchesRoute(route, currentRouteName)
    );
  if (isActive) {
    return ["router-link-active", "bg-link-hover", "font-medium"];
  }
  return [];
}

// ---------------------------------------------------------------------------
// Sidebar item list builder
// ---------------------------------------------------------------------------

function useSidebarItems(): SidebarItem[] {
  const { t } = useTranslation();
  const defaultProject = useAppStore((s) => s.serverInfo?.defaultProject ?? "");

  const sidebarRoute = useCurrentRoute();
  const sidebarProjectId =
    (sidebarRoute.params.projectId as string | undefined) ?? "";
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
        path: PROJECT_V1_ROUTE_DETAIL,
        icon: House,
        type: "div",
      },
      {
        title: t("common.issues"),
        path: PROJECT_V1_ROUTE_ISSUES,
        icon: CircleDot,
        type: "div",
        hide: isDefault,
      },
      {
        title: "CI/CD",
        icon: Workflow,
        type: "div",
        expand: true,
        hide: isDefault,
        children: [
          {
            title: t("plan.plans"),
            path: PROJECT_V1_ROUTE_PLANS,
            type: "div",
            inactiveRoutes: isGitOpsPlanDetail
              ? [PROJECT_V1_ROUTE_PLAN_DETAIL]
              : undefined,
          },
          {
            title: t("release.releases"),
            path: PROJECT_V1_ROUTE_RELEASES,
            type: "div",
            activeRoutes: isGitOpsPlanDetail
              ? [PROJECT_V1_ROUTE_GITOPS, PROJECT_V1_ROUTE_PLAN_DETAIL]
              : [PROJECT_V1_ROUTE_GITOPS],
          },
          {
            title: t("sql-review.title"),
            path: PROJECT_V1_ROUTE_SQL_REVIEW,
            type: "div",
          },
        ],
      },
      {
        title: t("common.database"),
        icon: Database,
        type: "div",
        expand: true,
        children: [
          {
            title: t("common.instances"),
            path: PROJECT_V1_ROUTE_INSTANCES,
            type: "div",
            hide: isDefault,
          },
          {
            title: t("common.databases"),
            path: PROJECT_V1_ROUTE_DATABASES,
            type: "div",
          },
          {
            title: t("common.groups"),
            path: PROJECT_V1_ROUTE_DATABASE_GROUPS,
            type: "div",
          },
          {
            title: t("database.sync-schema.title"),
            path: PROJECT_V1_ROUTE_SYNC_SCHEMA,
            type: "div",
          },
        ],
      },
      {
        title: t("settings.sidebar.data-access"),
        icon: ShieldCheck,
        type: "div",
        hide: isDefault,
        expand: true,
        children: [
          {
            title: t("sql-editor.access-grants"),
            path: PROJECT_V1_ROUTE_ACCESS_GRANTS,
            type: "div",
          },
          {
            title: t("project.masking-exemption.self"),
            path: PROJECT_V1_ROUTE_MASKING_EXEMPTION,
            type: "div",
          },
        ],
      },
      {
        title: t("common.manage"),
        icon: Users,
        type: "div",
        hide: isDefault,
        expand: true,
        children: [
          {
            title: t("common.members", { count: 2 }),
            path: PROJECT_V1_ROUTE_MEMBERS,
            type: "div",
          },
          {
            title: t("settings.members.service-accounts"),
            path: PROJECT_V1_ROUTE_SERVICE_ACCOUNTS,
            type: "div",
          },
          {
            title: t("settings.members.workload-identities"),
            path: PROJECT_V1_ROUTE_WORKLOAD_IDENTITIES,
            type: "div",
          },
          {
            title: t("common.webhooks"),
            path: PROJECT_V1_ROUTE_WEBHOOKS,
            type: "div",
          },
          {
            title: t("settings.sidebar.audit-log"),
            path: PROJECT_V1_ROUTE_AUDIT_LOGS,
            type: "div",
          },
        ],
      },
      {
        title: t("common.settings"),
        icon: Settings,
        path: PROJECT_V1_ROUTE_SETTINGS,
        type: "div",
        hide: isDefault,
      },
    ],
    [t, isDefault, isGitOpsPlanDetail]
  );
}

// ---------------------------------------------------------------------------
// Filter logic
// ---------------------------------------------------------------------------

function filterSidebarList(items: SidebarItem[]): SidebarItem[] {
  return items
    .map((item) => ({
      ...item,
      children: (item.children ?? []).filter((child) => !child.hide),
    }))
    .filter((item) => {
      if (item.hide) return false;
      if (item.children && item.children.length > 0) return true;
      return !!item.path;
    });
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

const parentRouteClass = buttonVariants({
  appearance: "secondary",
  size: "md",
  className:
    "group h-auto min-h-9 w-full shrink-0 justify-start gap-2 text-left text-sm leading-5 font-normal text-main hover:bg-link-hover",
});
const childRouteClass =
  "group flex w-full items-center pl-9 pr-3 py-1 outline-item mb-0.5 rounded-xs whitespace-nowrap font-normal text-control";

export function ProjectSidebar() {
  const { t } = useTranslation();
  const rawItems = useSidebarItems();
  const filteredItems = useMemo(() => filterSidebarList(rawItems), [rawItems]);

  const route = useCurrentRoute();
  const currentRouteName = route.name?.toString() ?? "";
  const projectId = (route.params.projectId as string | undefined) ?? "";

  const { record } = useRecentVisit();
  const recordVisitRef = useRef(record);
  recordVisitRef.current = record;

  // Ensure the project is fetched into the store cache.
  // ProjectRouteGate also fetches it, but this guards against race conditions.
  useEffect(() => {
    if (projectId) {
      useAppStore
        .getState()
        .getOrFetchProjectByName(`${projectNamePrefix}${projectId}`, true);
    }
  }, [projectId]);

  // -- Expand / collapse state -----------------------------------------------
  const [expandedSet, setExpandedSet] = useState<Set<string>>(new Set());
  const manualToggledRef = useRef<Set<string>>(new Set());
  const autoExpandedRef = useRef<Set<string>>(new Set());
  const prevFilteredRef = useRef<SidebarItem[] | null>(null);

  const expandForActiveRoute = useCallback(
    (items: SidebarItem[]) => {
      setExpandedSet((prev) => {
        const next = new Set(prev);

        for (const key of autoExpandedRef.current) {
          next.delete(key);
        }
        autoExpandedRef.current.clear();

        for (let i = 0; i < items.length; i++) {
          const item = items[i];
          const key = `${i}`;
          if (!item.children || item.children.length === 0) continue;
          if (manualToggledRef.current.has(key)) continue;
          if (item.expand) {
            next.add(key);
            continue;
          }
          const hasActiveChild = item.children.some(
            (child) => getItemClass(child, currentRouteName).length > 0
          );
          if (hasActiveChild && !next.has(key)) {
            next.add(key);
            autoExpandedRef.current.add(key);
          }
        }

        return next;
      });
    },
    [currentRouteName]
  );

  useEffect(() => {
    if (prevFilteredRef.current !== filteredItems) {
      prevFilteredRef.current = filteredItems;
      manualToggledRef.current.clear();
      autoExpandedRef.current.clear();
      setExpandedSet(new Set());
    }
  }, [filteredItems]);

  useEffect(() => {
    expandForActiveRoute(filteredItems);
  }, [currentRouteName, filteredItems, expandForActiveRoute]);

  // -- Navigation ------------------------------------------------------------

  const onGroupClick = useCallback((item: SidebarItem, key: string) => {
    if (item.children && item.children.length > 0) {
      manualToggledRef.current.add(key);
      autoExpandedRef.current.delete(key);
      setExpandedSet((prev) => {
        const next = new Set(prev);
        if (next.has(key)) {
          next.delete(key);
        } else {
          next.add(key);
        }
        return next;
      });
    }
  }, []);

  const recordItemVisit = useCallback(
    (path: string) => {
      const route = router.resolve({
        name: path,
        params: { projectId },
      });
      recordVisitRef.current?.(route.fullPath);
    },
    [projectId]
  );

  // -- Render ----------------------------------------------------------------

  const renderChildren = (children: SidebarItem[], parentIndex: number) => {
    return (
      <div className="flex flex-col gap-y-1 mt-1">
        {children.map((child, j) => {
          const classes = getItemClass(child, currentRouteName);
          if (child.path) {
            return (
              <RouterLink
                key={`${parentIndex}-${j}`}
                to={{
                  name: child.path,
                  params: { projectId },
                }}
                className={cn(
                  childRouteClass,
                  "cursor-pointer no-underline",
                  classes
                )}
                aria-current={classes.length > 0 ? "page" : undefined}
                title={child.title}
                onClick={() => recordItemVisit(child.path!)}
              >
                <span className="truncate">{child.title}</span>
              </RouterLink>
            );
          }
          return null;
        })}
      </div>
    );
  };

  const renderItem = (item: SidebarItem, index: number) => {
    const key = `${index}`;
    const Icon = item.icon;
    const hasChildren = item.children && item.children.length > 0;
    const isExpanded = expandedSet.has(key);

    // Leaf item (no children) — navigable
    if (!hasChildren && item.path) {
      const classes = getItemClass(item, currentRouteName);
      return (
        <RouterLink
          key={index}
          to={{
            name: item.path,
            params: { projectId },
          }}
          className={cn(parentRouteClass, "no-underline", classes)}
          aria-current={classes.length > 0 ? "page" : undefined}
          title={item.title}
          onClick={() => recordItemVisit(item.path!)}
        >
          {Icon && (
            <Icon
              className="size-4 shrink-0 text-control-light"
              aria-hidden="true"
            />
          )}
          <span className="truncate">{item.title}</span>
        </RouterLink>
      );
    }

    // Group item with children
    const classes = getItemClass(item, currentRouteName);
    return (
      <div key={index}>
        <Button
          type="button"
          size="md"
          appearance="secondary"
          className={cn(parentRouteClass, classes)}
          title={item.title}
          aria-expanded={isExpanded}
          onClick={() => onGroupClick(item, key)}
        >
          {Icon && (
            <Icon
              className="size-4 shrink-0 text-control-light"
              aria-hidden="true"
            />
          )}
          <span className="min-w-0 flex-1 truncate">{item.title}</span>
          {hasChildren && (
            <span className="shrink-0 text-control-light">
              {isExpanded ? (
                <ChevronDown className="w-4 h-4" />
              ) : (
                <ChevronRight className="w-4 h-4" />
              )}
            </span>
          )}
        </Button>
        {hasChildren && isExpanded && renderChildren(item.children!, index)}
      </div>
    );
  };

  return (
    <nav
      aria-label={t("common.navigation")}
      className="flex-1 flex flex-col overflow-y-hidden border-r border-block-border"
    >
      <div className="flex flex-1 flex-col gap-y-1 overflow-y-auto pt-3 pb-4">
        {filteredItems.map((item, i) => renderItem(item, i))}
      </div>
    </nav>
  );
}

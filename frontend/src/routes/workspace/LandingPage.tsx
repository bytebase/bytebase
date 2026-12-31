import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  CircleDot,
  Database,
  GalleryHorizontalEnd,
  GripVertical,
  Layers,
  Link,
  Settings,
  ShieldCheck,
  SquareStack,
  Users,
  Workflow,
} from "lucide-react";
import {
  type DragEvent,
  type FC,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import {
  databaseServiceClientConnect,
  instanceServiceClientConnect,
  projectServiceClientConnect,
} from "@/api";
import { silentContextKey } from "@/api/context-key";
import { router } from "@/app/router";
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
  WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
  WORKSPACE_ROUTE_IM,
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
import { RouterLink } from "@/components/RouterLink";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { IconButton } from "@/components/ui/icon-button";
import { QuickLinkButton, QuickLinkLink } from "@/components/ui/quick-link";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import {
  useOptionalCurrentUser,
  usePlanFeature,
  useServerState,
  useWorkspace,
  useWorkspacePermission,
} from "@/hooks/useAppState";
import { useRecentVisit } from "@/hooks/useRecentVisit";
import { LandingAgentComposer } from "@/modules/agent/components/LandingAgentComposer";
import { getLandingStarterIds } from "@/modules/agent/logic/landingStarters";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import { UNKNOWN_PROJECT_NAME } from "@/types";
import { ListDatabasesRequestSchema } from "@/types/proto-es/v1/database_service_pb";
import { ListInstancesRequestSchema } from "@/types/proto-es/v1/instance_service_pb";
import {
  type Project,
  SearchProjectsRequestSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { extractProjectResourceName, storageKeyQuickAccess } from "@/utils";
import { isSaaSOrDev } from "@/utils/featureGates";
import { WorkspaceIssuePreviews } from "./WorkspaceIssuePreviews";
import { WorkspaceLandingGettingStarted } from "./WorkspaceLandingGettingStarted";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface QuickLinkDef {
  id: string;
  title?: string;
  route?: string;
  icon: FC<{ className?: string }>;
}

// ---------------------------------------------------------------------------
// Build the full quick-link catalogue
// ---------------------------------------------------------------------------

function useFullQuickLinkList(): QuickLinkDef[] {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();

  return useMemo(() => {
    // Two special items always first
    const list: QuickLinkDef[] = [
      {
        id: "visit-projects",
        title: t("landing.quick-link.visit-prjects"),
        route: PROJECT_V1_ROUTE_DASHBOARD,
        icon: GalleryHorizontalEnd,
      },
      {
        id: "visit-issues",
        title: t("landing.quick-link.visit-issues"),
        icon: CircleDot,
      },
    ];

    // Sidebar route items (flattened, excluding landing itself)
    const sidebarItems: {
      id: string;
      titleKey: string;
      icon: FC<{ className?: string }>;
      hide?: boolean;
    }[] = [
      {
        id: PROJECT_V1_ROUTE_DASHBOARD,
        titleKey: "common.projects",
        icon: GalleryHorizontalEnd,
      },
      {
        id: INSTANCE_ROUTE_DASHBOARD,
        titleKey: "common.instances",
        icon: Layers,
      },
      {
        id: DATABASE_ROUTE_DASHBOARD,
        titleKey: "common.databases",
        icon: Database,
      },
      {
        id: ENVIRONMENT_V1_ROUTE_DASHBOARD,
        titleKey: "common.environments",
        icon: SquareStack,
      },
      // IAM & Admin
      {
        id: WORKSPACE_ROUTE_USERS,
        titleKey: isSaaSMode
          ? "settings.sidebar.members-and-groups"
          : "settings.sidebar.users-and-groups",
        icon: Users,
      },
      {
        id: WORKSPACE_ROUTE_SERVICE_ACCOUNTS,
        titleKey: "settings.members.service-accounts",
        icon: Users,
        hide: isSaaSMode,
      },
      {
        id: WORKSPACE_ROUTE_WORKLOAD_IDENTITIES,
        titleKey: "settings.members.workload-identities",
        icon: Users,
        hide: isSaaSMode,
      },
      {
        id: WORKSPACE_ROUTE_MEMBERS,
        titleKey: "settings.sidebar.members",
        icon: Users,
        hide: isSaaSMode,
      },
      {
        id: WORKSPACE_ROUTE_ROLES,
        titleKey: "settings.sidebar.custom-roles",
        icon: Users,
      },
      {
        id: WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
        titleKey: "settings.sidebar.sso",
        icon: Users,
        hide: isSaaSMode,
      },
      {
        id: WORKSPACE_ROUTE_AUDIT_LOG,
        titleKey: "settings.sidebar.audit-log",
        icon: Users,
      },
      // CI/CD
      {
        id: WORKSPACE_ROUTE_SQL_REVIEW,
        titleKey: "sql-review.title",
        icon: Workflow,
      },
      {
        id: WORKSPACE_ROUTE_RISK_ASSESSMENT,
        titleKey: "custom-approval.risk.self",
        icon: Workflow,
      },
      {
        id: WORKSPACE_ROUTE_CUSTOM_APPROVAL,
        titleKey: "custom-approval.self",
        icon: Workflow,
      },
      // Data Access
      {
        id: WORKSPACE_ROUTE_SEMANTIC_TYPES,
        titleKey: "settings.sensitive-data.semantic-types.self",
        icon: ShieldCheck,
      },
      {
        id: WORKSPACE_ROUTE_DATA_CLASSIFICATION,
        titleKey: "settings.sidebar.data-classification",
        icon: ShieldCheck,
      },
      {
        id: WORKSPACE_ROUTE_GLOBAL_MASKING,
        titleKey: "settings.sidebar.global-masking",
        icon: ShieldCheck,
      },
      // Integration
      {
        id: WORKSPACE_ROUTE_IM,
        titleKey: "settings.sidebar.im-integration",
        icon: Link,
      },
      {
        id: WORKSPACE_ROUTE_MCP,
        titleKey: "settings.sidebar.mcp",
        icon: Link,
      },
      {
        id: WORKSPACE_ROUTE_EXPORT_DESTINATIONS,
        titleKey: "settings.sidebar.export-destinations",
        icon: Link,
      },
      // Settings
      {
        id: SETTING_ROUTE_WORKSPACE_GENERAL,
        titleKey: "settings.sidebar.general",
        icon: Settings,
      },
      {
        id: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION,
        titleKey: "settings.sidebar.subscription",
        icon: Settings,
      },
    ];

    for (const item of sidebarItems) {
      if (item.hide) continue;
      list.push({
        id: item.id,
        title: t(item.titleKey),
        route: item.id,
        icon: item.icon,
      });
    }

    return list;
  }, [t, isSaaSMode]);
}

// ---------------------------------------------------------------------------
// localStorage-backed quick-access config
// ---------------------------------------------------------------------------

const DEFAULT_CONFIG = [
  PROJECT_V1_ROUTE_DASHBOARD,
  WORKSPACE_ROUTE_USERS,
  WORKSPACE_ROUTE_SQL_REVIEW,
  SETTING_ROUTE_WORKSPACE_GENERAL,
];

function useQuickAccessConfig(email: string) {
  const key = storageKeyQuickAccess(email);

  const read = useCallback((): string[] => {
    try {
      const raw = localStorage.getItem(key);
      if (raw) return JSON.parse(raw);
    } catch {
      // ignore
    }
    return [...DEFAULT_CONFIG];
  }, [key]);

  const [config, setConfig] = useState<string[]>(read);

  // Sync when email (and thus key) changes
  useEffect(() => {
    setConfig(read());
  }, [read]);

  const persist = useCallback(
    (next: string[]) => {
      setConfig(next);
      localStorage.setItem(key, JSON.stringify(next));
    },
    [key]
  );

  return { config, setConfig: persist };
}

// ---------------------------------------------------------------------------
// Last visited project
// ---------------------------------------------------------------------------

function useLastVisitedProject() {
  const { lastVisitProjectPath } = useRecentVisit();
  const [project, setProject] = useState<Project | undefined>();

  useEffect(() => {
    if (!lastVisitProjectPath) {
      setProject(undefined);
      return;
    }

    const projectName = `${projectNamePrefix}${extractProjectResourceName(lastVisitProjectPath)}`;
    let cancelled = false;
    useAppStore
      .getState()
      .getOrFetchProjectByName(projectName)
      .then((p) => {
        if (cancelled) return;
        setProject(p.name === UNKNOWN_PROJECT_NAME ? undefined : p);
      })
      .catch(() => {
        if (!cancelled) setProject(undefined);
      });
    return () => {
      cancelled = true;
    };
  }, [lastVisitProjectPath]);

  return {
    project:
      lastVisitProjectPath &&
      project?.name ===
        `${projectNamePrefix}${extractProjectResourceName(lastVisitProjectPath)}`
        ? project
        : undefined,
    projectPath: lastVisitProjectPath,
  };
}

// ---------------------------------------------------------------------------
// Config Drawer
// ---------------------------------------------------------------------------

function ConfigSheet({
  open,
  onClose,
  fullList,
  config,
  setConfig,
}: {
  open: boolean;
  onClose: () => void;
  fullList: QuickLinkDef[];
  config: string[];
  setConfig: (c: string[]) => void;
}) {
  const { t } = useTranslation();

  const dragItem = useRef<number | null>(null);
  const dragOver = useRef<number | null>(null);

  const selected = useMemo(
    () =>
      config
        .map((id) => fullList.find((l) => l.id === id))
        .filter(Boolean) as QuickLinkDef[],
    [config, fullList]
  );

  const unselected = useMemo(
    () => fullList.filter((l) => !config.includes(l.id)),
    [config, fullList]
  );

  const handleDragStart = (index: number) => {
    dragItem.current = index;
  };

  const handleDragEnter = (index: number) => {
    dragOver.current = index;
  };

  const reorder = (from: number, to: number) => {
    if (to < 0 || to >= selected.length || from === to) return;
    // Reorder using the filtered selected IDs, not raw config indices,
    // so stale/hidden IDs in config don't cause index mismatches.
    const selectedIds = selected.map((s) => s.id);
    const [removed] = selectedIds.splice(from, 1);
    selectedIds.splice(to, 0, removed);
    setConfig(selectedIds);
  };

  const handleDragEnd = () => {
    if (dragItem.current === null || dragOver.current === null) return;
    reorder(dragItem.current, dragOver.current);
    dragItem.current = null;
    dragOver.current = null;
  };

  const uncheck = (id: string) => {
    setConfig(config.filter((c) => c !== id));
  };

  const check = (id: string) => {
    setConfig([...config, id]);
  };

  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="narrow">
        <SheetHeader>
          <SheetTitle>{t("landing.quick-link.manage")}</SheetTitle>
        </SheetHeader>
        <SheetBody className="px-2 py-2">
          {selected.map((item, i) => (
            <div
              key={item.id}
              draggable
              onDragStart={() => handleDragStart(i)}
              onDragEnter={() => handleDragEnter(i)}
              onDragEnd={handleDragEnd}
              onDragOver={(e: DragEvent) => e.preventDefault()}
              className="flex min-w-0 items-center justify-between gap-2 rounded-sm p-2 hover:bg-control-bg cursor-grab"
            >
              <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  checked={true}
                  aria-label={item.title ?? item.id}
                  disabled={selected.length <= 1}
                  onCheckedChange={(checked) => !checked && uncheck(item.id)}
                />
                <item.icon className="size-5 shrink-0 text-control-light" />
                <span className="min-w-0 break-words">{item.title}</span>
              </label>
              <div className="flex shrink-0 items-center gap-2">
                <IconButton
                  type="button"
                  icon={ArrowUp}
                  size="md"
                  tooltip
                  aria-label={t("landing.quick-link.move-up", {
                    name: item.title ?? item.id,
                  })}
                  disabled={i === 0}
                  onClick={() => reorder(i, i - 1)}
                />
                <IconButton
                  type="button"
                  icon={ArrowDown}
                  size="md"
                  tooltip
                  aria-label={t("landing.quick-link.move-down", {
                    name: item.title ?? item.id,
                  })}
                  disabled={i === selected.length - 1}
                  onClick={() => reorder(i, i + 1)}
                />
                <GripVertical className="size-5 shrink-0 text-control-light" />
              </div>
            </div>
          ))}

          {unselected.length > 0 && (
            <div className="my-2 border-t border-control-border" />
          )}

          {unselected.map((item) => (
            <label
              key={item.id}
              className="flex min-w-0 cursor-pointer items-center gap-2 rounded-sm p-2 text-sm hover:bg-control-bg"
            >
              <Checkbox
                checked={false}
                aria-label={item.title ?? item.id}
                onCheckedChange={(checked) => checked && check(item.id)}
              />
              <item.icon className="size-5 shrink-0 text-control-light" />
              <span className="min-w-0 break-words">{item.title}</span>
            </label>
          ))}
        </SheetBody>
      </SheetContent>
    </Sheet>
  );
}

// ---------------------------------------------------------------------------
// LandingPage
// ---------------------------------------------------------------------------

export function LandingPage(_: Record<string, never> = {}) {
  const { t } = useTranslation();
  const hasAuditLogFeature = usePlanFeature(PlanFeature.FEATURE_AUDIT_LOG);
  const [showConfigDrawer, setShowConfigDrawer] = useState(false);
  const workspace = useWorkspace();
  const aiEnabled = useAppStore((state) => state.serverInfo?.aiEnabled);

  const currentUser = useOptionalCurrentUser();
  const email = currentUser?.email ?? "";
  const { isSaaSMode, version, changelogURL } = useServerState();
  const landingAgentEnabled = isSaaSOrDev(isSaaSMode);
  const canSearchAuditLogs = useWorkspacePermission("bb.auditLogs.search");
  const canListWorkspaceInstances = useWorkspacePermission("bb.instances.list");
  const canListWorkspaceDatabases = useWorkspacePermission("bb.databases.list");
  const [setupResources, setSetupResources] = useState<
    "loading" | "present" | "empty" | "unknown"
  >("loading");

  const fullList = useFullQuickLinkList();
  const { config, setConfig } = useQuickAccessConfig(email);
  const { project: lastProject, projectPath: lastVisitProjectPath } =
    useLastVisitedProject();

  const quickLinkList = useMemo(
    () =>
      config
        .map((id) => fullList.find((l) => l.id === id))
        .filter(Boolean) as QuickLinkDef[],
    [config, fullList]
  );

  const handleClick = useCallback((link: QuickLinkDef) => {
    if (link.route) {
      router.push({ name: link.route });
      return;
    }
    if (link.id === "visit-issues") {
      router.push({ name: WORKSPACE_ROUTE_MY_ISSUES });
    }
  }, []);

  useEffect(() => {
    if (!landingAgentEnabled || !aiEnabled || !workspace?.name) {
      setSetupResources("unknown");
      return;
    }
    let active = true;
    setSetupResources("loading");
    const hasProject = projectServiceClientConnect
      .searchProjects(
        create(SearchProjectsRequestSchema, {
          filter: 'exclude_default == true && state == "ACTIVE"',
          pageSize: 1,
          orderBy: "title",
          showDeleted: false,
        }),
        { contextValues: createContextValues().set(silentContextKey, true) }
      )
      .then(({ projects }) => projects.length > 0);
    const hasInstance = canListWorkspaceInstances
      ? instanceServiceClientConnect
          .listInstances(
            create(ListInstancesRequestSchema, {
              pageSize: 1,
              showDeleted: false,
            }),
            { contextValues: createContextValues().set(silentContextKey, true) }
          )
          .then(({ instances }) => instances.length > 0)
      : undefined;
    const hasDatabase = canListWorkspaceDatabases
      ? databaseServiceClientConnect
          .listDatabases(
            create(ListDatabasesRequestSchema, {
              parent: workspace.name,
              pageSize: 1,
              showDeleted: false,
            }),
            { contextValues: createContextValues().set(silentContextKey, true) }
          )
          .then(({ databases }) => databases.length > 0)
      : undefined;
    void Promise.allSettled([hasProject, hasInstance, hasDatabase]).then(
      (results) => {
        if (!active) return;
        if (
          results.some(
            (result) => result.status === "fulfilled" && result.value
          )
        ) {
          setSetupResources("present");
        } else if (
          results.every(
            (result) => result.status === "fulfilled" && result.value === false
          )
        ) {
          setSetupResources("empty");
        } else {
          setSetupResources("unknown");
        }
      }
    );
    return () => {
      active = false;
    };
  }, [
    aiEnabled,
    canListWorkspaceDatabases,
    canListWorkspaceInstances,
    landingAgentEnabled,
    workspace?.name,
  ]);

  const landingStarterIds = getLandingStarterIds({
    scope: "workspace",
    setupResources,
    canViewRecentActivity: hasAuditLogFeature && canSearchAuditLogs,
  });

  return (
    <>
      <WorkspacePageLayout>
        <div className="mx-auto flex w-full max-w-200 min-w-0 flex-col gap-y-6 md:gap-y-8 md:pt-8">
          {landingAgentEnabled && aiEnabled && workspace?.name && (
            <section className="flex flex-col gap-4">
              <h2 className="text-center text-2xl font-semibold text-main">
                {t("landing.task-heading")}
              </h2>
              <LandingAgentComposer
                key={workspace.name}
                contextName={workspace.name}
                contextTitle={workspace.title}
                workspaceName={workspace.name}
                placeholder={t("landing.ai-placeholder")}
                starterIds={landingStarterIds}
              />
            </section>
          )}
          <WorkspaceLandingGettingStarted />
          {currentUser?.name && workspace?.name && (
            <WorkspaceIssuePreviews
              key={workspace.name + ":" + currentUser.name}
              memberName={currentUser.name}
              memberEmail={currentUser.email}
            />
          )}
          {lastProject && lastVisitProjectPath && (
            <section className="min-w-0 flex flex-col gap-3">
              <h2 className="text-base font-semibold text-main">
                {t("landing.resume")}
              </h2>
              <RouterLink
                to={{ path: lastVisitProjectPath }}
                className="outline-item flex min-w-0 items-center gap-3 rounded-sm border border-block-border px-3 py-3 text-main no-underline hover:bg-control-bg"
              >
                <GalleryHorizontalEnd
                  aria-hidden="true"
                  className="size-4 shrink-0 text-control-light"
                />
                <span className="min-w-0 flex-1 wrap-anywhere text-sm font-medium">
                  {lastProject.title}
                </span>
                <span className="max-w-1/2 wrap-anywhere text-xs text-control-light">
                  {t("landing.last-visit")}
                </span>
                <ChevronRight
                  aria-hidden="true"
                  className="size-4 shrink-0 text-control-light"
                />
              </RouterLink>
            </section>
          )}
          <section className="min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2
                id="workspace-home-quick-links"
                className="text-base font-semibold text-main"
              >
                {t("landing.quick-link.yours")}
              </h2>
              <Button
                type="button"
                appearance="outline"
                size="sm"
                className="touch-ui:hit-area"
                onClick={() => setShowConfigDrawer(true)}
              >
                {t("project.home.customize")}
              </Button>
            </div>
            <div
              role="group"
              aria-labelledby="workspace-home-quick-links"
              className="mt-3 grid grid-cols-[repeat(auto-fit,minmax(min(100%,10rem),1fr))] gap-3 lg:grid-cols-4"
            >
              {!quickLinkList.length && (
                <p className="col-span-full text-sm text-control-light">
                  {t("landing.no-shortcuts")}
                </p>
              )}
              {quickLinkList.map((link) => {
                if (link.route) {
                  return (
                    <QuickLinkLink
                      key={link.id}
                      to={{ name: link.route }}
                      className="min-w-0 justify-start px-3 py-3 text-left wrap-anywhere"
                      icon={<link.icon className="size-4 text-control-light" />}
                    >
                      {link.title}
                    </QuickLinkLink>
                  );
                }
                return (
                  <QuickLinkButton
                    key={link.id}
                    type="button"
                    onClick={() => handleClick(link)}
                    className="min-w-0 justify-start px-3 py-3 text-left wrap-anywhere"
                    icon={<link.icon className="size-4 text-control-light" />}
                  >
                    {link.title}
                  </QuickLinkButton>
                );
              })}
            </div>
          </section>

          {changelogURL && (
            <a
              className="normal-link w-fit text-sm underline"
              target="_blank"
              rel="noopener noreferrer"
              href={changelogURL}
            >
              {t("landing.changelog-for-version", { version })}
            </a>
          )}
        </div>
      </WorkspacePageLayout>

      <ConfigSheet
        open={showConfigDrawer}
        onClose={() => setShowConfigDrawer(false)}
        fullList={fullList}
        config={config}
        setConfig={setConfig}
      />
    </>
  );
}

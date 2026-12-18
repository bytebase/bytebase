import { Database, FolderOpen, PlugZap } from "lucide-react";
import {
  type MouseEvent as ReactMouseEvent,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { useLocation } from "react-router";
import { router, SQL_EDITOR_PROJECT_MODULE, useNavigate } from "@/app/router";
import {
  PROJECT_V1_ROUTE_INSTANCE_CREATE,
  SQL_EDITOR_DATABASE_MODULE,
  SQL_EDITOR_INSTANCE_MODULE,
  SQL_EDITOR_REQUIRED_PERMISSIONS,
  SQL_EDITOR_SAVED_QUERY_MODULE,
} from "@/app/router/handles";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { ProjectPageLayout } from "@/components/ProjectPageLayout";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { useAppProject } from "@/hooks/useAppProject";
import { useSqlEditorAgentOverlay } from "@/modules/sql-editor/hooks/useSqlEditorAgentOverlay";
import {
  isSqlEditorWorkspaceLandingRoute,
  SQL_EDITOR_LANDING_QUERY_KEY,
} from "@/modules/sql-editor/model/landing";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import {
  getSQLEditorEditorState,
  useSQLEditorEditorState,
} from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Database as ProjectDatabase } from "@/types/proto-es/v1/database_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import { extractProjectResourceName } from "@/utils/v1/project";
import { OpenAIButton } from "./OpenAIButton";
import { useOpenSQLEditorSidebar } from "./SQLEditorSidebarContext";
import { WelcomeAccessGrants } from "./WelcomeAccessGrants";
import { WelcomeAgentComposer } from "./WelcomeAgentComposer";
import { WelcomeDatabases } from "./WelcomeDatabases";
import { WelcomeProjects } from "./WelcomeProjects";
import { WelcomeQueries } from "./WelcomeQueries";

export type WelcomeProps = {
  /**
   * Opens the database picker. `StandardPanel`
   * passes a callback that sets `asidePanelTab = "SCHEMA"` and
   * `showConnectionPanel = true` on the SQL Editor store.
   */
  readonly onChangeConnection: () => void;
  readonly workspaceLanding?: boolean;
};

function currentActorKey() {
  const app = useAppStore.getState();
  return JSON.stringify([
    app.serverInfo?.workspace,
    app.currentUser?.name,
    app.currentUser?.email,
    app.currentUser?.workspace,
  ]);
}

export function Welcome({
  onChangeConnection,
  workspaceLanding = false,
}: WelcomeProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const navigate = useNavigate();
  const location = useLocation();
  const currentLocationKey = useRef(location.key);
  currentLocationKey.current = location.key;
  const openSidebar = useOpenSQLEditorSidebar();
  const retainedProjectName = useSQLEditorEditorState((s) => s.project);
  const projectName = workspaceLanding ? "" : retainedProjectName;
  const currentUser = useAppStore((s) => s.currentUser);
  const workspaceName = useAppStore((s) => s.serverInfo?.workspace ?? "");
  const workspaceTitle =
    useAppStore((s) => s.workspace?.title) || t("sql-editor.landing.workspace");
  const actorKey = JSON.stringify([
    workspaceName,
    currentUser?.name,
    currentUser?.email,
    currentUser?.workspace,
  ]);
  const [confirmSwitch, setConfirmSwitch] = useState(false);
  const [navigationFailed, setNavigationFailed] = useState(false);
  const pendingConfirmation = useRef<((accepted: boolean) => void) | undefined>(
    undefined
  );
  const navigationPending = useRef(false);
  const checkPendingNavigation = useRef<(() => void) | undefined>(undefined);
  const mounted = useRef(true);
  useSqlEditorAgentOverlay(confirmSwitch);
  const discoveryKey = JSON.stringify([
    projectName,
    currentUser?.name,
    currentUser?.email,
    currentUser?.workspace,
    workspaceName,
  ]);
  const defaultProjectName = useAppStore(
    (s) => s.serverInfo?.defaultProject ?? ""
  );
  const maybeSwitchProject = useSQLEditorStore((s) => s.maybeSwitchProject);
  const [databaseDiscovery, setDatabaseDiscovery] = useState<{
    key: string;
    status: "loading" | "empty" | "available" | "unavailable";
    pending: boolean;
    databases: ProjectDatabase[];
  }>({ key: "", status: "loading", pending: true, databases: [] });
  const retryDatabaseDiscovery = useRef<() => void>(() => {});

  const resolvedProject = useAppProject(projectName);
  const project =
    projectName && resolvedProject?.name === projectName
      ? resolvedProject
      : undefined;
  const isDefaultProject = project?.name === defaultProjectName;
  const databaseState =
    databaseDiscovery.key === discoveryKey
      ? databaseDiscovery.status
      : "loading";

  const [canCreateInstance] = usePermissionCheck(
    ["bb.instances.create"],
    project
  );
  const [canConnect] = usePermissionCheck(
    SQL_EDITOR_REQUIRED_PERMISSIONS,
    project
  );
  const [canBrowseSavedQueries] = usePermissionCheck(
    ["bb.savedQueries.search"],
    project
  );

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      pendingConfirmation.current?.(false);
      pendingConfirmation.current = undefined;
    };
  }, []);
  useEffect(() => {
    checkPendingNavigation.current?.();
  }, [location.key]);
  useEffect(() => {
    pendingConfirmation.current?.(false);
    pendingConfirmation.current = undefined;
    setConfirmSwitch(false);
    setNavigationFailed(false);
  }, [discoveryKey]);

  const resolveConfirmation = (accepted: boolean) => {
    pendingConfirmation.current?.(accepted);
    pendingConfirmation.current = undefined;
    setConfirmSwitch(false);
  };

  const switchProject = async (selectedProject: Project) => {
    const sourceProject = getSQLEditorEditorState().project;
    const sourcePath = router.currentRoute.value.fullPath;
    const sourceLocationKey = currentLocationKey.current;
    const sourceTabRevision = getSQLEditorTabsState().localRevision;
    const targetProject = extractProjectResourceName(selectedProject.name);
    let canceled = false;
    const isAutomaticTargetRoute = (route: typeof router.currentRoute.value) =>
      [
        SQL_EDITOR_PROJECT_MODULE,
        SQL_EDITOR_DATABASE_MODULE,
        SQL_EDITOR_INSTANCE_MODULE,
        SQL_EDITOR_SAVED_QUERY_MODULE,
      ].includes(route.name ?? "") &&
      route.params.project === targetProject &&
      getSQLEditorEditorState().project === selectedProject.name;
    // Permission loading and restored tabs can remount this view during its
    // own switch. Only its automatic target-route sync can retain ownership.
    const isCurrent = () => {
      const route = router.currentRoute.value;
      return (
        !canceled &&
        getSQLEditorTabsState().localRevision === sourceTabRevision &&
        currentActorKey() === actorKey &&
        ((route.fullPath === sourcePath &&
          currentLocationKey.current === sourceLocationKey) ||
          isAutomaticTargetRoute(route))
      );
    };
    const canSwitch = () =>
      mounted.current &&
      isCurrent() &&
      router.currentRoute.value.fullPath === sourcePath &&
      getSQLEditorEditorState().project === sourceProject &&
      (!getSQLEditorTabsState().currentTabId ||
        (workspaceLanding &&
          isSqlEditorWorkspaceLandingRoute(router.currentRoute.value)));
    if (!canSwitch()) return false;
    if (
      sourceProject === selectedProject.name &&
      getSQLEditorEditorState().projectContextReady
    )
      return true;
    const removeGuard = router.beforeEach((to, _from, next, options) => {
      if (options?.historyAction !== "REPLACE" || !isAutomaticTargetRoute(to))
        canceled = true;
      next();
    });
    const checkNavigation = () => {
      if (!isCurrent()) canceled = true;
    };
    checkPendingNavigation.current = checkNavigation;
    try {
      const unsavedQueries =
        sourceProject !== selectedProject.name &&
        Array.from(getSQLEditorTabsState().tabsById.values()).some(
          (tab) =>
            tab.status !== "CLEAN" ||
            (!tab.savedQuery && tab.statement.trim().length > 0)
        );
      if (unsavedQueries) {
        setConfirmSwitch(true);
        const accepted = await new Promise<boolean>((resolve) => {
          pendingConfirmation.current = resolve;
        });
        if (!accepted || !canSwitch()) return false;
      }
      const switched = await maybeSwitchProject(
        selectedProject.name,
        canSwitch
      );
      if (!switched && canSwitch()) throw new Error("Project unavailable");
      if (switched !== selectedProject.name) return false;
      const ownsAdmittedProject = () =>
        isCurrent() && getSQLEditorEditorState().project === switched;
      if (!ownsAdmittedProject()) return false;
      try {
        await getSQLEditorTabsState().initProject(
          switched,
          ownsAdmittedProject
        );
      } catch (error) {
        if (!ownsAdmittedProject()) return false;
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("sql-editor.landing.open-project-error"),
        });
        throw error;
      } finally {
        if (ownsAdmittedProject()) {
          getSQLEditorEditorState().setProjectContextReady(true);
        }
      }
      return isCurrent() && ownsAdmittedProject();
    } finally {
      removeGuard();
      if (checkPendingNavigation.current === checkNavigation)
        checkPendingNavigation.current = undefined;
    }
  };

  useEffect(() => {
    retryDatabaseDiscovery.current = () => {};
    if (!project?.name) return;

    let cancelled = false;
    let pending = false;
    setDatabaseDiscovery({
      key: discoveryKey,
      status: "loading",
      pending: true,
      databases: [],
    });
    const load = async () => {
      if (cancelled || pending) return;
      pending = true;
      setDatabaseDiscovery((previous) => ({ ...previous, pending: true }));
      try {
        const { databases } = await useAppStore.getState().fetchDatabases({
          parent: project.name,
          pageSize: 5,
          silent: true,
        });
        if (!cancelled) {
          setDatabaseDiscovery({
            key: discoveryKey,
            status: databases.length > 0 ? "available" : "empty",
            pending: false,
            databases,
          });
        }
      } catch {
        if (!cancelled) {
          setDatabaseDiscovery({
            key: discoveryKey,
            status: "unavailable",
            pending: false,
            databases: [],
          });
        }
      } finally {
        pending = false;
      }
    };
    retryDatabaseDiscovery.current = () => {
      void load();
    };
    void load();

    return () => {
      cancelled = true;
    };
  }, [project?.name, discoveryKey]);

  const handleCreateInstance = () => {
    if (!project?.name) return;
    router.push({
      name: PROJECT_V1_ROUTE_INSTANCE_CREATE,
      params: {
        projectId: extractProjectResourceName(project.name),
      },
    });
  };

  const handleSelectProject = async (
    selectedProject: Project,
    event: ReactMouseEvent<HTMLElement>
  ) => {
    const route = navigate.resolve({
      name: SQL_EDITOR_PROJECT_MODULE,
      params: {
        project: extractProjectResourceName(selectedProject.name),
      },
      ...(event.ctrlKey || event.metaKey
        ? { query: { [SQL_EDITOR_LANDING_QUERY_KEY]: "1" } }
        : {}),
    });
    if (event.ctrlKey || event.metaKey) {
      if (window.open(route.fullPath, "_blank"))
        useAppStore.getState().setRecentProject(selectedProject.name);
      return;
    }
    if (navigationPending.current) return;
    navigationPending.current = true;
    setNavigationFailed(false);
    try {
      if (!(await switchProject(selectedProject))) return;
      getSQLEditorTabsState().setCurrentTabId("");
      await navigate.push(route);
      if (
        currentActorKey() === actorKey &&
        router.currentRoute.value.fullPath === route.fullPath &&
        getSQLEditorEditorState().project === selectedProject.name
      )
        useAppStore.getState().setRecentProject(selectedProject.name);
    } catch {
      if (mounted.current && currentActorKey() === actorKey)
        setNavigationFailed(true);
    } finally {
      navigationPending.current = false;
    }
  };

  const handleQueryDatabase = () => {
    const tabs = getSQLEditorTabsState();
    const editor = getSQLEditorEditorState();
    if (
      !canConnect ||
      !projectName ||
      !editor.projectContextReady ||
      editor.project !== projectName ||
      currentActorKey() !== actorKey ||
      tabs.currentTabId
    )
      return;
    tabs.addTab();
    onChangeConnection();
  };

  const handleSelectDatabase = (database: ProjectDatabase) => {
    const app = useAppStore.getState();
    const tabs = getSQLEditorTabsState();
    if (
      !canConnect ||
      JSON.stringify([
        getSQLEditorEditorState().project,
        app.currentUser?.name,
        app.currentUser?.email,
        app.currentUser?.workspace,
        app.serverInfo?.workspace ?? "",
      ]) !== discoveryKey ||
      tabs.currentTabId ||
      database.project !== projectName ||
      database.state !== State.ACTIVE ||
      !isValidDatabaseName(database.name)
    )
      return;
    tabs.addTab(
      {
        connection: {
          instance: extractDatabaseResourceName(database.name).instance,
          database: database.name,
        },
      },
      true
    );
    useSQLEditorStore.getState().setAsidePanelTab("SCHEMA");
  };

  const createInstanceAction = (
    <PermissionGuard permissions={["bb.instances.create"]} project={project}>
      <Button
        type="button"
        data-testid="create-project-instance"
        disabled={!canCreateInstance}
        onClick={handleCreateInstance}
      >
        <PlugZap size={16} />
        {t("sql-editor.add-a-new-instance")}
      </Button>
    </PermissionGuard>
  );

  const connectDatabaseAction = (
    <PermissionGuard
      permissions={SQL_EDITOR_REQUIRED_PERMISSIONS}
      project={project}
    >
      <Button
        type="button"
        appearance={databaseState === "empty" ? "outline" : "solid"}
        data-testid="connect-database"
        disabled={
          !canConnect ||
          databaseState === "loading" ||
          databaseState === "empty"
        }
        onClick={handleQueryDatabase}
      >
        <Database size={16} />
        {t("sql-editor.landing.query-database")}
      </Button>
    </PermissionGuard>
  );

  return (
    <section
      aria-labelledby={headingId}
      className="h-full min-h-0 w-full overflow-y-auto"
    >
      <ProjectPageLayout className="min-w-0">
        {!projectName && (
          <h1 id={headingId} className="sr-only">
            {t("sql-editor.self")}
          </h1>
        )}
        {projectName && (
          <header
            role="none"
            className="flex min-w-0 flex-wrap items-center justify-between gap-4"
          >
            <div className="min-w-0 flex-1 basis-full lg:basis-0">
              <h1
                id={headingId}
                className="max-w-full break-words text-2xl font-bold text-main"
              >
                {project?.title || t("common.loading")}
              </h1>
              {projectName && (
                <p className="mt-1 break-all text-sm text-control-light">
                  {projectName}
                </p>
              )}
            </div>
            <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
              {project && !isDefaultProject && databaseState === "empty"
                ? createInstanceAction
                : null}
              {project ? connectDatabaseAction : null}
              {project && (
                <div className="min-[800px]:hidden">
                  <PermissionGuard
                    permissions={["bb.savedQueries.search"]}
                    project={project}
                  >
                    <Button
                      type="button"
                      appearance="secondary"
                      size="sm"
                      disabled={!canBrowseSavedQueries}
                      onClick={(event) =>
                        openSidebar("SAVED_QUERY", event.currentTarget)
                      }
                    >
                      <FolderOpen size={16} aria-hidden="true" />
                      {t("sql-editor.landing.open-saved-query")}
                    </Button>
                  </PermissionGuard>
                </div>
              )}
              <OpenAIButton fallback size="sm" />
            </div>
          </header>
        )}
        <WelcomeAgentComposer
          project={project}
          workspaceTitle={workspaceTitle}
          workspaceLanding={workspaceLanding}
        />
        {navigationFailed && (
          <Alert variant="error">
            {t("sql-editor.landing.open-project-error")}
          </Alert>
        )}
        {!projectName && (
          <WelcomeProjects
            action={<OpenAIButton fallback size="sm" />}
            onSelectProject={(selectedProject, event) => {
              void handleSelectProject(selectedProject, event);
            }}
          />
        )}
        {project && (
          <div className="grid min-w-0 grid-cols-1 items-start gap-6 xl:grid-cols-2">
            <WelcomeDatabases
              databases={
                databaseDiscovery.key === discoveryKey
                  ? databaseDiscovery.databases
                      .filter(
                        (database) =>
                          database.project === projectName &&
                          database.state === State.ACTIVE &&
                          isValidDatabaseName(database.name)
                      )
                      .slice(0, 5)
                  : []
              }
              canQuery={canConnect}
              onSelectDatabase={handleSelectDatabase}
              onBrowse={onChangeConnection}
            >
              {databaseState !== "available" || databaseDiscovery.pending ? (
                <div className="min-w-0 text-sm text-control-light">
                  {(databaseState === "loading" ||
                    databaseDiscovery.pending) && (
                    <p role="status">{t("sql-editor.loading-databases")}</p>
                  )}
                  {databaseState === "empty" && (
                    <p role="status">
                      {t("sql-editor.database-discovery-empty")}
                    </p>
                  )}
                  {databaseState === "unavailable" && (
                    <Alert
                      className="mt-3"
                      variant="error"
                      actions={
                        <AlertActions>
                          <AlertRetryButton
                            disabled={databaseDiscovery.pending}
                            onClick={() => retryDatabaseDiscovery.current()}
                          >
                            {t("common.retry")}
                          </AlertRetryButton>
                        </AlertActions>
                      }
                    >
                      {t("sql-editor.database-discovery-unavailable")}
                    </Alert>
                  )}
                </div>
              ) : undefined}
            </WelcomeDatabases>
            <WelcomeQueries project={project} />
          </div>
        )}
        {project && (
          <WelcomeAccessGrants
            project={project}
            onViewAll={(trigger) => openSidebar("ACCESS", trigger)}
          />
        )}
        <Dialog
          open={confirmSwitch}
          onOpenChange={(open) => {
            if (!open) resolveConfirmation(false);
          }}
        >
          <DialogContent className="max-w-lg">
            <DialogTitle>
              {t("sql-editor.landing.unsaved-projectless-title")}
            </DialogTitle>
            <DialogDescription>
              {retainedProjectName
                ? `${t("sql-editor.tab.unsaved-changes")} ${t("common.leave-without-saving")}`
                : t("sql-editor.landing.unsaved-projectless-description")}
            </DialogDescription>
            <div className="mt-4 flex flex-wrap justify-end gap-2">
              <Button
                appearance="outline"
                onClick={() => resolveConfirmation(false)}
              >
                {t("common.cancel")}
              </Button>
              <Button
                variant="destructive"
                onClick={() => resolveConfirmation(true)}
              >
                {t("sql-editor.landing.discard-and-open-project")}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      </ProjectPageLayout>
    </section>
  );
}

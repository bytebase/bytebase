import { PanelLeft } from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import {
  type GroupImperativeHandle,
  type Layout,
  Panel,
  Group as PanelGroup,
  type PanelImperativeHandle,
  Separator as PanelResizeHandle,
} from "react-resizable-panels";
import {
  SQL_EDITOR_HOME_MODULE,
  useCurrentRoute,
  useNavigate,
} from "@/app/router";
import { buildPlanCreateRoute } from "@/app/router/routeHelpers";
import { IAMRemindDialog } from "@/components/IAMRemindDialog";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useAppProject } from "@/hooks/useAppProject";
import { applyPlanTitleToQuery } from "@/lib/plan/title";
import { cn } from "@/lib/utils";
import { resizeHandleClass } from "@/modules/schema-editor/resize";
import { AgentEntryPoints } from "@/modules/sql-editor/components/AgentEntryPoints";
import { AsidePanel } from "@/modules/sql-editor/components/AsidePanel";
import { ConnectionPanel } from "@/modules/sql-editor/components/ConnectionPanel";
import { OpenAIButton } from "@/modules/sql-editor/components/OpenAIButton";
import { Panels } from "@/modules/sql-editor/components/Panels/Panels";
import { SQLEditorAgentHost } from "@/modules/sql-editor/components/SQLEditorAgentHost";
import { SQLEditorHeader } from "@/modules/sql-editor/components/SQLEditorHeader";
import {
  type OpenSQLEditorSidebar,
  SQLEditorSidebarContext,
} from "@/modules/sql-editor/components/SQLEditorSidebarContext";
import { TabList } from "@/modules/sql-editor/components/TabList";
import {
  themeColorScheme,
  themeToCssVars,
} from "@/modules/sql-editor/components/theme/derive";
import { useSQLEditorTheme } from "@/modules/sql-editor/components/theme/SQLEditorThemeScope";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import {
  isSqlEditorWorkspaceLandingRoute,
  SQL_EDITOR_TAB_QUERY_KEY,
} from "@/modules/sql-editor/model/landing";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  useCurrentSQLEditorTab,
  useIsDisconnected,
  useOpenTabList,
} from "@/modules/sql-editor/store/tab";
import { GuideContextProvider } from "@/modules/workspace-setup-guide/GuideContextProvider";
import { WorkspaceSetupGuide } from "@/modules/workspace-setup-guide/WorkspaceSetupGuide";
import { useAppStore } from "@/stores/app";
import { unknownProject } from "@/types";
import {
  extractDatabaseResourceName,
  extractProjectResourceName,
} from "@/utils";
import { Welcome } from "./Welcome";

/**
 * Top-level shell of the SQL Editor route:
 *  - desktop: a horizontal split between `<AsidePanel>` (workspace
 *    tree, etc.) and the main column (`<TabList>` + `<Panels>`).
 *  - mobile (window width < 800px): the aside collapses behind a
 *    tab-strip navigation button + drawer.
 */
export function SQLEditorHomePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const paneRatio = useSQLEditorStore((s) => s.aiPanelSize);

  const projectContextReady = useSQLEditorEditorState(
    (s) => s.projectContextReady
  );
  const retainedProjectName = useSQLEditorEditorState((s) => s.project);
  const workspaceLanding = isSqlEditorWorkspaceLandingRoute(route);
  const projectName = workspaceLanding ? "" : retainedProjectName;
  const resolvedProject = useAppProject(projectName);
  const project =
    projectName && resolvedProject.name === projectName
      ? resolvedProject
      : undefined;
  const retainedTab = useCurrentSQLEditorTab();
  const tab = workspaceLanding ? undefined : retainedTab;
  const openTabs = useOpenTabList();
  const isDisconnected = useIsDisconnected();
  // Read the active theme once so portaled overlays (which mount outside the
  // chrome DOM subtree) can re-write the chrome CSS vars on their own root.
  const theme = useSQLEditorTheme();

  const [windowWidth, setWindowWidth] = useState(() => window.innerWidth);
  useEffect(() => {
    const handler = () => setWindowWidth(window.innerWidth);
    window.addEventListener("resize", handler);
    return () => window.removeEventListener("resize", handler);
  }, []);
  const isNarrowWindow = windowWidth < 800;
  const workspaceHome = workspaceLanding || (!projectName && !tab);
  const showTabStrip = workspaceHome
    ? !retainedProjectName && openTabs.length > 0
    : openTabs.length > 0 || Boolean(tab);
  const showNavigation = isNarrowWindow && Boolean(tab);
  const resultPanelMaximized = useSQLEditorStore((s) => s.resultPanelMaximized);
  const collapseSidebar = workspaceHome || resultPanelMaximized;
  const setResultPanelMaximized = useSQLEditorStore(
    (s) => s.setResultPanelMaximized
  );
  const setAsidePanelTab = useSQLEditorStore((s) => s.setAsidePanelTab);

  const sidebarPanelId = useId();
  const sidebarPanelRef = useRef<PanelImperativeHandle | null>(null);
  const sidebarGroupRef = useRef<GroupImperativeHandle | null>(null);
  const sidebarExpandedSizeRef = useRef(25);
  const pendingSidebarSync = useRef(false);
  // A remounted sidebar's ref is available before its group has constraints.
  // Replay only pending synchronization so ordinary resizing remains independent.
  const syncSidebar = useCallback(
    (layout: Layout) => {
      const panel = sidebarPanelRef.current;
      pendingSidebarSync.current =
        !!panel && layout[sidebarPanelId] === undefined;
      if (!panel || pendingSidebarSync.current) return;
      if (collapseSidebar) panel.collapse();
      else panel.expand();
    },
    [collapseSidebar, sidebarPanelId]
  );
  useLayoutEffect(() => {
    if (isNarrowWindow) {
      pendingSidebarSync.current = false;
      return;
    }
    syncSidebar(sidebarGroupRef.current?.getLayout() ?? {});
  }, [syncSidebar, isNarrowWindow]);

  const [sidebarExpanded, setSidebarExpanded] = useState(false);
  const sidebarToggleRef = useRef<HTMLButtonElement | null>(null);
  const sidebarOpenerRef = useRef<HTMLElement | null>(null);
  // A resize can unmount the drawer before its final-focus callback is replaced.
  const isNarrowWindowRef = useRef(isNarrowWindow);
  isNarrowWindowRef.current = isNarrowWindow;
  useEffect(() => {
    setSidebarExpanded(false);
  }, [isNarrowWindow, route.fullPath, workspaceHome]);

  const openSidebar = useCallback<OpenSQLEditorSidebar>(
    (tab, trigger) => {
      if (workspaceHome) return;
      setAsidePanelTab(tab);
      sidebarOpenerRef.current = trigger;
      if (isNarrowWindow) {
        setSidebarExpanded(true);
      } else {
        setResultPanelMaximized(false);
        const panel = sidebarPanelRef.current;
        if (panel?.isCollapsed()) {
          panel.resize(`${sidebarExpandedSizeRef.current}%`);
        }
      }
    },
    [isNarrowWindow, setAsidePanelTab, setResultPanelMaximized, workspaceHome]
  );

  // alter-schema: open a new tab to the plan editor with a pre-filled
  // ALTER TABLE template.
  useEffect(() => {
    const off = sqlEditorEvents.on(
      "alter-schema",
      async ({ data: { databaseName, schema, table } }) => {
        const database = await useAppStore
          .getState()
          .getOrFetchDatabaseByName(databaseName);
        const project =
          (await useAppStore.getState().fetchProject(database.project)) ??
          unknownProject();
        const exampleSQL = ["ALTER TABLE"];
        if (table) {
          if (schema) exampleSQL.push(`${schema}.${table}`);
          else exampleSQL.push(`${table}`);
        }
        const { databaseName: dbName } = extractDatabaseResourceName(
          database.name
        );
        const query: Record<string, string> = {
          databaseList: database.name,
          sql: exampleSQL.join(" "),
        };
        applyPlanTitleToQuery(
          query,
          project,
          () => `[${dbName}] ${t("issue.title.edit-schema")}`
        );
        const route = navigate.resolve(
          buildPlanCreateRoute(
            extractProjectResourceName(database.project),
            query
          )
        );
        window.open(route.fullPath, "_blank");
      }
    );
    return () => {
      off();
    };
  }, [navigate, t]);

  return (
    <SQLEditorSidebarContext.Provider value={openSidebar}>
      <div className="sqleditor--wrapper w-full flex-1 overflow-hidden flex flex-col bg-background text-main">
        <SQLEditorHeader />
        {isNarrowWindow && (
          <Sheet
            open={sidebarExpanded && !workspaceHome}
            onOpenChange={setSidebarExpanded}
          >
            <SheetContent
              id={`${sidebarPanelId}-drawer`}
              side="left"
              width="navigation-wide"
              keepMounted
              inert={!sidebarExpanded}
              finalFocus={() =>
                !isNarrowWindowRef.current
                  ? false
                  : sidebarOpenerRef.current?.isConnected
                    ? sidebarOpenerRef.current
                    : sidebarToggleRef.current
              }
              style={{
                ...themeToCssVars(theme.tokens),
                colorScheme: themeColorScheme(theme),
              }}
            >
              <SheetHeader>
                <SheetTitle className="sr-only">
                  {t("common.navigation")}
                </SheetTitle>
              </SheetHeader>
              <div className="min-h-0 flex-1">
                {!workspaceHome && <AsidePanel />}
              </div>
            </SheetContent>
          </Sheet>
        )}
        <PanelGroup
          groupRef={sidebarGroupRef}
          onLayoutChange={(layout) => {
            if (layout[sidebarPanelId] > 0) {
              sidebarExpandedSizeRef.current = layout[sidebarPanelId];
            }
            if (pendingSidebarSync.current) syncSidebar(layout);
          }}
          orientation="horizontal"
          className="h-full"
        >
          {!isNarrowWindow && (
            <>
              <Panel
                id={sidebarPanelId}
                panelRef={sidebarPanelRef}
                collapsible
                collapsedSize="0%"
                defaultSize="25%"
                minSize="10%"
                maxSize="40%"
              >
                <div
                  className="h-full"
                  hidden={workspaceHome}
                  inert={workspaceHome}
                >
                  {!workspaceHome && <AsidePanel />}
                </div>
              </Panel>
              {/* Dragging a collapsed sidebar back open would leave the result
                pane short of the width its control still claims. */}
              <PanelResizeHandle
                disabled={collapseSidebar}
                className={cn(
                  resizeHandleClass("vertical", "w-0.5"),
                  workspaceHome && "hidden"
                )}
              />
            </>
          )}
          <Panel>
            <SQLEditorAgentHost paneRatio={paneRatio}>
              <AgentEntryPoints>
                {(showTabStrip || showNavigation) && (
                  <div className="flex items-center">
                    {showNavigation && (
                      <div className="flex shrink-0 self-stretch items-center border-b border-block-border px-1">
                        <Button
                          ref={sidebarToggleRef}
                          appearance="secondary"
                          size="md"
                          type="button"
                          onClick={(event) => {
                            sidebarOpenerRef.current = event.currentTarget;
                            setSidebarExpanded(true);
                          }}
                          aria-label={t("common.open-mobile-sidebar")}
                          aria-expanded={sidebarExpanded}
                          aria-controls={`${sidebarPanelId}-drawer`}
                        >
                          <PanelLeft size={16} />
                        </Button>
                      </div>
                    )}
                    {showTabStrip && (
                      <div className="flex-1 min-w-0">
                        <TabList
                          homeActive={workspaceHome ? true : undefined}
                          onGoHome={
                            workspaceHome
                              ? () => {
                                  void navigate.push({
                                    name: SQL_EDITOR_HOME_MODULE,
                                  });
                                }
                              : undefined
                          }
                          onSelectTab={
                            workspaceHome
                              ? (selected) => {
                                  void navigate.push({
                                    name: SQL_EDITOR_HOME_MODULE,
                                    query: {
                                      [SQL_EDITOR_TAB_QUERY_KEY]: selected.id,
                                    },
                                  });
                                }
                              : undefined
                          }
                        />
                      </div>
                    )}
                    {!workspaceHome && tab && (
                      <OpenAIButton fallback size="sm" />
                    )}
                  </div>
                )}
                <div className="flex-1 min-h-0 flex">
                  {workspaceHome ? (
                    <Welcome workspaceLanding onChangeConnection={() => {}} />
                  ) : (
                    <Panels />
                  )}
                </div>
              </AgentEntryPoints>
            </SQLEditorAgentHost>
          </Panel>
        </PanelGroup>

        <GuideContextProvider>
          <WorkspaceSetupGuide editorProjectName={retainedProjectName} />
        </GuideContextProvider>
        {projectContextReady && project && (
          <IAMRemindDialog project={project} />
        )}

        {!workspaceHome && <ConnectionPanel />}

        <DebugProbe
          isDisconnected={isDisconnected}
          tabId={tab?.id}
          connection={tab?.connection}
        />
      </div>
    </SQLEditorSidebarContext.Provider>
  );
}

/**
 * Renders the `[Page]…` debug strings into `#sql-editor-debug`. The
 * portal is a no-op when that target isn't in the DOM.
 */
function DebugProbe({
  isDisconnected,
  tabId,
  connection,
}: {
  isDisconnected: boolean;
  tabId: string | undefined;
  connection: unknown;
}) {
  const target =
    typeof document !== "undefined"
      ? document.querySelector("#sql-editor-debug")
      : null;
  if (!target) return null;
  return createPortal(
    <>
      <li>[Page]isDisconnected: {String(isDisconnected)}</li>
      <li>[Page]currentTab.id: {tabId ?? ""}</li>
      <li>[Page]currentTab.connection: {JSON.stringify(connection ?? null)}</li>
    </>,
    target
  );
}

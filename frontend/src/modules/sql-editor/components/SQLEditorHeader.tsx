import { Building2 } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  router,
  SQL_EDITOR_DATABASE_MODULE,
  SQL_EDITOR_HOME_MODULE,
  SQL_EDITOR_PROJECT_MODULE,
  useCurrentRoute,
  useNavigate,
} from "@/app/router";
import {
  SQL_EDITOR_INSTANCE_MODULE,
  SQL_EDITOR_SAVED_QUERY_MODULE,
} from "@/app/router/handles";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { HeaderBreadcrumb } from "@/components/header/HeaderBreadcrumb";
import { ProfileMenuTrigger } from "@/components/header/ProfileMenuTrigger";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import {
  useRecentVisit,
  useSwitchWorkspace,
  useWorkspace,
} from "@/hooks/useAppState";
import { getProjectName, isValidProjectName } from "@/lib/resourceName";
import { useSqlEditorAgentOverlay } from "@/modules/sql-editor/hooks/useSqlEditorAgentOverlay";
import { isSqlEditorWorkspaceLandingRoute } from "@/modules/sql-editor/model/landing";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import {
  getSQLEditorEditorState,
  useSQLEditorEditorState,
} from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { defaultProject } from "@/types/v1/project";
import { isDarkTheme } from "./theme/derive";
import { useSQLEditorTheme } from "./theme/SQLEditorThemeScope";

function currentEditorOwnerKey() {
  const app = useAppStore.getState();
  return JSON.stringify([
    app.serverInfo?.workspace,
    app.currentUser?.name,
    app.currentUser?.email,
    app.currentUser?.workspace,
  ]);
}

export function SQLEditorHeader() {
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  useSqlEditorAgentOverlay(profileMenuOpen);
  const { t } = useTranslation();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const { record } = useRecentVisit();
  const workspace = useWorkspace();
  const switchWorkspace = useSwitchWorkspace();
  const theme = useSQLEditorTheme();
  const mounted = useRef(true);
  const pendingProjectSelection = useRef<(() => void) | undefined>(undefined);
  const projectName = useSQLEditorEditorState((s) => s.project);
  const visibleProjectName = isSqlEditorWorkspaceLandingRoute(route)
    ? ""
    : projectName;
  const maybeSwitchProject = useSQLEditorStore((s) => s.maybeSwitchProject);
  const setRecentProject = useAppStore((s) => s.setRecentProject);
  const loadWorkspacePermissionState = useAppStore(
    (s) => s.loadWorkspacePermissionState
  );
  const defaultProjectName = useAppStore(
    (s) => s.serverInfo?.defaultProject ?? ""
  );
  const allowAccessDefaultProject = useAppStore((s) =>
    defaultProjectName
      ? s.hasProjectPermission(
          defaultProject(defaultProjectName),
          "bb.projects.get"
        )
      : false
  );
  const projectId = isValidProjectName(visibleProjectName)
    ? getProjectName(visibleProjectName)
    : undefined;

  useEffect(() => {
    void loadWorkspacePermissionState();
  }, [loadWorkspacePermissionState]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      pendingProjectSelection.current?.();
    };
  }, []);

  const handleSelectProject = useCallback(
    async (project: Project, event: React.MouseEvent<HTMLElement>) => {
      const openInNewTab = event.ctrlKey || event.metaKey;
      const sourceEditor = getSQLEditorEditorState();
      const sourceProject = sourceEditor.project;
      if (!openInNewTab) pendingProjectSelection.current?.();
      if (!openInNewTab && project.name !== sourceProject) {
        const tabsState = getSQLEditorTabsState();
        for (const persisted of tabsState.openTmpTabList) {
          const tab = tabsState.tabsById.get(persisted.id);
          if (
            tab &&
            (tab.status !== "CLEAN" ||
              (!tab.savedQuery && tab.statement.trim()))
          ) {
            window.alert(t("sql-editor.tab.unsaved-changes"));
            return;
          }
        }
      }
      const route = navigate.resolve({
        name: SQL_EDITOR_PROJECT_MODULE,
        params: {
          project: getProjectName(project.name),
        },
      });
      if (openInNewTab) {
        record(route.fullPath);
        setRecentProject(project.name);
        window.open(route.fullPath, "_blank");
        return;
      }
      if (project.name === sourceProject && sourceEditor.projectContextReady) {
        record(route.fullPath);
        setRecentProject(project.name);
        void navigate.push(route);
        return;
      }

      const sourcePath = router.currentRoute.value.fullPath;
      const sourceRevision = getSQLEditorTabsState().localRevision;
      const sourceOwner = currentEditorOwnerKey();
      let canceled = false;
      let automaticTargetPath: string | undefined;
      const ownsSource = () =>
        mounted.current &&
        !canceled &&
        currentEditorOwnerKey() === sourceOwner &&
        getSQLEditorTabsState().localRevision === sourceRevision;
      const canSwitch = () =>
        ownsSource() &&
        router.currentRoute.value.fullPath === sourcePath &&
        getSQLEditorEditorState().project === sourceProject;
      const removeGuard = router.beforeEach((to, _from, next, options) => {
        // Only URL sync from the admitted project may retain this intent.
        const isAutomaticTarget =
          options?.historyAction === "REPLACE" &&
          getSQLEditorEditorState().project === project.name &&
          [
            SQL_EDITOR_PROJECT_MODULE,
            SQL_EDITOR_DATABASE_MODULE,
            SQL_EDITOR_INSTANCE_MODULE,
            SQL_EDITOR_SAVED_QUERY_MODULE,
          ].includes(to.name ?? "") &&
          to.params.project === getProjectName(project.name);
        if (isAutomaticTarget) {
          automaticTargetPath = to.fullPath;
        } else {
          canceled = true;
        }
        next();
      });
      const cancelSelection = () => {
        canceled = true;
        removeGuard();
        if (pendingProjectSelection.current === cancelSelection) {
          pendingProjectSelection.current = undefined;
        }
      };
      pendingProjectSelection.current = cancelSelection;
      try {
        const switchedProject = await maybeSwitchProject(
          project.name,
          canSwitch
        );
        const currentPath = router.currentRoute.value.fullPath;
        if (
          switchedProject !== project.name ||
          !ownsSource() ||
          getSQLEditorEditorState().project !== switchedProject ||
          (currentPath !== sourcePath && currentPath !== automaticTargetPath)
        )
          return;
        record(route.fullPath);
        setRecentProject(project.name);
        void navigate.push(route);
      } finally {
        removeGuard();
        if (pendingProjectSelection.current === cancelSelection) {
          pendingProjectSelection.current = undefined;
        }
      }
    },
    [maybeSwitchProject, navigate, record, setRecentProject, t]
  );

  const handleBeforeSwitchWorkspace = useCallback(() => {
    const tabsState = getSQLEditorTabsState();
    for (const persisted of tabsState.openTmpTabList) {
      const tab = tabsState.tabsById.get(persisted.id);
      if (tab && tab.status !== "CLEAN") {
        window.alert(t("sql-editor.tab.unsaved-changes"));
        return false;
      }
    }
    return true;
  }, [t]);

  const handleSelectWorkspace = useCallback(
    (workspaceName: string, event: React.MouseEvent<HTMLElement>) => {
      const route = navigate.resolve({
        name: SQL_EDITOR_HOME_MODULE,
      });

      if (
        workspaceName !== workspace?.name ||
        (!event.ctrlKey && !event.metaKey)
      ) {
        pendingProjectSelection.current?.();
      }
      if (workspaceName === workspace?.name) {
        record(route.fullPath);
        if (event.ctrlKey || event.metaKey) {
          window.open(route.fullPath, "_blank");
        } else {
          void navigate.push(route);
        }
        return;
      }

      void switchWorkspace(workspaceName, false, true).then(() => {
        globalThis.location.assign(route.fullPath);
      });
    },
    [navigate, record, switchWorkspace, workspace?.name]
  );

  return (
    <header className="h-12 shrink-0 border-b border-block-border bg-background px-3 flex items-center justify-between gap-x-2 sm:gap-x-4">
      <div className="min-w-0 flex flex-1 items-center gap-x-2 sm:gap-x-4">
        <BytebaseLogo
          builtinTheme={isDarkTheme(theme) ? "dark" : "light"}
          className="h-9 max-w-28 sm:max-w-44 md:h-10"
        />
        {workspace?.name && (
          <Tooltip
            content={t("sql-editor.landing.workspace")}
            render={<span className="inline-flex shrink-0 md:hidden" />}
          >
            <Button
              type="button"
              appearance="secondary"
              size="sm"
              className="shrink-0"
              aria-label={t("sql-editor.landing.workspace")}
              onClick={(event) => handleSelectWorkspace(workspace.name, event)}
            >
              <Building2 className="size-4" aria-hidden="true" />
            </Button>
          </Tooltip>
        )}
        <HeaderBreadcrumb
          projectId={projectId}
          currentProjectName={visibleProjectName}
          projectSwitchExcludeDefaultProject={!allowAccessDefaultProject}
          onBeforeSwitchWorkspace={handleBeforeSwitchWorkspace}
          onSelectWorkspace={handleSelectWorkspace}
          onSelectProject={handleSelectProject}
        />
      </div>
      <div className="shrink-0">
        <ProfileMenuTrigger
          size="medium"
          link
          onOpenChange={setProfileMenuOpen}
        />
      </div>
    </header>
  );
}

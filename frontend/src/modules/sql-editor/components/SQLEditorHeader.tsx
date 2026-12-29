import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  SQL_EDITOR_HOME_MODULE,
  SQL_EDITOR_PROJECT_MODULE,
  useCurrentRoute,
  useNavigate,
} from "@/app/router";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { HeaderBreadcrumb } from "@/components/header/HeaderBreadcrumb";
import { ProfileMenuTrigger } from "@/components/header/ProfileMenuTrigger";
import { useWorkspaceSwitch } from "@/components/header/useWorkspaceSwitch";
import { useRecentVisit, useWorkspace } from "@/hooks/useAppState";
import { getProjectName, isValidProjectName } from "@/lib/resourceName";
import { useSqlEditorAgentOverlay } from "@/modules/sql-editor/hooks/useSqlEditorAgentOverlay";
import { isSqlEditorWorkspaceLandingRoute } from "@/modules/sql-editor/model/landing";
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

export function SQLEditorHeader() {
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  const [projectPickerOpen, setProjectPickerOpen] = useState(false);
  const { start: switchWorkspace, dialog } = useWorkspaceSwitch();
  useSqlEditorAgentOverlay(profileMenuOpen || projectPickerOpen || !!dialog);
  const { t } = useTranslation();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const { record } = useRecentVisit();
  const workspace = useWorkspace();
  const theme = useSQLEditorTheme();
  const projectName = useSQLEditorEditorState((s) => s.project);
  const visibleProjectName = isSqlEditorWorkspaceLandingRoute(route)
    ? ""
    : projectName;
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

  const handleSelectProject = useCallback(
    (project: Project, event?: React.MouseEvent<HTMLElement>) => {
      const openInNewTab = event?.ctrlKey || event?.metaKey;
      const sourceProject = getSQLEditorEditorState().project;
      if (!openInNewTab && project.name !== sourceProject) {
        const tabsState = getSQLEditorTabsState();
        for (const persisted of tabsState.openTmpTabList) {
          const tab = tabsState.tabsById.get(persisted.id);
          if (
            tab &&
            (tab.status !== "CLEAN" ||
              (!tab.savedQuery && tab.statement?.trim()))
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
      if (openInNewTab && !window.open(route.fullPath, "_blank")) return;
      record(route.fullPath);
      setRecentProject(project.name);
      if (!openInNewTab) void navigate.push(route);
    },
    [navigate, record, setRecentProject, t]
  );

  const handleBeforeSwitchWorkspace = useCallback(() => {
    const tabsState = getSQLEditorTabsState();
    for (const persisted of tabsState.openTmpTabList) {
      const tab = tabsState.tabsById.get(persisted.id);
      if (
        tab &&
        (tab.status !== "CLEAN" || (!tab.savedQuery && tab.statement?.trim()))
      ) {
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

      if (workspaceName === workspace?.name) {
        const openInNewTab = event.ctrlKey || event.metaKey;
        if (openInNewTab && !window.open(route.fullPath, "_blank")) return;
        record(route.fullPath);
        if (!openInNewTab) void navigate.push(route);
        return;
      }

      if (handleBeforeSwitchWorkspace())
        switchWorkspace(workspaceName, route.fullPath);
    },
    [
      navigate,
      record,
      switchWorkspace,
      workspace?.name,
      handleBeforeSwitchWorkspace,
    ]
  );

  return (
    <header className="h-12 shrink-0 border-b border-block-border bg-background px-3 flex items-center justify-between gap-x-2 sm:gap-x-4">
      <div className="min-w-0 flex flex-1 items-center gap-x-2 sm:gap-x-4">
        <BytebaseLogo
          builtinTheme={isDarkTheme(theme) ? "dark" : "light"}
          className="h-9 max-w-28 sm:max-w-44 md:h-10"
        />
        <HeaderBreadcrumb
          onOpenChange={setProjectPickerOpen}
          projectId={projectId}
          currentProjectName={visibleProjectName}
          projectSwitchExcludeDefaultProject={!allowAccessDefaultProject}
          onSelectWorkspace={handleSelectWorkspace}
          onSelectProject={handleSelectProject}
        />
      </div>
      <div className="shrink-0">
        <ProfileMenuTrigger
          onSwitchWorkspace={handleSelectWorkspace}
          size="medium"
          link
          onOpenChange={setProfileMenuOpen}
        />
      </div>
      {dialog}
    </header>
  );
}

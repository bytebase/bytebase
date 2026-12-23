import { isEqual } from "lodash-es";
import {
  ExternalLink,
  Link as LinkIcon,
  SquarePen,
  Wrench,
} from "lucide-react";
import { useCallback, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { useSQLEditorAllowAdmin } from "@/modules/sql-editor/hooks/useSQLEditorState";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import {
  getSQLEditorEditorState,
  useSQLEditorEditorState,
} from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type {
  BatchQueryContext,
  SQLEditorConnection,
  SQLEditorTab,
  SQLEditorTabMode,
  SQLEditorTreeNode,
} from "@/types";
import {
  instanceOfSQLEditorTreeNode,
  isConnectableSQLEditorTreeNode,
} from "@/types";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  autoDatabaseRoute,
  extractDatabaseResourceName,
  getInstanceResource,
  instanceV1HasAlterSchema,
  isSavedQueryReadableV1,
  isSavedQueryWritableV1,
} from "@/utils";

export type RunSelection = <T>(
  select: (signal: AbortSignal) => Promise<T>
) => Promise<T>;

type ActionKey =
  | "connect"
  | "connect-in-new-tab"
  | "connect-in-admin-mode"
  | "view-database-detail"
  | "alter-schema";

export type ConnectionMenuItem = {
  readonly key: ActionKey;
  readonly label: string;
  readonly icon: React.ReactNode;
  readonly onSelect: () => void;
};

const DEFAULT_TAB_MODE: SQLEditorTabMode = "SAVED_QUERY";

// Schema expansion and other view updates can replace the tab mid-selection.
export function hasSameSelectionInputs(
  before: SQLEditorTab | undefined,
  after: SQLEditorTab | undefined
): boolean {
  if (!before || !after) return before === after;
  return (
    before.id === after.id &&
    before.mode === after.mode &&
    before.savedQuery === after.savedQuery &&
    before.statement === after.statement &&
    before.title === after.title &&
    isEqual(before.connection, after.connection) &&
    isEqual(before.batchQueryContext, after.batchQueryContext)
  );
}

// A menu callback or group lookup can outlive the active project or admin grant.
export function canSelectDatabase(
  projectName: string,
  mode?: SQLEditorTabMode
): boolean {
  const editor = getSQLEditorEditorState();
  if (
    !projectName ||
    !editor.projectContextReady ||
    editor.project !== projectName
  )
    return false;
  if (mode !== "ADMIN") return true;
  const app = useAppStore.getState();
  const project = app.projectsByName[projectName];
  return !!project && app.hasProjectPermission(project, "bb.sql.admin");
}

export async function setConnection(options: {
  database?: Database;
  mode?: SQLEditorTabMode;
  newTab: boolean;
  batchQueryContext?: BatchQueryContext;
  signal?: AbortSignal;
}): Promise<boolean> {
  const { database, mode = DEFAULT_TAB_MODE, newTab } = options;
  const projectName = database
    ? database.project
    : getSQLEditorEditorState().project;
  if (options.signal?.aborted || !canSelectDatabase(projectName, mode))
    return false;
  const connection: SQLEditorConnection = {
    instance: database
      ? extractDatabaseResourceName(database.name).instance
      : "",
    database: database?.name ?? "",
  };

  const tabsState = getSQLEditorTabsState();
  const currentTab = tabsState.tabsById.get(tabsState.currentTabId);
  const nextMode = mode === "DATA_EXPLORER" ? DEFAULT_TAB_MODE : mode;
  const shouldCreateNewTab = newTab || currentTab?.mode === "DATA_EXPLORER";
  const { maybeUpdateSavedQuery } = useSQLEditorStore.getState();

  const batchQueryContext = options.batchQueryContext ?? { databases: [] };
  const change = { connection, mode: nextMode, batchQueryContext };
  const savedQuery = currentTab?.savedQuery;
  if (shouldCreateNewTab || !currentTab) {
    tabsState.addTab(change);
  } else if (!savedQuery) {
    tabsState.updateTab(currentTab.id, change);
  } else {
    const getSheet = () =>
      useAppStore.getState().getSavedQueryByName(savedQuery);
    const sheet = getSheet();
    if (!sheet || !isSavedQueryReadableV1(sheet)) return false;
    if (!isSavedQueryWritableV1(sheet)) {
      // Keep the shared worksheet intact and don't autosave a copy until edited.
      tabsState.addTab({
        ...change,
        statement: currentTab.statement,
        status: "CLEAN",
      });
    } else {
      const isCurrent = () => {
        const latest = getSQLEditorTabsState();
        const tab = latest.tabsById.get(latest.currentTabId);
        const liveSheet = getSheet();
        return (
          !options.signal?.aborted &&
          hasSameSelectionInputs(currentTab, tab) &&
          canSelectDatabase(projectName, mode) &&
          !!liveSheet &&
          isSavedQueryReadableV1(liveSheet) &&
          isSavedQueryWritableV1(liveSheet)
        );
      };
      try {
        const updated = await maybeUpdateSavedQuery({
          tabId: currentTab.id,
          savedQuery,
          title: currentTab.title,
          database: connection.database,
          statement: currentTab.statement,
          signal: options.signal,
          connectionChange: { mode: nextMode, batchQueryContext, isCurrent },
        });
        if (!updated || options.signal?.aborted) return false;
      } catch {
        // RPC errors are surfaced by the interceptor; leave the drawer open.
        return false;
      }
    }
  }
  useSQLEditorStore.getState().setAsidePanelTab("SCHEMA");
  return true;
}

/**
 * Returns the dynamic menu items for a right-clicked tree node. Consumers
 * render the resulting items in their own context menu UI.
 */
export function useConnectionMenu(
  node: SQLEditorTreeNode | null,
  runSelection: RunSelection
) {
  const { t } = useTranslation();
  const project = useSQLEditorEditorState((s) => s.project);
  const setShowConnectionPanel = useSQLEditorStore(
    (s) => s.setShowConnectionPanel
  );
  const allowAdmin = useSQLEditorAllowAdmin(project);

  const items = useMemo<ConnectionMenuItem[]>(() => {
    if (!node || node.disabled) return [];

    const { type, target } = node.meta;
    const out: ConnectionMenuItem[] = [];

    if (isConnectableSQLEditorTreeNode(node)) {
      const database = target as Database;
      const connect = (newTab: boolean, mode?: SQLEditorTabMode) =>
        runSelection(async (signal) => {
          const accepted = await setConnection({
            database,
            newTab,
            mode,
            signal,
          });
          if (accepted && !signal.aborted) setShowConnectionPanel(false);
        });
      if (instanceOfSQLEditorTreeNode(node)) {
        out.push({
          key: "connect",
          label: t("database.select"),
          icon: <LinkIcon className="size-4" />,
          onSelect: () => connect(false),
        });
        out.push({
          key: "connect-in-new-tab",
          label: t("sql-editor.open-in-new-tab"),
          icon: <LinkIcon className="size-4" />,
          onSelect: () => connect(true),
        });
      }
      if (allowAdmin) {
        out.push({
          key: "connect-in-admin-mode",
          label: t("sql-editor.connect-in-admin-mode"),
          icon: <Wrench className="size-4" />,
          onSelect: () => connect(false, "ADMIN"),
        });
      }
    }

    if (type === "database") {
      const database = target as Database;
      out.push({
        key: "view-database-detail",
        label: t("sql-editor.view-database-detail"),
        icon: <ExternalLink className="size-4" />,
        onSelect: () => {
          const route = router.resolve(autoDatabaseRoute(database));
          window.open(route.href, "_blank");
        },
      });
      if (instanceV1HasAlterSchema(getInstanceResource(database))) {
        out.push({
          key: "alter-schema",
          label: t("database.edit-schema"),
          icon: <SquarePen className="size-4" />,
          onSelect: () => {
            void sqlEditorEvents.emit("alter-schema", {
              databaseName: database.name,
              schema: "",
              table: "",
            });
            setShowConnectionPanel(false);
          },
        });
      }
    }
    return out;
  }, [node, allowAdmin, t, setShowConnectionPanel, runSelection]);

  const handleSelect = useCallback(
    (key: ActionKey) => {
      items.find((item) => item.key === key)?.onSelect();
    },
    [items]
  );

  return { items, handleSelect };
}

import { create } from "@bufbuild/protobuf";
import { isUndefined } from "lodash-es";
import { extractSavedQueryConnection } from "@/lib/sqlEditorConnection";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import { openSavedQueryByName } from "@/modules/sql-editor/model/Sheet";
import { useAppStore } from "@/stores/app";
import { isValidProjectName } from "@/types";
import { SavedQuerySchema } from "@/types/proto-es/v1/saved_query_service_pb";
import { isSavedQueryWritableV1 } from "@/utils/v1/savedQuery";
import { getSQLEditorEditorState } from "./editor";
import { getSQLEditorTabsState } from "./tab";
import type { SavedQuerySaveSlice, SQLEditorSliceCreator } from "./types";

type SaveWorksheet = SavedQuerySaveSlice["maybeUpdateSavedQuery"];

// Autosave and connection changes both write SQL and database. Order them
// before async database resolution, independently for each worksheet.
function serializeSaves(save: SaveWorksheet): SaveWorksheet {
  const pending = new Map<string, ReturnType<SaveWorksheet>>();
  return async (options) => {
    const key = options.savedQuery ?? options.tabId;
    const previous = pending.get(key);
    const run = () => save(options);
    const next = previous ? previous.then(run, run) : run();
    pending.set(key, next);
    try {
      return await next;
    } finally {
      if (pending.get(key) === next) pending.delete(key);
    }
  };
}

export const createSavedQuerySaveSlice: SQLEditorSliceCreator<
  SavedQuerySaveSlice
> = (set, get) => ({
  autoSaveController: null,

  setAutoSaveController: (controller) =>
    set({ autoSaveController: controller }),

  abortAutoSave: () => {
    const controller = get().autoSaveController;
    if (controller) {
      controller.abort();
      set({ autoSaveController: null });
    }
  },

  maybeSwitchProject: async (projectName, isCurrent) => {
    const editorStore = getSQLEditorEditorState();
    const canSwitch = isCurrent ?? (() => true);
    if (!canSwitch()) return;
    // A guarded picker prepares a destination without invalidating the
    // current editor context if the member cancels or changes tabs.
    if (!isCurrent) editorStore.setProjectContextReady(false);
    try {
      if (!isValidProjectName(projectName)) {
        return;
      }
      const project = await useAppStore.getState().fetchProject(projectName);
      if (!project || !canSwitch()) {
        return;
      }
      // Fetch IAM policy so `hasProjectPermissionV2` sees the bindings.
      await useAppStore
        .getState()
        .loadProjectIamPolicy(project.name)
        .catch(() => undefined);
      if (!canSwitch()) return;
      editorStore.setProject(project.name, { ready: !isCurrent });
      await sqlEditorEvents.emit("project-context-ready", {
        project: project.name,
      });
      return project.name;
    } catch {
      // ignore
    } finally {
      if (!isCurrent) {
        getSQLEditorEditorState().setProjectContextReady(true);
      }
    }
  },

  maybeUpdateSavedQuery: serializeSaves(
    async ({
      tabId,
      connectionChange,
      savedQuery,
      title,
      database,
      statement,
      folders,
      signal,
    }) => {
      const isCurrent = () => {
        const tab = getSQLEditorTabsState().tabsById.get(tabId);
        return (
          !signal?.aborted &&
          !!tab &&
          tab.savedQuery === savedQuery &&
          tab.statement === statement &&
          (connectionChange
            ? connectionChange.isCurrent()
            : tab.connection.database === database)
        );
      };
      if (!isCurrent()) return;
      const connection = connectionChange
        ? await extractSavedQueryConnection({ database })
        : undefined;
      if (!isCurrent() || (connection && connection.database !== database))
        return;
      const savedQueryStore = useAppStore.getState();

      const currentSheet = savedQuery
        ? savedQueryStore.getSavedQueryByName(savedQuery)
        : undefined;
      // A queued autosave may have lost write access while another save ran.
      if (
        savedQuery &&
        (!currentSheet || !isSavedQueryWritableV1(currentSheet))
      ) {
        return;
      }
      const originalTitle = getSQLEditorTabsState().tabsById.get(tabId)?.title;

      if (savedQuery && currentSheet) {
        const updateMask = ["database", "content"];
        const patched = {
          ...currentSheet,
          database,
          content: new TextEncoder().encode(statement),
        };
        if (title !== undefined) {
          patched.title = title;
          updateMask.push("title");
        }
        if (!isUndefined(folders)) {
          patched.folder = folders.join("/");
          updateMask.push("folder");
        }
        // Edits or leaving the project invalidate the tab snapshot, not the
        // server write. Never replace a newer cached worksheet.
        const updated = await savedQueryStore.patchSavedQuery(
          patched,
          updateMask,
          signal,
          () =>
            savedQueryStore.getSavedQueryByName(savedQuery) === currentSheet &&
            (!connectionChange || isCurrent())
        );
        if (!updated) {
          return;
        }
      }

      const tabStore = getSQLEditorTabsState();
      const tab = tabStore.tabsById.get(tabId);
      if (!tab || tab.savedQuery !== savedQuery) return;
      const applyTitle = title !== undefined && tab.title === originalTitle;
      if (!isCurrent()) {
        if (applyTitle && !connectionChange && !signal?.aborted) {
          tabStore.updateTab(tabId, { title });
        }
        return;
      }
      const current = tab.connection;
      return tabStore.updateTab(tabId, {
        status: "CLEAN",
        ...(connectionChange &&
          connection && {
            connection:
              current?.database === database &&
              current.instance === connection.instance
                ? { ...current, ...connection }
                : connection,
            mode: connectionChange.mode,
            batchQueryContext: connectionChange.batchQueryContext,
          }),
        ...(applyTitle && { title }),
      });
    }
  ),

  createSavedQuery: async ({
    tabId,
    title,
    statement = "",
    folders = [],
    database = "",
    signal,
  }) => {
    const editorStore = getSQLEditorEditorState();
    const savedQueryStore = useAppStore.getState();

    const savedQueryTitle = title ?? "";
    const connection = await extractSavedQueryConnection({ database });

    const newSavedQuery = await savedQueryStore.createSavedQuery(
      create(SavedQuerySchema, {
        title: savedQueryTitle,
        database,
        content: new TextEncoder().encode(statement),
        project: editorStore.project,
        folder: folders.join("/"),
      }),
      signal
    );

    if (signal?.aborted) {
      throw new DOMException("Aborted", "AbortError");
    }

    if (tabId) {
      const tabStore = getSQLEditorTabsState();
      const currentTab = tabStore.tabsById.get(tabId);
      if (!currentTab || currentTab.savedQuery) return;
      const statementChanged = currentTab.statement !== statement;
      const databaseChanged =
        currentTab.connection.instance !== connection.instance ||
        currentTab.connection.database !== connection.database;
      return tabStore.updateTab(tabId, {
        status: statementChanged || databaseChanged ? "DIRTY" : "CLEAN",
        title: savedQueryTitle,
        savedQuery: newSavedQuery.name,
      });
    }

    const tab = await openSavedQueryByName({
      savedQuery: newSavedQuery.name,
      forceNewTab: true,
    });
    queueMicrotask(() => {
      if (tab && !tab.connection?.database) {
        // The zustand store itself owns the UI-state slice, so we can
        // call the action directly through `get()` (avoids the
        // dynamic-import dance we use for cross-store calls).
        get().setShowConnectionPanel(true);
      }
    });
    return tab;
  },
});

// Re-export the SavedQuery proto type so callers don't have to plumb the
// proto path themselves.

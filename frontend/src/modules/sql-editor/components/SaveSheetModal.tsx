import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { FormField, FormFieldGroup } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { useSQLEditorEvent } from "@/hooks/useSQLEditorEvent";
import { useSheetContextByView } from "@/modules/sql-editor/model/Sheet";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { SQLEditorTab } from "@/types";
import { UNKNOWN_ID } from "@/types";
import { canCreateSavedQueryInProject, extractSavedQueryID } from "@/utils";
import { FolderForm } from "./FolderForm";

export function SaveSheetModal() {
  const { t } = useTranslation();
  const abortAutoSave = useSQLEditorStore((s) => s.abortAutoSave);
  const maybeUpdateSavedQuery = useSQLEditorStore(
    (s) => s.maybeUpdateSavedQuery
  );
  const createSavedQuery = useSQLEditorStore((s) => s.createSavedQuery);
  const sheetContext = useSheetContextByView("my");
  const project = useSQLEditorEditorState((s) => s.project);

  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const [folder, setFolder] = useState("");
  const [dialogTabId, setDialogTabId] = useState("");
  const creating = useSQLEditorTabState((s) => {
    const tab = s.tabsById.get(dialogTabId);
    return !tab?.savedQuery && tab?.status === "SAVING";
  });

  // A manual save opens the modal when the saved query has never been saved
  // OR is still untitled, so the user can give it a title rather than
  // silently persisting an "Untitled" savedQuery. Auto-save never reaches
  // here (it calls `maybeUpdateSavedQuery` directly).
  const needShowModal = (tab: SQLEditorTab) =>
    !tab.savedQuery || !tab.title.trim();

  const doSaveSheet = async (
    tab?: SQLEditorTab,
    tabTitle?: string,
    tabFolder?: string
  ) => {
    // Autosave can attach a worksheet while the user is entering a title.
    const tabs = getSQLEditorTabsState();
    const effectiveTab = tab ?? tabs.tabsById.get(dialogTabId);
    if (!effectiveTab) {
      setOpen(false);
      return;
    }
    // Silent path passes title + folder explicitly because React state setters
    // are async — reading state here would observe the prior modal's values.
    // Empty titles are allowed; surfaces render an "Untitled" placeholder.
    const effectiveTitle = tabTitle ?? title;
    const effectiveFolder = tabFolder ?? folder;

    if (!effectiveTab.savedQuery && effectiveTab.status === "SAVING") return;
    abortAutoSave();

    const { savedQuery, connection, statement, id: tabId } = effectiveTab;
    const folders = sheetContext.getFoldersForSavedQuery(effectiveFolder);

    const sheetId = extractSavedQueryID(savedQuery ?? "");
    if (sheetId !== String(UNKNOWN_ID)) {
      await maybeUpdateSavedQuery({
        tabId,
        savedQuery,
        title: effectiveTitle,
        database: connection.database,
        statement,
        folders,
      });
    } else {
      // A pending debounce must not start a second create during manual save.
      tabs.updateTab(tabId, { status: "SAVING" });
      try {
        await createSavedQuery({
          tabId,
          title: effectiveTitle,
          statement,
          database: connection.database,
          folders,
        });
      } finally {
        if (getSQLEditorTabsState().tabsById.get(tabId)?.status === "SAVING") {
          tabs.updateTab(tabId, { status: effectiveTab.status });
        }
      }
    }

    setOpen(false);
  };

  useSQLEditorEvent("save-sheet", ({ tab, editTitle }) => {
    // Both the toolbar button and Cmd/Ctrl+S land here, so this is where a
    // save that would create a saved query is refused -- the toolbar hides
    // its button, but the shortcut has no affordance to hide. The draft
    // stays in the tab; nothing is lost, nothing is sent.
    if (!tab.savedQuery && !canCreateSavedQueryInProject(project)) {
      return;
    }
    setTitle(tab.title);
    setDialogTabId(tab.id);

    // Compute the folder synchronously: for an already-saved saved query, use
    // its current pwd; otherwise reset. We then both reflect this in state
    // (for the modal-open path) AND pass it explicitly into doSaveSheet
    // (for the silent path) — bypassing React's async setState batching.
    let nextFolder = "";
    if (tab.savedQuery) {
      const savedQuery = useAppStore
        .getState()
        .getSavedQueryByName(tab.savedQuery);
      if (savedQuery) {
        nextFolder = sheetContext.getPwdForSavedQuery(savedQuery);
      }
    }
    setFolder(nextFolder);

    if (needShowModal(tab) || editTitle) {
      setOpen(true);
    } else {
      void doSaveSheet(tab, tab.title, nextFolder);
    }
  });

  const close = () => setOpen(false);

  return (
    <Dialog open={open} onOpenChange={(next) => !next && close()}>
      <DialogContent className="w-[32rem] max-w-[calc(100vw-8rem)] 2xl:max-w-[calc(100vw-8rem)] p-4">
        <DialogTitle>{t("sql-editor.save-sheet")}</DialogTitle>
        <div className="flex flex-col gap-y-4">
          <FormFieldGroup density="compact">
            <FormField title={t("common.title")}>
              <Input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder={t("common.untitled")}
                maxLength={200}
                autoComplete="off"
              />
            </FormField>
            <FolderForm folder={folder} onFolderChange={setFolder} />
          </FormFieldGroup>
          <div className="flex justify-end gap-x-2 mt-4">
            <Button appearance="outline" onClick={close}>
              {t("common.close")}
            </Button>
            <Button disabled={creating} onClick={() => void doSaveSheet()}>
              {t("common.save")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

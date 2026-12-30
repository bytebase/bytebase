import {
  ChevronLeft,
  MoreHorizontal,
  Save,
  Share2,
  Upload,
  Wrench,
} from "lucide-react";
import type { ChangeEvent } from "react";
import { useCallback, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Tooltip } from "@/components/ui/tooltip";
import { useSavedQueryAndTab } from "@/hooks/useSavedQueryAndTab";
import { RUN_QUERY_PRODUCT_INTRO, useProductIntro } from "@/lib/productIntro";
import {
  useConnectionOfCurrentSQLEditorTab,
  useSQLEditorAllowAdmin,
} from "@/modules/sql-editor/hooks/useSQLEditorState";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useCurrentSQLEditorTab,
  useIsDisconnected,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { SQLEditorQueryParams } from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  canCreateSavedQueryInProject,
  instanceV1AllowsExplain,
  isSavedQueryWritableV1,
  keyboardShortcutStr,
  MAX_UPLOAD_FILE_SIZE_MB,
} from "@/utils";
import { hasProjectPermissionV2 } from "@/utils/iam/permission";
import { explainQueryOption } from "@/utils/queryPlanEngines";
import { getDatabaseProject } from "@/utils/v1/database";
import { ChooserGroup } from "./ChooserGroup";
import { ContainerChooser } from "./ContainerChooser";
import { OpenAIButton } from "./OpenAIButton";
import { QueryContextSettingPopover } from "./QueryContextSettingPopover";
import { RunQueryButton } from "./RunQueryButton";
import { SharePopoverBody } from "./SharePopoverBody";
import { FileContentPreviewModal } from "./StandardPanel/FileContentPreviewModal";

type Props = {
  readonly onExecute?: (params: SQLEditorQueryParams) => void;
};

/**
 * Top toolbar in the SQL editor, left to right:
 *   Run (+ menu) / Connection chooser | Save / Share / More (Upload SQL, Admin mode) / Agent.
 *
 * `onExecute` is optional because `TerminalPanel` mounts the toolbar in
 * ADMIN mode where the Run button is replaced by Exit admin mode.
 */
export function EditorAction({ onExecute }: Props) {
  const { t } = useTranslation();
  const { currentSheet: currentSavedQuery, isReadOnly } = useSavedQueryAndTab();
  const { instance, database } = useConnectionOfCurrentSQLEditorTab();

  const [shareOpen, setShareOpen] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // Zustand selectors read fields directly off the active tab, so
  // in-place mutations (statement / status / connection.* via immer
  // produce) emit fresh slices and propagate through React without a
  // per-field workaround.
  const currentTab = useCurrentSQLEditorTab();
  const tabStatement = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.statement ?? ""
  );
  const tabStatus = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.status
  );
  const tabMode = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.mode
  );
  const tabSavedQuery = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.savedQuery ?? ""
  );
  const tabConnectionTable = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.table ?? ""
  );
  const isDisconnected = useIsDisconnected();
  const project = useSQLEditorEditorState((s) => s.project);
  const allowAdmin = useSQLEditorAllowAdmin(project);

  const isAdminMode = tabMode === "ADMIN";
  const showSheetsFeature = tabMode === "SAVED_QUERY";
  const allowUpload = showSheetsFeature && !!currentTab && !isReadOnly;
  const showAdminModeItem = allowAdmin && tabMode === "SAVED_QUERY";
  const isEmptyStatement = !currentTab || tabStatement === "";
  const isCosmosDBWithoutContainer =
    instance.engine === Engine.COSMOSDB && !tabConnectionTable;

  const allowQuery = (() => {
    if (isDisconnected) return false;
    if (isEmptyStatement) return false;
    if (isCosmosDBWithoutContainer) return false;
    return true;
  })();

  useProductIntro({
    id: RUN_QUERY_PRODUCT_INTRO,
    title: t("workspace-setup-guide.steps.query-data"),
    description: t("workspace-setup-guide.descriptions.query-data"),
    disabled: isAdminMode || !allowQuery,
  });

  const canWriteSheet = (() => {
    if (!tabSavedQuery) return false;
    const sheet = useAppStore.getState().getSavedQueryByName(tabSavedQuery);
    return sheet ? isSavedQueryWritableV1(sheet) : false;
  })();

  const allowSave = (() => {
    if (!showSheetsFeature || !currentTab) return false;
    if (!tabSavedQuery) {
      // A local copy stays clean to avoid autosave, but can be saved explicitly.
      return (
        canCreateSavedQueryInProject(project) &&
        (tabStatus !== "CLEAN" || tabStatement.trim() !== "")
      );
    }
    if (!canWriteSheet) return false;
    const sheet = useAppStore.getState().getSavedQueryByName(tabSavedQuery);
    return (
      tabStatus !== "CLEAN" ||
      (!!sheet && sheet.database !== currentTab.connection.database)
    );
  })();

  const allowShare = (() => {
    if (!currentTab) return false;
    if (tabStatus !== "CLEAN") return false;
    if (isEmptyStatement || isDisconnected) return false;
    return canWriteSheet;
  })();

  const showQueryContextSettingPopover =
    !!currentTab && !!instance && !isAdminMode;

  const runQuery = (explain: boolean) => {
    if (!currentTab || !onExecute) return;
    const statement = currentTab.selectedStatement || currentTab.statement;
    onExecute({
      statement,
      connection: { ...currentTab.connection },
      engine: instance.engine,
      explain,
      ...(explain ? { queryOption: explainQueryOption(instance.engine) } : {}),
      selection: currentTab.editorState.selection,
    });
  };

  const enterAdminMode = () => {
    getSQLEditorTabsState().updateCurrentTab({ mode: "ADMIN" });
  };

  const exitAdminMode = () => {
    // Inlined to avoid pulling `@/types` (monaco-editor transitive) into the
    // React bundle. Matches `DEFAULT_SQL_EDITOR_TAB_MODE` in `@/types/sqlEditor/tab`.
    getSQLEditorTabsState().updateCurrentTab({ mode: "SAVED_QUERY" });
  };

  const handleClickSave = () => {
    if (!currentTab) return;
    void sqlEditorEvents.emit("save-sheet", { tab: currentTab });
  };

  const cleanupFileUpload = useCallback(() => {
    setSelectedFile(null);
    if (fileInputRef.current) {
      fileInputRef.current.value = "";
    }
  }, []);

  const handleFileChange = useCallback(
    (event: ChangeEvent<HTMLInputElement>) => {
      const file = event.target.files?.[0];
      const resetInput = () => {
        if (fileInputRef.current) {
          fileInputRef.current.value = "";
        }
      };
      if (!file) {
        resetInput();
        return;
      }
      if (file.size > MAX_UPLOAD_FILE_SIZE_MB * 1024 * 1024) {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("issue.upload-sql-file-max-size-exceeded", {
            size: `${MAX_UPLOAD_FILE_SIZE_MB}MB`,
          }),
        });
        resetInput();
        return;
      }
      setSelectedFile(file);
      resetInput();
    },
    [t]
  );

  const handleConfirmUpload = useCallback(
    (statement: string) => {
      if (allowUpload) {
        void sqlEditorEvents.emit("upload-sql-content", { content: statement });
      }
      cleanupFileUpload();
    },
    [allowUpload, cleanupFileUpload]
  );

  return (
    <div className="w-full flex flex-wrap gap-2 justify-between sm:items-center p-2 border-b bg-background">
      <div className="action-left flex flex-wrap items-center gap-2 min-w-0">
        {isAdminMode && (
          <Button
            appearance="outline"
            size="sm"
            className="gap-1 border-dashed"
            onClick={(e) => {
              e.stopPropagation();
              exitAdminMode();
            }}
          >
            <ChevronLeft className="size-4" />
            <span>{t("sql-editor.admin-mode.exit")}</span>
          </Button>
        )}

        {!isAdminMode &&
          (isCosmosDBWithoutContainer ? (
            <div className="inline-flex">
              <ContainerChooser variant="run" />
              <QueryContextSettingPopover
                disabled={!showQueryContextSettingPopover}
              />
            </div>
          ) : (
            <RunQueryButton
              disabled={!allowQuery}
              productIntroTarget={RUN_QUERY_PRODUCT_INTRO}
              settingsDisabled={!showQueryContextSettingPopover}
              onClick={() => runQuery(false)}
              onExplain={
                instanceV1AllowsExplain(instance.engine)
                  ? () => runQuery(true)
                  : undefined
              }
              explainDisabledReason={
                hasProjectPermissionV2(
                  getDatabaseProject(database),
                  "bb.sql.explain"
                )
                  ? undefined
                  : t("sql-editor.query-plan-requires-explain")
              }
            />
          ))}

        <ChooserGroup />
      </div>

      <div className="action-right gap-x-2 flex shrink-0 items-center sm:justify-end">
        {showSheetsFeature && (
          <>
            <Tooltip
              content={
                <span className="inline-flex items-center gap-1">
                  <span>{t("common.save")}</span>
                  <span>({keyboardShortcutStr("cmd_or_ctrl+S")})</span>
                </span>
              }
              side="bottom"
              render={
                <IconButton
                  icon={Save}
                  appearance="outline"
                  size="sm"
                  disabled={!allowSave}
                  onClick={handleClickSave}
                  aria-label={t("common.save")}
                />
              }
            >
              {null}
            </Tooltip>

            <Popover
              open={shareOpen}
              onOpenChange={(next) => {
                if (!allowShare && next) return;
                setShareOpen(next);
              }}
            >
              <PopoverTrigger
                render={
                  <IconButton
                    tooltip
                    icon={Share2}
                    appearance="outline"
                    size="sm"
                    disabled={!allowShare}
                    aria-label={t("common.share")}
                  />
                }
              />
              <PopoverContent align="end" sideOffset={4}>
                <SharePopoverBody savedQuery={currentSavedQuery} />
              </PopoverContent>
            </Popover>

            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <IconButton
                    tooltip
                    icon={MoreHorizontal}
                    appearance="outline"
                    size="sm"
                    aria-label={t("common.more")}
                  />
                }
              />
              <DropdownMenuContent align="end" sideOffset={4}>
                <DropdownMenuItem
                  disabled={!allowUpload}
                  onClick={() => fileInputRef.current?.click()}
                >
                  <Upload className="size-4" />
                  <span>{t("sql-editor.upload-file")}</span>
                </DropdownMenuItem>
                {showAdminModeItem && (
                  <DropdownMenuItem
                    disabled={isDisconnected}
                    onClick={enterAdminMode}
                  >
                    <Wrench className="size-4" />
                    <span>{t("sql-editor.admin-mode.self")}</span>
                  </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>

            <Input
              ref={fileInputRef}
              type="file"
              disabled={!allowUpload}
              accept=".sql,.txt,application/sql,text/plain"
              className="hidden"
              onChange={handleFileChange}
            />
            {selectedFile ? (
              <FileContentPreviewModal
                file={selectedFile}
                open
                onCancel={cleanupFileUpload}
                onConfirm={handleConfirmUpload}
              />
            ) : null}
          </>
        )}

        <OpenAIButton size="sm" />
      </div>
    </div>
  );
}

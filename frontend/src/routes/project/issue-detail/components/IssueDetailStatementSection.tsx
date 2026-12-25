import { clone, create } from "@bufbuild/protobuf";
import { Loader2, Upload } from "lucide-react";
import { type ChangeEvent, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { planServiceClientConnect, sheetServiceClientConnect } from "@/api";
import {
  captureEditorViewAnchor,
  type EditorViewAnchor,
  focusEditorAtAnchor,
  type IStandaloneCodeEditor,
  MonacoEditor,
  ReadonlyMonaco,
} from "@/components/monaco";
import { ReleaseInfoCard } from "@/components/release/ReleaseInfoCard";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useCurrentUser, useReleaseByName } from "@/hooks/useAppState";
import { useProjectByName } from "@/hooks/useProjectByName";
import { seedSheetStatement } from "@/hooks/useSheetStatement";
import { cn } from "@/lib/utils";
import { projectNamePrefix, pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { extractUserEmail } from "@/stores/modules/v1/common";
import {
  isValidDatabaseName,
  isValidReleaseName,
  languageOfEngineV1,
} from "@/types";
import {
  type Plan,
  type Plan_Spec,
  PlanSchema,
  UpdatePlanRequestSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import { type Release } from "@/types/proto-es/v1/release_service_pb";
import { GetSheetRequestSchema } from "@/types/proto-es/v1/sheet_service_pb";
import { extractDatabaseResourceName, hasProjectPermissionV2 } from "@/utils";
import { getStatementSize, MAX_UPLOAD_FILE_SIZE_MB } from "@/utils/sheet";
import { getInstanceResource } from "@/utils/v1/database";
import { sheetNameOfSpec } from "@/utils/v1/issue/plan";
import {
  extractSheetUID,
  getSheetStatement,
  setSheetStatement,
} from "@/utils/v1/sheet";
import { useIssueDetailContext } from "../context/IssueDetailContext";
import {
  createEmptyLocalSheet,
  getLocalSheetByName,
  removeLocalSheet,
} from "../utils/localSheet";

export function IssueDetailStatementSection({
  className,
  forceReadonly = false,
  spec,
}: {
  className?: string;
  forceReadonly?: boolean;
  spec: Plan_Spec;
}) {
  const { t } = useTranslation();
  const page = useIssueDetailContext();
  const { setEditing } = page;
  const fetchRelease = useAppStore((state) => state.fetchRelease);
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;
  const currentUser = useCurrentUser();
  const project = useProjectByName(`${projectNamePrefix}${page.projectId}`);
  const releaseName =
    spec.config?.case === "changeDatabaseConfig"
      ? spec.config.value.release
      : "";
  const sheetName = useMemo(() => sheetNameOfSpec(spec), [spec]);
  const release = useReleaseByName(
    isValidReleaseName(releaseName) ? releaseName : undefined
  );
  const [isLoading, setIsLoading] = useState(() =>
    isValidReleaseName(releaseName)
      ? false
      : seedSheetStatement(sheetName, getLocalSheetByName).isLoading
  );
  const [isSheetOversize, setIsSheetOversize] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).isTruncated
  );
  const [isDownloading, setIsDownloading] = useState(false);
  const [isEditing, setIsEditing] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [statement, setStatement] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).statement
  );
  const [draftStatement, setDraftStatement] = useState("");
  const [pendingUpload, setPendingUpload] = useState<string>();
  const inputRef = useRef<HTMLInputElement>(null);
  const readonlyEditorRef = useRef<IStandaloneCodeEditor | undefined>(
    undefined
  );
  const editAnchorRef = useRef<EditorViewAnchor | undefined>(undefined);

  const editingScope = useMemo(() => `statement:${spec.id}`, [spec.id]);
  const targetDatabaseName = useMemo(() => {
    if (spec.config?.case !== "changeDatabaseConfig") {
      return "";
    }
    return (spec.config.value.targets ?? []).find(isValidDatabaseName) ?? "";
  }, [spec]);
  const language = useMemo(() => {
    if (!targetDatabaseName) {
      return "sql";
    }
    const database = useAppStore
      .getState()
      .getDatabaseByName(targetDatabaseName);
    return languageOfEngineV1(getInstanceResource(database).engine);
  }, [targetDatabaseName]);
  const autoCompleteContext = useMemo(() => {
    if (!targetDatabaseName) {
      return undefined;
    }
    return {
      instance: extractDatabaseResourceName(targetDatabaseName).instance,
      database: targetDatabaseName,
      scene: "all" as const,
    };
  }, [targetDatabaseName]);
  const statementTitle =
    language === "sql" ? t("common.sql") : t("common.statement");
  const displayedStatement = isEditing ? draftStatement : statement;
  const isEmpty = displayedStatement.trim() === "";

  useEffect(() => {
    if (!isEditing) {
      setDraftStatement(statement);
    }
  }, [isEditing, statement]);

  useEffect(() => {
    if (!isEditing) editAnchorRef.current = undefined;
  }, [isEditing]);

  useEffect(() => {
    setEditing(editingScope, isEditing);
    return () => {
      setEditing(editingScope, false);
    };
  }, [editingScope, isEditing, setEditing]);

  useEffect(() => {
    setIsEditing(false);
    setDraftStatement("");
    setPendingUpload(undefined);
  }, [spec.id]);

  useEffect(() => {
    let canceled = false;

    const load = async () => {
      if (isValidReleaseName(releaseName)) {
        const cached = useAppStore.getState().getReleaseByName(releaseName);
        if (cached) {
          return;
        }
        try {
          setIsLoading(true);
          await fetchRelease(releaseName, true);
        } finally {
          if (!canceled) {
            setIsLoading(false);
          }
        }
        return;
      }

      if (!sheetName) {
        setStatement("");
        setIsSheetOversize(false);
        return;
      }

      // Resolve already-in-memory sheets synchronously (no loading/"No data"
      // flash on the first paint); only an uncached remote sheet needs a fetch.
      const seed = seedSheetStatement(sheetName, getLocalSheetByName);
      if (!seed.isLoading) {
        setStatement(seed.statement);
        setIsSheetOversize(seed.isTruncated);
        setIsLoading(false);
        return;
      }

      try {
        setIsLoading(true);
        const sheet = await useAppStore
          .getState()
          .getOrFetchSheetByName(sheetName);
        if (!sheet || canceled) {
          return;
        }
        const nextStatement = getSheetStatement(sheet);
        setStatement(nextStatement);
        setIsSheetOversize(getStatementSize(nextStatement) < sheet.contentSize);
      } finally {
        if (!canceled) {
          setIsLoading(false);
        }
      }
    };

    void load();

    return () => {
      canceled = true;
    };
  }, [fetchRelease, releaseName, sheetName]);

  if (isValidReleaseName(releaseName)) {
    return (
      <IssueDetailReleaseStatement
        className={className}
        isLoading={isLoading}
        release={release}
        releaseName={releaseName}
      />
    );
  }

  const canModifyStatement = Boolean(
    !forceReadonly &&
      !page.readonly &&
      !page.isCreating &&
      !page.plan?.hasRollout &&
      sheetName &&
      project &&
      (currentUser.email === extractUserEmail(page.plan?.creator || "") ||
        hasProjectPermissionV2(project, "bb.plans.update"))
  );
  const canEdit = canModifyStatement && !isSheetOversize;
  const hasChanges = isEditing && draftStatement !== statement;
  const canSave =
    !isSaving &&
    !isLoading &&
    Boolean(sheetName) &&
    draftStatement.trim() !== "" &&
    hasChanges;

  const handleBeginEdit = () => {
    editAnchorRef.current =
      readonlyEditorRef.current &&
      captureEditorViewAnchor(readonlyEditorRef.current);
    setDraftStatement(statement);
    setIsEditing(true);
  };

  const handleCancel = () => {
    setDraftStatement(statement);
    setIsEditing(false);
  };

  const downloadSheet = async () => {
    if (!sheetName) {
      return;
    }

    try {
      setIsDownloading(true);
      const uid = extractSheetUID(sheetName);
      const content = uid.startsWith("-")
        ? statement
        : new TextDecoder().decode(
            (
              await sheetServiceClientConnect.getSheet(
                create(GetSheetRequestSchema, {
                  name: sheetName,
                  raw: true,
                })
              )
            ).content
          );
      const filename = `${sheetName.split("/").pop() || "sheet"}.sql`;
      const blob = new Blob([content], { type: "text/plain" });
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = filename;
      document.body.appendChild(anchor);
      anchor.click();
      document.body.removeChild(anchor);
      URL.revokeObjectURL(url);
    } catch (error) {
      console.error("Failed to download sheet:", error);
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
    } finally {
      setIsDownloading(false);
    }
  };

  const handleUploadClick = () => {
    inputRef.current?.click();
  };

  const handleFileUpload = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) {
      return;
    }
    if (file.size > MAX_UPLOAD_FILE_SIZE_MB * 1024 * 1024) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("issue.upload-sql-file-max-size-exceeded", {
          size: `${MAX_UPLOAD_FILE_SIZE_MB}MB`,
        }),
      });
      return;
    }
    const nextStatement = await file.text();
    if (isSheetOversize && statement.trim() !== "") {
      setPendingUpload(nextStatement);
      return;
    }
    setDraftStatement(nextStatement);
    setIsEditing(true);
  };

  const patchPlanStatement = (
    plan: Plan,
    targetSpec: Plan_Spec,
    nextSheetName: string
  ) => {
    const planPatch = clone(PlanSchema, plan);
    const specToPatch = planPatch.specs.find(
      (candidate) => candidate.id === targetSpec.id
    );
    if (!specToPatch) {
      return undefined;
    }
    if (specToPatch.config?.case !== "changeDatabaseConfig") {
      return undefined;
    }
    specToPatch.config.value.sheet = nextSheetName;
    return planPatch;
  };

  const handleSave = async () => {
    if (!page.plan || !project || !sheetName || !canSave) {
      return;
    }

    try {
      setIsSaving(true);
      const sheet = createEmptyLocalSheet();
      setSheetStatement(sheet, draftStatement);
      const previousSheetName = sheetName;
      const createdSheet = await useAppStore
        .getState()
        .createSheet(project.name, sheet);
      const nextPlan = patchPlanStatement(page.plan, spec, createdSheet.name);
      if (!nextPlan) {
        return;
      }
      const request = create(UpdatePlanRequestSchema, {
        plan: nextPlan,
        updateMask: {
          paths: ["specs"],
        },
      });
      const response = await planServiceClientConnect.updatePlan(request);
      page.patchState({
        plan: response,
      });
      // Drop the orphaned local sheet only after the spec is committed —
      // an updatePlan failure would otherwise leave the spec referencing
      // a now-empty local entry, losing the user's typed content.
      if (extractSheetUID(previousSheetName).startsWith("-")) {
        removeLocalSheet(previousSheetName);
      }
      setStatement(draftStatement);
      setIsEditing(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      void page.refreshState();
    } catch (error) {
      console.error("Failed to update issue detail statement:", error);
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
    } finally {
      setIsSaving(false);
    }
  };

  return (
    <div className={cn("flex flex-col gap-y-2", className)}>
      <div className="flex items-center justify-between">
        <div
          className={cn(
            "flex items-center gap-x-1 text-base font-semibold",
            isEmpty && "text-error"
          )}
        >
          <span>{statementTitle}</span>
          {isEmpty && <span className="text-error">*</span>}
        </div>
        <Input
          ref={inputRef}
          accept=".sql,.txt,application/sql,text/plain"
          className="hidden"
          onChange={(event) => void handleFileUpload(event)}
          type="file"
        />
        <div className="flex items-center gap-x-2">
          {(canModifyStatement || isEditing) && (
            <div className="flex items-center gap-x-2">
              <Button
                onClick={handleUploadClick}
                size="xs"
                appearance="outline"
              >
                <Upload className="h-3.5 w-3.5" />
                {t("issue.upload-sql")}
              </Button>
              {!isEditing ? (
                canEdit ? (
                  <Button
                    onClick={handleBeginEdit}
                    size="xs"
                    appearance="outline"
                  >
                    {t("common.edit")}
                  </Button>
                ) : null
              ) : (
                <>
                  <Button
                    disabled={!canSave}
                    onClick={() => void handleSave()}
                    size="xs"
                    appearance="outline"
                  >
                    {isSaving && (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    )}
                    {t("common.save")}
                  </Button>
                  <Button
                    onClick={handleCancel}
                    size="xs"
                    appearance="secondary"
                  >
                    {t("common.cancel")}
                  </Button>
                </>
              )}
            </div>
          )}
        </div>
      </div>
      {isSheetOversize && (
        <Alert
          variant="warning"
          role="note"
          description={t("issue.statement-from-sheet-warning")}
          actions={
            sheetName ? (
              <AlertActions>
                <Button
                  disabled={isDownloading}
                  onClick={() => void downloadSheet()}
                  size="sm"
                  appearance="outline"
                  className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                >
                  {isDownloading && (
                    <Loader2 className="size-3.5 animate-spin" />
                  )}
                  {t("common.download")}
                </Button>
              </AlertActions>
            ) : undefined
          }
        />
      )}
      {isLoading ? (
        <div className="rounded-sm border border-control-border bg-background px-4 py-3 text-sm text-control-light">
          {t("common.loading")}
        </div>
      ) : statement || isEditing ? (
        <div className="relative overflow-hidden rounded-sm border border-control-border">
          {isEditing ? (
            <MonacoEditor
              autoCompleteContext={autoCompleteContext}
              className="relative h-auto max-h-[600px] min-h-[120px]"
              content={draftStatement}
              language={language}
              onChange={setDraftStatement}
              onReady={(_monaco, editor) => {
                const anchor = editAnchorRef.current;
                editAnchorRef.current = undefined;
                if (anchor) focusEditorAtAnchor(editor, anchor);
              }}
            />
          ) : (
            <ReadonlyMonaco
              className="relative h-auto max-h-[600px] min-h-[120px]"
              content={statement}
              language={language}
              onReady={(_monaco, editor) => {
                readonlyEditorRef.current = editor;
              }}
            />
          )}
        </div>
      ) : (
        <div className="rounded-sm border border-control-border bg-background px-4 py-3 text-sm text-control-light">
          {t("common.no-data")}
        </div>
      )}
      <Dialog
        open={pendingUpload !== undefined}
        onOpenChange={(open) => {
          if (!open) setPendingUpload(undefined);
        }}
      >
        <DialogContent className="max-w-lg">
          <DialogTitle>{t("issue.overwrite-current-statement")}</DialogTitle>
          <DialogFooter>
            <Button
              appearance="secondary"
              onClick={() => setPendingUpload(undefined)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              onClick={() => {
                if (pendingUpload === undefined) return;
                setDraftStatement(pendingUpload);
                setIsEditing(true);
                setPendingUpload(undefined);
              }}
            >
              {t("agent.plan-draft.replace-sql")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function IssueDetailReleaseStatement({
  className,
  isLoading,
  release,
  releaseName,
}: {
  className?: string;
  isLoading: boolean;
  release?: Release;
  releaseName: string;
}) {
  const { t } = useTranslation();
  return (
    <div className={cn("flex h-full flex-col gap-y-2", className)}>
      <Alert variant="info" description={t("release.change-tip")} />
      <ReleaseInfoCard
        isLoading={isLoading}
        release={release}
        releaseName={releaseName}
      />
    </div>
  );
}

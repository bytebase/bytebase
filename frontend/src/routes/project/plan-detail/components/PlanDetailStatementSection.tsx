import { clone, create, equals, toJsonString } from "@bufbuild/protobuf";
import { Loader2, Pencil, Table, Upload } from "lucide-react";
import {
  type ChangeEvent,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import {
  planServiceClientConnect,
  releaseServiceClientConnect,
  sheetServiceClientConnect,
} from "@/api";
import {
  captureEditorViewAnchor,
  type EditorViewAnchor,
  focusEditorAtAnchor,
  type IStandaloneCodeEditor,
  lineViewAnchor,
  MonacoEditor,
  type MonacoModule,
  ReadonlyMonaco,
} from "@/components/monaco";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { useReactiveRoute } from "@/hooks/useReactiveRoute";
import { seedSheetStatement } from "@/hooks/useSheetStatement";
import {
  AGENT_PLAN_DRAFT_EVENT,
  type AgentPlanDraftEventDetail,
  appendAgentPlanDraftSQL,
} from "@/lib/plan/agentDraftHandoff";
import {
  expandSpecTargets,
  transformReleaseCheckResultsToPlanCheckRuns,
} from "@/lib/plan/check";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { openAgentWithPrompt } from "@/modules/agent/logic/instanceConnectionHelp";
import { buildPlanCreatePrompt } from "@/modules/agent/logic/planIssueAssistance";
import { getDatabaseMentionLabel } from "@/modules/agent/logic/resourceMention";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  isValidDatabaseName,
  isValidReleaseName,
  languageOfEngineV1,
} from "@/types";
import {
  type Plan_Spec,
  Plan_SpecSchema,
  type PlanCheckRun,
  PlanSchema,
  UpdatePlanRequestSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import {
  type CheckReleaseResponse_CheckResult,
  GetReleaseRequestSchema,
  type Release,
} from "@/types/proto-es/v1/release_service_pb";
import { GetSheetRequestSchema } from "@/types/proto-es/v1/sheet_service_pb";
import { unknownDatabase } from "@/types/v1/database";
import { extractDatabaseResourceName, hasProjectPermissionV2 } from "@/utils";
import { engineSupportsSchemaEditor } from "@/utils/schemaEditor";
import { getStatementSize, MAX_UPLOAD_FILE_SIZE_MB } from "@/utils/sheet";
import { getInstanceResource } from "@/utils/v1/database";
import { extractPlanUID, sheetNameOfSpec } from "@/utils/v1/issue/plan";
import {
  exceedsSheetPreviewLimit,
  extractSheetUID,
  getSheetStatement,
  setSheetStatement,
} from "@/utils/v1/sheet";
import { useRegisterPlanSqlFixEditor } from "../hooks/usePlanSqlFixTarget";
import { usePlanStatementDomOwner } from "../hooks/usePlanStatementDomOwner";
import { usePlanDetailStore } from "../shared/stores/usePlanDetailStore";
import { usePlanDetailContext } from "../shell/PlanDetailContext";
import { affectedRowsSummary } from "../utils/affectedRows";
import {
  createEmptyLocalSheet,
  getLocalSheetByName,
  isSameStatementContent,
  removeLocalSheet,
  setLocalSheetStatement,
} from "../utils/localSheet";
import { getSQLAdviceMarkers } from "../utils/sqlAdvice";
import type { PlanSqlFixEditorSnapshot } from "../utils/sqlFixTarget";
import { AffectedRowsStrip } from "./AffectedRowsStrip";
import { ReleaseChangesRail } from "./changes/ReleaseChangesRail";
import { PlanDetailDraftChecks } from "./PlanDetailDraftChecks";
import { PlanDetailFieldLabel } from "./PlanDetailFieldLabel";
import { SchemaEditorSheet } from "./SchemaEditorSheet";
import { StatementThreadsLayer } from "./threads/StatementThreadsLayer";
import {
  completePreviewLineCount,
  sheetSha256OfName,
} from "./threads/threadModel";

// Both modes reserve the same gutter so line numbers and SQL stay aligned
// when entering or leaving edit mode. Keep these options stable: MonacoEditor
// re-applies options on every new object.
const STATEMENT_EDITOR_OPTIONS = {
  glyphMargin: true,
  lineNumbersMinChars: 2,
  lineDecorationsWidth: 24,
  selectionHighlight: false,
  occurrencesHighlight: "off",
} as const;

// A pinned sticky-scroll line would paint the editor's white over the
// statement's gray ground, and over the thread view zones.
const READONLY_EDITOR_OPTIONS = {
  ...STATEMENT_EDITOR_OPTIONS,
  stickyScroll: { enabled: false },
} as const;

const THREADS_EDITOR_OPTIONS = {
  ...READONLY_EDITOR_OPTIONS,
  selectOnLineNumbers: false,
} as const;

const EMPTY_CHECK_RUNS: PlanCheckRun[] = [];

export function PlanDetailStatementSection({
  className,
  planCheckRuns = EMPTY_CHECK_RUNS,
  spec,
  statementVersion = 0,
}: {
  className?: string;
  planCheckRuns?: PlanCheckRun[];
  spec: Plan_Spec;
  statementVersion?: number;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const route = useReactiveRoute();
  const workspace = useAppStore((s) => s.workspaceResourceName());
  const actor = useAppStore((s) => s.currentUser?.name ?? "");
  const { setEditing } = page;
  const databasesByName = useAppStore((s) => s.databasesByName);
  const dbGroupsByName = useAppStore((s) => s.dbGroupsByName);
  const currentUser = page.currentUser;
  const project = page.project;
  const releaseName =
    spec.config?.case === "changeDatabaseConfig"
      ? spec.config.value.release
      : "";
  const sheetName = useMemo(() => sheetNameOfSpec(spec), [spec]);
  const [release, setRelease] = useState<Release>();
  const [isLoading, setIsLoading] = useState(() =>
    isValidReleaseName(releaseName)
      ? false
      : seedSheetStatement(sheetName, getLocalSheetByName).isLoading
  );
  const [isSheetOversize, setIsSheetOversize] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).isTruncated
  );
  const [isDownloading, setIsDownloading] = useState(false);
  const [isEditing, setIsEditing] = useState(page.isCreating);
  const [localPresentation, setLocalPresentation] = useState(false);
  const draftOrigin = useRef<object | undefined>(undefined);
  const sheetLoad = useMemo(
    () => ({ sheetName, statementVersion }),
    [sheetName, statementVersion]
  );
  const [loadedSheet, setLoadedSheet] = useState<typeof sheetLoad>();
  const [isSaving, setIsSaving] = useState(false);
  const [statement, setStatement] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).statement
  );
  const [draftStatement, setDraftStatement] = useState("");
  const [pendingUpload, setPendingUpload] = useState<string>();
  const [inlineChecks, setInlineChecks] = useState<{
    content?: Uint8Array;
    results?: CheckReleaseResponse_CheckResult[];
    targets: string;
  }>();
  const [isSchemaEditorOpen, setIsSchemaEditorOpen] = useState(false);
  const [pendingAgentDraft, setPendingAgentDraft] =
    useState<AgentPlanDraftEventDetail>();
  const inputRef = useRef<HTMLInputElement>(null);
  // The read-only editor instance, captured whenever one is created so the
  // threads layer can attach even if threads become enabled later. Editing,
  // an asynchronous sheet load, or an emptied statement unmounts and disposes
  // it; forget it whenever that happens so the layer never binds to a
  // disposed editor while the next one is still loading.
  const [readonlyEditor, setReadonlyEditor] = useState<{
    editor: IStandaloneCodeEditor;
    monaco: MonacoModule;
  }>();
  const handleReaderReady = useCallback(
    (monaco: MonacoModule, editor: IStandaloneCodeEditor) => {
      setReadonlyEditor({ editor, monaco });
    },
    []
  );
  const [editingEditor, setEditingEditor] = useState<IStandaloneCodeEditor>();
  const editAnchorRef = useRef<EditorViewAnchor | undefined>(undefined);
  const focusAppliedSqlRef = useRef(false);
  const threadFocus = usePlanDetailStore((state) => state.threadFocus);
  const clearThreadFocus = usePlanDetailStore(
    (state) => state.clearThreadFocus
  );

  const editingScope = useMemo(() => `statement:${spec.id}`, [spec.id]);
  const targetDatabaseName = useMemo(() => {
    if (spec.config?.case !== "changeDatabaseConfig") {
      return "";
    }
    return (spec.config.value.targets ?? []).find(isValidDatabaseName) ?? "";
  }, [spec]);
  // All valid database targets — used by Schema Editor to load template metadata.
  const targetDatabaseNames = useMemo(() => {
    if (spec.config?.case !== "changeDatabaseConfig") return [];
    return (spec.config.value.targets ?? []).filter(isValidDatabaseName);
  }, [spec]);
  // Hydrate target databases so the engine check below isn't flying blind on
  // the unknownDatabase() stub returned for cache misses.
  useEffect(() => {
    if (targetDatabaseNames.length > 0) {
      void useAppStore.getState().batchGetOrFetchDatabases(targetDatabaseNames);
    }
  }, [targetDatabaseNames]);
  // Show Schema Editor only when at least one target's engine supports it.
  // Memoized on the databasesByName subscription so eligibility flips on once
  // the store hydrates the targets — otherwise a Plan opened before its targets
  // are cached would render with the button perpetually hidden.
  const schemaEditorEligible = useMemo(() => {
    if (targetDatabaseNames.length === 0) return false;
    return targetDatabaseNames.some((name) => {
      const db = databasesByName[name];
      if (!db || !isValidDatabaseName(db.name)) return false;
      return engineSupportsSchemaEditor(getInstanceResource(db).engine);
    });
  }, [targetDatabaseNames, databasesByName]);
  const language = useMemo(() => {
    if (!targetDatabaseName) return "sql";
    const database = databasesByName[targetDatabaseName] ?? unknownDatabase();
    return languageOfEngineV1(getInstanceResource(database).engine);
  }, [databasesByName, targetDatabaseName]);
  const autoCompleteContext = useMemo(() => {
    if (!targetDatabaseName) return undefined;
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
  const markers = useMemo(
    () => getSQLAdviceMarkers(planCheckRuns),
    [planCheckRuns]
  );

  useEffect(() => {
    if (!isEditing) {
      setDraftStatement(statement);
    }
  }, [isEditing, statement]);

  useEffect(() => {
    setEditing(editingScope, isEditing);
    return () => setEditing(editingScope, false);
  }, [editingScope, isEditing, setEditing]);

  // Pending draft specs (not yet on the backend) start in edit mode so the
  // user can immediately type the SQL that will commit the spec.
  const isPendingDraft = !page.plan.specs.some(
    (candidate) => candidate.id === spec.id
  );
  useEffect(() => {
    // Depend on the boolean (not the specs array) so poll-driven refreshes
    // — which produce a new specs reference but the same membership — don't
    // wipe the user's in-progress edits.
    if (!draftOrigin.current) {
      setIsEditing(page.isCreating || isPendingDraft);
      setDraftStatement("");
    }
  }, [page.isCreating, isPendingDraft, spec.id]);

  useEffect(() => {
    setPendingUpload(undefined);
  }, [page.pageKey, spec.id]);

  useEffect(() => {
    let canceled = false;

    const load = async () => {
      if (isValidReleaseName(releaseName)) {
        try {
          setIsLoading(true);
          const nextRelease = await releaseServiceClientConnect.getRelease(
            create(GetReleaseRequestSchema, { name: releaseName })
          );
          if (!canceled) {
            setRelease(nextRelease);
          }
        } catch {
          if (!canceled) {
            setRelease(undefined);
          }
        } finally {
          if (!canceled) setIsLoading(false);
        }
        return;
      }

      if (!sheetName) {
        setStatement("");
        if (!draftOrigin.current) setDraftStatement("");
        setRelease(undefined);
        setIsSheetOversize(false);
        return;
      }

      // Resolve already-in-memory sheets synchronously (no loading/"No data"
      // flash on the first paint); only an uncached remote sheet needs a fetch.
      const seed = seedSheetStatement(sheetName, getLocalSheetByName);
      if (!seed.isLoading) {
        setStatement(seed.statement);
        if (!draftOrigin.current) setDraftStatement(seed.statement);
        setLoadedSheet(sheetLoad);
        setIsSheetOversize(seed.isTruncated);
        setIsLoading(false);
        return;
      }

      try {
        setIsLoading(true);
        const sheet = await useAppStore
          .getState()
          .getOrFetchSheetByName(sheetName);
        if (!sheet || canceled) return;
        const nextStatement = getSheetStatement(sheet);
        setStatement(nextStatement);
        if (!draftOrigin.current) setDraftStatement(nextStatement);
        setLoadedSheet(sheetLoad);
        setIsSheetOversize(getStatementSize(nextStatement) < sheet.contentSize);
      } finally {
        if (!canceled) setIsLoading(false);
      }
    };

    void load();
    return () => {
      canceled = true;
    };
  }, [releaseName, sheetName, sheetLoad]);

  const hasSingleDatabaseTarget =
    spec.config?.case === "changeDatabaseConfig" &&
    spec.config.value.targets?.length === 1 &&
    isValidDatabaseName(spec.config.value.targets[0]);

  const canModifyStatement = Boolean(
    !page.readonly &&
      !page.plan.hasRollout &&
      sheetName &&
      project &&
      (page.isCreating ||
        currentUser.name === page.plan.creator ||
        hasProjectPermissionV2(project, "bb.plans.update"))
  );
  const expandedTargets = useMemo(
    () =>
      expandSpecTargets(spec, (name) =>
        dbGroupsByName?.[name]?.matchedDatabases.map(
          (database) => database.name
        )
      ),
    [dbGroupsByName, spec]
  );
  const savedSpec = page.plan.specs.find(
    (candidate) => candidate.id === spec.id
  );
  const savedPlanId = extractPlanUID(page.plan.name);
  const sheetSha256 = sheetSha256OfName(sheetName);
  const availableSource = Boolean(
    page.ready &&
      !page.isCreating &&
      canModifyStatement &&
      !isLoading &&
      !isSheetOversize &&
      loadedSheet === sheetLoad &&
      !releaseName &&
      actor &&
      actor === currentUser.name &&
      workspace &&
      project?.name &&
      savedPlanId &&
      page.plan.name === `${project.name}/plans/${savedPlanId}` &&
      sheetSha256 &&
      sheetName === `${project.name}/sheets/${sheetSha256}` &&
      spec.config.case === "changeDatabaseConfig" &&
      savedSpec &&
      equals(Plan_SpecSchema, savedSpec, spec)
  );
  const sourceKey = JSON.stringify([
    actor,
    workspace,
    route.fullPath,
    page.pageKey,
    project?.name,
    page.plan.name,
    page.plan.state,
    page.plan.approvalStatus,
    page.plan.issueStatus,
    toJsonString(Plan_SpecSchema, spec),
    expandedTargets,
    availableSource,
  ]);
  // A new source occurrence stays distinct even if the server later restores
  // the exact previous SQL, targets, or edition.
  const source = useMemo(
    () => ({ sourceKey, statement, sheetLoad }),
    [sourceKey, statement, sheetLoad]
  );
  const liveSource = useRef<typeof source | undefined>(source);
  const livePlan = useRef(page.plan);
  useLayoutEffect(() => {
    liveSource.current = source;
    livePlan.current = page.plan;
    return () => {
      liveSource.current = undefined;
    };
  }, [source, page.plan]);
  const sourceStale = !!draftOrigin.current && draftOrigin.current !== source;
  const activityRequested = threadFocus?.specId === spec.id;
  const localMode = localPresentation && (!activityRequested || sourceStale);
  const nativeEditing = isEditing && !localMode;
  const showsReadonlyEditor =
    !isLoading && !nativeEditing && Boolean(statement || draftStatement);
  useEffect(() => {
    if (localPresentation && !localMode) setLocalPresentation(false);
  }, [localPresentation, localMode]);
  useEffect(() => {
    if (!showsReadonlyEditor) setReadonlyEditor(undefined);
  }, [showsReadonlyEditor]);
  useEffect(() => {
    if (nativeEditing) return;
    setEditingEditor(undefined);
    editAnchorRef.current = undefined;
  }, [nativeEditing]);
  // The native editor lands on an Activity anchor, or on the position captured by Edit.
  useEffect(() => {
    if (!nativeEditing || !editingEditor) return;
    const activityLine =
      threadFocus?.specId === spec.id ? threadFocus.lineNumber : undefined;
    const anchor = activityLine
      ? lineViewAnchor(activityLine)
      : editAnchorRef.current;
    editAnchorRef.current = undefined;
    if (!anchor) return;
    focusEditorAtAnchor(editingEditor, anchor);
    if (focusAppliedSqlRef.current) {
      focusAppliedSqlRef.current = false;
      editingEditor.getDomNode()?.scrollIntoView({ block: "nearest" });
    }
    if (activityLine && threadFocus) {
      editingEditor.getDomNode()?.scrollIntoView({ block: "nearest" });
      clearThreadFocus(threadFocus.nonce);
    }
  }, [clearThreadFocus, editingEditor, nativeEditing, spec.id, threadFocus]);
  const discardDraft = () => {
    draftOrigin.current = undefined;
    setDraftStatement(statement);
    setLocalPresentation(false);
    setIsEditing(false);
  };
  const dom = usePlanStatementDomOwner({
    actor,
    workspace,
    pageKey: route.fullPath,
    plan: page.plan.name,
    project: project?.name ?? "",
    source,
    reader: readonlyEditor?.editor,
    draft: draftStatement,
    mode:
      availableSource &&
      !isSaving &&
      !sourceStale &&
      !activityRequested &&
      readonlyEditor &&
      !isSchemaEditorOpen &&
      !isDownloading
        ? localMode
          ? "local"
          : !isEditing
            ? "read"
            : "manual"
        : "manual",
    begin: () => {
      draftOrigin.current = source;
      setDraftStatement(statement);
      setLocalPresentation(true);
      setIsEditing(true);
    },
    input: setDraftStatement,
    cancel: discardDraft,
  });
  const sqlFixSnapshot: PlanSqlFixEditorSnapshot = {
    pageKey: page.pageKey,
    plan: page.plan.name,
    specId: spec.id,
    sheet: sheetName,
    targets: expandedTargets,
    currentSql: isEditing && !page.isCreating ? draftStatement : statement,
    status:
      page.readonly || page.plan.hasRollout || releaseName || sourceStale
        ? "readonly"
        : !canModifyStatement
          ? "permission-denied"
          : isLoading || isSaving
            ? "loading"
            : isSheetOversize
              ? "unavailable"
              : "ready",
  };
  const currentSqlFixSnapshot = useRef(sqlFixSnapshot);
  currentSqlFixSnapshot.current = sqlFixSnapshot;
  const inlineContent = useMemo(
    () => new TextEncoder().encode(draftStatement),
    [draftStatement]
  );
  const inlineTargetSignature = JSON.stringify(expandedTargets);
  const currentInlineChecks =
    inlineChecks?.targets === inlineTargetSignature &&
    isSameStatementContent(inlineChecks.content, inlineContent)
      ? inlineChecks
      : undefined;
  const inlineCheckResults = currentInlineChecks?.results;

  const updateLocalStatement = useCallback(
    (nextStatement: string) => {
      if (!sheetName) return false;
      const sheet = getLocalSheetByName(sheetName);
      // Notifying write: the empty-statement validation subscribes to local
      // sheets. (Previously this cloned the plan into patchState purely to
      // force a re-render — the identity-preserving snapshot rightly ignores a
      // content-identical clone, so the signal must be explicit.)
      setLocalSheetStatement(sheet, nextStatement);
      setStatement(nextStatement);
      setDraftStatement(nextStatement);
      setIsSheetOversize(false);
      return true;
    },
    [sheetName]
  );

  const applyAgentDraft = useCallback(
    (detail: AgentPlanDraftEventDetail, sql: string) => {
      try {
        if (!updateLocalStatement(sql)) return;
      } catch {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("agent.plan-draft.current-plan-unavailable"),
        });
        return;
      }
      setPendingAgentDraft(undefined);
      detail.onApplied?.();
    },
    [t, updateLocalStatement]
  );

  useRegisterPlanSqlFixEditor(sqlFixSnapshot, (expectedSql, sql) => {
    const current = currentSqlFixSnapshot.current;
    if (current.status !== "ready" || current.currentSql !== expectedSql)
      return false;
    if (page.isCreating) {
      try {
        if (!updateLocalStatement(sql)) return false;
      } catch {
        return false;
      }
    } else {
      setLocalPresentation(false);
      setDraftStatement(sql);
      setIsEditing(true);
    }
    currentSqlFixSnapshot.current = { ...current, currentSql: sql };
    editAnchorRef.current = lineViewAnchor(1);
    focusAppliedSqlRef.current = true;
    if (nativeEditing && editingEditor) {
      focusEditorAtAnchor(editingEditor, editAnchorRef.current);
      editingEditor.getDomNode()?.scrollIntoView({ block: "nearest" });
      editAnchorRef.current = undefined;
      focusAppliedSqlRef.current = false;
    }
    return true;
  });

  useEffect(() => {
    if (!page.isCreating) return;
    const handleAgentDraft = (event: Event) => {
      const detail = (event as CustomEvent<AgentPlanDraftEventDetail>).detail;
      if (
        !detail ||
        detail.handled ||
        detail.project !== project?.name ||
        !hasSingleDatabaseTarget ||
        targetDatabaseNames[0] !== detail.database
      ) {
        return;
      }
      detail.handled = true;
      if (!sheetName || !detail.sql.trim() || isLoading) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("agent.plan-draft.current-plan-unavailable"),
        });
        return;
      }
      if (statement.trim()) {
        setPendingAgentDraft(detail);
        return;
      }
      applyAgentDraft(detail, detail.sql);
    };

    window.addEventListener(AGENT_PLAN_DRAFT_EVENT, handleAgentDraft);
    return () =>
      window.removeEventListener(AGENT_PLAN_DRAFT_EVENT, handleAgentDraft);
  }, [
    hasSingleDatabaseTarget,
    isLoading,
    page.isCreating,
    project?.name,
    sheetName,
    statement,
    t,
    targetDatabaseNames,
    applyAgentDraft,
  ]);

  const canEdit = canModifyStatement && !isSheetOversize && !page.isCreating;
  // An active edit session (not whole-plan creation) shows Save/Cancel.
  const isInlineEditing =
    isEditing && (!page.isCreating || Boolean(draftOrigin.current));
  // The estimate sits under the SQL it describes: the saved SQL's from the
  // plan check run (or, before creation, the draft run the caller passes),
  // unsaved SQL's from the unsaved SQL checks of the content on screen.
  const estimatesUnsavedSql = isInlineEditing && !page.isCreating;
  const affectedRows = useMemo(
    () =>
      estimatesUnsavedSql
        ? affectedRowsSummary(
            transformReleaseCheckResultsToPlanCheckRuns(
              inlineCheckResults ?? []
            )
          )
        : affectedRowsSummary(planCheckRuns),
    [estimatesUnsavedSql, inlineCheckResults, planCheckRuns]
  );
  // Hide Upload/Schema editor only when editing an already-persisted statement;
  // a new pending-draft spec still needs them to author its first statement.
  const isEditingExistingStatement = isInlineEditing && !isPendingDraft;
  const hasChanges = page.isCreating
    ? draftStatement !== statement
    : isEditing && draftStatement !== statement;
  const canSave =
    !sourceStale &&
    !isSaving &&
    !isLoading &&
    Boolean(sheetName) &&
    draftStatement.trim() !== "" &&
    hasChanges;

  const selectedDatabaseName = hasSingleDatabaseTarget
    ? targetDatabaseNames[0]
    : undefined;
  const selectedDatabase = selectedDatabaseName
    ? databasesByName[selectedDatabaseName]
    : undefined;
  const selectedDatabaseLabel = selectedDatabase
    ? getDatabaseMentionLabel(selectedDatabase)
    : selectedDatabaseName?.split("/").at(-1);
  const askAgentToDraftSQL = () => {
    if (!project || !selectedDatabaseName || !selectedDatabaseLabel) return;
    openAgentWithPrompt(buildPlanCreatePrompt(), [
      {
        kind: "database",
        name: selectedDatabaseName,
        project: project.name,
        label: selectedDatabaseLabel,
      },
    ]);
  };

  const handleUploadClick = () => inputRef.current?.click();

  const handleFileUpload = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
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
    if (page.isCreating) {
      updateLocalStatement(nextStatement);
      return;
    }
    setDraftStatement(nextStatement);
    setIsEditing(true);
  };

  const handleBeginEdit = () => {
    if (sourceStale) return;
    editAnchorRef.current =
      readonlyEditor && captureEditorViewAnchor(readonlyEditor.editor);
    setLocalPresentation(false);
    setIsEditing(true);
  };

  const handleSchemaEditorInsert = (nextStatement: string) => {
    if (page.isCreating) {
      updateLocalStatement(nextStatement);
      return;
    }
    setDraftStatement(nextStatement);
    setIsEditing(true);
  };

  const patchPlanStatement = (nextSheetName: string, plan = page.plan) => {
    const planPatch = clone(PlanSchema, plan);
    const existingIdx = planPatch.specs.findIndex(
      (candidate) => candidate.id === spec.id
    );
    if (existingIdx === -1) {
      // Pending new spec — append it on the first save so the spec and
      // its sheet are committed together. This avoids creating an
      // empty-statement spec on the backend.
      if (spec.config?.case !== "changeDatabaseConfig") {
        return undefined;
      }
      const newSpec = clone(Plan_SpecSchema, spec);
      if (newSpec.config.case === "changeDatabaseConfig") {
        newSpec.config.value.sheet = nextSheetName;
      }
      planPatch.specs = [...planPatch.specs, newSpec];
      return planPatch;
    }
    const specToPatch = planPatch.specs[existingIdx];
    if (specToPatch.config?.case !== "changeDatabaseConfig") {
      return undefined;
    }
    specToPatch.config.value.sheet = nextSheetName;
    return planPatch;
  };

  const handleSave = async () => {
    if (!project || !sheetName || !canSave) return;
    const origin = draftOrigin.current;
    const isCurrent = () => {
      if (!origin) return true;
      const app = useAppStore.getState();
      return (
        origin === liveSource.current &&
        origin === draftOrigin.current &&
        app.currentUser?.name === actor &&
        app.workspaceResourceName() === workspace
      );
    };
    if (!isCurrent()) return;

    if (page.isCreating) {
      updateLocalStatement(draftStatement);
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
      if (!isCurrent()) return;
      const nextPlan = patchPlanStatement(
        createdSheet.name,
        origin ? livePlan.current : page.plan
      );
      if (!nextPlan) return;
      const request = create(UpdatePlanRequestSchema, {
        plan: nextPlan,
        updateMask: { paths: ["specs"] },
      });
      const response = await planServiceClientConnect.updatePlan(request);
      if (!isCurrent()) return;
      page.patchState({ plan: response });
      // Drop the orphaned local sheet only after the spec is committed
      // to the new server sheet — otherwise an updatePlan failure would
      // leave the spec pointing at a now-empty local entry, losing the
      // user's typed content on the next read.
      if (
        previousSheetName &&
        extractSheetUID(previousSheetName).startsWith("-")
      ) {
        removeLocalSheet(previousSheetName);
      }
      setStatement(draftStatement);
      draftOrigin.current = undefined;
      setLocalPresentation(false);
      setIsEditing(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      void page.refreshState();
    } catch (error) {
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

  const downloadSheet = async () => {
    if (!sheetName) return;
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

  const editorContent = page.isCreating ? statement : draftStatement;

  // Inline threads anchor to the saved sheet of a persisted spec. A truncated
  // preview can still show threads on its complete lines.
  const issue = page.issue;
  const showLargeSheetWarning = useMemo(
    () =>
      isEditing
        ? exceedsSheetPreviewLimit(draftStatement)
        : isSheetOversize ||
          (!isLoading &&
            Boolean(sheetSha256) &&
            exceedsSheetPreviewLimit(statement)),
    [
      draftStatement,
      isEditing,
      isLoading,
      isSheetOversize,
      sheetSha256,
      statement,
    ]
  );
  const previewEndLine = useMemo(
    () =>
      isSheetOversize ? completePreviewLineCount(statement, true) : undefined,
    [isSheetOversize, statement]
  );
  const threadsEnabled = Boolean(
    issue && !page.isCreating && !isPendingDraft && sheetSha256
  );
  // After creation, an edit hides the run's estimate, which describes the
  // saved SQL; the unsaved SQL checks' estimate takes its place.
  const showsAffectedRows =
    Boolean(affectedRows) &&
    (estimatesUnsavedSql || page.isCreating || !nativeEditing) &&
    Boolean(displayedStatement.trim());

  if (isValidReleaseName(releaseName) && !localMode) {
    return (
      <PlanDetailReleaseStatement
        className={className}
        isLoading={isLoading}
        release={release}
        releaseName={releaseName}
      />
    );
  }

  return (
    <div className={cn("flex flex-col gap-y-1", className)}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <PlanDetailFieldLabel label={statementTitle} missing={isEmpty} />
        <Input
          ref={inputRef}
          accept=".sql,.txt,application/sql,text/plain"
          className="hidden"
          onChange={(event) => void handleFileUpload(event)}
          type="file"
        />
        {(canModifyStatement || isEditing) && (
          <div className="ml-auto flex w-full max-w-full flex-wrap items-center justify-end gap-x-2 gap-y-2 sm:w-auto">
            {page.isCreating &&
              project &&
              hasSingleDatabaseTarget &&
              selectedDatabaseName && (
                <AgentHelpButton onClick={askAgentToDraftSQL} size="xs">
                  {t("agent.plan-assistance.ask-draft-sql")}
                </AgentHelpButton>
              )}
            {!isEditingExistingStatement && (
              <>
                <Button
                  onClick={handleUploadClick}
                  size="xs"
                  appearance="outline"
                >
                  <Upload className="h-3.5 w-3.5" />
                  {t("issue.upload-sql")}
                </Button>
                {schemaEditorEligible && (
                  <Button
                    onClick={() => setIsSchemaEditorOpen(true)}
                    size="xs"
                    appearance="outline"
                  >
                    <Table className="h-3.5 w-3.5" />
                    {t("schema-editor.self")}
                  </Button>
                )}
              </>
            )}
            {(!isEditing || localMode) && canEdit && (
              <Button
                ref={dom.edit}
                disabled={sourceStale}
                onClick={handleBeginEdit}
                size="xs"
                appearance="outline"
              >
                <Pencil className="h-3.5 w-3.5" />
                {t("common.edit")}
              </Button>
            )}
            {isInlineEditing && (
              <>
                <Button
                  disabled={!canSave}
                  onClick={() => void handleSave()}
                  size="xs"
                  appearance="outline"
                >
                  {isSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  {t("common.save")}
                </Button>
                <Button
                  ref={dom.cancel}
                  onClick={discardDraft}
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
      {showLargeSheetWarning && (
        <Alert
          variant="warning"
          description={
            isEditing
              ? t("issue.statement-exceeds-preview-limit")
              : t("issue.statement-from-sheet-warning")
          }
          actions={
            !isEditing && sheetName ? (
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
      ) : isEditing || showsReadonlyEditor ? (
        <div
          ref={dom.readerGround}
          className={cn("flex flex-col", localMode && "hidden")}
          inert={localMode || undefined}
        >
          {/* The statement being read sits on gray, so a comment card, which
              is white, stands apart from the SQL without any line tint. */}
          <div
            className={cn(
              "relative overflow-hidden rounded-sm border border-control-border",
              showsAffectedRows && "rounded-b-none",
              !nativeEditing &&
                "plan-statement--monaco-transparent bg-control-bg/50"
            )}
            data-testid={nativeEditing ? undefined : "statement-ground"}
          >
            {nativeEditing ? (
              <MonacoEditor
                advices={page.isCreating ? markers : []}
                autoCompleteContext={autoCompleteContext}
                className="relative h-auto max-h-[600px] min-h-[120px]"
                content={editorContent}
                language={language}
                options={STATEMENT_EDITOR_OPTIONS}
                onReady={(_monaco, editor) => setEditingEditor(editor)}
                onChange={(nextStatement) => {
                  if (page.isCreating) {
                    updateLocalStatement(nextStatement);
                    return;
                  }
                  setDraftStatement(nextStatement);
                }}
              />
            ) : (
              <>
                <ReadonlyMonaco
                  advices={markers}
                  className="relative h-auto max-h-[600px] min-h-[120px]"
                  content={statement}
                  language={language}
                  onReady={handleReaderReady}
                  options={
                    threadsEnabled
                      ? THREADS_EDITOR_OPTIONS
                      : READONLY_EDITOR_OPTIONS
                  }
                />
                {threadsEnabled && issue && sheetSha256 && readonlyEditor && (
                  <StatementThreadsLayer
                    editor={readonlyEditor.editor}
                    issue={issue}
                    key={sheetSha256}
                    monaco={readonlyEditor.monaco}
                    previewEndLine={previewEndLine}
                    sheetSha256={sheetSha256}
                    spec={spec}
                  />
                )}
              </>
            )}
          </div>
          {showsAffectedRows && affectedRows && (
            <AffectedRowsStrip
              onGoToLine={
                readonlyEditor
                  ? (line) =>
                      focusEditorAtAnchor(
                        readonlyEditor.editor,
                        lineViewAnchor(line)
                      )
                  : undefined
              }
              draft={estimatesUnsavedSql || page.isCreating}
              summary={affectedRows}
            />
          )}
        </div>
      ) : (
        <div className="rounded-sm border border-control-border bg-background px-4 py-3 text-sm text-control-light">
          {t("common.no-data")}
        </div>
      )}
      {localMode && (
        <Textarea
          ref={dom.input}
          aria-label={statementTitle}
          autoComplete="off"
          spellCheck={false}
          className="font-mono"
          rows={8}
          value={draftStatement}
          readOnly={sourceStale || isSaving}
          onChange={(event) => setDraftStatement(event.currentTarget.value)}
        />
      )}
      {sourceStale && (
        <Alert
          variant="warning"
          description={t("agent.plan-draft.statement-source-changed")}
        />
      )}
      {isInlineEditing &&
        !localMode &&
        canModifyStatement &&
        !isLoading &&
        !isSheetOversize && (
          <PlanDetailDraftChecks
            title={t("agent.sql-fix.unsaved-checks")}
            canDiagnose
            checkedContent={currentInlineChecks?.content}
            checkResults={currentInlineChecks?.results}
            content={inlineContent}
            onCheckResultsChange={(content, results) =>
              setInlineChecks({
                content,
                results,
                targets: inlineTargetSignature,
              })
            }
            selectedSpec={spec}
          />
        )}
      {project && schemaEditorEligible && (
        <SchemaEditorSheet
          open={isSchemaEditorOpen}
          onOpenChange={setIsSchemaEditorOpen}
          databaseNames={targetDatabaseNames}
          project={project}
          onInsert={handleSchemaEditorInsert}
        />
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
                if (page.isCreating) updateLocalStatement(pendingUpload);
                else {
                  setDraftStatement(pendingUpload);
                  setIsEditing(true);
                }
                setPendingUpload(undefined);
              }}
            >
              {t("agent.plan-draft.replace-sql")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog
        open={Boolean(pendingAgentDraft)}
        onOpenChange={(open) => {
          if (!open) setPendingAgentDraft(undefined);
        }}
      >
        <DialogContent layer="agent" className="max-w-lg">
          <DialogTitle>{t("agent.plan-draft.existing-sql-title")}</DialogTitle>
          <DialogDescription>
            {t("agent.plan-draft.existing-sql-description")}
          </DialogDescription>
          <DialogFooter className="flex-wrap gap-y-2">
            <Button
              appearance="secondary"
              onClick={() => setPendingAgentDraft(undefined)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              appearance="outline"
              onClick={() => {
                if (!pendingAgentDraft) return;
                applyAgentDraft(
                  pendingAgentDraft,
                  appendAgentPlanDraftSQL(statement, pendingAgentDraft.sql)
                );
              }}
            >
              {t("agent.plan-draft.append-sql")}
            </Button>
            <Button
              onClick={() => {
                if (!pendingAgentDraft) return;
                applyAgentDraft(pendingAgentDraft, pendingAgentDraft.sql);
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

function PlanDetailReleaseStatement({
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
  if (!release) {
    return (
      <div className={cn("text-sm text-control-light", className)}>
        {isLoading ? t("common.loading") : releaseName}
      </div>
    );
  }
  return <ReleaseChangesRail className={className} release={release} />;
}

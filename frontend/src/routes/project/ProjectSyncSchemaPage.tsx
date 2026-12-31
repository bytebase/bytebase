import { create } from "@bufbuild/protobuf";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronLeft,
  Maximize2,
  Minus,
  Plus,
  X,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { buildPlanCreateRoute } from "@/app/router/routeHelpers";
import { DatabaseSelect } from "@/components/DatabaseSelect";
import { EngineIcon } from "@/components/EngineIcon";
import { EnvironmentSelect } from "@/components/EnvironmentSelect";
import { HumanizeTs } from "@/components/HumanizeTs";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import { loadedSelection } from "@/components/loadedSelection";
import {
  createMonacoDiffEditor,
  createMonacoEditor,
  loadMonacoEditor,
  setMonacoModelLanguage,
} from "@/components/monaco/core";
import {
  ProjectPageContent,
  ProjectPageInfo,
  ProjectPageLayout,
} from "@/components/ProjectPageLayout";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { CopyButton } from "@/components/ui/copy-button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import {
  FormField,
  FormFieldGroup,
  FormLabel,
  FormSection,
} from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { SearchInput } from "@/components/ui/search-input";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { StepIndicator } from "@/components/ui/step-indicator";
import { TabScroller } from "@/components/ui/tab-scroller";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { TableCellContent } from "@/components/ui/table-cell-content";
import { Tabs, TabsList, TabsPanel, TabsTrigger } from "@/components/ui/tabs";
import { useEscapeKey } from "@/hooks/useEscapeKey";
import { type PageRequest, usePagedData } from "@/hooks/usePagedData";
import { useProjectByName } from "@/hooks/useProjectByName";
import { saveInitialSQL } from "@/lib/plan/initialSQLStorage";
import { applyPlanTitleToQuery } from "@/lib/plan/title";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import {
  getDateForPbTimestampProtoEs,
  isValidDatabaseName,
  type Language,
  languageOfEngineV1,
} from "@/types";
import {
  Changelog_Status,
  ChangelogView,
} from "@/types/proto-es/v1/changelog_service_pb";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { DiffSchemaRequestSchema } from "@/types/proto-es/v1/database_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import {
  autoDatabaseChangelogRoute,
  autoDatabaseRoute,
  extractChangelogUID,
  extractDatabaseResourceName,
  extractProjectResourceName,
  generatePlanTitle,
  getDatabaseEnvironment,
  getDefaultPagination,
  getInstanceResource,
} from "@/utils";
import { celString } from "@/utils/v1/celLiteral";
import {
  extractDatabaseNameAndChangelogUID,
  isValidChangelogName,
  mockLatestChangelog,
} from "@/utils/v1/changelog";

// ============================================================
// Types
// ============================================================

interface ChangelogSourceSchema {
  environmentName?: string;
  databaseName?: string;
  changelogName?: string;
  targetChangelogName?: string;
}

interface SchemaDiffEntry {
  raw: string;
  edited: string;
}

const ALLOWED_ENGINES: Engine[] = [
  Engine.MYSQL,
  Engine.POSTGRES,
  Engine.TIDB,
  Engine.ORACLE,
  Engine.MSSQL,
  Engine.COCKROACHDB,
];

enum Step {
  SELECT_SOURCE_SCHEMA = 0,
  SELECT_TARGET_DATABASE_LIST = 1,
}

// ============================================================
// Main Page
// ============================================================

export function ProjectSyncSchemaPage({ projectId }: { projectId: string }) {
  const { t } = useTranslation();
  const getOrFetchChangelogByName = useAppStore(
    (state) => state.getOrFetchChangelogByName
  );
  const fetchPreviousChangelog = useAppStore(
    (state) => state.fetchPreviousChangelog
  );
  const projectsByName = useAppStore((s) => s.projectsByName);

  const projectName = `${projectNamePrefix}${projectId}`;
  // subscribe to re-render on project cache change
  void projectsByName;
  const project = useProjectByName(projectName);

  const [isLoading, setIsLoading] = useState(true);
  const [currentStep, setCurrentStep] = useState<Step>(
    Step.SELECT_SOURCE_SCHEMA
  );
  const [changelogSource, setChangelogSource] = useState<ChangelogSourceSchema>(
    {}
  );
  // Reset all state when projectId changes (e.g. navigating between projects)
  useEffect(() => {
    setIsLoading(true);
    setCurrentStep(Step.SELECT_SOURCE_SCHEMA);
    setChangelogSource({});
    setSelectedDatabaseNameList([]);
    setSchemaDiffCache({});
    setSelectedDatabaseName(undefined);
    setSourceSchemaString("");
  }, [projectId]);

  // Target databases state (lifted up so we can access from step controls)
  const [selectedDatabaseNameList, setSelectedDatabaseNameList] = useState<
    string[]
  >([]);
  const [schemaDiffCache, setSchemaDiffCache] = useState<
    Record<string, SchemaDiffEntry>
  >({});
  const [selectedDatabaseName, setSelectedDatabaseName] = useState<
    string | undefined
  >();

  // Computed source schema string
  const [sourceSchemaString, setSourceSchemaString] = useState("");
  const [isSourceSchemaLoading, setIsSourceSchemaLoading] = useState(false);

  // Recompute source schema when source changes
  useEffect(() => {
    let cancelled = false;
    setIsSourceSchemaLoading(true);
    (async () => {
      try {
        if (isValidChangelogName(changelogSource.changelogName)) {
          const changelog = await getOrFetchChangelogByName(
            changelogSource.changelogName || "",
            ChangelogView.FULL
          );
          if (cancelled) return;
          setSourceSchemaString(changelog?.schema ?? "");
          return;
        } else if (isValidDatabaseName(changelogSource.databaseName)) {
          const databaseSchema = await useAppStore
            .getState()
            .fetchDatabaseSchema(changelogSource.databaseName);
          if (!cancelled) setSourceSchemaString(databaseSchema.schema);
          return;
        }
        if (!cancelled) setSourceSchemaString("");
      } finally {
        if (!cancelled) setIsSourceSchemaLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [
    changelogSource.changelogName,
    changelogSource.databaseName,
    getOrFetchChangelogByName,
  ]);

  const sourceEngine = useMemo(() => {
    if (!changelogSource.databaseName) return Engine.ENGINE_UNSPECIFIED;
    const database = useAppStore
      .getState()
      .getDatabaseByName(changelogSource.databaseName);
    return getInstanceResource(database).engine;
  }, [changelogSource.databaseName]);

  // On mount / projectId change: check query params for changelog
  useEffect(() => {
    let cancelled = false;

    (async () => {
      const currentRoute = router.currentRoute.value;
      const changelogName = currentRoute.query.changelog as string;
      const isRollback = currentRoute.query.rollback === "true";

      if (isValidChangelogName(changelogName)) {
        // Validate the changelog exists before proceeding.
        const existing = await getOrFetchChangelogByName(
          changelogName,
          ChangelogView.BASIC
        );
        if (cancelled || !existing) return;

        const sourceChangelogName = changelogName;
        let targetChangelogName: string | undefined = undefined;

        if (isRollback) {
          const previousChangelog = await fetchPreviousChangelog(changelogName);
          if (cancelled) return;
          if (previousChangelog) {
            targetChangelogName = previousChangelog.name;
          }
        }

        const { databaseName } =
          extractDatabaseNameAndChangelogUID(changelogName);
        await useAppStore.getState().getOrFetchDatabaseByName(databaseName);
        if (cancelled) return;
        const database = useAppStore.getState().getDatabaseByName(databaseName);
        setChangelogSource({
          environmentName: database.effectiveEnvironment,
          databaseName: databaseName,
          changelogName: sourceChangelogName,
          targetChangelogName: targetChangelogName,
        });
        setTimeout(() => {
          if (!cancelled) setCurrentStep(Step.SELECT_TARGET_DATABASE_LIST);
        }, 0);
      }
      if (!cancelled) setIsLoading(false);
    })();

    return () => {
      cancelled = true;
    };
  }, [fetchPreviousChangelog, getOrFetchChangelogByName, projectId]);

  const stepList = useMemo(
    () => [
      { title: t("database.sync-schema.select-source-schema") },
      { title: t("database.sync-schema.select-target-databases") },
    ],
    [t]
  );

  const allowNext = useMemo(() => {
    if (currentStep === Step.SELECT_SOURCE_SCHEMA) {
      return (
        isValidDatabaseName(changelogSource.databaseName) &&
        !!changelogSource.changelogName
      );
    }
    // Step 2: at least one target database with diff
    const targetDatabaseDiffList = selectedDatabaseNameList
      .map((name) => ({
        name,
        diff: schemaDiffCache[name]?.edited || "",
      }))
      .filter((item) => item.diff !== "");
    return targetDatabaseDiffList.length > 0;
  }, [currentStep, changelogSource, selectedDatabaseNameList, schemaDiffCache]);

  const [showConfirmDialog, setShowConfirmDialog] = useState(false);

  const handleStepChange = useCallback(
    (nextStep: number) => {
      if (
        currentStep === Step.SELECT_TARGET_DATABASE_LIST &&
        nextStep === Step.SELECT_SOURCE_SCHEMA
      ) {
        if (selectedDatabaseNameList.length > 0) {
          setShowConfirmDialog(true);
          return;
        }
        // Even with no databases selected, clear stale diff cache
        setSchemaDiffCache({});
        setSelectedDatabaseName(undefined);
      }
      setCurrentStep(nextStep as Step);
    },
    [currentStep, selectedDatabaseNameList]
  );

  const handleConfirmRevert = useCallback(() => {
    setShowConfirmDialog(false);
    setSelectedDatabaseNameList([]);
    setSchemaDiffCache({});
    setSelectedDatabaseName(undefined);
    setCurrentStep(Step.SELECT_SOURCE_SCHEMA);
  }, []);

  const handleFinish = useCallback(async () => {
    const targetDatabases = selectedDatabaseNameList.map((name) =>
      useAppStore.getState().getDatabaseByName(name)
    );
    const query: Record<string, string> = {
      mode: "normal",
    };
    const sqlMap: Record<string, string> = {};
    targetDatabases.forEach((db) => {
      const diff = schemaDiffCache[db.name];
      if (diff?.edited) {
        sqlMap[db.name] = diff.edited;
      }
    });
    query.databaseList = Object.keys(sqlMap).join(",");
    try {
      query.sqlMapStorageKey = saveInitialSQL(sqlMap);
    } catch {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("plan.initial-sql-storage-failed"),
      });
      return;
    }
    if (!project) return; // defensive: should not happen if the page rendered
    applyPlanTitleToQuery(query, project, () =>
      generatePlanTitle(
        targetDatabases.map(
          (db) => extractDatabaseResourceName(db.name).databaseName
        )
      )
    );

    router.push(
      buildPlanCreateRoute(extractProjectResourceName(project.name), query)
    );
  }, [selectedDatabaseNameList, schemaDiffCache, project, t]);

  if (!project) return null;

  return (
    <ProjectPageLayout className="h-full">
      <ProjectPageInfo
        description={
          <>
            {t("database.sync-schema.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/change-database/synchronize-schema?source=console" />
          </>
        }
      />

      {isLoading ? (
        <div className="flex items-center justify-center py-2 text-control-placeholder text-sm">
          <div className="animate-spin rounded-full size-5 border-b-2 border-control-placeholder" />
        </div>
      ) : (
        <ProjectPageContent className="flex-1 overflow-hidden flex flex-col gap-y-4">
          {/* Step indicator */}
          <StepIndicator steps={stepList} currentIndex={currentStep} />

          {/* Step content */}
          <div className="flex-1 overflow-y-auto">
            {currentStep === Step.SELECT_SOURCE_SCHEMA && (
              <DatabaseSchemaSelector
                project={project}
                sourceSchema={changelogSource}
                onUpdate={setChangelogSource}
              />
            )}
            {currentStep === Step.SELECT_TARGET_DATABASE_LIST && (
              <SelectTargetDatabasesView
                project={project}
                sourceSchemaString={sourceSchemaString}
                isSourceSchemaLoading={isSourceSchemaLoading}
                sourceEngine={sourceEngine}
                changelogSourceSchema={changelogSource}
                selectedDatabaseNameList={selectedDatabaseNameList}
                onSelectedDatabaseNameListChange={setSelectedDatabaseNameList}
                schemaDiffCache={schemaDiffCache}
                onSchemaDiffCacheChange={setSchemaDiffCache}
                selectedDatabaseName={selectedDatabaseName}
                onSelectedDatabaseNameChange={setSelectedDatabaseName}
              />
            )}
          </div>

          {/* Footer */}
          <div className="pt-4 border-t border-block-border flex items-center gap-x-2 justify-between">
            <div />
            <div className="flex items-center justify-between gap-x-2">
              {currentStep !== 0 && (
                <Button
                  appearance="outline"
                  onClick={() => handleStepChange(currentStep - 1)}
                >
                  <ChevronLeft />
                  <span>{t("common.back")}</span>
                </Button>
              )}
              {currentStep === stepList.length - 1 ? (
                <Button disabled={!allowNext} onClick={handleFinish}>
                  {t("database.sync-schema.preview-issue")}
                </Button>
              ) : (
                <Button
                  disabled={!allowNext}
                  onClick={() => handleStepChange(currentStep + 1)}
                >
                  {t("common.next")}
                </Button>
              )}
            </div>
          </div>
        </ProjectPageContent>
      )}

      {/* Confirm revert dialog */}
      <Dialog open={showConfirmDialog} onOpenChange={setShowConfirmDialog}>
        <DialogContent className="p-6">
          <DialogTitle>{t("common.confirm-to-revert")}</DialogTitle>
          <div className="flex justify-end gap-x-2 mt-4">
            <Button
              appearance="outline"
              onClick={() => setShowConfirmDialog(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button onClick={handleConfirmRevert}>{t("common.confirm")}</Button>
          </div>
        </DialogContent>
      </Dialog>
    </ProjectPageLayout>
  );
}

// ============================================================
// DatabaseSchemaSelector
// ============================================================

function DatabaseSchemaSelector({
  project,
  sourceSchema,
  onUpdate,
}: {
  project: Project;
  sourceSchema: ChangelogSourceSchema;
  onUpdate: (source: ChangelogSourceSchema) => void;
}) {
  const { t } = useTranslation();
  const databaseLabelId = useId();
  const databaseId = useId();
  const databaseTriggerRef = useRef<HTMLDivElement>(null);
  const changelogLabelId = useId();
  const changelogId = useId();
  const changelogDescriptionId = useId();

  // Fully controlled — derive values from props, call onUpdate directly.
  const environmentName = sourceSchema.environmentName || "";
  const databaseName = sourceSchema.databaseName || "";
  const changelogName = sourceSchema.changelogName || "";

  const handleEnvironmentChange = useCallback(
    (name: string) => {
      if (name !== environmentName) {
        onUpdate({
          environmentName: name,
          databaseName: "",
          changelogName: "",
        });
      } else {
        onUpdate({ ...sourceSchema, environmentName: name });
      }
    },
    [environmentName, sourceSchema, onUpdate]
  );

  const handleDatabaseChange = useCallback(
    (name: string, database: Database | undefined) => {
      if (isValidDatabaseName(name) && database) {
        onUpdate({
          environmentName: database.effectiveEnvironment ?? "",
          databaseName: name,
          changelogName: "",
        });
        return;
      }
      onUpdate({ ...sourceSchema, databaseName: "", changelogName: "" });
    },
    [sourceSchema, onUpdate]
  );

  const handleChangelogChange = useCallback(
    (name: string) => {
      onUpdate({ ...sourceSchema, changelogName: name });
    },
    [sourceSchema, onUpdate]
  );

  return (
    <FormSection title={t("database.sync-schema.source-schema")}>
      <FormFieldGroup className="max-w-xl">
        <FormField>
          <FormLabel
            id={databaseLabelId}
            htmlFor={databaseId}
            onClick={() => databaseTriggerRef.current?.focus()}
          >
            {t("common.database")}
          </FormLabel>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <EnvironmentSelect
              className="w-full"
              aria-label={t("common.environment")}
              value={environmentName}
              onChange={handleEnvironmentChange}
            />
            <DatabaseSelect
              id={databaseId}
              triggerRef={databaseTriggerRef}
              aria-labelledby={databaseLabelId}
              className="w-full min-w-0"
              value={databaseName}
              onChange={handleDatabaseChange}
              projectName={project.name}
              environmentName={environmentName}
              allowedEngineTypeList={ALLOWED_ENGINES}
            />
          </div>
        </FormField>
        <FormField>
          <div>
            <FormLabel id={changelogLabelId} htmlFor={changelogId}>
              {t("common.changelog")}
            </FormLabel>
            <p
              id={changelogDescriptionId}
              className="text-sm text-control-placeholder"
            >
              {t("changelog.select")}
            </p>
          </div>
          <ChangelogSelector
            id={changelogId}
            labelId={changelogLabelId}
            descriptionId={changelogDescriptionId}
            database={databaseName}
            value={changelogName}
            onChange={handleChangelogChange}
          />
        </FormField>
      </FormFieldGroup>
    </FormSection>
  );
}

// ============================================================
// ChangelogSelector
// ============================================================

interface ChangelogEntry {
  name: string;
  date: Date | undefined;
  planTitle: string;
}

function ChangelogSelector({
  id,
  labelId,
  descriptionId,
  database,
  value,
  onChange,
}: {
  id?: string;
  labelId?: string;
  descriptionId?: string;
  database?: string;
  value?: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const valueId = useId();
  const listChangelogs = useAppStore((state) => state.listChangelogs);
  const [entries, setEntries] = useState<ChangelogEntry[]>([]);
  const [nextPageToken, setNextPageToken] = useState("");
  const [loadingMore, setLoadingMore] = useState(false);
  const [open, setOpen] = useState(false);
  const disabled = !isValidDatabaseName(database);

  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const valueRef = useRef(value);
  valueRef.current = value;

  const toEntry = useCallback(
    (changelog: {
      name: string;
      createTime?: Timestamp;
      planTitle: string;
    }): ChangelogEntry => ({
      name: changelog.name,
      date: getDateForPbTimestampProtoEs(changelog.createTime)
        ? new Date(getDateForPbTimestampProtoEs(changelog.createTime)!)
        : undefined,
      planTitle: changelog.planTitle,
    }),
    []
  );

  useEffect(() => {
    if (!isValidDatabaseName(database)) {
      setEntries([]);
      setNextPageToken("");
      return;
    }

    let cancelled = false;

    (async () => {
      const { changelogs: fetchedChangelogs, nextPageToken: token } =
        await listChangelogs({
          parent: database,
          pageSize: getDefaultPagination(),
          filter: `status == ${celString(Changelog_Status[Changelog_Status.DONE])}`,
        });

      if (cancelled) return;

      let items = fetchedChangelogs.map(toEntry);

      if (items.length === 0) {
        const db = useAppStore.getState().getDatabaseByName(database);
        const changelog = mockLatestChangelog(db);
        items = [{ name: changelog.name, date: undefined, planTitle: "" }];
      }

      setEntries(items);
      setNextPageToken(token);

      // Auto-select first when no value is set
      if (items.length > 0 && !valueRef.current) {
        onChangeRef.current(items[0].name);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [database, listChangelogs, toEntry]);

  const loadMore = useCallback(async () => {
    if (!nextPageToken || !isValidDatabaseName(database) || loadingMore) return;
    setLoadingMore(true);
    const { changelogs: more, nextPageToken: token } = await listChangelogs({
      parent: database,
      pageToken: nextPageToken,
      pageSize: getDefaultPagination(),
      filter: `status == ${celString(Changelog_Status[Changelog_Status.DONE])}`,
    });
    setEntries((prev) => [...prev, ...more.map(toEntry)]);
    setNextPageToken(token);
    setLoadingMore(false);
  }, [database, listChangelogs, loadingMore, nextPageToken, toEntry]);

  const selectedEntry = entries.find((e) => e.name === value);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        id={id}
        aria-labelledby={labelId ? `${labelId} ${valueId}` : undefined}
        aria-describedby={descriptionId}
        render={<Button appearance="secondary" size="md" type="button" />}
        disabled={disabled}
        className={cn(
          "w-full flex items-center justify-between gap-2 border border-control-outline rounded-xs text-sm bg-background text-left transition-colors",
          "field-focus",
          "disabled:opacity-50 disabled:pointer-events-none",
          open && "border-indicator"
        )}
      >
        <span
          id={valueId}
          className={cn(
            "truncate",
            !selectedEntry && "text-control-placeholder"
          )}
        >
          {selectedEntry ? (
            <ChangelogLabel entry={selectedEntry} />
          ) : (
            t("changelog.self")
          )}
        </span>
        <ChevronDown
          className={cn(
            "size-4 text-control-placeholder shrink-0 transition-transform",
            open && "rotate-180"
          )}
        />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-max min-w-[min(var(--anchor-width),var(--available-width))] border-block-border p-0 shadow-lg"
      >
        <div className="max-h-60 overflow-y-auto">
          {entries.map((entry) => (
            <Button
              appearance="secondary"
              size="md"
              key={entry.name}
              type="button"
              className={cn(
                "h-auto w-full justify-start px-3 py-2 text-left text-sm transition-colors",
                "hover:bg-control-bg",
                entry.name === value && "bg-accent/5"
              )}
              onClick={() => {
                onChange(entry.name);
                setOpen(false);
              }}
            >
              <ChangelogLabel entry={entry} />
            </Button>
          ))}
          {nextPageToken && (
            <Button
              appearance="secondary"
              size="md"
              type="button"
              className="h-auto w-full px-3 py-2 text-center text-sm text-accent hover:bg-control-bg transition-colors"
              onClick={(e) => {
                e.stopPropagation();
                loadMore();
              }}
              disabled={loadingMore}
            >
              {loadingMore ? t("common.loading") : t("common.load-more")}
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}

function ChangelogLabel({ entry }: { entry: ChangelogEntry }) {
  return (
    <span className="flex items-center gap-1.5 truncate">
      <span className="text-control-light">
        {entry.date ? (
          <HumanizeTs tsMs={entry.date.getTime()} />
        ) : (
          "Latest version"
        )}
      </span>
      {entry.planTitle && (
        <span className="inline-flex items-center rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs">
          {entry.planTitle}
        </span>
      )}
    </span>
  );
}

// ============================================================
// SourceSchemaInfo
// ============================================================

function SourceSchemaInfo({
  sourceEngine,
  changelogSourceSchema,
}: {
  sourceEngine: Engine;
  changelogSourceSchema: ChangelogSourceSchema;
}) {
  const { t } = useTranslation();

  const databaseFromChangelog = useMemo(() => {
    return useAppStore
      .getState()
      .getDatabaseByName(changelogSourceSchema.databaseName || "");
  }, [changelogSourceSchema.databaseName]);

  const changelogUID = useMemo(() => {
    const name = changelogSourceSchema.changelogName || "";
    if (!isValidChangelogName(name)) return undefined;
    return extractChangelogUID(name);
  }, [changelogSourceSchema.changelogName]);

  const gotoDatabase = useCallback(() => {
    if (isValidDatabaseName(databaseFromChangelog.name)) {
      window.open(
        router.resolve(autoDatabaseRoute(databaseFromChangelog)).href
      );
    }
  }, [databaseFromChangelog]);

  const gotoChangelog = useCallback(() => {
    if (isValidChangelogName(changelogSourceSchema.changelogName || "")) {
      window.open(
        router.resolve(
          autoDatabaseChangelogRoute(databaseFromChangelog, changelogUID ?? "")
        ).href
      );
    }
  }, [databaseFromChangelog, changelogUID, changelogSourceSchema]);

  return (
    <div className="w-full flex flex-row justify-start items-center flex-wrap gap-2 text-sm">
      <span>{t("database.sync-schema.source-schema")}</span>
      <Button
        appearance="secondary"
        size="md"
        className="min-w-0 max-w-full bg-control-bg font-normal"
        onClick={gotoDatabase}
      >
        <span className="opacity-60">{t("common.database")}</span>
        <EngineIcon engine={sourceEngine} className="w-4 h-4" />
        <EllipsisText
          text={
            extractDatabaseResourceName(databaseFromChangelog.name).databaseName
          }
        />
      </Button>
      <Button
        appearance="secondary"
        size="md"
        className="min-w-0 max-w-full bg-control-bg font-normal"
        onClick={gotoChangelog}
      >
        <span className="opacity-60 mr-1">{t("common.changelog")}</span>
        <span>{changelogUID ? `#${changelogUID}` : "Latest"}</span>
      </Button>
    </div>
  );
}

// ============================================================
// SelectTargetDatabasesView
// ============================================================

function SelectTargetDatabasesView({
  project,
  sourceSchemaString,
  isSourceSchemaLoading,
  sourceEngine,
  changelogSourceSchema,
  selectedDatabaseNameList,
  onSelectedDatabaseNameListChange,
  schemaDiffCache,
  onSchemaDiffCacheChange,
  selectedDatabaseName,
  onSelectedDatabaseNameChange,
}: {
  project: Project;
  sourceSchemaString: string;
  isSourceSchemaLoading: boolean;
  sourceEngine: Engine;
  changelogSourceSchema: ChangelogSourceSchema;
  selectedDatabaseNameList: string[];
  onSelectedDatabaseNameListChange: (list: string[]) => void;
  schemaDiffCache: Record<string, SchemaDiffEntry>;
  onSchemaDiffCacheChange: (cache: Record<string, SchemaDiffEntry>) => void;
  selectedDatabaseName?: string;
  onSelectedDatabaseNameChange: (name: string | undefined) => void;
}) {
  const { t } = useTranslation();
  const getOrFetchChangelogByName = useAppStore(
    (state) => state.getOrFetchChangelogByName
  );
  const environmentList = useAppStore((s) => s.environmentList);
  const [isLoadingDiff, setIsLoadingDiff] = useState(false);

  // Read inside the diff-fetching effect without triggering re-runs
  const changelogSourceSchemaRef = useRef(changelogSourceSchema);
  changelogSourceSchemaRef.current = changelogSourceSchema;
  const [showDatabaseWithDiff, setShowDatabaseWithDiff] = useState(true);
  const [showSelectPanel, setShowSelectPanel] = useState(false);
  const [databaseSchemaCache, setDatabaseSchemaCache] = useState<
    Record<string, string>
  >({});

  const targetDatabaseList = useMemo(
    () =>
      selectedDatabaseNameList.map((name) =>
        useAppStore.getState().getDatabaseByName(name)
      ),
    [selectedDatabaseNameList]
  );

  const sourceSchemaDisplayString = useMemo(() => {
    const isRollback = isValidChangelogName(
      changelogSourceSchema.targetChangelogName
    );
    if (isRollback && selectedDatabaseName) {
      return databaseSchemaCache[selectedDatabaseName] || "";
    }
    return sourceSchemaString;
  }, [
    changelogSourceSchema,
    selectedDatabaseName,
    databaseSchemaCache,
    sourceSchemaString,
  ]);

  const targetSchemaDisplayString = useMemo(() => {
    const isRollback = isValidChangelogName(
      changelogSourceSchema.targetChangelogName
    );
    if (isRollback) {
      return sourceSchemaString;
    }
    return selectedDatabaseName
      ? databaseSchemaCache[selectedDatabaseName] || ""
      : "";
  }, [
    changelogSourceSchema,
    sourceSchemaString,
    selectedDatabaseName,
    databaseSchemaCache,
  ]);

  const shouldShowDiff = useMemo(() => {
    return !!(
      selectedDatabaseName && schemaDiffCache[selectedDatabaseName]?.raw !== ""
    );
  }, [selectedDatabaseName, schemaDiffCache]);

  const previewSchemaChangeMessage = useMemo(() => {
    if (!selectedDatabaseName) return "";
    const database = targetDatabaseList.find(
      (db) => db.name === selectedDatabaseName
    );
    if (!database) return "";
    const environment = database.effectiveEnvironment
      ? getDatabaseEnvironment(database).title
      : t("database.select-no-environment");
    return t("database.sync-schema.schema-change-preview", {
      database: `${extractDatabaseResourceName(database.name).databaseName} (${environment} - ${getInstanceResource(database).title})`,
    });
  }, [selectedDatabaseName, targetDatabaseList, environmentList, t]);

  const databaseListWithDiff = useMemo(
    () =>
      targetDatabaseList.filter((db) => schemaDiffCache[db.name]?.raw !== ""),
    [targetDatabaseList, schemaDiffCache]
  );
  const databaseListWithoutDiff = useMemo(
    () =>
      targetDatabaseList.filter((db) => schemaDiffCache[db.name]?.raw === ""),
    [targetDatabaseList, schemaDiffCache]
  );
  const shownDatabaseList = showDatabaseWithDiff
    ? databaseListWithDiff
    : databaseListWithoutDiff;

  // Fetch schemas and diffs when database list changes
  useEffect(() => {
    let cancelled = false;
    const loadTimeout = setTimeout(() => {
      if (!cancelled) setIsLoadingDiff(true);
    }, 300);

    (async () => {
      const newSchemaCache = { ...databaseSchemaCache };
      const newDiffCache = { ...schemaDiffCache };

      try {
        const clsRef = changelogSourceSchemaRef.current;

        for (const name of selectedDatabaseNameList) {
          if (cancelled) break;

          if (!newSchemaCache[name]) {
            const db = useAppStore.getState().getDatabaseByName(name);
            const isRollback = isValidChangelogName(clsRef.targetChangelogName);
            if (isRollback) {
              const previousChangelog = await getOrFetchChangelogByName(
                clsRef.targetChangelogName ?? "",
                ChangelogView.FULL
              );
              newSchemaCache[name] = previousChangelog?.schema ?? "";
            } else {
              const schema = await useAppStore
                .getState()
                .fetchDatabaseSchema(db.name);
              newSchemaCache[name] = schema.schema;
            }
          }

          if (!newDiffCache[name]) {
            const db = useAppStore.getState().getDatabaseByName(name);
            const isRollback = isValidChangelogName(clsRef.targetChangelogName);
            const diffRequest = isRollback
              ? create(DiffSchemaRequestSchema, {
                  name: clsRef.changelogName ?? "",
                  target: {
                    case: "changelog",
                    value: clsRef.targetChangelogName ?? "",
                  },
                })
              : isValidChangelogName(clsRef.changelogName)
                ? create(DiffSchemaRequestSchema, {
                    name: db.name,
                    target: {
                      case: "changelog",
                      value: clsRef.changelogName ?? "",
                    },
                  })
                : create(DiffSchemaRequestSchema, {
                    name: db.name,
                    target: {
                      case: "database",
                      value: clsRef.databaseName ?? "",
                    },
                  });

            const diffResp = await useAppStore
              .getState()
              .diffSchema(diffRequest);
            const schemaDiff = diffResp.diff ?? "";
            newDiffCache[name] = { raw: schemaDiff, edited: schemaDiff };
          }
        }
      } catch {
        // Error is already surfaced via the gRPC error notification.
        // Ensure we still update caches with whatever we loaded so far.
      }

      if (!cancelled) {
        setDatabaseSchemaCache(newSchemaCache);
        onSchemaDiffCacheChange(newDiffCache);
        clearTimeout(loadTimeout);
        setIsLoadingDiff(false);

        // Auto select first with diff
        if (
          selectedDatabaseName &&
          !selectedDatabaseNameList.includes(selectedDatabaseName)
        ) {
          onSelectedDatabaseNameChange(undefined);
        }
        if (
          !selectedDatabaseName ||
          !selectedDatabaseNameList.includes(selectedDatabaseName)
        ) {
          const firstWithDiff = selectedDatabaseNameList.find(
            (name) => newDiffCache[name]?.raw !== ""
          );
          if (firstWithDiff) {
            onSelectedDatabaseNameChange(firstWithDiff);
          }
        }
      }
    })();

    return () => {
      cancelled = true;
      clearTimeout(loadTimeout);
    };
  }, [selectedDatabaseNameList]);

  // On mount: check for target query param
  useEffect(() => {
    (async () => {
      const currentRoute = router.currentRoute.value;
      const targetDatabaseName = currentRoute.query.target as string;
      if (isValidDatabaseName(targetDatabaseName)) {
        const database = await useAppStore
          .getState()
          .getOrFetchDatabaseByName(targetDatabaseName);
        if (database && getInstanceResource(database).engine === sourceEngine) {
          onSelectedDatabaseNameListChange([targetDatabaseName]);
          onSelectedDatabaseNameChange(targetDatabaseName);
        }
      }
    })();
  }, []);

  const handleUnselectDatabase = useCallback(
    (database: Database) => {
      onSelectedDatabaseNameListChange(
        selectedDatabaseNameList.filter((name) => name !== database.name)
      );
      if (selectedDatabaseName === database.name) {
        onSelectedDatabaseNameChange(undefined);
      }
    },
    [
      selectedDatabaseNameList,
      selectedDatabaseName,
      onSelectedDatabaseNameListChange,
      onSelectedDatabaseNameChange,
    ]
  );

  const onStatementChange = useCallback(
    (statement: string) => {
      if (selectedDatabaseName) {
        onSchemaDiffCacheChange({
          ...schemaDiffCache,
          [selectedDatabaseName]: {
            ...schemaDiffCache[selectedDatabaseName],
            edited: statement,
          },
        });
      }
    },
    [selectedDatabaseName, schemaDiffCache, onSchemaDiffCacheChange]
  );

  const handleSelectedDatabases = useCallback(
    (nameList: string[]) => {
      onSelectedDatabaseNameListChange(nameList);
      setShowSelectPanel(false);
    },
    [onSelectedDatabaseNameListChange]
  );

  return (
    <div className="select-target-database-view @container h-full min-h-[26rem] flex flex-col gap-y-2">
      <SourceSchemaInfo
        sourceEngine={sourceEngine}
        changelogSourceSchema={changelogSourceSchema}
      />
      <div className="relative border rounded-sm w-full flex flex-col @2xl:flex-row flex-1 min-h-0 overflow-hidden">
        {/* Left panel: target database list */}
        <div className="w-full shrink-0 overflow-y-auto max-h-[45%] @2xl:max-h-none @2xl:w-1/4 @2xl:min-w-64 @2xl:max-w-xs @2xl:h-full border-b @2xl:border-b-0 @2xl:border-r">
          <div className="w-full min-h-full relative flex flex-col pb-2">
            <div className="w-full shrink-0 bg-background sticky top-0 z-1">
              <div className="w-full bg-background border-b p-2 px-3 flex flex-row justify-between items-center sticky top-0 z-1">
                <span className="text-sm">
                  {t("database.sync-schema.target-databases")}
                </span>
                <IconButton
                  icon={Plus}
                  tooltip
                  aria-label={t("database.sync-schema.select-target-databases")}
                  onClick={() => setShowSelectPanel(true)}
                />
              </div>
              {targetDatabaseList.length > 0 && (
                <div className="w-full mt-2 px-2">
                  <SegmentedControl
                    ariaLabel={t("database.sync-schema.target-databases")}
                    className="w-full"
                    size="sm"
                    value={showDatabaseWithDiff ? "with" : "without"}
                    options={[
                      {
                        value: "with",
                        label: `${t("database.sync-schema.with-diff")} (${databaseListWithDiff.length})`,
                      },
                      {
                        value: "without",
                        label: `${t("database.sync-schema.no-diff")} (${databaseListWithoutDiff.length})`,
                      },
                    ]}
                    onValueChange={(value) =>
                      setShowDatabaseWithDiff(value === "with")
                    }
                  />
                </div>
              )}
            </div>
            <div className="w-full grow flex flex-col px-2 gap-1 pt-2">
              {shownDatabaseList.map((database) => {
                const instance = getInstanceResource(database);
                const name = extractDatabaseResourceName(
                  database.name
                ).databaseName;
                const label = `(${database.effectiveEnvironment ? getDatabaseEnvironment(database).title : t("database.select-no-environment")}) ${name} (${instance.title})`;
                const active = database.name === selectedDatabaseName;
                return (
                  <div
                    key={database.name}
                    className={cn(
                      "flex items-center gap-1 rounded-xs pr-1",
                      active
                        ? "bg-selected text-selected-text"
                        : "hover:bg-control-bg"
                    )}
                  >
                    <Button
                      appearance="secondary"
                      aria-pressed={active}
                      className="min-w-0 flex-1 justify-start font-normal text-left text-sm text-inherit"
                      onClick={() =>
                        onSelectedDatabaseNameChange(database.name)
                      }
                    >
                      <EngineIcon
                        engine={instance.engine}
                        className="size-4 shrink-0"
                      />
                      <EllipsisText text={label} />
                    </Button>
                    <IconButton
                      tooltip
                      icon={Minus}
                      aria-label={t("common.remove-target", { name: label })}
                      onClick={() => handleUnselectDatabase(database)}
                    />
                  </div>
                );
              })}
              {targetDatabaseList.length === 0 && (
                <div className="w-full grow flex flex-col justify-center items-center py-2">
                  <span className="text-control-placeholder">
                    {t("database.sync-schema.message.no-target-databases")}
                  </span>
                  <Button
                    className="mt-2"
                    onClick={() => setShowSelectPanel(true)}
                  >
                    <Plus />
                    {t("common.select")}
                  </Button>
                </div>
              )}
            </div>
          </div>
        </div>

        {/* Right panel: diff view */}
        <div className="flex-1 min-w-0 min-h-0 overflow-auto p-2">
          {selectedDatabaseName ? (
            <DiffViewPanel
              selectedDatabaseName={selectedDatabaseName}
              statement={schemaDiffCache[selectedDatabaseName]?.edited ?? ""}
              engine={sourceEngine}
              targetDatabaseSchema={targetSchemaDisplayString}
              sourceDatabaseSchema={sourceSchemaDisplayString}
              shouldShowDiff={shouldShowDiff}
              previewSchemaChangeMessage={previewSchemaChangeMessage}
              onStatementChange={onStatementChange}
            />
          ) : (
            <div className="w-full h-full flex flex-col justify-center items-center text-center text-control-light">
              {t("database.sync-schema.message.select-a-target-database-first")}
            </div>
          )}
          {(isLoadingDiff || isSourceSchemaLoading) && (
            <div className="absolute inset-0 z-10 bg-background/40 backdrop-blur-xs w-full h-full flex flex-col justify-center items-center">
              <div className="animate-spin rounded-full size-6 border-b-2 border-control-placeholder" />
              <span className="mt-1">{t("common.loading")}</span>
            </div>
          )}
        </div>
      </div>

      {showSelectPanel && (
        <TargetDatabasesSelectPanel
          project={project.name}
          engine={sourceEngine}
          selectedDatabaseNameList={selectedDatabaseNameList}
          onClose={() => setShowSelectPanel(false)}
          onUpdate={handleSelectedDatabases}
        />
      )}
    </div>
  );
}

// ============================================================
// DiffViewPanel
// ============================================================

function DiffViewPanel({
  selectedDatabaseName,
  statement,
  engine,
  targetDatabaseSchema,
  sourceDatabaseSchema,
  shouldShowDiff,
  previewSchemaChangeMessage,
  onStatementChange,
}: {
  selectedDatabaseName?: string;
  statement: string;
  engine: Engine;
  targetDatabaseSchema: string;
  sourceDatabaseSchema: string;
  shouldShowDiff: boolean;
  previewSchemaChangeMessage: string;
  onStatementChange: (statement: string) => void;
}) {
  const { t } = useTranslation();

  return (
    <Tabs defaultValue="diff" className="h-full flex flex-col">
      <TabScroller className="shrink-0">
        <TabsList
          className="w-max min-w-full"
          aria-label={t("database.sync-schema.title")}
        >
          <TabsTrigger value="diff">
            {t("database.sync-schema.schema-change")}
          </TabsTrigger>
          <TabsTrigger value="ddl">
            {t("database.sync-schema.generated-ddl-statement")}
          </TabsTrigger>
        </TabsList>
      </TabScroller>
      <TabsPanel value="diff" className="min-h-0 flex-1 flex flex-col">
        {shouldShowDiff ? (
          <SchemaDiffViewer
            key={selectedDatabaseName ?? "unknown"}
            title={previewSchemaChangeMessage}
            original={targetDatabaseSchema}
            modified={sourceDatabaseSchema}
            showFullscreen
          />
        ) : (
          <div className="w-full flex-1 border flex items-center justify-center">
            <p>{t("database.sync-schema.message.no-diff-found")}</p>
          </div>
        )}
      </TabsPanel>
      <TabsPanel value="ddl" className="min-h-60 flex-1 flex flex-col gap-y-2">
        <div className="w-full flex flex-col justify-start">
          <div className="flex flex-row justify-start items-center gap-x-2">
            <span>{t("database.sync-schema.synchronize-statements")}</span>
            <CopyButton
              content={statement}
              size="sm"
              label={t("common.copy-sql")}
            />
          </div>
          <div className="textinfolabel">
            {t("database.sync-schema.synchronize-statements-description")}
          </div>
        </div>
        <MonacoEditorPanel
          content={statement}
          language={languageOfEngineV1(engine)}
          onChange={onStatementChange}
        />
      </TabsPanel>
    </Tabs>
  );
}

// ============================================================
// SchemaDiffViewer
// ============================================================

function SchemaDiffViewer({
  title,
  original,
  modified,
  showFullscreen,
}: {
  title: string;
  original: string;
  modified: string;
  showFullscreen?: boolean;
}) {
  const { t } = useTranslation();
  const normalizedOriginal = useMemo(
    () => original.replace(/\r\n?/g, "\n"),
    [original]
  );
  const normalizedModified = useMemo(
    () => modified.replace(/\r\n?/g, "\n"),
    [modified]
  );
  const containerRef = useRef<HTMLDivElement>(null);
  // biome-ignore lint/suspicious/noExplicitAny: Monaco diff editor instance
  const editorRef = useRef<any>(null);
  const [showModal, setShowModal] = useState(false);
  const layoutFrameRef = useRef<number | null>(null);

  const scheduleLayout = useCallback(() => {
    if (layoutFrameRef.current !== null) {
      cancelAnimationFrame(layoutFrameRef.current);
    }
    layoutFrameRef.current = requestAnimationFrame(() => {
      editorRef.current?.layout();
      layoutFrameRef.current = null;
    });
  }, []);

  useEffect(() => {
    let disposed = false;
    (async () => {
      if (!containerRef.current) return;
      const editor = await createMonacoDiffEditor({
        container: containerRef.current,
        options: {
          readOnly: true,
          ignoreTrimWhitespace: true,
        },
      });
      if (disposed) {
        editor.dispose();
        return;
      }
      editorRef.current = editor;
      const monaco = await loadMonacoEditor();
      editor.setModel({
        original: monaco.editor.createModel(normalizedOriginal, "sql"),
        modified: monaco.editor.createModel(normalizedModified, "sql"),
      });
      scheduleLayout();
    })();
    return () => {
      disposed = true;
      if (layoutFrameRef.current !== null) {
        cancelAnimationFrame(layoutFrameRef.current);
        layoutFrameRef.current = null;
      }
      const model = editorRef.current?.getModel();
      model?.original?.dispose();
      model?.modified?.dispose();
      editorRef.current?.dispose();
      editorRef.current = null;
    };
  }, [scheduleLayout]);

  // Update models when content changes
  useEffect(() => {
    const editor = editorRef.current;
    if (!editor) return;
    const model = editor.getModel();
    if (model) {
      model.original.setValue(normalizedOriginal);
      model.modified.setValue(normalizedModified);
      scheduleLayout();
    }
  }, [normalizedOriginal, normalizedModified, scheduleLayout]);

  useEffect(() => {
    if (!containerRef.current || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => {
      scheduleLayout();
    });
    observer.observe(containerRef.current);
    return () => observer.disconnect();
  }, [scheduleLayout]);

  const handleNavigate = useCallback((direction: "next" | "previous") => {
    editorRef.current?.goToDiff(direction);
  }, []);

  return (
    <div className="w-full h-full flex flex-col gap-2">
      <div className="flex min-w-0 items-center gap-2">
        {title && <EllipsisText text={title} className="min-w-0" />}
        <div className="ml-auto flex gap-2 shrink-0">
          <IconButton
            tooltip
            icon={ArrowUp}
            aria-label={t("database.sync-schema.previous-change")}
            appearance="outline"
            onClick={() => handleNavigate("previous")}
          />
          <IconButton
            tooltip
            icon={ArrowDown}
            aria-label={t("database.sync-schema.next-change")}
            appearance="outline"
            onClick={() => handleNavigate("next")}
          />
          {showFullscreen && (
            <IconButton
              tooltip
              icon={Maximize2}
              aria-label={t("common.maximize")}
              appearance="outline"
              onClick={() => setShowModal(true)}
            />
          )}
        </div>
      </div>
      <div className="w-full min-h-32 flex-1 overflow-hidden border">
        <div ref={containerRef} className="h-full" />
      </div>

      {showModal && (
        <SchemaDiffViewerModal
          title={title}
          original={normalizedOriginal}
          modified={normalizedModified}
          onClose={() => setShowModal(false)}
        />
      )}
    </div>
  );
}

// ============================================================
// SchemaDiffViewerModal
// ============================================================

function SchemaDiffViewerModal({
  title,
  original,
  modified,
  onClose,
}: {
  title: string;
  original: string;
  modified: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex h-screen max-h-screen w-full max-w-none flex-col rounded-none p-4 2xl:max-w-none">
        <div className="flex items-center justify-between mb-2">
          <DialogTitle className="min-w-0">
            <EllipsisText text={title} />
          </DialogTitle>
          <IconButton
            icon={X}
            tooltip
            aria-label={t("common.close")}
            onClick={onClose}
          />
        </div>
        <div className="flex-1 overflow-hidden">
          <SchemaDiffViewer title="" original={original} modified={modified} />
        </div>
      </DialogContent>
    </Dialog>
  );
}

// ============================================================
// MonacoEditorPanel (for DDL editor)
// ============================================================

function MonacoEditorPanel({
  content,
  language,
  onChange,
}: {
  content: string;
  language: Language;
  onChange: (value: string) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  // biome-ignore lint/suspicious/noExplicitAny: Monaco editor instance
  const editorRef = useRef<any>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const contentRef = useRef(content);
  const layoutFrameRef = useRef<number | null>(null);

  const scheduleLayout = useCallback(() => {
    if (layoutFrameRef.current !== null) {
      cancelAnimationFrame(layoutFrameRef.current);
    }
    layoutFrameRef.current = requestAnimationFrame(() => {
      editorRef.current?.layout();
      layoutFrameRef.current = null;
    });
  }, []);

  useEffect(() => {
    let disposed = false;
    (async () => {
      if (!containerRef.current) return;
      const editor = await createMonacoEditor({
        container: containerRef.current,
        options: {
          language,
          value: content,
        },
      });
      if (disposed) {
        editor.dispose();
        return;
      }
      editorRef.current = editor;
      editor.onDidChangeModelContent(() => {
        const val = editor.getValue();
        contentRef.current = val;
        onChangeRef.current(val);
      });
      scheduleLayout();
    })();
    return () => {
      disposed = true;
      if (layoutFrameRef.current !== null) {
        cancelAnimationFrame(layoutFrameRef.current);
        layoutFrameRef.current = null;
      }
      editorRef.current?.dispose();
      editorRef.current = null;
    };
  }, [scheduleLayout]);

  useEffect(() => {
    const model = editorRef.current?.getModel();
    if (model) {
      void setMonacoModelLanguage(model, language);
      scheduleLayout();
    }
  }, [language, scheduleLayout]);

  // Sync content from outside
  useEffect(() => {
    if (editorRef.current && content !== contentRef.current) {
      contentRef.current = content;
      editorRef.current.setValue(content);
      scheduleLayout();
    }
  }, [content, scheduleLayout]);

  useEffect(() => {
    if (!containerRef.current || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => {
      scheduleLayout();
    });
    observer.observe(containerRef.current);
    return () => observer.disconnect();
  }, [scheduleLayout]);

  return <div ref={containerRef} className="w-full flex-1 border" />;
}

// ============================================================
// TargetDatabasesSelectPanel (Drawer)
// ============================================================

function TargetDatabasesSelectPanel({
  project,
  engine,
  selectedDatabaseNameList: initialSelected,
  onClose,
  onUpdate,
}: {
  project: string;
  engine: Engine;
  selectedDatabaseNameList?: string[];
  onClose: () => void;
  onUpdate: (databaseNameList: string[]) => void;
}) {
  const { t } = useTranslation();
  const [selected, setSelected] = useState<Set<string>>(
    new Set(initialSelected || [])
  );
  const [searchQuery, setSearchQuery] = useState("");
  useEscapeKey(true, onClose);
  const label = t("common.databases");
  const fetchList = useCallback(
    async ({ pageToken, pageSize }: PageRequest) => {
      const { databases, nextPageToken } = await useAppStore
        .getState()
        .fetchDatabases({
          parent: project,
          pageSize,
          pageToken,
          report: { byCaller: true },
          filter: {
            query: searchQuery,
            engines:
              engine === Engine.ENGINE_UNSPECIFIED ? undefined : [engine],
          },
        });
      return { list: databases, nextPageToken };
    },
    [engine, project, searchQuery]
  );
  const {
    dataList: databases,
    isLoading,
    hasMore,
    isFetchingMore,
    loadMore,
    failure,
    retry,
  } = usePagedData({
    sessionKey: "bb.sync-schema-targets",
    fetchList,
    loadMoreErrorMessage: t("list.append-failed", { resource: label }),
  });
  const selection = loadedSelection(databases, selected, {
    outside: "preserve",
  });
  useEffect(() => {
    if (failure === "denied") setSelected(new Set());
  }, [failure]);

  const toggleDatabase = useCallback((name: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });
  }, []);

  const handleConfirm = useCallback(() => {
    onUpdate(Array.from(selected));
  }, [selected, onUpdate]);

  return (
    <Sheet open onOpenChange={(nextOpen) => !nextOpen && onClose()}>
      <SheetContent width="large">
        {/* Header */}
        <SheetHeader>
          <SheetTitle>{t("database.sync-schema.target-databases")}</SheetTitle>
        </SheetHeader>

        {/* Search */}
        <div className="px-6 pt-4">
          <SearchInput
            placeholder={t("database.filter-database")}
            aria-label={t("database.filter-database")}
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
          />
        </div>

        {/* Database list */}
        <SheetBody className="px-6 py-2">
          <ListResults resource={{ label }} failure={failure} onRetry={retry}>
            {isLoading ? (
              <div
                role="status"
                className="py-8 text-center text-control-light"
              >
                {t("common.loading")}
              </div>
            ) : databases.length === 0 && !hasMore ? (
              <div className="py-8">
                <ListEmpty
                  message={t("db.instance-no-databases-title")}
                  onClear={
                    searchQuery.trim() ? () => setSearchQuery("") : undefined
                  }
                />
              </div>
            ) : (
              <div className="overflow-x-auto border rounded-sm">
                <Table className="table-fixed min-w-[32rem]">
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-12">
                        <Checkbox
                          checked={selection.checked}
                          disabled={selection.disabled}
                          aria-label={t("list.select-loaded", {
                            n: selection.eligibleCount,
                          })}
                          onCheckedChange={() =>
                            setSelected(selection.toggle())
                          }
                        />
                      </TableHead>
                      <TableHead>{t("common.database")}</TableHead>
                      <TableHead className="w-32">
                        {t("common.environment")}
                      </TableHead>
                      <TableHead>{t("common.instance")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {databases.map((db) => (
                      <TableRow
                        key={db.name}
                        className="cursor-pointer"
                        data-state={
                          selected.has(db.name) ? "selected" : undefined
                        }
                        onClick={() => toggleDatabase(db.name)}
                      >
                        <TableCell onClick={(e) => e.stopPropagation()}>
                          <TableCellContent>
                            <Checkbox
                              aria-label={db.name}
                              checked={selected.has(db.name)}
                              onCheckedChange={() => toggleDatabase(db.name)}
                            />
                          </TableCellContent>
                        </TableCell>
                        <TableCell>
                          <TableCellContent>
                            <div className="flex min-w-0 items-center gap-2">
                              <EngineIcon
                                engine={getInstanceResource(db).engine}
                                className="size-4 shrink-0"
                              />
                              <EllipsisText
                                text={
                                  extractDatabaseResourceName(db.name)
                                    .databaseName
                                }
                              />
                            </div>
                          </TableCellContent>
                        </TableCell>
                        <TableCell>
                          <EllipsisText
                            text={
                              db.effectiveEnvironment
                                ? getDatabaseEnvironment(db).title
                                : t("database.select-no-environment")
                            }
                          />
                        </TableCell>
                        <TableCell>
                          <EllipsisText text={getInstanceResource(db).title} />
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
            {hasMore && (
              <div className="flex justify-end py-3">
                <Button
                  appearance="secondary"
                  size="sm"
                  aria-busy={isFetchingMore}
                  disabled={isFetchingMore}
                  onClick={loadMore}
                >
                  {isFetchingMore ? t("common.loading") : t("common.load-more")}
                </Button>
              </div>
            )}
          </ListResults>
        </SheetBody>

        {/* Footer */}
        <SheetFooter className="justify-between">
          <div className="textinfolabel">
            {t("common.n-selected", { n: selected.size })}
          </div>
          <div className="flex items-center justify-end gap-x-2">
            <Button appearance="outline" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button
              disabled={
                selected.size === 0 ||
                failure === "denied" ||
                failure === "initial"
              }
              onClick={handleConfirm}
            >
              {t("common.select")}
            </Button>
          </div>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Plus } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { createBehaviorMetric } from "@/app/analytics/behavior";
import { behaviorAnalytics } from "@/app/analytics/provider";
import { router, useCurrentRoute } from "@/app/router";
import {
  PROJECT_V1_ROUTE_DATABASES,
  PROJECT_V1_ROUTE_INSTANCE_CREATE,
} from "@/app/router/handles";
import { markListScrollRestorationEntry } from "@/app/router/NavigationScrollRestoration";
import {
  AdvancedSearch,
  getValueFromScopes,
  type ScopeOption,
  type SearchParams,
  type ValueOption,
} from "@/components/AdvancedSearch";
import {
  CreateDatabaseSheet,
  DatabaseBatchOperationsBar,
  DatabaseTable,
  LabelEditorSheet,
  TransferProjectSheet,
} from "@/components/database";
import { transferDatabasesToProject } from "@/components/database/transferDatabases";
import { EditEnvironmentSheet } from "@/components/EditEnvironmentSheet";
import { InstanceLabel } from "@/components/InstanceLabel";
import { ListEmpty } from "@/components/ListFeedback";
import { loadedSelection } from "@/components/loadedSelection";
import { PermissionGuard } from "@/components/PermissionGuard";
import {
  ProjectPageLayout,
  ProjectPageToolbar,
} from "@/components/ProjectPageLayout";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { useProjectByName } from "@/hooks/useProjectByName";
import {
  createAdvancedSearchParser,
  serializeAdvancedSearch,
  useURLSearchParam,
} from "@/hooks/useURLSearchParam";
import type { DatabaseFilter } from "@/lib/databaseFilter";
import { preCreateIssue } from "@/lib/plan/issue";
import {
  CONNECT_DATABASE_PRODUCT_INTRO,
  MARK_SENSITIVE_DATA_PRODUCT_INTRO,
  PRODUCT_INTRO_QUERY_KEY,
  PROJECT_INSTANCE_SYNCED_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import { normalizeInstanceName } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { leadsWithQuery } from "@/modules/workspace-setup-guide/scenarios";
import { readSelectedGuideScenarioId } from "@/modules/workspace-setup-guide/selection";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  environmentNamePrefix,
  projectNamePrefix,
} from "@/stores/modules/v1/common";
import type { Permission } from "@/types";
import {
  isDefaultProject,
  isValidDatabaseName,
  UNKNOWN_ENVIRONMENT_NAME,
  unknownEnvironment,
} from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  BatchUpdateDatabasesRequestSchema,
  DatabaseSchema$,
  UpdateDatabaseRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";
import { unknownDatabase } from "@/types/v1/database";
import {
  autoDatabaseRoute,
  engineNameV1,
  extractInstanceResourceName,
  getDefaultPagination,
  hasProjectPermissionV2,
  hasWorkspacePermissionV2,
  PERMISSIONS_FOR_DATABASE_CREATE_ISSUE,
  supportedEngineV1List,
} from "@/utils";
import { getErrorDetail } from "@/utils/connect";
import { getDatabaseEngine } from "@/utils/v1/database";
import { extractProjectResourceName } from "@/utils/v1/project";

const fetchAvailableInstanceCount = async (
  projectName: string,
  shouldListProjectInstances: boolean
) => {
  const results = await Promise.all([
    hasWorkspacePermissionV2("bb.instances.list")
      ? useAppStore.getState().fetchInstanceList({ pageSize: 2 })
      : Promise.resolve({ instances: [], nextPageToken: "" }),
    shouldListProjectInstances
      ? useAppStore
          .getState()
          .fetchInstanceList({ parent: projectName, pageSize: 2 })
      : Promise.resolve({ instances: [], nextPageToken: "" }),
  ]);
  const instances = results.flatMap((result) => result.instances);
  return new Set(instances.map((instance) => instance.name)).size;
};

const parseDatabaseSearch = createAdvancedSearchParser([
  "environment",
  "instance",
  "engine",
  "label",
]);
const defaultSearch: SearchParams = { query: "", scopes: [] };

export function ProjectDatabasesPage({ projectId }: { projectId: string }) {
  const { t } = useTranslation();
  const currentRoute = useCurrentRoute();
  const removeDatabaseMetadataCache = useAppStore(
    (s) => s.removeDatabaseMetadataCache
  );
  const databasesByName = useAppStore((s) => s.databasesByName);

  const projectName = `${projectNamePrefix}${projectId}`;
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;
  const project = useProjectByName(projectName);
  const isDefault = isDefaultProject(projectName);

  const hasProjectPermission = useCallback(
    (permission: Permission) =>
      project ? hasProjectPermissionV2(project, permission) : false,
    [project]
  );
  const canListProjectInstances = hasProjectPermission("bb.instances.list");

  const [syncing, setSyncing] = useState(false);
  const [showCreateDrawer, setShowCreateDrawer] = useState(false);
  const [showLabelEditor, setShowLabelEditor] = useState(false);
  const [showEditEnvDrawer, setShowEditEnvDrawer] = useState(false);
  const [showTransferDrawer, setShowTransferDrawer] = useState(false);
  const [transferTargets, setTransferTargets] = useState<Database[]>([]);
  const [showUnassignConfirm, setShowUnassignConfirm] = useState(false);
  const [unassignTargets, setUnassignTargets] = useState<Database[]>([]);
  const [unassignDestination, setUnassignDestination] = useState("");
  const [unassignPending, setUnassignPending] = useState(false);
  const [unassignError, setUnassignError] = useState("");
  const unassignPendingRef = useRef(false);
  const [refreshToken, setRefreshToken] = useState(0);
  const [availableInstanceCount, setAvailableInstanceCount] = useState<
    number | undefined
  >(undefined);
  const hasAvailableInstance =
    availableInstanceCount === undefined
      ? undefined
      : availableInstanceCount > 0;
  const createDatabaseRequested = currentRoute.query.createDatabase === "1";
  const [syncingRefreshExhausted, setSyncingRefreshExhausted] = useState(false);
  const autoRefreshCountRef = useRef(0);

  const [searchParams, setSearchParams] = useURLSearchParam({
    param: "q",
    parse: parseDatabaseSearch,
    serialize: serializeAdvancedSearch,
    defaultValue: defaultSearch,
  });
  const filtered =
    !!searchParams.query.trim() || searchParams.scopes.length > 0;
  const [unavailable, setUnavailable] = useState(false);
  const showSetup = !filtered && !unavailable;

  useEffect(() => {
    setSelectedNames(new Set());
  }, [projectId]);

  const environments = useAppStore((s) => s.environmentList);

  const searchInstances = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      const params = {
        pageSize: getDefaultPagination(),
        filter: keyword.trim() ? { query: keyword } : undefined,
      };
      const results = await Promise.all([
        hasWorkspacePermissionV2("bb.instances.list")
          ? useAppStore.getState().fetchInstanceList(params)
          : Promise.resolve({ instances: [], nextPageToken: "" }),
        canListProjectInstances && !isDefault
          ? useAppStore
              .getState()
              .fetchInstanceList({ ...params, parent: projectName })
          : Promise.resolve({ instances: [], nextPageToken: "" }),
      ]);
      const instances = [
        ...new Map(
          results.flatMap((result) => result.instances).map((i) => [i.name, i])
        ).values(),
      ];
      return instances.map((i) => {
        const id = extractInstanceResourceName(i.name);
        return { value: i.name, keywords: [id, i.title] };
      });
    },
    [canListProjectInstances, isDefault, projectName]
  );

  const scopeOptions: ScopeOption[] = useMemo(() => {
    return [
      {
        id: "environment",
        title: t("common.environment"),
        description: t("common.environment"),
        options: [unknownEnvironment(), ...environments].map((env) => {
          const isUnknown = env.name === UNKNOWN_ENVIRONMENT_NAME;
          return {
            value: env.id,
            keywords: isUnknown
              ? ["unassigned", "none", env.id]
              : [env.id, env.title],
            render: isUnknown
              ? () => (
                  <span className="italic text-control-light">
                    {t("common.unassigned")}
                  </span>
                )
              : undefined,
            custom: isUnknown,
          };
        }),
      },
      {
        id: "instance",
        title: t("common.instance"),
        description: t("issue.advanced-search.scope.instance.description"),
        onSearch: searchInstances,
      },
      {
        id: "engine",
        title: t("database.engine"),
        description: t("database.engine"),
        options: supportedEngineV1List().map((engine) => ({
          value: Engine[engine],
          keywords: [Engine[engine].toLowerCase(), engineNameV1(engine)],
        })),
        allowMultiple: true,
      },
      {
        id: "label",
        title: t("common.labels"),
        description: t("issue.advanced-search.scope.label.description"),
        allowMultiple: true,
      },
    ];
  }, [t, environments, searchInstances]);

  // Derived filter values
  const envVal = getValueFromScopes(searchParams, "environment");
  const selectedEnvironment = envVal
    ? `${environmentNamePrefix}${envVal}`
    : undefined;

  const instanceVal = getValueFromScopes(searchParams, "instance");
  const selectedInstance = instanceVal
    ? normalizeInstanceName(instanceVal)
    : undefined;

  const selectedEngines = useMemo(
    () =>
      searchParams.scopes
        .filter((s) => s.id === "engine")
        .map((s) => Engine[s.value as keyof typeof Engine])
        .filter((e): e is Engine => e !== undefined),
    [searchParams]
  );

  const selectedLabels = useMemo(
    () =>
      searchParams.scopes.filter((s) => s.id === "label").map((s) => s.value),
    [searchParams]
  );

  const filter: DatabaseFilter = useMemo(
    () => ({
      instance: selectedInstance,
      environment: selectedEnvironment,
      query: searchParams.query,
      labels: selectedLabels.length > 0 ? selectedLabels : undefined,
      engines: selectedEngines,
    }),
    [
      selectedInstance,
      selectedEnvironment,
      searchParams.query,
      selectedLabels,
      selectedEngines,
    ]
  );

  // Selection state
  const [selectedNames, setSelectedNames] = useState<Set<string>>(new Set());
  const [visibleDatabases, setVisibleDatabases] = useState<Database[]>([]);
  const pageSelection = loadedSelection(visibleDatabases, selectedNames);
  const syncingInstanceId = useMemo(() => {
    const { syncingInstance } = currentRoute.query;
    return typeof syncingInstance === "string" && syncingInstance
      ? syncingInstance
      : undefined;
  }, [currentRoute.query]);
  const syncingInstanceName = syncingInstanceId
    ? `${projectName}/instances/${syncingInstanceId}`
    : undefined;

  const selectedDatabases = useMemo(() => {
    if (selectedNames.size === 0) return [];
    return Array.from(selectedNames)
      .filter((name) => isValidDatabaseName(name))
      .map((name) => databasesByName[name] ?? unknownDatabase());
  }, [selectedNames, databasesByName]);

  const selectedDatabaseNames = useMemo(
    () => selectedDatabases.map((db) => db.name),
    [selectedDatabases]
  );
  const canCreateInstance = hasProjectPermission("bb.instances.create");

  // Mirror `selectedDatabases` into a ref so the batch-operation handlers
  // below can read the latest value without listing it as a dep. Otherwise
  // every selection toggle re-creates the handler closures, which cascades
  // down as fresh prop refs into `DatabaseBatchOperationsBar` and forces
  // it to re-render (with N selected items, this compounds quickly).
  const selectedDatabasesRef = useRef(selectedDatabases);
  selectedDatabasesRef.current = selectedDatabases;

  const refresh = useCallback(() => {
    setRefreshToken((prev) => prev + 1);
    setSelectedNames(new Set());
  }, []);

  useEffect(() => {
    if (!showSetup || !syncingInstanceId || visibleDatabases.length > 0) {
      setSyncingRefreshExhausted(false);
      return;
    }
    setSyncingRefreshExhausted(false);
    autoRefreshCountRef.current = 0;
    const timer = window.setInterval(() => {
      autoRefreshCountRef.current += 1;
      refresh();
      if (autoRefreshCountRef.current >= 12) {
        setSyncingRefreshExhausted(true);
        window.clearInterval(timer);
      }
    }, 5000);
    return () => window.clearInterval(timer);
  }, [showSetup, syncingInstanceId, visibleDatabases.length, refresh]);

  useEffect(() => {
    let cancelled = false;
    setAvailableInstanceCount(undefined);
    fetchAvailableInstanceCount(
      projectName,
      canListProjectInstances && !isDefault
    )
      .then((count) => {
        if (!cancelled) {
          setAvailableInstanceCount(count);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setAvailableInstanceCount(0);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [canListProjectInstances, isDefault, projectName]);

  useEffect(() => {
    if (
      createDatabaseRequested &&
      hasAvailableInstance &&
      hasProjectPermission("bb.instances.list") &&
      PERMISSIONS_FOR_DATABASE_CREATE_ISSUE.every(hasProjectPermission)
    ) {
      setShowCreateDrawer(true);
    }
  }, [createDatabaseRequested, hasAvailableInstance, hasProjectPermission]);

  // Batch operation handlers
  const handleSyncSchema = useCallback(async () => {
    if (syncing) return;
    setSyncing(true);
    pushNotification({
      module: "bytebase",
      style: "INFO",
      title: t("db.start-to-sync-schema"),
    });
    try {
      await useAppStore
        .getState()
        .batchSyncDatabases(Array.from(selectedNames));
      for (const name of selectedNames) {
        removeDatabaseMetadataCache(name);
      }
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("db.successfully-synced-schema"),
      });
      setSelectedNames(new Set());
    } catch {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("db.failed-to-sync-schema"),
      });
    } finally {
      setSyncing(false);
    }
  }, [syncing, selectedNames, removeDatabaseMetadataCache, t]);

  const handleLabelsApply = useCallback(
    async (labelsList: { [key: string]: string }[]) => {
      await useAppStore.getState().batchUpdateDatabases(
        create(BatchUpdateDatabasesRequestSchema, {
          parent: "-",
          requests: selectedDatabasesRef.current.map((database, i) =>
            create(UpdateDatabaseRequestSchema, {
              database: create(DatabaseSchema$, {
                ...database,
                labels: labelsList[i],
              }),
              updateMask: create(FieldMaskSchema, { paths: ["labels"] }),
            })
          ),
        }),
        { skipErrorNotification: true }
      );
      refresh();
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    },
    [refresh, t]
  );

  const handleEnvironmentUpdate = useCallback(
    async (environment: string) => {
      try {
        await useAppStore.getState().batchUpdateDatabases(
          create(BatchUpdateDatabasesRequestSchema, {
            parent: "-",
            requests: selectedDatabasesRef.current.map((database) =>
              create(UpdateDatabaseRequestSchema, {
                database: create(DatabaseSchema$, {
                  name: database.name,
                  environment,
                }),
                updateMask: create(FieldMaskSchema, { paths: ["environment"] }),
              })
            ),
          })
        );
        refresh();
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
      } catch {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.failed"),
        });
      }
    },
    [refresh, t]
  );

  const handleTransferProject = useCallback(
    async (projectName: string, databases = transferTargets) => {
      try {
        await transferDatabasesToProject(databases, projectName);
      } catch (error) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.failed"),
        });
        throw error;
      }
      refresh();
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("database.successfully-transferred-databases"),
      });
      try {
        await router.push({
          name: PROJECT_V1_ROUTE_DATABASES,
          params: {
            projectId: extractProjectResourceName(projectName),
          },
        });
      } catch (error) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.failed"),
          description: String(error),
        });
      }
    },
    [refresh, t, transferTargets]
  );

  const handleUnassign = useCallback(async () => {
    if (unassignPendingRef.current) return;
    unassignPendingRef.current = true;
    setUnassignPending(true);
    setUnassignError("");
    try {
      await transferDatabasesToProject(unassignTargets, unassignDestination);
      refresh();
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("database.successfully-transferred-databases"),
      });
      setShowUnassignConfirm(false);
    } catch (error) {
      setUnassignError(getErrorDetail(error) || t("common.failed"));
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
      });
    } finally {
      unassignPendingRef.current = false;
      setUnassignPending(false);
    }
  }, [refresh, t, unassignTargets, unassignDestination]);

  const handleChangeDatabase = useCallback(() => {
    preCreateIssue(projectName, selectedDatabaseNames);
  }, [projectName, selectedDatabaseNames]);

  const hasVisibleDatabase = visibleDatabases.length > 0;
  const showSyncingInstanceHint =
    showSetup &&
    !!syncingInstanceId &&
    !hasVisibleDatabase &&
    !syncingRefreshExhausted;
  const databaseNextActionRequested =
    (availableInstanceCount === 1 && !!syncingInstanceId) ||
    currentRoute.query[PRODUCT_INTRO_QUERY_KEY] ===
      PROJECT_INSTANCE_SYNCED_PRODUCT_INTRO;
  const [databaseNextActionProject, setDatabaseNextActionProject] = useState<
    string | undefined
  >(() => (databaseNextActionRequested ? projectName : undefined));
  useEffect(() => {
    if (databaseNextActionRequested) {
      setDatabaseNextActionProject(projectName);
    }
  }, [databaseNextActionRequested, projectName]);
  const showDatabaseNextAction =
    showSetup &&
    hasVisibleDatabase &&
    databaseNextActionProject === projectName;
  const selectedGuideScenarioId = readSelectedGuideScenarioId();
  const databaseNextAction =
    selectedGuideScenarioId === "create-database-change"
      ? {
          title: t("db.project-instance-synced-create-change-title"),
          description: t(
            "db.project-instance-synced-create-change-description"
          ),
          showCreateChange: true,
          showSqlEditor: false,
          showMarkSensitiveData: false,
        }
      : leadsWithQuery(selectedGuideScenarioId)
        ? {
            title: t("db.project-instance-synced-query-data-title"),
            description: t("db.project-instance-synced-query-data-description"),
            showCreateChange: false,
            showSqlEditor: true,
            showMarkSensitiveData: false,
          }
        : selectedGuideScenarioId === "mark-sensitive-data"
          ? {
              title: t("db.project-instance-synced-mark-sensitive-data-title"),
              description: t(
                "db.project-instance-synced-mark-sensitive-data-description"
              ),
              showCreateChange: false,
              showSqlEditor: false,
              showMarkSensitiveData: true,
            }
          : {
              title: t("db.project-instance-synced-title"),
              description: t("db.project-instance-synced-description"),
              showCreateChange: true,
              showSqlEditor: true,
              showMarkSensitiveData: false,
            };
  const checkingAvailableInstance =
    showSetup &&
    !hasVisibleDatabase &&
    !showSyncingInstanceHint &&
    !syncingRefreshExhausted &&
    hasAvailableInstance === undefined;
  const emptyProjectHasInstance =
    showSetup &&
    !hasVisibleDatabase &&
    (hasAvailableInstance === true || syncingRefreshExhausted) &&
    !showSyncingInstanceHint;
  const emptyProjectShouldConnectInstance =
    showSetup &&
    !hasVisibleDatabase &&
    hasAvailableInstance === false &&
    !syncingRefreshExhausted &&
    !showSyncingInstanceHint;

  const handleCreateFirstChange = useCallback(() => {
    const firstDatabase = visibleDatabases[0];
    if (!firstDatabase) return;
    behaviorAnalytics.captureMetric(
      createBehaviorMetric("post sync first change clicked", {
        routeId: router.currentRoute.value.name?.toString(),
        resource: projectName,
      })
    );
    preCreateIssue(projectName, [firstDatabase.name]);
  }, [projectName, visibleDatabases]);

  const handleOpenFirstDatabaseInSQLEditor = useCallback(() => {
    behaviorAnalytics.captureMetric(
      createBehaviorMetric("post sync sql editor clicked", {
        routeId: router.currentRoute.value.name?.toString(),
        resource: projectName,
      })
    );
  }, [projectName]);

  const maskingDatabase = visibleDatabases.find(
    (database) => getDatabaseEngine(database) !== Engine.REDIS
  );
  const handleMarkSensitiveData = useCallback(() => {
    if (!maskingDatabase) return;
    const target = autoDatabaseRoute(maskingDatabase);
    void router.push({
      ...target,
      query: {
        ...target.query,
        [PRODUCT_INTRO_QUERY_KEY]: MARK_SENSITIVE_DATA_PRODUCT_INTRO,
      },
      hash: "#catalog",
    });
  }, [maskingDatabase]);

  useProductIntro({
    id: CONNECT_DATABASE_PRODUCT_INTRO,
    title: t("project.connect-instance-intro-title"),
    description: t("project.connect-instance-intro-description"),
    disabled:
      !showSetup ||
      showSyncingInstanceHint ||
      hasVisibleDatabase ||
      hasAvailableInstance !== false ||
      !canCreateInstance,
  });
  useProductIntro({
    id: PROJECT_INSTANCE_SYNCED_PRODUCT_INTRO,
    title: databaseNextAction.title,
    description: databaseNextAction.description,
    disabled: !showDatabaseNextAction,
  });

  const showCreateDatabase =
    !showSetup || hasVisibleDatabase || emptyProjectHasInstance;
  const handleCreateDatabaseAction = useCallback(() => {
    if (checkingAvailableInstance) return;
    if (emptyProjectShouldConnectInstance) {
      if (!hasProjectPermission("bb.instances.create")) return;
      behaviorAnalytics.captureMetric(
        createBehaviorMetric("connect database clicked", {
          routeId: router.currentRoute.value.name?.toString(),
          resource: projectName,
        })
      );
      router.push({
        name: PROJECT_V1_ROUTE_INSTANCE_CREATE,
        params: { projectId },
      });
      return;
    }
    setShowCreateDrawer(true);
  }, [
    checkingAvailableInstance,
    emptyProjectShouldConnectInstance,
    hasProjectPermission,
    projectId,
    projectName,
  ]);

  return (
    <ProjectPageLayout>
      <ProjectPageToolbar align="end">
        <AdvancedSearch
          className="grow basis-full sm:basis-64"
          params={searchParams}
          onParamsChange={setSearchParams}
          placeholder={t("database.filter-database")}
          scopeOptions={scopeOptions}
        />
        {!showSyncingInstanceHint && (
          <PermissionGuard
            permissions={
              showCreateDatabase
                ? ["bb.instances.list", "bb.plans.create", "bb.sheets.create"]
                : ["bb.instances.create"]
            }
            project={showCreateDatabase ? project : undefined}
          >
            <Button
              data-product-intro-target={
                emptyProjectShouldConnectInstance
                  ? CONNECT_DATABASE_PRODUCT_INTRO
                  : undefined
              }
              disabled={
                checkingAvailableInstance
                  ? true
                  : showCreateDatabase
                    ? !hasProjectPermission("bb.instances.list") ||
                      !PERMISSIONS_FOR_DATABASE_CREATE_ISSUE.every(
                        (permission) => hasProjectPermission(permission)
                      )
                    : !canCreateInstance
              }
              onClick={handleCreateDatabaseAction}
            >
              <Plus />
              {!showSetup || hasVisibleDatabase
                ? t("common.create")
                : emptyProjectHasInstance
                  ? t("database.create-database")
                  : t("project.connect-instance")}
            </Button>
          </PermissionGuard>
        )}
      </ProjectPageToolbar>

      <div
        role={syncingInstanceId ? "status" : undefined}
        className="empty:sr-only"
      >
        {showSyncingInstanceHint && (
          <Alert
            variant="info"
            title={
              <Trans
                t={t}
                i18nKey="db.project-instance-syncing-title"
                components={{
                  instance: (
                    <InstanceLabel
                      instanceName={syncingInstanceName ?? ""}
                      link
                    />
                  ),
                }}
              />
            }
            description={t("db.project-instance-syncing-description")}
            actions={
              <AlertActions>
                <AlertRetryButton onClick={refresh}>
                  {t("common.refresh")}
                </AlertRetryButton>
              </AlertActions>
            }
          />
        )}

        {showDatabaseNextAction && (
          <Alert
            variant="info"
            data-product-intro-target={PROJECT_INSTANCE_SYNCED_PRODUCT_INTRO}
            title={databaseNextAction.title}
            description={databaseNextAction.description}
            actions={
              <AlertActions>
                {databaseNextAction.showCreateChange && (
                  <PermissionGuard
                    permissions={PERMISSIONS_FOR_DATABASE_CREATE_ISSUE}
                    project={project}
                  >
                    <Button
                      size="sm"
                      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                      appearance={
                        databaseNextAction.showSqlEditor ? "outline" : undefined
                      }
                      onClick={handleCreateFirstChange}
                    >
                      {t("db.project-instance-synced-action")}
                    </Button>
                  </PermissionGuard>
                )}
                {databaseNextAction.showSqlEditor && (
                  <span
                    className="inline-flex min-w-0 max-w-full"
                    onClickCapture={handleOpenFirstDatabaseInSQLEditor}
                  >
                    <SQLEditorButton
                      openInNewTab
                      size="sm"
                      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere [&>svg]:size-3.5"
                      database={visibleDatabases[0]}
                      label={t("db.project-instance-synced-sql-editor-action")}
                    />
                  </span>
                )}
                {databaseNextAction.showMarkSensitiveData && (
                  <Button
                    size="sm"
                    className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                    disabled={!maskingDatabase}
                    onClick={handleMarkSensitiveData}
                  >
                    {t("db.project-instance-synced-mark-sensitive-data-action")}
                  </Button>
                )}
              </AlertActions>
            }
          />
        )}
      </div>

      <DatabaseTable
        filter={filter}
        parent={projectName}
        mode="PROJECT"
        onOpenDatabase={markListScrollRestorationEntry}
        selectedNames={selectedNames}
        onSelectedNamesChange={setSelectedNames}
        onDatabasesChange={setVisibleDatabases}
        refreshToken={refreshToken}
        onUnavailableChange={setUnavailable}
        emptyPlaceholder={
          filtered ? (
            <ListEmpty
              message={t("db.instance-no-databases-title")}
              onClear={() => setSearchParams(defaultSearch)}
            />
          ) : (
            <span className="text-sm text-control-light">
              {showSyncingInstanceHint
                ? t("db.project-instance-syncing-empty")
                : emptyProjectHasInstance
                  ? t("project.add-database-empty-placeholder")
                  : t("project.connect-instance-empty-placeholder")}
            </span>
          )
        }
      />

      {/* Batch operations bar */}
      <DatabaseBatchOperationsBar
        databases={selectedDatabases}
        project={project}
        onSyncSchema={handleSyncSchema}
        onEditLabels={() => setShowLabelEditor(true)}
        onEditEnvironment={() => setShowEditEnvDrawer(true)}
        onTransferProject={
          isDefault
            ? () => {
                setTransferTargets(
                  selectedDatabasesRef.current.map((database) => ({
                    ...database,
                  }))
                );
                setShowTransferDrawer(true);
              }
            : undefined
        }
        onUnassign={
          isDefault
            ? undefined
            : () => {
                setUnassignTargets(
                  selectedDatabasesRef.current.map((database) => ({
                    ...database,
                  }))
                );
                setUnassignDestination(
                  useAppStore.getState().serverInfo?.defaultProject ?? ""
                );
                setUnassignError("");
                setShowUnassignConfirm(true);
              }
        }
        onChangeDatabase={isDefault ? undefined : handleChangeDatabase}
        pageSelection={pageSelection}
        onToggleSelectAll={() => setSelectedNames(pageSelection.toggle())}
      />

      {/* Modals (portaled, position-independent) */}
      <CreateDatabaseSheet
        open={showCreateDrawer}
        onClose={() => setShowCreateDrawer(false)}
        projectName={projectName}
      />
      <EditEnvironmentSheet
        open={showEditEnvDrawer}
        onClose={() => setShowEditEnvDrawer(false)}
        onUpdate={handleEnvironmentUpdate}
      />
      <LabelEditorSheet
        open={showLabelEditor}
        databases={selectedDatabases}
        onClose={() => setShowLabelEditor(false)}
        onApply={handleLabelsApply}
      />
      <TransferProjectSheet
        open={showTransferDrawer}
        databases={transferTargets}
        onClose={() => setShowTransferDrawer(false)}
        onTransfer={handleTransferProject}
      />

      {/* Unassign confirmation dialog */}
      {showUnassignConfirm && (
        <Dialog
          open
          onOpenChange={(nextOpen) =>
            !nextOpen &&
            !unassignPendingRef.current &&
            setShowUnassignConfirm(false)
          }
        >
          <DialogContent className="max-w-lg">
            <DialogTitle>{t("database.unassign-alert-title")}</DialogTitle>
            <DialogDescription className="mt-2">
              {t("database.unassign-review-description", {
                count: unassignTargets.length,
                project: unassignDestination,
              })}
            </DialogDescription>
            <ul className="max-h-56 overflow-y-auto break-all text-sm">
              {unassignTargets.map(({ name }) => (
                <li key={name}>{name}</li>
              ))}
            </ul>
            {unassignError && (
              <Alert variant="error" className="mt-4">
                {unassignError}
              </Alert>
            )}
            <div
              className={cn(
                "flex items-center justify-end gap-x-2",
                unassignError ? "mt-4" : "mt-6"
              )}
            >
              <Button
                appearance="secondary"
                disabled={unassignPending}
                onClick={() => setShowUnassignConfirm(false)}
              >
                {t("common.cancel")}
              </Button>
              <Button
                disabled={
                  unassignPending ||
                  !unassignDestination ||
                  unassignTargets.length === 0
                }
                onClick={handleUnassign}
              >
                {t("database.unassign")}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      )}
    </ProjectPageLayout>
  );
}

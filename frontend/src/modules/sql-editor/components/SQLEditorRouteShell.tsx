import { debounce, omit } from "lodash-es";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  type ReactRoute,
  type RouteTarget,
  router,
  useCurrentRoute,
  useNavigate,
} from "@/app/router";
import {
  SQL_EDITOR_DATABASE_MODULE,
  SQL_EDITOR_HOME_MODULE,
  SQL_EDITOR_INSTANCE_MODULE,
  SQL_EDITOR_PROJECT_MODULE,
  SQL_EDITOR_QUERY_HISTORY_MODULE,
  SQL_EDITOR_SAVED_QUERY_MODULE,
} from "@/app/router/handles";
import {
  PermissionDeniedFallback,
  useComponentPermissionState,
  usePermissionDataReady,
} from "@/components/ComponentPermissionGuard";
import { useAppProject } from "@/hooks/useAppProject";
import {
  PRODUCT_INTRO_QUERY_KEY,
  RUN_QUERY_PRODUCT_INTRO,
} from "@/lib/productIntro";
import { extractSavedQueryConnection } from "@/lib/sqlEditorConnection";
import { useClampResultRowsLimitToPolicy } from "@/modules/sql-editor/hooks/useSQLEditorState";
import { cleanupLegacyPouchDatabases } from "@/modules/sql-editor/legacy/migration";
import {
  ACCESS_GRANT_DRAFT_QUERY_KEY,
  consumeAccessGrantDraft,
  markDeniedQueryRequestDraftDelivered,
} from "@/modules/sql-editor/model/accessGrantDraft";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import {
  isSqlEditorWorkspaceLandingRoute,
  SQL_EDITOR_LANDING_QUERY_KEY,
  SQL_EDITOR_TAB_QUERY_KEY,
} from "@/modules/sql-editor/model/landing";
import { getDefaultQueryRole } from "@/modules/sql-editor/model/requestQueryRole";
import type { AsidePanelTab } from "@/modules/sql-editor/store";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import {
  getSQLEditorEditorState,
  useSQLEditorEditorState,
} from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import {
  DEFAULT_SQL_EDITOR_TAB_MODE,
  isValidDatabaseName,
  isValidInstanceName,
  isValidProjectName,
  type SQLEditorConnection,
} from "@/types";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  autoSQLEditorDatabaseRoute,
  extractDatabaseResourceName,
  extractInstanceResourceName,
  extractProjectResourceName,
  extractSavedQueryID,
  generateSimpleSelectAllStatement,
  getDatabaseEngine,
  getSheetStatement,
  isSavedQueryReadableV1,
  storageKeySqlEditorSidebarTab,
} from "@/utils";
import { parseStringToResource } from "@/utils/v1/databaseResource";
import { queryHistoryTabTitle } from "@/utils/v1/queryHistory";
import { useRequestDrawerHost } from "./RequestDrawerHost";
import { SQLEditorHomePage } from "./SQLEditorHomePage";

// Route-name set for the unsaved-changes leave guard. `router.beforeEach`
// is global, so this set scopes the prompt to navigations that actually
// leave the SQL Editor — internal SQL Editor route sync
// (`navigate.replace(...)` between saved query/database/instance modules)
// must not trigger it.
const SQL_EDITOR_MODULES = new Set<string>([
  SQL_EDITOR_HOME_MODULE,
  SQL_EDITOR_PROJECT_MODULE,
  SQL_EDITOR_INSTANCE_MODULE,
  SQL_EDITOR_DATABASE_MODULE,
  SQL_EDITOR_SAVED_QUERY_MODULE,
  SQL_EDITOR_QUERY_HISTORY_MODULE,
]);

// Fingerprint of a query-history draft tab's seeded statement + connection
// target. The "Opened from link" banner is dropped once this changes (edit,
// connection switch, or tab close).
const linkedDraftFingerprint = (tab: {
  statement: string;
  connection: { instance: string; database: string };
}) =>
  JSON.stringify([
    tab.statement,
    tab.connection.instance,
    tab.connection.database,
  ]);

const ASIDE_PANEL_TABS: readonly AsidePanelTab[] = [
  "SCHEMA",
  "SAVED_QUERY",
  "HISTORY",
  "ACCESS",
];

const GUIDED_QUERY_ROW_LIMIT = 50;

const connectionRouteKey = (
  route: Pick<ReactRoute, "name" | "params" | "query">
) =>
  JSON.stringify([
    route.name,
    route.params.project,
    route.params.instance,
    route.params.database,
    route.params.savedQuery,
    route.params.queryHistory,
    route.query.project,
    route.query[SQL_EDITOR_LANDING_QUERY_KEY],
    route.query[SQL_EDITOR_TAB_QUERY_KEY],
    route.query[PRODUCT_INTRO_QUERY_KEY],
    route.query[ACCESS_GRANT_DRAFT_QUERY_KEY],
    route.query.parent,
    route.query.schema,
    route.query.table,
  ]);

const routeOwnerKey = () => {
  const state = useAppStore.getState();
  return JSON.stringify([
    state.currentUser?.name,
    state.currentUser?.email,
    state.currentUser?.workspace,
    state.serverInfo?.workspace,
  ]);
};

/**
 * Owns the SQL Editor route bootstrap chain:
 *  - resolves explicit project and connection intent, retaining live tabs
 *    when returning from workspace Home to the same project.
 *  - hydrates the active tab from the URL: opens the saved query for
 *    `/projects/:project/savedQueries/:savedQuery`, or opens an instance/database
 *    connection for the `instances/:instance/databases/:database` form.
 *  - keeps the URL synced with the active tab's connection (tab state →
 *    `navigate.replace`), so reload restores the right surface.
 *  - restores the sidebar tab from localStorage (or the `?panel=`
 *    override) once `editorStore.projectContextReady` flips true.
 *  - renders `<SQLEditorHomePage>` once the user has permission for the
 *    matched route.
 */
export function SQLEditorRouteShell() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const connectionKey = connectionRouteKey(route);
  const workspaceLanding = isSqlEditorWorkspaceLandingRoute(route);
  const currentConnectionKeyRef = useRef(connectionKey);
  currentConnectionKeyRef.current = connectionKey;
  const handledConnectionKeyRef = useRef<string | undefined>(undefined);
  const ownedConnectionKeyRef = useRef<string | undefined>(undefined);
  const requestDrawerHost = useRequestDrawerHost();
  const setAsidePanelTab = useSQLEditorStore((s) => s.setAsidePanelTab);
  const maybeSwitchProject = useSQLEditorStore((s) => s.maybeSwitchProject);

  const projectContextReady = useSQLEditorEditorState(
    (s) => s.projectContextReady
  );
  const projectNameState = useSQLEditorEditorState((s) => s.project);
  const projectInQuery = route.query.project;
  const projectInParams = route.params.project;
  const explicitProject =
    typeof projectInQuery === "string" && projectInQuery.trim()
      ? `projects/${projectInQuery}`
      : typeof projectInParams === "string" && projectInParams
        ? `projects/${projectInParams}`
        : undefined;
  const localTabIntent =
    route.name === SQL_EDITOR_HOME_MODULE &&
    !explicitProject &&
    typeof route.query[SQL_EDITOR_TAB_QUERY_KEY] === "string" &&
    !!(route.query[SQL_EDITOR_TAB_QUERY_KEY] as string).trim();
  const invalidLocalTab =
    localTabIntent &&
    (!!projectNameState ||
      !getSQLEditorTabsState().tabsById.has(
        route.query[SQL_EDITOR_TAB_QUERY_KEY] as string
      ));
  const projectContextMatchesRoute =
    !explicitProject || explicitProject === projectNameState;
  const resolvedProject = useAppProject(
    workspaceLanding || invalidLocalTab
      ? ""
      : (explicitProject ?? projectNameState)
  );
  const project = isValidProjectName(resolvedProject.name)
    ? resolvedProject
    : undefined;

  // Keep the persisted result-row limit within the project's
  // query-data policy maximum (re-clamps if the policy lowers the cap).
  useClampResultRowsLimitToPolicy(
    workspaceLanding || invalidLocalTab ? "" : projectNameState
  );

  // ---- route admission and connection intent ---------------------------

  const cleanupRef = useRef<Promise<void> | undefined>(undefined);
  // Gate the URL ⇄ connection sync until the bootstrap chain completes.
  // Otherwise it fires on first render with empty store values (no tab
  // loaded yet), navigates the route to `SQL_EDITOR_HOME_MODULE`, and
  // clobbers the user's `/projects/.../databases/...` URL.
  const [bootstrapDone, setBootstrapDone] = useState(false);
  useEffect(() => {
    let active = true;
    const ownerKey = routeOwnerKey();
    const revision = getSQLEditorTabsState().localRevision;
    const routeIsCurrent = () =>
      active &&
      currentConnectionKeyRef.current === connectionKey &&
      routeOwnerKey() === ownerKey;
    const isCurrent = () =>
      routeIsCurrent() && getSQLEditorTabsState().localRevision === revision;
    const ownedRoute = ownedConnectionKeyRef.current === connectionKey;
    ownedConnectionKeyRef.current = undefined;
    if (workspaceLanding) {
      getSQLEditorTabsState().cancelProjectInitialization();
      handledConnectionKeyRef.current = connectionKey;
      setBootstrapDone(true);
      cleanupRef.current ??= cleanupLegacyPouchDatabases();
      return () => {
        active = false;
      };
    }
    if (ownedRoute) {
      // State-to-URL sync must not readmit and overwrite the live session.
      handledConnectionKeyRef.current = connectionKey;
      setBootstrapDone(true);
      return () => {
        active = false;
      };
    }
    setBootstrapDone(false);
    void (async () => {
      const editor = getSQLEditorEditorState();
      if (
        explicitProject &&
        explicitProject !== editor.project &&
        Array.from(getSQLEditorTabsState().tabsById.values()).some(
          (tab) =>
            tab.status !== "CLEAN" ||
            (!tab.savedQuery && !!tab.statement.trim())
        )
      ) {
        const accepted = window.confirm(
          `${t("sql-editor.tab.unsaved-changes")} ${t("common.leave-without-saving")}`
        );
        if (!isCurrent()) return;
        if (!accepted) {
          await navigate.replace({ name: SQL_EDITOR_HOME_MODULE });
          return;
        }
      }
      const localTabId = route.query[SQL_EDITOR_TAB_QUERY_KEY];
      if (
        route.name === SQL_EDITOR_HOME_MODULE &&
        !explicitProject &&
        typeof localTabId === "string"
      ) {
        if (
          !editor.project &&
          getSQLEditorTabsState().tabsById.has(localTabId)
        ) {
          getSQLEditorTabsState().setCurrentTabId(localTabId);
        } else {
          await navigate.replace({ name: SQL_EDITOR_HOME_MODULE });
          return;
        }
        if (routeIsCurrent()) {
          handledConnectionKeyRef.current = connectionKey;
          setBootstrapDone(true);
        }
        return;
      }
      const retainedSession =
        editor.projectContextReady && editor.project === explicitProject;
      let project = editor.project;
      if (!retainedSession) {
        getSQLEditorEditorState().setProjectContextReady(false);
        project = await initializeProject(isCurrent);
        if (!isCurrent()) return;
        cleanupRef.current ??= cleanupLegacyPouchDatabases();
        await cleanupRef.current;
        if (!isCurrent()) return;
        await getSQLEditorTabsState().initProject(project, isCurrent);
        if (!isCurrent()) return;
      }
      if (
        route.name === SQL_EDITOR_PROJECT_MODULE &&
        route.query[SQL_EDITOR_LANDING_QUERY_KEY] === "1"
      ) {
        getSQLEditorTabsState().setCurrentTabId("");
      } else {
        await initializeConnectionFromQuery(
          isCurrent,
          retainedSession,
          routeIsCurrent
        );
      }
      if (routeIsCurrent()) {
        handledConnectionKeyRef.current = connectionKey;
        if (!retainedSession)
          getSQLEditorEditorState().setProjectContextReady(true);
        setBootstrapDone(true);
      }
    })();
    return () => {
      active = false;
    };
  }, [connectionKey]);

  const initializeProject = async (isCurrent: () => boolean) => {
    let project = explicitProject ?? getSQLEditorEditorState().project;

    if (
      !explicitProject &&
      project === useAppStore.getState().serverInfo?.defaultProject
    ) {
      project = "";
    }

    const initializeSuccess = !!(await maybeSwitchProject(project, isCurrent));
    if (!initializeSuccess && isCurrent()) {
      getSQLEditorEditorState().setProject("");
    }
    return getSQLEditorEditorState().project;
  };

  const switchSavedQuery = async (
    sheetName: string,
    isCurrent: () => boolean
  ) => {
    const tabsState = getSQLEditorTabsState();
    const openedSheetTab = Array.from(tabsState.tabsById.values()).find(
      (t) => t.savedQuery === sheetName
    );
    const sheet = await useAppStore
      .getState()
      .getOrFetchSavedQueryByName(sheetName, false, isCurrent);
    if (!isCurrent()) return false;
    if (!sheet) {
      if (openedSheetTab) {
        tabsState.updateTab(openedSheetTab.id, {
          savedQuery: "",
          status: "DIRTY",
        });
      }
      return false;
    }
    if (!isSavedQueryReadableV1(sheet)) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.access-denied"),
      });
      return false;
    }
    const connection = openedSheetTab
      ? { ...openedSheetTab.connection }
      : await extractSavedQueryConnection(sheet);
    if (!isCurrent()) return false;
    const schema = route.query.schema;
    const table = route.query.table;
    const explicitScope =
      typeof schema === "string" || typeof table === "string";
    if (explicitScope) {
      delete connection.schema;
      delete connection.table;
      if (typeof schema === "string") connection.schema = schema;
      if (typeof table === "string" && table) {
        connection.table = table;
        connection.schema ??= "";
      }
    }
    if (openedSheetTab) {
      if (explicitScope) tabsState.updateTab(openedSheetTab.id, { connection });
      tabsState.setCurrentTabId(openedSheetTab.id);
      return true;
    }
    tabsState.addTab({
      connection,
      savedQuery: sheet.name,
      title: sheet.title,
      statement: getSheetStatement(sheet),
      status: "CLEAN",
    });
    return true;
  };

  const prepareSheet = async (isCurrent: () => boolean) => {
    if (route.name !== SQL_EDITOR_SAVED_QUERY_MODULE || !isCurrent())
      return false;
    const projectId = route.params.project;
    const sheetId = route.params.savedQuery;
    if (typeof projectId !== "string" || !projectId) return false;
    if (typeof sheetId !== "string" || !sheetId) return false;
    if (getSQLEditorEditorState().project !== `projects/${projectId}`) {
      await maybeSwitchProject(`projects/${projectId}`, isCurrent);
      if (!isCurrent()) return false;
    }
    return await switchSavedQuery(
      `projects/${projectId}/savedQueries/${sheetId}`,
      isCurrent
    );
  };

  const prepareConnectionParams = async ({
    sameProjectUpdate = false,
    canContinue = () => true,
  }: {
    sameProjectUpdate?: boolean;
    canContinue?: () => boolean;
  } = {}) => {
    const targetKey = connectionRouteKey(route);
    const isCurrent = () =>
      canContinue() && currentConnectionKeyRef.current === targetKey;
    if (!isCurrent()) return false;
    if (
      ![SQL_EDITOR_INSTANCE_MODULE, SQL_EDITOR_DATABASE_MODULE].includes(
        route.name as string
      )
    ) {
      return false;
    }
    const instanceId = route.params.instance;
    if (typeof instanceId !== "string" || !instanceId) return false;
    const projectId = route.params.project;
    if (typeof projectId !== "string" || !projectId) return false;
    // In-place route repair must not start an asynchronous project switch.
    if (
      sameProjectUpdate &&
      getSQLEditorEditorState().project !== `projects/${projectId}`
    )
      return false;
    if (
      sameProjectUpdate &&
      route.query[PRODUCT_INTRO_QUERY_KEY] !== RUN_QUERY_PRODUCT_INTRO
    ) {
      const tabsState = getSQLEditorTabsState();
      const connection = tabsState.tabsById.get(
        tabsState.currentTabId
      )?.connection;
      if (
        connection &&
        [
          `instances/${instanceId}`,
          `projects/${projectId}/instances/${instanceId}`,
        ].includes(connection.instance) &&
        (!route.query.parent || route.query.parent === connection.instance)
      ) {
        if (route.name === SQL_EDITOR_INSTANCE_MODULE && !connection.database)
          return true;
        if (
          route.name === SQL_EDITOR_DATABASE_MODULE &&
          connection.database ===
            `${connection.instance}/databases/${route.params.database}` &&
          (connection.schema ?? "") === (route.query.schema ?? "") &&
          (connection.table ?? "") === (route.query.table ?? "")
        )
          return true;
      }
    }

    if (route.name === SQL_EDITOR_INSTANCE_MODULE) {
      let instance = await useAppStore
        .getState()
        .fetchInstance(`instances/${instanceId}`);
      if (!isCurrent()) return false;
      if (!instance || !isValidInstanceName(instance.name)) {
        instance = await useAppStore
          .getState()
          .fetchInstance(`projects/${projectId}/instances/${instanceId}`);
      }
      if (!isCurrent()) return false;
      if (!instance || !isValidInstanceName(instance.name)) return false;
      const tabsState = getSQLEditorTabsState();
      const currentTab = tabsState.tabsById.get(tabsState.currentTabId);
      if (
        sameProjectUpdate &&
        currentTab?.connection.instance === instance.name &&
        !currentTab.connection.database
      )
        return true;
      tabsState.addTab({
        connection: {
          instance: instance.name,
          database: "",
        },
        mode: DEFAULT_SQL_EDITOR_TAB_MODE,
      });
      return true;
    }

    const databaseId = route.params.database;
    if (typeof databaseId !== "string" || !databaseId) return false;
    const workspaceParent = `instances/${instanceId}`;
    const projectParent = `projects/${projectId}/instances/${instanceId}`;
    const workspaceDatabase = `${workspaceParent}/databases/${databaseId}`;
    const projectDatabase = `${projectParent}/databases/${databaseId}`;
    const parent = route.query.parent;
    const candidateNames =
      parent === workspaceParent
        ? [workspaceDatabase]
        : parent === projectParent
          ? [projectDatabase]
          : [workspaceDatabase, projectDatabase];
    let database = await useAppStore
      .getState()
      .getOrFetchDatabaseByName(candidateNames[0]);
    if (!isCurrent()) return false;
    if (!isValidDatabaseName(database.name) && candidateNames.length > 1) {
      database = await useAppStore
        .getState()
        .getOrFetchDatabaseByName(candidateNames[1]);
    }
    if (!isCurrent()) return false;
    if (!isValidDatabaseName(database.name)) return false;
    if (
      sameProjectUpdate &&
      database.project !== getSQLEditorEditorState().project
    )
      return false;
    if (
      getSQLEditorEditorState().project !== database.project &&
      !(await maybeSwitchProject(database.project, isCurrent)) &&
      isCurrent()
    ) {
      getSQLEditorEditorState().setProject(database.project);
    }
    if (!isCurrent()) return false;
    const { instance } = extractDatabaseResourceName(database.name);
    const connection: SQLEditorConnection = {
      instance,
      database: database.name,
    };
    const schema = route.query.schema;
    const table = route.query.table;
    if (typeof schema === "string" && schema) {
      connection.schema = schema;
    }
    if (typeof table === "string" && table) {
      connection.table = table;
      connection.schema ??= "";
    }
    const isGuidedQuery =
      route.query[PRODUCT_INTRO_QUERY_KEY] === RUN_QUERY_PRODUCT_INTRO;
    let statement: string | undefined;
    if (isGuidedQuery && typeof table === "string" && table) {
      const metadata = await useAppStore
        .getState()
        .getOrFetchDatabaseMetadata({
          database: database.name,
          silent: true,
        })
        .catch(() => undefined);
      if (!isCurrent()) return false;
      const schemaName = typeof schema === "string" ? schema : "";
      const targetExists = metadata?.schemas.some(
        (schemaMetadata) =>
          schemaMetadata.name === schemaName &&
          schemaMetadata.tables.some(
            (tableMetadata) => tableMetadata.name === table
          )
      );
      if (targetExists) {
        statement = generateSimpleSelectAllStatement(
          getDatabaseEngine(database),
          schemaName,
          table,
          GUIDED_QUERY_ROW_LIMIT
        );
      }
    }
    const tabsState = getSQLEditorTabsState();
    const currentTab = tabsState.tabsById.get(tabsState.currentTabId);
    if (
      !isGuidedQuery &&
      (sameProjectUpdate || currentTab?.mode === "DATA_EXPLORER") &&
      currentTab &&
      currentTab.connection.instance === connection.instance &&
      currentTab.connection.database === connection.database &&
      (currentTab.connection.schema ?? "") === (connection.schema ?? "") &&
      currentTab.connection.table === connection.table
    ) {
      return true;
    }
    tabsState.addTab({
      connection,
      mode: DEFAULT_SQL_EDITOR_TAB_MODE,
      ...(statement ? { statement } : {}),
    });
    return true;
  };

  // Hydrates a query-history deep link
  // (`/sql-editor/projects/:project/queryHistories/:queryHistory`): fetches the
  // history and opens its statement in a new draft tab, seeding the connection
  // from the history's database when it is still accessible in the project. The
  // queryHistory URL is a one-shot entry point — once the draft tab is seeded,
  // the reactive `syncURL` effect rewrites the URL to the resulting
  // database/project route.
  const prepareQueryHistory = async (isCurrent: () => boolean) => {
    if (route.name !== SQL_EDITOR_QUERY_HISTORY_MODULE || !isCurrent())
      return false;
    const projectId = route.params.project;
    const queryHistoryId = route.params.queryHistory;
    if (typeof projectId !== "string" || !projectId) return false;
    if (typeof queryHistoryId !== "string" || !queryHistoryId) return false;

    const projectName = `projects/${projectId}`;
    if (getSQLEditorEditorState().project !== projectName) {
      await maybeSwitchProject(projectName, isCurrent);
      if (!isCurrent()) return false;
    }

    const historyName = `${projectName}/queryHistories/${queryHistoryId}`;
    const history = await useSQLEditorStore
      .getState()
      .fetchQueryHistory(historyName)
      .catch(() => undefined);
    if (!isCurrent()) return false;
    if (!history) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("sql-editor.query-history-not-found"),
      });
      return false;
    }

    // Resolve the connection from the history's database. Leave it empty (a
    // statement-only draft) and warn when the database is gone or no longer
    // belongs to this project.
    let connection: { instance: string; database: string } | undefined;
    if (isValidDatabaseName(history.database)) {
      const database = await useAppStore
        .getState()
        .getOrFetchDatabaseByName(history.database);
      if (!isCurrent()) return false;
      if (
        isValidDatabaseName(database.name) &&
        database.project === projectName
      ) {
        const { instance } = extractDatabaseResourceName(database.name);
        connection = { instance, database: database.name };
      } else {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("sql-editor.unable-to-connect-database", {
            name: history.database,
          }),
        });
      }
    }

    const tab = getSQLEditorTabsState().addTab(
      {
        title: queryHistoryTabTitle(history),
        statement: history.statement,
        ...(connection ? { connection } : {}),
      },
      /* beside */ true
    );

    // Surface the history in the sidebar: remember it (and its draft tab's
    // baseline) for the "Opened from link" section and force the HISTORY panel
    // open. `setAsidePanelTab` here wins over the localStorage restore that the
    // `project-context-ready` event schedules (`restoreLastVisitedSidebarTab`
    // also prefers HISTORY while a linked history is set, covering either
    // ordering).
    useSQLEditorStore.getState().setLinkedQueryHistory(history, {
      tabId: tab.id,
      baseline: linkedDraftFingerprint(tab),
    });
    setAsidePanelTab("HISTORY");
    return true;
  };

  const initializeConnectionFromQuery = async (
    isCurrent: () => boolean,
    sameProjectUpdate: boolean,
    routeIsCurrent: () => boolean
  ) => {
    if (await prepareQueryHistory(isCurrent)) return;
    if (!isCurrent()) return;
    if (await prepareSheet(isCurrent)) return;
    if (!isCurrent()) return;
    const connectionReady = await prepareConnectionParams({
      sameProjectUpdate,
      canContinue: isCurrent,
    });
    if (!routeIsCurrent()) return;
    const key = route.query[ACCESS_GRANT_DRAFT_QUERY_KEY];
    if (route.name === SQL_EDITOR_DATABASE_MODULE && typeof key === "string") {
      await openAccessGrantDraft(key, connectionReady, routeIsCurrent);
      if (routeIsCurrent()) clearAccessGrantDraftKey(key);
    }
  };

  const clearAccessGrantDraftKey = (key: string) => {
    const currentRoute = router.currentRoute.value;
    if (currentRoute.query[ACCESS_GRANT_DRAFT_QUERY_KEY] !== key) return;
    void navigate.replace({
      name: currentRoute.name,
      params: currentRoute.params,
      query: omit(currentRoute.query, ACCESS_GRANT_DRAFT_QUERY_KEY),
    });
  };

  const openAccessGrantDraft = async (
    key: string,
    connectionReady: boolean,
    isCurrent: () => boolean
  ) => {
    if (!isCurrent()) return;
    let draft;
    try {
      draft = consumeAccessGrantDraft(key);
    } catch {
      draft = undefined;
    }
    const tabsState = getSQLEditorTabsState();
    const database = tabsState.tabsById.get(tabsState.currentTabId)?.connection
      .database;
    if (
      !connectionReady ||
      !draft ||
      draft.project !== getSQLEditorEditorState().project ||
      draft.sourceDatabase !== database ||
      !requestDrawerHost
    ) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("sql-editor.access-request-draft-unavailable"),
      });
      return;
    }
    let opened = false;
    if (draft.kind === "requestRole") {
      const project = await useAppStore
        .getState()
        .getOrFetchProjectByName(draft.project)
        .catch(() => undefined);
      const resources = draft.resources.map(parseStringToResource);
      if (
        isCurrent() &&
        project?.name === draft.project &&
        project.allowRequestRole &&
        !project.allowJustInTimeAccess &&
        resources.every((resource) => resource?.databaseFullName) &&
        router.currentRoute.value.query[ACCESS_GRANT_DRAFT_QUERY_KEY] === key
      ) {
        const app = useAppStore.getState();
        opened = requestDrawerHost.openRequestRoleSheet({
          project,
          requiredPermissions: draft.requiredPermissions,
          initialRole: getDefaultQueryRole(
            app.roleList,
            draft.requiredPermissions,
            app.hasInstanceFeature(PlanFeature.FEATURE_CUSTOM_ROLES)
          ),
          initialDatabaseResources: resources as NonNullable<
            (typeof resources)[number]
          >[],
        });
      }
    } else {
      opened = requestDrawerHost.openAccessGrantDrawer({
        query: draft.statement,
        targets: draft.targets,
        ...(draft.schema ? { schema: draft.schema } : {}),
        ...(draft.container ? { container: draft.container } : {}),
        ...(draft.unmask !== undefined ? { unmask: draft.unmask } : {}),
        ...(draft.reason !== undefined ? { reason: draft.reason } : {}),
      });
    }
    if (opened) {
      markDeniedQueryRequestDraftDelivered(key);
    } else {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("sql-editor.access-request-draft-unavailable"),
      });
    }
  };

  // ---- URL ⇄ connection sync (reactive) --------------------------------

  // Subscribe to each Zustand field; the effect below fires whenever any
  // changes. The dependency array does the multi-source coalescing.
  const projName = useSQLEditorEditorState((s) => s.project);
  const sheetName = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.savedQuery
  );
  const instanceName = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.instance
  );
  const dbName = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.database
  );
  const schema = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.schema
  );
  const table = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.table
  );
  const activeTabId = useSQLEditorTabState((s) => s.currentTabId);

  useEffect(() => {
    // Skip until bootstrap is done — see the `bootstrapDone` declaration.
    if (
      !bootstrapDone ||
      workspaceLanding ||
      handledConnectionKeyRef.current !== connectionKey
    )
      return;
    let active = true;
    const tabs = getSQLEditorTabsState();
    const tab = tabs.tabsById.get(tabs.currentTabId);
    void syncURL(
      {
        projName: getSQLEditorEditorState().project,
        sheetName: tab?.savedQuery,
        instanceName: tab?.connection.instance,
        dbName: tab?.connection.database,
        schema: tab?.connection.schema,
        table: tab?.connection.table,
      },
      () => active
    );
    return () => {
      active = false;
    };
    // The route navigation reads stores again at fire time, so capturing
    // these as deps is sufficient — we don't need full closures over them.
  }, [
    bootstrapDone,
    connectionKey,
    projName,
    sheetName,
    instanceName,
    dbName,
    schema,
    table,
    activeTabId,
  ]);

  const replaceSyncedURL = (target: Exclude<RouteTarget, string>) => {
    ownedConnectionKeyRef.current = connectionRouteKey({
      name: target.name,
      params: target.params ?? {},
      query: target.query ?? {},
    });
    return navigate.replace(target);
  };

  const syncURL = async (
    vals: {
      projName: string;
      sheetName: string | undefined;
      instanceName: string | undefined;
      dbName: string | undefined;
      schema: string | undefined;
      table: string | undefined;
    },
    canContinue: () => boolean
  ) => {
    const currentRoute = router.currentRoute.value;
    if (workspaceLanding || isSqlEditorWorkspaceLandingRoute(currentRoute))
      return;
    const ownerKey = routeOwnerKey();
    const isCurrent = () =>
      canContinue() &&
      currentConnectionKeyRef.current === connectionKey &&
      routeOwnerKey() === ownerKey;
    if (!isCurrent()) return;
    const query = omit(
      currentRoute.query,
      "filter",
      "parent",
      "project",
      "schema",
      "database",
      "table",
      "panel",
      SQL_EDITOR_LANDING_QUERY_KEY,
      SQL_EDITOR_TAB_QUERY_KEY,
      ACCESS_GRANT_DRAFT_QUERY_KEY
    ) as Record<string, string>;

    const tabsState = getSQLEditorTabsState();
    const currentTab = tabsState.tabsById.get(tabsState.currentTabId);

    if (
      currentRoute.name === SQL_EDITOR_DATABASE_MODULE &&
      !vals.sheetName &&
      !vals.dbName &&
      !currentTab
    ) {
      return;
    }

    if (vals.sheetName) {
      const sheet = useAppStore.getState().getSavedQueryByName(vals.sheetName);
      if (sheet) {
        if (vals.schema) query.schema = vals.schema;
        if (vals.table) {
          query.table = vals.table;
          query.schema = vals.schema ?? "";
        }
        await replaceSyncedURL({
          name: SQL_EDITOR_SAVED_QUERY_MODULE,
          params: {
            project: extractProjectResourceName(sheet.project),
            savedQuery: extractSavedQueryID(sheet.name),
          },
          query,
        });
        return;
      } else {
        tabsState.updateCurrentTab({
          savedQuery: "",
          status: "DIRTY",
        });
      }
    }
    if (vals.dbName && isValidDatabaseName(vals.dbName)) {
      const database = await useAppStore
        .getState()
        .getOrFetchDatabaseByName(vals.dbName);
      if (!isCurrent()) return;
      // The app-store getter returns the `unknownDatabase` fallback (rather
      // than throwing) when the database can't be resolved — deleted or
      // permission revoked. Skip navigation in that case so we don't rewrite
      // the URL to a bogus `projects/-1/instances/-1/databases/-1` route;
      // fall through to the instance / default sync instead.
      if (isValidDatabaseName(database.name)) {
        if (vals.schema) query.schema = vals.schema;
        if (vals.table) {
          query.table = vals.table;
          query.schema = vals.schema ?? "";
        }
        const route = autoSQLEditorDatabaseRoute(database);
        await replaceSyncedURL({
          ...route,
          query,
        });
        return;
      }
    }
    if (vals.instanceName && isValidInstanceName(vals.instanceName)) {
      if (vals.table) {
        query.table = vals.table;
        query.schema = vals.schema ?? "";
      }
      await replaceSyncedURL({
        name: SQL_EDITOR_INSTANCE_MODULE,
        params: {
          project: extractProjectResourceName(
            getSQLEditorEditorState().project
          ),
          instance: extractInstanceResourceName(vals.instanceName),
        },
        query,
      });
      return;
    }
    if (vals.projName && isValidProjectName(vals.projName)) {
      await replaceSyncedURL({
        name: SQL_EDITOR_PROJECT_MODULE,
        params: {
          project: extractProjectResourceName(vals.projName),
        },
        query,
      });
      return;
    }
    await replaceSyncedURL({
      name: SQL_EDITOR_HOME_MODULE,
      ...(currentTab
        ? { query: { [SQL_EDITOR_TAB_QUERY_KEY]: currentTab.id } }
        : {}),
    });
  };

  // ---- dismiss "Opened from link" when its draft tab diverges -----------

  const linkedQueryHistory = useSQLEditorStore((s) => s.linkedQueryHistory);
  const linkedQueryHistoryTabId = useSQLEditorStore(
    (s) => s.linkedQueryHistoryTabId
  );
  const linkedQueryHistoryBaseline = useSQLEditorStore(
    (s) => s.linkedQueryHistoryBaseline
  );
  const linkedTabFingerprint = useSQLEditorTabState((s) => {
    if (!linkedQueryHistoryTabId) return undefined;
    const tab = s.tabsById.get(linkedQueryHistoryTabId);
    return tab ? linkedDraftFingerprint(tab) : undefined;
  });
  useEffect(() => {
    if (!linkedQueryHistory || !linkedQueryHistoryBaseline) return;
    // Drop the banner once the seeded draft diverges from its baseline — the
    // user edited the statement, switched the connection, or closed the tab
    // (fingerprint becomes undefined). It matches at seed time, so this won't
    // fire on load.
    if (linkedTabFingerprint !== linkedQueryHistoryBaseline) {
      useSQLEditorStore.getState().setLinkedQueryHistory(undefined);
    }
  }, [linkedQueryHistory, linkedQueryHistoryBaseline, linkedTabFingerprint]);

  // Running a query consumes the deep-link context — drop the "Opened from
  // link" banner on the first execution (saved query or terminal).
  useEffect(() => {
    const off = sqlEditorEvents.on("query-executed", () => {
      if (useSQLEditorStore.getState().linkedQueryHistory) {
        useSQLEditorStore.getState().setLinkedQueryHistory(undefined);
      }
    });
    return () => {
      off();
    };
  }, []);

  // ---- sidebar tab restore (after project context ready) ----------------

  useEffect(() => {
    const off = sqlEditorEvents.on(
      "project-context-ready",
      ({ data: { project } }) => {
        if (!project) return;
        requestAnimationFrame(() => restoreLastVisitedSidebarTab(project));
      }
    );
    return () => {
      off();
    };
  }, []);

  const sidebarRestoredProjectRef = useRef("");
  const restoreLastVisitedSidebarTab = (project: string) => {
    // A query-history deep link forces the HISTORY panel open, ahead of the
    // `?panel=` override and the localStorage default.
    if (useSQLEditorStore.getState().linkedQueryHistory) {
      setAsidePanelTab("HISTORY");
      sidebarRestoredProjectRef.current = project;
      return;
    }

    let stored: AsidePanelTab | undefined;
    try {
      const raw = window.localStorage.getItem(
        storageKeySqlEditorSidebarTab(project)
      );
      if (raw) {
        const parsed = JSON.parse(raw);
        if (
          typeof parsed === "string" &&
          ASIDE_PANEL_TABS.includes(parsed as AsidePanelTab)
        ) {
          stored = parsed as AsidePanelTab;
        }
      }
    } catch {
      // ignore — fall back to default
    }

    const defaultTab =
      router.currentRoute.value.name === SQL_EDITOR_DATABASE_MODULE
        ? "SCHEMA"
        : "SAVED_QUERY";
    const fallbackTab = stored ?? defaultTab;

    const panelQuery = router.currentRoute.value.query.panel;
    if (typeof panelQuery === "string" && panelQuery) {
      const raw = panelQuery.toUpperCase();
      // Pre-rename links used ?panel=worksheet.
      const tab = (raw === "WORKSHEET" ? "SAVED_QUERY" : raw) as AsidePanelTab;
      setAsidePanelTab(ASIDE_PANEL_TABS.includes(tab) ? tab : fallbackTab);
    } else {
      setAsidePanelTab(fallbackTab);
    }
    sidebarRestoredProjectRef.current = project;
  };

  // Persist sidebar tab changes back to localStorage (debounced).
  const asidePanelTab = useSQLEditorStore((s) => s.asidePanelTab);
  const persistSidebarRef = useRef(
    debounce((project: string, tab: AsidePanelTab) => {
      try {
        window.localStorage.setItem(
          storageKeySqlEditorSidebarTab(project),
          JSON.stringify(tab)
        );
      } catch {
        // ignore
      }
    }, 100)
  );
  useEffect(() => {
    if (!isValidProjectName(projectNameState)) return;
    if (sidebarRestoredProjectRef.current !== projectNameState) return;
    persistSidebarRef.current(projectNameState, asidePanelTab);
  }, [asidePanelTab, projectNameState]);

  // ---- unsaved-tabs guard -----------------------------------------------

  useEffect(() => {
    const dirtyMsg = () =>
      `${t("sql-editor.tab.unsaved-changes")} ${t("common.leave-without-saving")}`;
    const findDirtyTab = () => {
      const tabsState = getSQLEditorTabsState();
      for (const persisted of tabsState.openTmpTabList) {
        const tab = tabsState.tabsById.get(persisted.id);
        if (
          tab &&
          (tab.status !== "CLEAN" ||
            (!tab.savedQuery && !!tab.statement.trim()))
        )
          return tab;
      }
      return undefined;
    };
    const handler = (e: BeforeUnloadEvent) => {
      const dirty = findDirtyTab();
      if (!dirty) return;
      e.returnValue = dirtyMsg();
      return e.returnValue;
    };
    window.addEventListener("beforeunload", handler);
    // `router.beforeEach` is a global hook — it fires on every navigation
    // while the SQL Editor shell is mounted, including the internal
    // `navigate.replace(...)` calls used to sync the URL with the current
    // connection. Without scoping, every internal route sync would prompt
    // the user when any tab is dirty, an annoying loop. Only prompt when
    // the destination route is OUTSIDE the SQL Editor module.
    const removeGuard = router.beforeEach((to, _from, next) => {
      const stayingInSqlEditor = SQL_EDITOR_MODULES.has(to.name as string);
      if (stayingInSqlEditor) {
        next();
        return;
      }
      const dirty = findDirtyTab();
      if (dirty && !window.confirm(dirtyMsg())) {
        next(false);
        return;
      }
      next();
    });
    return () => {
      window.removeEventListener("beforeunload", handler);
      removeGuard();
    };
  }, [t]);

  // ---- permission gate (children-style) --------------------------------

  // Use the underlying permission hooks directly instead of the
  // `RoutePermissionGuardShell` + `createPortal(target)` pattern. The
  // shell-with-portal flow toggled `target` between `null` and the real
  // DOM ref on every `route.fullPath` change (its internal `useEffect`
  // chain calls `onReady(null)` then `onReady(targetRef.current)`),
  // which **unmounted and remounted `<SQLEditorHomePage />` on every
  // tab switch / connection change** — wiping React state in
  // ResultPanel, Monaco editor, and the auto-run effect chain. That
  // showed up as: tab switches blanking the whole page, the Run button
  // staying disabled (re-mounted tab had empty `currentTab.statement`),
  // and PENDING contexts never advancing because `<DatabaseQueryContext>`
  // was unmounted before its auto-run `useEffect` fired.
  //
  // Rendering `<SQLEditorHomePage />` as a stable child of this branch
  // keeps the React tree mounted across SQL Editor sub-route changes;
  // only `useCurrentRoute()` refreshes inside it.
  const permissions = route.requiredPermissions;
  const permissionReady = usePermissionDataReady(project);
  const { missedBasicPermissions, missedPermissions, permitted } =
    useComponentPermissionState({
      permissions,
      project,
      checkBasicWorkspacePermissions: true,
    });

  // The SQL Editor home route is where a project-scoped user chooses the
  // project whose IAM policy grants access. Do not require workspace-level
  // editor permissions before showing that selector.
  if (
    workspaceLanding ||
    (!project &&
      route.name === SQL_EDITOR_HOME_MODULE &&
      bootstrapDone &&
      !invalidLocalTab)
  ) {
    return (
      <div className="h-full min-h-0 flex flex-col">
        <SQLEditorHomePage />
      </div>
    );
  }

  if (
    (!project && route.name === SQL_EDITOR_HOME_MODULE && !bootstrapDone) ||
    invalidLocalTab ||
    !projectContextMatchesRoute ||
    !projectContextReady ||
    !permissionReady
  ) {
    return (
      <div className="flex items-center justify-center h-screen">
        <span role="status" className="text-control-light">
          {t("common.loading")}
        </span>
      </div>
    );
  }

  if (!permitted) {
    return (
      <PermissionDeniedFallback
        missedBasicPermissions={missedBasicPermissions}
        missedPermissions={missedPermissions}
        project={project}
        className="m-6"
        path={route.fullPath}
        enableRequestRole
      />
    );
  }

  return (
    <div className="h-full min-h-0 flex flex-col">
      <SQLEditorHomePage />
    </div>
  );
}

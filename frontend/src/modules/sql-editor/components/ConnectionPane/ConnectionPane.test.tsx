import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { SQLEditorTreeNode } from "@/types";
import type { RunSelection } from "./actions";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const mocks = vi.hoisted(() => {
  const tabStore = {
    localRevision: 0,
    supportBatchMode: true,
    isInBatchMode: false,
    currentTab: {
      id: "t-1",
      mode: "SAVED_QUERY" as const,
      title: "Untitled",
      connection: { database: "", instance: "" },
      batchQueryContext: {
        databases: [] as string[],
        databaseGroups: [] as string[],
      },
    } as {
      id: string;
      mode: string;
      title: string;
      savedQuery?: string;
      statement?: string;
      treeState?: { database: string; keys: string[] };
      connection: { database: string; instance: string };
      batchQueryContext: { databases: string[]; databaseGroups: string[] };
    },
    updateBatchQueryContext: vi.fn(),
    setCurrentTabId: vi.fn(),
    updateTab: vi.fn(),
  };
  const editorStore = {
    project: "projects/p",
    projectContextReady: true,
    allowAdmin: false,
  };
  // Plan-feature flags consumed via `useSQLEditorFeature`. Default ON for
  // render-path tests; individual tests flip to false to exercise gating.
  const features = { batchQuery: true, databaseGroups: true };
  const uiStore = {
    showConnectionPanel: true,
    asidePanelTab: "SCHEMA",
    setAsidePanelTab: vi.fn(),
    maybeUpdateSavedQuery: vi.fn(),
  };
  const databaseStore = {
    batchGetOrFetchDatabases: vi.fn().mockResolvedValue([]),
    getDatabaseByName: vi.fn(() => undefined),
    getOrFetchDatabaseByName: vi.fn().mockResolvedValue(undefined),
  };
  const project = {
    name: "projects/p",
    title: "Project One",
  };
  const treeStore = {
    state: "READY" as "LOADING" | "READY" | "UNSET",
    nodeKeysByTarget: vi.fn(() => []),
  };
  const appStore = {
    getSavedQueryByName: (name: string) => ({ name }),
    projectsByName: { [project.name]: project },
    projectPoliciesByName: {},
    hasFeature: () => false,
    hasProjectPermission: vi.fn((_project: unknown, _permission: string) => false),
    notify: vi.fn(),
    fetchInstance: vi.fn(async () => undefined),
    fetchDBGroup: vi.fn(),
    listDBGroupsForProject: vi.fn(async () => []),
    dbGroupsByName: {} as Record<string, unknown>,
    environmentList: [
      {
        name: "environments/prod",
        title: "Prod",
        color: "",
        tags: {},
      },
    ],
    getEnvironmentByName: vi.fn((name: string) => ({
      name,
      title: name.split("/").pop() ?? name,
      color: "",
      tags: {},
    })),
    getDatabaseByName: vi.fn((name: string) => ({
      name,
      project: project.name,
      instanceResource: { engine: 0, title: "", name: "" },
    })),
    getOrFetchDatabaseByName: vi.fn(async (name: string) => ({ name })),
    batchGetOrFetchDatabases: vi.fn().mockResolvedValue([]),
    fetchDatabases: vi
      .fn()
      .mockResolvedValue({ databases: [], nextPageToken: "" }),
    databasesByName: {} as Record<string, unknown>,
  };
  const prepareDatabases = vi.fn().mockResolvedValue(undefined);
  const searchParams = {
    query: "",
    scopes: [] as { id: string; value: string }[],
  };
  const currentUser = { email: "u@b.com" };
  return {
    tabStore,
    editorStore,
    features,
    uiStore,
    databaseStore,
    project,
    treeStore,
    prepareDatabases,
    searchParams,
    appStore,
    currentUser,
    pushNotification: vi.fn(),
  };
});

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useSQLEditorAllowAdmin: () => false,
  // FEATURE_BATCH_QUERY === 1, FEATURE_DATABASE_GROUPS === 2 (see the
  // subscription_service_pb mock below).
  useSQLEditorFeature: (feature: number) =>
    feature === 1 ? mocks.features.batchQuery : mocks.features.databaseGroups,
}));

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => mocks.currentUser,
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: () => mocks.project,
}));

vi.mock("@/hooks/useAppDatabase", () => ({
  useAppDatabase: (name: string) => ({
    name,
    instanceResource: { engine: 0, title: "", name: "" },
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: unknown) => unknown) => selector(mocks.appStore),
    { getState: () => mocks.appStore, subscribe: () => () => {} }
  ),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSupportBatchMode: () => mocks.tabStore.supportBatchMode,
  useIsInBatchMode: () => mocks.tabStore.isInBatchMode,
  useCurrentSQLEditorTab: () => mocks.tabStore.currentTab,
  getSQLEditorTabsState: () => ({
    localRevision: mocks.tabStore.localRevision,
    updateBatchQueryContext: mocks.tabStore.updateBatchQueryContext,
    setCurrentTabId: mocks.tabStore.setCurrentTabId,
    updateTab: mocks.tabStore.updateTab,
    currentTabId: mocks.tabStore.currentTab?.id ?? "",
    tabsById: new Map(
      mocks.tabStore.currentTab
        ? [[mocks.tabStore.currentTab.id, mocks.tabStore.currentTab]]
        : []
    ),
  }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => mocks.editorStore,
  useSQLEditorEditorState: (
    selector: (s: { project: string; projectContextReady: boolean }) => unknown
  ) =>
    selector({
      project: mocks.editorStore.project,
      projectContextReady: mocks.editorStore.projectContextReady,
    }),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign((
    selector: (s: {
      setShowConnectionPanel: (v: boolean) => void;
      treeState: string;
      setTreeState: (state: string) => void;
      treeNodeKeysByTarget: () => string[];
    }) => unknown
  ) =>
    selector({
      setShowConnectionPanel: (next: boolean) => {
        mocks.uiStore.showConnectionPanel = next;
      },
      treeState: mocks.treeStore.state,
      setTreeState: (state: string) => {
        mocks.treeStore.state = state as typeof mocks.treeStore.state;
      },
      treeNodeKeysByTarget: mocks.treeStore.nodeKeysByTarget,
    }), { getState: () => mocks.uiStore }),
}));

vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: {
    emit: vi.fn(),
    on: vi.fn(() => () => {}),
  },
}));

vi.mock("@/types", () => ({
  instanceOfSQLEditorTreeNode: () => true,
  isConnectableSQLEditorTreeNode: () => true,
  isValidDatabaseGroupName: () => true,
  isValidDatabaseName: (name: string) => !!name,
  isValidProjectName: () => true,
  UNKNOWN_ENVIRONMENT_NAME: "environments/-1",
  NULL_ENVIRONMENT_NAME: "environments/-",
  unknownEnvironment: () => ({
    name: "environments/-1",
    title: "Unknown",
    color: "",
    tags: {},
  }),
}));

vi.mock("@/types/proto-es/v1/instance_service_pb", async (importOriginal) => ({
  ...(await importOriginal<
    typeof import("@/types/proto-es/v1/instance_service_pb")
  >()),
  DataSourceType: { ADMIN: 1, READ_ONLY: 2 },
}));

vi.mock(
  "@/types/proto-es/v1/subscription_service_pb",
  async (importOriginal) => ({
    ...(await importOriginal<
      typeof import("@/types/proto-es/v1/subscription_service_pb")
    >()),
    PlanFeature: {
      FEATURE_BATCH_QUERY: 1,
      FEATURE_DATABASE_GROUPS: 2,
      FEATURE_ENVIRONMENT_TIERS: 3,
    },
    PlanType: { FREE: 0, TEAM: 1, ENTERPRISE: 3 },
  })
);

vi.mock(
  "@/types/proto-es/v1/database_group_service_pb",
  async (importOriginal) => ({
    ...(await importOriginal<
      typeof import("@/types/proto-es/v1/database_group_service_pb")
    >()),
    DatabaseGroupView: { FULL: 2 },
  })
);

vi.mock("@/utils", () => ({
  instanceV1HasAlterSchema: () => false,
  isSavedQueryReadableV1: () => true,
  isSavedQueryWritableV1: () => true,
  extractDatabaseResourceName: (n: string) => ({
    instance: "instances/x",
    databaseName: n.split("/").pop() ?? "",
  }),
  getConnectionForSQLEditorTab: () => ({ database: undefined }),
  getInstanceResource: () => ({ engine: "MYSQL" }),
  getValueFromSearchParams: (
    params: { scopes: { id: string; value: string }[] },
    id: string
  ) => params.scopes.find((scope) => scope.id === id)?.value ?? "",
  getValuesFromSearchParams: () => [],
  instanceV1Name: (i: { title: string }) => i.title,
}));

vi.mock("@/components/InstanceForm/constants", () => ({
  EngineIconPath: { MYSQL: "/mysql.svg" },
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => null,
}));

vi.mock("@/components/EngineIcon", () => ({ EngineIcon: () => null }));

vi.mock("@/components/ui/feature-modal", () => ({
  FeatureModal: ({ open, feature }: { open: boolean; feature: unknown }) =>
    open && feature ? <div data-testid="feature-modal" /> : null,
}));

vi.mock("@/components/ui/radio-group", () => ({
  RadioGroup: ({ children, disabled }: React.ComponentProps<"fieldset">) => (
    <fieldset data-testid="radio-group" disabled={disabled}>
      {children}
    </fieldset>
  ),
  RadioGroupItem: ({ children }: { children?: React.ReactNode }) => (
    <label>{children}</label>
  ),
}));

vi.mock("@/components/ui/separator", () => ({
  Separator: () => <hr data-testid="separator" />,
}));

vi.mock("@/components/AdvancedSearch", () => ({
  AdvancedSearch: () => <div data-testid="advanced-search" />,
  emptySearchParams: () => mocks.searchParams,
}));

vi.mock("@/components/useCommonSearchScopeOptions", () => ({
  useCommonSearchScopeOptions: () => [],
}));

vi.mock("@/components/ui/tabs", () => ({
  Tabs: ({
    value,
    onValueChange,
    children,
  }: {
    value: string;
    onValueChange: (v: string) => void;
    children: React.ReactNode;
  }) => (
    <div
      data-testid="tabs"
      data-value={value}
      onClick={(e) => {
        const t = (e.target as HTMLElement).dataset.tabValue;
        if (t) onValueChange(t);
      }}
    >
      {children}
    </div>
  ),
  TabsList: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  TabsTrigger: ({
    value,
    children,
    disabled,
  }: {
    value: string;
    children: React.ReactNode;
    disabled?: boolean;
  }) => (
    <button
      type="button"
      data-testid={`tab-trigger-${value}`}
      data-tab-value={value}
      disabled={disabled}
    >
      {children}
    </button>
  ),
  TabsPanel: ({
    value,
    children,
  }: {
    value: string;
    children: React.ReactNode;
  }) => <div data-testid={`tab-panel-${value}`}>{children}</div>,
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

const databaseNode = {
  key: "target",
  meta: {
    type: "database",
    target: { name: "instances/x/databases/c", project: "projects/p" },
  },
} as SQLEditorTreeNode<"database">;

vi.mock("@/components/ui/tree", () => ({
  Tree: ({ data, renderNode }: {
    data: unknown[];
    renderNode: (props: unknown) => ReactElement;
  }) => (
    <div data-testid="tree" data-len={data.length}>
      {mocks.tabStore.currentTab?.savedQuery &&
        renderNode({ node: { data: { data: databaseNode }, level: 0 } })}
    </div>
  ),
}));

vi.mock("@/app/router", () => ({ router: {} }));

vi.mock("./ConnectionContextMenu", async () => {
  const { useConnectionMenu } = await import("./actions");
  return {
    ConnectionContextMenu: ({ runSelection }: { runSelection: RunSelection }) => {
      const { handleSelect } = useConnectionMenu(databaseNode, runSelection);
      return (
        <button
          type="button"
          data-testid="context-menu"
          onClick={() => handleSelect("connect")}
        />
      );
    },
  };
});

vi.mock("@/components/DatabaseGroupTable", () => ({
  DatabaseGroupTable: ({ onRowClick, onSelectedDatabaseGroupNamesChange }: {
    onRowClick: (event: unknown, group: { name: string }) => void;
    onSelectedDatabaseGroupNamesChange?: (names: string[]) => void;
  }) => (
    <>
      <button
        type="button"
        data-testid="check-group"
        disabled={!onSelectedDatabaseGroupNamesChange}
        onClick={() => onSelectedDatabaseGroupNamesChange?.(["projects/p/databaseGroups/g"])}
      />
      {["g", "other"].map((group) => (
        <button
          type="button"
          key={group}
          data-testid="db-group-table"
          onClick={(event) => onRowClick(event, { name: `projects/p/databaseGroups/${group}` })}
        />
      ))}
    </>
  ),
}));

vi.mock("./DatabaseGroupTag", () => ({
  DatabaseGroupTag: () => <div data-testid="db-group-tag" />,
}));

vi.mock("./DatabaseHoverPanel/DatabaseHoverPanel", () => ({
  DatabaseHoverPanel: () => <div data-testid="hover-panel" />,
}));

vi.mock("./DatabaseHoverPanel/hover-state", () => ({
  HoverStateProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useHoverState: () => ({
    state: undefined,
    position: { x: 0, y: 0 },
    setPosition: vi.fn(),
    update: vi.fn(),
  }),
  useProvideHoverState: () => ({
    state: undefined,
    position: { x: 0, y: 0 },
    setPosition: vi.fn(),
    update: vi.fn(),
  }),
}));

vi.mock("./TreeNode/Label", () => ({
  Label: () => <div data-testid="tree-node-label" />,
}));

vi.mock("./tree", () => ({
  useSQLEditorTreeByEnvironment: () => ({
    tree: [],
    expandedState: { initialized: true, expandedKeys: [] },
    setExpandedKeys: vi.fn(),
    buildTree: vi.fn(),
    prepareDatabases: mocks.prepareDatabases,
    fetchDatabases: vi.fn().mockResolvedValue(undefined),
    fetchDataState: { loading: false },
  }),
}));

let ConnectionPane: typeof import("./ConnectionPane").ConnectionPane;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: (next = element) => {
      act(() => {
        root.render(next);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.appStore.fetchDBGroup.mockReset();
  mocks.appStore.batchGetOrFetchDatabases.mockReset().mockResolvedValue([]);
  mocks.editorStore.project = mocks.project.name;
  mocks.editorStore.projectContextReady = true;
  mocks.appStore.hasProjectPermission.mockReturnValue(false);
  mocks.uiStore.showConnectionPanel = true;
  // Reset feature flags default to true for render-path tests.
  mocks.features.batchQuery = true;
  mocks.features.databaseGroups = true;
  mocks.tabStore.supportBatchMode = true;
  mocks.tabStore.localRevision = 0;
  mocks.tabStore.isInBatchMode = false;
  mocks.tabStore.currentTab = {
    id: "t-1",
    mode: "SAVED_QUERY",
    title: "Untitled",
    connection: { database: "", instance: "" },
    batchQueryContext: { databases: [], databaseGroups: [] },
  };
  mocks.searchParams.query = "";
  mocks.searchParams.scopes = [];
  ({ ConnectionPane } = await import("./ConnectionPane"));
});

describe("ConnectionPane", () => {
  test.each(["row", "context menu"])(
    "locks batch controls during a pending %s switch and releases them on failure",
    async (source) => {
      const databases = ["instances/x/databases/a", "instances/x/databases/b"];
      mocks.tabStore.isInBatchMode = true;
      mocks.tabStore.currentTab.savedQuery = "projects/p/savedQueries/q";
      mocks.tabStore.currentTab.connection = {
        instance: "instances/x",
        database: databases[0],
      };
      mocks.tabStore.currentTab.batchQueryContext.databases = databases;
      const pending = Promise.withResolvers<undefined>();
      mocks.uiStore.maybeUpdateSavedQuery.mockReturnValueOnce(pending.promise);
      const { container, render, unmount } = renderIntoContainer(
        <ConnectionPane show onMissingFeature={() => {}} />
      );
      render();
      const radio = container.querySelector<HTMLFieldSetElement>(
        "[data-testid='radio-group']"
      )!;
      const checkbox = container.querySelector<HTMLButtonElement>(
        "[data-testid='check-group']"
      )!;
      act(() => {
        if (source === "row") {
          container.querySelector("[data-node-key='target']")!.dispatchEvent(
            new MouseEvent("mouseup", { bubbles: true })
          );
        } else {
          container.querySelector<HTMLButtonElement>(
            "[data-testid='context-menu']"
          )!.click();
        }
      });
      expect(mocks.uiStore.maybeUpdateSavedQuery).toHaveBeenCalledOnce();
      expect(radio.disabled).toBe(true);
      expect(checkbox.disabled).toBe(true);
      await act(async () => pending.resolve(undefined));
      expect(radio.disabled).toBe(false);
      expect(checkbox.disabled).toBe(false);
      expect(mocks.uiStore.showConnectionPanel).toBe(true);
      unmount();
    }
  );

  test("blocks further group checkbox changes until the selection resolves", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    const lookup = Promise.withResolvers<unknown>();
    mocks.appStore.fetchDBGroup.mockReturnValueOnce(lookup.promise);
    const checkbox = container.querySelector<HTMLButtonElement>("[data-testid='check-group']")!;
    act(() => checkbox.click());
    expect(checkbox.disabled).toBe(true);
    act(() => checkbox.click());
    expect(mocks.appStore.fetchDBGroup).toHaveBeenCalledOnce();
    await act(async () => {
      lookup.resolve({name: "projects/p/databaseGroups/g", matchedDatabases: []});
    });
    expect(checkbox.disabled).toBe(false);
    unmount();
  });

  test.each(["row", "empty row", "checkbox", "implicit checkbox"])(
    "only group checkboxes retain the selected database: %s",
    async (action) => {
      const old = "instances/x/databases/old";
      const name = "instances/x/databases/new";
      const group = "projects/p/databaseGroups/g";
      mocks.tabStore.currentTab.connection = { database: old, instance: "instances/x" };
      if (action !== "implicit checkbox") {
        mocks.tabStore.currentTab.batchQueryContext.databases = [old];
      }
      const { container, render, unmount } = renderIntoContainer(
        <ConnectionPane show onMissingFeature={() => {}} />
      );
      render();
      mocks.tabStore.updateBatchQueryContext.mockClear();
      mocks.appStore.fetchDBGroup.mockResolvedValue({
        name: group,
        matchedDatabases: action === "empty row" ? [] : [{ name }],
      });
      mocks.appStore.batchGetOrFetchDatabases.mockResolvedValueOnce([{ name, project: "projects/p" }]);
      const checkbox = action.endsWith("checkbox");
      const target = checkbox ? "check-group" : "db-group-table";
      await act(async () => {
        container.querySelector<HTMLButtonElement>(`[data-testid='${target}']`)!.click();
      });
      if (checkbox) {
        expect(mocks.tabStore.updateBatchQueryContext).toHaveBeenCalledWith({
          databases: [old], databaseGroups: [group],
        });
        expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
      } else {
        expect(mocks.tabStore.updateBatchQueryContext).not.toHaveBeenCalled();
        if (action === "empty row") {
          expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
          expect(mocks.appStore.notify).toHaveBeenCalledWith(
            expect.objectContaining({ title: "sql-editor.no-queriable-database" })
          );
        } else {
          expect(mocks.tabStore.updateTab).toHaveBeenCalledWith("t-1", {
            connection: { database: name, instance: "instances/x" },
            mode: "SAVED_QUERY",
            batchQueryContext: { databases: [], databaseGroups: [group], dataSourceType: 2 },
          });
        }
      }
      expect(mocks.uiStore.showConnectionPanel).toBe(action !== "row");
      unmount();
    }
  );

  test.each([
    ["missing group", "valid"],
    ["rejected lookup", "valid"],
    ["missing database", "valid"],
    ["unknown database", "valid"],
    ["missing group", "empty"],
  ])("handles removal with %s followed by a %s group", async (failure, next) => {
    const removed = "instances/x/databases/a";
    const remaining = "instances/x/databases/b";
    const first = "projects/p/databaseGroups/first";
    const second = "projects/p/databaseGroups/second";
    const databaseGroups = [first, second];
    mocks.tabStore.currentTab.connection = {
      database: removed,
      instance: "instances/x",
    };
    mocks.tabStore.currentTab.batchQueryContext = {
      databases: [removed],
      databaseGroups,
    };
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    mocks.tabStore.updateBatchQueryContext.mockClear();
    mocks.appStore.fetchDBGroup.mockClear();
    if (failure === "rejected lookup") {
      mocks.appStore.fetchDBGroup.mockRejectedValueOnce(new Error("offline"));
    } else if (failure === "missing database" || failure === "unknown database") {
      mocks.appStore.fetchDBGroup.mockResolvedValueOnce({
        name: first,
        matchedDatabases: [{ name: "instances/x/databases/missing" }],
      });
      mocks.appStore.batchGetOrFetchDatabases.mockResolvedValueOnce(
        failure === "missing database" ? [] : [{ name: "" }]
      );
    } else {
      mocks.appStore.fetchDBGroup.mockResolvedValueOnce(undefined);
    }
    mocks.appStore.fetchDBGroup.mockResolvedValueOnce({
      name: second,
      matchedDatabases: next === "empty" ? [] : [{ name: remaining }],
    });
    mocks.appStore.batchGetOrFetchDatabases.mockResolvedValueOnce([
      { name: remaining, project: "projects/p" },
    ]);
    await act(async () => {
      container.querySelector<HTMLButtonElement>(
        "[aria-label='common.close']"
      )!.click();
    });
    expect(mocks.appStore.fetchDBGroup.mock.calls.map(([name]) => name)).toEqual(
      databaseGroups
    );
    if (next === "empty") {
      expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateBatchQueryContext).not.toHaveBeenCalled();
    } else {
      expect(mocks.tabStore.updateTab).toHaveBeenCalledExactlyOnceWith("t-1", {
        mode: "SAVED_QUERY",
        connection: { database: remaining, instance: "instances/x" },
        batchQueryContext: { databases: [], databaseGroups },
      });
    }
    unmount();
  });

  test.each(["missing group", "rejected lookup", "missing database"])(
    "does not disconnect on removal when remaining targets are unresolved: %s",
    async (failure) => {
      const name = "instances/prod/databases/app";
      const group = "projects/p/databaseGroups/g";
      mocks.tabStore.currentTab.connection = { database: name, instance: "instances/prod" };
      mocks.tabStore.currentTab.batchQueryContext = { databases: [name], databaseGroups: [group] };
      const { container, render, unmount } = renderIntoContainer(
        <ConnectionPane show onMissingFeature={() => {}} />
      );
      render();
      mocks.tabStore.updateBatchQueryContext.mockClear();
      if (failure === "rejected lookup") {
        mocks.appStore.fetchDBGroup.mockRejectedValueOnce(new Error("offline"));
      } else {
        mocks.appStore.fetchDBGroup.mockResolvedValueOnce(
          failure === "missing group" ? undefined : { name: group, matchedDatabases: [{ name }] }
        );
      }
      await act(async () => {
        container.querySelector<HTMLButtonElement>("[aria-label='common.close']")!.click();
      });
      expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateBatchQueryContext).not.toHaveBeenCalled();
      expect(mocks.uiStore.showConnectionPanel).toBe(true);
      unmount();
    }
  );

  test.each([0, 1])("removing database %i from a pair leaves just the connection as target", async (index) => {
    const databases = ["instances/x/databases/one", "instances/x/databases/two"];
    mocks.tabStore.currentTab.connection = { database: databases[0], instance: "instances/x" };
    mocks.tabStore.currentTab.batchQueryContext.databases = databases;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    mocks.tabStore.updateBatchQueryContext.mockClear();
    await act(async () => {
      container.querySelectorAll<HTMLButtonElement>("[aria-label='common.close']")[index].click();
    });
    const batchQueryContext = { databases: [], databaseGroups: [] };
    if (index === 0) {
      expect(mocks.tabStore.updateTab).toHaveBeenCalledWith("t-1", {
        mode: "SAVED_QUERY",
        connection: { database: databases[1], instance: "instances/x" },
        batchQueryContext,
      });
    } else {
      expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateBatchQueryContext).toHaveBeenCalledWith(batchQueryContext);
    }
    unmount();
  });

  test("removing the last database disconnects even when the remaining group is empty", async () => {
    const name = "instances/prod/databases/app";
    const group = "projects/p/databaseGroups/empty";
    mocks.tabStore.currentTab.connection = { database: name, instance: "instances/prod" };
    mocks.tabStore.currentTab.batchQueryContext = { databases: [name], databaseGroups: [group] };
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    mocks.appStore.fetchDBGroup.mockResolvedValueOnce({ name: group, matchedDatabases: [] });
    await act(async () => {
      container.querySelector<HTMLButtonElement>("[aria-label='common.close']")!.click();
    });
    expect(mocks.tabStore.updateTab).toHaveBeenCalledWith("t-1", {
      connection: { database: "", instance: "" },
      mode: "SAVED_QUERY",
      batchQueryContext: { databases: [], databaseGroups: [group] },
    });
    expect(mocks.appStore.notify).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["new selection", "drawer closed", "unmount"])(
    "ignores a late group result after %s on the same worksheet",
    async (change) => {
      const name = "instances/prod/databases/app";
      mocks.tabStore.currentTab.connection = { database: name, instance: "instances/prod" };
      const { container, render, unmount } = renderIntoContainer(
        <ConnectionPane show onMissingFeature={() => {}} />
      );
      render();
      mocks.tabStore.updateBatchQueryContext.mockClear();
      const earlier = Promise.withResolvers<unknown>();
      mocks.appStore.fetchDBGroup.mockReturnValueOnce(earlier.promise);
      const buttons = container.querySelectorAll<HTMLButtonElement>("[data-testid='db-group-table']");
      act(() => buttons[0].click());
      if (change === "new selection") {
        mocks.appStore.fetchDBGroup.mockResolvedValueOnce({
          name: "projects/p/databaseGroups/other", matchedDatabases: [{ name }],
        });
        mocks.appStore.batchGetOrFetchDatabases.mockResolvedValueOnce([{ name, project: "projects/p" }]);
        await act(async () => { buttons[1].click(); });
        expect(mocks.tabStore.updateBatchQueryContext).toHaveBeenCalledWith(
          expect.objectContaining({ databaseGroups: ["projects/p/databaseGroups/other"] })
        );
      } else if (change === "drawer closed") {
        render(<ConnectionPane show={false} onMissingFeature={() => {}} />);
      } else {
        unmount();
      }
      mocks.tabStore.updateBatchQueryContext.mockClear();
      mocks.uiStore.showConnectionPanel = true;
      mocks.appStore.batchGetOrFetchDatabases.mockClear();
      await act(async () => {
        earlier.resolve({ name: "projects/p/databaseGroups/g", matchedDatabases: [{ name }] });
      });
      expect(mocks.appStore.batchGetOrFetchDatabases).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateBatchQueryContext).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
      expect(mocks.uiStore.showConnectionPanel).toBe(true);
      if (change !== "unmount") unmount();
    }
  );

  test("allows browsing, menus and batch selection without checking database permissions", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    expect(mocks.prepareDatabases).toHaveBeenCalled();
    expect(container.querySelector("[data-testid='context-menu']")).not.toBeNull();
    expect(container.querySelector("[data-testid='db-group-table']")).not.toBeNull();
    expect(mocks.appStore.hasProjectPermission).not.toHaveBeenCalled();
    unmount();
  });

  test.each([
    "unchanged",
    "schema initialized",
    "project changed",
    "not ready",
    "tab changed",
    "SQL edited",
    "connection changed",
    "batch changed",
    "worksheet changed",
    "mode changed",
  ])("checks pending group selection inputs: %s", async (state) => {
    const name = "instances/prod/databases/app";
    mocks.tabStore.currentTab.connection = { database: name, instance: "instances/prod" };
    mocks.tabStore.currentTab.batchQueryContext.databaseGroups = ["projects/p/databaseGroups/old"];
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show onMissingFeature={() => {}} />
    );
    render();
    mocks.tabStore.updateBatchQueryContext.mockClear();
    const lookup = Promise.withResolvers<unknown>();
    mocks.appStore.fetchDBGroup.mockReturnValueOnce(lookup.promise);
    mocks.appStore.batchGetOrFetchDatabases.mockResolvedValue([
      { name, project: "projects/p" },
    ]);
    act(() => {
      container.querySelector<HTMLButtonElement>(
        "[data-testid='db-group-table']"
      )!.click();
    });
    await act(async () => {
      if (state === "project changed") {
        mocks.editorStore.project = "projects/other";
      } else if (state === "not ready") {
        mocks.editorStore.projectContextReady = false;
      } else if (state !== "unchanged") {
        const tab = structuredClone(mocks.tabStore.currentTab);
        if (state === "schema initialized") {
          tab.treeState = { database: name, keys: ["public"] };
        }
        if (state === "tab changed") tab.id = "t-2";
        if (state === "SQL edited") tab.statement = "SELECT 2";
        if (state === "connection changed") {
          tab.connection.database = "instances/prod/databases/other";
        }
        if (state === "batch changed") tab.batchQueryContext.databaseGroups = [];
        if (state === "worksheet changed") {
          tab.savedQuery = "projects/p/savedQueries/q";
        }
        if (state === "mode changed") tab.mode = "ADMIN";
        mocks.tabStore.currentTab = tab;
        mocks.tabStore.localRevision++;
      }
      lookup.resolve({
        name: "projects/p/databaseGroups/g",
        matchedDatabases: [{ name }],
      });
    });
    expect(mocks.appStore.fetchDBGroup).toHaveBeenCalledWith("projects/p/databaseGroups/g", expect.anything());
    const applied = state === "unchanged" || state === "schema initialized";
    if (applied) {
      expect(mocks.appStore.hasProjectPermission).not.toHaveBeenCalled();
      expect(mocks.tabStore.updateBatchQueryContext).toHaveBeenCalledWith({
        databases: [],
        dataSourceType: 2,
        databaseGroups: ["projects/p/databaseGroups/g"],
      });
    } else {
      expect(mocks.tabStore.updateBatchQueryContext).not.toHaveBeenCalled();
    }
    expect(mocks.tabStore.updateTab).not.toHaveBeenCalled();
    expect(mocks.uiStore.showConnectionPanel).toBe(!applied);
    expect(mocks.appStore.notify).not.toHaveBeenCalled();
    unmount();
  });

  test.each([
    ["prod", "instances/prod"],
    [
      "projects/project-a/instances/prod",
      "projects/project-a/instances/prod",
    ],
  ])("preserves the instance filter scope for %s", async (value, expected) => {
    mocks.searchParams.scopes = [{ id: "instance", value }];
    const { render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.prepareDatabases).toHaveBeenCalledWith(
      expect.objectContaining({ instance: expected })
    );
    unmount();
  });

  test("renders DATABASE tab content when show=true and no selection", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    expect(
      container.querySelector("[data-testid='advanced-search']")
    ).not.toBeNull();
    expect(
      container
        .querySelector("[data-testid='tabs']")
        ?.getAttribute("data-value")
    ).toBe("DATABASE");
    unmount();
  });

  test("renders the batch-mode header when supportBatchMode is true", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    expect(container.textContent).toContain(
      "sql-editor.batch-query.description"
    );
    unmount();
  });

  test("mounts the context menu + hover panel + modal harness", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    expect(
      container.querySelector("[data-testid='context-menu']")
    ).not.toBeNull();
    expect(
      container.querySelector("[data-testid='hover-panel']")
    ).not.toBeNull();
    unmount();
  });

  test("switches to DATABASE-GROUP tab when only groups are selected on open", () => {
    mocks.tabStore.currentTab = {
      ...mocks.tabStore.currentTab,
      batchQueryContext: {
        databases: [],
        databaseGroups: ["projects/p/databaseGroups/g"],
      },
    };
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    expect(
      container
        .querySelector("[data-testid='tabs']")
        ?.getAttribute("data-value")
    ).toBe("DATABASE-GROUP");
    unmount();
  });

  test("disables DATABASE-GROUP tab when batch-query or database-group features missing", () => {
    mocks.features.batchQuery = false;
    mocks.features.databaseGroups = false;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPane show={true} onMissingFeature={() => {}} />
    );
    render();
    const trigger = container.querySelector(
      "[data-testid='tab-trigger-DATABASE-GROUP']"
    ) as HTMLButtonElement;
    expect(trigger.disabled).toBe(true);
    unmount();
  });
});

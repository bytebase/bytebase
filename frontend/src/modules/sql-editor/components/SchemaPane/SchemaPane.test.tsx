import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

let resizeObserverCallbacks: ResizeObserverCallback[] = [];

class StubResizeObserver implements ResizeObserver {
  constructor(callback: ResizeObserverCallback) {
    resizeObserverCallbacks.push(callback);
  }
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}
(
  globalThis as unknown as { ResizeObserver: typeof ResizeObserver }
).ResizeObserver = StubResizeObserver as unknown as typeof ResizeObserver;

const mocks = vi.hoisted(() => ({
  databaseRefValue: { name: "" } as {
    name: string;
    instanceResource?: unknown;
  },
  instanceRefValue: { engine: 1 },
  currentTab: null as unknown,
  currentTabId: "",
  databaseMetadata: undefined as unknown,
  updateTab: vi.fn(),
  getOrFetchDatabaseMetadata: vi
    .fn()
    .mockResolvedValue({ name: "instances/i/databases/db", schemas: [] }),
  isValidDatabaseName: vi.fn(() => false),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k, i18n: { language: "en-US" } }),
  Trans: ({ i18nKey }: { i18nKey: string }) => <span>{i18nKey}</span>,
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/lib/i18n", () => ({
  default: { t: (k: string) => k },
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/hooks/useAppDatabase", () => ({
  useAppDatabase: (name: string) => ({ name }),
}));

vi.mock("@/stores/app", () => {
  const state = {
    getDatabaseByName: (name: string) => ({ name }),
    getOrFetchDatabaseByName: vi.fn(async (name: string) => ({ name })),
    batchGetOrFetchDatabases: vi.fn(async () => []),
    syncDatabase: vi.fn(),
    fetchDatabases: vi.fn(async () => ({ databases: [], nextPageToken: "" })),
    databasesByName: {} as Record<string, unknown>,
    // SchemaPane reads cached metadata reactively via this getter. Tests can
    // seed the cache through databaseMetadata when they need a rendered tree.
    getCachedDatabaseMetadata: () => mocks.databaseMetadata,
    getOrFetchDatabaseMetadata: mocks.getOrFetchDatabaseMetadata,
  };
  return {
    useAppStore: Object.assign(
      (selector: (s: unknown) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  // Returns plain values now — `database` is the unwrapped object.
  useConnectionOfCurrentSQLEditorTab: () => ({
    database: mocks.databaseRefValue,
    instance: mocks.instanceRefValue,
  }),
}));

// Minimal Zustand tabs-state stub. The selector hook runs against a
// state built from `mocks.currentTab`; the imperative getter exposes the
// same shape plus the mutators SchemaPane invokes.
const tabsState = () => ({
  currentTabId: mocks.currentTabId,
  tabsById: new Map<string, unknown>(
    mocks.currentTab ? [[mocks.currentTabId, mocks.currentTab]] : []
  ),
  openTmpTabList: [],
  addTab: vi.fn(),
  setCurrentTabId: vi.fn(),
  updateCurrentTab: vi.fn(),
  updateTab: mocks.updateTab,
});

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (selector: (s: unknown) => unknown) =>
    selector(tabsState()),
  getSQLEditorTabsState: () => tabsState(),
}));

vi.mock("@/types", () => ({
  isValidDatabaseName: mocks.isValidDatabaseName,
  DEFAULT_SQL_EDITOR_TAB_MODE: "SAVED_QUERY",
  dialectOfEngineV1: () => "MYSQL",
  languageOfEngineV1: () => "sql",
  typeToView: (type: string) => type.toUpperCase(),
  getTimeForPbTimestampProtoEs: () => undefined,
}));

vi.mock("@/types/proto-es/v1/common_pb", () => ({
  Engine: { REDIS: 7, MYSQL: 1 },
}));

vi.mock("@/types/proto-es/v1/database_service_pb", () => ({
  GetSchemaStringRequest_ObjectType: { TABLE: 1, VIEW: 2 },
}));

vi.mock("@/types/sqlEditor/tabViewState", () => ({
  defaultViewState: () => ({ view: "CODE" }),
}));

vi.mock("@/utils", () => ({
  defaultSQLEditorTab: () => ({
    id: "n",
    title: "",
    connection: { instance: "", database: "" },
    viewState: { view: "CODE" },
    treeState: { database: "", keys: [] },
    editorState: { selection: null },
    mode: "SAVED_QUERY",
    status: "NEW",
  }),
  extractDatabaseResourceName: (n: string) => ({
    instance: "instances/i",
    databaseName: n.split("/").pop() ?? "",
  }),
  extractInstanceResourceName: (n: string) => n,
  extractProjectResourceName: (n: string) => n,
  generateSimpleDeleteStatement: () => "",
  generateSimpleInsertStatement: () => "",
  generateSimpleSelectAllStatement: () => "",
  generateSimpleUpdateStatement: () => "",
  getInstanceResource: () => ({ engine: 1 }),
  instanceV1HasAlterSchema: () => false,
  isSameSQLEditorConnection: () => false,
  sortByDictionary: () => {},
  supportGetStringSchema: () => false,
  isDev: () => false,
  bytesToString: (n: number) => `${n} B`,
  minmax: (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v)),
  instanceV1Name: (i: { title?: string }) => i.title ?? "",
}));

vi.mock("@/utils/dom", () => ({
  findAncestor: () => null,
}));

vi.mock("@/utils/v1/instance", () => ({
  instanceV1SupportsExternalTable: () => false,
  instanceV1SupportsPackage: () => false,
  instanceV1SupportsSequence: () => false,
}));
vi.mock("@/components/instance/constants", () => ({
  EngineIconPath: { MYSQL: "/mysql.svg" } as Record<string, string>,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: { resolve: () => ({ href: "/" }) },
}));
vi.mock("@/lib/keyWithPosition", () => ({
  keyWithPosition: (k: string, p: number) => `${k}###${p}`,
}));
vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: vi.fn(), on: vi.fn(() => () => {}) },
}));
vi.mock("@/hooks/useExecuteSQL", () => ({
  useExecuteSQL: () => ({ execute: vi.fn() }),
}));
vi.mock("@/components/monaco/sqlFormatter", () => ({
  formatSQL: async (sql: string) => ({ data: sql, error: null }),
}));

vi.mock("@/components/HumanizeTs", async () => ({
  ...(await import("@/test-utils/humanizeTs")).humanizeTsStub(),
}));

vi.mock("@/components/ui/input", () => ({
  Input: ({
    size,
    ...props
  }: React.InputHTMLAttributes<HTMLInputElement> & { size?: string }) => (
    <input data-testid="search-input" data-size={size} {...props} />
  ),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
    size,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
    size?: string;
  }) => (
    <button
      type="button"
      data-size={size}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children?: React.ReactNode }) => (
    <>{children}</>
  ),
  DropdownMenuTrigger: ({ render }: { render?: React.ReactElement }) =>
    render ?? null,
  DropdownMenuContent: () => null,
  DropdownMenuItem: () => null,
  DropdownMenuSubmenu: () => null,
  DropdownMenuSubmenuContent: () => null,
  DropdownMenuSubmenuTrigger: () => null,
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  DialogContent: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  DialogTitle: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/TableSchemaViewer", () => ({
  TableSchemaViewer: () => <div data-testid="table-schema-viewer" />,
}));

vi.mock("@base-ui/react/menu", () => ({
  Menu: { Trigger: () => null },
}));

vi.mock("@/components/ui/layer", () => ({
  LAYER_SURFACE_CLASS: "",
  getLayerRoot: () => document.body,
}));

vi.mock("@/components/ui/tree", () => ({
  Tree: ({ height }: { height: number }) => (
    <div data-testid="tree" data-height={height} />
  ),
}));

let SchemaPane: typeof import("./SchemaPane").SchemaPane;

const renderInto = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  return {
    container,
    render: (nextElement = element) =>
      act(() => root.render(nextElement)),
    unmount: () => {
      act(() => root.unmount());
      container.remove();
    },
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  resizeObserverCallbacks = [];
  mocks.databaseRefValue = { name: "" };
  mocks.currentTab = null;
  mocks.currentTabId = "";
  mocks.databaseMetadata = undefined;
  mocks.isValidDatabaseName.mockReturnValue(false);
  ({ SchemaPane } = await import("./SchemaPane"));
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("SchemaPane shell", () => {
  test("renders search input + sync button without a connection", () => {
    const { container, render, unmount } = renderInto(<SchemaPane />);
    render();
    expect(
      container.querySelector("[data-testid='search-input']")
    ).not.toBeNull();
    expect(container.querySelector("button")).not.toBeNull();
    unmount();
  });

  test("aligns search input and sync button control sizes", () => {
    const { container, render, unmount } = renderInto(<SchemaPane />);
    render();

    const input = container.querySelector("[data-testid='search-input']");
    const button = container.querySelector("button");
    expect(input?.getAttribute("data-size")).toBe("sm");
    expect(button?.getAttribute("data-size")).toBe("sm");
    expect(input?.className).not.toContain("h-8");

    unmount();
  });

  test("leaves schema scrolling to the virtualized tree", async () => {
    const requestAnimationFrame = vi
      .spyOn(window, "requestAnimationFrame")
      .mockImplementation((callback) => {
        callback(0);
        return 1;
      });
    const database = "instances/i/databases/db";
    mocks.isValidDatabaseName.mockReturnValue(true);
    mocks.databaseRefValue = { name: database };
    mocks.databaseMetadata = {
      schemas: [
        {
          name: "",
          tables: [
            {
              name: "users",
              columns: [],
              indexes: [],
              foreignKeys: [],
              triggers: [],
              checkConstraints: [],
              partitions: [],
            },
          ],
          externalTables: [],
          views: [],
          procedures: [],
          packages: [],
          functions: [],
          sequences: [],
        },
      ],
    };
    mocks.currentTabId = "editor";
    mocks.currentTab = {
      id: "editor",
      connection: { database, schema: "" },
      treeState: { database, keys: [] },
      viewState: { view: "CODE" },
    };
    const { container, render, unmount } = renderInto(<SchemaPane />);
    render();

    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      for (const callback of resizeObserverCallbacks) {
        callback(
          [{ contentRect: { height: 480 } } as ResizeObserverEntry],
          {} as ResizeObserver
        );
      }
    });

    const treeContainer = container.querySelector(".schema-tree");
    expect(treeContainer?.className).toContain("overflow-hidden");
    expect(treeContainer?.className).not.toContain("overflow-auto");
    expect(
      container
        .querySelector("[data-testid='tree']")
        ?.getAttribute("data-height")
    ).toBe("480");

    unmount();
    requestAnimationFrame.mockRestore();
  });

  test("does not call getOrFetchDatabaseMetadata when database name is invalid", () => {
    const { render, unmount } = renderInto(<SchemaPane />);
    render();
    expect(mocks.getOrFetchDatabaseMetadata).not.toHaveBeenCalled();
    unmount();
  });

  test("fetches metadata when database name becomes valid", () => {
    mocks.isValidDatabaseName.mockReturnValue(true);
    mocks.databaseRefValue = { name: "instances/i/databases/db" };
    const { render, unmount } = renderInto(<SchemaPane />);
    render();
    expect(mocks.getOrFetchDatabaseMetadata).toHaveBeenCalledWith({
      database: "instances/i/databases/db",
    });
    unmount();
  });

  test("initializes tree state when switching tabs for the same database", async () => {
    const requestAnimationFrame = vi
      .spyOn(window, "requestAnimationFrame")
      .mockImplementation((callback) => {
        callback(0);
        return 1;
      });
    const database = "instances/i/databases/db";
    mocks.isValidDatabaseName.mockReturnValue(true);
    mocks.databaseRefValue = { name: database };
    mocks.databaseMetadata = {
      schemas: [
        {
          name: "",
          tables: [
            {
              name: "users",
              columns: [],
              indexes: [],
              foreignKeys: [],
              triggers: [],
              checkConstraints: [],
              partitions: [],
            },
          ],
          externalTables: [],
          views: [],
          procedures: [],
          packages: [],
          functions: [],
          sequences: [],
        },
      ],
    };
    mocks.currentTabId = "editor";
    mocks.currentTab = {
      id: "editor",
      connection: { database, schema: "" },
      treeState: { database, keys: [] },
      viewState: { view: "CODE" },
    };
    const { container, render, unmount } = renderInto(<SchemaPane />);
    render();
    await act(async () => {
      await Promise.resolve();
    });
    expect(container.querySelector("[data-testid='tree']")).not.toBeNull();
    mocks.updateTab.mockClear();

    mocks.currentTabId = "explorer";
    mocks.currentTab = {
      id: "explorer",
      connection: { database, schema: "", table: "users" },
      treeState: { database: "", keys: [] },
      viewState: { view: "CODE" },
      mode: "DATA_EXPLORER",
    };
    render(<SchemaPane />);
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 30));
    });

    expect(mocks.updateTab).toHaveBeenCalledWith("explorer", {
      treeState: {
        database,
        keys: expect.arrayContaining([expect.stringContaining("table")]),
      },
    });
    unmount();
    requestAnimationFrame.mockRestore();
  });
});

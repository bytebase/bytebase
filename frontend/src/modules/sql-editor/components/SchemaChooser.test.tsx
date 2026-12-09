import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // Selector hook over the Zustand tabs store; returns the current tab's
  // `connection.schema` (and `currentTabId` for the seed effect).
  tabSchema: undefined as string | undefined,
  currentTabId: "tab1",
  getSQLEditorTabsState: vi.fn(),
  metadata: { schemas: [] as Array<{ name: string }> },
  useConnectionOfCurrentSQLEditorTab: vi.fn(),
  instanceAllowsSchemaScopedQuery: vi.fn(),
  hasSchemaProperty: vi.fn(),
  router: {
    currentRoute: { value: { query: {} } },
    afterEach: () => () => {},
  },
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/hooks/useAppDatabaseMetadata", () => ({
  useAppDatabaseMetadata: () => mocks.metadata,
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useConnectionOfCurrentSQLEditorTab: mocks.useConnectionOfCurrentSQLEditorTab,
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (
    selector: (s: {
      currentTabId: string;
      tabsById: Map<string, { connection: { schema?: string } }>;
    }) => unknown
  ) =>
    selector({
      currentTabId: mocks.currentTabId,
      tabsById: new Map([
        [mocks.currentTabId, { connection: { schema: mocks.tabSchema } }],
      ]),
    }),
  getSQLEditorTabsState: mocks.getSQLEditorTabsState,
}));

vi.mock("@/utils", () => ({
  instanceAllowsSchemaScopedQuery: mocks.instanceAllowsSchemaScopedQuery,
  hasSchemaProperty: mocks.hasSchemaProperty,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: mocks.router,
}));

vi.mock("./ConnectChooser", () => ({
  ConnectChooser: ({
    placeholder,
    options,
    isChosen,
    value,
    dropdownMinWidth,
    triggerClassName,
  }: {
    placeholder: string;
    options: { value: string; label: string }[];
    isChosen: boolean;
    value: string;
    dropdownMinWidth?: number;
    triggerClassName?: string;
  }) => (
    <div
      data-testid="connect-chooser"
      data-dropdown-min-width={dropdownMinWidth}
      data-trigger-class-name={triggerClassName}
    >
      <span data-testid="placeholder">{placeholder}</span>
      <span data-testid="value">{value}</span>
      <span data-testid="is-chosen">{String(isChosen)}</span>
      {options.map((o) => (
        <span key={o.value} data-testid={`option-${o.value}`}>
          {o.label}
        </span>
      ))}
    </div>
  ),
}));

let SchemaChooser: typeof import("./SchemaChooser").SchemaChooser;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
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

const mockConnection = {
  instance: { engine: "MYSQL" },
  database: { name: "instances/inst1/databases/db1" },
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.useConnectionOfCurrentSQLEditorTab.mockReturnValue(mockConnection);
  mocks.tabSchema = undefined;
  mocks.currentTabId = "tab1";
  mocks.getSQLEditorTabsState.mockReturnValue({
    currentTabId: "tab1",
    tabsById: new Map([["tab1", { connection: {} }]]),
    updateCurrentTab: vi.fn(),
  });
  mocks.metadata = {
    schemas: [{ name: "public" }, { name: "private" }],
  };
  mocks.instanceAllowsSchemaScopedQuery.mockReturnValue(true);
  mocks.hasSchemaProperty.mockReturnValue(true);
  mocks.router.currentRoute = { value: { query: {} } };
  ({ SchemaChooser } = await import("./SchemaChooser"));
});

describe("SchemaChooser", () => {
  test("renders nothing when engine does not allow schema-scoped queries", () => {
    mocks.instanceAllowsSchemaScopedQuery.mockReturnValue(false);
    const { container, render, unmount } = renderIntoContainer(
      <SchemaChooser />
    );
    render();
    expect(
      container.querySelector("[data-testid='connect-chooser']")
    ).toBeNull();
    unmount();
  });

  test("renders ConnectChooser when engine supports schemas", () => {
    mocks.instanceAllowsSchemaScopedQuery.mockReturnValue(true);
    const { container, render, unmount } = renderIntoContainer(
      <SchemaChooser />
    );
    render();
    expect(
      container.querySelector("[data-testid='connect-chooser']")
    ).not.toBeNull();
    unmount();
  });

  test("keeps the schema menu wide enough for option labels", () => {
    const { container, render, unmount } = renderIntoContainer(
      <SchemaChooser />
    );
    render();

    const chooser = container.querySelector("[data-testid='connect-chooser']");
    expect(chooser?.getAttribute("data-dropdown-min-width")).toBe("192");
    expect(chooser?.getAttribute("data-trigger-class-name")).toBeNull();
    unmount();
  });

  test("options include unspecified entry and each schema name", () => {
    const { container, render, unmount } = renderIntoContainer(
      <SchemaChooser />
    );
    render();
    // Unspecified option
    expect(container.querySelector("[data-testid='option--1']")).not.toBeNull();
    // Schema names from mock
    expect(
      container.querySelector("[data-testid='option-public']")
    ).not.toBeNull();
    expect(
      container.querySelector("[data-testid='option-private']")
    ).not.toBeNull();
    unmount();
  });

  test("is chosen when a schema is selected on the tab", () => {
    mocks.tabSchema = "public";

    const { container, render, unmount } = renderIntoContainer(
      <SchemaChooser />
    );
    render();
    // Value should be "public" (non-unspecified)
    expect(
      container.querySelector("[data-testid='is-chosen']")?.textContent
    ).toBe("true");
    unmount();
  });

  test("seeds the URL schema on an engine with schemas", () => {
    mocks.router.currentRoute = { value: { query: { schema: "public" } } };
    const { render, unmount } = renderIntoContainer(<SchemaChooser />);
    render();
    expect(
      mocks.getSQLEditorTabsState().updateCurrentTab
    ).toHaveBeenCalledWith({ connection: { schema: "public" } });
    unmount();
  });

  test("ignores the URL schema on an engine without schemas", () => {
    mocks.hasSchemaProperty.mockReturnValue(false);
    mocks.router.currentRoute = { value: { query: { schema: "HR" } } };
    const { render, unmount } = renderIntoContainer(<SchemaChooser />);
    render();
    expect(
      mocks.getSQLEditorTabsState().updateCurrentTab
    ).not.toHaveBeenCalled();
    unmount();
  });

  test("clears a tab schema on an engine without schemas", () => {
    mocks.hasSchemaProperty.mockReturnValue(false);
    mocks.tabSchema = "HR";
    const { render, unmount } = renderIntoContainer(<SchemaChooser />);
    render();
    expect(
      mocks.getSQLEditorTabsState().updateCurrentTab
    ).toHaveBeenCalledWith({ connection: { schema: undefined } });
    unmount();
  });

  test("waits for the instance before clearing a tab schema", () => {
    mocks.hasSchemaProperty.mockReturnValue(false);
    mocks.useConnectionOfCurrentSQLEditorTab.mockReturnValue({
      ...mockConnection,
      instance: { engine: 0 },
    });
    mocks.tabSchema = "public";
    const { render, unmount } = renderIntoContainer(<SchemaChooser />);
    render();
    expect(
      mocks.getSQLEditorTabsState().updateCurrentTab
    ).not.toHaveBeenCalled();
    unmount();
  });
});

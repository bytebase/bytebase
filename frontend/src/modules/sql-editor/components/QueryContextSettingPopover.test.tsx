import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // Stubbed Zustand state slices read by selector hooks.
  tabState: { currentTabId: "t1", tabsById: new Map<string, unknown>() },
  editorState: {
    project: "projects/p1",
    resultRowsLimit: 1000,
    redisCommandOption: 0,
  },
  updateCurrentTab: vi.fn(),
  setRedisCommandOption: vi.fn(),
  setResultRowsLimit: vi.fn(),
  queryDataPolicy: {
    allowAdminDataSource: true,
    maximumResultRows: Number.MAX_VALUE,
  } as unknown,
  connectionResult: {} as unknown,
  getInstanceResource: vi.fn(),
  readableDataSourceType: vi.fn((type: number) => `type-${type}`),
  orderBy: vi.fn((arr: unknown[]) => arr),
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useConnectionOfCurrentSQLEditorTab: () => mocks.connectionResult,
  useSQLEditorQueryDataPolicy: () => mocks.queryDataPolicy,
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (selector: (s: unknown) => unknown) =>
    selector(mocks.tabState),
  getSQLEditorTabsState: () => ({ updateCurrentTab: mocks.updateCurrentTab }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (s: unknown) => unknown) =>
    selector(mocks.editorState),
  getSQLEditorEditorState: () => ({
    setRedisCommandOption: mocks.setRedisCommandOption,
    setResultRowsLimit: mocks.setResultRowsLimit,
  }),
}));

vi.mock("@/utils", () => ({
  getInstanceResource: mocks.getInstanceResource,
  keyboardShortcutStr: (shortcut: string) => shortcut,
  readableDataSourceType: mocks.readableDataSourceType,
}));

vi.mock("lodash-es", () => ({
  orderBy: mocks.orderBy,
}));

// Inline Popover and Tooltip so the popover content renders synchronously
vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover">{children}</div>
  ),
  PopoverTrigger: ({
    children,
    render: renderEl,
  }: {
    children?: React.ReactNode;
    render?: React.ReactElement;
  }) => (
    <div data-testid="popover-trigger">
      {renderEl ? renderEl : null}
      {children}
    </div>
  ),
  PopoverContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover-content">{children}</div>
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children, render }: { children: React.ReactNode; render?: React.ReactElement }) => children ?? render,
}));

vi.mock("@/components/MaxRowCountSelect", () => ({
  MaxRowCountSelect: ({
    value,
    onChange,
  }: {
    value: number;
    onChange: (n: number) => void;
  }) => (
    <div data-testid="max-row-count-select">
      <button type="button" onClick={() => onChange(500)} data-value={value}>
        row-count
      </button>
    </div>
  ),
}));

let QueryContextSettingPopover: typeof import("./QueryContextSettingPopover").QueryContextSettingPopover;

const mockInstance = {
  engine: 0, // Not REDIS (Engine.REDIS = 8)
  dataSources: [
    {
      id: "ds-admin",
      type: 0 /* ADMIN */,
      username: "admin-user",
      redisType: 0,
    },
    { id: "ds-ro", type: 1 /* READ_ONLY */, username: "ro-user", redisType: 0 },
  ],
};

const mockConnection = {
  database: "instances/inst1/databases/mydb",
  instance: "instances/inst1",
};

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

// Set the current tab's mode for the tab-state selector.
const setTabMode = (mode: string) => {
  mocks.tabState = {
    currentTabId: "t1",
    tabsById: new Map<string, unknown>([["t1", { mode }]]),
  };
};

const getRedisRadios = (content: Element | null) =>
  Array.from(
    content?.querySelectorAll<HTMLElement>('[role="radio"]') ?? []
  ).filter((radio) =>
    radio.parentElement?.textContent?.includes("sql-editor.redis-command")
  );

beforeEach(async () => {
  vi.clearAllMocks();

  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });
  mocks.getInstanceResource.mockReturnValue(mockInstance);
  mocks.orderBy.mockImplementation((arr: unknown[]) => arr);

  setTabMode("SAVED_QUERY");
  mocks.editorState = {
    project: "projects/p1",
    resultRowsLimit: 1000,
    redisCommandOption: 0,
  };
  mocks.queryDataPolicy = {
    allowAdminDataSource: true,
    maximumResultRows: Number.MAX_VALUE,
  };
  // useConnectionOfCurrentSQLEditorTab now returns plain values:
  // { connection, database, instance, environment }.
  mocks.connectionResult = {
    database: { name: "instances/inst1/databases/mydb" },
    connection: mockConnection,
  };

  ({ QueryContextSettingPopover } = await import(
    "./QueryContextSettingPopover"
  ));
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("QueryContextSettingPopover", () => {
  test("returns null when current tab mode is ADMIN", () => {
    setTabMode("ADMIN");
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    expect(container.querySelector("[data-testid='popover']")).toBeNull();
    unmount();
  });

  test("renders trigger button with ChevronDown when mode is not ADMIN", () => {
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    expect(container.querySelector("[data-testid='popover']")).not.toBeNull();
    const trigger = container.querySelector("[data-testid='popover-trigger'] button");
    expect(trigger).toHaveAttribute("aria-label", "sql-editor.query-context.settings");
    expect(trigger).toHaveAttribute("type", "button");
    // The SVG icon (ChevronDown) should be present somewhere in the trigger
    expect(container.querySelector("svg")).not.toBeNull();
    unmount();
  });

  test("renders data source options from instance.dataSources", () => {
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    const content = container.querySelector("[data-testid='popover-content']");
    // Should have radio options for each data source + automatic.
    const radios = content?.querySelectorAll('[role="radio"]') ?? [];
    // automatic + 2 data sources = 3
    expect(radios.length).toBeGreaterThanOrEqual(3);
    unmount();
  });

  test("clicking a data source label calls tabStore.updateCurrentTab with updated connection", () => {
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    const content = container.querySelector("[data-testid='popover-content']");
    const labels = Array.from(content?.querySelectorAll("label") ?? []);
    // Second label is first real data source (ds-admin), first is "Automatic"
    const dsLabel = labels[1] as HTMLLabelElement;
    act(() => {
      // React synthetic events fire from direct click; native click triggers the label
      // which causes the radio's onChange to fire via React's synthetic event delegation.
      dsLabel.click();
    });
    expect(mocks.updateCurrentTab).toHaveBeenCalled();
    unmount();
  });

  test("Redis sub-group does not render when engine is not REDIS", () => {
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    const content = container.querySelector("[data-testid='popover-content']");
    const redisRadios = getRedisRadios(content);
    expect(redisRadios.length).toBe(0);
    unmount();
  });

  test("Redis sub-group renders when engine is REDIS", () => {
    // Engine.REDIS = 8 (from common_pb.d.ts)
    mocks.getInstanceResource.mockReturnValue({
      ...mockInstance,
      engine: 8,
    });
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    const content = container.querySelector("[data-testid='popover-content']");
    const redisRadios = getRedisRadios(content);
    expect(redisRadios.length).toBe(2);
    unmount();
  });

  test("offers Explain with its shortcut when given one, and runs it", () => {
    const onExplain = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover onExplain={onExplain} />
    );
    render();
    const explain = Array.from(container.querySelectorAll("button")).find(
      (el) => el.textContent?.startsWith("sql-editor.explain")
    );
    expect(explain?.textContent).toContain("cmd_or_ctrl+E");

    act(() => explain?.click());
    expect(onExplain).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("leaves Explain out when not given one, and disables it on request", () => {
    const explainButtons = (element: ReactElement) => {
      const { container, render, unmount } = renderIntoContainer(element);
      render();
      const buttons = Array.from(container.querySelectorAll("button")).filter(
        (el) => el.textContent?.startsWith("sql-editor.explain")
      );
      const disabled = buttons.map((el) => el.disabled);
      unmount();
      return disabled;
    };
    expect(explainButtons(<QueryContextSettingPopover />)).toEqual([]);
    expect(
      explainButtons(
        <QueryContextSettingPopover onExplain={vi.fn()} explainDisabled />
      )
    ).toEqual([true]);
    expect(
      explainButtons(
        <QueryContextSettingPopover
          onExplain={vi.fn()}
          explainDisabledReason="needs bb.sql.explain"
        />
      )
    ).toEqual([true]);
  });

  test("MaxRowCountSelect renders inside popover content", () => {
    const { container, render, unmount } = renderIntoContainer(
      <QueryContextSettingPopover />
    );
    render();
    const content = container.querySelector("[data-testid='popover-content']");
    expect(
      content?.querySelector("[data-testid='max-row-count-select']")
    ).not.toBeNull();
    unmount();
  });
});

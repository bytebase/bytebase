import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QueryOption_ExplainFormat } from "@/types/proto-es/v1/sql_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string, fallback?: string) => fallback ?? key,
  })),
  // Stubbed state read by the migrated Zustand selector hooks.
  tabState: {
    currentTabId: "t1",
    tabsById: new Map<string, unknown>(),
  },
  currentTab: null as unknown,
  isDisconnected: false,
  resultRowsLimit: 500,
  updateCurrentTab: vi.fn(),
  useUIStateStore: vi.fn(),
  getSavedQueryByName: vi.fn<(name: string) => unknown>(),
  useSavedQueryAndTab: vi.fn(),
  useConnectionOfCurrentSQLEditorTab: vi.fn(),
  allowAdmin: true,
  isSavedQueryWritableV1: vi.fn(() => true),
  canCreateSavedQueryInProject: vi.fn(() => true),
  keyboardShortcutStr: vi.fn((s: string) => s),
  emit: vi.fn(),
  useProductIntro: vi.fn(),
  canExplain: true,
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({
  useUIStateStore: mocks.useUIStateStore,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      getSavedQueryByName: mocks.getSavedQueryByName,
      // `EditorAction.handleRunQuery` records the data-query intro flag via
      // the migrated preferences slice. Tests don't assert against this, so a
      // bare noop keeps the call surface satisfied.
      saveIntroStateByKey: vi.fn(),
    }),
  },
}));

vi.mock("@/hooks/useSavedQueryAndTab", () => ({
  useSavedQueryAndTab: mocks.useSavedQueryAndTab,
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useConnectionOfCurrentSQLEditorTab: mocks.useConnectionOfCurrentSQLEditorTab,
  useSQLEditorAllowAdmin: () => mocks.allowAdmin,
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (selector: (s: unknown) => unknown) =>
    selector(mocks.tabState),
  useCurrentSQLEditorTab: () => mocks.currentTab,
  useIsDisconnected: () => mocks.isDisconnected,
  getSQLEditorTabsState: () => ({ updateCurrentTab: mocks.updateCurrentTab }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (s: unknown) => unknown) =>
    selector({ resultRowsLimit: mocks.resultRowsLimit }),
}));

vi.mock("@/utils", () => ({
  isSavedQueryWritableV1: mocks.isSavedQueryWritableV1,
  canCreateSavedQueryInProject: mocks.canCreateSavedQueryInProject,
  keyboardShortcutStr: mocks.keyboardShortcutStr,
  instanceV1AllowsExplain: (engine: Engine) => engine !== Engine.REDIS,
  isDev: () => true,
  MAX_UPLOAD_FILE_SIZE_MB: 100,
}));

vi.mock("@/utils/iam/permission", () => ({
  hasProjectPermissionV2: () => mocks.canExplain,
}));

vi.mock("@/utils/v1/database", () => ({
  getDatabaseProject: () => ({ name: "projects/p1" }),
}));

vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: mocks.emit },
}));

vi.mock("@/lib/productIntro", () => ({
  RUN_QUERY_PRODUCT_INTRO: "run-query",
  useProductIntro: mocks.useProductIntro,
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
    className,
    "aria-label": ariaLabel,
    "data-product-intro-target": productIntroTarget,
  }: {
    children: React.ReactNode;
    onClick?: (e: React.MouseEvent) => void;
    disabled?: boolean;
    className?: string;
    "aria-label"?: string;
    "data-product-intro-target"?: string;
  }) => (
    <button
      data-testid="button"
      aria-label={ariaLabel}
      className={className}
      data-product-intro-target={productIntroTarget}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children, render }: { children: React.ReactNode; render?: React.ReactElement }) => render ?? <>{children}</>,
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover">{children}</div>
  ),
  PopoverTrigger: ({ render }: { render?: React.ReactElement }) => (
    <div data-testid="popover-trigger">{render}</div>
  ),
  PopoverContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover-content">{children}</div>
  ),
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="dropdown-menu">{children}</div>
  ),
  DropdownMenuTrigger: ({ render }: { render?: React.ReactElement }) => (
    <div data-testid="dropdown-menu-trigger">{render}</div>
  ),
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="dropdown-menu-content">{children}</div>
  ),
  DropdownMenuItem: ({
    children,
    disabled,
    onClick,
  }: {
    children: React.ReactNode;
    disabled?: boolean;
    onClick?: () => void;
  }) => (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/input", () => ({
  Input: (props: React.InputHTMLAttributes<HTMLInputElement>) => (
    <input data-testid="file-input" {...props} />
  ),
}));

vi.mock("./StandardPanel/FileContentPreviewModal", () => ({
  FileContentPreviewModal: () => (
    <div data-testid="file-content-preview-modal" />
  ),
}));
vi.mock("./ChooserGroup", () => ({
  ChooserGroup: () => <div data-testid="chooser-group" />,
}));
vi.mock("./ContainerChooser", () => ({
  ContainerChooser: ({ variant }: { variant?: string }) => (
    <div data-testid="run-container-chooser" data-variant={variant} />
  ),
}));
vi.mock("./OpenAIButton", () => ({
  OpenAIButton: () => <div data-testid="openai-button" />,
}));
vi.mock("./QueryContextSettingPopover", () => ({
  QueryContextSettingPopover: ({
    disabled,
    explainDisabledReason,
    onExplain,
  }: {
    disabled?: boolean;
    explainDisabledReason?: string;
    onExplain?: () => void;
  }) => (
    <div
      data-testid="query-context-setting-popover"
      data-disabled={String(disabled)}
      data-explain-disabled-reason={explainDisabledReason}
    >
      {onExplain && (
        <button type="button" onClick={onExplain}>
          explain
        </button>
      )}
    </div>
  ),
}));
vi.mock("./SharePopoverBody", () => ({
  SharePopoverBody: () => <div data-testid="share-popover-body" />,
}));

let EditorAction: typeof import("./EditorAction").EditorAction;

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

type SetupOptions = {
  mode?: "SAVED_QUERY" | "ADMIN";
  isDisconnected?: boolean;
  statement?: string;
  status?: "CLEAN" | "DIRTY" | "SAVING";
  savedQuery?: string;
  engine?: Engine;
  table?: string;
};

const setup = (options: SetupOptions = {}) => {
  const {
    mode = "SAVED_QUERY",
    isDisconnected = false,
    statement = "SELECT 1",
    status = "DIRTY",
    savedQuery,
    engine = Engine.POSTGRES,
    table,
  } = options;

  const currentTab = {
    id: "t1",
    mode,
    statement,
    selectedStatement: "",
    status,
    savedQuery,
    connection: { database: "databases/db1", table },
    editorState: { selection: null },
  };
  const saveIntroStateByKey = vi.fn();

  // Drive the migrated Zustand selector hooks off this single tab.
  mocks.currentTab = currentTab;
  mocks.isDisconnected = isDisconnected;
  mocks.resultRowsLimit = 500;
  mocks.tabState = {
    currentTabId: "t1",
    tabsById: new Map<string, unknown>([["t1", currentTab]]),
  };
  const updateCurrentTab = mocks.updateCurrentTab;

  mocks.useUIStateStore.mockReturnValue({ saveIntroStateByKey });
  mocks.getSavedQueryByName.mockImplementation(() => ({
    name: savedQuery ?? "",
    database: "databases/db1",
  }));
  mocks.useSavedQueryAndTab.mockReturnValue({
    currentSheet: savedQuery ? { name: savedQuery, title: "sheet" } : undefined,
    isCreator: false,
    isReadOnly: false,
  });
  // useConnectionOfCurrentSQLEditorTab returns plain values now.
  mocks.useConnectionOfCurrentSQLEditorTab.mockReturnValue({
    instance: { engine },
  });

  return { currentTab, updateCurrentTab, saveIntroStateByKey };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.useTranslation.mockReturnValue({
    t: (key: string, fallback?: string) => fallback ?? key,
  });
  mocks.isSavedQueryWritableV1.mockReturnValue(true);
  mocks.canCreateSavedQueryInProject.mockReturnValue(true);
  mocks.allowAdmin = true;
  mocks.canExplain = true;
  ({ EditorAction } = await import("./EditorAction"));
});

describe("EditorAction", () => {
  test("1. Run button fires onExecute with current statement + connection", () => {
    setup();
    const onExecute = vi.fn();

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={onExecute} />
    );
    render();

    const runButton = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.textContent?.includes("common.run")) as
      | HTMLButtonElement
      | undefined;
    expect(runButton).toHaveTextContent("common.run");
    expect(runButton?.textContent).not.toContain("limit");
    expect(runButton?.disabled).toBe(false);

    act(() => {
      runButton?.click();
    });

    expect(onExecute).toHaveBeenCalledWith(
      expect.objectContaining({
        statement: "SELECT 1",
        engine: Engine.POSTGRES,
        explain: false,
      })
    );

    unmount();
  });

  test("Run's dropdown explains what Run would run, in the drawable format", () => {
    setup();
    const onExecute = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={onExecute} />
    );
    render();
    const button = (label: string) =>
      Array.from(container.querySelectorAll("button")).find(
        (el) => el.textContent === label
      );

    act(() => button("explain")?.click());
    expect(onExecute).toHaveBeenLastCalledWith(
      expect.objectContaining({
        statement: "SELECT 1",
        explain: true,
        queryOption: expect.objectContaining({
          explainFormat: QueryOption_ExplainFormat.JSON,
        }),
      })
    );
    unmount();
  });

  test("Run's dropdown says why Explain is off without bb.sql.explain", () => {
    setup();
    mocks.canExplain = false;
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();
    expect(
      container
        .querySelector("[data-testid='query-context-setting-popover']")
        ?.getAttribute("data-explain-disabled-reason")
    ).toBe("sql-editor.query-plan-requires-explain");
    unmount();
  });

  test("Run's dropdown leaves Explain out for an engine without one", () => {
    setup({ engine: Engine.REDIS });
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();
    const labels = Array.from(container.querySelectorAll("button")).map(
      (el) => el.textContent
    );
    expect(labels).not.toContain("explain");
    unmount();
  });

  test("2. Run button is disabled when disconnected OR statement empty", () => {
    setup({ statement: "" });

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();

    const runButton = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.textContent?.includes("common.run")) as
      | HTMLButtonElement
      | undefined;
    expect(runButton?.disabled).toBe(true);
    expect(
      container
        .querySelector("[data-testid='query-context-setting-popover']")
        ?.getAttribute("data-disabled")
    ).toBe("false");

    unmount();
  });

  test.each([
    { isDisconnected: false, statement: "SELECT 1", disabled: false },
    { isDisconnected: true, statement: "SELECT 1", disabled: true },
    { isDisconnected: false, statement: "", disabled: true },
  ])(
    "highlights Run only when connection and statement are ready",
    ({ isDisconnected, statement, disabled }) => {
      setup({ isDisconnected, statement });

      const { container, render, unmount } = renderIntoContainer(
        <EditorAction onExecute={vi.fn()} />
      );
      render();

      expect(mocks.useProductIntro).toHaveBeenCalledWith({
        id: "run-query",
        title: "workspace-setup-guide.steps.query-data",
        description: "workspace-setup-guide.descriptions.query-data",
        disabled,
      });
      expect(
        container.querySelector('[data-product-intro-target="run-query"]')
      ).not.toBeNull();

      unmount();
    }
  );

  test("CosmosDB Run button renders an inline container selector when container is missing", () => {
    setup({ engine: Engine.COSMOSDB });
    const onExecute = vi.fn();

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={onExecute} />
    );
    render();

    expect(
      container
        .querySelector("[data-testid='run-container-chooser']")
        ?.getAttribute("data-variant")
    ).toBe("run");
    expect(onExecute).not.toHaveBeenCalled();
    expect(
      container
        .querySelector("[data-testid='query-context-setting-popover']")
        ?.getAttribute("data-disabled")
    ).toBe("false");

    unmount();
  });

  test("3. In ADMIN mode, renders Exit-Admin button instead of Run", () => {
    const { updateCurrentTab } = setup({ mode: "ADMIN" });

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();

    const exitBtn = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.textContent?.includes("sql-editor.admin-mode.exit")) as
      | HTMLButtonElement
      | undefined;
    expect(exitBtn).not.toBeUndefined();

    // No Run button
    const runButton = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.textContent?.includes("common.run"));
    expect(runButton).toBeUndefined();

    act(() => {
      exitBtn?.click();
    });
    expect(updateCurrentTab).toHaveBeenCalledWith({ mode: "SAVED_QUERY" });

    unmount();
  });

  test("4. Save button disabled when status=CLEAN; emits save-sheet when dirty", () => {
    const { currentTab } = setup({ status: "DIRTY" });

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();

    const saveBtn = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.getAttribute("aria-label") === "common.save") as
      | HTMLButtonElement
      | undefined;
    expect(saveBtn).not.toBeUndefined();
    expect(saveBtn?.disabled).toBe(false);

    act(() => {
      saveBtn?.click();
    });
    expect(mocks.emit).toHaveBeenCalledWith("save-sheet", { tab: currentTab });

    unmount();
  });

  test.each([
    { savedQuery: "", statement: "SELECT 1", canCreate: true, save: true, share: false },
    { savedQuery: "", statement: "SELECT 1", canCreate: false, save: false, share: false },
    { savedQuery: "", statement: "  ", canCreate: true, save: false, share: false },
    { savedQuery: "projects/p/savedQueries/q", statement: "SELECT 1", canCreate: true, save: false, share: true },
  ])("toolbar for a clean tab: %o", ({ savedQuery, statement, canCreate, save, share }) => {
    const { currentTab } = setup({ status: "CLEAN", savedQuery, statement });
    mocks.canCreateSavedQueryInProject.mockReturnValue(canCreate);
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();
    const saveButton = container.querySelector<HTMLButtonElement>(
      '[aria-label="common.save"]'
    )!;
    const shareButton = container.querySelector<HTMLButtonElement>(
      '[aria-label="common.share"]'
    )!;
    expect(shareButton.disabled).toBe(!share);
    expect(saveButton.disabled).toBe(!save);
    if (save) {
      act(() => saveButton.click());
      expect(mocks.emit).toHaveBeenCalledWith("save-sheet", { tab: currentTab });
    }
    unmount();
  });

  test("5. Share button disabled when disconnected or empty statement", () => {
    setup({ isDisconnected: true });

    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();

    const shareBtn = Array.from(
      container.querySelectorAll("[data-testid='button']")
    ).find((el) => el.getAttribute("aria-label") === "common.share") as
      | HTMLButtonElement
      | undefined;
    expect(shareBtn).not.toBeUndefined();
    expect(shareBtn?.disabled).toBe(true);

    unmount();
  });

  test("6. Toolbar places connection chooser beside Run and puts Upload SQL + Admin mode in More menu", () => {
    const { updateCurrentTab } = setup();
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();

    const actionLeft = container.querySelector(".action-left")!;
    const actionRight = container.querySelector(".action-right")!;
    expect(
      actionLeft.querySelector("[data-testid='chooser-group']")
    ).not.toBeNull();
    expect(
      actionRight.querySelector("[data-testid='openai-button']")
    ).not.toBeNull();
    expect(
      actionRight.querySelector('[aria-label="common.more"]')
    ).not.toBeNull();

    const menuItems = Array.from(
      actionRight.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')
    );
    const uploadItem = menuItems.find((el) =>
      el.textContent?.includes("sql-editor.upload-file")
    );
    const adminItem = menuItems.find((el) =>
      el.textContent?.includes("sql-editor.admin-mode.self")
    );
    expect(uploadItem?.disabled).toBe(false);
    expect(adminItem).toBeDefined();
    expect(adminItem?.disabled).toBe(false);

    act(() => {
      adminItem?.click();
    });
    expect(updateCurrentTab).toHaveBeenCalledWith({ mode: "ADMIN" });

    unmount();
  });

  test("Upload SQL is disabled for a read-only saved query", () => {
    setup({ savedQuery: "projects/p1/savedQueries/q1" });
    mocks.useSavedQueryAndTab.mockReturnValue({ isReadOnly: true });
    const { container, render, unmount } = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    render();
    const upload = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')
    ).find((item) => item.textContent?.includes("sql-editor.upload-file"));
    expect(upload?.disabled).toBe(true);
    expect(container.querySelector<HTMLInputElement>('input[type="file"]')?.disabled).toBe(true);
    unmount();
  });

  test("7. Admin mode menu item is hidden without permission and disabled when disconnected", () => {
    mocks.allowAdmin = false;
    setup();
    const hiddenView = renderIntoContainer(<EditorAction onExecute={vi.fn()} />);
    hiddenView.render();
    expect(
      Array.from(
        hiddenView.container.querySelectorAll('[role="menuitem"]')
      ).find((el) => el.textContent?.includes("sql-editor.admin-mode.self"))
    ).toBeUndefined();
    hiddenView.unmount();

    mocks.allowAdmin = true;
    setup({ isDisconnected: true });
    const disconnectedView = renderIntoContainer(
      <EditorAction onExecute={vi.fn()} />
    );
    disconnectedView.render();
    const adminItem = Array.from(
      disconnectedView.container.querySelectorAll<HTMLButtonElement>(
        '[role="menuitem"]'
      )
    ).find((el) => el.textContent?.includes("sql-editor.admin-mode.self"));
    expect(adminItem?.disabled).toBe(true);
    disconnectedView.unmount();
  });
});

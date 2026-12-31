import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { SQLEditorTab } from "@/types/sqlEditor/tab";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // The migrated TabList reads tabs via the Zustand selector hooks
  // (`useOpenTabList` / `useSQLEditorTabState`) and imperative actions via
  // `getSQLEditorTabsState()`. `tabState` is the stub the selectors run
  // against; `getSQLEditorTabsState` returns the same object.
  tabState: { currentTabId: "", openTabList: [] } as {
    currentTabId: string;
    openTabList: SQLEditorTab[];
    setCurrentTabId?: (id: string) => void;
    closeTab?: (id: string) => void;
    addTab?: () => SQLEditorTab;
  },
  closeTab: vi.fn(),
  setCurrentTabId: vi.fn(),
  createSavedQuery: vi.fn().mockResolvedValue(undefined),
  setShowConnectionPanel: vi.fn(),
  addTab: vi.fn(),
  editorState: {
    project: "projects/proj1",
    projectContextReady: true,
  },
  canCreateSavedQueryInProject: vi.fn(() => true),
  tabListEventsOn:
    vi.fn<(event: string, h: (p: unknown) => void) => () => void>(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => mocks.tabState,
  useOpenTabList: () => mocks.tabState.openTabList,
  useSQLEditorTabState: (selector: (s: typeof mocks.tabState) => unknown) =>
    selector(mocks.tabState),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: (
    selector: (s: {
      createSavedQuery: typeof mocks.createSavedQuery;
      setShowConnectionPanel: typeof mocks.setShowConnectionPanel;
    }) => unknown
  ) =>
    selector({
      createSavedQuery: mocks.createSavedQuery,
      setShowConnectionPanel: mocks.setShowConnectionPanel,
    }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => mocks.editorState,
  useSQLEditorEditorState: (
    selector: (s: typeof mocks.editorState) => unknown
  ) => selector(mocks.editorState),
}));

vi.mock("@/utils", () => ({
  canCreateSavedQueryInProject: mocks.canCreateSavedQueryInProject,
}));

vi.mock("@/modules/sql-editor/model/TabList/events", () => ({
  tabListEvents: { on: mocks.tabListEventsOn, emit: vi.fn() },
}));

vi.mock("scroll-into-view-if-needed", () => ({
  default: vi.fn(),
}));

// Minimal @dnd-kit stubs — we're not testing drag behavior here.
vi.mock("@dnd-kit/core", () => ({
  DndContext: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  closestCenter: vi.fn(),
  PointerSensor: class {},
  useSensor: vi.fn(),
  useSensors: vi.fn(() => []),
}));

vi.mock("@dnd-kit/sortable", () => ({
  SortableContext: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  horizontalListSortingStrategy: vi.fn(),
  useSortable: vi.fn(() => ({
    attributes: {},
    listeners: {},
    setNodeRef: vi.fn(),
    transform: null,
    transition: null,
    isDragging: false,
  })),
}));

// Stub the TabItem composed subtree so we can assert on rendered tabs
// without pulling Label/Prefix/Suffix internals.
vi.mock("./TabItem/TabItem", () => ({
  TabItem: ({
    tab,
    onSelect,
    onClose,
    onContextMenu,
  }: {
    tab: SQLEditorTab;
    index: number;
    onSelect: (tab: SQLEditorTab, i: number) => void;
    onClose: (tab: SQLEditorTab, i: number) => void;
    onContextMenu: (tab: SQLEditorTab, i: number, e: React.MouseEvent) => void;
  }) => (
    <div
      data-testid="tab-item"
      data-tab-id={tab.id}
      onClick={() => onSelect(tab, 0)}
      onMouseDown={(e) => {
        if (e.button === 2)
          onContextMenu(tab, 0, e as unknown as React.MouseEvent);
      }}
    >
      <button
        data-testid={`close-${tab.id}`}
        onClick={(e) => {
          e.stopPropagation();
          onClose(tab, 0);
        }}
      />
    </div>
  ),
}));

vi.mock("./TabContextMenu", () => ({
  TabContextMenu: () => <div data-testid="tab-context-menu" />,
}));

vi.mock("@/components/ui/alert-dialog", () => ({
  AlertDialog: ({
    open,
    children,
  }: {
    open?: boolean;
    children: React.ReactNode;
    onOpenChange?: (v: boolean) => void;
  }) => (
    <div data-testid="alert-dialog" data-open={String(open ?? false)}>
      {open ? children : null}
    </div>
  ),
  AlertDialogContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="alert-dialog-content">{children}</div>
  ),
  AlertDialogTitle: ({ children }: { children: React.ReactNode }) => (
    <h2>{children}</h2>
  ),
  AlertDialogDescription: ({ children }: { children: React.ReactNode }) => (
    <p>{children}</p>
  ),
  AlertDialogFooter: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/ui/confirmation-popover", () => ({
  ConfirmationPopover: ({ open, anchor, onConfirm, onOpenChange }: { open: boolean; anchor?: HTMLElement; onConfirm: () => void; onOpenChange: (open: boolean) => void }) => (
    <div data-testid="confirmation-popover" data-open={String(open)} data-anchor={anchor?.getAttribute("data-testid")}>
      {open && <><button onClick={() => onOpenChange(false)}>Cancel</button><button onClick={onConfirm}>Discard</button></>}
    </div>
  ),
}));

let TabList: typeof import("./TabList").TabList;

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

const makeTab = (
  id: string,
  overrides: Partial<SQLEditorTab> = {}
): SQLEditorTab =>
  ({
    id,
    title: `t-${id}`,
    mode: "SAVED_QUERY",
    status: "CLEAN",
    ...overrides,
  }) as unknown as SQLEditorTab;

const setup = (tabs: SQLEditorTab[], currentTabId = tabs[0]?.id ?? "") => {
  Object.assign(mocks.tabState, {
    openTabList: tabs,
    currentTabId,
    setCurrentTabId: mocks.setCurrentTabId,
    closeTab: mocks.closeTab,
    addTab: mocks.addTab,
  });
  mocks.tabListEventsOn.mockReturnValue(() => {});
  return { tabStore: mocks.tabState };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.editorState = {
    project: "projects/proj1",
    projectContextReady: true,
  };
  HTMLElement.prototype.scrollTo = vi.fn();
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });
  mocks.canCreateSavedQueryInProject.mockReturnValue(true);
  ({ TabList } = await import("./TabList"));
});

describe("TabList", () => {
  test("allows workspace Home navigation without clearing the retained current query", () => {
    const draft = makeTab("draft", { status: "DIRTY", statement: "SELECT 42;" });
    setup([draft], draft.id);
    const onGoHome = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <TabList homeActive onGoHome={onGoHome} />
    );
    render();
    const home = within(container).getByRole("button", { name: "common.home" });
    expect(home.getAttribute("aria-pressed")).toBe("true");
    expect(home.classList.contains("border-t-primary")).toBe(true);
    act(() => home.click());
    expect(onGoHome).toHaveBeenCalledOnce();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.tabState.currentTabId).toBe(draft.id);
    expect(draft.statement).toBe("SELECT 42;");
    unmount();
  });

  test("selects a retained query before notifying the route owner", () => {
    const draft = makeTab("draft");
    setup([draft], "");
    const onSelectTab = vi.fn((tab: SQLEditorTab) => {
      expect(mocks.setCurrentTabId).toHaveBeenLastCalledWith(tab.id);
    });
    const { container, render, unmount } = renderIntoContainer(
      <TabList onSelectTab={onSelectTab} />
    );
    render();
    act(() => container.querySelector<HTMLElement>("[data-tab-id='draft']")?.click());
    expect(onSelectTab).toHaveBeenCalledWith(draft);
    unmount();
  });

  test("aligns Home and Add with query tabs under one shared top inset", () => {
    setup([makeTab("a")]);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const home = within(container).getByRole("button", { name: "common.home" });
    const add = within(container).getByRole("button", { name: "common.add" });
    const strip = container.querySelector(".bb-sql-editor-tab-list");
    const queryRow = container.querySelector("[data-tab-id='a']")?.parentElement;
    const scrollArea = queryRow?.parentElement;

    expect(strip?.classList.contains("items-end")).toBe(true);
    expect(strip?.classList.contains("pt-0.5")).toBe(true);
    expect(queryRow?.classList.contains("pt-0.5")).toBe(false);
    expect(scrollArea?.classList.contains("overflow-x-auto")).toBe(true);
    expect(scrollArea?.contains(home)).toBe(false);
    expect(scrollArea?.contains(add)).toBe(true);
    for (const control of [home, add]) {
      expect(control.classList.contains("h-8")).toBe(true);
      expect(control.classList.contains("border-t")).toBe(true);
      expect(control.classList.contains("border-x")).toBe(true);
      expect(control.classList.contains("rounded-t-sm")).toBe(true);
      expect(control.classList.contains("rounded-b-none")).toBe(true);
      expect(control.classList.contains("focus-visible:ring-2")).toBe(true);
    }
    unmount();
  });

  test("keeps the pinned Home tab selected with a primary top border", () => {
    setup([makeTab("a")], "");
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const home = within(container).getByRole("button", { name: "common.home" });
    expect(home.getAttribute("aria-pressed")).toBe("true");
    expect(home.classList.contains("border-t-primary")).toBe(true);
    expect(home.classList.contains("text-main")).toBe(true);
    expect(home.classList.contains("bg-background")).toBe(true);
    expect(home.parentElement?.classList.contains("shrink-0")).toBe(true);
    unmount();
  });

  test("returns Home without closing open tabs or discarding an unsaved statement", () => {
    const draft = makeTab("draft", { status: "DIRTY", statement: "SELECT 42;" });
    const saved = makeTab("saved");
    setup([draft, saved], draft.id);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const home = within(container).getByRole("button", { name: "common.home" });
    expect(home.getAttribute("aria-pressed")).toBe("false");
    act(() => home.click());
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("");
    expect(mocks.closeTab).not.toHaveBeenCalled();
    expect(mocks.addTab).not.toHaveBeenCalled();
    expect(mocks.tabState.openTabList).toEqual([draft, saved]);
    expect(draft.statement).toBe("SELECT 42;");
    expect(container.querySelector("[data-testid='confirmation-popover']")?.getAttribute("data-open")).toBe("false");
    unmount();
  });

  test("marks Home as selected while leaving open queries available", () => {
    setup([makeTab("draft", { status: "DIRTY", statement: "SELECT 42;" })], "");
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    expect(within(container).getByRole("button", { name: "common.home" }).getAttribute("aria-pressed")).toBe("true");
    expect(container.querySelectorAll("[data-testid='tab-item']")).toHaveLength(1);
    unmount();
  });

  test("renders one TabItem per tab in the store", () => {
    setup([makeTab("a"), makeTab("b"), makeTab("c")]);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const items = container.querySelectorAll("[data-testid='tab-item']");
    expect(items).toHaveLength(3);
    expect(Array.from(items).map((e) => e.getAttribute("data-tab-id"))).toEqual(
      ["a", "b", "c"]
    );
    unmount();
  });

  test("clicking a tab fires setCurrentTabId", () => {
    setup([makeTab("a"), makeTab("b")], "a");
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const tabB = container.querySelector("[data-tab-id='b']") as HTMLElement;
    act(() => {
      tabB.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("b");
    unmount();
  });

  test("clicking close on a CLEAN tab calls store.closeTab without confirmation", () => {
    setup([makeTab("a"), makeTab("b")]);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    act(() => {
      container
        .querySelector("[data-testid='close-a']")
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.closeTab).toHaveBeenCalledWith("a");
    unmount();
  });

  test("closing a DIRTY saved query opens a contextual confirmation at its persistent close control", async () => {
    setup([makeTab("a", { status: "DIRTY" })]);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    act(() => {
      container
        .querySelector("[data-testid='close-a']")
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    const dialog = container.querySelector("[data-testid='confirmation-popover']");
    expect(dialog?.getAttribute("data-open")).toBe("true");
    expect(dialog?.getAttribute("data-anchor")).toBe("close-a");
    expect(mocks.closeTab).not.toHaveBeenCalled();
    await act(async () => within(dialog as HTMLElement).getByRole("button", { name: "Cancel" }).click());
    expect(mocks.closeTab).not.toHaveBeenCalled();
    unmount();
  });

  test("+ button opens an unsaved local tab and auto-opens the connection drawer", () => {
    setup([makeTab("a")]);
    const callOrder: string[] = [];
    mocks.addTab.mockImplementationOnce(() => {
      callOrder.push("addTab");
      return makeTab("new-tab");
    });
    mocks.setShowConnectionPanel.mockImplementationOnce((open: boolean) => {
      callOrder.push(`setShowConnectionPanel:${open}`);
    });
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const addButton = container.querySelector(
      "[aria-label='common.add']"
    ) as HTMLButtonElement | null;
    expect(addButton).not.toBeNull();
    act(() => {
      addButton?.click();
    });
    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.addTab).toHaveBeenCalledOnce();
    expect(mocks.setShowConnectionPanel).toHaveBeenCalledWith(true);
    expect(callOrder).toEqual(["addTab", "setShowConnectionPanel:true"]);
    unmount();
  });

  test("+ button notifies the route owner about the newly added local tab without opening the connection drawer on workspace home", () => {
    setup([makeTab("retained")]);
    const addedTab = makeTab("new-local", { savedQuery: "", statement: "" });
    mocks.addTab.mockReturnValueOnce(addedTab);
    const onSelectTab = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <TabList homeActive onSelectTab={onSelectTab} />
    );
    render();
    act(() => within(container).getByRole("button", { name: "common.add" }).click());
    expect(onSelectTab).toHaveBeenCalledWith(addedTab);
    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.setShowConnectionPanel).not.toHaveBeenCalled();
    unmount();
  });

  test("+ button does not open the connection drawer without a ready project", () => {
    setup([makeTab("a")]);
    for (const editorState of [
      { project: "", projectContextReady: true },
      { project: "projects/proj1", projectContextReady: false },
    ]) {
      mocks.addTab.mockClear();
      mocks.setShowConnectionPanel.mockClear();
      mocks.editorState = editorState;
      const { container, render, unmount } = renderIntoContainer(<TabList />);
      render();
      act(() =>
        within(container).getByRole("button", { name: "common.add" }).click()
      );
      expect(mocks.addTab).toHaveBeenCalledOnce();
      expect(mocks.setShowConnectionPanel).not.toHaveBeenCalled();
      unmount();
    }
  });

  test("+ button opens a local tab and auto-opens the connection drawer without the create permission", () => {
    // A role can grant SQL Editor access without bb.savedQueries.create.
    // Persisting would 403, so the tab stays local instead of failing.
    mocks.canCreateSavedQueryInProject.mockReturnValue(false);
    setup([makeTab("a")]);
    const { container, render, unmount } = renderIntoContainer(<TabList />);
    render();
    const addButton = container.querySelector(
      "[aria-label='common.add']"
    ) as HTMLButtonElement | null;
    act(() => {
      addButton?.click();
    });
    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.addTab).toHaveBeenCalled();
    expect(mocks.setShowConnectionPanel).toHaveBeenCalledWith(true);
    unmount();
  });

  test("subscribes to close-tab bus event on mount", () => {
    setup([makeTab("a")]);
    const { render, unmount } = renderIntoContainer(<TabList />);
    render();
    expect(mocks.tabListEventsOn).toHaveBeenCalledWith(
      "close-tab",
      expect.any(Function)
    );
    unmount();
  });
});

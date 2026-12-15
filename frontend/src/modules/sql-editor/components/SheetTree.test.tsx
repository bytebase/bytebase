import type { ReactElement } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, forwardRef } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { SavedQueryFolderNode } from "@/modules/sql-editor/model/Sheet";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

// Stub ResizeObserver — not provided by jsdom
globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

// ---- hoisted mocks ----------------------------------------------------------

const mocks = vi.hoisted(() => ({
  getSavedQuery: vi.fn(),
  listSavedQueries: vi.fn(),
  canSearchSavedQueriesInProject: vi.fn(() => true),
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  appStore: {
    getSavedQueryByName: vi.fn(),
    getOrFetchSavedQueryByName: vi.fn(),
    notify: vi.fn(),
    deleteSavedQueryByName: vi.fn(),
    patchSavedQuery: vi.fn(),
    updateSavedQueryStar: vi.fn(),
  } as {
    getSavedQueryByName: ReturnType<typeof vi.fn>;
    getOrFetchSavedQueryByName: ReturnType<typeof vi.fn>;
    notify: ReturnType<typeof vi.fn>;
    deleteSavedQueryByName: ReturnType<typeof vi.fn>;
    patchSavedQuery: ReturnType<typeof vi.fn>;
    updateSavedQueryStar: ReturnType<typeof vi.fn>;
  },
  getSQLEditorTabsState: vi.fn(),
  project: "projects/proj1",
  // SQL Editor store mock — only `createSavedQuery` is used by SheetTree.
  createSavedQuery: vi.fn().mockResolvedValue({}),
  useSheetContext: vi.fn(),
  useSheetContextByView: vi.fn(),
  useDropdown: vi.fn(),
  openSavedQueryByName: vi.fn(),
  pushNotification: vi.fn(),
  treeProps: {} as {
    disableDrag?: unknown;
    disableDrop?: unknown;
    onMove?: unknown;
    renderCursor?: unknown;
  },
  dialogOnOpenChange: undefined as ((open: boolean) => void) | undefined,
}));

vi.mock("@/api", () => ({ savedQueryServiceClientConnect: { getSavedQuery: mocks.getSavedQuery, listSavedQueries: mocks.listSavedQueries } }));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/utils", () => ({
  canSearchSavedQueriesInProject: mocks.canSearchSavedQueriesInProject,
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.appStore },
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: mocks.getSQLEditorTabsState,
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (s: { project: string }) => unknown) =>
    selector({ project: mocks.project }),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: (
    selector: (s: { createSavedQuery: typeof mocks.createSavedQuery }) => unknown
  ) => selector({ createSavedQuery: mocks.createSavedQuery }),
}));

vi.mock("@/modules/sql-editor/model/Sheet", () => ({
  useSheetContext: mocks.useSheetContext,
  useSheetContextByView: mocks.useSheetContextByView,
  openSavedQueryByName: mocks.openSavedQueryByName,
  revealNodes: (
    node: SavedQueryFolderNode,
    cb: (n: SavedQueryFolderNode) => unknown
  ) => {
    const results: unknown[] = [];
    const walk = (n: SavedQueryFolderNode) => {
      const r = cb(n);
      if (r !== undefined) results.push(r);
      for (const c of n.children) walk(c);
    };
    walk(node);
    return results;
  },
  revealSavedQueries: (
    node: SavedQueryFolderNode,
    cb: (n: SavedQueryFolderNode) => unknown
  ) => {
    const results: unknown[] = [];
    const walk = (n: SavedQueryFolderNode) => {
      if (n.savedQuery) {
        const r = cb(n);
        if (r !== undefined) results.push(r);
      }
      for (const c of n.children) walk(c);
    };
    walk(node);
    return results;
  },
}));

vi.mock("./useDropdown", () => ({
  useDropdown: mocks.useDropdown,
}));

vi.mock("./filterNode", () => ({
  filterNode: () => () => true,
}));

// Mock Tree primitive — renders all nodes (recursively) via renderNode
type MockTreeItem = {
  id: string;
  data: SavedQueryFolderNode;
  children?: MockTreeItem[];
};
type MockRenderArgs = {
  node: {
    id: string;
    data: MockTreeItem;
    isSelected: boolean;
    isOpen?: boolean;
    willReceiveDrop?: boolean;
  };
  style: React.CSSProperties;
};

vi.mock("@/components/ui/tree", () => ({
  Tree: ({
    data,
    renderNode,
    className,
    disableDrag,
    disableDrop,
    onMove,
    renderCursor,
  }: {
    data: MockTreeItem[];
    renderNode: (args: MockRenderArgs) => React.ReactNode;
    className?: string;
    disableDrag?: unknown;
    disableDrop?: unknown;
    onMove?: unknown;
    renderCursor?: unknown;
  }) => {
    mocks.treeProps = { disableDrag, disableDrop, onMove, renderCursor };
    const renderAll = (items: MockTreeItem[]): React.ReactNode[] =>
      items.flatMap((item) => [
        renderNode({
          node: { id: item.id, data: item, isSelected: false, isOpen: false },
          style: {},
        }),
        ...(item.children ? renderAll(item.children) : []),
      ]);
    return (
      <div data-testid="tree" className={className}>
        {renderAll(data)}
      </div>
    );
  },
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({
    children,
    open,
  }: {
    children: React.ReactNode;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
  }) => (
    <div data-testid="dropdown-menu" data-open={String(open ?? false)}>
      {children}
    </div>
  ),
  DropdownMenuTrigger: ({ render }: { render?: React.ReactElement }) => (
    <div data-testid="dropdown-menu-trigger">{render}</div>
  ),
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="dropdown-menu-content">{children}</div>
  ),
  DropdownMenuItem: ({
    children,
    onClick,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
  }) => (
    <div data-testid="dropdown-menu-item" onClick={onClick}>
      {children}
    </div>
  ),
  DropdownMenuSeparator: () => <hr data-testid="dropdown-menu-separator" />,
}));

// Mock AlertDialog — renders children when open
vi.mock("@/components/ui/alert-dialog", () => ({
  AlertDialog: ({
    children,
    open,
  }: {
    children: React.ReactNode;
    open?: boolean;
  }) => (
    <div data-testid="alert-dialog" data-open={String(open ?? false)}>
      {open ? children : null}
    </div>
  ),
  AlertDialogContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="alert-dialog-content">{children}</div>
  ),
  AlertDialogTitle: ({ children }: { children: React.ReactNode }) => (
    <h2 data-testid="alert-dialog-title">{children}</h2>
  ),
  AlertDialogDescription: ({ children }: { children?: React.ReactNode }) => (
    <p data-testid="alert-dialog-description">{children ?? null}</p>
  ),
  AlertDialogFooter: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="alert-dialog-footer">{children}</div>
  ),
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ open, children, onOpenChange }: { open?: boolean; children: React.ReactNode; onOpenChange?: (open: boolean) => void }) => {
    mocks.dialogOnOpenChange = onOpenChange;
    return open ? children : null;
  },
  DialogContent: (props: React.ComponentProps<"div">) => (
    <div data-testid="dialog-content" {...props} />
  ),
  DialogTitle: ({ children }: { children: React.ReactNode }) => <h2>{children}</h2>,
  DialogDescription: ({ children }: { children: React.ReactNode }) => <p>{children}</p>,
  DialogFooter: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
}));

// Mock Button
vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
    className,
    size,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
    className?: string;
    size?: string;
  }) => (
    <button
      data-testid="button"
      data-size={size ?? "default"}
      className={className}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

// Mock Input
vi.mock("@/components/ui/input", () => ({
  Input: forwardRef<
    HTMLInputElement,
    {
      value?: string;
      onChange?: (e: React.ChangeEvent<HTMLInputElement>) => void;
      onBlur?: () => void;
      onKeyDown?: (e: React.KeyboardEvent<HTMLInputElement>) => void;
      id?: string;
      className?: string;
    }
  >(({ value, onChange, onBlur, onKeyDown, id, className }, ref) => (
    <input
      ref={ref}
      data-testid="rename-input"
      id={id}
      className={className}
      value={value ?? ""}
      onChange={onChange}
      onBlur={onBlur}
      onKeyDown={onKeyDown}
      readOnly={!onChange}
    />
  )),
}));

// Mock HighlightLabelText
vi.mock("@/components/HighlightLabelText", () => ({
  HighlightLabelText: ({
    text,
    className,
  }: {
    text: string;
    className?: string;
  }) => (
    <span data-testid="highlight-label" className={className}>
      {text}
    </span>
  ),
}));

// Mock TreeNodePrefix
vi.mock("./TreeNodePrefix", () => ({
  TreeNodePrefix: () => <span data-testid="tree-node-prefix" />,
}));

// Mock SharePopoverBody — its router/store imports pull in native deps that
// jsdom can't load; the share popover behavior is covered by its own suite.
vi.mock("./SharePopoverBody", () => ({
  SharePopoverBody: () => <div data-testid="share-popover-body" />,
}));

// Mock Popover primitives to avoid Base UI Popover portal internals.
vi.mock("@/components/ui/popover", () => ({
  Popover: ({
    children,
    open,
  }: {
    children: React.ReactNode;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
  }) => (
    <div data-testid="popover" data-open={String(open ?? false)}>
      {open ? children : null}
    </div>
  ),
  PopoverTrigger: () => <div data-testid="popover-trigger" />,
  PopoverContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover-content">{children}</div>
  ),
}));

// Mock TreeNodeSuffix
vi.mock("./TreeNodeSuffix", () => ({
  TreeNodeSuffix: ({
    onToggleStar,
    node,
  }: {
    node: SavedQueryFolderNode;
    view: string;
    onToggleStar?: (args: { savedQuery: string; starred: boolean }) => void;
    onSharePanelShow?: (e: React.MouseEvent, node: SavedQueryFolderNode) => void;
    onContextMenuShow?: (
      e: React.MouseEvent,
      node: SavedQueryFolderNode
    ) => void;
  }) => (
    <div
      data-testid="tree-node-suffix"
      onClick={() => {
        if (node.savedQuery) {
          onToggleStar?.({ savedQuery: node.savedQuery.name, starred: true });
        }
      }}
    />
  ),
}));

// ---- helpers ----------------------------------------------------------------

const makeFolderNode = (
  key: string,
  children: SavedQueryFolderNode[] = [],
  editable = false
): SavedQueryFolderNode => ({
  key,
  label: key.split("/").slice(-1)[0],
  editable,
  children,
  empty: children.length === 0,
});

const makeSavedQueryNode = (
  key: string,
  name = "savedQueries/ws1"
): SavedQueryFolderNode => ({
  key,
  label: key.split("/").slice(-1)[0],
  editable: false,
  children: [],
  empty: true,
  savedQuery: {
    name,
    title: "My Query",
    folders: [],
    type: "savedQuery",
  },
});

const makeLoadMoreNode = (key: string): SavedQueryFolderNode => ({
  key,
  label: "common.load-more",
  editable: false,
  isLeaf: true,
  loadMore: true,
  children: [],
});

// `useSheetContext()` exposes `expandedKeys` / `selectedKeys` as plain
// values plus setters. We model the live state behind a `value` holder so
// assertions like `expandedKeys.value.has(...)` can read it, and wire the
// component's `setExpandedKeys` setter to mutate that same holder.
const makeExpandedKeysRef = (keys: string[] = []) => ({
  value: new Set(keys),
});
const makeSelectedKeysRef = (keys: string[] = []) => ({
  value: new Set(keys),
});
const makeEditingNodeRef = () => ({ value: undefined as unknown });

const setupDefaultMocks = () => {
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });

  const rootNode = makeFolderNode("/my", [
    makeFolderNode("/my/folder1", [makeSavedQueryNode("/my/folder1/ws1")]),
    makeSavedQueryNode("/my/ws2"),
  ]);

  const expandedKeys = makeExpandedKeysRef(["/my"]);
  const selectedKeys = makeSelectedKeysRef();
  const editingNode = makeEditingNodeRef();

  const folderContext = {
    rootPath: "/my",
    listSubFolders: vi.fn((_parent: string): string[] => []),
    isSubFolder: vi.fn(() => false),
    moveFolder: vi.fn(),
    removeFolder: vi.fn(),
    addFolder: vi.fn((path: string) => path),
    ensureFolderPath: vi.fn((path: string) => path),
  };

  const sheetContext = {
    filter: { keyword: "", onlyShowStarred: false },
    get selectedKeys() {
      return Array.from(selectedKeys.value);
    },
    get expandedKeys() {
      return expandedKeys.value;
    },
    get editingNode() {
      return editingNode.value;
    },
    batchUpdateSavedQueryFolders: vi.fn(),
    batchUpdateSavedQueryFolderPaths: vi.fn(),
    setExpandedKeys: vi.fn(
      (next: Set<string> | ((prev: Set<string>) => Set<string>)) => {
        expandedKeys.value =
          typeof next === "function" ? next(expandedKeys.value) : next;
      }
    ),
    setSelectedKeys: vi.fn((next: string[]) => {
      selectedKeys.value = new Set(next);
    }),
    setEditingNode: vi.fn((next: unknown) => {
      editingNode.value = next;
    }),
  };

  const viewContext = {
    isInitialized: true,
    isLoading: false,
    isFetchingNextPage: false,
    hasMore: false,
    hasMoreForFolder: vi.fn((_folderKey: string) => false),
    get sheetTree() {
      return viewContext._sheetTree.value;
    },
    _sheetTree: { value: rootNode } as { value: SavedQueryFolderNode },
    fetchSheetList: vi.fn(),
    fetchNextPage: vi.fn(),
    fetchSavedQueriesByFolder: vi.fn(),
    rebuildTree: vi.fn(),
    folderContext,
    getFoldersForSavedQuery: vi.fn((path: string) => [path]),
    events: {
      on: vi.fn(() => () => {}),
      emit: vi.fn(),
    },
  };

  mocks.useSheetContext.mockReturnValue(sheetContext);
  mocks.useSheetContextByView.mockReturnValue(viewContext);
  mocks.appStore.getSavedQueryByName.mockImplementation((name: string) => ({
    name,
    title: "My Query",
    folders: [],
    database: "",
    starred: false,
    creator: "users/test@example.com",
  }));
  mocks.appStore.deleteSavedQueryByName.mockResolvedValue(undefined);
  mocks.appStore.patchSavedQuery.mockResolvedValue({});
  mocks.appStore.updateSavedQueryStar.mockResolvedValue(undefined);
  mocks.getSQLEditorTabsState.mockReturnValue({
    tabsById: new Map(),
    closeTab: vi.fn(),
    updateTab: vi.fn(),
    setCurrentTabId: vi.fn(),
  });
  mocks.createSavedQuery.mockResolvedValue({});
  mocks.useDropdown.mockReturnValue({
    currentNode: undefined,
    options: [],
    savedQueryEntity: undefined,
    showSharePanel: false,
    handleContextMenu: vi.fn(),
    handleSharePanelShow: vi.fn(),
    handleClickOutside: vi.fn(),
  });
  mocks.openSavedQueryByName.mockResolvedValue(undefined);

  return {
    rootNode,
    expandedKeys,
    selectedKeys,
    editingNode,
    folderContext,
    sheetContext,
    viewContext,
  };
};

test("keeps the initialized tree visible while refetching", () => {
  const { viewContext } = setupDefaultMocks();
  viewContext.isLoading = true;

  const { container, render, unmount } = renderIntoContainer(
    <SheetTree view="my" />
  );
  render();

  expect(container.textContent).toContain("folder1");
  expect(container.textContent).toContain("ws2");
  unmount();
});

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
    update: (next: ReactElement) => {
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

let SheetTree: typeof import("./SheetTree").SheetTree;

beforeEach(async () => {
  mocks.getSavedQuery.mockImplementation(async ({ name }: { name: string }) => ({ name }));
  mocks.listSavedQueries.mockResolvedValue({ savedQueries: [], nextPageToken: "" });
  vi.clearAllMocks();
  mocks.canSearchSavedQueriesInProject.mockReturnValue(true);
  setupDefaultMocks();
  ({ SheetTree } = await import("./SheetTree"));
});

afterEach(() => {
  document.body.innerHTML = "";
  vi.resetModules();
});

// ---- tests ------------------------------------------------------------------

describe("SheetTree", () => {
  test("fetches on mount when the caller can discover saved queries", () => {
    const ctx = setupDefaultMocks();
    ctx.viewContext.isInitialized = false;
    const { render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    expect(ctx.viewContext.fetchSheetList).toHaveBeenCalled();
    unmount();
  });

  test("does not fetch without discovery access", () => {
    // A SQL role can grant query access without bb.savedQueries.search, and
    // both the search and folder calls would come back denied on every mount.
    mocks.canSearchSavedQueriesInProject.mockReturnValue(false);
    const ctx = setupDefaultMocks();
    ctx.viewContext.isInitialized = false;
    const { render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    expect(ctx.viewContext.fetchSheetList).not.toHaveBeenCalled();
    unmount();
  });

  test("1. Renders tree from store data", () => {
    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    // Tree primitive is rendered
    const tree = document.body.querySelector("[data-testid='tree']");
    expect(tree).not.toBeNull();
    expect(tree?.className).toContain("[&_[role=treeitem]]:!min-w-0");
    expect(tree?.className).toContain("!overflow-y-visible");
    expect(typeof mocks.treeProps.renderCursor).toBe("function");

    // HighlightLabelText nodes are rendered (root node + children)
    const labels = container.querySelectorAll(
      "[data-testid='highlight-label']"
    );
    expect(labels.length).toBeGreaterThan(0);

    unmount();
  });

  test("2. Click saved query → fires openSavedQueryByName", () => {
    const defaultMocks = setupDefaultMocks();
    // Root node is a folder with a saved query child
    const wsNode = makeSavedQueryNode("/my/ws2");
    const rootNode = makeFolderNode("/my", [wsNode]);
    defaultMocks.viewContext._sheetTree.value = rootNode;

    // Make useDropdown return the saved query node as current
    mocks.useDropdown.mockReturnValue({
      currentNode: undefined,
      options: [],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu: vi.fn(),
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    // Find tree row for the saved query node — it has data-item-key
    const row = container.querySelector(
      `[data-item-key="/my/ws2"]`
    ) as HTMLElement | null;
    expect(row).not.toBeNull();

    // Click on the label area
    const label = row?.querySelector("[data-testid='highlight-label']");
    act(() => {
      label?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(mocks.openSavedQueryByName).toHaveBeenCalledWith(
      expect.objectContaining({
        savedQuery: "savedQueries/ws1",
        forceNewTab: false,
      })
    );

    unmount();
  });

  test("3. Click folder → toggles expand in the sheet context", () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/folder1", []);
    const rootNode = makeFolderNode("/my", [folder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    // expandedKeys starts without /my/folder1
    defaultMocks.expandedKeys.value = new Set(["/my"]);

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const row = container.querySelector(
      `[data-item-key="/my/folder1"]`
    ) as HTMLElement | null;
    expect(row).not.toBeNull();
    expect(row).toHaveClass("py-0.5");

    const prefix = row?.querySelector("[data-testid='tree-node-prefix']");
    act(() => {
      prefix?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    // expandedKeys should now contain /my/folder1
    expect(defaultMocks.expandedKeys.value.has("/my/folder1")).toBe(true);

    unmount();
  });

  test("3b. Opening a locally nonempty folder still fetches its server members", () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/folder1", [
      makeSavedQueryNode("/my/folder1/new-local-ws"),
    ]);
    const rootNode = makeFolderNode("/my", [folder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.expandedKeys.value = new Set(["/my"]);

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const row = container.querySelector(
      `[data-item-key="/my/folder1"]`
    ) as HTMLElement | null;
    const prefix = row?.querySelector("[data-testid='tree-node-prefix']");
    act(() => {
      prefix?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(defaultMocks.viewContext.fetchSavedQueriesByFolder).toHaveBeenCalledWith(
      "/my/folder1"
    );

    unmount();
  });

  test("3c. Already expanded locally nonempty folders are fetched", () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/folder1", [
      makeSavedQueryNode("/my/folder1/new-local-ws"),
    ]);
    const rootNode = makeFolderNode("/my", [folder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.expandedKeys.value = new Set(["/my", "/my/folder1"]);

    const { render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    expect(defaultMocks.viewContext.fetchSavedQueriesByFolder).toHaveBeenCalledWith(
      "/my/folder1"
    );

    unmount();
  });

  test("4. Multi-select mode renders checkboxes; toggle fires onCheckedNodesChange", () => {
    const defaultMocks = setupDefaultMocks();
    const wsNode = makeSavedQueryNode("/my/ws2");
    const rootNode = makeFolderNode("/my", [wsNode]);
    defaultMocks.viewContext._sheetTree.value = rootNode;

    const onCheckedNodesChange = vi.fn();

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        multiSelectMode={true}
        checkedNodes={[]}
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={onCheckedNodesChange}
      />
    );
    render();

    // Checkboxes should be present
    const checkboxes = container.querySelectorAll("input[type='checkbox']");
    expect(checkboxes.length).toBeGreaterThan(0);

    // The important assertion is that checkboxes are rendered when in
    // multi-select mode.
    expect(checkboxes.length).toBeGreaterThan(0);

    // Trigger the onChange handler via React's nativeEvent mechanism.
    // React uses the nativeInputValueSetter for value-based inputs but for
    // checkboxes, `click()` fires a click + change sequence.
    act(() => {
      const cb = checkboxes[0] as HTMLInputElement;
      // Use React's reconciler-aware click dispatch
      cb.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    // onCheckedNodesChange should have been called by the checkbox onChange
    expect(onCheckedNodesChange).toHaveBeenCalled();

    unmount();
  });

  test("4b. Multi-select folder selection skips load-more nodes", () => {
    const defaultMocks = setupDefaultMocks();
    const wsNode = makeSavedQueryNode("/my/folder1/ws1");
    const loadMoreNode = makeLoadMoreNode(
      "__savedQuery_load_more__:/my/folder1"
    );
    const folderNode = makeFolderNode(
      "/my/folder1",
      [wsNode, loadMoreNode],
      true
    );
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/my", [
      folderNode,
    ]);

    const onCheckedNodesChange = vi.fn();

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        multiSelectMode={true}
        checkedNodes={[]}
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={onCheckedNodesChange}
      />
    );
    render();

    const row = container.querySelector(
      `[data-item-key="/my/folder1"]`
    ) as HTMLElement | null;
    const checkbox = row?.querySelector("input[type='checkbox']");

    act(() => {
      checkbox?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(onCheckedNodesChange).toHaveBeenCalledWith(
      expect.not.arrayContaining([loadMoreNode])
    );

    unmount();
  });

  test("5. Right-click → opens context menu with items", () => {
    const defaultMocks = setupDefaultMocks();
    const wsNode = makeSavedQueryNode("/my/ws2");
    const rootNode = makeFolderNode("/my", [wsNode]);
    defaultMocks.viewContext._sheetTree.value = rootNode;

    const handleContextMenu = vi.fn();
    mocks.useDropdown.mockReturnValue({
      currentNode: wsNode,
      options: [
        { type: "item", key: "rename", label: "Rename" },
        { type: "item", key: "delete", label: "Delete" },
      ],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu,
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    // One DropdownMenu lives at the SheetTree root with items derived from
    // useDropdown's options. Verify both items render.
    const menuItems = container.querySelectorAll(
      "[data-testid='dropdown-menu-item']"
    );
    expect(menuItems.length).toBe(2);
    expect(menuItems[0].textContent).toBe("Rename");
    expect(menuItems[1].textContent).toBe("Delete");

    // Right-click on a row fires handleContextMenu (via openMenuAtPoint).
    const row = container.querySelector(
      `[data-item-key="/my/ws2"]`
    ) as HTMLElement | null;
    expect(row).not.toBeNull();
    act(() => {
      row?.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true }));
    });

    expect(handleContextMenu).toHaveBeenCalled();

    unmount();
  });

  test("does not open the context menu for draft rows", () => {
    const defaultMocks = setupDefaultMocks();
    const draftNode = makeSavedQueryNode(
      "/draft/explorer",
      "data-explorer-tab"
    );
    if (draftNode.savedQuery) {
      draftNode.savedQuery.type = "draft";
    }
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/draft", [
      draftNode,
    ]);

    const handleContextMenu = vi.fn();
    mocks.useDropdown.mockReturnValue({
      currentNode: undefined,
      options: [],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu,
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree view="draft" />
    );
    render();

    const row = container.querySelector(
      `[data-item-key="/draft/explorer"]`
    );
    expect(row).not.toBeNull();
    act(() => {
      row?.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true }));
    });

    expect(handleContextMenu).not.toHaveBeenCalled();

    unmount();
  });

  test("does not open the context menu for shared folders", () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/shared/folder");
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/shared", [
      folder,
    ]);
    defaultMocks.viewContext.folderContext.rootPath = "/shared";

    const handleContextMenu = vi.fn();
    mocks.useDropdown.mockReturnValue({
      currentNode: undefined,
      options: [],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu,
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree view="shared" />
    );
    render();

    const row = container.querySelector(
      '[data-item-key="/shared/folder"]'
    );
    act(() => {
      row?.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true }));
    });

    expect(handleContextMenu).not.toHaveBeenCalled();

    unmount();
  });

  test("6. Delete confirm → fires appStore.deleteSavedQueryByName", async () => {
    const defaultMocks = setupDefaultMocks();
    const wsNode = makeSavedQueryNode("/my/ws2", "savedQueries/ws2");
    const rootNode = makeFolderNode("/my", [wsNode]);
    defaultMocks.viewContext._sheetTree.value = rootNode;

    const deleteSavedQueryByName = vi.fn().mockResolvedValue(undefined);
    mocks.appStore.deleteSavedQueryByName = deleteSavedQueryByName;

    mocks.useDropdown.mockReturnValue({
      currentNode: wsNode,
      options: [{ type: "item", key: "delete", label: "Delete" }],
      savedQueryEntity: { name: "savedQueries/ws2" },
      showSharePanel: false,
      handleContextMenu: vi.fn(),
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    // Find and click the "Delete" menu item → opens the delete-sheet dialog
    const deleteItem = Array.from(
      container.querySelectorAll("[data-testid='dropdown-menu-item']")
    ).find((el) => el.textContent === "Delete") as HTMLElement | undefined;
    expect(deleteItem).not.toBeUndefined();

    await act(async () => {
      deleteItem?.click();
    });

    // The contextual confirmation stays open until the write succeeds.
    const dialog = container.querySelector('[data-testid="popover-content"]')!;
    const deleteButton = Array.from(dialog.querySelectorAll("button")).find(
      (button) => button.textContent === "common.delete"
    )!;
    await act(async () => deleteButton.click());

    expect(deleteSavedQueryByName).toHaveBeenCalledWith("savedQueries/ws2", { byCaller: true });
    expect(dialog).not.toBeInTheDocument();

    unmount();
  });

  test("duplicates a saved query directly without prompting and ignores a pending repeat", async () => {
    const defaults = setupDefaultMocks();
    const query = makeSavedQueryNode("/my/query", "savedQueries/source");
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [query]);
    mocks.appStore.getOrFetchSavedQueryByName.mockResolvedValue({ name: "savedQueries/source", title: "Source", folder: "reports/daily", database: "instances/main/databases/app", content: new TextEncoder().encode("SELECT 7;") });
    let finish!: () => void;
    mocks.createSavedQuery.mockReturnValue(new Promise<void>((resolve) => { finish = resolve; }));
    mocks.useDropdown.mockReturnValue({ currentNode: query, options: [{ type: "item", key: "duplicate", label: "Duplicate" }], savedQueryEntity: undefined, showSharePanel: false, handleContextMenu: vi.fn(), handleSharePanelShow: vi.fn(), handleClickOutside: vi.fn() });
    const { container, render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    const duplicate = container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!;
    await act(async () => { duplicate.click(); duplicate.click(); });
    expect(mocks.createSavedQuery).toHaveBeenCalledExactlyOnceWith({ title: "Source", statement: "SELECT 7;", folders: ["reports", "daily"], database: "instances/main/databases/app", signal: expect.any(AbortSignal) });
    expect(container.querySelector('[data-testid="alert-dialog"][data-open="true"]')).toBeNull();
    expect(mocks.appStore.patchSavedQuery).not.toHaveBeenCalled();
    await act(async () => finish());
    unmount();
  });

  test("deleting loaded folder contents retains unloaded queries by moving remaining paths to root", async () => {
    const defaults = setupDefaultMocks();
    const folder = makeFolderNode("/my/reports", [makeSavedQueryNode("/my/reports/loaded", "savedQueries/loaded"), makeLoadMoreNode("/my/reports/more")]);
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [folder]);
    defaults.viewContext.getFoldersForSavedQuery.mockReturnValue(["reports"]);
    mocks.useDropdown.mockReturnValue({ currentNode: folder, options: [{ type: "item", key: "delete", label: "Delete" }], savedQueryEntity: undefined, showSharePanel: false, handleContextMenu: vi.fn(), handleSharePanelShow: vi.fn(), handleClickOutside: vi.fn() });
    const { container, render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    await act(async () => container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!.click());
    const confirm = Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "sheet.hint-tips.delete-loaded-sheets");
    expect(confirm).toBeTruthy();
    await act(async () => confirm!.click());
    expect(mocks.appStore.deleteSavedQueryByName).toHaveBeenCalledExactlyOnceWith("savedQueries/loaded", { byCaller: true });
    expect(defaults.sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledWith("my", [{ sourceFolder: ["reports"], targetFolder: [] }], { byCaller: true });
    expect(defaults.folderContext.removeFolder).toHaveBeenCalledWith("/my/reports");
    unmount();
  });

  test("6b. Delete folder moves all folder paths to root via batch folder update", async () => {
    const defaultMocks = setupDefaultMocks();
    const loadedSavedQuery = makeSavedQueryNode(
      "/my/old/loaded",
      "savedQueries/loaded"
    );
    const oldFolder = makeFolderNode("/my/old", [loadedSavedQuery]);
    const rootNode = makeFolderNode("/my", [oldFolder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.viewContext.getFoldersForSavedQuery.mockImplementation(
      (path: string) =>
        path
          .replace("/my", "")
          .split("/")
          .map((part) => part.trim())
          .filter(Boolean)
    );
    defaultMocks.folderContext.listSubFolders.mockImplementation(
      (parent: string) =>
        parent === "/my/old" ? ["/my/old/child", "/my/old/child/grand"] : []
    );

    mocks.useDropdown.mockReturnValue({
      currentNode: oldFolder,
      options: [{ type: "item", key: "delete", label: "Delete" }],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu: vi.fn(),
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const deleteItem = Array.from(
      container.querySelectorAll("[data-testid='dropdown-menu-item']")
    ).find((el) => el.textContent === "Delete") as HTMLElement | undefined;
    expect(deleteItem).not.toBeUndefined();

    await act(async () => {
      deleteItem?.click();
    });

    const moveToRootButton = Array.from(
      document.body.querySelectorAll(
        "[data-testid='dialog-content'] [data-testid='button']"
      )
    ).find(
      (button) => button.textContent === "sheet.hint-tips.move-to-root-folder"
    ) as HTMLElement | undefined;
    expect(moveToRootButton).not.toBeUndefined();

    await act(async () => {
      moveToRootButton?.click();
      await new Promise((r) => setTimeout(r, 10));
    });

    expect(
      defaultMocks.sheetContext.batchUpdateSavedQueryFolderPaths
    ).toHaveBeenCalledWith("my", [
      { sourceFolder: ["old"], targetFolder: [] },
      { sourceFolder: ["old", "child"], targetFolder: [] },
      { sourceFolder: ["old", "child", "grand"], targetFolder: [] },
    ], { byCaller: true });
    expect(
      defaultMocks.sheetContext.batchUpdateSavedQueryFolders
    ).not.toHaveBeenCalled();
    expect(defaultMocks.folderContext.removeFolder).toHaveBeenCalledWith(
      "/my/old"
    );

    unmount();
  });

  const expectFolderAlert = (container: HTMLElement, message: string) => {
    const dialog = container.querySelector('[data-testid="dialog-content"]')!;
    const alerts = dialog.querySelectorAll('[role="alert"]');
    expect(alerts).toHaveLength(1);
    expect(alerts[0]).toHaveTextContent(message);
    expect(alerts[0].parentElement).toBe(dialog);
    expect(dialog).toHaveClass("flex", "flex-col", "gap-4");
    return alerts[0];
  };

  test("keeps a failed folder choice open and retries only queries that did not delete", async () => {
    const defaults = setupDefaultMocks();
    const folder = makeFolderNode("/my/reports", [makeSavedQueryNode("/my/reports/first", "savedQueries/first"), makeSavedQueryNode("/my/reports/second", "savedQueries/second")]);
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [folder]);
    defaults.viewContext.getFoldersForSavedQuery.mockReturnValue(["reports"]);
    let failed = false;
    mocks.appStore.deleteSavedQueryByName.mockImplementation(async (name: string) => {
      if (name === "savedQueries/second" && !failed) { failed = true; throw new Error("Unavailable"); }
    });
    mocks.useDropdown.mockReturnValue({ currentNode: folder, options: [{ type: "item", key: "delete", label: "Delete" }], savedQueryEntity: undefined, showSharePanel: false, handleContextMenu: vi.fn(), handleSharePanelShow: vi.fn(), handleClickOutside: vi.fn() });
    const { container, render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    await act(async () => container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!.click());
    const confirm = () => Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "sheet.hint-tips.delete-loaded-sheets")!;
    for (const button of container.querySelectorAll('[data-testid="dialog-content"] button')) {
      expect(button).toHaveAttribute("data-size", "sm");
    }
    await act(async () => confirm().click());
    expectFolderAlert(container, "common.failed");
    expect(defaults.folderContext.removeFolder).not.toHaveBeenCalled();
    expect(defaults.sheetContext.batchUpdateSavedQueryFolderPaths).not.toHaveBeenCalled();
    await act(async () => confirm().click());
    expect(mocks.appStore.deleteSavedQueryByName.mock.calls.filter(([name]) => name === "savedQueries/first")).toHaveLength(1);
    expect(mocks.appStore.deleteSavedQueryByName.mock.calls.filter(([name]) => name === "savedQueries/second")).toHaveLength(2);
    expect(defaults.folderContext.removeFolder).toHaveBeenCalledWith("/my/reports");
    unmount();
  });

  const setupFolderDropCollision = () => {
    const defaults = setupDefaultMocks();
    const moving = makeFolderNode("/my/source/reports");
    const destination = makeFolderNode("/my/dest", [
      makeFolderNode("/my/dest/reports"),
    ]);
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [
      makeFolderNode("/my/source", [moving]),
      destination,
    ]);
    const tree = renderIntoContainer(<SheetTree view="my" />);
    tree.render();
    const drop = () =>
      (mocks.treeProps.onMove as (args: unknown) => Promise<void>)({
        dragNodes: [{ data: { data: moving } }],
        parentNode: { data: { data: destination } },
      });
    const choice = (label: string) =>
      Array.from(
        tree.container.querySelectorAll<HTMLButtonElement>(
          '[data-testid="dialog-content"] button'
        )
      ).find((button) => button.textContent === label);
    return { ...tree, ...defaults, drop, choice };
  };

  test("keeps a colliding folder move pending through the write and retries a failed merge only on demand", async () => {
    const { drop, choice, container, sheetContext, folderContext, unmount } =
      setupFolderDropCollision();
    let rejectWrite!: (reason: Error) => void;
    sheetContext.batchUpdateSavedQueryFolderPaths.mockReturnValueOnce(
      new Promise<void>((_, reject) => {
        rejectWrite = reject;
      })
    );
    const moved = vi.fn();
    let pendingMove!: Promise<void>;
    try {
      await act(async () => {
        pendingMove = drop().then(moved, moved);
      });
      await act(async () => { choice("common.merge")!.click(); choice("common.merge")!.click(); });
      await act(async () => { mocks.dialogOnOpenChange?.(false); await drop(); });
      expect(choice("common.cancel")).toBeDisabled();
      expect(choice("common.merge")).toBeDisabled();
      expect(sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledOnce();
      expect(moved).not.toHaveBeenCalled();
      expect(folderContext.moveFolder).not.toHaveBeenCalled();
      await act(async () => rejectWrite(new ConnectError("write rejected", Code.FailedPrecondition)));
      expectFolderAlert(container, "common.failed");
      expect(choice("common.merge")).toBeEnabled();
      expect(moved).not.toHaveBeenCalled();
      expect(sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledTimes(1);
      await act(async () => {
        choice("common.merge")!.click();
        await pendingMove;
      });
      expect(sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledTimes(2);
      expect(folderContext.moveFolder).toHaveBeenCalledExactlyOnceWith(
        "/my/source/reports",
        "/my/dest/reports"
      );
      expect(choice("common.merge")).toBeUndefined();
    } finally {
      unmount();
    }
  });

  test("stops folder merge after an unknown write outcome without rereading or repeating it", async () => {
    const { drop, choice, container, sheetContext, folderContext, unmount } = setupFolderDropCollision();
    sheetContext.batchUpdateSavedQueryFolderPaths.mockRejectedValueOnce(new ConnectError("reply lost", Code.Unavailable));
    let pendingMove!: Promise<void>;
    try {
      await act(async () => { pendingMove = drop(); });
      await act(async () => choice("common.merge")!.click());
      const alert = expectFolderAlert(container, "common.action-outcome-unknown");
      expect(alert).toHaveClass("text-main");
      expect(alert.querySelector("svg")).toHaveClass("lucide-triangle-alert");
      expect(choice("common.merge")).toBeDisabled();
      expect(choice("common.cancel")).toBeEnabled();
      await act(async () => choice("common.merge")!.click());
      expect(sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledOnce();
      expect(folderContext.moveFolder).not.toHaveBeenCalled();
      await act(async () => choice("common.cancel")!.click());
      await pendingMove;
    } finally {
      unmount();
    }
  });

  test.each(["cancel", "unmount"])(
    "settles the colliding drop without a write on %s",
    async (exit) => {
      const { drop, choice, sheetContext, unmount } = setupFolderDropCollision();
      let pendingMove!: Promise<void>;
      await act(async () => {
        pendingMove = drop();
      });
      if (exit === "cancel") {
        await act(async () => choice("common.cancel")!.click());
        unmount();
      } else {
        unmount();
      }
      await pendingMove;
      expect(sheetContext.batchUpdateSavedQueryFolderPaths).not.toHaveBeenCalled();
    }
  );

  test("bulk deletion promises settle on cancellation and unmount without deleting", async () => {
    setupDefaultMocks();
    const handle = { current: null } as { current: import("./SheetTree").SheetTreeHandle | null };
    const { container, render, unmount } = renderIntoContainer(<SheetTree ref={handle} view="my" />);
    render();
    let settled = false;
    act(() => { void handle.current!.handleMultiDelete([makeSavedQueryNode("/my/query")]).then(() => { settled = true; }); });
    expect(settled).toBe(false);
    await act(async () => container.querySelector<HTMLButtonElement>('[data-testid="popover-content"] button')!.click());
    expect(settled).toBe(true);
    settled = false;
    act(() => { void handle.current!.handleMultiDelete([makeSavedQueryNode("/my/query")]).then(() => { settled = true; }); });
    await act(async () => unmount());
    expect(settled).toBe(true);
    expect(mocks.appStore.deleteSavedQueryByName).not.toHaveBeenCalled();
  });

  test("reconciles a lost committed delete through a complete project-scoped governance read before folder cleanup", async () => {
    const defaults = setupDefaultMocks();
    const name = "projects/proj1/savedQueries/lost";
    const folder = makeFolderNode("/my/reports", [makeSavedQueryNode("/my/reports/lost", name)]);
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [folder]);
    defaults.viewContext.getFoldersForSavedQuery.mockReturnValue(["reports"]);
    mocks.appStore.deleteSavedQueryByName.mockRejectedValue(new Error("Response lost"));
    mocks.getSavedQuery.mockRejectedValue(new ConnectError("Not found or no access", Code.NotFound));
    mocks.listSavedQueries.mockResolvedValueOnce({ savedQueries: [{ name: "projects/proj1/savedQueries/other" }], nextPageToken: "next" }).mockResolvedValueOnce({ savedQueries: [], nextPageToken: "" });
    const closeTab = vi.fn();
    mocks.getSQLEditorTabsState.mockReturnValue({ tabsById: new Map([["lost-tab", { id: "lost-tab", savedQuery: name }]]), closeTab });
    mocks.useDropdown.mockReturnValue({ currentNode: folder, options: [{ type: "item", key: "delete", label: "Delete" }], savedQueryEntity: undefined, showSharePanel: false, handleContextMenu: vi.fn(), handleSharePanelShow: vi.fn(), handleClickOutside: vi.fn() });
    const { container, render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    await act(async () => container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!.click());
    const confirm = Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "sheet.hint-tips.delete-loaded-sheets")!;
    await act(async () => confirm.click());
    expect(mocks.appStore.deleteSavedQueryByName).toHaveBeenCalledExactlyOnceWith(name, { byCaller: true });
    expect(mocks.getSavedQuery.mock.calls[0][0].name).toBe(name);
    expect(mocks.listSavedQueries.mock.calls.map(([request]) => ({ parent: request.parent, pageToken: request.pageToken }))).toEqual([{ parent: "projects/proj1", pageToken: "" }, { parent: "projects/proj1", pageToken: "next" }]);
    expect(defaults.viewContext.fetchSheetList).toHaveBeenCalledExactlyOnceWith({ byCaller: true });
    expect(defaults.sheetContext.batchUpdateSavedQueryFolderPaths).toHaveBeenCalledWith("my", [{ sourceFolder: ["reports"], targetFolder: [] }], { byCaller: true });
    expect(defaults.folderContext.removeFolder).toHaveBeenCalledWith("/my/reports");
    expect(closeTab).toHaveBeenCalledWith("lost-tab");
    unmount();
  });

  test.each([
    ["single", "present"],
    ["bulk", "present"],
    ["single", "refresh failed"],
    ["bulk", "refresh failed"],
  ])(
    "%s delete shows only verification and never replays on Verify (%s)",
    async (mode, outcome) => {
      const defaults = setupDefaultMocks();
      const name = "projects/proj1/savedQueries/uncertain";
      const node = makeSavedQueryNode("/my/uncertain", name);
      const names = mode === "bulk" ? [name, "projects/proj1/savedQueries/other"] : [name];
      const nodes = [node, ...names.slice(1).map((key) => makeSavedQueryNode("/my/other", key))];
      defaults.viewContext._sheetTree.value = makeFolderNode("/my", nodes);
      mocks.appStore.deleteSavedQueryByName.mockRejectedValue(new Error("Response lost"));
      mocks.getSavedQuery.mockRejectedValue(new ConnectError("Not found or no access", Code.NotFound));
      mocks.listSavedQueries.mockRejectedValue(new ConnectError("No List permission", Code.PermissionDenied));
      mocks.useDropdown.mockReturnValue({
        currentNode: node,
        options: [{ type: "item", key: "delete", label: "Delete" }],
        savedQueryEntity: { name },
        showSharePanel: false,
        handleContextMenu: vi.fn(),
        handleSharePanelShow: vi.fn(),
        handleClickOutside: vi.fn(),
      });
      const handle = { current: null } as { current: import("./SheetTree").SheetTreeHandle | null };
      const { container, render, unmount } = renderIntoContainer(<SheetTree ref={handle} view="my" />);
      try {
        render();
        if (mode === "bulk") {
          act(() => { void handle.current!.handleMultiDelete(nodes); });
        } else {
          await act(async () => container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!.click());
        }
        const dialog = container.querySelector('[data-testid="popover-content"]')!;
        const button = (label: string) =>
          Array.from(dialog.querySelectorAll("button")).find((item) => item.textContent === label)!;
        await act(async () => button("common.delete").click());
        expect(dialog.querySelectorAll('[role="alert"]')).toHaveLength(1);
        expect(dialog.querySelector('[role="alert"]')).toHaveTextContent("sheet.hint-tips.delete-status-unverified");
        expect(button("common.delete")).toBeDisabled();
        if (outcome === "present") {
          mocks.getSavedQuery.mockImplementation(async ({ name }) => ({ name }));
        } else {
          mocks.listSavedQueries.mockResolvedValue({ savedQueries: [], nextPageToken: "" });
          defaults.viewContext.fetchSheetList.mockRejectedValueOnce(new Error("Refresh failed"));
        }
        await act(async () => button("common.verify").click());
        expect(dialog).toBeInTheDocument();
        expect(button("common.delete")).toBeEnabled();
        if (outcome === "present") {
          expect(dialog.querySelector('[role="alert"]')).toBeNull();
        } else {
          expect(dialog.querySelectorAll('[role="alert"]')).toHaveLength(1);
          expect(dialog.querySelector('[role="alert"]')).toHaveTextContent("common.failed");
          expect(defaults.viewContext.fetchSheetList).toHaveBeenCalledExactlyOnceWith({ byCaller: true });
          await act(async () => button("common.delete").click());
          expect(defaults.viewContext.fetchSheetList).toHaveBeenCalledTimes(2);
        }
        expect(mocks.appStore.deleteSavedQueryByName.mock.calls).toEqual(
          names.map((key) => [key, { byCaller: true }])
        );
      } finally {
        unmount();
      }
    }
  );

  test("masked NotFound and an unavailable governance read block both delete replay and folder movement until verification", async () => {
    const defaults = setupDefaultMocks();
    const name = "projects/proj1/savedQueries/uncertain";
    const folder = makeFolderNode("/my/reports", [makeSavedQueryNode("/my/reports/uncertain", name)]);
    defaults.viewContext._sheetTree.value = makeFolderNode("/my", [folder]);
    mocks.appStore.deleteSavedQueryByName.mockRejectedValue(new Error("Response lost"));
    mocks.getSavedQuery.mockRejectedValue(new ConnectError("Not found or no access", Code.NotFound));
    mocks.listSavedQueries.mockRejectedValue(new ConnectError("No List permission", Code.PermissionDenied));
    const closeTab = vi.fn();
    mocks.getSQLEditorTabsState.mockReturnValue({ tabsById: new Map([["open-tab", { id: "open-tab", savedQuery: name }]]), closeTab });
    mocks.useDropdown.mockReturnValue({ currentNode: folder, options: [{ type: "item", key: "delete", label: "Delete" }], savedQueryEntity: undefined, showSharePanel: false, handleContextMenu: vi.fn(), handleSharePanelShow: vi.fn(), handleClickOutside: vi.fn() });
    const { container, render, unmount } = renderIntoContainer(<SheetTree view="my" />);
    render();
    const action = () => Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "sheet.hint-tips.delete-loaded-sheets")!;
    await act(async () => container.querySelector<HTMLElement>('[data-testid="dropdown-menu-item"]')!.click());
    await act(async () => action().click());
    expect(action()).toBeDisabled();
    const move = Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "sheet.hint-tips.move-to-root-folder")!;
    expect(move).toBeDisabled();
    expect(defaults.sheetContext.batchUpdateSavedQueryFolderPaths).not.toHaveBeenCalled();
    expect(closeTab).not.toHaveBeenCalled();
    mocks.getSavedQuery.mockResolvedValue({ name });
    const verify = Array.from(container.querySelectorAll<HTMLButtonElement>('[data-testid="dialog-content"] button')).find((button) => button.textContent === "common.verify")!;
    const alert = expectFolderAlert(container, "sheet.hint-tips.delete-status-unverified");
    expect(alert).toHaveClass("text-main");
    expect(alert.querySelector("svg")).toHaveClass("lucide-triangle-alert");
    expect(verify.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(verify.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3", "gap-2");
    expect(verify).toHaveClass("h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    await act(async () => verify.click());
    expect(container.querySelector('[data-testid="dialog-content"] [role="alert"]')).toBeNull();
    expect(mocks.appStore.deleteSavedQueryByName).toHaveBeenCalledTimes(1);
    expect(action()).toBeEnabled();
    mocks.appStore.deleteSavedQueryByName.mockResolvedValue(undefined);
    await act(async () => action().click());
    expect(mocks.appStore.deleteSavedQueryByName).toHaveBeenCalledTimes(2);
    expect(defaults.folderContext.removeFolder).toHaveBeenCalledWith("/my/reports");
    unmount();
  });

  test("6c. Delete locally empty folder still moves backend-known folders to root", async () => {
    const defaultMocks = setupDefaultMocks();
    const oldFolder = makeFolderNode("/my/old");
    const rootNode = makeFolderNode("/my", [oldFolder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.viewContext.getFoldersForSavedQuery.mockImplementation(
      (path: string) =>
        path
          .replace("/my", "")
          .split("/")
          .map((part) => part.trim())
          .filter(Boolean)
    );
    defaultMocks.folderContext.listSubFolders.mockImplementation(
      (parent: string) => (parent === "/my/old" ? ["/my/old/child"] : [])
    );

    mocks.useDropdown.mockReturnValue({
      currentNode: oldFolder,
      options: [{ type: "item", key: "delete", label: "Delete" }],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu: vi.fn(),
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const deleteItem = Array.from(
      container.querySelectorAll("[data-testid='dropdown-menu-item']")
    ).find((el) => el.textContent === "Delete") as HTMLElement | undefined;
    expect(deleteItem).not.toBeUndefined();

    await act(async () => {
      deleteItem?.click();
      await new Promise((r) => setTimeout(r, 10));
    });

    expect(
      defaultMocks.sheetContext.batchUpdateSavedQueryFolderPaths
    ).toHaveBeenCalledWith("my", [
      { sourceFolder: ["old"], targetFolder: [] },
      { sourceFolder: ["old", "child"], targetFolder: [] },
    ], undefined);
    expect(defaultMocks.folderContext.removeFolder).toHaveBeenCalledWith(
      "/my/old"
    );

    unmount();
  });

  test("7. Load more button fetches the next page", async () => {
    const defaultMocks = setupDefaultMocks();
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/my", [
      {
        key: "__savedQuery_load_more__:/my",
        label: "common.load-more",
        editable: false,
        isLeaf: true,
        loadMore: true,
        loadMoreFolderKey: "/my",
        children: [],
      },
    ]);

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const loadMoreRow = container.querySelector(
      `[data-item-key="__savedQuery_load_more__:/my"]`
    ) as HTMLElement | null;
    expect(loadMoreRow).not.toBeNull();
    const loadMoreWrapper = loadMoreRow?.querySelector(
      "[data-testid='load-more-wrapper']"
    );
    const loadMoreButton = loadMoreRow?.querySelector("[data-testid='button']");
    expect(loadMoreButton).not.toBeNull();
    expect(loadMoreWrapper?.classList.contains("flex-1")).toBe(true);
    expect(loadMoreWrapper?.classList.contains("text-left")).toBe(true);
    expect(loadMoreButton?.classList.contains("tree-label")).toBe(true);
    expect(loadMoreButton?.classList.contains("flex-1")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-accent")).toBe(true);
    expect(loadMoreButton?.classList.contains("text-control")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-control-light")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-xs")).toBe(true);
    expect(loadMoreButton?.classList.contains("cursor-pointer")).toBe(true);
    expect(loadMoreButton?.classList.contains("pb-1")).toBe(true);
    expect(loadMoreButton?.textContent).toBe("···common.load-more");

    await act(async () => {
      loadMoreWrapper?.dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(defaultMocks.viewContext.fetchNextPage).not.toHaveBeenCalled();

    await act(async () => {
      loadMoreButton?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(defaultMocks.viewContext.fetchNextPage).toHaveBeenCalledWith("/my");

    unmount();
  });

  test("7b. Folder load more button fetches that folder's next page", async () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/alpha", [
      makeSavedQueryNode("/my/alpha/ws1"),
      {
        key: "__savedQuery_load_more__:/my/alpha",
        label: "common.load-more",
        editable: false,
        isLeaf: true,
        loadMore: true,
        loadMoreFolderKey: "/my/alpha",
        children: [],
      },
    ]);
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/my", [folder]);
    defaultMocks.expandedKeys.value = new Set(["/my", "/my/alpha"]);

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const loadMoreRow = container.querySelector(
      `[data-item-key="__savedQuery_load_more__:/my/alpha"]`
    ) as HTMLElement | null;
    expect(loadMoreRow).not.toBeNull();
    const loadMoreWrapper = loadMoreRow?.querySelector(
      "[data-testid='load-more-wrapper']"
    );
    const loadMoreButton = loadMoreRow?.querySelector("[data-testid='button']");
    expect(loadMoreButton).not.toBeNull();
    expect(loadMoreWrapper?.classList.contains("flex-1")).toBe(true);
    expect(loadMoreWrapper?.classList.contains("text-left")).toBe(true);
    expect(loadMoreButton?.classList.contains("tree-label")).toBe(true);
    expect(loadMoreButton?.classList.contains("flex-1")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-accent")).toBe(true);
    expect(loadMoreButton?.classList.contains("text-control")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-control-light")).toBe(false);
    expect(loadMoreButton?.classList.contains("text-xs")).toBe(true);
    expect(loadMoreButton?.classList.contains("cursor-pointer")).toBe(true);
    expect(loadMoreButton?.classList.contains("pb-1")).toBe(true);
    expect(loadMoreButton?.textContent).toBe("···common.load-more");

    await act(async () => {
      loadMoreWrapper?.dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(defaultMocks.viewContext.fetchNextPage).not.toHaveBeenCalled();

    await act(async () => {
      loadMoreButton?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(defaultMocks.viewContext.fetchNextPage).toHaveBeenCalledWith(
      "/my/alpha"
    );

    unmount();
  });

  test("7c. Load more rows are inert for tree actions", () => {
    const defaultMocks = setupDefaultMocks();
    const loadMoreNode = makeLoadMoreNode("__savedQuery_load_more__:/my");
    const folderNode = makeFolderNode("/my/folder", [], true);
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/my", [
      folderNode,
      loadMoreNode,
    ]);

    const handleContextMenu = vi.fn();
    mocks.useDropdown.mockReturnValue({
      currentNode: undefined,
      options: [],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu,
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const loadMoreRow = container.querySelector(
      `[data-item-key="__savedQuery_load_more__:/my"]`
    ) as HTMLElement | null;
    expect(loadMoreRow).not.toBeNull();

    act(() => {
      loadMoreRow?.dispatchEvent(
        new MouseEvent("contextmenu", { bubbles: true })
      );
    });
    expect(handleContextMenu).not.toHaveBeenCalled();

    const disableDrag = mocks.treeProps.disableDrag as
      | ((data: { data: SavedQueryFolderNode }) => boolean)
      | undefined;
    expect(disableDrag?.({ data: loadMoreNode })).toBe(true);
    expect(disableDrag?.({ data: folderNode })).toBe(false);

    const disableDrop = mocks.treeProps.disableDrop as
      | ((args: {
          parentNode?: { data: { data: SavedQueryFolderNode } } | null;
          dragNodes: { data: { data: SavedQueryFolderNode } }[];
        }) => boolean)
      | undefined;
    expect(
      disableDrop?.({
        parentNode: { data: { data: loadMoreNode } },
        dragNodes: [{ data: { data: folderNode } }],
      })
    ).toBe(true);
    expect(
      disableDrop?.({
        parentNode: { data: { data: folderNode } },
        dragNodes: [{ data: { data: loadMoreNode } }],
      })
    ).toBe(true);

    unmount();
  });

  test("7d. Add folder ignores load-more nodes when generating a name", async () => {
    const defaultMocks = setupDefaultMocks();
    const existingFolder = makeFolderNode("/my/new folder", [], true);
    const loadMoreNode = makeLoadMoreNode("__savedQuery_load_more__:/my");
    const rootNode = makeFolderNode(
      "/my",
      [existingFolder, loadMoreNode],
      true
    );
    defaultMocks.viewContext._sheetTree.value = rootNode;

    mocks.useDropdown.mockReturnValue({
      currentNode: rootNode,
      options: [{ type: "item", key: "add-folder", label: "Add folder" }],
      savedQueryEntity: undefined,
      showSharePanel: false,
      handleContextMenu: vi.fn(),
      handleSharePanelShow: vi.fn(),
      handleClickOutside: vi.fn(),
    });

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const addFolderItem = container.querySelector(
      "[data-testid='dropdown-menu-item']"
    ) as HTMLElement | null;

    await act(async () => {
      addFolderItem?.click();
    });

    expect(defaultMocks.viewContext.folderContext.addFolder).toHaveBeenCalledWith(
      "/my/new folder2"
    );
    expect(defaultMocks.sheetContext.setEditingNode).toHaveBeenCalledWith(
      expect.objectContaining({
        rawLabel: "new folder2",
      })
    );

    unmount();
  });

  test("8. Rename input is not clipped by display-mode row overflow", () => {
    const defaultMocks = setupDefaultMocks();
    const wsNode = makeSavedQueryNode("/my/ws-with-long-title");
    const rootNode = makeFolderNode("/my", [wsNode]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.editingNode.value = {
      node: wsNode,
      rawLabel: "bytebase-3.12.2 May 9, 2026, 12:12:02 PM GMT+8",
    };

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const input = container.querySelector(
      "[data-testid='rename-input']"
    ) as HTMLInputElement | null;
    expect(input).not.toBeNull();
    expect(input?.className).toContain("w-full");
    expect(input?.className).toContain("h-6");

    const label = input?.closest(".tree-label");
    expect(label?.className).toContain("overflow-visible");

    const row = input?.closest("[data-item-key='/my/ws-with-long-title']");
    expect(row?.className).toContain("overflow-visible");
    expect(row?.className).toContain("py-0");

    const tree = container.querySelector("[data-testid='tree']");
    expect(tree?.className).toContain(
      "[&_[role=treeitem]]:overflow-visible"
    );

    unmount();
  });

  test("8b. Rename input preserves cursor position while typing", async () => {
    const defaultMocks = setupDefaultMocks();
    const folderNode = makeFolderNode("/my/folder1", [], true);
    defaultMocks.viewContext._sheetTree.value = makeFolderNode("/my", [
      folderNode,
    ]);
    defaultMocks.editingNode.value = {
      node: folderNode,
      rawLabel: "abcdef",
    };

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const input = container.querySelector(
      "[data-testid='rename-input']"
    ) as HTMLInputElement | null;
    expect(input).not.toBeNull();
    input?.setSelectionRange(3, 3);

    await act(async () => {
      if (!input) return;
      const valueSetter = Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set;
      valueSetter?.call(input, "abcXdef");
      input.setSelectionRange(4, 4);
      input.dispatchEvent(new Event("input", { bubbles: true }));
      input.setSelectionRange(7, 7);
    });
    render();
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    expect(input?.selectionStart).toBe(4);
    expect(input?.selectionEnd).toBe(4);

    unmount();
  });

  test("9. Folder rename updates known folder paths with exact batch filters", async () => {
    const defaultMocks = setupDefaultMocks();
    const childFolder = makeFolderNode("/my/old/child");
    const oldFolder = makeFolderNode("/my/old", [childFolder]);
    const rootNode = makeFolderNode("/my", [oldFolder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.editingNode.value = {
      node: oldFolder,
      rawLabel: "new",
    };
    defaultMocks.viewContext.getFoldersForSavedQuery.mockImplementation(
      (path: string) =>
        path
          .replace("/my", "")
          .split("/")
          .map((part) => part.trim())
          .filter(Boolean)
    );
    defaultMocks.folderContext.listSubFolders.mockImplementation(
      (parent: string) => (parent === "/my/old" ? ["/my/old/child"] : [])
    );

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const input = container.querySelector(
      "[data-testid='rename-input']"
    ) as HTMLInputElement | null;
    expect(input).not.toBeNull();

    await act(async () => {
      input?.dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
      await new Promise((resolve) => setTimeout(resolve, 10));
    });

    expect(
      defaultMocks.sheetContext.batchUpdateSavedQueryFolderPaths
    ).toHaveBeenCalledWith("my", [
      { sourceFolder: ["old"], targetFolder: ["new"] },
      { sourceFolder: ["old", "child"], targetFolder: ["new", "child"] },
    ], undefined);
    expect(defaultMocks.viewContext.rebuildTree).toHaveBeenCalled();

    unmount();
  });

  test("10. Opening an empty folder fetches that folder's saved queries", async () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/empty", []);
    const rootNode = makeFolderNode("/my", [folder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.expandedKeys.value = new Set(["/my"]);

    const { container, render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );
    render();

    const row = container.querySelector(
      `[data-item-key="/my/empty"]`
    ) as HTMLElement | null;
    expect(row).not.toBeNull();
    const prefix = row?.querySelector("[data-testid='tree-node-prefix']");

    await act(async () => {
      prefix?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(
      defaultMocks.viewContext.fetchSavedQueriesByFolder
    ).toHaveBeenCalledWith("/my/empty");

    unmount();
  });

  test("11. Already-expanded empty folder fetches after render", async () => {
    const defaultMocks = setupDefaultMocks();
    const folder = makeFolderNode("/my/empty", []);
    const rootNode = makeFolderNode("/my", [folder]);
    defaultMocks.viewContext._sheetTree.value = rootNode;
    defaultMocks.expandedKeys.value = new Set(["/my", "/my/empty"]);

    const { render, unmount } = renderIntoContainer(
      <SheetTree
        view="my"
        onMultiSelectModeChange={vi.fn()}
        onCheckedNodesChange={vi.fn()}
      />
    );

    await act(async () => {
      render();
    });

    expect(
      defaultMocks.viewContext.fetchSavedQueriesByFolder
    ).toHaveBeenCalledWith("/my/empty");

    unmount();
  });
});

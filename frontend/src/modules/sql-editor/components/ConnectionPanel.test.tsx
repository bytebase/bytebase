import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { IStandaloneCodeEditor } from "@/components/monaco/types";
import {
  activeSQLEditorRef,
  registerSQLEditorFocusTarget,
  requestSQLEditorFocus,
} from "./StandardPanel/state";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const overlay = vi.hoisted(() => vi.fn());
vi.mock("@/modules/sql-editor/hooks/useSqlEditorAgentOverlay", () => ({
  useSqlEditorAgentOverlay: overlay,
}));

const mocks = vi.hoisted(() => {
  const state = { showConnectionPanel: false };
  const setShowConnectionPanel = (next: boolean) => {
    state.showConnectionPanel = next;
  };
  return {
    state,
    project: "projects/sample",
    tabs: {
      currentTabId: "",
      tabsById: new Map<string, { id: string; mode: string }>(),
    },
    app: {
      serverInfo: { workspace: "workspaces/demo" },
      currentUser: {
        name: "users/member@example.com",
        email: "member@example.com",
        workspace: "workspaces/demo",
      },
    },
    finalFocus: undefined as (() => boolean) | undefined,
    openChangeComplete: undefined as ((open: boolean) => void) | undefined,
    setShowConnectionPanel,
    hasWorkspacePermissionV2: vi.fn(),
    routerPush: vi.fn(),
  };
});

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: { push: mocks.routerPush },
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign((
    selector: (s: {
      showConnectionPanel: boolean;
      setShowConnectionPanel: (v: boolean) => void;
    }) => unknown
  ) =>
    selector({
      showConnectionPanel: mocks.state.showConnectionPanel,
      setShowConnectionPanel: mocks.setShowConnectionPanel,
    }), {
      getState: () => ({ ...mocks.state, setShowConnectionPanel: mocks.setShowConnectionPanel }),
    }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => mocks.tabs,
}));
vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({ project: mocks.project }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.app },
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({
    open,
    children,
    onOpenChange,
    onOpenChangeComplete,
  }: {
    open: boolean;
    children: React.ReactNode;
    onOpenChange: (v: boolean) => void;
    onOpenChangeComplete?: (v: boolean) => void;
  }) => {
    mocks.openChangeComplete = onOpenChangeComplete;
    return open ? (
      <div data-testid="sheet" data-open="true">
        {children}
        <button
          type="button"
          data-testid="sheet-close"
          onClick={() => onOpenChange(false)}
        />
      </div>
    ) : null;
  },
  SheetContent: ({ children, finalFocus }: { children: React.ReactNode; finalFocus?: () => boolean }) => {
    mocks.finalFocus = finalFocus;
    return <div>{children}</div>;
  },
  SheetHeader: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="sheet-header">{children}</div>
  ),
  SheetTitle: ({ children }: { children: React.ReactNode }) => (
    <h2 data-testid="sheet-title">{children}</h2>
  ),
  SheetBody: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    "aria-label": ariaLabel,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    "aria-label"?: string;
  }) => (
    <button
      type="button"
      data-testid="settings-button"
      aria-label={ariaLabel}
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

vi.mock("./ConnectionPane/ConnectionPane", () => ({
  ConnectionPane: ({ show }: { show: boolean }) => (
    <div data-testid="connection-pane" data-show={String(show)} />
  ),
}));

vi.mock("@/components/ui/feature-modal", () => ({
  FeatureModal: ({ open }: { open: boolean }) =>
    open ? <div data-testid="feature-modal" /> : null,
}));

let ConnectionPanel: typeof import("./ConnectionPanel").ConnectionPanel;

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

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.state.showConnectionPanel = false;
  mocks.project = "projects/sample";
  mocks.tabs.currentTabId = "";
  mocks.tabs.tabsById.clear();
  mocks.app.currentUser.email = "member@example.com";
  mocks.finalFocus = undefined;
  mocks.openChangeComplete = undefined;
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
  ({ ConnectionPanel } = await import("./ConnectionPanel"));
});

const focusCleanup: (() => void)[] = [];
afterEach(() => {
  requestSQLEditorFocus({ tabId: "discard", isCurrent: () => false });
  for (const cleanup of focusCleanup.splice(0)) cleanup();
  activeSQLEditorRef.value = undefined;
});

function mountFocusTarget(tabId = "draft") {
  const node = document.createElement("div");
  document.body.appendChild(node);
  focusCleanup.push(() => node.remove());
  const focus = vi.fn();
  const editor = { getDomNode: () => node, focus } as unknown as IStandaloneCodeEditor;
  activeSQLEditorRef.value = editor;
  focusCleanup.push(registerSQLEditorFocusTarget(tabId, editor));
  return focus;
}

function openDraftDrawer() {
  mocks.tabs.currentTabId = "draft";
  mocks.tabs.tabsById.set("draft", { id: "draft", mode: "SAVED_QUERY" });
  mocks.state.showConnectionPanel = true;
  const view = renderIntoContainer(<ConnectionPanel />);
  view.render();
  const close = () => {
    mocks.state.showConnectionPanel = false;
    view.render();
    const restoreDefault = mocks.finalFocus?.();
    act(() => mocks.openChangeComplete?.(false));
    return restoreDefault;
  };
  return { ...view, close };
}

describe("ConnectionPanel", () => {
  test("returns focus to the ready worksheet when the connection drawer closes", () => {
    const view = openDraftDrawer();
    try {
      const focus = mountFocusTarget();
      expect(view.close()).toBe(false);
      expect(focus).toHaveBeenCalledOnce();
    } finally {
      view.unmount();
    }
  });

  test("returns focus after a connected worksheet's replacement Monaco mounts", () => {
    const view = openDraftDrawer();
    try {
      expect(view.close()).toBe(false);
      const focus = mountFocusTarget();
      expect(focus).toHaveBeenCalledOnce();
    } finally {
      view.unmount();
    }
  });

  test.each(["tab", "project", "actor", "reopened"])("does not focus after the drawer's %s scope changes", (changed) => {
    const view = openDraftDrawer();
    try {
      mocks.state.showConnectionPanel = false;
      view.render();
      if (changed === "tab") mocks.tabs.currentTabId = "other";
      if (changed === "project") mocks.project = "projects/other";
      if (changed === "actor") mocks.app.currentUser.email = "other@example.com";
      if (changed === "reopened") mocks.state.showConnectionPanel = true;
      expect(mocks.finalFocus?.()).toBe(false);
      act(() => mocks.openChangeComplete?.(false));
      const focus = mountFocusTarget();
      expect(focus).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("does not restore editor focus after the drawer owner unmounts", () => {
    const view = openDraftDrawer();
    mocks.state.showConnectionPanel = false;
    view.render();
    const finalFocus = mocks.finalFocus;
    const openChangeComplete = mocks.openChangeComplete;
    view.unmount();
    expect(finalFocus?.()).toBe(false);
    act(() => openChangeComplete?.(false));
    const focus = mountFocusTarget();
    expect(focus).not.toHaveBeenCalled();
  });

  test("keeps the default focus fallback for non-worksheet connections", () => {
    mocks.tabs.currentTabId = "admin";
    mocks.tabs.tabsById.set("admin", { id: "admin", mode: "ADMIN" });
    mocks.state.showConnectionPanel = true;
    const view = renderIntoContainer(<ConnectionPanel />);
    view.render();
    try {
      mocks.state.showConnectionPanel = false;
      view.render();
      expect(mocks.finalFocus?.()).toBe(true);
    } finally {
      view.unmount();
    }
  });

  test("renders nothing when uiStore.showConnectionPanel is false", () => {
    mocks.state.showConnectionPanel = false;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPanel />
    );
    render();
    expect(container.querySelector("[data-testid='sheet']")).toBeNull();
    expect(overlay).toHaveBeenLastCalledWith(false);
    unmount();
  });

  test("renders header + ConnectionPane when uiStore.showConnectionPanel is true", () => {
    mocks.state.showConnectionPanel = true;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPanel />
    );
    render();
    expect(
      container.querySelector("[data-testid='sheet-title']")?.textContent
    ).toBe("database.select");
    expect(overlay).toHaveBeenLastCalledWith(true);
    expect(
      container
        .querySelector("[data-testid='connection-pane']")
        ?.getAttribute("data-show")
    ).toBe("true");
    unmount();
  });

  test("settings button navigates without closing the drawer", () => {
    mocks.state.showConnectionPanel = true;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPanel />
    );
    render();
    const btn = container.querySelector(
      "[data-testid='settings-button']"
    ) as HTMLButtonElement;
    expect(btn).not.toBeNull();
    act(() => {
      btn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    // Drawer state is left untouched — the route change unmounts the SQL
    // editor anyway, and pre-closing introduced an unnecessary transition.
    expect(mocks.state.showConnectionPanel).toBe(true);
    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "workspace.instance",
    });
    unmount();
  });

  test("hides settings button when user lacks bb.instances.list permission", () => {
    mocks.state.showConnectionPanel = true;
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPanel />
    );
    render();
    expect(
      container.querySelector("[data-testid='settings-button']")
    ).toBeNull();
    unmount();
  });

  test("sheet-close writes uiStore.showConnectionPanel = false", () => {
    mocks.state.showConnectionPanel = true;
    const { container, render, unmount } = renderIntoContainer(
      <ConnectionPanel />
    );
    render();
    const closer = container.querySelector(
      "[data-testid='sheet-close']"
    ) as HTMLButtonElement;
    act(() => {
      closer.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.state.showConnectionPanel).toBe(false);
    unmount();
  });
});

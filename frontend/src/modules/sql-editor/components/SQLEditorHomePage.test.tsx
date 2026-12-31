import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useOpenSQLEditorSidebar } from "./SQLEditorSidebarContext";
import { useSharedGuideContext } from "@/modules/workspace-setup-guide/GuideContextProvider";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const mocks = vi.hoisted(() => ({
  state: { resultPanelMaximized: false, asidePanelTab: "SAVED_QUERY" },
  setAsidePanelTab: vi.fn(),
  setResultPanelMaximized: vi.fn(),
  showSavedOpener: true,
  projectName: "projects/test",
  currentTab: undefined as { id: string; connection: undefined } | undefined,
  openTabs: [] as { id: string }[],
  route: { name: "sql-editor.project", fullPath: "/sql-editor/projects/test", params: {}, query: {} },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: vi.fn() },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.route,
  useNavigate: () => ({
    resolve: vi.fn(() => ({ fullPath: "/plans/create" })),
  }),
}));

vi.mock("@/components/IAMRemindDialog", () => ({
  IAMRemindDialog: () => <div />,
}));

vi.mock("@/modules/workspace-setup-guide/WorkspaceSetupGuide", () => ({
  WorkspaceSetupGuide: ({ editorProjectName }: { editorProjectName?: string }) => {
    const { contextReady } = useSharedGuideContext();
    return <div data-editor-project={editorProjectName}>{contextReady ? "unified-guide" : "loading-guide"}</div>;
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useIntroStateByKey: () => false,
}));

vi.mock("@/modules/workspace-setup-guide/selection", () => ({
  readGuideWorkspaceUsage: () => undefined,
  readSelectedGuideScenarioId: () => undefined,
}));

vi.mock("@/modules/workspace-setup-guide/useGuideContext", () => ({
  useGuideContext: () => ({ context: {}, contextReady: true }),
}));

vi.mock("@/components/ui/layer", () => ({
  getLayerRoot: () => document.body,
  LAYER_BACKDROP_CLASS: "layer-backdrop",
  LAYER_SURFACE_CLASS: "layer-surface",
  usePreserveHigherLayerAccess: vi.fn(),
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: () => ({ name: "" }),
}));

vi.mock("@/lib/plan/issue", () => ({ preCreateIssue: vi.fn() }));
vi.mock("@/lib/plan/title", () => ({ applyPlanTitleToQuery: vi.fn() }));
vi.mock("@/lib/utils", () => ({
  cn: (...classes: Array<string | false | undefined>) =>
    classes.filter(Boolean).join(" "),
}));
vi.mock("@/modules/schema-editor/resize", () => ({
  resizeHandleClass: () => "resize-handle",
}));

vi.mock("@/modules/sql-editor/components/AsidePanel", () => ({
  AsidePanel: () => (
    <div>
      <span>{mocks.state.asidePanelTab}</span>
      <input data-testid="sidebar-search" aria-label="Search databases" />
    </div>
  ),
}));

vi.mock("@/modules/sql-editor/components/ConnectionPanel", () => ({
  ConnectionPanel: () => <div />,
}));

vi.mock("@/modules/sql-editor/components/OpenAIButton", () => ({ OpenAIButton: () => <div /> }));

vi.mock("@/modules/sql-editor/components/SQLEditorHeader", () => ({
  SQLEditorHeader: () => <div />,
}));

vi.mock("@/modules/sql-editor/components/TabList", () => ({
  TabList: () => <div data-testid="tabs" />,
}));

vi.mock("@/modules/sql-editor/components/SQLEditorAgentHost", () => ({
  SQLEditorAgentHost: ({ children }: { children: ReactElement }) => (
    <div data-testid="agent-host">{children}</div>
  ),
}));

vi.mock("@/modules/sql-editor/components/Panels/Panels", () => ({
  Panels: () => {
    const openSidebar = useOpenSQLEditorSidebar();
    return (
      <div data-testid="panels">
        <h1>SQL Editor landing</h1>
        {mocks.showSavedOpener && (
          <button onClick={(event) => openSidebar("SAVED_QUERY", event.currentTarget)}>
            Browse saved queries
          </button>
        )}
        <button onClick={(event) => openSidebar("HISTORY", event.currentTarget)}>
          Open query history
        </button>
      </div>
    );
  },
}));

vi.mock("./Welcome", () => ({
  Welcome: ({ workspaceLanding }: { workspaceLanding?: boolean }) => <div data-testid="workspace-landing" data-workspace={workspaceLanding} />,
}));

vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { on: () => () => {} },
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: (selector: (state: unknown) => unknown) =>
    selector({
      resultPanelMaximized: mocks.state.resultPanelMaximized,
      setAsidePanelTab: mocks.setAsidePanelTab,
      setResultPanelMaximized: mocks.setResultPanelMaximized,
    }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (state: unknown) => unknown) =>
    selector({ projectContextReady: true, project: mocks.projectName }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: vi.fn(),
  useCurrentSQLEditorTab: () => mocks.currentTab,
  useOpenTabList: () => mocks.openTabs,
  useIsDisconnected: () => true,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: unknown) => unknown) =>
      selector({ workspaceSetupGuideEnabled: () => true }),
    { getState: vi.fn() }
  ),
}));

vi.mock("@/types", () => ({ unknownProject: () => ({ name: "" }) }));
vi.mock("@/utils", () => ({
  extractDatabaseResourceName: vi.fn(),
  extractProjectResourceName: vi.fn(),
}));

import { SQLEditorHomePage } from "./SQLEditorHomePage";

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

const setWindowWidth = (width: number) => {
  Object.defineProperty(window, "innerWidth", {
    value: width,
    configurable: true,
  });
};

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  setWindowWidth(1440);
  mocks.state.resultPanelMaximized = false;
  mocks.state.asidePanelTab = "SAVED_QUERY";
  mocks.showSavedOpener = true;
  mocks.projectName = "projects/test";
  mocks.currentTab = undefined;
  mocks.openTabs = [];
  mocks.setAsidePanelTab.mockImplementation((tab: string) => {
    mocks.state.asidePanelTab = tab;
  });
  mocks.setResultPanelMaximized.mockImplementation((maximized: boolean) => {
    mocks.state.resultPanelMaximized = maximized;
  });
  vi.clearAllMocks();
  mocks.route = { name: "sql-editor.project", fullPath: "/sql-editor/projects/test", params: {}, query: {} };
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(1000);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(800);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.restoreAllMocks();
});

const render = () => {
  act(() => root.render(<SQLEditorHomePage />));
};

describe("SQLEditorHomePage guide", () => {
  test("parks a Project worksheet behind explicit Workspace Home without mounting its panels", () => {
    mocks.route = { name: "sql-editor.home", fullPath: "/sql-editor", params: {}, query: {} };
    mocks.currentTab = { id: "retained-draft", connection: undefined };
    mocks.openTabs = [{ id: "retained-draft" }];
    render();
    expect(container.querySelector('[data-testid="workspace-landing"]')).toBeVisible();
    expect(container.querySelector('[data-testid="panels"]')).toBeNull();
    expect(container.querySelector('[data-testid="tabs"]')).toBeNull();
    expect(mocks.currentTab?.id).toBe("retained-draft");
    expect(container.querySelector("[data-editor-project]")).toHaveAttribute("data-editor-project", "projects/test");
    expect(mocks.projectName).toBe("projects/test");
  });

  test("omits the empty Project query strip", () => {
    render();
    expect(container.querySelector('[data-testid="tabs"]')).toBeNull();
    expect(container.querySelector('[data-testid="panels"]')).toBeVisible();
  });

  test("omits the empty workspace tab strip without changing tab or panel state", () => {
    mocks.projectName = "";
    render();
    expect(container.querySelector('[data-testid="tabs"]')).toBeNull();
    expect(container.querySelector('[data-testid="workspace-landing"]')).toBeVisible();
    expect(mocks.setAsidePanelTab).not.toHaveBeenCalled();
    expect(mocks.setResultPanelMaximized).not.toHaveBeenCalled();
  });

  test("keeps inactive projectless drafts reachable from workspace home", () => {
    mocks.projectName = "";
    mocks.openTabs = [{ id: "existing-projectless-draft" }];
    render();
    expect(container.querySelector('[data-testid="tabs"]')).toBeVisible();
    expect(mocks.currentTab).toBeUndefined();
    expect(mocks.openTabs).toEqual([{ id: "existing-projectless-draft" }]);
  });

  test("hosts tabs and panels in one Agent main column without a connection", () => {
    mocks.openTabs = [{ id: "existing-query" }];
    render();
    const hosts = container.querySelectorAll('[data-testid="agent-host"]');
    expect(hosts).toHaveLength(1);
    expect(hosts[0].querySelector('[data-testid="tabs"]')).not.toBeNull();
    expect(hosts[0].querySelector('[data-testid="panels"]')).not.toBeNull();
  });

  test("renders the unified guide", () => {
    render();

    expect(container.textContent).toContain("unified-guide");
  });
});

// The sidebar goes away for two unrelated reasons, and only a narrow window
// wants the phone treatment: an inline navigation toggle and drawer. A maximized
// result pane must not drag that onto a desktop window.
describe("SQLEditorHomePage sidebar", () => {
  const sidebar = () => container.querySelector<HTMLElement>("[data-panel]")!;
  const separator = () => container.querySelector<HTMLElement>('[role="separator"]')!;
  const resize = (width: number) => {
    act(() => {
      setWindowWidth(width);
      window.dispatchEvent(new Event("resize"));
    });
  };
  const sidebarToggles = () =>
    document.querySelectorAll(
      'button[aria-label="common.open-mobile-sidebar"]'
    );
  const sidebarDrawers = () =>
    document.querySelectorAll('[role="dialog"]:not([hidden])');

  test("hides the empty workspace sidebar without changing panel preferences", () => {
    mocks.projectName = "";
    render();
    expect(Number(sidebar().style.flexGrow)).toBe(0);
    expect(separator().getAttribute("aria-disabled")).toBe("true");
    expect(container.querySelector('[data-testid="sidebar-search"]')?.closest("[hidden][inert]")).not.toBeNull();
    expect(mocks.setResultPanelMaximized).not.toHaveBeenCalled();
    expect(mocks.setAsidePanelTab).not.toHaveBeenCalled();
    mocks.projectName = "projects/test";
    render();
    expect(Number(sidebar().style.flexGrow)).toBe(25);
  });

  test("restores navigation for a projectless draft instead of hiding all unselected-project states", () => {
    mocks.projectName = "";
    render();
    expect(Number(sidebar().style.flexGrow)).toBe(0);
    mocks.currentTab = { id: "unbound-draft", connection: undefined };
    render();
    expect(Number(sidebar().style.flexGrow)).toBe(25);
  });

  test.each([320, 390, 768])("keeps the mobile opener for projectless drafts but not workspace home at %ipx", (width) => {
    setWindowWidth(width);
    mocks.projectName = "";
    render();
    expect(sidebarToggles()).toHaveLength(0);
    mocks.currentTab = { id: "unbound-draft", connection: undefined };
    render();
    expect(sidebarToggles()).toHaveLength(1);
  });

  test.each([320, 390, 768])("omits the mobile sidebar toggle and empty toolbar on project landing at %ipx", (width) => {
    setWindowWidth(width);
    render();
    expect(sidebarToggles()).toHaveLength(0);
    expect(container.querySelector('[data-testid="tabs"]')).toBeNull();
    const landing = container.querySelector('[data-testid="panels"]')!;
    expect(landing.parentElement?.previousElementSibling).toBeNull();
  });

  test.each([320, 390, 768])("keeps query tabs but removes the sidebar toggle when returning to project Home at %ipx", (width) => {
    setWindowWidth(width);
    mocks.currentTab = { id: "existing-query", connection: undefined };
    mocks.openTabs = [{ id: "existing-query" }];
    render();
    expect(sidebarToggles()).toHaveLength(1);
    mocks.currentTab = undefined;
    render();
    expect(sidebarToggles()).toHaveLength(0);
    expect(container.querySelector('[data-testid="tabs"]')).toBeVisible();
    expect(mocks.openTabs).toEqual([{ id: "existing-query" }]);
  });

  test.each([
    ["Browse saved queries", "SAVED_QUERY"],
    ["Open query history", "HISTORY"],
  ])("opens %s from the landing page and returns focus to its actual opener", async (label, tab) => {
    setWindowWidth(390);
    render();
    const opener = Array.from(container.querySelectorAll("button")).find((button) => button.textContent === label)!;
    await act(async () => {
      opener.focus();
      opener.click();
    });
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(dialog?.hasAttribute("inert")).toBe(false);
    expect(dialog.textContent).toContain(tab);
    const search = dialog.querySelector<HTMLInputElement>("input")!;
    await act(async () => {
      search.focus();
      search.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    await vi.waitFor(() => expect(document.activeElement).toBe(opener));
    expect(dialog.hasAttribute("inert")).toBe(true);
  });

  test("expands a manually collapsed desktop sidebar without resetting its dragged width", () => {
    render();
    const press = (key: string) => act(() => {
      separator().dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
    });
    press("ArrowLeft");
    expect(sidebar().style.flexGrow).toBe("20");
    press("Enter");
    expect(sidebar().style.flexGrow).toBe("0");
    const opener = Array.from(container.querySelectorAll("button")).find((button) => button.textContent === "Open query history")!;
    act(() => opener.click());
    expect(sidebar().style.flexGrow).toBe("20");
    expect(mocks.setAsidePanelTab).toHaveBeenCalledWith("HISTORY");
    expect(sidebarDrawers()).toHaveLength(0);
  });

  test("returns focus to the mobile toggle if the landing opener unmounts", async () => {
    setWindowWidth(390);
    render();
    const opener = Array.from(container.querySelectorAll("button")).find((button) => button.textContent === "Browse saved queries")!;
    await act(async () => {
      opener.focus();
      opener.click();
    });
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    await act(async () => dialog.querySelector<HTMLInputElement>("input")!.focus());
    mocks.showSavedOpener = false;
    mocks.currentTab = { id: "opened-query", connection: undefined };
    render();
    expect(opener.isConnected).toBe(false);
    await act(async () => {
      dialog.querySelector<HTMLInputElement>("input")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    await vi.waitFor(() => expect(document.activeElement).toBe(sidebarToggles()[0]));
  });

  test("does not restore landing-opener focus when resizing the open drawer to desktop", async () => {
    setWindowWidth(390);
    render();
    const opener = Array.from(container.querySelectorAll("button")).find((button) => button.textContent === "Browse saved queries")!;
    await act(async () => {
      opener.focus();
      opener.click();
    });
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(dialog?.hasAttribute("inert")).toBe(false);
    await act(async () => dialog.querySelector<HTMLInputElement>("input")!.focus());
    resize(1440);
    await vi.waitFor(() => expect(sidebarToggles()).toHaveLength(0));
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(document.activeElement).not.toBe(opener);
  });

  test("opens an accessible drawer, dismisses with Escape, and retains sidebar input", async () => {
    setWindowWidth(390);
    mocks.currentTab = { id: "active-query", connection: undefined };
    render();
    const opener = sidebarToggles()[0] as HTMLButtonElement;
    expect(opener).toBeInstanceOf(HTMLButtonElement);
    await act(async () => {
      opener.focus();
      opener.click();
    });
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    expect(dialog).not.toBeNull();
    expect(dialog.getAttribute("aria-labelledby")).toBeTruthy();
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
    const search = dialog.querySelector<HTMLInputElement>("input")!;
    search.value = "orders";
    await act(async () => {
      search.focus();
      search.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    await vi.waitFor(() => expect(document.activeElement).toBe(opener));
    expect(dialog.hasAttribute("inert")).toBe(true);
    expect(dialog.hasAttribute("inert")).toBe(true);
    await act(async () => opener.click());
    expect(dialog.querySelector("input")).toBe(search);
    expect(search.value).toBe("orders");
  });

  test("closes the drawer on route changes and desktop resize", async () => {
    setWindowWidth(390);
    mocks.currentTab = { id: "active-query", connection: undefined };
    render();
    const open = async () => act(async () => (sidebarToggles()[0] as HTMLButtonElement).click());
    await open();
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
    mocks.route.fullPath = "/sql-editor?project=sample";
    render();
    expect(dialog.hasAttribute("inert")).toBe(true);
    await open();
    resize(1440);
    expect(sidebarToggles()).toHaveLength(0);
    resize(390);
    expect(document.querySelector('[role="dialog"]')?.hasAttribute("inert")).toBe(true);
  });

  test("leaves the phone drawer out of a maximized desktop window", () => {
    mocks.state.resultPanelMaximized = true;
    render();

    expect(sidebarToggles()).toHaveLength(0);
    expect(sidebarDrawers()).toHaveLength(0);
  });

  test("keeps the phone toggle for an active query in a narrow window", () => {
    setWindowWidth(600);
    mocks.currentTab = { id: "active-query", connection: undefined };
    render();

    expect(sidebarToggles()).toHaveLength(1);
  });

  // Dragging a collapsed sidebar open would leave the result pane short of the
  // width its control still claims.
  test("locks the sidebar separator while the pane is maximized", () => {
    mocks.state.resultPanelMaximized = true;
    render();

    expect(separator().getAttribute("aria-disabled")).toBe("true");
  });

  test("leaves the sidebar separator draggable while the pane is docked", () => {
    render();

    expect(separator().getAttribute("aria-disabled")).not.toBe("true");
  });

  test.each([false, true])("restores the desktop sidebar after repeated narrow resizes with maximized=%s", (maximized) => {
    setWindowWidth(600);
    mocks.currentTab = { id: "active-query", connection: undefined };
    mocks.state.resultPanelMaximized = maximized;
    render();
    const mainColumn = container.querySelector('[data-testid="agent-host"]');
    for (let i = 0; i < 3; i++) {
      resize(1440);
      expect(Number(sidebar().style.flexGrow)).toBe(maximized ? 0 : 25);
      expect(container.querySelector('[data-testid="agent-host"]')).toBe(mainColumn);
      resize(600);
      expect(sidebarToggles()).toHaveLength(1);
    }
  });

  test("preserves manual sidebar collapse and the dragged width through maximize and restore", () => {
    render();
    const press = (key: string) => act(() => {
      separator().dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
    });
    press("ArrowLeft");
    expect(sidebar().style.flexGrow).toBe("20");
    press("Enter");
    expect(sidebar().style.flexGrow).toBe("0");
    press("Enter");
    expect(sidebar().style.flexGrow).toBe("20");
    mocks.state.resultPanelMaximized = true;
    render();
    expect(sidebar().style.flexGrow).toBe("0");
    mocks.state.resultPanelMaximized = false;
    render();
    expect(sidebar().style.flexGrow).toBe("20");
  });
});

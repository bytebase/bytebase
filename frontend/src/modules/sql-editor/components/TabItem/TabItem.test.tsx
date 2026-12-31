import { cleanup, render, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { SQLEditorTab } from "@/types/sqlEditor/tab";
import { TabList } from "../TabList";
import { TabItem } from "./TabItem";

const mocks = vi.hoisted(() => ({
  currentTabId: "draft",
  tabs: [] as SQLEditorTab[],
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: (
    selector: (state: { setShowConnectionPanel: () => void }) => unknown
  ) => selector({ setShowConnectionPanel: vi.fn() }),
}));
vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({
    project: "projects/proj1",
    projectContextReady: true,
  }),
}));
vi.mock("@/modules/sql-editor/store/tab", () => ({
  useOpenTabList: () => mocks.tabs,
  useSQLEditorTabState: (selector: (state: { currentTabId: string }) => unknown) =>
    selector({ currentTabId: mocks.currentTabId }),
}));
vi.mock("@/hooks/useAppDatabase", () => ({
  useAppDatabase: () => ({ name: "" }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: object) => unknown) => selector({}),
}));
vi.mock("@/types", () => ({ isValidDatabaseName: () => false }));
vi.mock("@/utils", () => ({ hexToRgb: vi.fn() }));
vi.mock("@dnd-kit/core", () => ({
  DndContext: ({ children }: { children: React.ReactNode }) => children,
  closestCenter: vi.fn(),
  PointerSensor: class {},
  useSensor: vi.fn(),
  useSensors: () => [],
}));
vi.mock("@dnd-kit/sortable", () => ({
  SortableContext: ({ children }: { children: React.ReactNode }) => children,
  horizontalListSortingStrategy: vi.fn(),
  useSortable: () => ({
    attributes: {},
    listeners: {},
    setNodeRef: vi.fn(),
    transform: null,
    transition: null,
    isDragging: false,
  }),
}));
vi.mock("@/modules/sql-editor/model/TabList/events", () => ({
  tabListEvents: { on: () => () => {} },
}));
vi.mock("scroll-into-view-if-needed", () => ({ default: vi.fn() }));
vi.mock("../TabContextMenu", () => ({ TabContextMenu: () => null }));
vi.mock("./Prefix", () => ({ Prefix: () => null }));
vi.mock("./Label", () => ({
  Label: ({ tab }: { tab: SQLEditorTab }) => tab.title,
}));
vi.mock("./AdminLabel", () => ({ AdminLabel: () => null }));
vi.mock("./Suffix", () => ({ Suffix: () => null }));

const draft = {
  id: "draft",
  title: "Retained query",
  status: "DIRTY",
  mode: "SAVED_QUERY",
  connection: {},
} as SQLEditorTab;

const callbacks = {
  onSelect: vi.fn(),
  onClose: vi.fn(),
  onContextMenu: vi.fn(),
};

beforeEach(() => {
  mocks.currentTabId = draft.id;
  mocks.tabs = [draft];
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});
afterEach(cleanup);

describe("TabItem", () => {
  test("uses the stored current query when no active override is supplied", () => {
    const { container } = render(<TabItem tab={draft} index={0} {...callbacks} />);
    const item = container.querySelector("[data-tab-id='draft']");
    expect(item?.classList.contains("current")).toBe(true);
    expect(item?.querySelector(".body")).toHaveClass("h-8");
    expect(item?.querySelector(".body")?.classList.contains("border-t-primary")).toBe(true);
  });

  test("suppresses the retained query selection when explicitly inactive", () => {
    const { container } = render(
      <TabItem tab={draft} index={0} active={false} {...callbacks} />
    );
    const item = container.querySelector("[data-tab-id='draft']");
    expect(item?.classList.contains("current")).toBe(false);
    expect(item?.querySelector(".body")?.classList.contains("border-t-primary")).toBe(false);
    expect(mocks.currentTabId).toBe(draft.id);
  });

  test("shows only Home as selected when the tab list retains a current query", () => {
    const { container } = render(<TabList homeActive />);
    expect(within(container).getByRole("button", { name: "common.home" }).getAttribute("aria-pressed")).toBe("true");
    const item = container.querySelector("[data-tab-id='draft']");
    expect(item?.classList.contains("current")).toBe(false);
    expect(item?.querySelector(".body")?.classList.contains("border-t-primary")).toBe(false);
    expect(mocks.currentTabId).toBe(draft.id);
  });
});

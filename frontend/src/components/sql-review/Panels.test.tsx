import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import { ruleTemplateMapV2 } from "@/types/sqlReview";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  fetchProjectList: vi.fn(async () => ({ projects: [] })),
  getReviewPolicyByResouce: vi.fn(),
  removeResourceForReview: vi.fn(),
  upsertReviewConfigTag: vi.fn(),
  canUpdate: true,
  useEscapeKey: vi.fn(),
  sheetOpenChange: undefined as ((open: boolean) => void) | undefined,
}));

let AttachResourcesPanel: typeof import("./Panels").AttachResourcesPanel;
let RulesSelectPanel: typeof import("./Panels").RulesSelectPanel;

const appStoreState = {
  environmentList: [],
  fetchProjectList: mocks.fetchProjectList,
  projectsByName: {},
  serverInfo: { defaultProject: "projects/default" },
};

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useEscapeKey", () => ({
  useEscapeKey: mocks.useEscapeKey,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof appStoreState) => unknown) =>
      selector(appStoreState),
    {
      getState: () => appStoreState,
    }
  ),
}));

vi.mock("@/stores/sqlReview", () => ({
  useSQLReviewStore: () => ({
    getReviewPolicyByResouce: mocks.getReviewPolicyByResouce,
    removeResourceForReview: mocks.removeResourceForReview,
    upsertReviewConfigTag: mocks.upsertReviewConfigTag,
  }),
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: vi.fn(() => mocks.canUpdate),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
  }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
}));

vi.mock("@/components/ui/checkbox", () => ({
  Checkbox: () => <input type="checkbox" readOnly />,
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({ children, open, onOpenChange }: { children: React.ReactNode; open: boolean; onOpenChange: (open: boolean) => void }) => {
    mocks.sheetOpenChange = onOpenChange;
    return open ? <div>{children}</div> : null;
  },
  SheetBody: ({ children, className }: React.ComponentProps<"div">) => (
    <div data-sheet-body className={className}>{children}</div>
  ),
  SheetContent: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  SheetFooter: ({ children }: { children: React.ReactNode }) => (
    <div data-sheet-footer>{children}</div>
  ),
  SheetHeader: ({ children, closeDisabled }: { children: React.ReactNode; closeDisabled?: boolean }) => (
    <div data-header-close-disabled={!!closeDisabled}>{children}</div>
  ),
  SheetTitle: ({ children }: { children: React.ReactNode }) => (
    <h2>{children}</h2>
  ),
}));

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: () =>
      act(() => {
        root.render(element);
      }),
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  appStoreState.projectsByName = {};
  mocks.canUpdate = true;
  mocks.upsertReviewConfigTag.mockReset().mockResolvedValue(undefined);
  mocks.getReviewPolicyByResouce.mockReset();
  mocks.sheetOpenChange = undefined;
  ({ AttachResourcesPanel, RulesSelectPanel } = await import("./Panels"));
});

describe("RulesSelectPanel", () => {
  test("uses the provided selected engine for the rule tabs", () => {
    const { container, render, unmount } = renderIntoContainer(
      <RulesSelectPanel
        show
        selectedRuleMap={new Map()}
        selectedEngine={Engine.POSTGRES}
        onClose={vi.fn()}
        onRuleSelect={vi.fn()}
        onRuleRemove={vi.fn()}
      />
    );

    render();

    const postgresTab = [...container.querySelectorAll('[role="tab"]')].find(
      (tab) => tab.textContent?.includes("PostgreSQL")
    );
    expect(postgresTab?.getAttribute("aria-selected")).toBe("true");

    unmount();
  });

  test("renders the first rule choices without blocking on the full list", () => {
    const { container, render, unmount } = renderIntoContainer(
      <RulesSelectPanel
        show
        selectedRuleMap={new Map()}
        onClose={vi.fn()}
        onRuleSelect={vi.fn()}
        onRuleRemove={vi.fn()}
      />
    );

    render();

    const renderedRuleLinks = container.querySelectorAll(
      'a[href^="https://docs.bytebase.com/sql-review/review-rules"]'
    );
    expect(renderedRuleLinks.length).toBeGreaterThan(0);
    expect(renderedRuleLinks.length).toBeLessThan(
      ruleTemplateMapV2.get(Engine.MYSQL)?.size ?? 0
    );

    unmount();
  });
});

describe("AttachResourcesPanel", () => {
  const review = { id: "reviewConfigs/test", enforce: true, name: "Test review", resources: [], ruleList: [] };
  const submitButton = (container: HTMLElement) => [...container.querySelectorAll("button")].find((button) => ["common.confirm", "common.save"].includes(button.textContent ?? ""))!;

  test("submits once and locks dismissal until the resource binding save completes", async () => {
    const finish: Array<() => void> = [];
    mocks.upsertReviewConfigTag.mockImplementation(() => new Promise<void>((resolve) => { finish.push(resolve); }));
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<AttachResourcesPanel show review={review} onClose={onClose} />);
    render();
    const save = submitButton(container);
    const staleEscape = mocks.useEscapeKey.mock.lastCall?.[1];
    act(() => { save.click(); save.click(); mocks.sheetOpenChange?.(false); staleEscape?.(); });
    const calls = mocks.upsertReviewConfigTag.mock.calls.length;
    const closeCalls = onClose.mock.calls.length;
    const disabled = save.disabled;
    const escapeActive = mocks.useEscapeKey.mock.lastCall?.[0];
    const headerCloseDisabled = container.querySelector("[data-header-close-disabled]")?.getAttribute("data-header-close-disabled");
    await act(async () => finish.forEach((resolve) => resolve()));
    unmount();
    expect(calls).toBe(1);
    expect(closeCalls).toBe(0);
    expect(disabled).toBe(true);
    expect(escapeActive).toBe(false);
    expect(headerCloseDisabled).toBe("true");
  });

  test("keeps a failed binding save retryable without closing or clearing its review", async () => {
    mocks.upsertReviewConfigTag.mockRejectedValueOnce(new Error("Unavailable"));
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<AttachResourcesPanel show review={review} onClose={onClose} />);
    render();
    await act(async () => submitButton(container).click());
    const error = container.querySelector('[role="alert"]');
    expect(error).toHaveTextContent("common.failed");
    expect(error).toHaveClass("border-error/40", "bg-error/10");
    expect(onClose).not.toHaveBeenCalled();
    expect(submitButton(container).disabled).toBe(false);
    await act(async () => submitButton(container).click());
    expect(mocks.upsertReviewConfigTag).toHaveBeenCalledTimes(2);
    expect(onClose).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("retains conflict scope and rechecks permission before overwriting bindings", async () => {
    const resource = "projects/sample";
    mocks.getReviewPolicyByResouce.mockReturnValue({ id: "reviewConfigs/other", name: "Other review" });
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<AttachResourcesPanel show review={{ ...review, resources: [resource] }} onClose={onClose} />);
    render();
    act(() => submitButton(container).click());
    expect(mocks.upsertReviewConfigTag).not.toHaveBeenCalled();
    expect(container.textContent).toContain(resource);
    const overwrite = [...container.querySelectorAll("button")].find((button) => button.textContent === "sql-review.attach-resource.overwrite-bindings")!;
    mocks.canUpdate = false;
    await act(async () => overwrite.click());
    expect(mocks.upsertReviewConfigTag).not.toHaveBeenCalled();
    expect(mocks.removeResourceForReview).not.toHaveBeenCalled();
    expect(container.textContent).toContain("sql-review.no-permission");
    expect(container.textContent).toContain(resource);
    const [warning, error] = container.querySelectorAll('[role="alert"]');
    expect(warning.nextElementSibling).toBe(error);
    expect(warning.parentElement).toHaveClass("gap-4");
    expect(onClose).not.toHaveBeenCalled();
    unmount();
  });

  test("reveals the conflict list and any overwrite failure in the body without moving the footer", async () => {
    const resources = Array.from({ length: 26 }, (_, i) => `environments/test-${i}`);
    mocks.getReviewPolicyByResouce.mockReturnValue({ id: "reviewConfigs/other", name: "Other review" });
    mocks.upsertReviewConfigTag.mockRejectedValueOnce(new Error("Unavailable"));
    const { container, render, unmount } = renderIntoContainer(
      <AttachResourcesPanel show review={{ ...review, resources }} onClose={vi.fn()} />
    );
    const original = HTMLElement.prototype.scrollIntoView;
    const scroll = vi.fn();
    HTMLElement.prototype.scrollIntoView = scroll;
    try {
      render();
      act(() => submitButton(container).click());
      const body = container.querySelector("[data-sheet-body]")!;
      const footer = container.querySelector("[data-sheet-footer]")!;
      const warning = body.querySelector('[role="alert"]');
      expect(warning).toHaveTextContent(resources.at(-1)!);
      expect(scroll.mock.contexts.at(-1)).toBe(warning);
      const overwrite = [...footer.querySelectorAll("button")].find(
        (button) => button.textContent === "sql-review.attach-resource.overwrite-bindings"
      )!;
      await act(async () => overwrite.click());
      const alerts = body.querySelectorAll('[role="alert"]');
      expect(alerts).toHaveLength(2);
      expect(alerts[0]).toBe(warning);
      expect(alerts[1]).toHaveTextContent("common.failed");
      expect(scroll.mock.contexts.at(-1)).toBe(alerts[1]);
      expect(footer.querySelectorAll("button")).toHaveLength(2);
      expect(overwrite.disabled).toBe(false);
    } finally {
      HTMLElement.prototype.scrollIntoView = original;
      unmount();
    }
  });

  test("rechecks permission before saving resource bindings", async () => {
    const onClose = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<AttachResourcesPanel show review={review} onClose={onClose} />);
    render();
    mocks.canUpdate = false;
    await act(async () => submitButton(container).click());
    const errorVisible = container.textContent?.includes("sql-review.no-permission");
    unmount();
    expect(mocks.upsertReviewConfigTag).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(errorVisible).toBe(true);
  });
  test("prepares the project list in the app-store cache", () => {
    const { render, unmount } = renderIntoContainer(
      <AttachResourcesPanel
        show
        review={{
          id: "reviewConfigs/test",
          enforce: true,
          name: "Test review",
          resources: [],
          ruleList: [],
        }}
        onClose={vi.fn()}
      />
    );

    render();

    expect(mocks.fetchProjectList).toHaveBeenCalledWith({
      signal: expect.any(AbortSignal),
      cache: true,
      filter: { excludeDefault: true },
    });

    unmount();
  });

  test("does not render cached default project", () => {
    appStoreState.projectsByName = {
      "projects/default": {
        name: "projects/default",
        title: "Default project",
        state: State.ACTIVE,
      },
      "projects/customer": {
        name: "projects/customer",
        title: "Customer project",
        state: State.ACTIVE,
      },
    };
    const { container, render, unmount } = renderIntoContainer(
      <AttachResourcesPanel
        show
        review={{
          id: "reviewConfigs/test",
          enforce: true,
          name: "Test review",
          resources: [],
          ruleList: [],
        }}
        onClose={vi.fn()}
      />
    );

    render();

    expect(container.textContent).toContain("Customer project");
    expect(container.textContent).not.toContain("Default project");

    unmount();
  });
});

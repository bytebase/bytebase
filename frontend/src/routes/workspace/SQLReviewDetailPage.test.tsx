import { Engine } from "@/types/proto-es/v1/common_pb";
import { SQLReviewRule_Type } from "@/types/proto-es/v1/review_config_service_pb";
import type { ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  getOrFetchReviewPolicyByName: vi.fn(),
  getReviewPolicyByName: vi.fn(),
  removeReviewPolicy: vi.fn(),
  guard: vi.fn(),
  replace: vi.fn(),
  upsertReviewPolicy: vi.fn(),
  attachResourcesPanel: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.guard,
}));
vi.mock("@/app/router", () => ({
  router: {
    replace: mocks.replace,
  },
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("@/components/sql-review/Panels", () => ({
  AttachResourcesPanel: (props: object) => {
    mocks.attachResourcesPanel(props);
    return null;
  },
}));

vi.mock("@/components/sql-review/ResourceLink", () => ({
  ResourceLink: ({ resource }: { resource: string }) => <span>{resource}</span>,
}));

vi.mock("@/components/sql-review/RuleTable", () => ({
  RuleTableWithFilter: ({
    onRuleUpsert,
  }: {
    onRuleUpsert: (
      rule: { engine: number; type: number },
      update: object
    ) => void;
  }) => (
    <button
      type="button"
      onClick={() =>
        onRuleUpsert(
          { engine: Engine.MYSQL, type: SQLReviewRule_Type.NAMING_TABLE },
          { level: 2 }
        )
      }
    >
      Change rule
    </button>
  ),
}));

vi.mock("@/components/sql-review/TabsByEngine", () => ({
  TabsByEngine: ({
    children,
  }: {
    children: (ruleList: unknown[], engine: number) => ReactNode;
  }) => <div>{children([], 1)}</div>,
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/stores/sqlReview", () => ({
  useSQLReviewStore: Object.assign(
    () => ({
      getReviewPolicyByName: mocks.getReviewPolicyByName,
      removeReviewPolicy: mocks.removeReviewPolicy,
      upsertReviewPolicy: mocks.upsertReviewPolicy,
    }),
    {
      getState: () => ({
        getOrFetchReviewPolicyByName: mocks.getOrFetchReviewPolicyByName,
      }),
    }
  ),
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: vi.fn(() => true),
  setDocumentTitle: vi.fn(),
  sqlReviewNameFromSlug: (slug: string) => slug,
}));

let SQLReviewDetailPage: typeof import("./SQLReviewDetailPage").SQLReviewDetailPage;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);

  act(() => {
    root.render(element);
  });

  return {
    container,
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.getReviewPolicyByName.mockReturnValue({
    id: "policy-1",
    enforce: true,
    name: "Sample SQL Review Config",
    ruleList: [
      { engine: Engine.MYSQL, type: SQLReviewRule_Type.NAMING_TABLE, level: 1 },
    ],
    resources: ["projects/sample"],
  });
  ({ SQLReviewDetailPage } = await import("./SQLReviewDetailPage"));
});

describe("SQLReviewDetailPage", () => {
  test("places resource attachment below the complete warning in the alert action row", () => {
    mocks.getReviewPolicyByName.mockReturnValue({
      id: "policy-1",
      enforce: true,
      name: "Sample SQL Review Config",
      ruleList: [],
      resources: [],
    });
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );
    const action = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "sql-review.attach-resource.self"
    )!;
    const actions = action.closest('[data-slot="alert-actions"]');
    expect(actions).toHaveClass("mt-3", "justify-start", "gap-2");
    const footer = actions?.parentElement;
    expect(footer).toHaveAttribute("data-slot", "alert-footer");
    expect(footer?.parentElement?.lastElementChild).toBe(footer);
    expect(actions?.closest('[role="alert"]')).toContainElement(action);
    expect(actions?.textContent).not.toContain(
      "sql-review.attach-resource.label"
    );
    expect(action).toHaveClass(
      "min-h-7",
      "text-xs",
      "leading-4",
      "bg-background",
      "text-control",
      "border-control-border",
      "whitespace-normal"
    );
    act(() => action.dispatchEvent(new MouseEvent("click", { bubbles: true })));
    expect(mocks.attachResourcesPanel).toHaveBeenLastCalledWith(
      expect.objectContaining({ show: true })
    );
    unmount();
  });

  test("prevents a second attachment action while rules are dirty", () => {
    mocks.getReviewPolicyByName.mockReturnValue({
      id: "policy-1",
      enforce: true,
      name: "Review standards",
      ruleList: [],
      resources: [],
    });
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );
    const button = (label: string) => [...container.querySelectorAll("button")].find(
      (item) => item.textContent === label
    );
    act(() => button("Change rule")!.click());
    expect(button("sql-review.attach-resource.self")).toBeUndefined();
    expect(button("sql-review.attach-resource.change-resources")).toBeDisabled();
    expect(container.querySelector("h1")).toHaveTextContent("Review standards");
    act(() => button("common.cancel")!.click());
    expect(button("sql-review.attach-resource.self")).toBeEnabled();
    unmount();
  });

  test("does not show attachment recovery when resources are linked", () => {
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );
    expect(
      [...container.querySelectorAll("button")].some(
        (button) => button.textContent === "sql-review.attach-resource.self"
      )
    ).toBe(false);
    expect(container.querySelector('[data-slot="alert-footer"]')).toBeNull();
    unmount();
  });

  test("protects rule changes and does not overwrite the policy name", async () => {
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );
    const button = (text: string) =>
      [...container.querySelectorAll("button")].find(
        (b) => b.textContent === text
      )!;
    act(() => button("Change rule").click());
    expect(mocks.guard).toHaveBeenLastCalledWith(true);
    expect(button("sql-review.delete")).toBeDisabled();
    mocks.upsertReviewPolicy.mockRejectedValueOnce(new Error("lost"));
    await act(async () => button("common.update").click());
    expect(mocks.upsertReviewPolicy).toHaveBeenCalledOnce();
    expect(mocks.upsertReviewPolicy.mock.calls[0][0]).not.toHaveProperty(
      "title"
    );
    expect(container.querySelector("[role=alert]")).toHaveTextContent(
      "save-unconfirmed"
    );
    expect(mocks.guard).toHaveBeenLastCalledWith(true);
    act(() => button("common.cancel").click());
    expect(mocks.guard).toHaveBeenLastCalledWith(false);
    unmount();
  });

  test("keeps changed-rule actions at the bottom without extra side inset", () => {
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );

    expect(container.firstElementChild).toHaveClass(
      "flex",
      "h-full",
      "min-h-0",
      "flex-col",
      "overflow-hidden"
    );

    act(() => {
      [...container.querySelectorAll("button")]
        .find((button) => button.textContent === "Change rule")
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const footer = container.querySelector(
      '[data-slot="sticky-action-footer"]'
    );
    const scrollContent = container.querySelector(
      '[data-slot="sql-review-detail-content"]'
    );
    const content = container.querySelector(
      '[data-slot="sticky-action-footer-content"]'
    );

    expect(scrollContent).toHaveClass("min-h-0", "flex-1", "overflow-y-auto");
    expect(footer?.previousElementSibling).toBe(scrollContent);
    expect(footer).toHaveClass("shrink-0");
    expect(footer).not.toHaveClass("mt-4");
    expect(footer).not.toHaveClass("mt-auto");
    expect(content).toHaveClass("px-(--page-inset)", "gap-x-2", "gap-y-2");

    unmount();
  });

  test("keeps the delete policy action at its natural button width", () => {
    const { container, unmount } = renderIntoContainer(
      <SQLReviewDetailPage sqlReviewPolicySlug="policy-1" />
    );

    const deleteButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "sql-review.delete"
    );

    expect(deleteButton).toHaveClass("self-start");
    expect(deleteButton).not.toHaveClass("w-full");

    unmount();
  });
});

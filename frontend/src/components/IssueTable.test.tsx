import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import {
  ApprovalStatus,
  IssueStatus,
  RiskLevel,
} from "@/types/proto-es/v1/common_pb";
import {
  Issue_Type,
  IssueSchema,
} from "@/types/proto-es/v1/issue_service_pb";
import {
  LabelSchema,
  ProjectSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { hexToColor } from "@/utils";
import { emptySearchParams } from "./AdvancedSearch";
import {
  IssueListItem,
  IssueListPanel,
  IssueSearchBar,
  PresetButtons,
} from "./IssueTable";

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({ email: "reviewer@example.com" }),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    type: "3rdParty",
    init: vi.fn(),
  },
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

vi.mock("@/components/TimeRangePicker", () => ({
  TimeRangePicker: () => <div data-testid="time-range-picker" />,
}));

class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}

globalThis.ResizeObserver =
  ResizeObserverMock as unknown as typeof ResizeObserver;

describe("IssueSearchBar", () => {
  test("renders the default advanced search placeholder", () => {
    render(
      <IssueSearchBar
        params={emptySearchParams()}
        onParamsChange={vi.fn()}
        scopeOptions={[]}
      />
    );

    expect(screen.getByPlaceholderText("common.filter")).toBeInTheDocument();
  });
});

describe("PresetButtons", () => {
  test("uses accessible tabs for the three views and fills matching scopes", () => {
    const onParamsChange = vi.fn();
    render(
      <PresetButtons
        params={{
          query: "",
          scopes: [
            { id: "status", value: "OPEN" },
            { id: "approval", value: "PENDING" },
            { id: "current-approver", value: "reviewer@example.com" },
          ],
        }}
        onParamsChange={onParamsChange}
      />
    );

    expect(screen.getByRole("tablist")).toBeInTheDocument();

    const waiting = screen.getByRole("tab", {
      name: "issue.views.waiting-for-my-approval",
    });
    expect(waiting).toHaveAttribute("aria-selected", "true");

    fireEvent.click(
      screen.getByRole("tab", { name: "issue.views.created-by-me" })
    );
    expect(onParamsChange).toHaveBeenCalledWith({
      query: "",
      scopes: [
        { id: "creator", value: "reviewer@example.com", readonly: undefined },
      ],
    });

    onParamsChange.mockClear();
    fireEvent.click(
      screen.getByRole("tab", { name: "issue.views.all-issues" })
    );
    expect(onParamsChange).toHaveBeenCalledWith({
      query: "",
      scopes: [],
    });
  });

  test("keeps every tab unselected when the filter matches no preset", () => {
    const onParamsChange = vi.fn();
    render(
      <PresetButtons
        params={{
          query: "",
          scopes: [
            { id: "status", value: "OPEN" },
            { id: "approval", value: "APPROVED" },
          ],
        }}
        onParamsChange={onParamsChange}
      />
    );

    for (const tab of screen.getAllByRole("tab")) {
      expect(tab).toHaveAttribute("aria-selected", "false");
    }

    // A tab click from the no-match state must still apply its preset.
    fireEvent.click(
      screen.getByRole("tab", { name: "issue.views.waiting-for-my-approval" })
    );
    expect(onParamsChange).toHaveBeenCalled();
  });
});

describe("IssueListPanel header filters, density, and selection", () => {
  const initial = useAppStore.getState();
  beforeEach(() => {
    try {
      window.localStorage.removeItem("bb.issue-list.density");
    } catch {
      // Ignore unavailable storage.
    }
    vi.stubGlobal("matchMedia", () => ({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    useAppStore.setState(initial);
  });

  const issue = (project: string, id: number, status = IssueStatus.OPEN) =>
    create(IssueSchema, {
      name: `projects/${project}/issues/${id}`,
      title: `Issue ${id}`,
      creator: "users/creator@example.com",
      status,
      type: Issue_Type.DATABASE_CHANGE,
      riskLevel: RiskLevel.HIGH,
    });

  const panel = (
    issues: ReturnType<typeof issue>[],
    overrides?: Partial<React.ComponentProps<typeof IssueListPanel>>
  ) => (
    <IssueListPanel
      params={emptySearchParams()}
      onParamsChange={vi.fn()}
      onOrderByChange={vi.fn()}
      isLoading={false}
      onRetry={vi.fn()}
      issues={issues}
      onBatchUpdated={vi.fn()}
      {...overrides}
    />
  );

  test("toggles Open/Closed status buttons and preserves readonly scopes", () => {
    const onParamsChange = vi.fn();
    render(
      panel([issue("one", 1)], {
        params: {
          query: "",
          scopes: [
            { id: "project", value: "one", readonly: true },
            { id: "status", value: "OPEN" },
            { id: "approval", value: "PENDING" },
            { id: "current-approver", value: "reviewer@example.com" },
          ],
        },
        onParamsChange,
      })
    );

    const openBtn = screen.getByRole("button", { name: "issue.table.open" });
    const closedBtn = screen.getByRole("button", {
      name: "issue.table.closed",
    });
    expect(openBtn).toHaveAttribute("aria-pressed", "true");
    expect(closedBtn).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(closedBtn);
    expect(onParamsChange).toHaveBeenCalledWith({
      query: "",
      scopes: [
        { id: "project", value: "one", readonly: true },
        { id: "status", value: "DONE" },
        { id: "status", value: "CANCELED" },
      ],
    });
  });

  test("switches between comfortable and compact row densities", () => {
    render(panel([issue("one", 1)]));

    const item = screen.getByTestId("issue-list-item");
    expect(item).toHaveAttribute("data-density", "comfortable");
    expect(screen.getByText("#1")).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "issue.list.compact" })
    );
    expect(item).toHaveAttribute("data-density", "compact");
    expect(screen.queryByText("#1")).toBeNull();
    // Risk icon remains visible in compact rows.
    expect(
      screen.getByRole("img", { name: "issue.risk-level.high-risk" })
    ).toBeInTheDocument();
  });

  test("keeps keyboard focus on select-all when entering and leaving bulk actions", () => {
    useAppStore.setState({ hasWorkspacePermission: () => true });
    render(panel([issue("one", 1), issue("one", 2)]));
    const selectAll = screen.getByRole("checkbox", {
      name: "list.select-loaded",
    });
    selectAll.focus();
    for (const checked of [true, false]) {
      fireEvent.keyDown(selectAll, { key: " ", code: "Space" });
      fireEvent.keyUp(selectAll, { key: " ", code: "Space" });
      expect(selectAll).toHaveFocus();
      expect(selectAll).toHaveAttribute("aria-checked", String(checked));
    }
  });

  test("turns the list header into bulk actions on selection and drops newly completed selections", () => {
    useAppStore.setState({ hasWorkspacePermission: () => true });
    const first = issue("one", 1);
    const second = issue("one", 2);
    const done = issue("one", 3, IssueStatus.DONE);
    const view = render(panel([first, second, done]));

    const disabled = screen.getByRole("checkbox", { name: /Issue 3/ });
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(disabled);
    expect(
      screen.queryByRole("group", { name: "common.n-selected" })
    ).toBeNull();

    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 1/ }));
    expect(
      screen.getByRole("group", { name: "common.n-selected" })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "issue.table.open" })
    ).toBeNull();

    fireEvent.click(
      screen.getByRole("checkbox", { name: "list.select-loaded" })
    );
    expect(screen.getByRole("checkbox", { name: /Issue 2/ })).toBeChecked();
    expect(disabled).not.toBeChecked();
    expect(
      screen.getByRole("button", { name: "issue.batch-transition.close" })
    ).toBeEnabled();

    view.rerender(panel([first, issue("one", 2, IssueStatus.DONE), done]));
    expect(screen.getByRole("checkbox", { name: /Issue 2/ })).not.toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "list.select-loaded" })
    ).toBeChecked();
  });

  test.each([IssueStatus.OPEN, IssueStatus.CANCELED])(
    "blocks both actions across projects for status %s until the selection is narrowed",
    (status) => {
      useAppStore.setState({ hasWorkspacePermission: () => true });
      render(panel([issue("one", 1, status), issue("two", 2, status)]));
      const first = screen.getByRole("checkbox", { name: /Issue 1/ });
      const second = screen.getByRole("checkbox", { name: /Issue 2/ });
      fireEvent.click(first);
      fireEvent.click(second);
      const reason = "issue.batch-transition.single-project";
      const warning = screen.getByText(reason);
      expect(warning).toBeVisible();
      expect(warning.closest('[role="status"]')?.querySelector("svg")).toHaveClass(
        "text-warning"
      );
      const close = screen.getByRole("button", {
        name: "issue.batch-transition.close",
      });
      const reopen = screen.getByRole("button", {
        name: "issue.batch-transition.reopen",
      });
      expect(close).toBeDisabled();
      expect(reopen).toBeDisabled();
      expect(close).toHaveAccessibleDescription(reason);
      expect(reopen).toHaveAccessibleDescription(reason);
      fireEvent.click(second);
      expect(screen.queryByText(reason)).toBeNull();
      const action = status === IssueStatus.OPEN ? "close" : "reopen";
      const enabled = screen.getByRole("button", {
        name: `issue.batch-transition.${action}`,
      });
      expect(enabled).toBeEnabled();
      expect(enabled).not.toHaveAttribute("aria-describedby");
    }
  );

  test("updates the shared reason as project and status restrictions clear", () => {
    useAppStore.setState({ hasWorkspacePermission: () => true });
    render(
      panel([
        issue("one", 1),
        issue("one", 2, IssueStatus.CANCELED),
        issue("two", 3),
      ])
    );
    for (const id of [1, 2, 3]) {
      fireEvent.click(
        screen.getByRole("checkbox", { name: new RegExp(`Issue ${id}`) })
      );
    }
    expect(
      screen.getByText("issue.batch-transition.single-project")
    ).toBeVisible();
    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 3/ }));
    expect(
      screen.queryByText("issue.batch-transition.single-project")
    ).toBeNull();
    const reason = "issue.batch-transition.mixed-status";
    expect(screen.getByText(reason)).toBeVisible();
    for (const action of ["close", "reopen"]) {
      const button = screen.getByRole("button", {
        name: `issue.batch-transition.${action}`,
      });
      expect(button).toBeDisabled();
      expect(button).toHaveAccessibleDescription(reason);
    }
    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 1/ }));
    expect(screen.queryByText(reason)).toBeNull();
    expect(
      screen.getByRole("button", { name: "issue.batch-transition.reopen" })
    ).toBeEnabled();
  });

  test.each(["initial", "denied"] as const)(
    "preserves header filters (including Created and Sort) when the read fails with %s",
    (failure) => {
      render(panel([], { failure }));

      expect(screen.getByRole("alert")).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "issue.table.open" })
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "issue.table.closed" })
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "issue.filter.author" })
      ).toBeInTheDocument();
      expect(screen.getByTestId("time-range-picker")).toBeInTheDocument();
      expect(
        screen.getByRole("button", {
          name: "issue.sort.sort: issue.sort.newest",
        })
      ).toBeInTheDocument();
      expect(
        screen.getByRole("checkbox", { name: "list.select-loaded" })
      ).toHaveAttribute("aria-disabled", "true");
    }
  );

  test("sends explicit create_time desc when choosing Newest in the sort menu", () => {
    const onOrderByChange = vi.fn();
    render(
      panel([issue("one", 1)], {
        orderBy: "update_time desc",
        onOrderByChange,
      })
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: "issue.sort.sort: issue.sort.recently-updated",
      })
    );
    fireEvent.click(
      screen.getByRole("menuitem", { name: "issue.sort.newest" })
    );

    expect(onOrderByChange).toHaveBeenCalledWith("create_time desc");
  });

  test("leaves arrow keys and Enter to the IME while composing an author search", async () => {
    vi.useFakeTimers();
    try {
      useAppStore.setState({
        listUsers: vi.fn().mockResolvedValue({
          users: [
            {
              email: "li@example.com",
              title: "Li",
              name: "users/li@example.com",
            },
          ],
          nextPageToken: "",
        }),
      });
      const onParamsChange = vi.fn();
      render(panel([issue("one", 1)], { onParamsChange }));
      fireEvent.click(
        screen.getByRole("button", { name: "issue.filter.author" })
      );
      const input = screen.getByLabelText("issue.filter.search-author");
      fireEvent.compositionStart(input);
      fireEvent.change(input, { target: { value: "li" } });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(500);
      });
      expect(screen.getByText("Li")).toBeInTheDocument();

      for (const key of ["ArrowDown", "ArrowUp", "Enter"]) {
        expect(fireEvent.keyDown(input, { key, isComposing: true })).toBe(true);
      }
      expect(onParamsChange).not.toHaveBeenCalled();
      fireEvent.compositionEnd(input);
      fireEvent.keyDown(input, { key: "Enter" });
      expect(onParamsChange).toHaveBeenCalledWith({
        query: "",
        scopes: [{ id: "creator", value: "li@example.com" }],
      });
    } finally {
      vi.useRealTimers();
    }
  });

  test("blocks Enter selection in Author filter while a new search is loading", async () => {
    vi.useFakeTimers();
    try {
      let resolveSecond!: (value: {
        users: Array<{ email: string; title: string; name: string }>;
        nextPageToken: string;
      }) => void;
      const listUsers = vi
        .fn()
        .mockResolvedValueOnce({
          users: [
            {
              email: "sam@example.com",
              title: "Sam Rivera",
              name: "users/sam@example.com",
            },
          ],
          nextPageToken: "",
        })
        .mockImplementationOnce(
          () =>
            new Promise((resolve) => {
              resolveSecond = resolve;
            })
        );
      useAppStore.setState({ listUsers } as Partial<
        ReturnType<typeof useAppStore.getState>
      >);

      const onParamsChange = vi.fn();
      render(panel([issue("one", 1)], { onParamsChange }));

      fireEvent.click(
        screen.getByRole("button", { name: "issue.filter.author" })
      );
      await act(async () => {
        await vi.advanceTimersByTimeAsync(500);
      });
      expect(screen.getByText("Sam Rivera")).toBeInTheDocument();

      const input = screen.getByLabelText("issue.filter.search-author");
      fireEvent.change(input, { target: { value: "priya" } });
      // Pressing Enter during the debounce/network wait must not pick the stale user.
      fireEvent.keyDown(input, { key: "Enter" });
      expect(onParamsChange).not.toHaveBeenCalled();

      await act(async () => {
        await vi.advanceTimersByTimeAsync(500);
      });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(onParamsChange).not.toHaveBeenCalled();

      await act(async () => {
        resolveSecond({
          users: [
            {
              email: "priya@example.com",
              title: "Priya Nair",
              name: "users/priya@example.com",
            },
          ],
          nextPageToken: "",
        });
      });

      expect(screen.getByText("Priya Nair")).toBeInTheDocument();
      fireEvent.keyDown(input, { key: "Enter" });
      expect(onParamsChange).toHaveBeenCalledWith({
        query: "",
        scopes: [{ id: "creator", value: "priya@example.com" }],
      });
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("IssueListItem", () => {
  const initial = useAppStore.getState();

  afterEach(() => {
    useAppStore.setState(initial);
  });

  const issue = create(IssueSchema, {
    name: "projects/foo/issues/1",
    title: "Issue 1",
    creator: "users/creator@example.com",
    status: IssueStatus.OPEN,
    type: Issue_Type.DATABASE_CHANGE,
    riskLevel: RiskLevel.MODERATE,
    labels: ["cleanup"],
    approvalStatus: ApprovalStatus.PENDING,
  });

  test("marks normal row and title-link navigation for restoration", () => {
    const onOpenIssue = vi.fn();
    const { rerender } = render(
      <IssueListItem
        issue={issue}
        selected={false}
        onToggleSelection={vi.fn()}
        onOpenIssue={onOpenIssue}
      />
    );
    expect(
      screen
        .getByTestId("issue-list-item")
        .querySelector("[data-slot='issue-status-icon']")
    ).toBeTruthy();
    expect(
      screen
        .getByTestId("issue-list-item")
        .querySelector("[data-slot='issue-summary']")
    ).toBeTruthy();
    expect(
      screen.getByText(
        "issue.advanced-search.scope.issue-type.value.database-change"
      )
    ).toBeInTheDocument();
    expect(
      screen.getByText("issue.risk-level.moderate-risk")
    ).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("issue-list-item"));
    expect(onOpenIssue).toHaveBeenCalledOnce();

    onOpenIssue.mockClear();
    rerender(
      <IssueListItem
        issue={issue}
        selected={false}
        onToggleSelection={vi.fn()}
        onOpenIssue={onOpenIssue}
      />
    );
    fireEvent.click(screen.getByRole("link", { name: "Issue 1" }));
    expect(onOpenIssue).toHaveBeenCalledOnce();
  });

  test("renders round labels and keeps project visible in both comfortable and compact modes", () => {
    const project = create(ProjectSchema, {
      name: "projects/foo",
      title: "Orders",
      issueLabels: [
        create(LabelSchema, {
          value: "cleanup",
          color: hexToColor("#2b66ff"),
        }),
      ],
    });
    useAppStore.setState({
      projectsByName: { "projects/foo": project },
    });

    const { rerender } = render(
      <IssueListItem
        issue={issue}
        selected
        showProject
        density="comfortable"
        onToggleSelection={vi.fn()}
      />
    );

    const item = screen.getByTestId("issue-list-item");
    expect(item).toHaveAttribute("data-state", "selected");
    expect(screen.getByText("cleanup")).toHaveAttribute(
      "data-slot",
      "issue-label"
    );
    expect(screen.getByRole("link", { name: "Orders" })).toBeInTheDocument();
    expect(screen.getByText("#1")).toBeInTheDocument();

    rerender(
      <IssueListItem
        issue={issue}
        selected={false}
        showProject
        density="compact"
        onToggleSelection={vi.fn()}
      />
    );

    expect(screen.getByRole("link", { name: "Orders" })).toBeInTheDocument();
    expect(screen.queryByText("#1")).toBeNull();
    expect(
      screen.getByRole("img", { name: "issue.risk-level.moderate-risk" })
    ).toBeInTheDocument();
  });

  test("does not mark modified title-link navigation", () => {
    const onOpenIssue = vi.fn();
    render(
      <IssueListItem
        issue={issue}
        selected={false}
        onToggleSelection={vi.fn()}
        onOpenIssue={onOpenIssue}
      />
    );

    fireEvent.click(screen.getByRole("link", { name: "Issue 1" }), {
      ctrlKey: true,
    });
    expect(onOpenIssue).not.toHaveBeenCalled();
  });
});

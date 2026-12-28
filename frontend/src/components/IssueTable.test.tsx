import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { IssueStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { emptySearchParams } from "./AdvancedSearch";
import { IssueListItem, IssueListPanel, IssueSearchBar, PresetButtons } from "./IssueTable";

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
        orderBy=""
        onOrderByChange={vi.fn()}
        scopeOptions={[]}
      />
    );

    expect(screen.getByPlaceholderText("common.filter")).toBeInTheDocument();
    expect(screen.getByTestId("time-range-picker").parentElement).toHaveClass(
      "flex-wrap",
      "gap-2"
    );
  });
});

describe("PresetButtons", () => {
  test("uses accessible tabs and updates the selected preset", () => {
    const onParamsChange = vi.fn();
    render(
      <PresetButtons
        params={{ query: "", scopes: [{ id: "status", value: "OPEN" }] }}
        onParamsChange={onParamsChange}
      />
    );

    expect(screen.getByRole("tablist")).toBeInTheDocument();

    const open = screen.getByRole("tab", { name: "issue.table.open" });
    expect(open).toHaveAttribute("aria-selected", "true");

    fireEvent.click(screen.getByRole("tab", { name: "issue.table.closed" }));
    expect(onParamsChange).toHaveBeenCalledWith({
      query: "",
      scopes: [
        { id: "status", value: "DONE", readonly: undefined },
        { id: "status", value: "CANCELED", readonly: undefined },
      ],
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
      screen.getByRole("tab", { name: "issue.waiting-approval" })
    );
    expect(onParamsChange).toHaveBeenCalled();
  });
});

describe("IssueListPanel selection", () => {
  const initial = useAppStore.getState();
  beforeEach(() => {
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
    });
  const panel = (...issues: ReturnType<typeof issue>[]) => (
    <IssueListPanel
      params={emptySearchParams()}
      onParamsChange={vi.fn()}
      isLoading={false}
      onRetry={vi.fn()}
      issues={issues}
      onBatchUpdated={vi.fn()}
    />
  );

  test("select all skips completed issues and drops newly completed selections", () => {
    useAppStore.setState({ hasWorkspacePermission: () => true });
    const first = issue("one", 1);
    const second = issue("one", 2);
    const done = issue("one", 3, IssueStatus.DONE);
    const view = render(panel(first, second, done));
    const disabled = screen.getByRole("checkbox", { name: /Issue 3/ });
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(disabled);
    expect(screen.queryByRole("group", { name: "common.n-selected" })).toBeNull();
    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 1/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: "list.select-loaded" }));
    expect(screen.getByRole("checkbox", { name: /Issue 2/ })).toBeChecked();
    expect(disabled).not.toBeChecked();
    expect(screen.getByRole("button", { name: "issue.batch-transition.close" })).toBeEnabled();
    view.rerender(panel(first, issue("one", 2, IssueStatus.DONE), done));
    expect(screen.getByRole("checkbox", { name: /Issue 2/ })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: "list.select-loaded" })).toBeChecked();
  });

  test.each([IssueStatus.OPEN, IssueStatus.CANCELED])(
    "blocks both actions across projects for status %s until the selection is narrowed",
    (status) => {
      useAppStore.setState({ hasWorkspacePermission: () => true });
      render(panel(issue("one", 1, status), issue("two", 2, status)));
      const first = screen.getByRole("checkbox", { name: /Issue 1/ });
      const second = screen.getByRole("checkbox", { name: /Issue 2/ });
      fireEvent.click(first);
      fireEvent.click(second);
      const reason = "issue.batch-transition.single-project";
      const warning = screen.getByText(reason);
      expect(warning).toBeVisible();
      expect(warning.closest('[role="status"]')?.querySelector('svg')).toHaveClass("text-warning");
      const close = screen.getByRole("button", { name: "issue.batch-transition.close" });
      const reopen = screen.getByRole("button", { name: "issue.batch-transition.reopen" });
      expect(close).toBeDisabled();
      expect(reopen).toBeDisabled();
      expect(close).toHaveAccessibleDescription(reason);
      expect(reopen).toHaveAccessibleDescription(reason);
      fireEvent.click(second);
      expect(screen.queryByText(reason)).toBeNull();
      const action = status === IssueStatus.OPEN ? "close" : "reopen";
      const enabled = screen.getByRole("button", { name: `issue.batch-transition.${action}` });
      expect(enabled).toBeEnabled();
      expect(enabled).not.toHaveAttribute("aria-describedby");
    }
  );

  test("updates the shared reason as project and status restrictions clear", () => {
    useAppStore.setState({ hasWorkspacePermission: () => true });
    render(panel(issue("one", 1), issue("one", 2, IssueStatus.CANCELED), issue("two", 3)));
    for (const id of [1, 2, 3]) {
      fireEvent.click(screen.getByRole("checkbox", { name: new RegExp(`Issue ${id}`) }));
    }
    expect(screen.getByText("issue.batch-transition.single-project")).toBeVisible();
    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 3/ }));
    expect(screen.queryByText("issue.batch-transition.single-project")).toBeNull();
    const reason = "issue.batch-transition.mixed-status";
    expect(screen.getByText(reason)).toBeVisible();
    for (const action of ["close", "reopen"]) {
      const button = screen.getByRole("button", { name: `issue.batch-transition.${action}` });
      expect(button).toBeDisabled();
      expect(button).toHaveAccessibleDescription(reason);
    }
    fireEvent.click(screen.getByRole("checkbox", { name: /Issue 1/ }));
    expect(screen.queryByText(reason)).toBeNull();
    expect(screen.getByRole("button", { name: "issue.batch-transition.reopen" })).toBeEnabled();
  });
});

describe("IssueListItem", () => {
  const issue = create(IssueSchema, {
    name: "projects/foo/issues/1",
    title: "Issue 1",
    creator: "users/creator@example.com",
    status: IssueStatus.OPEN,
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
      screen.getByTestId("issue-list-item").querySelector("[data-slot='issue-status-icon']")
    ).toBeTruthy();
    expect(
      screen.getByTestId("issue-list-item").querySelector("[data-slot='issue-summary']")
    ).toBeTruthy();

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

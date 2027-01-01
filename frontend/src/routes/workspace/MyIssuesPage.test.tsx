import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { IssueStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { MyIssuesPage } from "./MyIssuesPage";

const mocks = vi.hoisted(() => ({
  usePagedData: vi.fn(),
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router/NavigationScrollRestoration", () => ({
  markListScrollRestorationEntry: vi.fn(),
  useListScrollRestorationKey: () => undefined,
  useListScrollRestorationLoadMore: vi.fn(),
}));

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({ email: "me@example.com" }),
}));

vi.mock("@/hooks/useMediaQuery", () => ({
  useMediaQuery: () => false,
}));

vi.mock("@/hooks/usePagedData", () => ({
  PagedTableFooter: () => null,
  usePagedData: mocks.usePagedData,
}));

vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageContent: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
  WorkspacePageFooter: ({ children }: { children: ReactNode }) =>
    createElement("footer", {}, children),
  WorkspacePageLayout: ({ children }: { children: ReactNode }) =>
    createElement("div", {}, children),
}));

class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver =
  ResizeObserverMock as unknown as typeof ResizeObserver;

let q = "";
function LocationProbe() {
  const { search } = useLocation();
  q = new URLSearchParams(search).get("q") ?? "";
  return null;
}

describe("MyIssuesPage", () => {
  const initial = useAppStore.getState();

  beforeEach(() => {
    q = "";
    mocks.usePagedData.mockReset();
    const issue = create(IssueSchema, {
      name: "projects/orders/issues/42",
      title: "Backfill region codes",
      creator: "users/creator@example.com",
      status: IssueStatus.OPEN,
    });
    mocks.usePagedData.mockReturnValue({
      dataList: [issue],
      hasMore: false,
      isFetchingMore: false,
      isLoading: false,
      loadMore: vi.fn(),
      onPageSizeChange: vi.fn(),
      pageSize: 50,
      pageSizeOptions: [50],
      refresh: vi.fn(),
    });
    useAppStore.setState({
      projectsByName: {
        "projects/orders": create(ProjectSchema, {
          name: "projects/orders",
          title: "Orders",
        }),
      },
      batchGetOrFetchUsers: vi.fn(async () => []),
      listIssues: vi.fn(async () => ({ issues: [], nextPageToken: "" })),
    } as unknown as Partial<ReturnType<typeof useAppStore.getState>>);
  });

  afterEach(() => {
    useAppStore.setState(initial);
    vi.clearAllMocks();
  });

  test("renders view tabs above search, omits project-only Label filter, and shows project name on rows", async () => {
    render(
      <MemoryRouter initialEntries={["/issues"]}>
        <MyIssuesPage />
        <LocationProbe />
      </MemoryRouter>
    );

    expect(
      screen.getByRole("tab", { name: "issue.views.waiting-for-my-approval" })
    ).toHaveAttribute("aria-selected", "true");
    expect(
      screen.queryByRole("button", { name: /issue\.filter\.label/ })
    ).toBeNull();
    expect(screen.getByRole("link", { name: "Orders" })).toBeInTheDocument();

    const { fetchList } = mocks.usePagedData.mock.lastCall?.[0] as {
      fetchList: (params: { pageSize: number; pageToken: string }) => Promise<unknown>;
    };
    await fetchList({ pageSize: 50, pageToken: "" });
    expect(useAppStore.getState().listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        find: expect.objectContaining({
          orderBy: "create_time desc",
        }),
      })
    );

    fireEvent.click(
      screen.getByRole("tab", { name: "issue.views.all-issues" })
    );
    await waitFor(() => expect(q).toBe(""));
  });
});

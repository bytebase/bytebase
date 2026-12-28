import { create } from "@bufbuild/protobuf";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import {
  AccessGrant_Status,
  AccessGrantSchema,
} from "@/types/proto-es/v1/access_grant_service_pb";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";

vi.mock("@/hooks/useMediaQuery", () => ({
  useMediaQuery: () => false,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

import { ProjectAccessGrantsPage } from "./ProjectAccessGrantsPage";

describe("ProjectAccessGrantsPage refresh", () => {
  let originalState: ReturnType<typeof useAppStore.getState>;

  beforeEach(() => {
    originalState = useAppStore.getState();
    localStorage.removeItem(
      "bb.paged-table.project-projects/p1-access-grants.alice@example.com"
    );
    const project = create(ProjectSchema, {
      name: "projects/p1",
      title: "Example project",
    });
    const user = create(UserSchema, {
      name: "users/alice@example.com",
      email: "alice@example.com",
    });
    useAppStore.setState({
      projectsByName: { [project.name]: project },
      currentUser: user,
      loadCurrentUser: async () => user,
      loadServerInfo: async () => undefined,
      loadSubscription: async () => undefined,
      loadWorkspacePermissionState: async () => {},
      loadProjectIamPolicy: async () => undefined,
      hasProjectPermission: () => true,
      hasInstanceFeature: () => true,
    });
  });

  afterEach(() => {
    cleanup();
    useAppStore.setState(originalState, true);
  });

  test.each([
    {
      approvalStatus: ApprovalStatus.REJECTED,
      status: IssueStatus.OPEN,
      label: "Rejected",
    },
    {
      approvalStatus: ApprovalStatus.PENDING,
      status: IssueStatus.CANCELED,
      label: "Canceled",
    },
  ])(
    "hydrates pending request metadata to render $label",
    async ({ approvalStatus, status, label }) => {
      const grant = create(AccessGrantSchema, {
        name: "projects/p1/accessGrants/1",
        creator: "users/alice@example.com",
        status: AccessGrant_Status.PENDING,
        issue: "projects/p1/issues/42",
        query: "SELECT id FROM orders",
      });
      const fetchIssueByName = vi.fn(async () =>
        create(IssueSchema, {
          name: grant.issue,
          approvalStatus,
          status,
        })
      );
      useAppStore.setState({
        listAccessGrants: async () => ({
          accessGrants: [grant],
          nextPageToken: "",
        }),
        fetchIssueByName,
      });
      render(<ProjectAccessGrantsPage projectId="p1" />);
      expect(
        await screen.findByText(label)
      ).toBeVisible();
      expect(fetchIssueByName).toHaveBeenCalledExactlyOnceWith(
        grant.issue,
        true
      );
      expect(
        screen.queryByRole("button", { name: "common.more" })
      ).not.toBeInTheDocument();
    }
  );

  test("preserves the row action anchor during the refresh after confirmation", async () => {
    const grant = create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT id FROM orders",
    });
    const revokedGrant = { ...grant, status: AccessGrant_Status.REVOKED };
    type ListResult = Awaited<
      ReturnType<ReturnType<typeof useAppStore.getState>["listAccessGrants"]>
    >;
    let resolveRefresh!: (result: ListResult) => void;
    const listAccessGrants = vi
      .fn()
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockImplementationOnce(
        () =>
          new Promise<ListResult>((resolve) => {
            resolveRefresh = resolve;
          })
      );
    const revokeAccessGrant = vi.fn(async () => revokedGrant);
    useAppStore.setState({ listAccessGrants, revokeAccessGrant });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    const trigger = await screen.findByRole("button", { name: "common.more" });
    const table = screen.getByRole("table");
    await act(async () => trigger.focus());
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    const revokeItem = await screen.findByRole("menuitem", {
      name: "sql-editor.revoke-access",
    });
    await waitFor(() => expect(revokeItem).toHaveFocus());
    fireEvent.keyDown(revokeItem, { key: "Enter" });
    fireEvent.keyUp(revokeItem, { key: "Enter" });
    const popup = await screen.findByRole("dialog", {
      name: "sql-editor.revoke-access",
    });
    fireEvent.click(
      within(popup).getByRole("button", { name: "sql-editor.revoke-access" })
    );
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(2));
    expect(revokeAccessGrant).toHaveBeenCalledWith(grant.name);
    expect(table).toBeInTheDocument();
    expect(trigger).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.more" })).toBe(trigger);
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await act(async () =>
      resolveRefresh({ accessGrants: [revokedGrant], nextPageToken: "" })
    );
    expect(screen.getByRole("table")).toBe(table);
    expect(screen.getByRole("button", { name: "common.more" })).toBe(trigger);
  });

  test("retry after a confirmed revoke only reloads the list", async () => {
    const grant = create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT id FROM orders",
    });
    const revoked = { ...grant, status: AccessGrant_Status.REVOKED };
    const listAccessGrants = vi.fn()
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ accessGrants: [revoked], nextPageToken: "" });
    const revokeAccessGrant = vi.fn(async () => revoked);
    useAppStore.setState({ listAccessGrants, revokeAccessGrant });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    fireEvent.click(await screen.findByRole("button", { name: "common.more" }));
    const name = "sql-editor.revoke-access";
    fireEvent.click(await screen.findByRole("menuitem", { name }));
    const popup = await screen.findByRole("dialog", { name });
    fireEvent.click(within(popup).getByRole("button", { name }));
    expect(await screen.findByText("list.refresh-failed")).toBeVisible();
    expect(screen.getByRole("table")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(3));
    expect(screen.queryByText("list.refresh-failed")).not.toBeInTheDocument();
    expect(revokeAccessGrant).toHaveBeenCalledTimes(1);
  });

  test("a confirmed revoke leaves the active filter even if the refresh fails", async () => {
    const grant = create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT id FROM orders",
    });
    const listAccessGrants = vi.fn()
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockRejectedValueOnce(new Error("offline"));
    const revokeAccessGrant = vi.fn(async () => ({ ...grant, status: AccessGrant_Status.REVOKED }));
    useAppStore.setState({ listAccessGrants, revokeAccessGrant });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    await screen.findByRole("table");
    fireEvent.change(screen.getByPlaceholderText("issue.advanced-search.filter"), { target: { value: "status:" } });
    fireEvent.click(screen.getByText("common.active"));
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(2));
    fireEvent.click(await screen.findByRole("button", { name: "common.more" }));
    const name = "sql-editor.revoke-access";
    fireEvent.click(await screen.findByRole("menuitem", { name }));
    const popup = await screen.findByRole("dialog", { name });
    fireEvent.click(within(popup).getByRole("button", { name }));
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(3));
    expect(await screen.findByText("list.load-failed")).toBeVisible();
    expect(screen.queryByRole("table")).toBeNull();
    expect(revokeAccessGrant).toHaveBeenCalledTimes(1);
  });

  test("preserves resized columns across a server-side sort", async () => {
    const grant = create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT id FROM orders",
    });
    let resolveSort!: (result: {
      accessGrants: (typeof grant)[];
      nextPageToken: string;
    }) => void;
    const listAccessGrants = vi
      .fn()
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveSort = resolve;
          })
      );
    useAppStore.setState({ listAccessGrants });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    const table = await screen.findByRole("table");
    const status = screen.getByRole("columnheader", { name: "common.status" });
    fireEvent.mouseDown(status.querySelector("div")!, { clientX: 100 });
    fireEvent.mouseMove(document, { clientX: 180 });
    fireEvent.mouseUp(document);
    expect(table.querySelector("col")).toHaveStyle({ width: "240px" });
    fireEvent.click(
      screen.getByRole("columnheader", { name: "common.creator" })
    );
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(2));
    expect(table).not.toBeInTheDocument();
    await act(async () =>
      resolveSort({ accessGrants: [grant], nextPageToken: "" })
    );
    expect(screen.getByRole("table").querySelector("col")).toHaveStyle({
      width: "240px",
    });
  });

  test.each(["search", "status", "sort", "page size", "project"])(
    "hides stale rows while a new %s query is loading",
    async (changed) => {
      const grant = create(AccessGrantSchema, {
        name: "projects/p1/accessGrants/1",
        creator: "users/alice@example.com",
        status: AccessGrant_Status.ACTIVE,
        query: "SELECT id FROM orders",
      });
      type ListResult = Awaited<
        ReturnType<ReturnType<typeof useAppStore.getState>["listAccessGrants"]>
      >;
      let resolveNext!: (result: ListResult) => void;
      const listAccessGrants = vi
        .fn()
        .mockResolvedValueOnce({
          accessGrants: [grant],
          nextPageToken: "old-token",
        })
        .mockImplementationOnce(
          () =>
            new Promise<ListResult>((resolve) => {
              resolveNext = resolve;
            })
        );
      useAppStore.setState({ listAccessGrants });
      const view = render(<ProjectAccessGrantsPage projectId="p1" />);
      const trigger = await screen.findByRole("button", {
        name: "common.more",
      });
      const table = screen.getByRole("table");

      if (changed === "search") {
        fireEvent.change(
          screen.getByPlaceholderText("issue.advanced-search.filter"),
          { target: { value: "other query" } }
        );
      } else if (changed === "status") {
        const input = screen.getByPlaceholderText(
          "issue.advanced-search.filter"
        );
        fireEvent.change(input, { target: { value: "status:" } });
        fireEvent.click(screen.getByText("common.pending"));
      } else if (changed === "sort") {
        fireEvent.click(
          screen.getByRole("columnheader", { name: "common.creator" })
        );
      } else if (changed === "page size") {
        fireEvent.click(screen.getByRole("combobox"));
        const option = await screen.findByRole("option", {
          name: "100",
        });
        await act(async () => option.focus());
        fireEvent.keyDown(option, { key: "Enter" });
        fireEvent.keyUp(option, { key: "Enter" });
      } else {
        const project = create(ProjectSchema, {
          name: "projects/p2",
          title: "Other project",
        });
        await act(async () =>
          useAppStore.setState((state) => ({
            projectsByName: {
              ...state.projectsByName,
              [project.name]: project,
            },
          }))
        );
        view.rerender(<ProjectAccessGrantsPage projectId="p2" />);
      }

      await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(2));
      const request = listAccessGrants.mock.lastCall?.[0];
      expect(request.pageToken).toBeUndefined();
      if (changed === "search")
        expect(request.filter.statement).toBe("other query");
      if (changed === "status")
        expect(request.filter.status).toEqual(["PENDING"]);
      if (changed === "sort") expect(request.orderBy).toBe("creator desc");
      if (changed === "page size") expect(request.pageSize).toBe(100);
      if (changed === "project") expect(request.parent).toBe("projects/p2");
      expect(table).not.toBeInTheDocument();
      expect(trigger).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "common.more" })
      ).not.toBeInTheDocument();
      expect(await screen.findByText("common.loading")).toBeVisible();
      await act(async () =>
        resolveNext({ accessGrants: [], nextPageToken: "" })
      );
      const filtered = changed === "search" || changed === "status";
      expect(await screen.findByText(filtered ? "list.no-matches" : "sql-editor.no-access-grants")).toBeVisible();
      if (filtered) expect(screen.getByText("common.clear-filters")).toBeVisible();
    }
  );

  test("refreshes the current query when an earlier query's action completes", async () => {
    const grant = create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT id FROM orders",
    });
    let resolveWrite!: (value: typeof grant) => void;
    const revokeAccessGrant = vi.fn(
      () =>
        new Promise<typeof grant>((resolve) => {
          resolveWrite = resolve;
        })
    );
    const listAccessGrants = vi
      .fn()
      .mockResolvedValueOnce({ accessGrants: [grant], nextPageToken: "" })
      .mockResolvedValue({ accessGrants: [], nextPageToken: "" });
    useAppStore.setState({ listAccessGrants, revokeAccessGrant });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    const trigger = await screen.findByRole("button", { name: "common.more" });
    await act(async () => trigger.focus());
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    const item = await screen.findByRole("menuitem", {
      name: "sql-editor.revoke-access",
    });
    await waitFor(() => expect(item).toHaveFocus());
    fireEvent.keyDown(item, { key: "Enter" });
    fireEvent.keyUp(item, { key: "Enter" });
    const popup = await screen.findByRole("dialog", {
      name: "sql-editor.revoke-access",
    });
    fireEvent.click(
      within(popup).getByRole("button", { name: "sql-editor.revoke-access" })
    );
    await waitFor(() => expect(revokeAccessGrant).toHaveBeenCalledTimes(1));
    fireEvent.change(
      screen.getByPlaceholderText("issue.advanced-search.filter"),
      { target: { value: "other query" } }
    );
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(2));
    expect(listAccessGrants.mock.lastCall?.[0].filter.statement).toBe(
      "other query"
    );
    await act(async () =>
      resolveWrite({ ...grant, status: AccessGrant_Status.REVOKED })
    );
    await waitFor(() => expect(listAccessGrants).toHaveBeenCalledTimes(3));
    expect(listAccessGrants.mock.lastCall?.[0].filter.statement).toBe(
      "other query"
    );
  });

  test("shows loading rather than an empty state before the initial response", async () => {
    let resolveList!: (result: {
      accessGrants: [];
      nextPageToken: string;
    }) => void;
    useAppStore.setState({
      listAccessGrants: () =>
        new Promise((resolve) => {
          resolveList = resolve;
        }),
    });
    render(<ProjectAccessGrantsPage projectId="p1" />);
    expect(await screen.findByText("common.loading")).toBeVisible();
    expect(screen.queryByText("sql-editor.no-access-grants")).not.toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    await act(async () => resolveList({ accessGrants: [], nextPageToken: "" }));
    expect(await screen.findByText("sql-editor.no-access-grants")).toBeVisible();
  });
});

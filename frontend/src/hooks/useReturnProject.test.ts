import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { storageKeyRecentProjects } from "@/utils/storage-keys";
import { useReturnProject } from "./useReturnProject";

const app = vi.hoisted(() => ({
  isSaaSMode: () => true,
  currentUser: { workspace: "workspaces/one", email: "dev@example.com" },
  serverInfo: { defaultProject: "projects/default" },
  projectsByName: {} as Record<string, { name: string; state: number }>,
  searchProjects: vi.fn(),
}));
vi.mock("@/api", () => ({
  projectServiceClientConnect: { searchProjects: app.searchProjects },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (select: (state: typeof app) => unknown) => select(app),
    { getState: () => app }
  ),
}));

beforeEach(() => {
  localStorage.clear();
  app.currentUser.workspace = "workspaces/one";
  app.projectsByName = {};
  app.searchProjects.mockReset().mockImplementation(async () => ({
    projects: Object.values(app.projectsByName),
  }));
});

test("retains the visited project in this tab but not across workspaces", async () => {
  const name = "projects/orders";
  app.projectsByName[name] = { name, state: State.ACTIVE };
  const view = renderHook(({ id }: { id?: string }) => useReturnProject(id), {
    initialProps: { id: "orders" } as { id?: string },
  });
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/another"])
  );
  act(() => view.result.current.onProjectVisit(name));
  view.rerender({});
  await waitFor(() => expect(view.result.current.pending).toBe(false));
  expect(view.result.current.projectId).toBe("orders");
  app.currentUser.workspace = "workspaces/two";
  view.rerender({});
  expect(view.result.current.projectId).toBeUndefined();
});

test("resumes the next accessible project after missing and archived entries", async () => {
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/missing", "projects/old", "projects/checkout"])
  );
  app.projectsByName["projects/old"] = {
    name: "projects/old",
    state: State.DELETED,
  };
  app.projectsByName["projects/checkout"] = {
    name: "projects/checkout",
    state: State.ACTIVE,
  };
  const view = renderHook(() => useReturnProject(undefined, true));
  await waitFor(() => expect(view.result.current.projectId).toBe("checkout"));
  expect(view.result.current.pending).toBe(false);
  expect(app.searchProjects).toHaveBeenCalledTimes(1);
});

test("unavailable projects fall back to the chooser without retry loops", async () => {
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/default", "projects/lost"])
  );
  const view = renderHook(() => useReturnProject(undefined, true));
  await waitFor(() => expect(view.result.current.pending).toBe(false));
  expect(view.result.current.projectId).toBeUndefined();
  expect(app.searchProjects).toHaveBeenCalledTimes(1);
});

test("a direct workspace visit has no project logo destination even with valid history", () => {
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/orders"])
  );
  const view = renderHook(() => useReturnProject());
  expect(view.result.current.projectId).toBeUndefined();
  expect(app.searchProjects).not.toHaveBeenCalled();
});

test("revoked cached origin does not silently switch to a different recent project", async () => {
  const name = "projects/orders";
  app.projectsByName[name] = { name, state: State.ACTIVE };
  app.searchProjects.mockResolvedValue({
    projects: [{ name: "projects/other", state: State.ACTIVE }],
  });
  const view = renderHook(() => useReturnProject());
  act(() => view.result.current.onProjectVisit(name));
  await waitFor(() => expect(view.result.current.pending).toBe(false));
  expect(view.result.current.projectId).toBeUndefined();
  expect(app.searchProjects).toHaveBeenCalledOnce();
});

test("only verifies the visited ID when recent projects share a title", async () => {
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/one", "projects/two"])
  );
  app.searchProjects.mockResolvedValue({
    projects: ["projects/one", "projects/two"].map((name) => ({
      name,
      state: State.ACTIVE,
      title: "Orders",
    })),
  });
  const view = renderHook(() => useReturnProject());
  act(() => view.result.current.onProjectVisit("projects/two"));
  await waitFor(() => expect(view.result.current.projectId).toBe("two"));
  expect(view.result.current.projectTitle).toBe("Orders");
  expect(app.searchProjects.mock.calls[0][0]).toMatchObject({
    pageSize: 1,
    filter: expect.stringContaining("two"),
  });
});

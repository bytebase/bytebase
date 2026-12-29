import { renderHook, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { storageKeyRecentProjects } from "@/utils/storage-keys";
import { useReturnProject } from "./useReturnProject";

const app = vi.hoisted(() => ({
  isSaaSMode: () => true,
  currentUser: { workspace: "workspaces/one", email: "dev@example.com" },
  serverInfo: { defaultProject: "projects/default" },
  projectsByName: {} as Record<string, { name: string; state: number }>,
  getOrFetchProjectByName: vi.fn(),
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
  app.getOrFetchProjectByName.mockReset().mockResolvedValue(undefined);
});

test("retains the visited project in this tab but not across workspaces", () => {
  const name = "projects/orders";
  app.projectsByName[name] = { name, state: State.ACTIVE };
  const view = renderHook(({ id }: { id?: string }) => useReturnProject(id), {
    initialProps: { id: "orders" } as { id?: string },
  });
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/another"])
  );
  view.rerender({});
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
  const view = renderHook(() => useReturnProject());
  await waitFor(() => expect(view.result.current.projectId).toBe("checkout"));
  expect(view.result.current.pending).toBe(false);
  expect(app.getOrFetchProjectByName).toHaveBeenCalledTimes(1);
});

test("unavailable projects fall back to the chooser without retry loops", async () => {
  localStorage.setItem(
    storageKeyRecentProjects(app.currentUser.workspace, app.currentUser.email),
    JSON.stringify(["projects/default", "projects/lost"])
  );
  const view = renderHook(() => useReturnProject());
  await waitFor(() => expect(view.result.current.pending).toBe(false));
  expect(view.result.current.projectId).toBeUndefined();
  expect(app.getOrFetchProjectByName).toHaveBeenCalledExactlyOnceWith(
    "projects/lost",
    true
  );
});

import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeAll, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { Task_Status, Task_Type, TaskSchema } from "@/types/proto-es/v1/rollout_service_pb";
import { IssueDetailTaskRolloutActionPanel } from "./IssueDetailTaskRolloutActionPanel";

const mocks = vi.hoisted(() => ({ batchSkipTasks: vi.fn(), onOpenChange: vi.fn(), page: undefined as unknown }));
vi.mock("@/api", () => ({ rolloutServiceClientConnect: { batchSkipTasks: mocks.batchSkipTasks } }));
vi.mock("@/api/taskRun", () => ({ listAllTaskRuns: vi.fn() }));
vi.mock("@/hooks/useAppState", () => { const user = { name: "users/owner@example.com" }; return { useCurrentUser: () => user }; });
vi.mock("@/hooks/useProjectByName", () => { const project = { name: "projects/p" }; return { useProjectByName: () => project }; });
vi.mock("@/components/DatabaseTargetDisplay", () => ({ DatabaseTargetDisplay: () => null }));
vi.mock("@/components/TaskStatusIcon", () => ({ TaskStatusIcon: () => null }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = { projectsByName: {}, getEnvironmentByName: () => ({ name: "environments/test", title: "Test" }) };
  return { useAppStore: Object.assign((selector: (s: unknown) => unknown) => selector(state), { getState: () => state }) };
});
vi.mock("../utils/rollout", () => ({
  canRolloutTasks: () => true, preloadRolloutPermissionContext: async () => {},
  RUNNABLE_TASK_STATUSES: [Task_Status.NOT_STARTED], CANCELABLE_TASK_STATUSES: [],
}));
vi.mock("../context/IssueDetailContext", () => ({ useIssueDetailContext: () => mocks.page }));
beforeAll(async () => { await i18n.changeLanguage("en-US"); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

test("refreshes issue state without replaying a successful task action", async () => {
  mocks.batchSkipTasks.mockResolvedValue({});
  const refresh = vi.fn().mockRejectedValueOnce(new Error("refresh failed")).mockResolvedValue(undefined);
  const task = create(TaskSchema, { name: "projects/p/plans/1/rollout/stages/test/tasks/1", status: Task_Status.NOT_STARTED, type: Task_Type.DATABASE_MIGRATE });
  mocks.page = { projectId: "p", issue: { type: 1 }, rollout: { name: "projects/p/plans/1/rollout", stages: [{ tasks: [task] }] }, plan: { specs: [] }, taskRuns: [] };
  render(<IssueDetailTaskRolloutActionPanel action="SKIP" open onConfirm={refresh} onOpenChange={mocks.onOpenChange} target={{ type: "tasks", tasks: [task] }} />);

  const skip = screen.getByRole("button", { name: "Skip" });
  await waitFor(() => expect(skip).toBeEnabled());
  fireEvent.click(skip);
  const recover = await screen.findByRole("button", { name: "Refresh" });
  expect(screen.queryByRole("button", { name: "Skip" })).toBeNull();
  fireEvent.click(recover);

  await waitFor(() => expect(mocks.onOpenChange).toHaveBeenCalledWith(false));
  expect(refresh).toHaveBeenCalledTimes(2);
  expect(mocks.batchSkipTasks).toHaveBeenCalledOnce();
});

test("blocks duplicate submission and all dismissal paths while the issue task request is pending", async () => {
  let resolve!: () => void;
  mocks.batchSkipTasks.mockImplementation(() => new Promise<void>((done) => { resolve = done; }));
  const task = create(TaskSchema, { name: "projects/p/plans/1/rollout/stages/test/tasks/1", status: Task_Status.NOT_STARTED, type: Task_Type.DATABASE_MIGRATE });
  mocks.page = { projectId: "p", issue: { type: 1 }, rollout: { name: "projects/p/plans/1/rollout", stages: [{ tasks: [task] }] }, plan: { specs: [] }, taskRuns: [] };
  render(<IssueDetailTaskRolloutActionPanel action="SKIP" open onOpenChange={mocks.onOpenChange} target={{ type: "tasks", tasks: [task] }} />);
  const submit = () => screen.getByRole("button", { name: "Skip" });
  await waitFor(() => expect(submit()).toHaveProperty("disabled", false));
  fireEvent.click(submit());
  fireEvent.click(submit());
  await waitFor(() => expect(mocks.batchSkipTasks).toHaveBeenCalledOnce());
  expect(submit()).toHaveProperty("disabled", true);
  expect(screen.getByText("Close").closest("button")).toHaveProperty("disabled", true);
  fireEvent.click(screen.getByLabelText("Close"));
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
  expect(mocks.onOpenChange).not.toHaveBeenCalled();
  await act(async () => resolve());
  await waitFor(() => expect(mocks.onOpenChange).toHaveBeenCalledWith(false));
});

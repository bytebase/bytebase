import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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

test("frames aggregate execution errors without changing the native decision footer", async () => {
  mocks.page = { projectId: "p", issue: { type: 1 }, rollout: { name: "projects/p/rollouts/1", stages: [] }, plan: { specs: [] } };
  render(<IssueDetailTaskRolloutActionPanel action="SKIP" open onOpenChange={mocks.onOpenChange} target={{ type: "tasks", tasks: [] }} />);
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent("Task execution errors");
  expect(alert.querySelector("li")).toHaveTextContent("No data");
  expect(alert).toHaveClass("px-4", "py-3", "text-sm", "leading-5");
  expect(alert.querySelectorAll("svg")).toHaveLength(1);
  const submit = screen.getByRole("button", { name: "Skip" });
  expect(submit).toBeDisabled();
  expect(submit.closest('[data-slot="alert-footer"]')).toBeNull();
});

test("blocks duplicate submission and all dismissal paths while the issue task request is pending", async () => {
  let resolve!: () => void;
  mocks.batchSkipTasks.mockImplementation(() => new Promise<void>((done) => { resolve = done; }));
  const task = create(TaskSchema, { name: "projects/p/rollouts/1/stages/1/tasks/1", status: Task_Status.NOT_STARTED, type: Task_Type.DATABASE_MIGRATE });
  mocks.page = { projectId: "p", issue: { type: 1 }, rollout: { name: "projects/p/rollouts/1", stages: [{ tasks: [task] }] }, plan: { specs: [] } };
  render(<IssueDetailTaskRolloutActionPanel action="SKIP" open onOpenChange={mocks.onOpenChange} target={{ type: "tasks", tasks: [task] }} />);
  const submit = await screen.findByRole("button", { name: "Skip" });
  await waitFor(() => expect(submit).toHaveProperty("disabled", false));
  fireEvent.click(submit);
  fireEvent.click(submit);
  expect(mocks.batchSkipTasks).toHaveBeenCalledOnce();
  expect(submit).toHaveProperty("disabled", true);
  expect(screen.getByText("Close").closest("button")).toHaveProperty("disabled", true);
  fireEvent.click(screen.getByLabelText("Close"));
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
  expect(mocks.onOpenChange).not.toHaveBeenCalled();
  resolve();
  await waitFor(() => expect(mocks.onOpenChange).toHaveBeenCalledWith(false));
});

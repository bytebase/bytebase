import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { useState } from "react";
import i18n from "@/lib/i18n";
import {
  type Task,
  Task_Status,
  TaskRun_Status,
  TaskRunSchema,
  TaskSchema,
} from "@/types/proto-es/v1/rollout_service_pb";
import { TaskRolloutRecoveryProvider } from "../../utils/taskRolloutActionPanel";
import { PlanDetailTaskRolloutActionPanel } from "./PlanDetailTaskRolloutActionPanel";

const mocks = vi.hoisted(() => ({
  batchRunTasks: vi.fn(),
  batchSkipTasks: vi.fn(),
  batchCancelTaskRuns: vi.fn(),
  getRollout: vi.fn(),
  listAllTaskRuns: vi.fn(),
  onOpenChange: vi.fn(),
  page: undefined as unknown,
}));

vi.mock("@/api", () => ({
  rolloutServiceClientConnect: {
    batchSkipTasks: mocks.batchSkipTasks,
    batchRunTasks: mocks.batchRunTasks,
    batchCancelTaskRuns: mocks.batchCancelTaskRuns,
    getRollout: mocks.getRollout,
  },
}));
vi.mock("@/api/taskRun", () => ({ listAllTaskRuns: mocks.listAllTaskRuns }));
vi.mock("@/hooks/useAppState", () => {
  const user = { name: "users/owner@example.com" };
  return { useCurrentUser: () => user };
});
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  // One stable state: fresh objects per call would re-run the panel's
  // permission check on every render.
  const project = { name: "projects/p" };
  const STATE = {
    projectsByName: {},
    environmentList: [],
    getProjectByName: () => project,
    getEnvironmentByName: (name: string) => ({ name, title: "Staging" }),
    notify: vi.fn(),
  };
  const state = () => STATE;
  const useAppStore = (selector?: (s: unknown) => unknown) =>
    selector ? selector(state()) : state();
  useAppStore.getState = state;
  return { useAppStore };
});
vi.mock("../../issue-detail/utils/rollout", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../issue-detail/utils/rollout")>()),
  canRolloutTasks: () => true,
  preloadRolloutPermissionContext: async () => {},
}));
vi.mock("../shell/PlanDetailContext", () => ({
  usePlanDetailContext: () => mocks.page,
}));
vi.mock("./PlanTargetDisplay", () => ({
  PlanTargetDisplay: ({ target }: { target: string }) => (
    <span data-testid="target">{target.split("/").at(-1)}</span>
  ),
}));

const STAGE = "projects/p/plans/1/rollout/stages/staging";
const releaseTask = (id: string, status: Task_Status) =>
  create(TaskSchema, {
    name: `${STAGE}/tasks/${id}`,
    status,
    target: `instances/i/databases/${id}`,
    payload: {
      case: "databaseUpdate",
      value: { source: { case: "release", value: "projects/p/releases/r1" } },
    },
  });
const sheetTask = (id: string, status: Task_Status) =>
  create(TaskSchema, {
    name: `${STAGE}/tasks/${id}`,
    status,
    target: `instances/i/databases/${id}`,
    payload: {
      case: "databaseUpdate",
      value: { source: { case: "sheet", value: "projects/p/sheets/abc" } },
    },
  });
const failedRun = (detail: string) =>
  create(TaskRunSchema, { status: TaskRun_Status.FAILED, detail });

const renderPanel = (
  tasks: Task[],
  runs: Record<string, string> = {},
  action: "RUN" | "SKIP" | "CANCEL" = "SKIP",
  onConfirm?: () => Promise<void>,
  taskRuns = [] as ReturnType<typeof failedRun>[]
) => {
  mocks.page = {
    projectId: "p",
    plan: { name: "projects/p/plans/1", specs: [] },
    rollout: {
      name: "projects/p/plans/1/rollout",
      stages: [{ name: STAGE, environment: "environments/staging", tasks }],
    },
    taskRunsByTaskName: new Map(
      Object.entries(runs).map(([id, detail]) => [`${STAGE}/tasks/${id}`, [failedRun(detail)]])
    ),
    taskRuns,
  };
  return render(
    <PlanDetailTaskRolloutActionPanel
      action={action}
      open
      onConfirm={onConfirm}
      onOpenChange={mocks.onOpenChange}
      target={{ type: "tasks", tasks }}
    />
  );
};
const confirmButton = () => screen.getByRole("button", { name: "Skip" });
const taskLine = (id: string) =>
  screen.getAllByTestId("rollout-action-task").find((line) =>
    within(line).queryByText(id)
  )!;

beforeAll(async () => {
  await i18n.changeLanguage("en-US");
});

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

describe("Task action recovery", () => {
  test("retains read recovery when a different launcher reopens the action", async () => {
    const first = sheetTask("db1", Task_Status.NOT_STARTED);
    const second = sheetTask("db2", Task_Status.NOT_STARTED);
    mocks.page = {
      plan: { specs: [] },
      projectId: "p",
      rollout: { name: "projects/p/plans/1/rollout", stages: [{ tasks: [first, second] }] },
      taskRuns: [],
      taskRunsByTaskName: new Map(),
    };
    mocks.batchRunTasks.mockResolvedValue({});
    const refresh = vi.fn().mockRejectedValueOnce(new Error("refresh failed")).mockResolvedValue(undefined);
    function Launchers() {
      const [launcher, setLauncher] = useState<"row" | "other" | "bulk">();
      return <>
        <button type="button" onClick={() => setLauncher("row")}>Row action</button>
        <button type="button" onClick={() => setLauncher("other")}>Other row action</button>
        <button type="button" onClick={() => setLauncher("bulk")}>Bulk action</button>
        {launcher && <PlanDetailTaskRolloutActionPanel
          key={launcher}
          action="RUN"
          open
          onConfirm={refresh}
          onOpenChange={(open) => !open && setLauncher(undefined)}
          target={{ type: "tasks", tasks: launcher === "row" ? [first] : launcher === "other" ? [second] : [first, second] }}
        />}
      </>;
    }
    render(<TaskRolloutRecoveryProvider><Launchers /></TaskRolloutRecoveryProvider>);

    fireEvent.click(screen.getByRole("button", { name: "Row action" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Run" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    await screen.findByRole("button", { name: "Refresh" });
    fireEvent.click(screen.getByText("Close").closest("button")!);
    expect(screen.queryByRole("dialog")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Other row action" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Run" })).toBeEnabled());
    fireEvent.click(screen.getByText("Close").closest("button")!);

    fireEvent.click(screen.getByRole("button", { name: "Bulk action" }));
    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(mocks.batchRunTasks).toHaveBeenCalledOnce();
  });

  test.each([
    ["RUN", "Run", Task_Status.NOT_STARTED, mocks.batchRunTasks],
    ["SKIP", "Skip", Task_Status.FAILED, mocks.batchSkipTasks],
    ["CANCEL", "Cancel", Task_Status.RUNNING, mocks.batchCancelTaskRuns],
  ] as const)("retries only the refresh after a successful %s", async (action, label, status, mutation) => {
    const task = sheetTask("db1", status);
    mocks.listAllTaskRuns.mockResolvedValue([
      create(TaskRunSchema, { name: `${task.name}/taskRuns/11`, status: TaskRun_Status.RUNNING }),
    ]);
    mutation.mockResolvedValue({});
    const refresh = vi.fn().mockRejectedValueOnce(new Error("refresh failed")).mockResolvedValue(undefined);
    renderPanel([task], {}, action, refresh);

    await waitFor(() => expect(screen.getByRole("button", { name: label })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: label }));

    const refreshButton = await screen.findByRole("button", { name: "Refresh" });
    expect(screen.queryByRole("button", { name: label })).toBeNull();
    expect(mocks.onOpenChange).not.toHaveBeenCalled();
    fireEvent.click(refreshButton);
    await waitFor(() => expect(mocks.onOpenChange).toHaveBeenCalledWith(false));
    expect(refresh).toHaveBeenCalledTimes(2);
    expect(mutation).toHaveBeenCalledOnce();
  });

  test("verifies a rejected run using run IDs and retries only unchanged tasks", async () => {
    const first = sheetTask("db1", Task_Status.NOT_STARTED);
    const second = sheetTask("db2", Task_Status.FAILED);
    const oldRun = create(TaskRunSchema, { name: `${second.name}/taskRuns/11`, status: TaskRun_Status.FAILED });
    const newRun = create(TaskRunSchema, { name: `${first.name}/taskRuns/12`, status: TaskRun_Status.FAILED });
    mocks.batchRunTasks.mockRejectedValueOnce(new Error("response lost")).mockResolvedValue({});
    mocks.getRollout.mockResolvedValue({
      name: "projects/p/plans/1/rollout",
      stages: [{ name: STAGE, tasks: [{ ...first, status: Task_Status.FAILED }, second] }],
    });
    mocks.listAllTaskRuns.mockRejectedValueOnce(new Error("read denied")).mockResolvedValue([oldRun, newRun]);
    renderPanel([first, second], {}, "RUN", undefined, [oldRun]);

    await waitFor(() => expect(screen.getByRole("button", { name: "Run" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    const checkStatus = await screen.findByRole("button", { name: i18n.t("task.check-status") });
    fireEvent.click(checkStatus);
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t("task.check-status") })).toBeEnabled());
    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
    expect(mocks.batchRunTasks).toHaveBeenCalledOnce();

    fireEvent.click(screen.getByRole("button", { name: i18n.t("task.check-status") }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Run" })).toBeEnabled());
    expect(taskLine("db1")).toBeUndefined();
    expect(taskLine("db2")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Run" }));

    await waitFor(() => expect(mocks.batchRunTasks).toHaveBeenCalledTimes(2));
    expect(mocks.batchRunTasks.mock.calls[1][0].tasks).toEqual([second.name]);
  });

  test("does not retry a run that appears after the first status check", async () => {
    const task = sheetTask("db1", Task_Status.FAILED);
    const lateRun = create(TaskRunSchema, { name: `${task.name}/taskRuns/1`, status: TaskRun_Status.FAILED });
    mocks.batchRunTasks.mockRejectedValueOnce(new Error("response lost"));
    mocks.getRollout.mockResolvedValue({ name: "projects/p/plans/1/rollout", stages: [{ tasks: [task] }] });
    mocks.listAllTaskRuns.mockResolvedValueOnce([]).mockResolvedValue([lateRun]);
    renderPanel([task], {}, "RUN");

    const run = () => screen.getByRole("button", { name: "Run" });
    await waitFor(() => expect(run()).toBeEnabled());
    fireEvent.click(run());
    fireEvent.click(await screen.findByRole("button", { name: i18n.t("task.check-status") }));
    await waitFor(() => expect(run()).toBeEnabled());
    fireEvent.click(run());

    await waitFor(() => expect(mocks.onOpenChange).toHaveBeenCalledWith(false));
    expect(mocks.batchRunTasks).toHaveBeenCalledOnce();
  });

  test("does not replay a successful stage when a later skip request fails", async () => {
    const first = sheetTask("db1", Task_Status.NOT_STARTED);
    const second = { ...sheetTask("db2", Task_Status.NOT_STARTED), name: "projects/p/plans/1/rollout/stages/production/tasks/db2" };
    mocks.batchSkipTasks.mockResolvedValueOnce({}).mockRejectedValueOnce(new Error("response lost")).mockResolvedValue({});
    mocks.getRollout.mockResolvedValue({
      name: "projects/p/plans/1/rollout",
      stages: [{ tasks: [first] }, { tasks: [second] }],
    });
    renderPanel([first, second]);

    await waitFor(() => expect(confirmButton()).toBeEnabled());
    fireEvent.click(confirmButton());
    fireEvent.click(await screen.findByRole("button", { name: i18n.t("task.check-status") }));
    await waitFor(() => expect(confirmButton()).toBeEnabled());
    expect(taskLine("db1")).toBeUndefined();
    expect(taskLine("db2")).toBeDefined();
    fireEvent.click(confirmButton());

    await waitFor(() => expect(mocks.batchSkipTasks).toHaveBeenCalledTimes(3));
    expect(mocks.batchSkipTasks.mock.calls.map(([request]) => request.tasks)).toEqual([[first.name], [second.name], [second.name]]);
  });

  test("never cancels a newer run when verifying cancellation of an exact run ID", async () => {
    const first = sheetTask("db1", Task_Status.RUNNING);
    const second = sheetTask("db2", Task_Status.PENDING);
    const canceledRun = create(TaskRunSchema, { name: `${first.name}/taskRuns/1`, status: TaskRun_Status.CANCELED });
    const liveRun = create(TaskRunSchema, { name: `${second.name}/taskRuns/2`, status: TaskRun_Status.PENDING });
    const replacementRun = create(TaskRunSchema, { name: `${first.name}/taskRuns/3`, status: TaskRun_Status.RUNNING });
    mocks.listAllTaskRuns.mockResolvedValueOnce([{ ...canceledRun, status: TaskRun_Status.RUNNING }, liveRun]).mockResolvedValue([canceledRun, liveRun, replacementRun]);
    mocks.getRollout.mockResolvedValue({ name: "projects/p/plans/1/rollout", stages: [{ tasks: [first, second] }] });
    mocks.batchCancelTaskRuns.mockRejectedValueOnce(new Error("response lost")).mockResolvedValue({});
    renderPanel([first, second], {}, "CANCEL");

    const cancel = () => screen.getByRole("button", { name: "Cancel" });
    await waitFor(() => expect(cancel()).toBeEnabled());
    fireEvent.click(cancel());
    fireEvent.click(await screen.findByRole("button", { name: i18n.t("task.check-status") }));
    await waitFor(() => expect(cancel()).toBeEnabled());
    fireEvent.click(cancel());

    await waitFor(() => expect(mocks.batchCancelTaskRuns).toHaveBeenCalledTimes(2));
    expect(mocks.batchCancelTaskRuns.mock.calls.map(([request]) => request.taskRuns)).toEqual([[canceledRun.name, liveRun.name], [liveRun.name]]);
  });
});

describe("Skip dialog", () => {
  test.each([
    ["release", releaseTask],
    ["UIOps", sheetTask],
  ])("each %s task line ends with its status chip, and a failed task carries its error's first line", async (_, makeTask) => {
    renderPanel(
      [makeTask("db1", Task_Status.FAILED), makeTask("db2", Task_Status.NOT_STARTED)],
      {
        db1: "failed to execute release file 2026/202610051530_orders.sql (version 202610051530): ERROR: relation \"orders\" already exists\nDETAIL: x",
      }
    );
    await waitFor(() => expect(taskLine("db1")).toBeDefined());
    expect(within(taskLine("db1")).getByTestId("task-status-chip").textContent).toBe("Failed");
    expect(within(taskLine("db2")).getByTestId("task-status-chip").textContent).toBe("Not started");
    const error = within(taskLine("db1")).getByTestId("task-error-line");
    expect(error.textContent).toContain('ERROR: relation "orders" already exists');
    expect(error.textContent).not.toContain("DETAIL");
    expect(within(taskLine("db2")).queryByTestId("task-error-line")).toBeNull();
  });

  test.each([
    ["one release task", [releaseTask("db1", Task_Status.FAILED)]],
    ["several release tasks", [releaseTask("db1", Task_Status.FAILED), releaseTask("db2", Task_Status.NOT_STARTED)]],
  ])("the reason is shown and required for %s", async (_, tasks) => {
    mocks.batchSkipTasks.mockResolvedValue({});
    renderPanel(tasks);
    const reason = await screen.findByRole("textbox");
    await waitFor(() => expect(confirmButton()).toHaveProperty("disabled", true));
    // The reason's error sits with the field, not only on the disabled button.
    expect(within(screen.getByTestId("skip-reason-field")).getByText("Enter why the task is skipped.")).toBeDefined();
    fireEvent.change(reason, { target: { value: "fixed in git" } });
    await waitFor(() => expect(confirmButton()).toHaveProperty("disabled", false));
    fireEvent.click(confirmButton());
    await waitFor(() => expect(mocks.batchSkipTasks).toHaveBeenCalled());
    expect(mocks.batchSkipTasks.mock.calls[0][0]).toMatchObject({
      reason: "fixed in git",
      tasks: tasks.map((task) => task.name),
    });
  });

  test("a UIOps task without an issue shows the reason field but does not require it", async () => {
    renderPanel([sheetTask("db1", Task_Status.FAILED)]);
    expect(await screen.findByRole("textbox")).toBeDefined();
    await waitFor(() => expect(confirmButton()).toHaveProperty("disabled", false));
  });

  test("submits once and prevents footer dismissal while the request is pending", async () => {
    let resolve!: () => void;
    mocks.batchSkipTasks.mockImplementation(() => new Promise<void>((done) => { resolve = done; }));
    renderPanel([sheetTask("db1", Task_Status.FAILED)]);
    await waitFor(() => expect(confirmButton()).toHaveProperty("disabled", false));
    fireEvent.click(confirmButton());
    fireEvent.click(confirmButton());
    await waitFor(() => expect(mocks.batchSkipTasks).toHaveBeenCalledOnce());
    expect(confirmButton()).toHaveProperty("disabled", true);
    expect(screen.getByText("Close").closest("button")).toHaveProperty("disabled", true);
    await act(async () => resolve());
    await waitFor(() => expect(confirmButton()).toHaveProperty("disabled", false));
  });
});

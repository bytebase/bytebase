import { Code, ConnectError, createClient, createRouterTransport } from "@connectrpc/connect";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { errorNotificationInterceptor } from "@/api/middlewares/errorNotificationMiddleware";
import {
  RolloutService,
  type Stage,
  type Task,
  Task_Status,
} from "@/types/proto-es/v1/rollout_service_pb";
import type { PlanDetailPageState } from "../../shell/hooks/types";
import { PlanDetailProvider } from "../../shell/PlanDetailContext";
import { DeployStageContentView } from "./DeployStageContentView";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

// Stub the task list so the test can read exactly which tasks survive the
// stage's filter, without pulling in DeployTaskItem (Monaco, task actions…).
vi.mock("./DeployTaskList", () => ({
  DeployTaskList: ({ stage }: { stage: Stage }) => (
    <div>
      {stage.tasks.map((task) => (
        <span data-testid="visible-task" key={task.name}>
          {task.name}
        </span>
      ))}
    </div>
  ),
}));

// Stub the filter UI down to a single control that selects the RUNNING filter.
vi.mock("./DeployTaskFilter", () => ({
  DeployTaskFilter: ({
    onChange,
  }: {
    onChange: (statuses: Task_Status[]) => void;
  }) => (
    <button
      data-testid="select-running"
      onClick={() => onChange([Task_Status.RUNNING])}
      type="button"
    >
      running-filter
    </button>
  ),
}));

vi.mock("./DeployStageRollbackSection", () => ({
  DeployStageRollbackSection: () => null,
}));
const mocks = vi.hoisted(() => ({ createRollout: vi.fn(), refreshState: vi.fn(async () => {}), notify: vi.fn() }));
vi.mock("@/api", () => ({ rolloutServiceClientConnect: { createRollout: mocks.createRollout } }));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));

const makeStage = (
  name: string,
  tasks: Array<{ name: string; status: Task_Status }>
): Stage =>
  ({
    name,
    environment: `environments/${name.split("/").pop()}`,
    tasks: tasks as unknown as Task[],
  }) as unknown as Stage;

const page = {
  currentUser: {},
  project: { name: "projects/p1" },
  issue: undefined,
  plan: { name: "projects/p1/plans/1" },
  refreshState: mocks.refreshState,
} as unknown as PlanDetailPageState;

const visibleTaskNames = () =>
  screen.queryAllByTestId("visible-task").map((node) => node.textContent);

beforeEach(() => {
  mocks.notify.mockClear();
  mocks.createRollout.mockReset();
  mocks.refreshState.mockReset().mockResolvedValue(undefined);
});

describe("DeployStageContentView filter scoping", () => {
  test("the dialog owns a failed creation without silencing other callers", async () => {
    const createRollout = vi.fn()
      .mockRejectedValueOnce(new ConnectError("Unavailable", Code.Unavailable))
      .mockRejectedValueOnce(new ConnectError("Unavailable", Code.Unavailable))
      .mockResolvedValue({});
    const client = createClient(RolloutService, createRouterTransport(
      (router) => router.service(RolloutService, { createRollout }),
      { transport: { interceptors: [errorNotificationInterceptor] } }
    ));
    await expect(client.createRollout({})).rejects.toThrow("Unavailable");
    expect(mocks.notify).toHaveBeenCalledOnce();
    mocks.notify.mockClear();
    mocks.createRollout.mockImplementation(client.createRollout);
    render(<PlanDetailProvider value={page}><DeployStageContentView stage={makeStage("projects/p1/rollouts/r1/stages/test", [])} /></PlanDetailProvider>);
    const submit = () => fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    submit();
    submit();
    expect(await screen.findByRole("alert")).toHaveTextContent("Unavailable");
    expect(mocks.notify).not.toHaveBeenCalled();
    submit();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(mocks.notify).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ style: "SUCCESS" }));
  });

  test("after acknowledged creation a failed refresh can only retry the read", async () => {
    mocks.createRollout.mockReset().mockResolvedValue({});
    mocks.refreshState.mockReset().mockRejectedValueOnce(new Error("Read failed")).mockResolvedValue(undefined);
    render(<PlanDetailProvider value={page}><DeployStageContentView stage={makeStage("projects/p1/rollouts/r1/stages/test", [])} /></PlanDetailProvider>);
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    await act(async () => { fireEvent.click(screen.getByRole("button", { name: "common.create" })); });
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Read failed");
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    const retry = screen.getByRole("button", { name: "common.refresh" });
    await act(async () => { fireEvent.click(retry); });
    expect(mocks.createRollout).toHaveBeenCalledOnce();
    expect(mocks.refreshState).toHaveBeenCalledTimes(2);
  });
  test("reviews stage creation in-app and submits only once while pending", async () => {
    let resolve!: () => void;
    mocks.createRollout.mockImplementation(() => new Promise<void>((done) => { resolve = done; }));
    render(<PlanDetailProvider value={page}><DeployStageContentView stage={makeStage("projects/p1/rollouts/r1/stages/test", [])} /></PlanDetailProvider>);
    fireEvent.click(screen.getByRole("button", { name: "common.create" }));
    expect(screen.getByRole("dialog")).toBeDefined();
    expect(mocks.createRollout).not.toHaveBeenCalled();
    const confirm = screen.getByRole("button", { name: "common.create" });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(mocks.createRollout).toHaveBeenCalledOnce();
    expect(confirm).toHaveProperty("disabled", true);
    await act(async () => { resolve(); });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
  test("each stage instance keeps its own filter (BYT-9762)", () => {
    const testStage = makeStage("projects/p1/rollouts/r1/stages/test", [
      {
        name: "projects/p1/rollouts/r1/stages/test/tasks/t1",
        status: Task_Status.RUNNING,
      },
      {
        name: "projects/p1/rollouts/r1/stages/test/tasks/t2",
        status: Task_Status.DONE,
      },
    ]);
    const prodStage = makeStage("projects/p1/rollouts/r1/stages/prod", [
      {
        name: "projects/p1/rollouts/r1/stages/prod/tasks/p1",
        status: Task_Status.NOT_STARTED,
      },
      {
        name: "projects/p1/rollouts/r1/stages/prod/tasks/p2",
        status: Task_Status.PENDING,
      },
    ]);

    // All stages stay mounted side by side (the active one is visible, the
    // rest are hidden by the parent); each instance owns its stage's filter.
    render(
      <PlanDetailProvider value={page}>
        <DeployStageContentView stage={testStage} />
        <DeployStageContentView active={false} stage={prodStage} />
      </PlanDetailProvider>
    );

    // All four tasks rendered before filtering.
    expect(visibleTaskNames()).toHaveLength(4);

    // Filter the Test stage down to RUNNING tasks. Prod has no RUNNING task —
    // a filter leaking across stages (BYT-9762) would hide its tasks too.
    fireEvent.click(screen.getAllByTestId("select-running")[0]);
    expect(visibleTaskNames()).toEqual([
      "projects/p1/rollouts/r1/stages/test/tasks/t1",
      "projects/p1/rollouts/r1/stages/prod/tasks/p1",
      "projects/p1/rollouts/r1/stages/prod/tasks/p2",
    ]);
  });
});

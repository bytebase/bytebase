import { act } from "react";
import { createRoot } from "react-dom/client";
import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  type Task,
  TaskRun_Status,
  TaskRunLogEntry_Type,
  TaskRunLogEntrySchema,
} from "@/types/proto-es/v1/rollout_service_pb";
import type { Sheet } from "@/types/proto-es/v1/sheet_service_pb";
import { silentContextKey } from "@/api/context-key";
import type { UseTaskRunLogDataResult } from "./useTaskRunLogData";
import {
  useFinishedTaskRunLogEntries,
  useTaskRunLogData,
} from "./useTaskRunLogData";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  fetchRelease: vi.fn(),
  fetchRolloutByName: vi.fn(),
  fetchSheet: vi.fn(),
  getSheetByName: vi.fn(),
  getTaskRunLog: vi.fn(),
  getTaskRun: vi.fn(),
  rolloutsByName: {} as Record<string, unknown>,
}));

vi.mock("@/api", () => ({
  rolloutServiceClientConnect: {
    getTaskRunLog: mocks.getTaskRunLog,
    getTaskRun: mocks.getTaskRun,
  },
}));

vi.mock("@/stores/app", () => {
  const state = () => ({
    fetchRelease: mocks.fetchRelease,
    fetchRolloutByName: mocks.fetchRolloutByName,
    fetchSheet: mocks.fetchSheet,
    getSheetByName: mocks.getSheetByName,
    rolloutsByName: mocks.rolloutsByName,
  });
  const useAppStore = (selector?: (s: unknown) => unknown) =>
    selector ? selector(state()) : state();
  useAppStore.getState = state;
  return { useAppStore };
});

vi.mock("@/utils", () => ({
  extractRolloutNameFromTaskRunName: (name: string) =>
    name.split("/stages/")[0],
  extractTaskNameFromTaskRunName: (name: string) => name.split("/taskRuns/")[0],
  isReleaseBasedTask: (task: Task) =>
    Boolean((task as unknown as { release?: string }).release),
  releaseNameOfTaskV1: (task: Task) =>
    (task as unknown as { release?: string }).release ?? "",
  sheetNameOfTaskV1: (task: Task) =>
    (task as unknown as { sheet: string }).sheet,
}));

const ROLLOUT_NAME = "projects/p/rollouts/r";
const TASK_NAME = `${ROLLOUT_NAME}/stages/s/tasks/t1`;
const SHEET_NAME = "projects/p/sheets/101";

// The real isSheetContentComplete compares content byte length to
// contentSize, so fixtures carry actual encoded content.
const makeSheet = (statement: string, contentSize: number): Sheet =>
  ({
    name: SHEET_NAME,
    content: new TextEncoder().encode(statement),
    contentSize: BigInt(contentSize),
  }) as unknown as Sheet;

const makeRolloutWithTask = () => ({
  stages: [{ tasks: [{ name: TASK_NAME, sheet: SHEET_NAME }] }],
});

const renderHook = (
  taskRunName: string,
  taskRunStatus?: TaskRun_Status,
  live = true
) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  let latest: UseTaskRunLogDataResult | undefined;
  let props = { taskRunName, taskRunStatus, live };
  const Probe = () => {
    latest = useTaskRunLogData(
      props.taskRunName,
      props.taskRunStatus,
      props.live
    );
    return null;
  };
  act(() => {
    root.render(<Probe />);
  });
  return {
    result: () => latest as UseTaskRunLogDataResult,
    rerender: (
      nextTaskRunName: string,
      nextTaskRunStatus?: TaskRun_Status,
      nextLive = true
    ) =>
      act(() => {
        props = {
          taskRunName: nextTaskRunName,
          taskRunStatus: nextTaskRunStatus,
          live: nextLive,
        };
        root.render(<Probe />);
      }),
    flush: async () => {
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
      });
    },
    unmount: () => act(() => root.unmount()),
  };
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.rolloutsByName = {};
  mocks.getTaskRunLog.mockResolvedValue({ entries: [] });
  mocks.getTaskRun.mockResolvedValue(undefined);
  mocks.getSheetByName.mockReturnValue(undefined);
  mocks.fetchSheet.mockResolvedValue(undefined);
  mocks.fetchRolloutByName.mockResolvedValue(makeRolloutWithTask());
});

describe("useTaskRunLogData caching", () => {
  test("resolves the task from the cached rollout without refetching it", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));

    const hook = renderHook(`${TASK_NAME}/taskRuns/cached-rollout`);
    await hook.flush();

    expect(mocks.fetchRolloutByName).not.toHaveBeenCalled();
    expect(hook.result().metadataFetch.status).toBe("success");
    hook.unmount();
  });

  test("falls back to fetching the rollout when the cache misses", async () => {
    const hook = renderHook(`${TASK_NAME}/taskRuns/rollout-miss`);
    await hook.flush();

    expect(mocks.fetchRolloutByName).toHaveBeenCalledWith(ROLLOUT_NAME, true);
    hook.unmount();
  });

  test("reuses a complete cached sheet instead of refetching raw", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));

    const hook = renderHook(`${TASK_NAME}/taskRuns/sheet-cached`);
    await hook.flush();

    expect(mocks.fetchSheet).not.toHaveBeenCalled();
    expect(hook.result().sheetFetch.status).toBe("success");
    expect(hook.result().sheet).toBeDefined();
    hook.unmount();
  });

  test("refetches raw when the cached sheet is a truncated preview", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select", 9999));
    mocks.fetchSheet.mockResolvedValue(makeSheet("select 1 -- full", 16));

    const hook = renderHook(`${TASK_NAME}/taskRuns/sheet-truncated`);
    await hook.flush();

    expect(mocks.fetchSheet).toHaveBeenCalledWith(SHEET_NAME, true);
    expect(hook.result().sheetFetch.status).toBe("success");
    hook.unmount();
  });

  test("serves cached log entries synchronously on remount", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const taskRunName = `${TASK_NAME}/taskRuns/log-cache`;
    const entries = [{ deployId: "a" }, { deployId: "b" }];
    mocks.getTaskRunLog.mockResolvedValue({ entries });

    const first = renderHook(taskRunName);
    await first.flush();
    expect(first.result().entries).toHaveLength(2);
    first.unmount();

    // Remount with the request hanging: cached entries must paint on the very
    // first render, before any effect or request resolves.
    mocks.getTaskRunLog.mockReturnValue(new Promise(() => {}));
    const second = renderHook(taskRunName);
    expect(second.result().entries).toHaveLength(2);
    expect(second.result().logFetch.status).toBe("success");
    second.unmount();
  });

  test("skips the log refetch entirely for a cached terminal run", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const taskRunName = `${TASK_NAME}/taskRuns/terminal`;
    mocks.getTaskRunLog.mockResolvedValue({ entries: [{ deployId: "a" }] });

    const first = renderHook(taskRunName, TaskRun_Status.DONE);
    await first.flush();
    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);
    first.unmount();

    const second = renderHook(taskRunName, TaskRun_Status.DONE);
    await second.flush();
    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);
    expect(second.result().entries).toHaveLength(1);
    expect(second.result().logFetch.status).toBe("success");
    second.unmount();
  });

  test("still revalidates a cached log for a running task", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const taskRunName = `${TASK_NAME}/taskRuns/running`;
    mocks.getTaskRunLog.mockResolvedValue({ entries: [{ deployId: "a" }] });

    const first = renderHook(taskRunName, TaskRun_Status.RUNNING);
    await first.flush();
    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);
    // The log poll runs every 5s while running, so its request must be silent —
    // a transient failure must not spam the global error toast.
    expect(mocks.getTaskRunLog).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ contextValues: expect.anything() })
    );
    first.unmount();

    mocks.getTaskRunLog.mockResolvedValue({
      entries: [{ deployId: "a" }, { deployId: "b" }],
    });
    const second = renderHook(taskRunName, TaskRun_Status.RUNNING);
    // Cached entry paints first…
    expect(second.result().entries).toHaveLength(1);
    await second.flush();
    // …then the revalidation replaces it.
    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(2);
    expect(second.result().entries).toHaveLength(2);
    second.unmount();
  });

  test("does not live-poll the log while the stage is hidden (inactive)", async () => {
    vi.useFakeTimers();
    try {
      mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
      mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
      const taskRunName = `${TASK_NAME}/taskRuns/inactive-poll`;
      mocks.getTaskRunLog.mockResolvedValue({ entries: [{ deployId: "a" }] });

      // Inactive + running: the mount revalidation still fires once…
      const hook = renderHook(taskRunName, TaskRun_Status.RUNNING, false);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);

      // …but the 5s live poll must not run while the card's stage is hidden.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(15000);
      });
      expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);
      hook.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  test("does not overlap live log polls while a fetch is slow", async () => {
    vi.useFakeTimers();
    try {
      mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
      mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
      const taskRunName = `${TASK_NAME}/taskRuns/slow-poll`;
      // Every log fetch stays pending — slower than the 5s poll interval.
      mocks.getTaskRunLog.mockReturnValue(new Promise(() => {}));

      const hook = renderHook(taskRunName, TaskRun_Status.RUNNING, true);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });

      // fetchLog returns its promise, so the live poller awaits it and can't
      // start another tick while the fetch is in flight. Past several intervals
      // there's at most the mount revalidation plus one still-pending poll — a
      // fixed setInterval (or a `void`ed promise) would have fired many more.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(30000);
      });
      expect(mocks.getTaskRunLog.mock.calls.length).toBeLessThanOrEqual(2);
      hook.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  test.each([false, true])(
    "revalidates a cached running log on a done remount (identical entries: %s)",
    async (identical) => {
      mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
      mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
      const taskRunName = `${TASK_NAME}/taskRuns/run-to-done-${identical}`;
      const entry = create(TaskRunLogEntrySchema, { replicaId: "running" });
      mocks.getTaskRunLog.mockResolvedValueOnce({ entries: [entry] });

      const running = renderHook(taskRunName, TaskRun_Status.RUNNING);
      await running.flush();
      running.unmount();

      // First mount at DONE: cache was recorded at RUNNING → revalidate once.
      mocks.getTaskRunLog.mockResolvedValueOnce({
        entries: [
          create(TaskRunLogEntrySchema, {
            replicaId: identical ? "running" : "done",
          }),
        ],
      });
      const done = renderHook(taskRunName, TaskRun_Status.DONE);
      const cachedEntries = done.result().entries;
      expect(done.result().logSnapshot).toEqual({
        taskRunName,
        status: TaskRun_Status.RUNNING,
      });
      await done.flush();
      expect(done.result().logSnapshot).toEqual({
        taskRunName,
        status: TaskRun_Status.DONE,
      });
      if (identical) {
        expect(done.result().entries).toBe(cachedEntries);
      } else {
        expect(done.result().entries[0].replicaId).toBe("done");
      }
      expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(2);
      done.unmount();

      // Subsequent DONE mounts hit the terminal cache.
      const again = renderHook(taskRunName, TaskRun_Status.DONE);
      await again.flush();
      expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(2);
      again.unmount();
    }
  );

  test("keeps running log provenance when terminal revalidation fails", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const taskRunName = `${TASK_NAME}/taskRuns/failed-log-refresh`;
    mocks.getTaskRunLog.mockResolvedValueOnce({
      entries: [create(TaskRunLogEntrySchema, { replicaId: "running" })],
    });
    const running = renderHook(taskRunName, TaskRun_Status.RUNNING);
    await running.flush();
    const cachedEntries = running.result().entries;
    running.unmount();

    mocks.getTaskRunLog.mockRejectedValueOnce(new Error("Log unavailable"));
    const done = renderHook(taskRunName, TaskRun_Status.DONE);
    await done.flush();
    expect(done.result().logFetch).toEqual({
      status: "error",
      error: "Log unavailable",
    });
    expect(done.result().entries).toBe(cachedEntries);
    expect(done.result().logSnapshot).toEqual({
      taskRunName,
      status: TaskRun_Status.RUNNING,
    });
    done.unmount();
  });

  test("a late log response from an unmounted instance cannot rewind the cache", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const taskRunName = `${TASK_NAME}/taskRuns/late-clobber`;

    // The RUNNING instance's log request stays in flight.
    let resolveRunning: (value: { entries: { deployId: string }[] }) => void =
      () => {};
    mocks.getTaskRunLog.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveRunning = resolve;
      })
    );
    const running = renderHook(taskRunName, TaskRun_Status.RUNNING);
    await running.flush();

    // Status flips RUNNING→DONE: the viewer remounts under a new key. The DONE
    // instance fetches and caches the terminal log.
    running.unmount();
    mocks.getTaskRunLog.mockResolvedValueOnce({
      entries: [{ deployId: "done-1" }, { deployId: "done-2" }],
    });
    const done = renderHook(taskRunName, TaskRun_Status.DONE);
    await done.flush();
    expect(done.result().entries).toHaveLength(2);

    // The old RUNNING request resolves late, after the terminal cache write. Its
    // partial entries must not overwrite the cached DONE log.
    await act(async () => {
      resolveRunning({ entries: [{ deployId: "running-partial" }] });
      await Promise.resolve();
      await Promise.resolve();
    });
    done.unmount();

    // A fresh DONE mount seeds synchronously from the cache; it must still be the
    // 2-entry terminal log, not the stale 1-entry running snapshot.
    mocks.getTaskRunLog.mockReturnValue(new Promise(() => {}));
    const reopened = renderHook(taskRunName, TaskRun_Status.DONE);
    expect(reopened.result().entries).toHaveLength(2);
    expect(reopened.result().logSnapshot).toEqual({
      taskRunName,
      status: TaskRun_Status.DONE,
    });
    reopened.unmount();
  });

  test("drops a late log response when the same viewer switches to another task run", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const oldRunName = `${TASK_NAME}/taskRuns/late-previous-run`;
    const newRunName = `${TASK_NAME}/taskRuns/cached-next-run`;

    // Seed a fresh terminal cache for the next run, so switching to it does not
    // start a new fetch that would otherwise bump the sequence guard.
    mocks.getTaskRunLog.mockResolvedValueOnce({
      entries: [{ deployId: "new-1" }, { deployId: "new-2" }],
    });
    const seed = renderHook(newRunName, TaskRun_Status.DONE);
    await seed.flush();
    expect(seed.result().entries).toHaveLength(2);
    seed.unmount();

    let resolveOld: (value: { entries: { deployId: string }[] }) => void =
      () => {};
    mocks.getTaskRunLog.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveOld = resolve;
      })
    );
    const hook = renderHook(oldRunName, TaskRun_Status.RUNNING);
    await hook.flush();

    hook.rerender(newRunName, TaskRun_Status.DONE);
    expect(hook.result().entries).toHaveLength(2);

    await act(async () => {
      resolveOld({ entries: [{ deployId: "old-stale" }] });
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(
      hook
        .result()
        .entries.map(
          (entry) => (entry as unknown as { deployId: string }).deployId
        )
    ).toEqual(["new-1", "new-2"]);
    expect(hook.result().logSnapshot).toEqual({
      taskRunName: newRunName,
      status: TaskRun_Status.DONE,
    });
    hook.unmount();
  });

  test("seeds a complete cached sheet on the first render", () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    mocks.getTaskRunLog.mockReturnValue(new Promise(() => {}));

    const hook = renderHook(`${TASK_NAME}/taskRuns/sheet-seed`);
    // No flush: the sheet must come from the synchronous render-time seed.
    expect(hook.result().sheet).toBeDefined();
    expect(hook.result().sheetFetch.status).toBe("success");
    expect(hook.result().metadataFetch.status).toBe("success");
    hook.unmount();
  });
});

describe("useTaskRunLogData release sheets", () => {
  test("a run that reached two files of a 500-file release fetches two sheets", async () => {
    const releaseName = "projects/p/releases/r1";
    mocks.rolloutsByName = {
      [ROLLOUT_NAME]: {
        stages: [{ tasks: [{ name: TASK_NAME, release: releaseName }] }],
      },
    };
    const files = Array.from({ length: 500 }, (_, i) => {
      const version = String(i + 1).padStart(4, "0");
      return { version, path: `${version}.sql`, sheet: `projects/p/sheets/s${version}` };
    });
    mocks.fetchRelease.mockResolvedValue({ name: releaseName, files });
    mocks.getTaskRunLog.mockResolvedValue({
      entries: ["0499", "0500"].map((version, i) =>
        create(TaskRunLogEntrySchema, {
          type: TaskRunLogEntry_Type.RELEASE_FILE_EXECUTE,
          logTime: { seconds: BigInt(i + 1), nanos: 0 },
          releaseFileExecute: { version, filePath: `${version}.sql` },
        })
      ),
    });
    mocks.fetchSheet.mockImplementation(async (name: string) =>
      makeSheet(name, name.length)
    );

    const hook = renderHook(`${TASK_NAME}/taskRuns/reached-two`, TaskRun_Status.FAILED);
    await hook.flush();
    await hook.flush();

    expect(mocks.fetchSheet.mock.calls.map(([name]) => name).sort()).toEqual([
      "projects/p/sheets/s0499",
      "projects/p/sheets/s0500",
    ]);
    expect(hook.result().release?.files).toHaveLength(500);
    hook.unmount();
  });
});

describe("useTaskRunLogData run lookup", () => {
  test("a caller with no status gets the run, fetched silently", async () => {
    const name = `${TASK_NAME}/taskRuns/no-status`;
    mocks.getTaskRun.mockResolvedValue({ name, status: TaskRun_Status.FAILED, detail: "boom" });
    const hook = renderHook(name);
    await hook.flush();
    expect(mocks.getTaskRun).toHaveBeenCalledTimes(1);
    const options = mocks.getTaskRun.mock.calls[0][1] as {
      contextValues: { get: (key: unknown) => unknown };
    };
    expect(options.contextValues.get(silentContextKey)).toBe(true);
    expect(hook.result().taskRun?.detail).toBe("boom");
    hook.unmount();
  });

  test("a caller that passes the status triggers no run lookup", async () => {
    const hook = renderHook(`${TASK_NAME}/taskRuns/with-status`, TaskRun_Status.DONE);
    await hook.flush();
    expect(mocks.getTaskRun).not.toHaveBeenCalled();
    hook.unmount();
  });
});

describe("useFinishedTaskRunLogEntries", () => {
  const renderBoth = (taskRunName: string, status: TaskRun_Status) => {
    const container = document.createElement("div");
    const root = createRoot(container);
    let finished: ReturnType<typeof useFinishedTaskRunLogEntries> | undefined;
    const Probe = () => {
      finished = useFinishedTaskRunLogEntries(taskRunName, status);
      useTaskRunLogData(taskRunName, status);
      return null;
    };
    act(() => {
      root.render(<Probe />);
    });
    return {
      finished: () => finished as ReturnType<typeof useFinishedTaskRunLogEntries>,
      unmount: () => act(() => root.unmount()),
    };
  };
  const flush = () =>
    act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });

  test("shares one request with the log viewer for a finished run", async () => {
    mocks.rolloutsByName = { [ROLLOUT_NAME]: makeRolloutWithTask() };
    mocks.getSheetByName.mockReturnValue(makeSheet("select 1", 8));
    const entries = [
      create(TaskRunLogEntrySchema, {
        type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
        commandExecute: { statement: "select 1" },
      }),
    ];
    mocks.getTaskRunLog.mockResolvedValue({ entries });

    const view = renderBoth(`${TASK_NAME}/taskRuns/shared`, TaskRun_Status.DONE);
    expect(view.finished().status).toBe("loading");
    await flush();

    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(1);
    expect(view.finished()).toEqual({ entries, status: "success" });
    view.unmount();
  });

  test("a request a running run started does not answer for its finished log", async () => {
    const taskRunName = `${TASK_NAME}/taskRuns/running-then-done`;
    mocks.getTaskRunLog.mockReturnValueOnce(new Promise(() => {}));
    const running = renderHook(taskRunName, TaskRun_Status.RUNNING);
    mocks.getTaskRunLog.mockResolvedValue({ entries: [] });

    const container = document.createElement("div");
    const root = createRoot(container);
    let finished: ReturnType<typeof useFinishedTaskRunLogEntries> | undefined;
    const Probe = () => {
      finished = useFinishedTaskRunLogEntries(taskRunName, TaskRun_Status.DONE);
      return null;
    };
    act(() => {
      root.render(<Probe />);
    });
    await flush();

    expect(mocks.getTaskRunLog).toHaveBeenCalledTimes(2);
    expect(finished?.status).toBe("success");
    act(() => root.unmount());
    running.unmount();
  });
});

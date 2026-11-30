import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  type TaskRun,
  TaskRun_Status,
} from "@/types/proto-es/v1/rollout_service_pb";
import { PlanDetailTaskRunSession } from "./PlanDetailTaskRunSession";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  getTaskRunSession: vi.fn(),
  available: true,
  openDiagnostic: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/api", () => ({
  rolloutServiceClientConnect: { getTaskRunSession: mocks.getTaskRunSession },
}));

vi.mock("@/modules/agent/components/AgentDiagnosticHelpButton", () => ({
  AgentDiagnosticHelpButton: ({ context, getContext }: {
    context: unknown;
    getContext?: () => unknown;
  }) =>
    mocks.available ? (
      <button type="button" onClick={() => {
        const current = getContext ? getContext() : context;
        if (current) mocks.openDiagnostic(current);
      }}>
        Ask Agent
      </button>
    ) : null,
}));

// The component's live-session poll interval (module-private constant).
const SESSION_POLL_INTERVAL_MS = 5000;

// A minimal getTaskRunSession response carrying one Postgres session with the
// given pid, enough for the table to render and to tell responses apart.
const responseWithPid = (pid: string) => ({
  session: {
    case: "postgres" as const,
    value: {
      session: {
        pid,
        query: `select ${pid}`,
        state: "active",
        blockedByPids: [] as string[],
      },
      blockingSessions: [],
      blockedSessions: [],
    },
  },
});

const runningTaskRun = {
  name: "projects/example/plans/1/rollout/stages/test/tasks/1/taskRuns/1",
  status: TaskRun_Status.RUNNING,
} as unknown as TaskRun;

describe("PlanDetailTaskRunSession", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  test("an out-of-order session response cannot overwrite fresher data", async () => {
    let resolveFirst: () => void = () => {};
    let resolveSecond: () => void = () => {};
    mocks.getTaskRunSession
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveFirst = () => resolve(responseWithPid("111"));
        })
      )
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveSecond = () => resolve(responseWithPid("222"));
        })
      )
      .mockReturnValue(new Promise(() => {}));

    const container = document.createElement("div");
    const root = createRoot(container);

    // Mount RUNNING: the initial-load fetch (#1) is in flight.
    await act(async () => {
      root.render(<PlanDetailTaskRunSession taskRun={runningTaskRun} />);
    });

    // A live-poll tick fires the second fetch (#2) while #1 is still pending.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(SESSION_POLL_INTERVAL_MS);
    });

    // The newer fetch resolves first with the fresh session…
    await act(async () => {
      resolveSecond();
      await Promise.resolve();
    });
    // …then the older, superseded fetch resolves late (also clearing loading).
    await act(async () => {
      resolveFirst();
      await Promise.resolve();
    });

    // The stale response must be dropped: the panel shows the fresh session.
    expect(container.textContent).toContain("222");
    expect(container.textContent).not.toContain("111");

    act(() => root.unmount());
  });

  test("a live-poll response is not masked by a slow initial fetch", async () => {
    let resolveInitial: () => void = () => {};
    mocks.getTaskRunSession
      // #1 initial load — held in flight (slow / contended DB).
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveInitial = () => resolve(responseWithPid("111"));
        })
      )
      // #2 poll tick — resolves promptly with fresh data.
      .mockResolvedValueOnce(responseWithPid("222"))
      .mockReturnValue(new Promise(() => {}));

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<PlanDetailTaskRunSession taskRun={runningTaskRun} />);
    });
    // While the initial fetch is still pending, the spinner is shown.
    expect(container.querySelector(".animate-spin")).not.toBeNull();

    // A poll tick resolves with data before the initial fetch settles.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(SESSION_POLL_INTERVAL_MS);
      await Promise.resolve();
    });

    // The fresh session must render now, not stay hidden behind the spinner
    // until the slow initial fetch settles.
    expect(container.textContent).toContain("222");
    expect(container.querySelector(".animate-spin")).toBeNull();

    // The initial fetch is superseded by the newer poll seq, so its late
    // resolution can't rewind the panel.
    await act(async () => {
      resolveInitial();
      await Promise.resolve();
    });
    expect(container.textContent).toContain("222");

    act(() => root.unmount());
  });

  test("does not fetch on mount while the stage is hidden (inactive)", async () => {
    mocks.getTaskRunSession.mockResolvedValue(responseWithPid("111"));
    const container = document.createElement("div");
    const root = createRoot(container);

    // Mount RUNNING but inactive (a hidden kept-alive stage): no request fires.
    await act(async () => {
      root.render(
        <PlanDetailTaskRunSession taskRun={runningTaskRun} active={false} />
      );
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    expect(mocks.getTaskRunSession).not.toHaveBeenCalled();

    // Becoming active loads it lazily.
    await act(async () => {
      root.render(<PlanDetailTaskRunSession taskRun={runningTaskRun} active />);
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(mocks.getTaskRunSession).toHaveBeenCalled();

    act(() => root.unmount());
  });

  test("pauses the session poll while the stage is hidden (inactive)", async () => {
    mocks.getTaskRunSession.mockResolvedValue(responseWithPid("111"));
    const container = document.createElement("div");
    const root = createRoot(container);

    // Active + running: the initial load plus at least one 5s poll tick fire.
    await act(async () => {
      root.render(<PlanDetailTaskRunSession taskRun={runningTaskRun} active />);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    const callsWhileActive = mocks.getTaskRunSession.mock.calls.length;
    expect(callsWhileActive).toBeGreaterThanOrEqual(2);

    // Switch stages: the card stays mounted but goes inactive — the poll stops.
    await act(async () => {
      root.render(
        <PlanDetailTaskRunSession taskRun={runningTaskRun} active={false} />
      );
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    expect(mocks.getTaskRunSession.mock.calls.length).toBe(callsWhileActive);

    act(() => root.unmount());
  });
});

describe("blocking diagnostic help", () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;
  const blockedResponse = () => {
    const response = responseWithPid("111");
    response.session.value.session.blockedByPids = ["222"];
    return response;
  };
  const askButton = () =>
    Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent === "Ask Agent"
    );
  const render = async (props: {
    taskRun?: TaskRun;
    active?: boolean;
  } = {}) => {
    await act(async () => {
      root.render(
        <PlanDetailTaskRunSession taskRun={runningTaskRun} {...props} />
      );
    });
  };

  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-27T03:00:00Z"));
    vi.clearAllMocks();
    mocks.available = true;
    container = document.createElement("div");
    root = createRoot(container);
  });
  afterEach(() => {
    act(() => root.unmount());
    vi.useRealTimers();
  });

  test("places one action inside the blocking alert, outside table cells", async () => {
    mocks.getTaskRunSession.mockResolvedValue(blockedResponse());
    await render();
    const button = askButton();
    expect(button).toBeDefined();
    expect(button?.closest('[role="alert"]')).not.toBeNull();
    expect(button?.parentElement).toHaveClass("justify-start", "flex-wrap");
    expect(button?.closest("td")).toBeNull();
    await act(async () => button?.click());
    expect(mocks.openDiagnostic).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: "session-blocking",
        sourceId: runningTaskRun.name,
        resource: expect.objectContaining({ name: "projects/example/plans/1" }),
      })
    );
  });

  test("a failed refresh preserves rows but removes the action until recovery", async () => {
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockRejectedValueOnce(new Error("unavailable"))
      .mockResolvedValue(blockedResponse());
    await render();
    expect(askButton()).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(container.textContent).toContain("111");
    expect(container.textContent).toContain("task-run.session-refresh-failed");
    expect(askButton()).toBeUndefined();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(askButton()).toBeDefined();
    expect(container.textContent).not.toContain("task-run.session-refresh-failed");
  });

  test("hung refreshes expire the action without dropping the last snapshot", async () => {
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValue(new Promise(() => {}));
    await render();
    expect(askButton()).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(15001));
    expect(askButton()).toBeUndefined();
    expect(container.textContent).toContain("task-run.session-stale");
    expect(container.textContent).toContain("111");
  });

  test("a delayed response cannot renew expired blocking evidence", async () => {
    let resolveRefresh!: (value: ReturnType<typeof blockedResponse>) => void;
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValueOnce(new Promise((resolve) => { resolveRefresh = resolve; }))
      .mockReturnValue(new Promise(() => {}));
    await render();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await act(() => vi.advanceTimersByTimeAsync(15001));
    expect(askButton()).toBeUndefined();

    await act(async () => resolveRefresh(blockedResponse()));

    expect(container.textContent).toContain("111");
    expect(container.textContent).toContain("task-run.session-stale");
    expect(askButton()).toBeUndefined();
  });

  test("response latency counts toward the snapshot lifetime", async () => {
    let resolveRefresh!: (value: ReturnType<typeof blockedResponse>) => void;
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValueOnce(new Promise((resolve) => { resolveRefresh = resolve; }))
      .mockReturnValue(new Promise(() => {}));
    await render();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    const requestedAt = Date.now();
    await act(() => vi.advanceTimersByTimeAsync(4000));
    await act(async () => resolveRefresh(blockedResponse()));

    const button = askButton();
    expect(button).toBeDefined();
    await act(async () => button?.click());
    expect(mocks.openDiagnostic).toHaveBeenCalledWith(
      expect.objectContaining({
        facts: expect.arrayContaining([
          { label: "Captured at", value: new Date(requestedAt).toISOString() },
        ]),
      })
    );

    mocks.openDiagnostic.mockClear();
    vi.setSystemTime(requestedAt + 15001);
    await act(async () => button?.click());
    expect(mocks.openDiagnostic).not.toHaveBeenCalled();
    await act(async () => document.dispatchEvent(new Event("visibilitychange")));
    expect(container.textContent).toContain("task-run.session-stale");
    expect(askButton()).toBeUndefined();
  });

  test("a refreshed unblocked session removes the action", async () => {
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockResolvedValue(responseWithPid("111"));
    await render();
    expect(askButton()).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(askButton()).toBeUndefined();
  });

  test("returning to a visible tab invalidates an expired snapshot immediately", async () => {
    mocks.getTaskRunSession.mockResolvedValue(blockedResponse());
    await render();
    expect(askButton()).toBeDefined();
    vi.setSystemTime(Date.now() + 15001);
    await act(async () => document.dispatchEvent(new Event("visibilitychange")));
    expect(askButton()).toBeUndefined();
    expect(container.textContent).toContain("task-run.session-stale");
  });

  test("a throttled expiry timer cannot launch stale evidence", async () => {
    mocks.getTaskRunSession.mockResolvedValue(blockedResponse());
    await render();
    const button = askButton();
    expect(button).toBeDefined();
    vi.setSystemTime(Date.now() + 15001);
    await act(async () => button?.click());
    expect(mocks.openDiagnostic).not.toHaveBeenCalled();
  });

  test("changing runs hides old evidence and ignores the old run's late read", async () => {
    let resolveOld!: (value: ReturnType<typeof blockedResponse>) => void;
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValueOnce(new Promise((resolve) => { resolveOld = resolve; }))
      .mockResolvedValue(responseWithPid("333"));
    await render();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await render({ taskRun: { ...runningTaskRun, name: `${runningTaskRun.name}2` } });
    await act(async () => resolveOld(blockedResponse()));
    expect(container.textContent).toContain("333");
    expect(container.textContent).not.toContain("111");
    expect(askButton()).toBeUndefined();
  });

  test("hiding a stage invalidates its in-flight read and waits for a new snapshot", async () => {
    let resolveOld!: (value: ReturnType<typeof blockedResponse>) => void;
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValueOnce(new Promise((resolve) => { resolveOld = resolve; }))
      .mockReturnValue(new Promise(() => {}));
    await render();
    expect(askButton()).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await render({ active: false });
    await act(async () => resolveOld(blockedResponse()));
    expect(askButton()).toBeUndefined();
    await render({ active: true });
    expect(askButton()).toBeUndefined();
  });

  test("finishing a run clears evidence and cannot be undone by a late response", async () => {
    let resolveOld!: (value: ReturnType<typeof blockedResponse>) => void;
    mocks.getTaskRunSession
      .mockResolvedValueOnce(blockedResponse())
      .mockReturnValueOnce(new Promise((resolve) => { resolveOld = resolve; }));
    await render();
    expect(askButton()).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await render({ taskRun: { ...runningTaskRun, status: TaskRun_Status.DONE } });
    await act(async () => resolveOld(blockedResponse()));
    expect(askButton()).toBeUndefined();
    expect(container.textContent).not.toContain("111");
  });

  test("AI unavailability hides only the action, not blocking evidence", async () => {
    mocks.available = false;
    mocks.getTaskRunSession.mockResolvedValue(blockedResponse());
    await render();
    expect(container.textContent).toContain("111");
    expect(askButton()).toBeUndefined();
  });

  test("initial read failure shows an error instead of claiming no session exists", async () => {
    mocks.getTaskRunSession.mockRejectedValue(new Error("permission denied"));
    await render();
    expect(container.textContent).toContain("task-run.session-refresh-failed");
    expect(container.textContent).not.toContain("task-run.no-session-found");
    expect(askButton()).toBeUndefined();
  });
});

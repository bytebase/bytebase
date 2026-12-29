import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, expect, test, vi } from "vitest";
import type { BeforeEachGuardOptions } from "@/app/router";
import { PlanDetailStoreProvider } from "../../shared/stores/PlanDetailStoreProvider";
import { usePlanDetailStoreApi } from "../../shared/stores/usePlanDetailStore";
import { useLeaveGuard } from "./useLeaveGuard";

const mocks = vi.hoisted(() => ({
  replace: vi.fn(),
  takeNavigation: vi.fn(),
  minimize: vi.fn(),
  path: "",
  beforeEach: undefined as ((to: { fullPath: string }, from: unknown, next: (allowed?: boolean) => void, options?: BeforeEachGuardOptions) => void) | undefined,
}));

vi.mock("@/app/router", () => ({
  router: {
    beforeEach: (guard: typeof mocks.beforeEach) => {
      mocks.beforeEach = guard;
      return () => { mocks.beforeEach = undefined; };
    },
    replace: mocks.replace,
    get currentRoute() { return { value: { fullPath: mocks.path } }; },
  },
}));

vi.mock("@/modules/agent/logic/pageHandoff", () => ({
  takeAgentPageNavigation: mocks.takeNavigation,
  minimizeAgentAfterPageHandoff: mocks.minimize,
}));

const wrapper = ({ children }: { children: ReactNode }) => (
  <PlanDetailStoreProvider>{children}</PlanDetailStoreProvider>
);

const renderGuard = () =>
  renderHook(
    () => ({ guard: useLeaveGuard(), store: usePlanDetailStoreApi() }),
    { wrapper }
  );

// Editing one change, the reviewer asks for a thread on another; the guard
// holds that navigation for confirmation.
const holdThreadNavigation = (
  store: ReturnType<typeof usePlanDetailStoreApi>
) =>
  act(() => {
    const state = store.getState();
    state.setEditing("statement:spec-1", true);
    state.requestThreadFocus({
      commentName: "projects/p/issues/1/issueComments/7",
      specId: "spec-2",
      lineNumber: 4,
    });
    state.setPendingLeaveTarget("/projects/p/plans/1/specs/spec-2");
    state.setPendingLeaveConfirm(true);
  });

beforeEach(() => {
  vi.clearAllMocks();
  mocks.path = "/projects/p/plans/1";
  mocks.takeNavigation.mockReturnValue(undefined);
  mocks.replace.mockImplementation(async (path: string) => { mocks.path = path; });
});

test("cancelling the leave drops the thread focus waiting on it", () => {
  const { result } = renderGuard();
  holdThreadNavigation(result.current.store);

  act(() => result.current.guard.resolveLeaveConfirm(false));

  expect(result.current.store.getState().threadFocus).toBeUndefined();
  expect(mocks.replace).not.toHaveBeenCalled();
});

test("confirming the leave keeps the thread focus for the destination", () => {
  const { result } = renderGuard();
  holdThreadNavigation(result.current.store);

  act(() => result.current.guard.resolveLeaveConfirm(true));

  expect(result.current.store.getState().threadFocus?.specId).toBe("spec-2");
  expect(mocks.replace).toHaveBeenCalledWith(
    "/projects/p/plans/1/specs/spec-2",
    { state: undefined }
  );
});

const destination = "/projects/p/plans/2/specs/original";
const handoff = { chatId: "diagnostic", workspaceName: "workspaces/example", userEmail: "member@example.com" };

const intercept = (store: ReturnType<typeof usePlanDetailStoreApi>, context: typeof handoff | null = handoff) => {
  act(() => store.getState().setEditing("statement:spec-1", true));
  mocks.takeNavigation.mockReturnValueOnce(context ?? undefined);
  const next = vi.fn();
  act(() => mocks.beforeEach?.({ fullPath: destination }, {}, next));
  expect(next).toHaveBeenCalledWith(false);
};

test("replays the sidebar visit only for the confirmed destination", async () => {
  const { result } = renderGuard();
  act(() => result.current.store.getState().setEditing("statement:spec-1", true));
  const path = "/projects/p/issues";
  const state = { sidebarPath: path };
  const next = vi.fn();
  act(() => mocks.beforeEach?.({ fullPath: path }, {}, next, { state }));
  expect(next).toHaveBeenCalledWith(false);
  await act(async () => result.current.guard.resolveLeaveConfirm(true));
  expect(mocks.replace).toHaveBeenCalledExactlyOnceWith(path, { state });
});

test("keeps an Agent-requested leave confirmation in the Agent layer until canceled", () => {
  const { result } = renderGuard();
  intercept(result.current.store);
  expect(mocks.takeNavigation).toHaveBeenCalledWith(destination);
  expect(result.current.store.getState().pendingLeaveConfirmLayer).toBe("agent");
  expect(result.current.store.getState().pendingLeaveTarget).toBe(destination);
  act(() => result.current.guard.resolveLeaveConfirm(false));
  expect(result.current.store.getState().pendingLeaveConfirmLayer).toBe("agent");
  expect(result.current.store.getState().pendingLeaveConfirm).toBe(false);
  expect(mocks.replace).not.toHaveBeenCalled();
  expect(mocks.minimize).not.toHaveBeenCalled();
});

test("keeps ordinary page navigation in the overlay layer and overwrites old Agent provenance", () => {
  const { result } = renderGuard();
  intercept(result.current.store);
  intercept(result.current.store, null);
  expect(result.current.store.getState().pendingLeaveConfirmLayer).toBe("overlay");
});

test("minimizes the originating Agent only after confirmed replacement reaches its destination", async () => {
  const { result } = renderGuard();
  intercept(result.current.store);
  let finish!: () => void;
  mocks.replace.mockImplementation(() => new Promise<void>((resolve) => { finish = resolve; }));
  act(() => result.current.guard.resolveLeaveConfirm(true));
  expect(mocks.minimize).not.toHaveBeenCalled();
  expect(result.current.store.getState().pendingLeaveConfirmLayer).toBe("agent");
  await act(async () => { mocks.path = destination; finish(); });
  expect(mocks.minimize).toHaveBeenCalledExactlyOnceWith(handoff);
});

test.each(["canceled", "failed"])("does not minimize after a %s confirmed replacement", async (outcome) => {
  const { result } = renderGuard();
  intercept(result.current.store);
  mocks.replace.mockImplementation(async () => {
    if (outcome === "failed") throw new Error("Navigation failed");
  });
  await act(async () => result.current.guard.resolveLeaveConfirm(true));
  expect(mocks.minimize).not.toHaveBeenCalled();
});

test("does not minimize for a confirmed ordinary page navigation", async () => {
  const { result } = renderGuard();
  intercept(result.current.store, null);
  await act(async () => result.current.guard.resolveLeaveConfirm(true));
  expect(mocks.minimize).not.toHaveBeenCalled();
});
